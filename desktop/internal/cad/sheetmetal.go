package cad

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"sort"
	"strings"
)

// SheetMetalParams holds part-level sheet metal parameters (SolidWorks Sheet-Metal folder).
type SheetMetalParams struct {
	Thickness          float64 `json:"thickness"`
	DefaultBendRadius  float64 `json:"defaultBendRadius"`
	KFactor            float64 `json:"kFactor"`
	BendAllowanceMode  string  `json:"bendAllowanceMode,omitempty"`  // "kfactor" | "bendAllowance" | "bendDeduction"
	BendAllowanceValue float64 `json:"bendAllowanceValue,omitempty"` // explicit BA (mm)
	BendDeductionValue float64 `json:"bendDeductionValue,omitempty"` // explicit BD (mm)
	AutoRelief         string  `json:"autoRelief,omitempty"`         // "rectangular" | "obround" | "tear"
	ReliefRatio        float64 `json:"reliefRatio,omitempty"`        // default 0.5
	Flattened          bool    `json:"flattened,omitempty"`          // live 3D flat-pattern toggle
	BaseFeatureID      string  `json:"baseFeatureId,omitempty"`
}

// SheetMetalFeature stores sheet-metal-specific parameters on a cad.Feature.
type SheetMetalFeature struct {
	// Part-level overrides (BaseFlange initializes/updates Document.SheetMetal)
	Thickness          float64 `json:"thickness,omitempty"`
	BendRadius         float64 `json:"bendRadius,omitempty"`
	KFactor            float64 `json:"kFactor,omitempty"`
	BendAllowanceMode  string  `json:"bendAllowanceMode,omitempty"`
	BendAllowanceValue float64 `json:"bendAllowanceValue,omitempty"`
	BendDeductionValue float64 `json:"bendDeductionValue,omitempty"`
	AutoRelief         string  `json:"autoRelief,omitempty"`
	ReliefRatio        float64 `json:"reliefRatio,omitempty"`

	// EdgeFlange / MiterFlange / Hem / Jog / SketchedBend
	AngleDeg      float64 `json:"angleDeg,omitempty"`
	Length        float64 `json:"length,omitempty"`
	Position      string  `json:"position,omitempty"` // "material_inside" | "material_outside" | "bend_outside" | "bend_centerline"
	MiterGap      float64 `json:"miterGap,omitempty"`
	UseDefaultRad bool    `json:"useDefaultRad,omitempty"`
	ReverseDir    bool    `json:"reverseDir,omitempty"`
	Offset        float64 `json:"offset,omitempty"`

	// Hem
	HemType string  `json:"hemType,omitempty"` // "closed" | "open" | "teardrop" | "rolled"
	Gap     float64 `json:"gap,omitempty"`

	// ClosedCorner
	CornerType string  `json:"cornerType,omitempty"` // "butt" | "overlap" | "underlap"
	CornerGap  float64 `json:"cornerGap,omitempty"`

	// Vent
	RibWidth       float64 `json:"ribWidth,omitempty"`
	SparWidth      float64 `json:"sparWidth,omitempty"`
	RibCount       int     `json:"ribCount,omitempty"`
	SparCount      int     `json:"sparCount,omitempty"`
	BoundaryOffset float64 `json:"boundaryOffset,omitempty"`

	// Unfold / Fold / SketchedBend / Jog
	FixedFace *FaceRef `json:"fixedFace,omitempty"`
	BendIDs   []string `json:"bendIds,omitempty"`
	AllBends  bool     `json:"allBends,omitempty"`
}

// SheetBendRecord tracks a single physical bend created during parametric rebuild.
type SheetBendRecord struct {
	ID            string  `json:"id"`
	FeatureID     string  `json:"featureId"`
	Label         string  `json:"label"`
	Kind          string  `json:"kind"` // "edgeFlange" | "miterFlange" | "hem" | "jog1" | "jog2" | "sketchedBend"
	AngleDeg      float64 `json:"angleDeg"`
	BendRadius    float64 `json:"bendRadius"`
	Thickness     float64 `json:"thickness"`
	KFactor       float64 `json:"kFactor"`
	BendAllowance float64 `json:"bendAllowance"`
	BendDeduction float64 `json:"bendDeduction"`
	Direction     string  `json:"direction"` // "UP" | "DOWN"
	Unfolded      bool    `json:"unfolded"`

	// 3D bend frame on the sheet's outer face (z = 0..T along Normal toward bend center)
	Origin     Vec3    `json:"origin"`
	AxisDir    Vec3    `json:"axisDir"`
	OutDir     Vec3    `json:"outDir"`
	Normal     Vec3    `json:"normal"`
	TMin       float64 `json:"tMin"`
	TMax       float64 `json:"tMax"`
	GlobalSpan bool    `json:"globalSpan,omitempty"` // true for SketchedBend / Jog spanning full sheet
}

// FlatBendLine describes one bend centerline on the 2D & 3D flat pattern.
type FlatBendLine struct {
	ID            string  `json:"id"`
	FeatureID     string  `json:"featureId"`
	Start         Vec2    `json:"start"`
	End           Vec2    `json:"end"`
	WorldStart    Vec3    `json:"worldStart"`
	WorldEnd      Vec3    `json:"worldEnd"`
	Direction     string  `json:"direction"` // "UP" | "DOWN"
	AngleDeg      float64 `json:"angleDeg"`
	BendRadius    float64 `json:"bendRadius"`
	BendAllowance float64 `json:"bendAllowance"`
	BendDeduction float64 `json:"bendDeduction"`
	KFactor       float64 `json:"kFactor"`
	Label         string  `json:"label"`
}

// FlatPattern holds the computed 2D developed blank and bend lines.
type FlatPattern struct {
	Plane       Plane          `json:"plane"`
	Thickness   float64        `json:"thickness"`
	KFactor     float64        `json:"kFactor"`
	Width       float64        `json:"width"`
	Height      float64        `json:"height"`
	Min         Vec2           `json:"min"`
	Max         Vec2           `json:"max"`
	Area        float64        `json:"area"`
	OuterLoops  [][]Vec2       `json:"outerLoops"`
	InnerLoops  [][]Vec2       `json:"innerLoops"`
	BendLines   []FlatBendLine `json:"bendLines"`
	BendCount   int            `json:"bendCount"`
	FlatMesh    *Mesh          `json:"-"`
	FlatBodyRef string         `json:"-"`
}

// SheetMetalBuildState is attached to BuildResult when the part contains sheet metal features.
type SheetMetalBuildState struct {
	Params      SheetMetalParams  `json:"params"`
	BasePlane   Plane             `json:"basePlane"`
	BaseZMin    float64           `json:"baseZMin"`
	BaseZMax    float64           `json:"baseZMax"`
	Bends       []SheetBendRecord `json:"bends"`
	Flattened   bool              `json:"flattened"`
	FlatPattern *FlatPattern      `json:"flatPattern,omitempty"`
}

// DefaultSheetMetalParams returns SolidWorks-standard default sheet metal parameters.
func DefaultSheetMetalParams() SheetMetalParams {
	return SheetMetalParams{
		Thickness:         2.0,
		DefaultBendRadius: 2.0,
		KFactor:           0.5,
		BendAllowanceMode: "kfactor",
		AutoRelief:        "rectangular",
		ReliefRatio:       0.5,
	}
}

// NormalizeSheetMetalParams clamps and fills missing fields on SheetMetalParams.
func NormalizeSheetMetalParams(p SheetMetalParams) SheetMetalParams {
	if p.Thickness <= 0 {
		p.Thickness = 2.0
	}
	if p.DefaultBendRadius < 0 {
		p.DefaultBendRadius = 0
	}
	if p.DefaultBendRadius == 0 && p.BendAllowanceMode == "" {
		p.DefaultBendRadius = p.Thickness
	}
	if p.KFactor <= 0 && p.BendAllowanceMode == "" {
		p.KFactor = 0.5
	}
	if p.KFactor < 0 {
		p.KFactor = 0
	}
	if p.KFactor > 1 {
		p.KFactor = 1
	}
	switch p.BendAllowanceMode {
	case "bendAllowance", "bendDeduction", "kfactor":
	default:
		p.BendAllowanceMode = "kfactor"
	}
	switch p.AutoRelief {
	case "rectangular", "obround", "tear":
	default:
		p.AutoRelief = "rectangular"
	}
	if p.ReliefRatio <= 0 {
		p.ReliefRatio = 0.5
	}
	return p
}

// IsSheetMetalFeature returns true if k is one of the Sheet Metal feature kinds.
func IsSheetMetalFeature(k FeatureKind) bool {
	switch k {
	case FeatBaseFlange, FeatEdgeFlange, FeatMiterFlange, FeatHem, FeatJog,
		FeatSketchedBend, FeatClosedCorner, FeatVent, FeatUnfold, FeatFold:
		return true
	}
	return false
}

// --- Exact SolidWorks Bend Allowance & Bend Deduction Math ---

// ComputeOutsideSetback returns OSSB = tan(angle/2) * (R + T).
func ComputeOutsideSetback(radius, thickness, angleDeg float64) float64 {
	if angleDeg <= 0 {
		return 0
	}
	if angleDeg >= 179.5 {
		return radius + thickness
	}
	rad := angleDeg * math.Pi / 180.0
	return math.Tan(rad/2.0) * (radius + thickness)
}

// ComputeInsideSetback returns ISSB = tan(angle/2) * R.
func ComputeInsideSetback(radius, angleDeg float64) float64 {
	if angleDeg <= 0 {
		return 0
	}
	if angleDeg >= 179.5 {
		return radius
	}
	rad := angleDeg * math.Pi / 180.0
	return math.Tan(rad/2.0) * radius
}

// ComputeBendAllowance computes the neutral-axis developed arc length BA (mm).
// Standard K-factor formula: BA = angle_rad * (R + K * T).
func ComputeBendAllowance(params SheetMetalParams, bendRadius, angleDeg float64) float64 {
	p := NormalizeSheetMetalParams(params)
	if angleDeg <= 0 {
		return 0
	}
	r := bendRadius
	if r < 0 {
		r = p.DefaultBendRadius
	}
	rad := angleDeg * math.Pi / 180.0
	switch p.BendAllowanceMode {
	case "bendAllowance":
		if p.BendAllowanceValue > 0 {
			return p.BendAllowanceValue
		}
	case "bendDeduction":
		if p.BendDeductionValue >= 0 && angleDeg < 179.5 {
			ossb := ComputeOutsideSetback(r, p.Thickness, angleDeg)
			ba := 2.0*ossb - p.BendDeductionValue
			if ba > 0.05 {
				return ba
			}
		}
	}
	return rad * (r + p.KFactor*p.Thickness)
}

// ComputeBendDeduction computes BD = 2 * OSSB - BA for bends < 180°.
func ComputeBendDeduction(params SheetMetalParams, bendRadius, angleDeg float64) float64 {
	p := NormalizeSheetMetalParams(params)
	if angleDeg <= 0 || angleDeg >= 179.5 {
		return 0
	}
	r := bendRadius
	if r < 0 {
		r = p.DefaultBendRadius
	}
	ossb := ComputeOutsideSetback(r, p.Thickness, angleDeg)
	ba := ComputeBendAllowance(p, r, angleDeg)
	return 2.0*ossb - ba
}

// cloneSheetMetalState deep copies SheetMetalBuildState.
func cloneSheetMetalState(s *SheetMetalBuildState) *SheetMetalBuildState {
	if s == nil {
		return nil
	}
	cp := *s
	if len(s.Bends) > 0 {
		cp.Bends = append([]SheetBendRecord{}, s.Bends...)
	}
	cp.FlatPattern = nil
	return &cp
}

// --- Dispatch in Document Rebuild ---

func (d *Document) buildSheetMetalFeature(f *Feature, res *BuildResult) (*Mesh, string, error) {
	if f.SheetMetal == nil {
		f.SheetMetal = &SheetMetalFeature{}
	}
	switch f.Kind {
	case FeatBaseFlange:
		return d.buildBaseFlange(f, res)
	case FeatEdgeFlange:
		return d.buildEdgeFlange(f, res)
	case FeatMiterFlange:
		return d.buildMiterFlange(f, res)
	case FeatHem:
		return d.buildHem(f, res)
	case FeatJog:
		return d.buildJog(f, res)
	case FeatSketchedBend:
		return d.buildSketchedBend(f, res)
	case FeatClosedCorner:
		return d.buildClosedCorner(f, res)
	case FeatVent:
		return d.buildVent(f, res)
	case FeatUnfold:
		return d.buildUnfold(f, res)
	case FeatFold:
		return d.buildFold(f, res)
	default:
		return nil, "", fmt.Errorf("未知钣金特征 %q", f.Kind)
	}
}

func (d *Document) ensureSheetMetalState(res *BuildResult) (*SheetMetalBuildState, error) {
	if res.SheetMetal != nil {
		return res.SheetMetal, nil
	}
	if d.SheetMetal != nil {
		p := NormalizeSheetMetalParams(*d.SheetMetal)
		res.SheetMetal = &SheetMetalBuildState{
			Params:    p,
			BasePlane: PlaneXZ(),
			BaseZMin:  0,
			BaseZMax:  p.Thickness,
			Flattened: p.Flattened,
		}
		return res.SheetMetal, nil
	}
	return nil, fmt.Errorf("请先创建基体法兰/薄片以初始化钣金零件")
}

// --- 1. Base Flange / Tab (基体法兰/薄片) ---

