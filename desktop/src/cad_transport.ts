import type { BodyView, ComponentDragFrame, ComponentView, Snapshot } from './mygo';

// Every placement is absolute, relative to the same document geometry.
// Keep the page lists shared and the committed snapshot unchanged on cancel.
export function expandDragFrame(base: Snapshot | null, frame: ComponentDragFrame): Snapshot | undefined {
  if (!base?.assembly || frame.docId !== base.docId || frame.bodyRev !== base.bodyRev || frame.revision !== base.revision) return;
  if (frame.snapshot) {
    const s = frame.snapshot;
    return s.docId === base.docId && s.bodyRev === base.bodyRev && s.revision === base.revision ? s : undefined;
  }
  if (!frame.placements?.length) return;
  const pending = new Map(frame.placements.map(p => [p.id, p]));
  if (pending.size !== frame.placements.length) return;
  const place = (c: ComponentView) => {
    const p = pending.get(c.id);
    if (!p) return c;
    pending.delete(c.id);
    return { ...c, ...p };
  };
  const { components, leaves } = base.assembly;
  const assembly = { ...base.assembly, components: components.map(place), leaves: leaves?.map(place) };
  if (pending.size) return;
  return { ...base, assembly, bodiesOmitted: true };
}

// The Go bridge encodes []byte as base64. Expand in original triangle order
// before publishing the snapshot so face spans and picking stay unchanged.
export function expandViewportTriangles(bodies: BodyView[]) {
  for (const body of bodies) {
    if (!body.indexedTriangles) continue;
    const codec = Uint8Array as typeof Uint8Array & { fromBase64?: (s: string) => Uint8Array };
    let bytes: Uint8Array;
    if (codec.fromBase64) bytes = codec.fromBase64(body.indexedTriangles);
    else {
      const raw = atob(body.indexedTriangles);
      bytes = new Uint8Array(raw.length);
      for (let i = 0; i < raw.length; i++) bytes[i] = raw.charCodeAt(i);
    }
    const count = body.triangles * 3;
    const vertexBytes = bytes.length - count * 4;
    if (!Number.isSafeInteger(count) || count <= 0 || count > 12 * 1024 * 1024 || vertexBytes <= 0 || vertexBytes % 48) {
      throw new Error('视口网格长度无效');
    }
    const view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
    const positions = new Array<number>(count * 3), normals = new Array<number>(count * 3);
    const stride = vertexBytes / 2;
    for (let i = 0; i < count; i++) {
      const src = view.getUint32(vertexBytes + i * 4, true) * 24;
      if (src >= stride) throw new Error('视口网格索引越界');
      for (let k = 0; k < 3; k++) {
        positions[i * 3 + k] = view.getFloat64(src + k * 8, true);
        normals[i * 3 + k] = view.getFloat64(stride + src + k * 8, true);
      }
    }
    body.positions = positions;
    body.normals = normals;
    delete body.indexedTriangles;
  }
}

// MyGo 1.0 emits unknown for types with custom JSON decoders. These are the
// canonical objects sent by Go, independent of legacy document input formats.
function object(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export interface BendRule { mode: string; value: number }

export function bendRule(value: unknown): BendRule {
  if (!object(value) || typeof value.mode !== "string" || typeof value.value !== "number") {
    throw new TypeError("折弯规则数据无效");
  }
  return { mode: value.mode, value: value.value };
}

export interface SurfaceBlendEnd {
  continuity: string;
  side?: string;
  seam?: number;
  reverse?: boolean;
  gain?: number;
}

export function blendEnd(value: unknown): SurfaceBlendEnd {
  if (!object(value) || typeof value.continuity !== "string" ||
      (value.side !== undefined && typeof value.side !== "string") ||
      (value.seam !== undefined && typeof value.seam !== "number") ||
      (value.reverse !== undefined && typeof value.reverse !== "boolean") ||
      (value.gain !== undefined && typeof value.gain !== "number")) {
    throw new TypeError("曲面混接端数据无效");
  }
  return { continuity: value.continuity, side: value.side, seam: value.seam, reverse: value.reverse, gain: value.gain };
}

export interface FinishSpec {
  removal: string;
  parameter: string;
  value: number;
  precision: number;
  lower?: number | null;
  allowance?: number | null;
  process?: string;
  lay?: string;
  allAround?: boolean;
}

export function finishSpec(value: unknown): FinishSpec {
  if (!object(value) || typeof value.removal !== "string" || typeof value.parameter !== "string" ||
      typeof value.value !== "number" || typeof value.precision !== "number" ||
      (value.lower != null && typeof value.lower !== "number") ||
      (value.allowance != null && typeof value.allowance !== "number") ||
      (value.process !== undefined && typeof value.process !== "string") ||
      (value.lay !== undefined && typeof value.lay !== "string") ||
      (value.allAround !== undefined && typeof value.allAround !== "boolean")) {
    throw new TypeError("表面粗糙度数据无效");
  }
  const { removal, parameter, precision, lower, allowance, process, lay, allAround } = value;
  return { removal, parameter, value: value.value, precision, lower, allowance, process, lay, allAround };
}
