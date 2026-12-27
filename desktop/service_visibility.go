package main

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// VisibilityRay uses the current camera's world coordinates. Hidden selects
// the group to reveal. Editing requires the same document and revision.
type VisibilityRay struct {
	DocID     string   `json:"docId"`
	Revision  int      `json:"revision"`
	Origin    cad.Vec3 `json:"origin"`
	Direction cad.Vec3 `json:"direction"`
	Hidden    bool     `json:"hidden"`
}

type visibilityHit struct {
	Kind     string  `json:"kind"`
	ID       string  `json:"id"`
	Distance float64 `json:"distance"`
	Pattern  bool    `json:"pattern,omitempty"`
}

// Hit-test the local meshes directly, including unloaded viewport pages.
// Rigid instances transform one ray each and never allocate world triangles.
func (s *Solid) visibilityHitLocked(ctx context.Context, t *docTab, q VisibilityRay) (*visibilityHit, error) {
	scale := max(math.Abs(q.Direction.X), math.Abs(q.Direction.Y), math.Abs(q.Direction.Z))
	if !(scale > 0) || math.IsInf(scale, 0) || math.IsNaN(q.Origin.Len()) || math.IsInf(q.Origin.Len(), 0) {
		return nil, fmt.Errorf("需要有限的射线起点和非零方向")
	}
	dir := cad.V3(q.Direction.X/scale, q.Direction.Y/scale, q.Direction.Z/scale).Unit()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	isolation := t.activeIsolation()
	hit := visibilityHit{Distance: math.Inf(1)}
	test := func(mesh *cad.Mesh, origin, ray cad.Vec3, kind, id string, pattern bool) error {
		if isolation != nil && isolation.Mode == "hidden" {
			if _, keep := slices.BinarySearch(isolation.IDs, id); !keep {
				return nil
			}
		}
		if d, ok, err := mesh.NearestRayHit(ctx, origin, ray, hit.Distance); err != nil {
			return err
		} else if ok {
			hit = visibilityHit{kind, id, d, pattern}
		}
		return nil
	}
	switch {
	case t.kind == DocKindPart && t.partBuild != nil && t.partDoc != nil:
		b := t.partBuild
		for i, body := range b.Bodies {
			id := fmt.Sprintf("body%d", i+1)
			if i < len(b.BodyTess) && b.BodyTess[i] != nil && b.BodyTess[i].BodyID != "" {
				id = b.BodyTess[i].BodyID
			}
			if t.hiddenIDs["body:"+id] == q.Hidden {
				if err := test(body, q.Origin, dir, "body", id, false); err != nil {
					return nil, err
				}
			}
		}
		for _, surf := range b.Surfaces {
			if surf.ConsumedBy != "" {
				continue
			}
			if _, hidden := surfaceIdentity(t.partDoc, surf.ID); hidden == q.Hidden {
				if err := test(b.Effects[surf.ID], q.Origin, dir, "surface", surf.ID, false); err != nil {
					return nil, err
				}
			}
		}
	case t.kind == DocKindAssembly && t.asmDoc != nil && t.asmBuild != nil:
		// This also accounts for flexible members, nested occurrences and
		// the current exploded factor. Only a top-level owner is editable.
		view := s.assemblySnapshotLocked(t, true).Assembly
		roots := make(map[string]*ComponentView, len(view.Components))
		leaves := make(map[string]*ComponentView, len(view.Leaves))
		for i := range view.Components {
			c := &view.Components[i]
			roots[c.ID] = c
		}
		for i := range view.Leaves {
			c := &view.Leaves[i]
			leaves[c.ID] = c
		}
		for _, rc := range t.asmBuild.Components {
			if rc == nil || rc.Comp == nil {
				continue
			}
			c := roots[rc.Comp.ID]
			root := c
			if c == nil {
				c = leaves[rc.Comp.ID]
				if c != nil {
					root = roots[c.OwnerID]
				}
			}
			if root == nil || c == nil || c.Suppressed || root.Suppressed || root.Hidden != q.Hidden || c.Hidden != q.Hidden {
				continue
			}
			// Explode steps translate the assembled world bounds. For a
			// pose override use the exact local test without this shortcut.
			if len(rc.WorldMeshes) > 0 && rc.Comp.Pose.Normalized() == c.Pose && c.DisplayPose.Rot == c.Pose.Rot {
				offset := c.DisplayPose.Pos.Sub(c.Pose.Pos)
				if !rayMeetsBounds(q.Origin.Sub(offset), dir, rc.BoundsMin, rc.BoundsMax, hit.Distance) {
					continue
				}
			}
			inv := c.DisplayPose.Inverse()
			local := inv.Rot.Rotate(q.Origin).Add(inv.Pos)
			ray := inv.Rot.Rotate(dir)
			for _, mesh := range rc.LocalMeshes {
				if err := test(mesh, local, ray, "component", root.ID, root.PatternID != ""); err != nil {
					return nil, err
				}
			}
		}
	default:
		return nil, fmt.Errorf("此操作需要零件或装配体")
	}
	if hit.Kind == "" {
		return nil, nil
	}
	return &hit, nil
}