func (d *Document) buildBaseFlange(f *Feature, res *BuildResult) (*Mesh, string, error) {
	s := d.Sketch(f.SketchID)
	if s == nil {
		return nil, "", fmt.Errorf("基体法兰需要闭合草图")
	}
	sm := f.SheetMetal
	params := DefaultSheetMetalParams()
	if d.SheetMetal != nil {
		params = NormalizeSheetMetalParams(*d.SheetMetal)
	}
	if sm.Thickness > 0 {
		params.Thickness = sm.Thickness
	} else if f.Thickness > 0 {
		params.Thickness = f.Thickness
	} else if f.Depth > 0 {
		params.Thickness = f.Depth
	}
	if sm.BendRadius > 0 {
		params.DefaultBendRadius = sm.BendRadius
	} else if f.Radius > 0 {
		params.DefaultBendRadius = f.Radius
	}
	if sm.KFactor > 0 {
		params.KFactor = sm.KFactor
	}
	if sm.BendAllowanceMode != "" {
		params.BendAllowanceMode = sm.BendAllowanceMode
	}
	if sm.BendAllowanceValue > 0 {
		params.BendAllowanceValue = sm.BendAllowanceValue
	}
	if sm.BendDeductionValue > 0 {
		params.BendDeductionValue = sm.BendDeductionValue
	}
	if sm.AutoRelief != "" {
		params.AutoRelief = sm.AutoRelief
	}
	if sm.ReliefRatio > 0 {
		params.ReliefRatio = sm.ReliefRatio
	}
	params = NormalizeSheetMetalParams(params)
	if params.BaseFeatureID == "" {
		params.BaseFeatureID = f.ID
	}

	// Keep Document.SheetMetal synced (preserving Flattened toggle).
	if d.SheetMetal != nil {
		params.Flattened = d.SheetMetal.Flattened
	}
	d.SheetMetal = &params

	reverse := f.Reverse || sm.ReverseDir
	mesh, err := ExtrudeSketchTagged(s, ExtrudeOptions{
		Depth:   params.Thickness,
		Reverse: reverse,
	}, f.ID)
	if err != nil {
		return nil, "", err
	}

	if res.SheetMetal == nil || len(res.Bodies) == 0 {
		zMin, zMax := 0.0, params.Thickness
		if reverse {
			zMin, zMax = -params.Thickness, 0.0
		}
		res.SheetMetal = &SheetMetalBuildState{
			Params:    params,
			BasePlane: s.Plane.Orthonormalize(),
			BaseZMin:  zMin,
			BaseZMax:  zMax,
			Flattened: params.Flattened,
		}
		return mesh, "boss", nil
	}

	// Subsequent BaseFlange acts as a SolidWorks Tab merged into the existing sheet body.
	res.SheetMetal.Params = params
	return mesh, "merge", nil
}

// --- Sheet Edge Frame Resolution ---

type sheetEdgeFrame struct {
	A          Vec3 // edge start on outer face (z = 0)
	B          Vec3 // edge end on outer face (z = 0)
	AxisDir    Vec3 // unit(B - A)
	EdgeLen    float64
	OutDir     Vec3 // unit outward direction perpendicular to edge in sheet plane
	BendNormal Vec3 // unit normal pointing toward bend center (z = 0..T)
	SheetPlane Plane
	Thickness  float64
	BendDirTag string // "UP" or "DOWN" relative to BasePlane.Normal()
}

func resolveSheetEdgeFrame(body *Mesh, state *SheetMetalBuildState, edge EdgeRef, reverseDir bool) (sheetEdgeFrame, error) {
	if body == nil || len(body.Tris) == 0 {
		return sheetEdgeFrame{}, fmt.Errorf("缺少钣金实体")
	}
	// Try to refresh edge endpoints from live topology if TopoID is provided.
	a, b := edge.A, edge.B
	if edge.TopoID != "" {
		tess := body.BuildTessellation("sm_lookup")
		for _, eg := range tess.EdgeGroups {
			if eg.ID == edge.TopoID && len(eg.Points) >= 2 {
				a, b = eg.Start, eg.End
				break
			}
		}
	}
	axis := b.Sub(a)
	edgeLen := axis.Len()
	if edgeLen < 1e-4 {
		return sheetEdgeFrame{}, fmt.Errorf("请选择长度大于 0 的线性边线")
	}
	axisDir := axis.Scale(1.0 / edgeLen)
	mid := a.Add(b).Scale(0.5)
	T := state.Params.Thickness

	// Find planar faces touching this edge (distance from edge midpoint & endpoints to face plane ~ 0
	// and face normal perpendicular to axisDir).
	type candFace struct {
		normal   Vec3
		origin   Vec3
		area     float64
		centroid Vec3
		isSheet  bool // has a parallel opposite face at distance ~ T
	}
	tess := body.BuildTessellation("sm_frame")
	var touching []candFace
	var allPlanar []FaceGroup
	for _, fg := range tess.FaceGroups {
		if fg.Planar && fg.Area > 1e-4 {
			allPlanar = append(allPlanar, fg)
		}
	}

	for _, fg := range allPlanar {
		if math.Abs(fg.Normal.Dot(axisDir)) > 0.15 {
			continue
		}
		da := math.Abs(a.Sub(fg.Origin).Dot(fg.Normal))
		db := math.Abs(b.Sub(fg.Origin).Dot(fg.Normal))
		if da > math.Max(0.25, T*0.25) || db > math.Max(0.25, T*0.25) {
			continue
		}
		// Verify proximity to actual face triangles.
		nearFace := false
		for ti := fg.TriStart; ti < fg.TriStart+fg.TriCount && ti < len(tess.Positions)/9; ti++ {
			base := ti * 9
			v0 := V3(tess.Positions[base], tess.Positions[base+1], tess.Positions[base+2])
			v1 := V3(tess.Positions[base+3], tess.Positions[base+4], tess.Positions[base+5])
			v2 := V3(tess.Positions[base+6], tess.Positions[base+7], tess.Positions[base+8])
			if pointToSegDist(v0, a, b) < 0.25 || pointToSegDist(v1, a, b) < 0.25 || pointToSegDist(v2, a, b) < 0.25 {
				nearFace = true
				break
			}
		}
		if !nearFace {
			continue
		}
		// Check if there is an opposite parallel face at distance ~ T.
		hasOpp := false
		for _, other := range allPlanar {
			if other.ID == fg.ID {
				continue
			}
			if fg.Normal.Dot(other.Normal) < -0.95 {
				dist := math.Abs(other.Origin.Sub(fg.Origin).Dot(fg.Normal))
				if math.Abs(dist-T) < math.Max(0.25, T*0.2) {
					hasOpp = true
					break
				}
			}
		}
		touching = append(touching, candFace{
			normal:   fg.Normal.Unit(),
			origin:   fg.Origin,
			area:     fg.Area,
			centroid: fg.Origin,
			isSheet:  hasOpp,
		})
	}

	// Pick the primary sheet face (largest area with opposite parallel face at thickness T; else largest area).
	var sheetFace *candFace
	var sideFace *candFace
	for i := range touching {
		c := &touching[i]
		if c.isSheet {
			if sheetFace == nil || c.area > sheetFace.area {
				sheetFace = c
			}
		}
	}
	if sheetFace == nil {
		// Fallback: pick touching face whose normal best aligns with BasePlane.Normal() or largest area.
		for i := range touching {
			c := &touching[i]
			if sheetFace == nil || c.area > sheetFace.area {
				sheetFace = c
			}
		}
	}

	var sheetN Vec3
	if sheetFace != nil {
		sheetN = sheetFace.normal
		for i := range touching {
			c := &touching[i]
			if math.Abs(c.normal.Dot(sheetN)) < 0.3 {
				if sideFace == nil || c.area > sideFace.area {
					sideFace = c
				}
			}
		}
	} else {
		sheetN = state.BasePlane.Normal()
	}

	// Ensure sheetN is perpendicular to axisDir.
	sheetN = sheetN.Sub(axisDir.Scale(sheetN.Dot(axisDir))).Unit()
	if sheetN.Len() < 0.5 {
		sheetN = state.BasePlane.Normal()
	}

	// Determine outward direction perpendicular to edge in the sheet plane.
	var outDir Vec3
	if sideFace != nil {
		outDir = sideFace.normal.Sub(sheetN.Scale(sideFace.normal.Dot(sheetN))).Sub(axisDir.Scale(sideFace.normal.Dot(axisDir))).Unit()
	}
	if outDir.Len() < 0.5 {
		// Derive outward direction from edge midpoint away from sheet face centroid / body center.
		cand := axisDir.Cross(sheetN).Unit()
		refCenter := body.CenterOfMass()
		if sheetFace != nil {
			refCenter = sheetFace.centroid
		}
		if mid.Sub(refCenter).Dot(cand) < 0 {
			cand = cand.Scale(-1)
		}
		outDir = cand
	}

	// Determine which face of the sheet the edge lies on (top or bottom along sheetN).
	// Probe the body centroid along sheetN relative to edge mid.
	// sheetFace.normal points OUTWARD from the solid! So moving into the solid goes along -sheetFace.normal.
	// Wait: if we bend UP along +sheetN (the side of sheetFace), then:
	// - inner face of bend is at edge's sheetFace (z = T along bendNormal = +sheetN),
	// - outer face of bend is on the OPPOSITE face of the sheet (shifted by -T * sheetN)!
	// If reverseDir is true, we bend toward -sheetN:
	// - bendNormal = -sheetN,
	// - outer face of bend is AT sheetFace (shift = 0), inner face is at -T * sheetN!
	var bendNormal Vec3
	var outerA, outerB Vec3
	if !reverseDir {
		bendNormal = sheetN
		outerA = a.Sub(sheetN.Scale(T))
		outerB = b.Sub(sheetN.Scale(T))
	} else {
		bendNormal = sheetN.Scale(-1)
		outerA = a
		outerB = b
	}

	// Verify whether outerA..outerB + T*bendNormal actually spans the solid near the edge;
	// if edge was picked on the bottom face instead of top face, detect by checking body bounds along sheetN.
	sampleIn := mid.Sub(outDir.Scale(math.Min(T, edgeLen*0.25)))
	inPos := sampleIn.Add(sheetN.Scale(T * 0.5))
	inNeg := sampleIn.Sub(sheetN.Scale(T * 0.5))
	if bodyContainsPointApprox(body, inPos) && !bodyContainsPointApprox(body, inNeg) {
		// Solid lies in +sheetN from edge! So edge is on the -sheetN face.
		if !reverseDir {
			bendNormal = sheetN
			outerA = a
			outerB = b
		} else {
			bendNormal = sheetN.Scale(-1)
			outerA = a.Add(sheetN.Scale(T))
			outerB = b.Add(sheetN.Scale(T))
		}
	}

	bendDirTag := "UP"
	if bendNormal.Dot(state.BasePlane.Normal()) < 0 {
		bendDirTag = "DOWN"
	}

	return sheetEdgeFrame{
		A:          outerA,
		B:          outerB,
		AxisDir:    axisDir,
		EdgeLen:    edgeLen,
		OutDir:     outDir,
		BendNormal: bendNormal,
		SheetPlane: Plane{Origin: outerA, XDir: axisDir, YDir: outDir},
		Thickness:  T,
		BendDirTag: bendDirTag,
	}, nil
}

func pointToSegDist(p, a, b Vec3) float64 {
	ab := b.Sub(a)
	l2 := ab.Dot(ab)
	if l2 < 1e-12 {
		return p.Dist(a)
	}
	t := p.Sub(a).Dot(ab) / l2
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	return p.Dist(a.Add(ab.Scale(t)))
}

func bodyContainsPointApprox(m *Mesh, p Vec3) bool {
	if m == nil || len(m.Tris) == 0 {
		return false
	}
	bMin, bMax := m.Bounds()
	if p.X < bMin.X-1e-3 || p.X > bMax.X+1e-3 ||
		p.Y < bMin.Y-1e-3 || p.Y > bMax.Y+1e-3 ||
		p.Z < bMin.Z-1e-3 || p.Z > bMax.Z+1e-3 {
		return false
	}
	// Solid angle / winding number test.
	var omega float64
	for _, t := range m.Tris {
		a := m.Verts[t[0]].Sub(p)
		b := m.Verts[t[1]].Sub(p)
		c := m.Verts[t[2]].Sub(p)
		la, lb, lc := a.Len(), b.Len(), c.Len()
		if la < 1e-9 || lb < 1e-9 || lc < 1e-9 {
			return true
		}
		num := a.Dot(b.Cross(c))
		den := la*lb*lc + a.Dot(b)*lc + b.Dot(c)*la + c.Dot(a)*lb
		omega += 2.0 * math.Atan2(num, den)
	}
	return math.Abs(omega) > 2.0*math.Pi
}

// --- Smooth Cylindrical Bend & Flange Solid Mesh Builders ---

