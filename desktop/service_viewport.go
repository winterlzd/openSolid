package main

import (
	"context"
	"fmt"
	"math"
	"weak"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// These budgets apply to resident display geometry. The CAD model, solver,
// driver and window backing stores have separate lifetimes.
type ViewportPolicy struct {
	Lightweight bool `json:"lightweight"`
	MemoryMiB   int  `json:"memoryMiB"`
	GPUMiB      int  `json:"gpuMiB"`
}

type ViewportBody struct {
	Index       int      `json:"index"`
	Min         cad.Vec3 `json:"min"`
	Max         cad.Vec3 `json:"max"`
	MemoryBytes int64    `json:"memoryBytes"`
	GPUBytes    int64    `json:"gpuBytes"`
}

type ViewportRequest struct {
	Component string `json:"component"`
	Index     int    `json:"index"`
	BodyID    string `json:"bodyId"`
}

// Reopening a large archive or reselecting an evicted solid can repeat a
// costly index build. Keep one packed buffer without pinning a kernel mesh.
type packedViewport struct {
	source weak.Pointer[cad.Tessellation]
	data   []byte
}

func (s *Solid) ConfigureViewport(p ViewportPolicy) error {
	if p.MemoryMiB < 64 || p.MemoryMiB > 4096 || p.GPUMiB < 32 || p.GPUMiB > 2048 {
		return fmt.Errorf("视口几何预算超出范围")
	}
	s.mu.Lock()
	s.viewport = p
	s.lastPacked = packedViewport{}
	s.mu.Unlock()
	return nil
}

func (s *Solid) viewportPolicy() ViewportPolicy {
	if s.viewport.MemoryMiB == 0 {
		return ViewportPolicy{MemoryMiB: 512, GPUMiB: 256}
	}
	return s.viewport
}

// Estimate the source arrays, CPU topology/BVH, triangle attributes, edge
// buffers and silhouettes. Shared instances are counted once per source.
func viewportCost(t *cad.Tessellation) (memory, gpu int64) {
	triangles, segments := int64(len(t.Positions)/9), int64(len(t.Edges)/6)
	var samples int64
	for _, e := range t.EdgeGroups {
		samples += int64(len(e.Points))
	}
	gpu = 4096 + triangles*192 + segments*80
	memory = gpu + 4096 + triangles*304 + segments*384 + int64(len(t.FaceGroups)+len(t.EdgeGroups))*512 + samples*128
	return
}

type displaySize struct {
	Sources     int   `json:"sources"`
	Triangles   int   `json:"triangles"`
	MemoryBytes int64 `json:"memoryBytes"`
	GPUBytes    int64 `json:"gpuBytes"`
}

func (size *displaySize) add(set []*cad.Tessellation) {
	for _, t := range set {
		if t == nil {
			continue
		}
		memory, gpu := viewportCost(t)
		size.Sources++
		size.Triangles += t.Triangles
		size.MemoryBytes += memory
		size.GPUBytes += gpu
	}
}

func (s *Solid) pageGeometry(size displaySize, assembly bool) bool {
	p := s.viewportPolicy()
	return (s.gui || s.viewport.MemoryMiB != 0) && (assembly && p.Lightweight || size.Sources >= 64 || size.Triangles >= 32768 || size.MemoryBytes > int64(p.MemoryMiB)<<20 || size.GPUBytes > int64(p.GPUMiB)<<20)
}

func assemblySize(instances []*cad.ResolvedComponent) (size displaySize) {
	seen := make(snapshotGeometry)
	for _, rc := range instances {
		if rc != nil && rc.Comp != nil && !rc.Comp.Suppressed && seen.source(rc.Comp.ID, rc.LocalTess) == "" {
			size.add(rc.LocalTess)
		}
	}
	return
}

func viewportManifest(set []*cad.Tessellation) []BodyView {
	out := make([]BodyView, 0, len(set))
	for i, t := range set {
		if t == nil {
			continue
		}
		info := &ViewportBody{Index: i}
		info.MemoryBytes, info.GPUBytes = viewportCost(t)
		for j := 0; j+2 < len(t.Positions); j += 3 {
			x, y, z := t.Positions[j], t.Positions[j+1], t.Positions[j+2]
			if j == 0 {
				info.Min = cad.V3(x, y, z)
				info.Max = info.Min
				continue
			}
			info.Min = cad.V3(math.Min(info.Min.X, x), math.Min(info.Min.Y, y), math.Min(info.Min.Z, z))
			info.Max = cad.V3(math.Max(info.Max.X, x), math.Max(info.Max.Y, y), math.Max(info.Max.Z, z))
		}
		b := BodyView{ID: t.BodyID, Name: fmt.Sprintf("实体%d", i+1), Volume: t.Volume, Area: t.Area, Triangles: t.Triangles, Deferred: info, Positions: []float64{}, Normals: []float64{}, Edges: []float64{}}
		for _, face := range t.FaceGroups {
			if face.FeatureID != "" {
				b.FeatureID = face.FeatureID
				break
			}
		}
		out = append(out, b)
	}
	return out
}

// Geometry belongs to one immutable body revision. Never resolve by name,
// fall back to another component or expose tessellation data through MCP.
func (s *Solid) ViewportPage(ctx context.Context, docID string, bodyRev int, requests []ViewportRequest) ([]BodyView, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if len(requests) == 0 || len(requests) > 16 {
		return nil, fmt.Errorf("每次可加载 1 至 16 个实体")
	}
	s.mu.Lock()
	t := s.ws.activeTab()
	if t == nil || t.id != docID || t.bodyRev != bodyRev {
		s.mu.Unlock()
		return nil, fmt.Errorf("视口版本已过期")
	}
	policy := s.viewportPolicy()
	cache := s.lastPacked
	var page []*cad.Tessellation
	var size displaySize
	for _, r := range requests {
		if err := ctx.Err(); err != nil {
			s.mu.Unlock()
			return nil, err
		}
		var set []*cad.Tessellation
		if t.kind == DocKindPart && r.Component == "" && t.partBuild != nil {
			set = t.partBuild.BodyTess
		}
		if t.kind == DocKindAssembly && t.asmBuild != nil && r.Component != "" {
			rc := t.asmBuild.ByID[r.Component]
			if rc == nil {
				for _, leaf := range t.asmBuild.Components {
					if leaf.Comp.ID == r.Component {
						rc = leaf
						break
					}
				}
			}
			if rc != nil && !rc.Comp.Suppressed {
				set = rc.LocalTess
			}
		}
		if r.Index < 0 || r.Index >= len(set) || set[r.Index] == nil || set[r.Index].BodyID != r.BodyID {
			s.mu.Unlock()
			return nil, fmt.Errorf("找不到指定的视口实体")
		}
		page = append(page, set[r.Index])
		size.add(set[r.Index : r.Index+1])
	}
	s.mu.Unlock()
	if size.MemoryBytes > int64(policy.MemoryMiB)<<20 || size.GPUBytes > int64(policy.GPUMiB)<<20 {
		return nil, fmt.Errorf("几何数据超过视口预算，请在性能选项中提高预算")
	}
	bodies := tessellationsToBodyViews(page)
	var next packedViewport
	for i, m := range page {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if m.Triangles >= 32768 {
			packed := cache.data
			if cache.source.Value() != m {
				packed = exchange.ViewportTrianglesContext(ctx, m)
				if packed != nil && cap(packed) <= min(16, policy.MemoryMiB/8)<<20 {
					next = packedViewport{weak.Make(m), packed}
				}
			}
			if packed != nil {
				bodies[i].IndexedTriangles = packed
				bodies[i].Positions, bodies[i].Normals = []float64{}, []float64{}
			}
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if s.ws.activeTab() != t || t.bodyRev != bodyRev || s.viewportPolicy() != policy {
		return nil, fmt.Errorf("视口版本已过期")
	}
	if next.data != nil {
		s.lastPacked = next
	}
	return bodies, nil
}
