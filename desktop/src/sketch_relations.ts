import { entitiesOf } from "./doc";
import type { PointRef, RelationInput, SketchView } from "./mygo";

export function coincidenceForSelection(sk: SketchView, ids: string[], points: PointRef[]): RelationInput | null {
  if (points.length > 2 || ids.length > 2) return null;
  const picked = [...points];
  const entities = entitiesOf(sk).filter((e) => ids.includes(e.id));
  for (const entity of entities) {
    if (entity.kind === "point" && !picked.some((p) => p.entity === entity.id)) {
      picked.push({ entity: entity.id, point: 0 });
    }
  }
  const curves = entities.filter((e) => e.kind !== "point");
  const [a, b] = picked;
  if (a && b && picked.length === 2 && curves.length === 0 && (a.entity !== b.entity || a.point !== b.point)) {
    return { kind: "coincident", refs: [], a, b };
  }
  const target = curves[0];
  if (!a || b || curves.length !== 1 || !target || target.id === a.entity) return null;
  const kind = target.kind === "line" || target.kind === "centerline" ? "pointOnLine"
    : target.kind === "arc" || target.kind === "circle" ? "pointOnCircle" : null;
  return kind ? { kind, refs: [target.id], a, b: { entity: "", point: 0 } } : null;
}