// buildBendAndFlangeSolid constructs a watertight cylindrical bend solid (inner R, outer R+T)
// connected seamlessly to a planar flange wall of straight length wallLen, with optional miter
// end trims at start/end and analytic TopoIDs.
func buildBendAndFlangeSolid(
	featureID string,
	idx int,
	origin Vec3, // start of bend on outer face (z = 0)
	axisDir Vec3,
	outDir Vec3,
	bendNormal Vec3,
	tStart, tEnd float64,
	miterStart, miterEnd float64, // additional trim along flange wall for mitered corners
	T, R, angleDeg, wallLen float64,
) *Mesh {
	rad := angleDeg * math.Pi / 180.0
	if rad < 1e-4 {
		rad = 1e-4
	}
	segCount := int(math.Ceil(angleDeg / 7.5))
	if segCount < 8 {
		segCount = 8
	}
	if segCount > 36 {
		segCount = 36
	}

	// Cross-section profile in (u, n) coordinates:
	// Center of bend cylinder: (0, R + T)
	// At angle phi in [0, rad]:
	//   outer point (z=0): ( (R+T)*sin(phi), (R+T)*(1 - cos(phi)) )
	//   inner point (z=T): ( R*sin(phi),     (R+T) - R*cos(phi) )
	// Followed by straight flange wall of length wallLen along u' = (cos(rad), sin(rad)):
	//   outer tip: outerEnd + wallLen * u'
	//   inner tip: innerEnd + wallLen * u'
	// Small 0.02 mm overlap backward into parent sheet (-outDir) ensures clean boolean Union!
	const seamOverlap = 0.02
	type pt2 struct{ u, n float64 }

	nPts := segCount + 1
	outerPts := make([]pt2, 0, nPts+2)
	innerPts := make([]pt2, 0, nPts+2)

	// Seam overlap point slightly behind s=0
	outerPts = append(outerPts, pt2{-seamOverlap, 0})
	innerPts = append(innerPts, pt2{-seamOverlap, T})

	for i := 0; i <= segCount; i++ {
		phi := rad * float64(i) / float64(segCount)
		s, c := math.Sin(phi), math.Cos(phi)
		outerPts = append(outerPts, pt2{(R + T) * s, (R + T) * (1 - c)})
		innerPts = append(innerPts, pt2{R * s, (R + T) - R*c})
	}

	uEnd := math.Cos(rad)
	nEnd := math.Sin(rad)
	if wallLen > 1e-4 {
		lastOut := outerPts[len(outerPts)-1]
		lastIn := innerPts[len(innerPts)-1]
		outerPts = append(outerPts, pt2{lastOut.u + wallLen*uEnd, lastOut.n + wallLen*nEnd})
		innerPts = append(innerPts, pt2{lastIn.u + wallLen*uEnd, lastIn.n + wallLen*nEnd})
	}

	// Compute tStart/tEnd at each station (allowing miter taper along flange height if requested).
	totalSteps := len(outerPts)
	t0At := func(k int) float64 {
		if miterStart <= 0 || k <= 1 {
			return tStart
		}
		if k == totalSteps-1 {
			return tStart + miterStart
		}
		frac := float64(k-1) / float64(totalSteps-2)
		return tStart + miterStart*frac
	}
	t1At := func(k int) float64 {
		if miterEnd <= 0 || k <= 1 {
			return tEnd
		}
		if k == totalSteps-1 {
			return tEnd - miterEnd
		}
		frac := float64(k-1) / float64(totalSteps-2)
		return tEnd - miterEnd*frac
	}

	pt3 := func(t float64, p pt2) Vec3 {
		return origin.Add(axisDir.Scale(t)).Add(outDir.Scale(p.u)).Add(bendNormal.Scale(p.n))
	}

	bendOuterID := makeFaceID(featureID, fmt.Sprintf("bend_%d_outer", idx))
	bendInnerID := makeFaceID(featureID, fmt.Sprintf("bend_%d_inner", idx))
	flangeOuterID := makeFaceID(featureID, fmt.Sprintf("flange_%d_outer", idx))
	flangeInnerID := makeFaceID(featureID, fmt.Sprintf("flange_%d_inner", idx))
	flangeEndID := makeFaceID(featureID, fmt.Sprintf("flange_%d_end", idx))
	startCapID := makeFaceID(featureID, fmt.Sprintf("flange_%d_side0", idx))
	endCapID := makeFaceID(featureID, fmt.Sprintf("flange_%d_side1", idx))
	rootID := makeFaceID(featureID, fmt.Sprintf("flange_%d_root", idx))

	cylOrigin := origin.Add(bendNormal.Scale(R + T))
	flangeOutNormal := outDir.Scale(math.Sin(rad)).Sub(bendNormal.Scale(math.Cos(rad))).Unit()
	flangeEndNormal := outDir.Scale(uEnd).Add(bendNormal.Scale(nEnd)).Unit()
	lastOut3 := pt3(tStart, outerPts[totalSteps-1])

	m := &Mesh{
		Faces: map[TopoID]FaceSurface{
			bendOuterID:   {ID: bendOuterID, FeatureID: featureID, Kind: SurfaceCylinder, Origin: cylOrigin, Normal: axisDir, Radius: R + T, Planar: false},
			bendInnerID:   {ID: bendInnerID, FeatureID: featureID, Kind: SurfaceCylinder, Origin: cylOrigin, Normal: axisDir, Radius: R, Planar: false},
			flangeOuterID: {ID: flangeOuterID, FeatureID: featureID, Kind: SurfacePlane, Origin: lastOut3, Normal: flangeOutNormal, Planar: true},
			flangeInnerID: {ID: flangeInnerID, FeatureID: featureID, Kind: SurfacePlane, Origin: pt3(tStart, innerPts[totalSteps-1]), Normal: flangeOutNormal.Scale(-1), Planar: true},
			flangeEndID:   {ID: flangeEndID, FeatureID: featureID, Kind: SurfacePlane, Origin: lastOut3, Normal: flangeEndNormal, Planar: true},
			startCapID:    {ID: startCapID, FeatureID: featureID, Kind: SurfacePlane, Origin: pt3(tStart, outerPts[0]), Normal: axisDir.Scale(-1), Planar: true},
			endCapID:      {ID: endCapID, FeatureID: featureID, Kind: SurfacePlane, Origin: pt3(tEnd, outerPts[0]), Normal: axisDir, Planar: true},
			rootID:        {ID: rootID, FeatureID: featureID, Kind: SurfacePlane, Origin: pt3(tStart, outerPts[0]), Normal: outDir.Scale(-1), Planar: true},
		},
	}

	addQuad := func(a, b, c, d Vec3, fid TopoID) {
		base := len(m.Verts)
		m.Verts = append(m.Verts, a, b, c, d)
		m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
		m.FaceIDs = append(m.FaceIDs, fid, fid)
	}

	// Build outer and inner strips along the cross-section
	for k := 0; k < totalSteps-1; k++ {
		ts0, te0 := t0At(k), t1At(k)
		ts1, te1 := t0At(k+1), t1At(k+1)
		if te0 <= ts0+1e-5 || te1 <= ts1+1e-5 {
			continue
		}
		oFID := bendOuterID
		iFID := bendInnerID
		if wallLen > 1e-4 && k == totalSteps-2 {
			oFID = flangeOuterID
			iFID = flangeInnerID
		}
		// Outer surface quad
		addQuad(pt3(ts0, outerPts[k]), pt3(te0, outerPts[k]), pt3(te1, outerPts[k+1]), pt3(ts1, outerPts[k+1]), oFID)
		// Inner surface quad (reversed winding)
		addQuad(pt3(ts0, innerPts[k]), pt3(ts1, innerPts[k+1]), pt3(te1, innerPts[k+1]), pt3(te0, innerPts[k]), iFID)

		// Side caps at tStart and tEnd (quad per cross-section strip)
		addQuad(pt3(ts0, outerPts[k]), pt3(ts1, outerPts[k+1]), pt3(ts1, innerPts[k+1]), pt3(ts0, innerPts[k]), startCapID)
		addQuad(pt3(te0, outerPts[k]), pt3(te0, innerPts[k]), pt3(te1, innerPts[k+1]), pt3(te1, outerPts[k+1]), endCapID)
	}

	// Root cap (k = 0)
	addQuad(pt3(t0At(0), outerPts[0]), pt3(t0At(0), innerPts[0]), pt3(t1At(0), innerPts[0]), pt3(t1At(0), outerPts[0]), rootID)
	// Tip cap (k = totalSteps - 1)
	last := totalSteps - 1
	addQuad(pt3(t0At(last), outerPts[last]), pt3(t1At(last), outerPts[last]), pt3(t1At(last), innerPts[last]), pt3(t0At(last), innerPts[last]), flangeEndID)

	out := m.Weld(1e-6)
	out.Orient()
	return out
}

// buildBoxPrism constructs an axis-aligned solid box in a local frame (origin, x, y, z) spanning [x0,x1]×[y0,y1]×[z0,z1].
func buildBoxPrism(featureID, role string, origin, xDir, yDir, zDir Vec3, x0, x1, y0, y1, z0, z1 float64) *Mesh {
	p := func(x, y, z float64) Vec3 {
		return origin.Add(xDir.Scale(x)).Add(yDir.Scale(y)).Add(zDir.Scale(z))
	}
	v := [8]Vec3{
		p(x0, y0, z0), p(x1, y0, z0), p(x1, y1, z0), p(x0, y1, z0),
		p(x0, y0, z1), p(x1, y0, z1), p(x1, y1, z1), p(x0, y1, z1),
	}
	m := &Mesh{Faces: map[TopoID]FaceSurface{}}
	addFace := func(tag string, a, b, c, d Vec3, n Vec3) {
		fid := makeFaceID(featureID, role+"_"+tag)
		m.Faces[fid] = FaceSurface{ID: fid, FeatureID: featureID, Kind: SurfacePlane, Origin: a, Normal: n, Planar: true}
		base := len(m.Verts)
		m.Verts = append(m.Verts, a, b, c, d)
		m.Tris = append(m.Tris, Tri{base, base + 1, base + 2}, Tri{base, base + 2, base + 3})
		m.FaceIDs = append(m.FaceIDs, fid, fid)
	}
	addFace("z0", v[0], v[3], v[2], v[1], zDir.Scale(-1))
	addFace("z1", v[4], v[5], v[6], v[7], zDir)
	addFace("y0", v[0], v[1], v[5], v[4], yDir.Scale(-1))
	addFace("y1", v[3], v[7], v[6], v[2], yDir)
	addFace("x0", v[0], v[4], v[7], v[3], xDir.Scale(-1))
	addFace("x1", v[1], v[2], v[6], v[5], xDir)
	out := m.Weld(1e-6)
	out.Orient()
	return out
}

// --- 2. Edge Flange (边线法兰) ---

func (d *Document) buildEdgeFlange(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("边线法兰需要已有钣金实体")
	}
	if len(f.Edges) == 0 {
		return nil, "", fmt.Errorf("请至少选择一条钣金线性边线")
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	R := state.Params.DefaultBendRadius
	if !sm.UseDefaultRad && sm.BendRadius > 0 {
		R = sm.BendRadius
	} else if !sm.UseDefaultRad && f.Radius > 0 {
		R = f.Radius
	}
	angleDeg := sm.AngleDeg
	if angleDeg <= 0 {
		angleDeg = f.Angle
	}
	if angleDeg <= 0 {
		angleDeg = 90.0
	}
	if angleDeg >= 179.0 {
		return nil, "", fmt.Errorf("边线法兰折弯角度需在 1° 至 178° 之间")
	}
	flangeLen := sm.Length
	if flangeLen <= 0 {
		flangeLen = f.Depth
	}
	if flangeLen <= 0 {
		flangeLen = 20.0
	}
	pos := sm.Position
	if pos == "" {
		pos = "material_inside"
	}
	miterGap := sm.MiterGap
	if miterGap <= 0 {
		miterGap = 0.5
	}
	reverseDir := sm.ReverseDir || f.Reverse

	body := res.Bodies[0]
	frames := make([]sheetEdgeFrame, 0, len(f.Edges))
	for _, er := range f.Edges {
		fr, ferr := resolveSheetEdgeFrame(body, state, er, reverseDir)
		if ferr != nil {
			return nil, "", ferr
		}
		frames = append(frames, fr)
	}

	// Detect adjacent corners among selected edges for automatic miter relief.
	cornerTol := math.Max(1.0, (R+T)*1.5)
	ossb := ComputeOutsideSetback(R, T, angleDeg)
	issb := ComputeInsideSetback(R, angleDeg)
	var baseTrim float64
	switch pos {
	case "material_outside":
		baseTrim = issb
	case "bend_outside":
		baseTrim = 0
	default: // "material_inside"
		baseTrim = ossb
	}
	wallLen := flangeLen - ossb
	if wallLen < 0.5 {
		wallLen = math.Max(0.5, flangeLen*0.5)
	}

	ba := ComputeBendAllowance(state.Params, R, angleDeg)
	bd := ComputeBendDeduction(state.Params, R, angleDeg)

	curBody := body.Clone()
	combinedEffect := &Mesh{}

	for i, fr := range frames {
		tStart := 0.0
		tEnd := fr.EdgeLen
		miterStart := 0.0
		miterEnd := 0.0

		// Check if start or end endpoint meets another selected edge.
		for j, other := range frames {
			if i == j {
				continue
			}
			// Check shared corner near fr.A
			if fr.A.Dist(other.A) < cornerTol || fr.A.Dist(other.B) < cornerTol {
				trim := baseTrim + miterGap*0.5
				if trim > fr.EdgeLen*0.35 {
					trim = fr.EdgeLen * 0.35
				}
				if trim > tStart {
					tStart = trim
				}
				miterStart = math.Max(miterStart, miterGap*0.5)
			}
			// Check shared corner near fr.B
			if fr.B.Dist(other.A) < cornerTol || fr.B.Dist(other.B) < cornerTol {
				trim := baseTrim + miterGap*0.5
				if trim > fr.EdgeLen*0.35 {
					trim = fr.EdgeLen * 0.35
				}
				if fr.EdgeLen-trim < tEnd {
					tEnd = fr.EdgeLen - trim
				}
				miterEnd = math.Max(miterEnd, miterGap*0.5)
			}
		}

		if tEnd <= tStart+0.2 {
			return nil, "", fmt.Errorf("边线 %d 长度不足以生成折弯与斜接间隙", i+1)
		}

		// Bend origin shifted inward by baseTrim (and optional flange offset).
		bendOrigin := fr.A.Sub(fr.OutDir.Scale(baseTrim)).Add(fr.OutDir.Scale(sm.Offset))

		// If material_inside or material_outside trims the parent sheet back by baseTrim,
		// subtract the trimmed strip along [tStart, tEnd] so the flange outer/inner face aligns cleanly!
		if baseTrim > 1e-4 && sm.Offset <= 0 {
			trimBox := buildBoxPrism(f.ID, fmt.Sprintf("trim_%d", i),
				bendOrigin, fr.AxisDir, fr.OutDir, fr.BendNormal,
				tStart-0.01, tEnd+0.01, 0.0, baseTrim+0.2, -0.1, T+0.1)
			curBody = Subtract(curBody, trimBox)
		}

		// Auto-relief notches at bend ends when baseTrim > 0 and relief is configured (partial/corner relief).
		reliefW := T * state.Params.ReliefRatio
		reliefD := baseTrim + reliefW
		if tStart > 1e-3 && reliefW > 0.05 && state.Params.AutoRelief != "tear" {
			notch := buildBoxPrism(f.ID, fmt.Sprintf("relief_s_%d", i),
				bendOrigin, fr.AxisDir, fr.OutDir, fr.BendNormal,
				tStart-reliefW, tStart+0.01, -reliefW, reliefD, -0.1, T+0.1)
			curBody = Subtract(curBody, notch)
		}
		if fr.EdgeLen-tEnd > 1e-3 && reliefW > 0.05 && state.Params.AutoRelief != "tear" {
			notch := buildBoxPrism(f.ID, fmt.Sprintf("relief_e_%d", i),
				bendOrigin, fr.AxisDir, fr.OutDir, fr.BendNormal,
				tEnd-0.01, tEnd+reliefW, -reliefW, reliefD, -0.1, T+0.1)
			curBody = Subtract(curBody, notch)
		}

		flangeMesh := buildBendAndFlangeSolid(
			f.ID, i,
			bendOrigin, fr.AxisDir, fr.OutDir, fr.BendNormal,
			tStart, tEnd, miterStart, miterEnd,
			T, R, angleDeg, wallLen,
		)
		curBody = Union(curBody, flangeMesh)
		combinedEffect.Append(flangeMesh)

		state.Bends = append(state.Bends, SheetBendRecord{
			ID:            fmt.Sprintf("bend_%s_%d", f.ID, i),
			FeatureID:     f.ID,
			Label:         fmt.Sprintf("%s-折弯%d", f.Name, i+1),
			Kind:          "edgeFlange",
			AngleDeg:      angleDeg,
			BendRadius:    R,
			Thickness:     T,
			KFactor:       state.Params.KFactor,
			BendAllowance: ba,
			BendDeduction: bd,
			Direction:     fr.BendDirTag,
			Origin:        bendOrigin,
			AxisDir:       fr.AxisDir,
			OutDir:        fr.OutDir,
			Normal:        fr.BendNormal,
			TMin:          tStart,
			TMax:          tEnd,
		})
	}

	res.Bodies[0] = curBody
	return combinedEffect, "detail", nil
}

