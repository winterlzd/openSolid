package cad

import (
	"archive/zip"
	"bufio"
	"cmp"
	"fmt"
	"io"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

// InterferenceOptions controls assembly interference detection.
type InterferenceOptions struct {
	IncludeCoincidence bool    `json:"includeCoincidence,omitempty"`
	VolumeTol          float64 `json:"volumeTol,omitempty"` // default 1e-3 mm^3
}

// InterferenceItem reports one interfering or coincident component pair.
type InterferenceItem struct {
	CompA    string        `json:"compA"`
	CompB    string        `json:"compB"`
	NameA    string        `json:"nameA"`
	NameB    string        `json:"nameB"`
	Severity string        `json:"severity"` // "interference" | "coincident"
	Volume   float64       `json:"volume"`
	Centroid Vec3          `json:"centroid"`
	Mesh     *Tessellation `json:"mesh,omitempty"` // visual overlap volume
}

// InterferenceResult aggregates all detected interferences across an assembly.
type InterferenceResult struct {
	HasInterference bool               `json:"hasInterference"`
	TotalVolume     float64            `json:"totalVolume"`
	Pairs           []InterferenceItem `json:"pairs"`
	Summary         string             `json:"summary"`
}

// DetectInterference runs AABB broadphase + watertight boolean Intersect narrowphase
// across all active components (including patterned instances).
func DetectInterference(asm *AssemblyDoc, res *AssemblyBuildResult, opts InterferenceOptions) InterferenceResult {
	out := InterferenceResult{
		Pairs: []InterferenceItem{},
	}
	if res == nil || len(res.Components) < 2 {
		out.Summary = "无干涉"
		return out
	}
	volTol := opts.VolumeTol
	if volTol <= 0 {
		volTol = 1e-3
	}

	active := make([]*ResolvedComponent, 0, len(res.Components))
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || len(rc.WorldMeshes) == 0 {
			continue
		}
		active = append(active, rc)
	}

	pad := 1e-4
	if opts.IncludeCoincidence {
		pad = 1e-2
	}

	for i, j := range interferenceCandidates(active, pad) {
		a, b := active[i], active[j]

		overlapMesh := NewMesh()
		var overlapVol float64
		for _, mA := range a.WorldMeshes {
			if mA == nil || len(mA.Tris) == 0 {
				continue
			}
			minA, maxA := mA.Bounds()
			for _, mB := range b.WorldMeshes {
				if mB == nil || len(mB.Tris) == 0 {
					continue
				}
				minB, maxB := mB.Bounds()
				if !boundsOverlapPad(minA, maxA, minB, maxB, pad) {
					continue
				}
				inter := Intersect(mA, mB)
				if inter != nil && len(inter.Tris) > 0 {
					v := inter.Volume()
					if v > 0 {
						if isSpuriousCylinderChordOverlap(mA, mB, inter) {
							continue
						}
						overlapVol += v
						overlapMesh.Append(inter)
					}
				}
			}
		}

		if overlapVol > volTol {
			item := InterferenceItem{
				CompA:    a.Comp.ID,
				CompB:    b.Comp.ID,
				NameA:    a.Comp.Name,
				NameB:    b.Comp.Name,
				Severity: "interference",
				Volume:   overlapVol,
				Centroid: overlapMesh.CenterOfMass(),
				Mesh:     overlapMesh.BuildTessellation(fmt.Sprintf("inter_%s_%s", a.Comp.ID, b.Comp.ID)),
			}
			out.Pairs = append(out.Pairs, item)
			out.TotalVolume += overlapVol
		} else if opts.IncludeCoincidence {
			if touchPt, touching := checkMeshesTouching(a.WorldMeshes, b.WorldMeshes, 1e-2); touching {
				out.Pairs = append(out.Pairs, InterferenceItem{
					CompA:    a.Comp.ID,
					CompB:    b.Comp.ID,
					NameA:    a.Comp.Name,
					NameB:    b.Comp.Name,
					Severity: "coincident",
					Volume:   0,
					Centroid: touchPt,
				})
			}
		}
	}

	sort.Slice(out.Pairs, func(i, j int) bool {
		if out.Pairs[i].Severity != out.Pairs[j].Severity {
			return out.Pairs[i].Severity == "interference"
		}
		return out.Pairs[i].Volume > out.Pairs[j].Volume
	})

	out.HasInterference = len(out.Pairs) > 0
	if !out.HasInterference {
		out.Summary = "无干涉"
	} else {
		interCount := 0
		coincCount := 0
		for _, p := range out.Pairs {
			if p.Severity == "interference" {
				interCount++
			} else {
				coincCount++
			}
		}
		if coincCount > 0 && interCount > 0 {
			out.Summary = fmt.Sprintf("检测到 %d 处干涉（总体积 %.3f mm³）及 %d 处重合接触", interCount, out.TotalVolume, coincCount)
		} else if interCount > 0 {
			out.Summary = fmt.Sprintf("检测到 %d 处干涉（总体积 %.3f mm³）", interCount, out.TotalVolume)
		} else {
			out.Summary = fmt.Sprintf("检测到 %d 处重合接触", coincCount)
		}
	}
	return out
}

