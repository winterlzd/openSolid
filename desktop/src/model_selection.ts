import type { BodyView, ModelSelection } from "./mygo";
import type { SelectionItem } from "./viewport";

export type ConnectedKind = "loop" | "tangent_edges" | "tangent_faces";

// Resolve only the returned IDs in the clicked body. Never apply a partial
// group when changing tabs or when a source disappeared during a rebuild.
export function connectedItems(body: BodyView, kind: ConnectedKind, group: ModelSelection): SelectionItem[] {
  const bodyId = body.id;
  const edges = new Map(body.edgeGroups?.map(e => [e.topoId,e]));
  const faces = new Map(body.faceGroups?.map(f => [f.topoId,f]));
  return group.topoIds.map((id): SelectionItem => {
    if (kind === "tangent_faces") {
      const f = faces.get(id);
      if (f) {
        const point = f.origin ?? f.center;
        const normal = f.normal;
        const surfaceKind = f.surfaceKind === "cylinder" || f.surfaceKind === "cone" ? f.surfaceKind : undefined;
        return {
          id, topoId:id, bodyId, kind:"face", faceId:f.faceId, point, normal,
          faceRef:{topoId:id, point, normal, surfaceKind}, label:"实体面",
        };
      }
    } else {
      const e = edges.get(id);
      if (e) return {
        id, topoId:id, bodyId, kind:"edge", label:"实体边线",
        edgeRef:{topoId:id, a:e.a, b:e.b, curveKind:e.curveKind},
      };
    }
    throw Error("零件边界已变化，请重新选择");
  });
}

export function mergeModelSelection(original: SelectionItem[], members: SelectionItem[]) {
  const byId = new Map<string,SelectionItem>();
  for (const item of [...original,...members]) byId.set([item.kind,item.bodyId,item.id].join("/"),item);
  return [...byId.values()];
}