// --- 3. Miter Flange (斜接法兰) ---

func (d *Document) buildMiterFlange(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("斜接法兰需要已有钣金实体")
	}
	s := d.Sketch(f.SketchID)
	if s == nil {
		return nil, "", fmt.Errorf("斜接法兰需要草图轮廓")
	}
	if len(f.Edges) == 0 {
		return nil, "", fmt.Errorf("斜接法兰需要至少一条线性边线")
	}

	// Extract ordered open chain segments from profile sketch.
	chain := extractOpenProfileChain(s)
	if len(chain) < 2 {
		return nil, "", fmt.Errorf("斜接法兰草图需要至少包含一条直线段")
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	R := state.Params.DefaultBendRadius
	if !sm.UseDefaultRad && sm.BendRadius > 0 {
		R = sm.BendRadius
	}
	miterGap := sm.MiterGap
	if miterGap <= 0 {
		miterGap = 0.5
	}
	reverseDir := sm.ReverseDir || f.Reverse

	// Compute segment lengths and bend turn angles from the 2D sketch polyline.
	type miterSeg struct {
		length   float64
		angleDeg float64
		flip     bool
	}
	var segs []miterSeg
	prevDir := V2(1, 0) // base sheet horizontal reference
	for i := 0; i < len(chain)-1; i++ {
		dv := chain[i+1].Sub(chain[i])
		l := dv.Len()
		if l < 1e-4 {
			continue
		}
		dir := dv.Scale(1.0 / l)
		ang := math.Atan2(prevDir.Cross(dir), prevDir.Dot(dir)) * 180.0 / math.Pi
		flip := false
		if ang < 0 {
			flip = true
			ang = -ang
		}
		if ang < 5 {
			ang = 90.0
		}
		if ang > 175 {
			ang = 175
		}
		segs = append(segs, miterSeg{length: l, angleDeg: ang, flip: flip})
		prevDir = dir
	}
	if len(segs) == 0 {
		return nil, "", fmt.Errorf("斜接法兰草图轮廓无效")
	}

	body := res.Bodies[0]
	frames := make([]sheetEdgeFrame, 0, len(f.Edges))
	for _, er := range f.Edges {
		fr, ferr := resolveSheetEdgeFrame(body, state, er, reverseDir)
		if ferr != nil {
			return nil, "", ferr
		}
		frames = append(frames, fr)
	}

	curBody := body.Clone()
	combinedEffect := &Mesh{}
	cornerTol := math.Max(1.0, (R+T)*1.5)
	bendCounter := 0

	for ei, fr := range frames {
		tStart := 0.0
		tEnd := fr.EdgeLen
		for ej, other := range frames {
			if ei == ej {
				continue
			}
			if fr.A.Dist(other.A) < cornerTol || fr.A.Dist(other.B) < cornerTol {
				tStart = math.Max(tStart, R+T+miterGap*0.5)
			}
			if fr.B.Dist(other.A) < cornerTol || fr.B.Dist(other.B) < cornerTol {
				tEnd = math.Min(tEnd, fr.EdgeLen-(R+T+miterGap*0.5))
			}
		}
		if tEnd <= tStart+0.2 {
			continue
		}

		// Sweep each segment of the miter profile sequentially along this edge!
		curOrigin := fr.A
		curOut := fr.OutDir
		curNorm := fr.BendNormal
		for si, seg := range segs {
			bNorm := curNorm
			if seg.flip && si > 0 {
				// Flip bend direction for Z-shaped profiles
				curOrigin = curOrigin.Add(curNorm.Scale(T))
				bNorm = curNorm.Scale(-1)
			}
			ossb := ComputeOutsideSetback(R, T, seg.angleDeg)
			wallLen := seg.length - ossb
			if wallLen < 1.0 {
				wallLen = math.Max(1.0, seg.length)
			}
			mMesh := buildBendAndFlangeSolid(
				f.ID, bendCounter,
				curOrigin, fr.AxisDir, curOut, bNorm,
				tStart, tEnd, miterGap*0.5, miterGap*0.5,
				T, R, seg.angleDeg, wallLen,
			)
			curBody = Union(curBody, mMesh)
			combinedEffect.Append(mMesh)

			ba := ComputeBendAllowance(state.Params, R, seg.angleDeg)
			bd := ComputeBendDeduction(state.Params, R, seg.angleDeg)
			dirTag := "UP"
			if bNorm.Dot(state.BasePlane.Normal()) < 0 {
				dirTag = "DOWN"
			}
			state.Bends = append(state.Bends, SheetBendRecord{
				ID:            fmt.Sprintf("bend_%s_%d", f.ID, bendCounter),
				FeatureID:     f.ID,
				Label:         fmt.Sprintf("%s-折弯%d", f.Name, bendCounter+1),
				Kind:          "miterFlange",
				AngleDeg:      seg.angleDeg,
				BendRadius:    R,
				Thickness:     T,
				KFactor:       state.Params.KFactor,
				BendAllowance: ba,
				BendDeduction: bd,
				Direction:     dirTag,
				Origin:        curOrigin,
				AxisDir:       fr.AxisDir,
				OutDir:        curOut,
				Normal:        bNorm,
				TMin:          tStart,
				TMax:          tEnd,
			})
			bendCounter++

			// Advance local frame to the end of this flange wall for the next segment.
			rad := seg.angleDeg * math.Pi / 180.0
			newOut := curOut.Scale(math.Cos(rad)).Add(bNorm.Scale(math.Sin(rad))).Unit()
			newNorm := curOut.Scale(-math.Sin(rad)).Add(bNorm.Scale(math.Cos(rad))).Unit()
			endOuter := curOrigin.
				Add(curOut.Scale((R + T) * math.Sin(rad))).
				Add(bNorm.Scale((R + T) * (1 - math.Cos(rad)))).
				Add(newOut.Scale(wallLen))
			curOrigin = endOuter
			curOut = newOut
			curNorm = newNorm
		}
	}

	res.Bodies[0] = curBody
	return combinedEffect, "detail", nil
}

func extractOpenProfileChain(s *Sketch) []Vec2 {
	var segs [][2]Vec2
	for _, e := range s.Entities {
		if e.Construction || e.Kind == EntityPoint {
			continue
		}
		pl := e.Polyline()
		for i := 0; i < len(pl)-1; i++ {
			segs = append(segs, [2]Vec2{pl[i], pl[i+1]})
		}
	}
	if len(segs) == 0 {
		return nil
	}
	// Chain contiguous segments
	used := make([]bool, len(segs))
	chain := []Vec2{segs[0][0], segs[0][1]}
	used[0] = true
	for {
		extended := false
		tail := chain[len(chain)-1]
		for i, sg := range segs {
			if used[i] {
				continue
			}
			if sg[0].Dist(tail) < 1e-3 {
				chain = append(chain, sg[1])
				used[i] = true
				extended = true
				break
			}
			if sg[1].Dist(tail) < 1e-3 {
				chain = append(chain, sg[0])
				used[i] = true
				extended = true
				break
			}
		}
		if !extended {
			break
		}
	}
	return chain
}

// --- 4. Hem (褶边) ---

func (d *Document) buildHem(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("褶边需要已有钣金实体")
	}
	if len(f.Edges) == 0 {
		return nil, "", fmt.Errorf("请至少选择一条钣金边线")
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	hemType := sm.HemType
	if hemType == "" {
		hemType = "closed"
	}
	hemLen := sm.Length
	if hemLen <= 0 {
		hemLen = 10.0
	}
	gap := sm.Gap
	if gap <= 0 {
		gap = 1.0
	}
	reverseDir := sm.ReverseDir || f.Reverse

	var R, angleDeg, wallLen float64
	switch hemType {
	case "open":
		R = math.Max(0.1, gap/2.0)
		angleDeg = 180.0
		wallLen = math.Max(0.5, hemLen)
	case "teardrop":
		R = sm.BendRadius
		if R <= 0 {
			R = math.Max(1.0, T)
		}
		angleDeg = sm.AngleDeg
		if angleDeg <= 180 {
			angleDeg = 210.0
		}
		if angleDeg > 270 {
			angleDeg = 270.0
		}
		wallLen = 0.0
	case "rolled":
		R = sm.BendRadius
		if R <= 0 {
			R = math.Max(2.0, T*1.5)
		}
		angleDeg = sm.AngleDeg
		if angleDeg <= 180 {
			angleDeg = 240.0
		}
		if angleDeg > 310 {
			angleDeg = 310.0
		}
		wallLen = 0.0
	default: // "closed"
		hemType = "closed"
		R = math.Max(0.08, T*0.1)
		angleDeg = 180.0
		wallLen = math.Max(0.5, hemLen)
	}

	ba := ComputeBendAllowance(state.Params, R, angleDeg)
	curBody := res.Bodies[0].Clone()
	combinedEffect := &Mesh{}

	for i, er := range f.Edges {
		fr, ferr := resolveSheetEdgeFrame(curBody, state, er, reverseDir)
		if ferr != nil {
			return nil, "", ferr
		}
		hemMesh := buildBendAndFlangeSolid(
			f.ID, i,
			fr.A, fr.AxisDir, fr.OutDir, fr.BendNormal,
			0, fr.EdgeLen, 0, 0,
			T, R, angleDeg, wallLen,
		)
		curBody = Union(curBody, hemMesh)
		combinedEffect.Append(hemMesh)

		state.Bends = append(state.Bends, SheetBendRecord{
			ID:            fmt.Sprintf("bend_%s_%d", f.ID, i),
			FeatureID:     f.ID,
			Label:         fmt.Sprintf("%s-褶边%d(%s)", f.Name, i+1, hemType),
			Kind:          "hem",
			AngleDeg:      angleDeg,
			BendRadius:    R,
			Thickness:     T,
			KFactor:       state.Params.KFactor,
			BendAllowance: ba,
			BendDeduction: 0,
			Direction:     fr.BendDirTag,
			Origin:        fr.A,
			AxisDir:       fr.AxisDir,
			OutDir:        fr.OutDir,
			Normal:        fr.BendNormal,
			TMin:          0,
			TMax:          fr.EdgeLen,
		})
	}

	res.Bodies[0] = curBody
	return combinedEffect, "detail", nil
}

// --- Mesh Slicing & Exact Cylindrical Bend / Unbend Deformation ---

// sliceMeshByPlaneScoped splits every triangle of m that crosses plane (p - origin)·uDir = sVal
// (optionally restricted to triangles overlapping [tMin, tMax] along axisDir when !globalSpan).
// Splitting preserves watertightness and FaceIDs with zero T-junctions.
func sliceMeshByPlaneScoped(m *Mesh, origin, axisDir, uDir Vec3, sVal, tMin, tMax float64, globalSpan bool) *Mesh {
	if m == nil || len(m.Tris) == 0 {
		return m
	}
	const eps = 1e-6
	out := &Mesh{
		Verts: append([]Vec3{}, m.Verts...),
		Faces: make(map[TopoID]FaceSurface, len(m.Faces)),
	}
	for k, v := range m.Faces {
		out.Faces[k] = v
	}

	// Cache split points along undirected mesh edges so adjacent triangles share identical vertices.
	type eKey struct{ a, b int }
	edgeCache := map[eKey]int{}
	interpVert := func(i, j int, di, dj float64) int {
		a, b := i, j
		if a > b {
			a, b = b, a
		}
		if idx, ok := edgeCache[eKey{a, b}]; ok {
			return idx
		}
		frac := di / (di - dj)
		if frac < 0 {
			frac = 0
		} else if frac > 1 {
			frac = 1
		}
		p := out.Verts[i].Add(out.Verts[j].Sub(out.Verts[i]).Scale(frac))
		idx := len(out.Verts)
		out.Verts = append(out.Verts, p)
		edgeCache[eKey{a, b}] = idx
		return idx
	}

	for ti, tr := range m.Tris {
		var fid TopoID
		if ti < len(m.FaceIDs) {
			fid = m.FaceIDs[ti]
		}
		v0, v1, v2 := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
		if !globalSpan {
			t0 := v0.Sub(origin).Dot(axisDir)
			t1 := v1.Sub(origin).Dot(axisDir)
			t2 := v2.Sub(origin).Dot(axisDir)
			if math.Max(t0, math.Max(t1, t2)) < tMin-1e-3 || math.Min(t0, math.Min(t1, t2)) > tMax+1e-3 {
				out.Tris = append(out.Tris, tr)
				out.FaceIDs = append(out.FaceIDs, fid)
				continue
			}
		}

		d := [3]float64{
			v0.Sub(origin).Dot(uDir) - sVal,
			v1.Sub(origin).Dot(uDir) - sVal,
			v2.Sub(origin).Dot(uDir) - sVal,
		}
		var pos, neg []int
		for k := 0; k < 3; k++ {
			if d[k] > eps {
				pos = append(pos, k)
			} else if d[k] < -eps {
				neg = append(neg, k)
			}
		}
		if len(pos) == 0 || len(neg) == 0 {
			out.Tris = append(out.Tris, tr)
			out.FaceIDs = append(out.FaceIDs, fid)
			continue
		}

		// Split cleanly: either 1 pos + 1 neg + 1 on-plane (2 tris) or 1 lone + 2 other (3 tris).
		if len(pos) == 1 && len(neg) == 1 {
			// Find the on-plane vertex
			onIdx := 3 - pos[0] - neg[0]
			ip, in, io := pos[0], neg[0], onIdx
			mid := interpVert(tr[ip], tr[in], d[ip], d[in])
			// Preserve original cyclic winding
			if (ip+1)%3 == in {
				out.Tris = append(out.Tris, Tri{tr[ip], mid, tr[io]}, Tri{mid, tr[in], tr[io]})
			} else {
				out.Tris = append(out.Tris, Tri{tr[in], mid, tr[io]}, Tri{mid, tr[ip], tr[io]})
			}
			out.FaceIDs = append(out.FaceIDs, fid, fid)
		} else {
			var lone int
			if len(pos) == 1 {
				lone = pos[0]
			} else {
				lone = neg[0]
			}
			nxt := (lone + 1) % 3
			prv := (lone + 2) % 3
			m1 := interpVert(tr[lone], tr[nxt], d[lone], d[nxt])
			m2 := interpVert(tr[lone], tr[prv], d[lone], d[prv])
			out.Tris = append(out.Tris,
				Tri{tr[lone], m1, m2},
				Tri{m1, tr[nxt], tr[prv]},
				Tri{m1, tr[prv], m2},
			)
			out.FaceIDs = append(out.FaceIDs, fid, fid, fid)
		}
	}
	return out
}