// Index the axis with the largest extent relative to the average part.
// Prefix maxima keep long parts visible even when many shorter ones end
// before the query. Yield in document order to preserve pair and sum order.
func interferenceCandidates(active []*ResolvedComponent, pad float64) func(func(int, int) bool) {
	return func(yield func(int, int) bool) {
		type interval struct {
			lo, hi float64
			index  int
		}
		var spans []interval
		coord := func(v Vec3, k int) float64 { return [3]float64{v.X, v.Y, v.Z}[k] }
		axis := 0
		if len(active) >= 64 {
			best := 0.0
			for k := range 3 {
				lo, hi, total := math.Inf(1), math.Inf(-1), 0.0
				for _, rc := range active {
					x, y := coord(rc.BoundsMin, k), coord(rc.BoundsMax, k)
					lo, hi, total = min(lo, x), max(hi, y), total+y-x+pad
				}
				if score := (hi - lo) / total; score > best {
					best, axis = score, k
				}
			}
			spans = make([]interval, len(active))
			for i, rc := range active {
				spans[i] = interval{coord(rc.BoundsMin, axis), coord(rc.BoundsMax, axis) + pad, i}
			}
			slices.SortFunc(spans, func(a, b interval) int { return cmp.Compare(a.lo, b.lo) })
			for i := 1; i < len(spans); i++ {
				spans[i].hi = max(spans[i].hi, spans[i-1].hi)
			}
		}
		var hits []int
		for i, a := range active {
			lo, hi := coord(a.BoundsMin, axis), coord(a.BoundsMax, axis)+pad
			start, end := 0, len(spans)
			if spans != nil {
				start = sort.Search(len(spans), func(k int) bool { return spans[k].hi >= lo })
				end = sort.Search(len(spans), func(k int) bool { return spans[k].lo > hi })
			}
			if spans == nil || end-start >= len(active)-i-1 {
				for j := i + 1; j < len(active); j++ {
					b := active[j]
					if boundsOverlapPad(a.BoundsMin, a.BoundsMax, b.BoundsMin, b.BoundsMax, pad) && !yield(i, j) {
						return
					}
				}
				continue
			}
			hits = hits[:0]
			for _, span := range spans[start:end] {
				j := span.index
				if j <= i {
					continue
				}
				b := active[j]
				if boundsOverlapPad(a.BoundsMin, a.BoundsMax, b.BoundsMin, b.BoundsMax, pad) {
					hits = append(hits, j)
				}
			}
			slices.Sort(hits)
			for _, j := range hits {
				if !yield(i, j) {
					return
				}
			}
		}
	}
}

func boundsOverlapPad(minA, maxA, minB, maxB Vec3, pad float64) bool {
	return maxA.X+pad >= minB.X && maxB.X+pad >= minA.X &&
		maxA.Y+pad >= minB.Y && maxB.Y+pad >= minA.Y &&
		maxA.Z+pad >= minB.Z && maxB.Z+pad >= minA.Z
}

type cylFaceInfo struct {
	origin  Vec3
	axis    Vec3
	radius  float64
	outer   bool // true for shaft (outward normal), false for bore/hole (inward normal)
	sagitta float64
}

func extractCylinderFaceInfos(m *Mesh) []cylFaceInfo {
	if m == nil || len(m.Faces) == 0 || len(m.FaceIDs) != len(m.Tris) {
		return nil
	}
	var out []cylFaceInfo
	for fid, sf := range m.Faces {
		if sf.Kind != SurfaceCylinder || sf.Radius <= 1e-6 {
			continue
		}
		axis := sf.Normal.Unit()
		if axis.Len() < 0.5 {
			continue
		}
		minMidR := sf.Radius
		var senseSum float64
		count := 0
		for ti, t := range m.Tris {
			if m.FaceIDs[ti] != fid {
				continue
			}
			a, b, c := m.Verts[t[0]], m.Verts[t[1]], m.Verts[t[2]]
			fn := b.Sub(a).Cross(c.Sub(a))
			cent := a.Add(b).Add(c).Scale(1.0 / 3.0)
			rel := cent.Sub(sf.Origin)
			radVec := rel.Sub(axis.Scale(rel.Dot(axis)))
			senseSum += fn.Dot(radVec)
			count++
			// Check edge midpoints to capture exact polygon-chord minimum radius R*cos(pi/N).
			mids := [3]Vec3{a.Add(b).Scale(0.5), b.Add(c).Scale(0.5), c.Add(a).Scale(0.5)}
			for _, mp := range mids {
				mr := mp.Sub(sf.Origin)
				rPerp := mr.Sub(axis.Scale(mr.Dot(axis))).Len()
				if rPerp < minMidR {
					minMidR = rPerp
				}
			}
		}
		if count == 0 {
			continue
		}
		sag := sf.Radius - minMidR
		if sag < 0 {
			sag = 0
		}
		out = append(out, cylFaceInfo{
			origin:  sf.Origin,
			axis:    axis,
			radius:  sf.Radius,
			outer:   senseSum >= 0,
			sagitta: sag,
		})
	}
	return out
}

