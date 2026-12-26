// Bundled into the native helper. The JS runtime receives an input byte
// array and an optional configuration ID. No filesystem, package loader, networking or browser APIs are exposed.
import { readDirectory } from "sldprt/src/container/modern.js";
import { inflate, inflateRaw } from "sldprt/src/inflate.js";
import { assemble, streams, readBody } from "sldprt/src/parasolid/partition.js";
import { topology } from "sldprt/src/parasolid/topology.js";
import { build } from "sldprt/src/brep/native.js";
import { resolve } from "sldprt/src/brep/procedural.js";
import { split } from "sldprt/src/brep/split.js";
import { write } from "sldprt/src/step/write.js";
import { niceUp } from "sldprt/src/step/export.js";
import { joinSphereSeams } from "./sphere-seams.js";
import { resolveEdgeBlends } from "./blends.js";
import { orientTrims } from "./trim-charts.js";
import { analyticIntersections } from "./conics.js";
import { encodePartition } from "./partition-writer.js";

globalThis.encodePartition = encodePartition;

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

globalThis.translate = function (bytes, configurationId) {
  const body = selectedBody(bytes, configurationId);
  if (body.parsed.error) throw new Error(body.parsed.error);
  if (body.partitions?.length > 1 && body.configuration.by === "lowest")
    throw new Error("无法唯一判定保存时的零件配置，请另存为单一配置");
  if (body.partitions && !body.source.startsWith(body.configuration.name))
    throw new Error("未找到最终配置实体，不能用中间特征代替");
  if (!body.parsed.nodes.some(n => n.type === 14))
    throw new Error("该配置没有实体面，暂不支持纯草图零件");
  const graph = topology(body.parsed);
  if (graph.errors.length) throw new Error("Parasolid 拓扑检查失败：" + graph.errors[0]);
  const native = analyticIntersections(build(body.parsed));
  const blends = resolveEdgeBlends(native);
  const resolved = resolve(orientTrims(native));
  const {report} = resolved;
  report.maxError = Math.max(report.maxError, blends.maxError);
  report.fittedSurfaces += blends.fitted;
  if (!Number.isFinite(report.maxError) || !Number.isFinite(report.maxEdgeGap) ||
      report.maxError > 1e-6 || report.maxEdgeGap > 1e-6)
    throw new Error("曲面拟合偏差或边界间隙超过 0.001 mm");
  const model = split(resolved);
  joinSphereSeams(model);
  const deviationMM = Math.max(report.maxError, report.maxEdgeGap) * 1000;
  const text = write(model, {uncertainty: Math.max(1e-5, niceUp(deviationMM))});
  if (!model.bodies.length || text.length > 128 * 1024 * 1024) throw new Error("实体为空或超出容量");
  return { text, summary: JSON.stringify({
    solids: model.bodies.length, faces: model.faces.length,
    sketchDirectory: sketchDirectory(bytes, body.configuration?.name),
    configuration: body.configuration?.name?.match(/Config-(\d+)-Partition$/)?.[1],
    fitted: report.fittedCurves + report.fittedSurfaces,
    deviationMM,
  }) };
};