// deformMeshFoldBend smoothly bends a flat sheet mesh across s in [0, BA] by bend.AngleDeg
// around inner radius R with exact bend allowance BA.
func deformMeshFoldBend(m *Mesh, b SheetBendRecord) *Mesh {
	if m == nil || len(m.Tris) == 0 || b.AngleDeg <= 1e-4 || b.BendAllowance <= 1e-6 {
		return m
	}
	const strips = 12
	cur := m.Clone()
	for k := 0; k <= strips; k++ {
		sVal := b.BendAllowance * float64(k) / float64(strips)
		cur = sliceMeshByPlaneScoped(cur, b.Origin, b.AxisDir, b.OutDir, sVal, b.TMin, b.TMax, b.GlobalSpan)
	}

	rad := b.AngleDeg * math.Pi / 180.0
	R := b.BendRadius
	T := b.Thickness
	BA := b.BendAllowance
	uEnd := b.OutDir.Scale(math.Cos(rad)).Add(b.Normal.Scale(math.Sin(rad)))

	for i, v := range cur.Verts {
		rel := v.Sub(b.Origin)
		t := rel.Dot(b.AxisDir)
		if !b.GlobalSpan && (t < b.TMin-0.05 || t > b.TMax+0.05) {
			continue
		}
		s := rel.Dot(b.OutDir)
		if s <= 1e-6 {
			continue
		}
		z := rel.Dot(b.Normal)
		r := (R + T) - z
		if r < 0.01 {
			r = 0.01
		}
		cPt := b.Origin.Add(b.AxisDir.Scale(t)).Add(b.Normal.Scale(R + T))
		if s < BA {
			phi := (s / BA) * rad
			cur.Verts[i] = cPt.Add(b.OutDir.Scale(r * math.Sin(phi))).Add(b.Normal.Scale(-r * math.Cos(phi)))
		} else {
			d := s - BA
			endPt := cPt.Add(b.OutDir.Scale(r * math.Sin(rad))).Add(b.Normal.Scale(-r * math.Cos(rad)))
			cur.Verts[i] = endPt.Add(uEnd.Scale(d))
		}
	}

	// Refresh FaceSurface metadata from deformed triangles.
	refreshDeformedMeshSurfaces(cur)
	out := cur.Weld(1e-6)
	out.Orient()
	return out
}

// deformMeshUnfoldBend is the exact analytical inverse of deformMeshFoldBend:
// maps every vertex in the bend arc and flange back into the flat plane with exact width BA.
func deformMeshUnfoldBend(m *Mesh, b SheetBendRecord) *Mesh {
	if m == nil || len(m.Tris) == 0 || b.AngleDeg <= 1e-4 || b.BendAllowance <= 1e-6 {
		return m
	}
	cur := m.Clone()
	rad := b.AngleDeg * math.Pi / 180.0
	R := b.BendRadius
	T := b.Thickness
	BA := b.BendAllowance
	sinT, cosT := math.Sin(rad), math.Cos(rad)

	for i, v := range cur.Verts {
		rel := v.Sub(b.Origin)
		t := rel.Dot(b.AxisDir)
		if !b.GlobalSpan && (t < b.TMin-0.25 || t > b.TMax+0.25) {
			continue
		}
		qu := rel.Dot(b.OutDir)
		qn := rel.Dot(b.Normal)
		du := qu
		dn := qn - (R + T)

		// Coordinates relative to end tangent plane (phi = rad):
		// dFlange = distance along flange direction u' = (cosT, sinT) past bend end
		// rFlange = radial distance along (sinT, -cosT) from cylinder center
		dFlange := du*cosT + dn*sinT
		rFlange := du*sinT - dn*cosT

		// Check if on fixed side (qu <= 0 and lying in the base sheet z in [-0.2, T+0.2])
		if qu <= 1e-4 && qn >= -0.25 && qn <= T+0.25 && !(rad > math.Pi*0.75 && dFlange > 0.1 && rFlange >= R-0.5 && rFlange <= R+T+0.5) {
			continue
		}

		// Compute polar angle phi from start radial ray (0, -1) toward (+u, +n)
		phi := math.Atan2(du, -dn)
		if phi < -0.15 {
			phi += 2.0 * math.Pi
		}

		// Classify between flange side vs bend arc vs fixed side
		if dFlange >= -1e-4 && (phi >= rad-0.08 || (rad >= math.Pi*0.95 && dFlange > 0.05 && rFlange >= R-0.5 && rFlange <= R+T+0.5)) {
			// Flange side (including any child geometry attached beyond the bend)
			z := (R + T) - rFlange
			s := BA + math.Max(0, dFlange)
			cur.Verts[i] = b.Origin.Add(b.AxisDir.Scale(t)).Add(b.OutDir.Scale(s)).Add(b.Normal.Scale(z))
		} else if phi > 1e-5 && phi < rad+0.05 {
			// Inside bend zone
			r := math.Hypot(du, dn)
			z := (R + T) - r
			if phi > rad {
				phi = rad
			}
			s := (phi / rad) * BA
			cur.Verts[i] = b.Origin.Add(b.AxisDir.Scale(t)).Add(b.OutDir.Scale(s)).Add(b.Normal.Scale(z))
		}
	}

	refreshDeformedMeshSurfaces(cur)
	out := cur.Weld(1e-6)
	out.Orient()
	return out
}

func refreshDeformedMeshSurfaces(m *Mesh) {
	if m == nil || len(m.Tris) == 0 || len(m.FaceIDs) != len(m.Tris) {
		return
	}
	if m.Faces == nil {
		m.Faces = map[TopoID]FaceSurface{}
	}
	triByFace := map[TopoID][]int{}
	for ti, fid := range m.FaceIDs {
		if fid != "" {
			triByFace[fid] = append(triByFace[fid], ti)
		}
	}
	for fid, tris := range triByFace {
		sf := m.Faces[fid]
		var nSum Vec3
		var orig Vec3
		for idx, ti := range tris {
			tr := m.Tris[ti]
			a, b, c := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
			if idx == 0 {
				orig = a
			}
			nSum = nSum.Add(b.Sub(a).Cross(c.Sub(a)))
		}
		if nSum.Len() > 1e-10 {
			nUnit := nSum.Unit()
			planar := true
			for _, ti := range tris {
				for _, vi := range m.Tris[ti] {
					if math.Abs(m.Verts[vi].Sub(orig).Dot(nUnit)) > 0.05 {
						planar = false
						break
					}
				}
				if !planar {
					break
				}
			}
			sf.ID = fid
			sf.Origin = orig
			sf.Normal = nUnit
			sf.Planar = planar
			if planar {
				sf.Kind = SurfacePlane
			} else if sf.Kind == SurfacePlane {
				sf.Kind = SurfaceCylinder
			}
			m.Faces[fid] = sf
		}
	}
}

// --- 5. Sketched Bend (绘制的折弯) ---

func (d *Document) buildSketchedBend(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("绘制的折弯需要已有钣金实体")
	}
	s := d.Sketch(f.SketchID)
	if s == nil {
		return nil, "", fmt.Errorf("绘制的折弯需要包含折弯直线的草图")
	}
	lineA, lineB, err := extractSketchBendLine(s)
	if err != nil {
		return nil, "", err
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	R := state.Params.DefaultBendRadius
	if !sm.UseDefaultRad && sm.BendRadius > 0 {
		R = sm.BendRadius
	}
	angleDeg := sm.AngleDeg
	if angleDeg <= 0 {
		angleDeg = f.Angle
	}
	if angleDeg <= 0 {
		angleDeg = 90.0
	}
	if angleDeg >= 179.0 {
		return nil, "", fmt.Errorf("折弯角度需在 1° 至 178° 之间")
	}

	axisDir := lineB.Sub(lineA).Unit()
	sheetN := s.Plane.Normal().Unit()
	bendN := sheetN
	if sm.ReverseDir || f.Reverse {
		bendN = sheetN.Scale(-1)
	}
	outDir := axisDir.Cross(bendN).Unit()

	// Orient outDir AWAY from the FixedFace reference point (if specified).
	if sm.FixedFace != nil && sm.FixedFace.Point.Sub(lineA).Dot(outDir) > 0 {
		outDir = outDir.Scale(-1)
		axisDir = axisDir.Scale(-1)
	}

	// Place origin on the sheet's outer face along bendN so sheet lies in [0, T] along bendN.
	origin := snapOriginToSheetOuterFace(res.Bodies[0], lineA, bendN, T)

	ba := ComputeBendAllowance(state.Params, R, angleDeg)
	bd := ComputeBendDeduction(state.Params, R, angleDeg)
	// Shift bend start according to position ("bend_centerline" default centers BA on sketch line)
	switch sm.Position {
	case "material_inside":
		origin = origin.Sub(outDir.Scale(ba))
	case "material_outside", "bend_outside":
		// starts at sketch line
	default: // "bend_centerline"
		origin = origin.Sub(outDir.Scale(ba * 0.5))
	}

	dirTag := "UP"
	if bendN.Dot(state.BasePlane.Normal()) < 0 {
		dirTag = "DOWN"
	}

	bend := SheetBendRecord{
		ID:            fmt.Sprintf("bend_%s_0", f.ID),
		FeatureID:     f.ID,
		Label:         fmt.Sprintf("%s-折弯1", f.Name),
		Kind:          "sketchedBend",
		AngleDeg:      angleDeg,
		BendRadius:    R,
		Thickness:     T,
		KFactor:       state.Params.KFactor,
		BendAllowance: ba,
		BendDeduction: bd,
		Direction:     dirTag,
		Origin:        origin,
		AxisDir:       axisDir,
		OutDir:        outDir,
		Normal:        bendN,
		TMin:          0,
		TMax:          lineA.Dist(lineB),
		GlobalSpan:    true,
	}

	bent := deformMeshFoldBend(res.Bodies[0], bend)
	res.Bodies[0] = bent
	state.Bends = append(state.Bends, bend)
	return bent, "detail", nil
}

func extractSketchBendLine(s *Sketch) (Vec3, Vec3, error) {
	for _, e := range s.Entities {
		if e.Kind == EntityLine && len(e.Pts) >= 2 && e.Pts[0].Dist(e.Pts[1]) > 1e-4 {
			return s.Plane.ToWorld(e.Pts[0]), s.Plane.ToWorld(e.Pts[1]), nil
		}
	}
	return Vec3{}, Vec3{}, fmt.Errorf("请在草图中绘制一条折弯直线")
}

func snapOriginToSheetOuterFace(body *Mesh, pt, bendN Vec3, T float64) Vec3 {
	if body == nil || len(body.Verts) == 0 {
		return pt
	}
	minZ := math.Inf(1)
	for _, v := range body.Verts {
		z := v.Sub(pt).Dot(bendN)
		if z < minZ {
			minZ = z
		}
	}
	if math.IsInf(minZ, 1) {
		return pt
	}
	return pt.Add(bendN.Scale(minZ))
}

// --- 6. Jog (转折) ---