// isSpuriousCylinderChordOverlap returns true when the boolean overlap mesh between mA and mB
// is purely a thin polygon-chord discretization sliver along matched coaxial equal-radius
// shaft-in-bore cylindrical faces (e.g. a rotated Ø20 shaft inside a Ø20 bore).
func isSpuriousCylinderChordOverlap(mA, mB, inter *Mesh) bool {
	if inter == nil || len(inter.Verts) == 0 {
		return false
	}
	cylsA := extractCylinderFaceInfos(mA)
	cylsB := extractCylinderFaceInfos(mB)
	if len(cylsA) == 0 || len(cylsB) == 0 {
		return false
	}

	type matchedCyl struct {
		origin Vec3
		axis   Vec3
		radius float64
		tol    float64
	}
	var matched []matchedCyl
	for _, ca := range cylsA {
		for _, cb := range cylsB {
			// Require opposing radial senses (shaft vs bore), parallel axes, coaxial centers, equal radii.
			if ca.outer == cb.outer {
				continue
			}
			if math.Abs(ca.axis.Dot(cb.axis)) < 1.0-1e-4 {
				continue
			}
			if math.Abs(ca.radius-cb.radius) > 1e-3 {
				continue
			}
			d := cb.origin.Sub(ca.origin)
			axisDist := d.Sub(ca.axis.Scale(d.Dot(ca.axis))).Len()
			if axisDist > 1e-3 {
				continue
			}
			sag := math.Max(ca.sagitta, cb.sagitta)
			// Guard against coarse fallback if sagitta was tiny; cap at reasonable 32-gon sagitta.
			if sag < 1e-4 {
				sag = ca.radius * (1.0 - math.Cos(math.Pi/32.0))
			}
			matched = append(matched, matchedCyl{
				origin: ca.origin,
				axis:   ca.axis,
				radius: 0.5 * (ca.radius + cb.radius),
				tol:    sag*1.35 + 1e-3,
			})
		}
	}
	if len(matched) == 0 {
		return false
	}

	// Every vertex of the overlap mesh must lie within the thin chordal shell of a matched coaxial cylinder pair.
	for _, v := range inter.Verts {
		inShell := false
		for _, mc := range matched {
			rel := v.Sub(mc.origin)
			r := rel.Sub(mc.axis.Scale(rel.Dot(mc.axis))).Len()
			if math.Abs(r-mc.radius) <= mc.tol {
				inShell = true
				break
			}
		}
		if !inShell {
			return false
		}
	}
	return true
}

// checkMeshesTouching checks whether any triangles between meshesA and meshesB lie
// within distance tol (coplanar face contact or vertex/edge touching).
func checkMeshesTouching(meshesA, meshesB []*Mesh, tol float64) (Vec3, bool) {
	for _, mA := range meshesA {
		if mA == nil || len(mA.Tris) == 0 {
			continue
		}
		minA, maxA := mA.Bounds()
		for _, mB := range meshesB {
			if mB == nil || len(mB.Tris) == 0 {
				continue
			}
			minB, maxB := mB.Bounds()
			if !boundsOverlapPad(minA, maxA, minB, maxB, tol) {
				continue
			}
			tree := newFacetTree(mB)
			for _, tA := range mA.Tris {
				a0, a1, a2 := mA.Verts[tA[0]], mA.Verts[tA[1]], mA.Verts[tA[2]]
				aMin, aMax := triBounds(a0, a1, a2)
				var pt Vec3
				if tree.near(aMin, aMax, &tol, func(tB Tri) bool {
					var ok bool
					pt, ok = trisWithinTol(a0, a1, a2, mB.Verts[tB[0]], mB.Verts[tB[1]], mB.Verts[tB[2]], tol)
					return ok
				}) {
					return pt, true
				}
			}
		}
	}
	return Vec3{}, false
}

func triBounds(a, b, c Vec3) (Vec3, Vec3) {
	return V3(math.Min(a.X, math.Min(b.X, c.X)), math.Min(a.Y, math.Min(b.Y, c.Y)), math.Min(a.Z, math.Min(b.Z, c.Z))),
		V3(math.Max(a.X, math.Max(b.X, c.X)), math.Max(a.Y, math.Max(b.Y, c.Y)), math.Max(a.Z, math.Max(b.Z, c.Z)))
}

