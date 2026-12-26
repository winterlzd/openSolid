// Bundled into the native helper. The JS runtime receives an input byte
// array and an optional configuration ID. No filesystem, package loader, networking or browser APIs are exposed.
import { readDirectory } from "sldprt/src/container/modern.js";
import { inflate, inflateRaw } from "sldprt/src/inflate.js";
import { assemble, streams, readBody } from "sldprt/src/parasolid/partition.js";
import { topology } from "sldprt/src/parasolid/topology.js";
import { build } from "sldprt/src/brep/native.js";
import { resolve } from "sldprt/src/brep/procedural.js";
import { splitWithCaps } from "./spindle-caps.js";
import { write } from "sldprt/src/step/write.js";
import { niceUp } from "sldprt/src/step/export.js";
import { joinSphereSeams } from "./sphere-seams.js";
import { resolveEdgeBlends } from "./blends.js";
import { orientTrims } from "./trim-charts.js";
import { analyticIntersections } from "./conics.js";
import { retainGeometry } from "./retain-geometry.js";
import { encodeFeatureBodies } from "./partition-writer.js";

globalThis.encodeFeatureBodies = encodeFeatureBodies;

// Return bounded stream locations, never raw document data or filesystem
// names. Go reads them from the same staged input and verifies CRC and size.
// The saved configuration chosen for the B-Rep is the only eligible one.
export function sketchDirectory(bytes, partition) {
  if (!/^Contents\/Config-\d+-Partition$/.test(partition)) return;
  const entries = readDirectory(bytes);
  if (!entries) return;
  const stream = name => {
    const matches = entries.filter(e => e.name === name);
    if (matches.length !== 1) return;
    const { dataStart, compSize, size, crc } = matches[0];
    return { dataStart, compSize, size, crc };
  };
  const features = stream(partition.replace(/Partition$/, "ResolvedFeatures"));
  const keywords = stream("swXmlContents/KeyWords");
  if (features && keywords) return { features, keywords };
}

// Explicit configuration selection must never fall through to the active
// display or to an intermediate feature body. Compound streams use bare
// names, newer containers use Contents/ paths.
function selectedBody(bytes, id) {
  if (!id) return readBody(bytes);
  if (!/^(0|[1-9][0-9]{0,9})$/.test(id)) throw new Error("无效的零件配置编号");
  const codec = {inflateRaw, inflate};
  const all = streams(bytes, codec);
  const partition = "Config-" + id + "-Partition";
  const matches = [partition, "Contents/" + partition].filter(name => all[name]?.length);
  if (matches.length !== 1) throw new Error("找不到配置 " + id + " 的唯一已保存实体分区");
  const name = matches[0];
  return {...assemble(all, name, codec, {}), configuration: {name, by: "requested"}, partitions: matches};
}

// BODY_IN_LIGHTWEIGHT_PERM=0 can mean either a consumed feature body
// or a final solid hidden in the display state. Only admit the latter
// when the saved visual-state table accounts for every body, by unique
// internal ID. Never treat a feature name or a mesh as geometric proof.
export function savedHiddenSolids(parsed, visual) {
  if (!parsed.hidden?.length || !visual || parsed.sections > 1) return;
  const bodies = parsed.nodes.filter(n => n.type === 12);
  const count = bodies.length;
  if (!count || count > 256 || bodies.some(b => b.values.body_type !== 1)) return;
  // Terminal list of (MFC UTF-16 GUID, visual-state reference) pairs.
  let at = visual.length - 78 * count;
  if (at < 4 || new DataView(visual.buffer, visual.byteOffset).getUint32(at - 4, true) !== count) return;
  const saved = new Set();
  for (; at < visual.length; at += 78) {
    if (visual[at] !== 255 || visual[at+1] !== 254 || visual[at+2] !== 255 || visual[at+3] !== 36) return;
    let name = "";
    for (let k = at+4; k < at+76; k += 2) {
      if (visual[k+1]) return;
      name += String.fromCharCode(visual[k]);
    }
    if (!/^[\da-f]{8}-(?:[\da-f]{4}-){3}[\da-f]{12}$/i.test(name)) return;
    saved.add(name.toLowerCase());
  }
  if (saved.size !== count) return;
  const nodes = new Map(parsed.nodes.map(n => [n.index, n]));
  const ids = new Map();
  for (const a of parsed.nodes) {
    if (a.type !== 81 || nodes.get(a.values.owner)?.type !== 12) continue;
    const def = nodes.get(a.values.definition);
    const key = nodes.get(def?.values.identifier)?.values.string;
    if ((Array.isArray(key) ? key.join("") : key) !== "SW_INTERNAL_BODY_NAME") continue;
    const id = nodes.get(a.values.fields?.[0])?.values.values;
    if (typeof id !== "string" || ids.has(a.values.owner) || !saved.delete(id.toLowerCase())) return;
    ids.set(a.values.owner, id);
  }
  // A visible solid need not carry an internal name. A single unpaired
  // row is unambiguous only if every hidden solid had its own exact ID.
  if (saved.size > 1 || parsed.hidden.some(i => !ids.has(i))) return;
  const hidden = new Set(parsed.hidden);
  // B-Rep construction, STEP solid emission and the OCCT body map all
  // follow partition order. Display-state order need not match this.
  const ordinals = [];
  bodies.forEach((body, i) => { if (hidden.has(body.index)) ordinals.push(i+1); });
  if (ordinals.length === hidden.size) return ordinals;
}

