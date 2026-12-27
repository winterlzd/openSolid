// A feature can consume its profile, path and several guide sketches. The
// dependency graph also includes planes, features and other non-sketch IDs.
interface SketchInputs {
  pathSketchId?: string;
  secondSketchId?: string;
  profileSketchIds?: string[];
  guideSketchIds?: string[];
}
interface SketchConsumer {
  id: string;
  sketchId: string;
  parents?: string[];
  params?: SketchInputs;
}

export function groupSketches(
  features: readonly SketchConsumer[],
  sketches: readonly { id: string }[],
  details: readonly { id: string; params: SketchInputs }[] = [],
) {
  const available = new Set(sketches.map(s => s.id));
  const params = new Map(details.map(d => [d.id, d.params]));
  const consumed = new Set<string>();
  const children = new Map<string, string[]>();
  for (const f of features) {
    const p = f.params ?? params.get(f.id);
    const ids = new Set<string>();
    for (const id of [f.sketchId, p?.pathSketchId, p?.secondSketchId,
      ...(p?.profileSketchIds ?? []), ...(p?.guideSketchIds ?? []), ...(f.parents ?? [])]) {
      if (!id || !available.has(id)) continue;
      ids.add(id);
      consumed.add(id);
    }
    if (ids.size) children.set(f.id, [...ids]);
  }
  return { children, consumed };
}
