import type { AssemblyView, ComponentView, Snapshot, ViewIsolation } from "./mygo";

// Apply a temporary mask to the viewport only. Keep sources in the lookup
// table even when the selected occurrence borrows a hidden owner's shape.
export function isolationAssembly(asm: AssemblyView, isolation?: ViewIsolation): AssemblyView {
  if (!isolation) return asm;
  const keep = new Set(isolation.ids);
  const display = (c: ComponentView): ComponentView => {
    if (c.hidden || c.suppressed || keep.has(c.ownerId || c.id)) return c;
    switch (isolation.mode) {
      case "hidden": return { ...c, hidden: true };
      case "wire": return { ...c, displayStyle: "wire" };
      case "transparent": return { ...c, displayStyle: "shaded", transparent: true };
      default: return c;
    }
  };
  return { ...asm, components: asm.components.map(display), leaves: asm.leaves?.map(display) };
}

export function hiddenIsolation(s: Snapshot) {
  return s.isolation?.mode === "hidden" ? new Set(s.isolation.ids) : undefined;
}

// A context-click on one of the selected items preserves a multi-selection.
// A click on a different item starts a new selection. Never include a saved
// hidden or suppressed component in the isolation.
export function isolationTargets(s: Snapshot, clicked: string, selected: string[]): string[] {
  const visible = s.assembly
    ? s.assembly.components.filter(c => !c.hidden && !c.suppressed).map(c => c.id)
    : (s.bodies ?? []).filter(b => !b.hidden).map(b => b.id);
  if (!visible.includes(clicked)) return [];
  const ids = new Set(selected);
  const chosen = ids.has(clicked) ? visible.filter(id => ids.has(id)) : [clicked];
  return chosen.length < visible.length ? chosen : [];
}