// Conservative slab test. Pad the box for the tolerance on triangle edges.
func rayMeetsBounds(origin, dir, lo, hi cad.Vec3, limit float64) bool {
	pad := max(1., hi.Sub(lo).Len()) * 3e-6
	start := 0.
	slab := func(x, d, a, b float64) bool {
		a, b = a-pad, b+pad
		if d == 0 {
			return x >= a && x <= b
		}
		near, far := (a-x)/d, (b-x)/d
		if near > far {
			near, far = far, near
		}
		start = max(start, near)
		limit = min(limit, far)
		return start <= limit
	}
	return slab(origin.X, dir.X, lo.X, hi.X) && slab(origin.Y, dir.Y, lo.Y, hi.Y) && slab(origin.Z, dir.Z, lo.Z, hi.Z)
}

// SetVisibleAt applies a single guarded display edit. A miss is read-only.
func (s *Solid) SetVisibleAt(ctx context.Context, q VisibilityRay) (*Snapshot, error) {
	s.mu.Lock()
	t := s.ws.activeTab()
	if t == nil || q.DocID == "" || q.DocID != t.id || q.Revision != t.rev || t.editID != "" || t.edit3DID != "" || t.asmDrag != nil || s.dragPreview != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("当前文档或编辑状态已变化，请重试")
	}
	if t.activeIsolation() != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("请先退出孤立，再更改可见性")
	}
	hit, err := s.visibilityHitLocked(ctx, t, q)
	if err == nil {
		err = ctx.Err()
	}
	if err != nil || hit == nil {
		s.mu.Unlock()
		return nil, err
	}
	if hit.Pattern {
		s.mu.Unlock()
		return nil, fmt.Errorf("请从源零部件调整阵列的显示状态")
	}
	state := s.setVisibleLocked(hit.Kind, hit.ID, q.Hidden)
	return &state, nil
}

// A direct occurrence owns the same component as the resolved model. A
// visibility-only change leaves its geometry and mate solution unchanged.
// Nested and patterned components carry composed appearance copies.
func (s *Solid) refreshVisibilityLocked(t *docTab, c *cad.AssemblyComponent) int {
	if c.EmbeddedAssembly == nil && len(t.asmDoc.Patterns) == 0 && len(t.asmDoc.Features) == 0 && t.asmBuild != nil {
		if rc := t.asmBuild.ByID[c.ID]; rc != nil && rc.Comp == c && rc.SubBuild == nil && rc.OwnerID == "" && !rc.IsPattern {
			s.propagateAssemblyUpdateLocked(t.id, t.path)
			return t.bodyRev
		}
	}
	s.rebuildTabLocked(t)
	return 0
}

func (t *docTab) hiddenSolidOrdinals() []uint32 {
	if t.partBuild == nil || len(t.hiddenIDs) == 0 {
		return nil
	}
	var ids []uint32
	for i := range t.partBuild.Bodies {
		if t.hiddenIDs[fmt.Sprintf("body:body%d", i+1)] {
			ids = append(ids, uint32(i+1))
		}
	}
	return ids
}