func trisWithinTol(a0, a1, a2, b0, b1, b2 Vec3, tol float64) (Vec3, bool) {
	if p, ok := facetPiercing(a0, a1, a2, b0, b1, b2); ok {
		return p, true
	}
	if p, ok := facetPiercing(b0, b1, b2, a0, a1, a2); ok {
		return p, true
	}
	// Check vertices of A against triangle B, and vertices of B against triangle A.
	ptsA := [4]Vec3{a0, a1, a2, a0.Add(a1).Add(a2).Scale(1.0 / 3.0)}
	ptsB := [4]Vec3{b0, b1, b2, b0.Add(b1).Add(b2).Scale(1.0 / 3.0)}
	for _, p := range ptsA {
		q := closestPointOnTri3D(p, b0, b1, b2)
		if p.Dist(q) <= tol {
			return p.Add(q).Scale(0.5), true
		}
	}
	for _, p := range ptsB {
		q := closestPointOnTri3D(p, a0, a1, a2)
		if p.Dist(q) <= tol {
			return p.Add(q).Scale(0.5), true
		}
	}
	// Check edge-edge pairs for crossing edges within tol.
	edgesA := [3][2]Vec3{{a0, a1}, {a1, a2}, {a2, a0}}
	edgesB := [3][2]Vec3{{b0, b1}, {b1, b2}, {b2, b0}}
	for _, ea := range edgesA {
		for _, eb := range edgesB {
			p1, p2 := closestPointsSegments(ea[0], ea[1], eb[0], eb[1])
			if p1.Dist(p2) <= tol {
				return p1.Add(p2).Scale(0.5), true
			}
		}
	}
	return Vec3{}, false
}

func closestPointOnTri3D(p, a, b, c Vec3) Vec3 {
	ab := b.Sub(a)
	ac := c.Sub(a)
	ap := p.Sub(a)
	d1 := ab.Dot(ap)
	d2 := ac.Dot(ap)
	if d1 <= 0 && d2 <= 0 {
		return a
	}
	bp := p.Sub(b)
	d3 := ab.Dot(bp)
	d4 := ac.Dot(bp)
	if d3 >= 0 && d4 <= d3 {
		return b
	}
	vc := d1*d4 - d3*d2
	if vc <= 0 && d1 >= 0 && d3 <= 0 {
		v := d1 / (d1 - d3)
		return a.Add(ab.Scale(v))
	}
	cp := p.Sub(c)
	d5 := ab.Dot(cp)
	d6 := ac.Dot(cp)
	if d6 >= 0 && d5 <= d6 {
		return c
	}
	vb := d5*d2 - d1*d6
	if vb <= 0 && d2 >= 0 && d6 <= 0 {
		w := d2 / (d2 - d6)
		return a.Add(ac.Scale(w))
	}
	va := d3*d6 - d5*d4
	if va <= 0 && (d4-d3) >= 0 && (d5-d6) >= 0 {
		w := (d4 - d3) / ((d4 - d3) + (d5 - d6))
		return b.Add(c.Sub(b).Scale(w))
	}
	denom := 1.0 / (va + vb + vc)
	v := vb * denom
	w := vc * denom
	return a.Add(ab.Scale(v)).Add(ac.Scale(w))
}

// ComponentMassItem holds per-component mass properties inside an AssemblyMassResult.
type ComponentMassItem struct {
	ComponentID  string  `json:"componentId"`
	Name         string  `json:"name"`
	PartName     string  `json:"partName"`
	Material     string  `json:"material,omitempty"`
	Density      float64 `json:"density"`
	Volume       float64 `json:"volume"`
	Area         float64 `json:"area"`
	Mass         float64 `json:"mass"`
	CenterOfMass Vec3    `json:"centerOfMass"`
}

// AssemblyMassResult combines mass properties across all active assembly components
// using exact per-component densities and the parallel-axis theorem.
type AssemblyMassResult struct {
	MassPropertiesResult
	ComponentCount int                 `json:"componentCount"`
	Components     []ComponentMassItem `json:"components"`
}

