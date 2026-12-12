import type { Vec3 } from "./mygo";

type Boundary = {a?:Vec3; b?:Vec3; start?:Vec3; end?:Vec3; closed?:boolean; curveKind?:string};

// Only endpoints of open topological edges are vertex candidates. Treating
// every triangle vertex as a corner makes a finely tessellated circle almost
// impossible to select. Both parts and assembly components use this set.
export function boundaryVertices(edges: readonly Boundary[]): Vec3[] {
  const points = new Map<string,Vec3>();
  for (const e of edges) {
    if (e.closed || e.curveKind === "circle") continue;
    const a = e.a ?? e.start, b = e.b ?? e.end;
    if (!a || !b || Math.hypot(a.x-b.x,a.y-b.y,a.z-b.z) < 1e-8) continue;
    for (const p of [a,b]) {
      const key = [p.x,p.y,p.z].map(v => Math.round(v * 1e7)).join("/");
      if (!points.has(key)) points.set(key,p);
    }
  }
  return Array.from(points.values());
}