func (d *Document) buildJog(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("转折需要已有钣金实体")
	}
	s := d.Sketch(f.SketchID)
	if s == nil {
		return nil, "", fmt.Errorf("转折需要包含折弯直线的草图")
	}
	lineA, lineB, err := extractSketchBendLine(s)
	if err != nil {
		return nil, "", err
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	R := state.Params.DefaultBendRadius
	if !sm.UseDefaultRad && sm.BendRadius > 0 {
		R = sm.BendRadius
	}
	offsetH := sm.Offset
	if offsetH <= 0 {
		offsetH = f.Depth
	}
	if offsetH <= 0 {
		offsetH = 10.0
	}
	angleDeg := sm.AngleDeg
	if angleDeg <= 0 {
		angleDeg = f.Angle
	}
	if angleDeg <= 0 {
		angleDeg = 90.0
	}
	if angleDeg < 10 || angleDeg > 90 {
		return nil, "", fmt.Errorf("转折角度需在 10° 至 90° 之间")
	}

	axisDir := lineB.Sub(lineA).Unit()
	sheetN := s.Plane.Normal().Unit()
	bendN := sheetN
	if sm.ReverseDir || f.Reverse {
		bendN = sheetN.Scale(-1)
	}
	outDir := axisDir.Cross(bendN).Unit()
	if sm.FixedFace != nil && sm.FixedFace.Point.Sub(lineA).Dot(outDir) > 0 {
		outDir = outDir.Scale(-1)
		axisDir = axisDir.Scale(-1)
	}

	origin1 := snapOriginToSheetOuterFace(res.Bodies[0], lineA, bendN, T)
	ba := ComputeBendAllowance(state.Params, R, angleDeg)
	bd := ComputeBendDeduction(state.Params, R, angleDeg)
	rad := angleDeg * math.Pi / 180.0

	// Compute straight web length between the two opposite bends so total normal offset == offsetH.
	// Vertical rise of two equal opposite bends of radius R + T/2 is 2*(R + T/2)*(1 - cos(rad)).
	bendRise := 2.0 * (R + T*0.5) * (1.0 - math.Cos(rad))
	webLen := (offsetH - bendRise) / math.Sin(rad)
	if webLen < 0.2 {
		webLen = 0.2
	}

	dir1 := "UP"
	dir2 := "DOWN"
	if bendN.Dot(state.BasePlane.Normal()) < 0 {
		dir1, dir2 = "DOWN", "UP"
	}

	// First bend: folds moving side UP by +angleDeg around bendN.
	bend1 := SheetBendRecord{
		ID:            fmt.Sprintf("bend_%s_1", f.ID),
		FeatureID:     f.ID,
		Label:         fmt.Sprintf("%s-折弯1", f.Name),
		Kind:          "jog1",
		AngleDeg:      angleDeg,
		BendRadius:    R,
		Thickness:     T,
		KFactor:       state.Params.KFactor,
		BendAllowance: ba,
		BendDeduction: bd,
		Direction:     dir1,
		Origin:        origin1,
		AxisDir:       axisDir,
		OutDir:        outDir,
		Normal:        bendN,
		TMin:          0,
		TMax:          lineA.Dist(lineB),
		GlobalSpan:    true,
	}

	bent1 := deformMeshFoldBend(res.Bodies[0], bend1)

	// Second bend: on the inclined web at distance webLen past bend1, folds BACK by angleDeg
	// around opposite normal so moving half becomes parallel to fixed face at height offsetH!
	uWeb := outDir.Scale(math.Cos(rad)).Add(bendN.Scale(math.Sin(rad))).Unit()
	nWeb := outDir.Scale(-math.Sin(rad)).Add(bendN.Scale(math.Cos(rad))).Unit()
	// Outer face of bend2 is the INNER face of bend1 (shifted by T along nWeb) because bend2 bends in -nWeb!
	bend1InnerEnd := origin1.
		Add(bendN.Scale(R + T)).
		Add(outDir.Scale(R * math.Sin(rad))).
		Add(bendN.Scale(-R * math.Cos(rad)))
	origin2 := bend1InnerEnd.Add(uWeb.Scale(webLen))

	bend2 := SheetBendRecord{
		ID:            fmt.Sprintf("bend_%s_2", f.ID),
		FeatureID:     f.ID,
		Label:         fmt.Sprintf("%s-折弯2", f.Name),
		Kind:          "jog2",
		AngleDeg:      angleDeg,
		BendRadius:    R,
		Thickness:     T,
		KFactor:       state.Params.KFactor,
		BendAllowance: ba,
		BendDeduction: bd,
		Direction:     dir2,
		Origin:        origin2,
		AxisDir:       axisDir,
		OutDir:        uWeb,
		Normal:        nWeb.Scale(-1),
		TMin:          0,
		TMax:          lineA.Dist(lineB),
		GlobalSpan:    true,
	}

	bent2 := deformMeshFoldBend(bent1, bend2)
	res.Bodies[0] = bent2
	state.Bends = append(state.Bends, bend1, bend2)
	return bent2, "detail", nil
}

// --- 7. Closed Corner (闭合角) ---

func (d *Document) buildClosedCorner(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("闭合角需要已有钣金实体")
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	cornerType := sm.CornerType
	if cornerType == "" {
		cornerType = "butt"
	}
	gap := sm.CornerGap
	if gap <= 0 {
		gap = 0.5
	}

	body := res.Bodies[0]
	// Resolve the two adjacent flange faces (either explicitly selected in f.Faces or inferred from adjacent bends).
	var f1, f2 FaceSurface
	if len(f.Faces) >= 2 {
		var err1, err2 error
		if f.Faces[0].TopoID != "" {
			f1, err1 = ResolvePlanarFace(res.Bodies, f.Faces[0].TopoID)
		} else {
			f1 = FaceSurface{Origin: f.Faces[0].Point, Normal: f.Faces[0].Normal.Unit(), Planar: true}
		}
		if f.Faces[1].TopoID != "" {
			f2, err2 = ResolvePlanarFace(res.Bodies, f.Faces[1].TopoID)
		} else {
			f2 = FaceSurface{Origin: f.Faces[1].Point, Normal: f.Faces[1].Normal.Unit(), Planar: true}
		}
		if err1 != nil || err2 != nil {
			return nil, "", fmt.Errorf("闭合角需要两个有效的相邻法兰面")
		}
	} else {
		// Auto-detect a pair of perpendicular edge flanges from SheetMetal bends.
		var b1, b2 *SheetBendRecord
		for i := 0; i < len(state.Bends) && b2 == nil; i++ {
			for j := i + 1; j < len(state.Bends); j++ {
				if math.Abs(state.Bends[i].AxisDir.Dot(state.Bends[j].AxisDir)) < 0.25 {
					b1 = &state.Bends[i]
					b2 = &state.Bends[j]
					break
				}
			}
		}
		if b1 == nil || b2 == nil {
			return nil, "", fmt.Errorf("闭合角需要两个相邻折弯法兰面")
		}
		// Construct corner extension plates closing the corner gap between b1 and b2.
		return d.buildClosedCornerFromBends(f, res, state, *b1, *b2, cornerType, gap)
	}

	// Compute line of intersection between the two selected planar faces.
	lineDir := f1.Normal.Cross(f2.Normal)
	if lineDir.Len() < 0.1 {
		return nil, "", fmt.Errorf("闭合角所选的两个面不能平行")
	}
	lineDir = lineDir.Unit()

	// Find corner point closest to both faces' origins.
	mid := f1.Origin.Add(f2.Origin).Scale(0.5)
	// Project mid onto both planes iteratively (exact for perpendicular/angled planes).
	cornerPt := mid
	for iter := 0; iter < 4; iter++ {
		cornerPt = cornerPt.Sub(f1.Normal.Scale(cornerPt.Sub(f1.Origin).Dot(f1.Normal)))
		cornerPt = cornerPt.Sub(f2.Normal.Scale(cornerPt.Sub(f2.Origin).Dot(f2.Normal)))
	}

	// Determine extension direction along each face toward the corner line.
	extDir1 := f1.Normal.Cross(lineDir).Unit()
	if cornerPt.Sub(f1.Origin).Dot(extDir1) < 0 {
		extDir1 = extDir1.Scale(-1)
	}
	extDir2 := f2.Normal.Cross(lineDir).Unit()
	if cornerPt.Sub(f2.Origin).Dot(extDir2) < 0 {
		extDir2 = extDir2.Scale(-1)
	}

	// Estimate flange height along lineDir from body bounds.
	bMin, bMax := body.Bounds()
	span := bMax.Sub(bMin).Len()
	extH := math.Min(span*0.4, math.Max(T*3, 10.0))
	extLen1 := math.Max(T, state.Params.DefaultBendRadius+T-gap*0.5)
	extLen2 := extLen1
	switch cornerType {
	case "overlap":
		extLen1 += T * 0.5
		extLen2 = math.Max(0.2, extLen2-T*0.5)
	case "underlap":
		extLen2 += T * 0.5
		extLen1 = math.Max(0.2, extLen1-T*0.5)
	}

	// Build two small corner extension prisms and union onto body.
	p1 := buildBoxPrism(f.ID, "corner1", cornerPt, extDir1, lineDir, f1.Normal, -extLen1, -gap*0.5, -extH*0.5, extH*0.5, -T, 0)
	p2 := buildBoxPrism(f.ID, "corner2", cornerPt, extDir2, lineDir, f2.Normal, -extLen2, -gap*0.5, -extH*0.5, extH*0.5, -T, 0)
	eff := p1.Clone()
	eff.Append(p2)
	curBody := Union(Union(body.Clone(), p1), p2)
	res.Bodies[0] = curBody
	return eff, "detail", nil
}

func (d *Document) buildClosedCornerFromBends(f *Feature, res *BuildResult, state *SheetMetalBuildState, b1, b2 SheetBendRecord, cornerType string, gap float64) (*Mesh, string, error) {
	T := state.Params.Thickness
	R := state.Params.DefaultBendRadius
	// Find closest endpoints between bend1 and bend2
	p1A := b1.Origin.Add(b1.AxisDir.Scale(b1.TMin))
	p1B := b1.Origin.Add(b1.AxisDir.Scale(b1.TMax))
	p2A := b2.Origin.Add(b2.AxisDir.Scale(b2.TMin))
	p2B := b2.Origin.Add(b2.AxisDir.Scale(b2.TMax))

	bestD := math.Inf(1)
	var c1, c2 Vec3
	var d1, d2 Vec3
	pairs := []struct {
		a, b   Vec3
		da, db Vec3
	}{
		{p1A, p2A, b1.AxisDir.Scale(-1), b2.AxisDir.Scale(-1)},
		{p1A, p2B, b1.AxisDir.Scale(-1), b2.AxisDir},
		{p1B, p2A, b1.AxisDir, b2.AxisDir.Scale(-1)},
		{p1B, p2B, b1.AxisDir, b2.AxisDir},
	}
	for _, pr := range pairs {
		dist := pr.a.Dist(pr.b)
		if dist < bestD {
			bestD = dist
			c1, c2 = pr.a, pr.b
			d1, d2 = pr.da, pr.db
		}
	}

	rad1 := b1.AngleDeg * math.Pi / 180.0
	rad2 := b2.AngleDeg * math.Pi / 180.0
	u1 := b1.OutDir.Scale(math.Cos(rad1)).Add(b1.Normal.Scale(math.Sin(rad1))).Unit()
	n1 := b1.OutDir.Scale(-math.Sin(rad1)).Add(b1.Normal.Scale(math.Cos(rad1))).Unit()
	u2 := b2.OutDir.Scale(math.Cos(rad2)).Add(b2.Normal.Scale(math.Sin(rad2))).Unit()
	n2 := b2.OutDir.Scale(-math.Sin(rad2)).Add(b2.Normal.Scale(math.Cos(rad2))).Unit()

	// Measure flange heights along u1 and u2 from body bounds
	bMin, bMax := res.Bodies[0].Bounds()
	flangeH := math.Max(T*2, bMax.Sub(bMin).Dot(b1.Normal.Unit())-(R+T))
	if flangeH < T {
		flangeH = 10.0
	}

	ext1 := R + T - gap*0.5
	ext2 := R + T - gap*0.5
	switch cornerType {
	case "overlap":
		ext1 = R + T + T*0.5 - gap*0.5
		ext2 = math.Max(0.2, R-gap*0.5)
	case "underlap":
		ext2 = R + T + T*0.5 - gap*0.5
		ext1 = math.Max(0.2, R-gap*0.5)
	}

	start1 := c1.Add(b1.OutDir.Scale((R + T) * math.Sin(rad1))).Add(b1.Normal.Scale((R + T) * (1 - math.Cos(rad1))))
	start2 := c2.Add(b2.OutDir.Scale((R + T) * math.Sin(rad2))).Add(b2.Normal.Scale((R + T) * (1 - math.Cos(rad2))))

	p1 := buildBoxPrism(f.ID, "corner1", start1, d1, u1, n1, -0.05, math.Max(0.2, ext1), 0, flangeH, 0, T)
	p2 := buildBoxPrism(f.ID, "corner2", start2, d2, u2, n2, -0.05, math.Max(0.2, ext2), 0, flangeH, 0, T)
	eff := p1.Clone()
	eff.Append(p2)
	curBody := Union(Union(res.Bodies[0].Clone(), p1), p2)
	res.Bodies[0] = curBody
	return eff, "detail", nil
}

// --- 8. Vent (通风口) ---