// ComputeAssemblyMassProperties evaluates total volume, area, mass, weighted center of mass,
// and parallel-axis-shifted inertia tensor across all active components & pattern instances.
func ComputeAssemblyMassProperties(asm *AssemblyDoc, res *AssemblyBuildResult) AssemblyMassResult {
	out := AssemblyMassResult{
		Components: []ComponentMassItem{},
	}
	if res == nil {
		return out
	}

	var totalVol, totalArea, totalMass float64
	hasBounds := false
	var bMin, bMax Vec3
	compMPs := make([]MassPropertiesResult, 0, len(res.Components))

	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || len(rc.WorldMeshes) == 0 {
			continue
		}
		dens := effectiveDensity(rc.Comp.Density)
		mp := ComputeMassProperties(rc.WorldMeshes, dens)
		out.Components = append(out.Components, ComponentMassItem{
			ComponentID:  rc.Comp.ID,
			Name:         rc.Comp.Name,
			PartName:     rc.Comp.PartName,
			Material:     rc.Comp.Material,
			Density:      dens,
			Volume:       mp.Volume,
			Area:         mp.Area,
			Mass:         mp.Mass,
			CenterOfMass: mp.CenterOfMass,
		})
		totalVol += mp.Volume
		totalArea += mp.Area
		totalMass += mp.Mass
		if mp.Mass > 0 {
			compMPs = append(compMPs, mp)
		}

		if !hasBounds {
			bMin, bMax = mp.BoundsMin, mp.BoundsMax
			hasBounds = true
		} else {
			bMin = V3(math.Min(bMin.X, mp.BoundsMin.X), math.Min(bMin.Y, mp.BoundsMin.Y), math.Min(bMin.Z, mp.BoundsMin.Z))
			bMax = V3(math.Max(bMax.X, mp.BoundsMax.X), math.Max(bMax.Y, mp.BoundsMax.Y), math.Max(bMax.Z, mp.BoundsMax.Z))
		}
	}

	out.ComponentCount = len(out.Components)
	out.Volume = totalVol
	out.Area = totalArea
	out.Mass = totalMass
	out.BoundsMin = bMin
	out.BoundsMax = bMax

	if totalVol > 1e-12 {
		out.Density = totalMass / (totalVol * 1e-9)
	}
	if totalMass > 0 && len(compMPs) > 0 {
		// Compute assembly COM relative to an anchor to preserve precision far from origin.
		anchor := compMPs[0].CenterOfMass
		var comOffset Vec3
		for _, mp := range compMPs {
			comOffset = comOffset.Add(mp.CenterOfMass.Sub(anchor).Scale(mp.Mass / totalMass))
		}
		com := anchor.Add(comOffset)
		out.CenterOfMass = com

		// Accumulate InertiaCOM directly via parallel-axis theorem without subtracting
		// large world-origin second moments, then shift to world origin.
		var iCOM InertiaTensor
		for _, mp := range compMPs {
			iCOM = addInertia(iCOM, shiftInertia(mp.InertiaCOM, mp.Mass, mp.CenterOfMass.Sub(com)))
		}
		out.InertiaCOM = iCOM
		out.InertiaOrig = shiftInertia(iCOM, totalMass, com)
	}
	return out
}

// AssemblySectionComponent holds the clipped tessellations and section cap triangles for one component.
type AssemblySectionComponent struct {
	ComponentID  string          `json:"componentId"`
	Name         string          `json:"name"`
	Color        string          `json:"color,omitempty"`
	BodyTess     []*Tessellation `json:"bodyTess"`
	CapPositions []float64       `json:"capPositions"`
	SectionArea  float64         `json:"sectionArea"`
}

// AssemblySectionResult holds the per-component section slice results across an assembly.
type AssemblySectionResult struct {
	CapNormal  Vec3                       `json:"capNormal"`
	TotalArea  float64                    `json:"totalArea"`
	Components []AssemblySectionComponent `json:"components"`
}

// AssemblySectionSlice slices every active component in the assembly with plane,
// preserving per-component IDs, colors, clipped bodies, and watertight caps.
func AssemblySectionSlice(asm *AssemblyDoc, res *AssemblyBuildResult, plane Plane) AssemblySectionResult {
	out := AssemblySectionResult{
		CapNormal:  plane.Normal(),
		Components: []AssemblySectionComponent{},
	}
	if res == nil {
		return out
	}
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.Hidden || len(rc.WorldMeshes) == 0 {
			continue
		}
		sec := SectionSlice(rc.WorldMeshes, plane)
		if len(sec.BodyTess) == 0 && len(sec.CapPositions) == 0 {
			continue
		}
		if sec.BodyTess == nil {
			sec.BodyTess = []*Tessellation{}
		}
		if sec.CapPositions == nil {
			sec.CapPositions = []float64{}
		}
		out.Components = append(out.Components, AssemblySectionComponent{
			ComponentID:  rc.Comp.ID,
			Name:         rc.Comp.Name,
			Color:        rc.Comp.Color,
			BodyTess:     sec.BodyTess,
			CapPositions: sec.CapPositions,
			SectionArea:  sec.SectionArea,
		})
		out.TotalArea += sec.SectionArea
	}
	return out
}

// collectExportMeshes gathers per-component world meshes (applying exploded pose when exploded==true).
type namedExportMesh struct {
	name string
	mesh *Mesh
}