function retainedBodies(bytes, body) {
  if (!body.parsed.hidden?.length || body.partitions?.length !== 1) return;
  const entries = readDirectory(bytes)?.filter(e => e.name === "ThirdPtyStore/VisualStates");
  if (entries?.length !== 1) return;
  const {dataStart, compSize, size} = entries[0];
  if (!size || size > 8*1024*1024) return;
  // The partition reader has already checked stream sizes and CRCs.
  const visual = inflateRaw(bytes.subarray(dataStart, dataStart + compSize));
  if (visual.length === size) return savedHiddenSolids(body.parsed, visual);
}

// Verify that each split face has exactly one owner in the transfer. A
// solid's exterior void repeats its faces in reverse and is not written.
export function transferCounts(model) {
  const ids = new Set(model.faces.map(f => f.id));
  if (!ids.size || ids.size !== model.faces.length) throw Error("零件面标识无效");
  let solids = 0, surfaceFaces = 0;
  for (const b of model.bodies) {
    const sheet = b.type === "sheet";
    if (sheet ? b.regions.length !== 1 || b.regions[0].type !== "void" : b.type !== "solid")
      throw Error("不支持该零件的几何区域类型");
    const regions = b.regions.filter(r => sheet || r.type === "solid");
    if (regions.length !== 1 || !regions[0].shells.length) throw Error("零件壳体缺失或区域不唯一");
    if (!sheet) solids++;
    for (const sh of regions[0].shells) {
      if (!sh.faces.length && !sh.reversed.length) throw Error("存在空壳体");
      for (const id of [...sh.faces, ...sh.reversed]) {
        if (!ids.delete(id)) throw Error("零件面归属不唯一");
        if (sheet) surfaceFaces++;
      }
    }
  }
  if (ids.size) throw Error("存在未被壳体引用的面");
  return {solids, surfaceFaces, faces:model.faces.length};
}

globalThis.translate = function (bytes, configurationId) {
  const body = selectedBody(bytes, configurationId);
  if (body.parsed.error) throw new Error(body.parsed.error);
  if (body.partitions?.length > 1 && body.configuration.by === "lowest")
    throw new Error("无法唯一判定保存时的零件配置，请另存为单一配置");
  if (body.partitions && !body.source.startsWith(body.configuration.name))
    throw new Error("未找到最终配置实体，不能用中间特征代替");
  if (!body.parsed.nodes.some(n => n.type === 14))
    throw new Error("该配置没有实体面，暂不支持纯草图零件");
  const hiddenSolids = retainedBodies(bytes, body);
  if (hiddenSolids) body.parsed = {...body.parsed, hidden: []};
  const graph = topology(body.parsed);
  if (graph.errors.length) throw new Error("Parasolid 拓扑检查失败：" + graph.errors[0]);
  const native = analyticIntersections(build(body.parsed));
  // STEP reverses the parameter axes of Parasolid surfaces of revolution.
  for (const f of native.faces) if (f.surface.type === "spun") f.sameSense = !f.sameSense;
  const blends = resolveEdgeBlends(native);
  const resolved = resolve(orientTrims(native));
  const {report} = resolved;
  report.maxError = Math.max(report.maxError, blends.maxError);
  report.fittedSurfaces += blends.fitted;
  if (!Number.isFinite(report.maxError) || !Number.isFinite(report.maxEdgeGap) ||
      report.maxError > 1e-6 || report.maxEdgeGap > 1e-6)
    throw new Error("曲面拟合偏差或边界间隙超过 0.001 mm");
  const model = splitWithCaps(resolved);
  joinSphereSeams(model);
  const deviationMM = Math.max(report.maxError, report.maxEdgeGap) * 1000;
  const counts = transferCounts(model);
  const text = write(model, {surfaceFaces: counts.surfaceFaces, uncertainty: Math.max(1e-5, niceUp(deviationMM))});
  if (!model.bodies.length || text.length > 128 * 1024 * 1024) throw new Error("实体为空或超出容量");
  const retained = retainGeometry(body.parsed,model);
  return { text, retained, summary: JSON.stringify({
    ...counts, sheetBodies: model.bodies.length - counts.solids, hiddenSolids,
    sketchDirectory: sketchDirectory(bytes, body.configuration?.name),
    configuration: body.configuration?.name?.match(/Config-(\d+)-Partition$/)?.[1],
    fitted: report.fittedCurves + report.fittedSurfaces,
    deviationMM,
  }) };
};