func (d *Document) buildVent(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("通风口需要已有钣金实体")
	}
	s := d.Sketch(f.SketchID)
	if s == nil {
		return nil, "", fmt.Errorf("通风口需要边界草图")
	}
	regions, err := s.Region()
	if err != nil || len(regions) == 0 {
		return nil, "", fmt.Errorf("通风口草图需要闭合边界轮廓")
	}

	sm := f.SheetMetal
	T := state.Params.Thickness
	ribW := sm.RibWidth
	if ribW <= 0 {
		ribW = 2.0
	}
	sparW := sm.SparWidth
	if sparW <= 0 {
		sparW = 2.0
	}
	ribCount := sm.RibCount
	if ribCount <= 0 {
		ribCount = 4
	}
	sparCount := sm.SparCount
	if sparCount <= 0 {
		sparCount = 1
	}

	// Build disjoint vent opening cutters so ribs and spars remain as solid metal without
	// self-intersecting tool meshes!
	cutDepth := T * 3.0
	boundaryCutter, err := ExtrudeSketchTagged(s, ExtrudeOptions{
		Depth:    cutDepth,
		Midplane: true,
	}, f.ID+"_boundary")
	if err != nil {
		return nil, "", err
	}

	outer := regions[0].Outer
	minP, maxP := outer[0], outer[0]
	for _, p := range outer[1:] {
		minP.X, minP.Y = math.Min(minP.X, p.X), math.Min(minP.Y, p.Y)
		maxP.X, maxP.Y = math.Max(maxP.X, p.X), math.Max(maxP.Y, p.Y)
	}
	center := minP.Add(maxP).Scale(0.5)
	rx := (maxP.X - minP.X) * 0.5
	ry := (maxP.Y - minP.Y) * 0.5
	maxR := math.Min(rx, ry)

	// Check if user sketched explicit internal rib lines.
	var explicitRibs []*Mesh
	for i, e := range s.Entities {
		if e.Construction || e.Kind != EntityLine || len(e.Pts) < 2 {
			continue
		}
		mid := e.Pts[0].Add(e.Pts[1]).Scale(0.5)
		if PointInLoop(mid, outer) {
			ribLoop := thickenOpenChain([]Vec2{e.Pts[0], e.Pts[1]}, ribW*0.5, ribW*0.5)
			if rm := extrudeSingleLoop(s.Plane, ribLoop, cutDepth+1.0, fmt.Sprintf("%s_rib%d", f.ID, i)); rm != nil {
				explicitRibs = append(explicitRibs, rm)
			}
		}
	}

	var ventCutter *Mesh
	if len(explicitRibs) > 0 || ribCount <= 0 {
		ventCutter = boundaryCutter
		for _, rm := range explicitRibs {
			ventCutter = Subtract(ventCutter, rm)
		}
		// Subtract concentric spars sequentially (never self-intersecting).
		if sparCount > 0 && maxR > sparW*1.5 {
			for i := 1; i <= sparCount; i++ {
				rMid := maxR * float64(i) / float64(sparCount+1)
				rOut := rMid + sparW*0.5
				rIn := rMid - sparW*0.5
				if rIn <= 0.3 {
					continue
				}
				ringSk := &Sketch{
					Plane: s.Plane,
					Entities: []*Entity{
						{ID: "ro", Kind: EntityCircle, Pts: []Vec2{center}, Radius: rOut},
						{ID: "ri", Kind: EntityCircle, Pts: []Vec2{center}, Radius: rIn},
					},
				}
				if smMesh, err := ExtrudeSketchTagged(ringSk, ExtrudeOptions{Depth: cutDepth + 1.0, Midplane: true}, fmt.Sprintf("%s_spar%d", f.ID, i)); err == nil {
					ventCutter = Subtract(ventCutter, smMesh)
				}
			}
		}
	} else {
		// Construct disjoint 2D annular vent sector openings directly!
		// Radial bands separated by concentric spars; angular sectors separated by radial ribs.
		type rBand struct{ rIn, rOut float64 }
		var bands []rBand
		hubR := math.Max(ribW*0.75, 2.0)
		if hubR >= maxR*0.5 {
			hubR = maxR * 0.2
		}
		outerLimit := math.Hypot(rx, ry) + 1.0
		if sm.BoundaryOffset > 0 {
			maxR = math.Max(hubR+1.0, maxR-sm.BoundaryOffset)
		}
		nBands := sparCount + 1
		prevR := hubR
		for bi := 0; bi < nBands; bi++ {
			var nextR float64
			if bi < sparCount {
				sparCenter := maxR * float64(bi+1) / float64(sparCount+1)
				nextR = sparCenter - sparW*0.5
			} else {
				nextR = maxR
				if math.Abs(rx-ry) > 1.0 {
					nextR = outerLimit
				}
			}
			if nextR > prevR+0.5 {
				bands = append(bands, rBand{rIn: prevR, rOut: nextR})
			}
			if bi < sparCount {
				sparCenter := maxR * float64(bi+1) / float64(sparCount+1)
				prevR = sparCenter + sparW*0.5
			}
		}

		sectors := 2 * ribCount
		stepAng := 2.0 * math.Pi / float64(sectors)
		curBody := res.Bodies[0].Clone()
		combinedCut := &Mesh{}
		slotIdx := 0
		isCircular := len(s.Entities) == 1 && s.Entities[0].Kind == EntityCircle && sm.BoundaryOffset <= 0

		for _, band := range bands {
			// Angular half-padding for rib width at inner and outer radii
			padIn := math.Asin(math.Min(0.85, (ribW*0.5)/math.Max(band.rIn, 0.5)))
			padOut := math.Asin(math.Min(0.85, (ribW*0.5)/math.Max(band.rOut, 0.5)))
			if padIn*2 >= stepAng*0.85 || padOut*2 >= stepAng*0.85 {
				continue
			}
			for si := 0; si < sectors; si++ {
				a0 := float64(si) * stepAng
				a1 := float64(si+1) * stepAng
				arcSegs := 6
				var loop []Vec2
				// Outer arc CCW from a0+padOut to a1-padOut
				for k := 0; k <= arcSegs; k++ {
					ang := (a0 + padOut) + ((a1 - padOut) - (a0 + padOut))*float64(k)/float64(arcSegs)
					loop = append(loop, center.Add(V2(math.Cos(ang)*band.rOut, math.Sin(ang)*band.rOut)))
				}
				// Inner arc CW from a1-padIn back to a0+padIn
				for k := 0; k <= arcSegs; k++ {
					ang := (a1 - padIn) - ((a1 - padIn) - (a0 + padIn))*float64(k)/float64(arcSegs)
					loop = append(loop, center.Add(V2(math.Cos(ang)*band.rIn, math.Sin(ang)*band.rIn)))
				}
				slotMesh := extrudeSingleLoop(s.Plane, loop, cutDepth, fmt.Sprintf("%s_v%d", f.ID, slotIdx))
				if slotMesh == nil {
					continue
				}
				if !isCircular {
					slotMesh = Intersect(slotMesh, boundaryCutter)
					if slotMesh == nil || len(slotMesh.Tris) == 0 || slotMesh.Volume() < 1e-6 {
						continue
					}
				}
				curBody = Subtract(curBody, slotMesh)
				combinedCut.Append(slotMesh)
				slotIdx++
			}
		}
		if len(combinedCut.Tris) == 0 {
			return nil, "", fmt.Errorf("通风口筋与翼梁宽度过大，无有效开孔区域")
		}
		res.Bodies[0] = curBody
		return combinedCut, "detail", nil
	}

	if ventCutter == nil || len(ventCutter.Tris) == 0 || ventCutter.Volume() < 1e-6 {
		return nil, "", fmt.Errorf("通风口筋与翼梁宽度过大，无有效开孔区域")
	}

	res.Bodies[0] = Subtract(res.Bodies[0], ventCutter)
	return ventCutter, "detail", nil
}

func extrudeSingleLoop(pl Plane, loop []Vec2, depth float64, fid string) *Mesh {
	if len(loop) < 3 {
		return nil
	}
	norm := normalized(loop, true)
	tris2 := triangulateLoops([][]Vec2{norm})
	if len(tris2) == 0 {
		return nil
	}
	n := pl.Normal()
	z0, z1 := -depth*0.5, depth*0.5
	at := func(p Vec2, z float64) Vec3 { return pl.ToWorld(p).Add(n.Scale(z)) }
	m := &Mesh{Faces: map[TopoID]FaceSurface{}}
	topID := makeFaceID(fid, "top")
	botID := makeFaceID(fid, "bot")
	sideID := makeFaceID(fid, "side")
	m.Faces[topID] = FaceSurface{ID: topID, FeatureID: fid, Kind: SurfacePlane, Origin: at(norm[0], z1), Normal: n, Planar: true}
	m.Faces[botID] = FaceSurface{ID: botID, FeatureID: fid, Kind: SurfacePlane, Origin: at(norm[0], z0), Normal: n.Scale(-1), Planar: true}
	m.Faces[sideID] = FaceSurface{ID: sideID, FeatureID: fid, Kind: SurfacePlane, Origin: at(norm[0], z0), Normal: pl.XDir, Planar: true}
	for _, t := range tris2 {
		b := len(m.Verts)
		m.Verts = append(m.Verts, at(t[0], z1), at(t[1], z1), at(t[2], z1))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		m.FaceIDs = append(m.FaceIDs, topID)
		b = len(m.Verts)
		m.Verts = append(m.Verts, at(t[0], z0), at(t[2], z0), at(t[1], z0))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2})
		m.FaceIDs = append(m.FaceIDs, botID)
	}
	for i := range norm {
		j := (i + 1) % len(norm)
		b := len(m.Verts)
		m.Verts = append(m.Verts, at(norm[i], z0), at(norm[j], z0), at(norm[j], z1), at(norm[i], z1))
		m.Tris = append(m.Tris, Tri{b, b + 1, b + 2}, Tri{b, b + 2, b + 3})
		m.FaceIDs = append(m.FaceIDs, sideID, sideID)
	}
	out := m.Weld(1e-6)
	out.Orient()
	return out
}

// --- 9. Unfold & Fold (展开 / 折叠) ---

func matchBendSelection(b SheetBendRecord, bendIDs []string, allBends bool) bool {
	if allBends || len(bendIDs) == 0 {
		return true
	}
	for _, id := range bendIDs {
		if id == b.ID || id == b.FeatureID {
			return true
		}
	}
	return false
}

func (d *Document) buildUnfold(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("展开需要已有钣金实体")
	}
	sm := f.SheetMetal
	curBody := res.Bodies[0].Clone()
	unfoldedCount := 0
	// Unfold in reverse creation order (leaves toward base) so child bends unfold cleanly before parents.
	for i := len(state.Bends) - 1; i >= 0; i-- {
		b := &state.Bends[i]
		if b.Unfolded || !matchBendSelection(*b, sm.BendIDs, sm.AllBends) {
			continue
		}
		curBody = deformMeshUnfoldBend(curBody, *b)
		b.Unfolded = true
		unfoldedCount++
	}
	if unfoldedCount == 0 {
		return nil, "", fmt.Errorf("没有可展开的活动折弯")
	}
	res.Bodies[0] = curBody
	return curBody, "detail", nil
}

func (d *Document) buildFold(f *Feature, res *BuildResult) (*Mesh, string, error) {
	state, err := d.ensureSheetMetalState(res)
	if err != nil {
		return nil, "", err
	}
	if len(res.Bodies) == 0 {
		return nil, "", fmt.Errorf("折叠需要已有钣金实体")
	}
	sm := f.SheetMetal
	curBody := res.Bodies[0].Clone()
	foldedCount := 0
	// Fold in forward creation order (base toward leaves) so parent bends establish child bend frames.
	for i := 0; i < len(state.Bends); i++ {
		b := &state.Bends[i]
		if !b.Unfolded || !matchBendSelection(*b, sm.BendIDs, sm.AllBends) {
			continue
		}
		curBody = deformMeshFoldBend(curBody, *b)
		b.Unfolded = false
		foldedCount++
	}
	if foldedCount == 0 {
		return nil, "", fmt.Errorf("没有需要重新折叠的已展开折弯")
	}
	res.Bodies[0] = curBody
	return curBody, "detail", nil
}

// --- 10. Flat Pattern Computation (展平) & 2D DXF Export ---

// ComputeFlatPattern computes the complete 2D developed blank (outer contour, inner cutouts,
// dashed bend centerlines with UP/DOWN callouts, bounding dimensions) and 3D flattened solid mesh.
func ComputeFlatPattern(doc *Document, res *BuildResult) (*FlatPattern, error) {
	if doc == nil || res == nil || res.SheetMetal == nil || len(res.Bodies) == 0 {
		return nil, fmt.Errorf("当前零件不是有效的钣金件")
	}
	state := res.SheetMetal
	flatMesh := res.Bodies[0].Clone()

	// Unfold every still-folded bend in reverse topological order (leaves -> root)
	// and track bend centerline endpoints in the flat plane.
	flatStarts := make([]Vec3, len(state.Bends))
	flatEnds := make([]Vec3, len(state.Bends))
	for i, b := range state.Bends {
		// Bend centerline sits at s = BA/2 in unfolded space, spanning [TMin, TMax] along AxisDir.
		midS := b.BendAllowance * 0.5
		flatStarts[i] = b.Origin.Add(b.AxisDir.Scale(b.TMin)).Add(b.OutDir.Scale(midS))
		flatEnds[i] = b.Origin.Add(b.AxisDir.Scale(b.TMax)).Add(b.OutDir.Scale(midS))
	}

	for i := len(state.Bends) - 1; i >= 0; i-- {
		b := state.Bends[i]
		if !b.Unfolded {
			flatMesh = deformMeshUnfoldBend(flatMesh, b)
			// Also unfold centerline endpoints of any descendant bend (j > i) through bend i!
			for j := i + 1; j < len(state.Bends); j++ {
				flatStarts[j] = unfoldSinglePoint(flatStarts[j], b)
				flatEnds[j] = unfoldSinglePoint(flatEnds[j], b)
			}
		}
	}

	basePlane := state.BasePlane.Orthonormalize()
	outerLoops, innerLoops, flatArea := extractFlat2DContours(flatMesh, basePlane)

	min2 := V2(math.Inf(1), math.Inf(1))
	max2 := V2(math.Inf(-1), math.Inf(-1))
	for _, loop := range outerLoops {
		for _, p := range loop {
			min2.X, min2.Y = math.Min(min2.X, p.X), math.Min(min2.Y, p.Y)
			max2.X, max2.Y = math.Max(max2.X, p.X), math.Max(max2.Y, p.Y)
		}
	}
	if math.IsInf(min2.X, 1) {
		// Fallback to vertex projection bounding box
		for _, v := range flatMesh.Verts {
			p := basePlane.ToLocal(v)
			min2.X, min2.Y = math.Min(min2.X, p.X), math.Min(min2.Y, p.Y)
			max2.X, max2.Y = math.Max(max2.X, p.X), math.Max(max2.Y, p.Y)
		}
	}
	if math.IsInf(min2.X, 1) {
		min2, max2 = V2(0, 0), V2(0, 0)
	}

	// Build 2D + 3D bend centerlines on the top face of the flat blank.
	zTop := state.BaseZMax
	nBase := basePlane.Normal()
	bendLines := make([]FlatBendLine, 0, len(state.Bends))
	for i, b := range state.Bends {
		s2 := basePlane.ToLocal(flatStarts[i])
		e2 := basePlane.ToLocal(flatEnds[i])
		// For global-span bends (SketchedBend / Jog), clip bend centerline cleanly to flat bounding box.
		if b.GlobalSpan && max2.X > min2.X {
			s2, e2 = extendOrClipBendLineToBox(s2, e2, min2, max2)
		}
		wStart := basePlane.ToWorld(s2).Add(nBase.Scale(zTop + 0.05))
		wEnd := basePlane.ToWorld(e2).Add(nBase.Scale(zTop + 0.05))
		dirZh := "向上"
		if b.Direction == "DOWN" {
			dirZh = "向下"
		}
		bendLines = append(bendLines, FlatBendLine{
			ID:            b.ID,
			FeatureID:     b.FeatureID,
			Start:         s2,
			End:           e2,
			WorldStart:    wStart,
			WorldEnd:      wEnd,
			Direction:     b.Direction,
			AngleDeg:      b.AngleDeg,
			BendRadius:    b.BendRadius,
			BendAllowance: b.BendAllowance,
			BendDeduction: b.BendDeduction,
			KFactor:       b.KFactor,
			Label:         fmt.Sprintf("%s %.1f° R%.2f", dirZh, b.AngleDeg, b.BendRadius),
		})
	}

	return &FlatPattern{
		Plane:      basePlane,
		Thickness:  state.Params.Thickness,
		KFactor:    state.Params.KFactor,
		Width:      math.Max(0, max2.X-min2.X),
		Height:     math.Max(0, max2.Y-min2.Y),
		Min:        min2,
		Max:        max2,
		Area:       flatArea,
		OuterLoops: outerLoops,
		InnerLoops: innerLoops,
		BendLines:  bendLines,
		BendCount:  len(bendLines),
		FlatMesh:   flatMesh,
	}, nil
}