func collectAssemblyExportMeshes(asm *AssemblyDoc, res *AssemblyBuildResult, exploded bool) []namedExportMesh {
	if res == nil {
		return nil
	}
	var out []namedExportMesh
	for _, rc := range res.Components {
		if rc == nil || rc.Comp == nil || rc.Comp.Suppressed || rc.Comp.Hidden {
			continue
		}
		var meshes []*Mesh
		if exploded && asm != nil && asm.ActiveExplodeID != "" {
			pose := asm.ExplodedPoseWithView(rc, asm.ActiveExplodeID, 1.0)
			mat := pose.ToMat4()
			for _, lm := range rc.LocalMeshes {
				if lm != nil && len(lm.Tris) > 0 {
					meshes = append(meshes, lm.Transform(mat))
				}
			}
		} else {
			meshes = rc.WorldMeshes
		}
		for bi, m := range meshes {
			if m == nil || len(m.Tris) == 0 {
				continue
			}
			label := rc.Comp.Name
			if label == "" {
				label = rc.Comp.ID
			}
			if len(meshes) > 1 {
				label = fmt.Sprintf("%s_Body%d", label, bi+1)
			}
			out = append(out, namedExportMesh{name: label, mesh: m})
		}
	}
	return out
}

// WriteAssemblySTL writes all visible transformed assembly component meshes into a binary STL.
func WriteAssemblySTL(w io.Writer, asm *AssemblyDoc, res *AssemblyBuildResult, exploded bool) error {
	items := collectAssemblyExportMeshes(asm, res, exploded)
	combined := NewMesh()
	for _, it := range items {
		combined.Append(it.mesh)
	}
	return combined.WriteSTL(w)
}

// WriteAssemblyOBJ writes all visible transformed assembly components in Wavefront OBJ format
// with one `o <InstanceName>` object group per component.
func WriteAssemblyOBJ(w io.Writer, asm *AssemblyDoc, res *AssemblyBuildResult, exploded bool) error {
	items := collectAssemblyExportMeshes(asm, res, exploded)
	bw := bufio.NewWriter(w)
	fmt.Fprintln(bw, "# openSolid Assembly Wavefront OBJ export (units: mm)")
	vOffset := 1
	nOffset := 1
	for _, it := range items {
		b := it.mesh
		safeName := strings.ReplaceAll(it.name, " ", "_")
		fmt.Fprintf(bw, "o %s\n", safeName)
		for _, v := range b.Verts {
			fmt.Fprintf(bw, "v %.6f %.6f %.6f\n", v.X, v.Y, v.Z)
		}
		norms := b.SmoothNormals()
		for _, n := range norms {
			fmt.Fprintf(bw, "vn %.6f %.6f %.6f\n", n.X, n.Y, n.Z)
		}
		for _, t := range b.Tris {
			i0, i1, i2 := t[0]+vOffset, t[1]+vOffset, t[2]+vOffset
			n0, n1, n2 := t[0]+nOffset, t[1]+nOffset, t[2]+nOffset
			fmt.Fprintf(bw, "f %d//%d %d//%d %d//%d\n", i0, n0, i1, n1, i2, n2)
		}
		vOffset += len(b.Verts)
		nOffset += len(norms)
	}
	return bw.Flush()
}

// WriteAssembly3MF writes an OPC 3MF ZIP archive with one named <object> per visible component.
func WriteAssembly3MF(w io.Writer, asm *AssemblyDoc, res *AssemblyBuildResult, exploded bool) error {
	items := collectAssemblyExportMeshes(asm, res, exploded)
	zw := zip.NewWriter(w)

	ct, err := zw.Create("[Content_Types].xml")
	if err != nil {
		return err
	}
	_, _ = io.WriteString(ct, `<?xml version="1.0" encoding="UTF-8"?>
<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">
  <Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>
  <Default Extension="model" ContentType="application/vnd.ms-package.3dmanufacturing-3dmodel+xml"/>
</Types>`)

	rels, err := zw.Create("_rels/.rels")
	if err != nil {
		return err
	}
	_, _ = io.WriteString(rels, `<?xml version="1.0" encoding="UTF-8"?>
<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">
  <Relationship Target="/3D/3dmodel.model" Id="rel0" Type="http://schemas.microsoft.com/3dmanufacturing/2013/01/3dmodel"/>
</Relationships>`)

	model, err := zw.Create("3D/3dmodel.model")
	if err != nil {
		return err
	}
	bw := bufio.NewWriter(model)
	fmt.Fprintln(bw, `<?xml version="1.0" encoding="UTF-8"?>`)
	fmt.Fprintln(bw, `<model unit="millimeter" xml:lang="en-US" xmlns="http://schemas.microsoft.com/3dmanufacturing/core/2015/02">`)
	fmt.Fprintln(bw, `  <resources>`)

	var objIDs []int
	for i, it := range items {
		id := i + 1
		objIDs = append(objIDs, id)
		escName := xmlEscapeAttr(it.name)
		fmt.Fprintf(bw, "    <object id=\"%d\" name=\"%s\" type=\"model\">\n      <mesh>\n        <vertices>\n", id, escName)
		for _, v := range it.mesh.Verts {
			fmt.Fprintf(bw, "          <vertex x=\"%.6f\" y=\"%.6f\" z=\"%.6f\"/>\n", v.X, v.Y, v.Z)
		}
		fmt.Fprintln(bw, "        </vertices>\n        <triangles>")
		for _, t := range it.mesh.Tris {
			fmt.Fprintf(bw, "          <triangle v1=\"%d\" v2=\"%d\" v3=\"%d\"/>\n", t[0], t[1], t[2])
		}
		fmt.Fprintln(bw, "        </triangles>\n      </mesh>\n    </object>")
	}
	fmt.Fprintln(bw, `  </resources>`)
	fmt.Fprintln(bw, `  <build>`)
	for _, id := range objIDs {
		fmt.Fprintf(bw, "    <item objectid=\"%d\"/>\n", id)
	}
	fmt.Fprintln(bw, `  </build>`)
	fmt.Fprintln(bw, `</model>`)
	if err := bw.Flush(); err != nil {
		return err
	}
	return zw.Close()
}