func unfoldSinglePoint(v Vec3, b SheetBendRecord) Vec3 {
	rel := v.Sub(b.Origin)
	t := rel.Dot(b.AxisDir)
	if !b.GlobalSpan && (t < b.TMin-0.25 || t > b.TMax+0.25) {
		return v
	}
	rad := b.AngleDeg * math.Pi / 180.0
	R, T, BA := b.BendRadius, b.Thickness, b.BendAllowance
	sinT, cosT := math.Sin(rad), math.Cos(rad)
	du := rel.Dot(b.OutDir)
	dn := rel.Dot(b.Normal) - (R + T)
	if du <= 1e-4 && rel.Dot(b.Normal) >= -0.25 && rel.Dot(b.Normal) <= T+0.25 {
		return v
	}
	dFlange := du*cosT + dn*sinT
	rFlange := du*sinT - dn*cosT
	phi := math.Atan2(du, -dn)
	if phi < -0.15 {
		phi += 2.0 * math.Pi
	}
	if dFlange >= -1e-4 && phi >= rad-0.08 {
		z := (R + T) - rFlange
		return b.Origin.Add(b.AxisDir.Scale(t)).Add(b.OutDir.Scale(BA + math.Max(0, dFlange))).Add(b.Normal.Scale(z))
	}
	if phi > 1e-5 && phi < rad+0.05 {
		r := math.Hypot(du, dn)
		z := (R + T) - r
		if phi > rad {
			phi = rad
		}
		return b.Origin.Add(b.AxisDir.Scale(t)).Add(b.OutDir.Scale((phi / rad) * BA)).Add(b.Normal.Scale(z))
	}
	return v
}

func extendOrClipBendLineToBox(a, b, bMin, bMax Vec2) (Vec2, Vec2) {
	dir := b.Sub(a).Unit()
	if dir.Len() < 0.5 {
		return a, b
	}
	// Liang-Barsky intersection of infinite line a + t*dir with [bMin, bMax]
	tMin, tMax := -1e9, 1e9
	clip := func(p, q float64) bool {
		if math.Abs(p) < 1e-12 {
			return q >= 0
		}
		r := q / p
		if p < 0 {
			if r > tMax {
				return false
			}
			if r > tMin {
				tMin = r
			}
		} else {
			if r < tMin {
				return false
			}
			if r < tMax {
				tMax = r
			}
		}
		return true
	}
	if clip(-dir.X, a.X-bMin.X) && clip(dir.X, bMax.X-a.X) &&
		clip(-dir.Y, a.Y-bMin.Y) && clip(dir.Y, bMax.Y-a.Y) && tMin < tMax {
		return a.Add(dir.Scale(tMin)), a.Add(dir.Scale(tMax))
	}
	return a, b
}

// extractFlat2DContours extracts clean closed 2D outer contour loops (CCW) and inner cutout loops (CW)
// from the top planar face of the flattened sheet mesh.
func extractFlat2DContours(m *Mesh, basePlane Plane) (outerLoops, innerLoops [][]Vec2, area float64) {
	if m == nil || len(m.Tris) == 0 {
		return nil, nil, 0
	}
	n := basePlane.Normal()
	// Group triangles aligned with +n by their z-plane elevation and pick the dominant planar sheet face.
	type planeBucket struct {
		z    float64
		tris []int
		area float64
	}
	var buckets []planeBucket
	for ti, tr := range m.Tris {
		a, b, c := m.Verts[tr[0]], m.Verts[tr[1]], m.Verts[tr[2]]
		cr := b.Sub(a).Cross(c.Sub(a))
		ar := cr.Len() * 0.5
		if ar < 1e-8 {
			continue
		}
		fn := cr.Scale(1.0 / (2.0 * ar))
		if fn.Dot(n) < 0.96 {
			continue
		}
		z := (a.Sub(basePlane.Origin).Dot(n) + b.Sub(basePlane.Origin).Dot(n) + c.Sub(basePlane.Origin).Dot(n)) / 3.0
		placed := false
		for bi := range buckets {
			if math.Abs(buckets[bi].z-z) < 0.2 {
				buckets[bi].tris = append(buckets[bi].tris, ti)
				buckets[bi].area += ar
				placed = true
				break
			}
		}
		if !placed {
			buckets = append(buckets, planeBucket{z: z, tris: []int{ti}, area: ar})
		}
	}
	if len(buckets) == 0 {
		return nil, nil, 0
	}
	best := buckets[0]
	for _, bk := range buckets[1:] {
		if bk.area > best.area {
			best = bk
		}
	}
	area = best.area

	// Quantize 2D coordinates on the dominant face to 1e-4 mm for robust boundary half-edge cancellation.
	type pKey struct{ x, y int64 }
	qKey := func(p Vec2) pKey {
		return pKey{int64(math.Round(p.X * 1e4)), int64(math.Round(p.Y * 1e4))}
	}
	type dirEdge struct{ a, b pKey }
	edgeCount := map[dirEdge]int{}
	keyPt := map[pKey]Vec2{}

	for _, ti := range best.tris {
		tr := m.Tris[ti]
		p := [3]Vec2{
			basePlane.ToLocal(m.Verts[tr[0]]),
			basePlane.ToLocal(m.Verts[tr[1]]),
			basePlane.ToLocal(m.Verts[tr[2]]),
		}
		k := [3]pKey{qKey(p[0]), qKey(p[1]), qKey(p[2])}
		for j := 0; j < 3; j++ {
			keyPt[k[j]] = p[j]
		}
		for j := 0; j < 3; j++ {
			u, v := k[j], k[(j+1)%3]
			if u == v {
				continue
			}
			rev := dirEdge{v, u}
			if edgeCount[rev] > 0 {
				edgeCount[rev]--
				if edgeCount[rev] == 0 {
					delete(edgeCount, rev)
				}
			} else {
				edgeCount[dirEdge{u, v}]++
			}
		}
	}

	// Build adjacency map from remaining boundary directed edges and trace closed loops.
	adj := map[pKey][]pKey{}
	for e, cnt := range edgeCount {
		for c := 0; c < cnt; c++ {
			adj[e.a] = append(adj[e.a], e.b)
		}
	}

	// Deterministic start order
	keys := make([]pKey, 0, len(adj))
	for k := range adj {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].x != keys[j].x {
			return keys[i].x < keys[j].x
		}
		return keys[i].y < keys[j].y
	})

	for _, start := range keys {
		for len(adj[start]) > 0 {
			var loop []Vec2
			cur := start
			for step := 0; step < len(edgeCount)+4; step++ {
				nexts := adj[cur]
				if len(nexts) == 0 {
					break
				}
				nxt := nexts[0]
				adj[cur] = nexts[1:]
				loop = append(loop, keyPt[cur])
				cur = nxt
				if cur == start {
					break
				}
			}
			loop = simplifyFlatLoop(loop)
			if len(loop) < 3 {
				continue
			}
			sa := SignedArea(loop)
			if math.Abs(sa) < 1e-4 {
				continue
			}
			if sa > 0 {
				outerLoops = append(outerLoops, loop)
			} else {
				innerLoops = append(innerLoops, loop)
			}
		}
	}

	// Sort outer loops largest first
	sort.Slice(outerLoops, func(i, j int) bool {
		return SignedArea(outerLoops[i]) > SignedArea(outerLoops[j])
	})
	return outerLoops, innerLoops, area
}

func simplifyFlatLoop(loop []Vec2) []Vec2 {
	if len(loop) < 3 {
		return loop
	}
	// Remove consecutive near-duplicates
	var clean []Vec2
	for _, p := range loop {
		if len(clean) == 0 || clean[len(clean)-1].Dist(p) > 1e-4 {
			clean = append(clean, p)
		}
	}
	if len(clean) >= 2 && clean[0].Dist(clean[len(clean)-1]) <= 1e-4 {
		clean = clean[:len(clean)-1]
	}
	if len(clean) < 3 {
		return clean
	}
	var out []Vec2
	n := len(clean)
	for i := 0; i < n; i++ {
		prev := clean[(i-1+n)%n]
		cur := clean[i]
		next := clean[(i+1)%n]
		d1 := cur.Sub(prev).Unit()
		d2 := next.Sub(cur).Unit()
		if d1.Dot(d2) > 0.99999 && math.Abs(d1.Cross(d2)) < 1e-4 {
			continue
		}
		out = append(out, cur)
	}
	return out
}

// WriteFlatPatternDXF writes a standards-compliant AutoCAD R12 ASCII DXF file
// with separate layers for OUTER_PROFILE, INNER_CUTOUTS, BEND_UP, BEND_DOWN, BEND_NOTES, and BOUNDING_BOX.
func WriteFlatPatternDXF(w io.Writer, fp *FlatPattern) error {
	if fp == nil {
		return fmt.Errorf("缺少展平数据")
	}
	bw := bufio.NewWriter(w)
	line := func(code int, val string) {
		fmt.Fprintf(bw, "%d\n%s\n", code, val)
	}
	num := func(code int, val float64) {
		fmt.Fprintf(bw, "%d\n%.6f\n", code, val)
	}

	// HEADER
	line(0, "SECTION")
	line(2, "HEADER")
	line(9, "$ACADVER")
	line(1, "AC1009")
	line(9, "$INSUNITS")
	line(70, "4") // millimeters
	line(9, "$EXTMIN")
	num(10, fp.Min.X)
	num(20, fp.Min.Y)
	num(30, 0)
	line(9, "$EXTMAX")
	num(10, fp.Max.X)
	num(20, fp.Max.Y)
	num(30, 0)
	line(0, "ENDSEC")

	// TABLES (LTYPE + LAYER)
	line(0, "SECTION")
	line(2, "TABLES")

	// LTYPE table
	line(0, "TABLE")
	line(2, "LTYPE")
	line(70, "2")
	line(0, "LTYPE")
	line(2, "CONTINUOUS")
	line(70, "0")
	line(3, "Solid line")
	line(72, "65")
	line(73, "0")
	num(40, 0)
	line(0, "LTYPE")
	line(2, "DASHED")
	line(70, "0")
	line(3, "Dashed __ __ __")
	line(72, "65")
	line(73, "2")
	num(40, 6.0)
	num(49, 4.0)
	num(49, -2.0)
	line(0, "ENDTAB")

	// LAYER table
	layers := []struct {
		name  string
		color string
		ltype string
	}{
		{"OUTER_PROFILE", "7", "CONTINUOUS"},
		{"INNER_CUTOUTS", "3", "CONTINUOUS"},
		{"BEND_UP", "5", "DASHED"},
		{"BEND_DOWN", "1", "DASHED"},
		{"BEND_NOTES", "2", "CONTINUOUS"},
		{"BOUNDING_BOX", "8", "DASHED"},
	}
	line(0, "TABLE")
	line(2, "LAYER")
	line(70, fmt.Sprintf("%d", len(layers)))
	for _, ly := range layers {
		line(0, "LAYER")
		line(2, ly.name)
		line(70, "0")
		line(62, ly.color)
		line(6, ly.ltype)
	}
	line(0, "ENDTAB")
	line(0, "ENDSEC")

	// ENTITIES
	line(0, "SECTION")
	line(2, "ENTITIES")

	emitLine := func(layer, ltype string, a, b Vec2) {
		line(0, "LINE")
		line(8, layer)
		if ltype != "" {
			line(6, ltype)
		}
		num(10, a.X)
		num(20, a.Y)
		num(30, 0)
		num(11, b.X)
		num(21, b.Y)
		num(31, 0)
	}

	emitText := func(layer string, pos Vec2, height, rotDeg float64, text string) {
		line(0, "TEXT")
		line(8, layer)
		num(10, pos.X)
		num(20, pos.Y)
		num(30, 0)
		num(40, height)
		line(1, text)
		num(50, rotDeg)
	}

	// Outer profile contours
	for _, loop := range fp.OuterLoops {
		for i := range loop {
			emitLine("OUTER_PROFILE", "CONTINUOUS", loop[i], loop[(i+1)%len(loop)])
		}
	}

	// Inner cutout contours
	for _, loop := range fp.InnerLoops {
		for i := range loop {
			emitLine("INNER_CUTOUTS", "CONTINUOUS", loop[i], loop[(i+1)%len(loop)])
		}
	}

	// Bend lines + UP/DOWN callouts
	textH := math.Max(2.0, math.Min(5.0, math.Min(fp.Width, fp.Height)*0.04))
	for _, bl := range fp.BendLines {
		layer := "BEND_UP"
		dirTag := "UP"
		if strings.EqualFold(bl.Direction, "DOWN") {
			layer = "BEND_DOWN"
			dirTag = "DOWN"
		}
		emitLine(layer, "DASHED", bl.Start, bl.End)
		mid := bl.Start.Add(bl.End).Scale(0.5)
		d := bl.End.Sub(bl.Start)
		rot := math.Atan2(d.Y, d.X) * 180.0 / math.Pi
		if rot > 90 || rot < -90 {
			rot += 180
		}
		callout := fmt.Sprintf("%s %.1f DEG R%.2f (BA %.2f)", dirTag, bl.AngleDeg, bl.BendRadius, bl.BendAllowance)
		emitText("BEND_NOTES", mid, textH, rot, callout)
	}

	// Bounding box
	if fp.Width > 0 && fp.Height > 0 {
		c0 := fp.Min
		c1 := V2(fp.Max.X, fp.Min.Y)
		c2 := fp.Max
		c3 := V2(fp.Min.X, fp.Max.Y)
		emitLine("BOUNDING_BOX", "DASHED", c0, c1)
		emitLine("BOUNDING_BOX", "DASHED", c1, c2)
		emitLine("BOUNDING_BOX", "DASHED", c2, c3)
		emitLine("BOUNDING_BOX", "DASHED", c3, c0)
		note := fmt.Sprintf("BLANK %.2f x %.2f mm  T=%.2f mm  K=%.3f", fp.Width, fp.Height, fp.Thickness, fp.KFactor)
		emitText("BEND_NOTES", V2(fp.Min.X, fp.Min.Y-textH*1.6), textH, 0, note)
	}

	line(0, "ENDSEC")
	line(0, "EOF")
	return bw.Flush()
}