// WriteAssemblySTEP writes an ISO-10303-21 AP214 STEP file with one named
// MANIFOLD_SOLID_BREP('<InstanceName>', ...) per visible transformed component solid.
func WriteAssemblySTEP(w io.Writer, asm *AssemblyDoc, res *AssemblyBuildResult, exploded bool) error {
	items := collectAssemblyExportMeshes(asm, res, exploded)
	bw := bufio.NewWriter(w)
	ts := time.Now().UTC().Format("2006-01-02T15:04:05")
	asmTitle := "openSolid Assembly"
	if asm != nil && asm.Title != "" {
		asmTitle = stepSanitize(asm.Title)
	}
	fmt.Fprintf(bw, `ISO-10303-21;
HEADER;
FILE_DESCRIPTION(('openSolid AP214 Assembly B-Rep Export'),'2;1');
FILE_NAME('%s.step','%s',('openSolid'),('openSolid'),'openSolid CAD','openSolid','');
FILE_SCHEMA(('AUTOMOTIVE_DESIGN { 1 0 10303 214 1 1 1 1 }'));
ENDSEC;
DATA;
`, asmTitle, ts)

	eid := 1
	emit := func(entity string) int {
		id := eid
		eid++
		fmt.Fprintf(bw, "#%d=%s;\n", id, entity)
		return id
	}

	appCtx := emit("APPLICATION_CONTEXT('automotive design')")
	prodDefCtx := emit(fmt.Sprintf("PRODUCT_DEFINITION_CONTEXT('part definition',#%d,'design')", appCtx))
	prodCtx := emit(fmt.Sprintf("PRODUCT_CONTEXT('',#%d,'mechanical')", appCtx))
	prod := emit(fmt.Sprintf("PRODUCT('%s','%s','',(#%d))", asmTitle, asmTitle, prodCtx))
	prodForm := emit(fmt.Sprintf("PRODUCT_DEFINITION_FORMATION('','',#%d)", prod))
	prodDef := emit(fmt.Sprintf("PRODUCT_DEFINITION('design','',#%d,#%d)", prodForm, prodDefCtx))
	prodShape := emit(fmt.Sprintf("PRODUCT_DEFINITION_SHAPE('','',#%d)", prodDef))

	lenUnit := emit("(LENGTH_UNIT()NAMED_UNIT(*)SI_UNIT(.MILLI.,.METRE.))")
	angUnit := emit("(NAMED_UNIT(*)PLANE_ANGLE_UNIT()SI_UNIT($,.RADIAN.))")
	solidUnit := emit("(NAMED_UNIT(*)SI_UNIT($,.STERADIAN.)SOLID_ANGLE_UNIT())")
	uncert := emit(fmt.Sprintf("UNCERTAINTY_MEASURE_WITH_UNIT(LENGTH_MEASURE(1.E-06),#%d,'distance_accuracy_value','confusion accuracy')", lenUnit))
	geomCtx := emit(fmt.Sprintf("(GEOMETRIC_REPRESENTATION_CONTEXT(3)GLOBAL_UNCERTAINTY_ASSIGNED_CONTEXT((#%d))GLOBAL_UNIT_ASSIGNED_CONTEXT((#%d,#%d,#%d))REPRESENTATION_CONTEXT('Context #1','3D Context with UNIT and UNCERTAINTY'))", uncert, lenUnit, angUnit, solidUnit))

	origPt := emit("CARTESIAN_POINT('',(0.,0.,0.))")
	zDir := emit("DIRECTION('',(0.,0.,1.))")
	xDir := emit("DIRECTION('',(1.,0.,0.))")
	axisPlacement := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", origPt, zDir, xDir))

	repItems := []string{fmt.Sprintf("#%d", axisPlacement)}

	for bi, it := range items {
		b := it.mesh.Clone()
		b.EnsureTopology(fmt.Sprintf("c%d", bi+1))

		vIDs := make([]int, len(b.Verts))
		for i, v := range b.Verts {
			pt := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", v.X, v.Y, v.Z))
			vIDs[i] = emit(fmt.Sprintf("VERTEX_POINT('',#%d)", pt))
		}
		type vPair struct{ a, b int }
		edgeCache := make(map[vPair]int)
		getEdge := func(a, bIdx int) (int, bool) {
			rev := false
			ka, kb := a, bIdx
			if ka > kb {
				ka, kb = kb, ka
				rev = true
			}
			key := vPair{ka, kb}
			if ec, ok := edgeCache[key]; ok {
				return ec, !rev
			}
			va, vb := b.Verts[ka], b.Verts[kb]
			d := vb.Sub(va).Unit()
			if d.Len() < 0.5 {
				d = V3(1, 0, 0)
			}
			pID := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", va.X, va.Y, va.Z))
			dID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", d.X, d.Y, d.Z))
			vecID := emit(fmt.Sprintf("VECTOR('',#%d,1.)", dID))
			lineID := emit(fmt.Sprintf("LINE('',#%d,#%d)", pID, vecID))
			ec := emit(fmt.Sprintf("EDGE_CURVE('',#%d,#%d,#%d,.T.)", vIDs[ka], vIDs[kb], lineID))
			edgeCache[key] = ec
			return ec, !rev
		}

		var faceRefs []string
		for ti, t := range b.Tris {
			p0, p1, p2 := b.Verts[t[0]], b.Verts[t[1]], b.Verts[t[2]]
			fn := p1.Sub(p0).Cross(p2.Sub(p0)).Unit()
			if fn.Len() < 0.5 {
				continue
			}
			pl := PlaneFromNormal(p0, fn)
			oID := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", pl.Origin.X, pl.Origin.Y, pl.Origin.Z))
			nID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", fn.X, fn.Y, fn.Z))
			rID := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", pl.XDir.X, pl.XDir.Y, pl.XDir.Z))
			axID := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", oID, nID, rID))

			surfID := 0
			if ti < len(b.FaceIDs) {
				if sf, ok := b.Faces[b.FaceIDs[ti]]; ok && sf.Kind == SurfaceCylinder && sf.Radius > 1e-6 {
					co := emit(fmt.Sprintf("CARTESIAN_POINT('',(%.6f,%.6f,%.6f))", sf.Origin.X, sf.Origin.Y, sf.Origin.Z))
					cn := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", sf.Normal.X, sf.Normal.Y, sf.Normal.Z))
					cp := PlaneFromNormal(sf.Origin, sf.Normal)
					cx := emit(fmt.Sprintf("DIRECTION('',(%.6f,%.6f,%.6f))", cp.XDir.X, cp.XDir.Y, cp.XDir.Z))
					cax := emit(fmt.Sprintf("AXIS2_PLACEMENT_3D('',#%d,#%d,#%d)", co, cn, cx))
					surfID = emit(fmt.Sprintf("CYLINDRICAL_SURFACE('',#%d,%.6f)", cax, sf.Radius))
				}
			}
			if surfID == 0 {
				surfID = emit(fmt.Sprintf("PLANE('',#%d)", axID))
			}

			var oes []string
			for k := 0; k < 3; k++ {
				ec, sense := getEdge(t[k], t[(k+1)%3])
				senseStr := ".T."
				if !sense {
					senseStr = ".F."
				}
				oe := emit(fmt.Sprintf("ORIENTED_EDGE('',*,*,#%d,%s)", ec, senseStr))
				oes = append(oes, fmt.Sprintf("#%d", oe))
			}
			loopID := emit(fmt.Sprintf("EDGE_LOOP('',(%s))", strings.Join(oes, ",")))
			boundID := emit(fmt.Sprintf("FACE_OUTER_BOUND('',#%d,.T.)", loopID))
			faceID := emit(fmt.Sprintf("ADVANCED_FACE('',(#%d),#%d,.T.)", boundID, surfID))
			faceRefs = append(faceRefs, fmt.Sprintf("#%d", faceID))
		}
		if len(faceRefs) > 0 {
			shellID := emit(fmt.Sprintf("CLOSED_SHELL('',(%s))", strings.Join(faceRefs, ",")))
			brepID := emit(fmt.Sprintf("MANIFOLD_SOLID_BREP('%s',#%d)", stepSanitize(it.name), shellID))
			repItems = append(repItems, fmt.Sprintf("#%d", brepID))
		}
	}

	shapeRep := emit(fmt.Sprintf("ADVANCED_BREP_SHAPE_REPRESENTATION('%s',(%s),#%d)", asmTitle, strings.Join(repItems, ","), geomCtx))
	emit(fmt.Sprintf("SHAPE_DEFINITION_REPRESENTATION(#%d,#%d)", prodShape, shapeRep))
	fmt.Fprintln(bw, "ENDSEC;\nEND-ISO-10303-21;")
	return bw.Flush()
}

func xmlEscapeAttr(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		"\"", "&quot;",
		"'", "&apos;",
	)
	return r.Replace(s)
}

func stepSanitize(s string) string {
	return strings.ReplaceAll(s, "'", "_")
}
