package cad

import (
	"fmt"
	"math"
)

// ComponentDOFInfo summarizes the solved degree-of-freedom state of one component.
type ComponentDOFInfo struct {
	ComponentID  string `json:"componentId"`
	Status       string `json:"status"` // "fixed"|"fully_defined"|"under_defined"|"over_defined"|"unsatisfied"
	Prefix       string `json:"prefix"` // "(f)"|""|"(-)"|"(+)"|"(!)"
	RemainingDOF int    `json:"remainingDof"`
	TransDOF     int    `json:"transDof"`
	RotDOF       int    `json:"rotDof"`
}

// MateSolveInfo summarizes the solved status and residual of one assembly mate.
type MateSolveInfo struct {
	MateID   string  `json:"mateId"`
	Status   string  `json:"status"` // "satisfied"|"redundant"|"unsatisfied"|"suppressed"
	Residual float64 `json:"residual"`
	Error    string  `json:"error,omitempty"`
}

// AssemblySolveResult is returned by SolveAssembly with per-component DOF and per-mate diagnostics.
type AssemblySolveResult struct {
	movedFrames map[string]bool             // active occurrences with changed local poses
	Converged   bool                        `json:"converged"`
	Status      string                      `json:"status"` // "fully_defined"|"under_defined"|"over_defined"|"unsatisfied"
	TotalDOF    int                         `json:"totalDof"`
	MaxResid    float64                     `json:"maxResidual"`
	Iterations  int                         `json:"iterations"`
	Message     string                      `json:"message"`
	CompDOF     map[string]ComponentDOFInfo `json:"compDof"`
	MateStates  map[string]MateSolveInfo    `json:"mateStates"`
}

// AssemblySolveOptions tunes SolveAssembly, including live interactive soft-dragging.
type AssemblySolveOptions struct {
	MaxIter       int     // default 80
	Tolerance     float64 // default 1e-5
	DragCompID    string
	DragTargetPos *Vec3
	DragTargetRot *Quat
	NumericTarget bool // Reduce the stay bias for explicit numeric move/rotate commands.
	SkipDOF       bool
	LengthScale   float64 // default 50.0
}

// InferDefaultMate implements SolidWorks' Quick Mates entity-pair inference rules,
// returning the auto-preselected default mate kind and all geometrically valid mate kinds.
func InferDefaultMate(refA, refB MateRef) (MateKind, []MateKind) {
	kA := classifyMateRefKind(refA)
	kB := classifyMateRefKind(refB)

	// Canonicalize symmetric pair ordering: plane < cyl < axis < point
	rank := func(k string) int {
		switch k {
		case "plane":
			return 0
		case "cyl":
			return 1
		case "axis":
			return 2
		default:
			return 3
		}
	}
	if rank(kA) > rank(kB) {
		kA, kB = kB, kA
	}

	switch {
	case kA == "plane" && kB == "plane":
		return MateCoincident, []MateKind{
			MateCoincident, MateParallel, MatePerpendicular, MateDistance, MateAngle, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kA == "cyl" && kB == "cyl":
		return MateConcentric, []MateKind{
			MateConcentric, MateTangent, MateParallel, MatePerpendicular, MateDistance, MateAngle, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kA == "plane" && kB == "cyl":
		return MateTangent, []MateKind{
			MateTangent, MateCoincident, MateParallel, MatePerpendicular, MateDistance, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kA == "plane" && kB == "axis":
		return MateCoincident, []MateKind{
			MateCoincident, MateParallel, MatePerpendicular, MateDistance, MateAngle, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kA == "cyl" && kB == "axis":
		return MateConcentric, []MateKind{
			MateConcentric, MateParallel, MatePerpendicular, MateDistance, MateAngle, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kA == "axis" && kB == "axis":
		return MateCoincident, []MateKind{
			MateCoincident, MateConcentric, MateParallel, MatePerpendicular, MateDistance, MateAngle, MateLimitDistance, MateLimitAngle, MateLock,
		}
	case kB == "point":
		return MateCoincident, []MateKind{
			MateCoincident, MateDistance, MateLimitDistance, MateLock,
		}
	default:
		return MateCoincident, []MateKind{
			MateCoincident, MateLock,
		}
	}
}

func classifyMateRefKind(r MateRef) string {
	switch r.RefKind {
	case "vertex", "origin", "point":
		return "point"
	case "plane":
		return "plane"
	case "axis":
		return "axis"
	case "face":
		if r.Radius > 1e-9 {
			return "cyl"
		}
		return "plane"
	case "edge":
		if r.Radius > 1e-9 {
			return "cyl"
		}
		if r.LocalAxis.Len() > 0.5 || r.LocalNormal.Len() > 0.5 {
			return "axis"
		}
		return "point"
	default:
		if r.Radius > 1e-9 {
			return "cyl"
		}
		if r.LocalNormal.Len() > 0.5 {
			return "plane"
		}
		if r.LocalAxis.Len() > 0.5 {
			return "axis"
		}
		return "point"
	}
}

type worldRef struct {
	compIdx int
	p       Vec3
	r       Vec3
	u       Vec3
	t1      Vec3
	t2      Vec3
	radius  float64
	kind    string
	valid   bool
}

type mateRowSpan struct {
	mate          *Mate
	start         int
	count         int
	hasInequality bool
}

type asmSolver struct {
	transmissions map[*Mate]MechanicalPhaseState
	doc           *AssemblyDoc
	freeComps     []*AssemblyComponent
	compIdx       map[string]int // component ID -> index in freeComps (-1 if fixed)
	compByID      map[string]*AssemblyComponent
	poses         []Pose // working poses for freeComps
	initPoses     []Pose // initial poses before drag for stay-still regularization
	ls            float64
	invLs         float64
	alignSign     map[string]float64 // resolved alignment sign (+1 / -1) per mate ID
	invalidMates  map[string]string  // validation error per mate ID
}

// SolveAssembly solves all active rigid-body mates on SE(3) using analytical Jacobians
// and damped Levenberg-Marquardt, optionally performing two-stage soft-target dragging
// and QR-based per-component DOF classification.
func SolveAssembly(doc *AssemblyDoc, opts AssemblySolveOptions) AssemblySolveResult {
	if doc.HasFlexible() {
		return solveFlexible(doc, opts)
	}
	if doc != nil && len(doc.Components) >= 4 && (len(doc.Mates) > 0 || opts.DragCompID != "") {
		if groups := assemblyIslands(doc); len(groups) > 1 {
			return solveAssemblyIslands(groups, opts)
		}
	}
	return solveMateSystem(doc, opts)
}

func solveMateSystem(doc *AssemblyDoc, opts AssemblySolveOptions) AssemblySolveResult {
	res := AssemblySolveResult{
		Converged:  true,
		Status:     "fully_defined",
		Message:    "完全定义",
		CompDOF:    make(map[string]ComponentDOFInfo),
		MateStates: make(map[string]MateSolveInfo),
	}
	if doc == nil {
		return res
	}
	if opts.MaxIter <= 0 {
		opts.MaxIter = 80
	}
	if opts.Tolerance <= 0 {
		opts.Tolerance = 1e-7
	}
	ls := opts.LengthScale
	if ls <= 0 {
		ls = 50.0
	}

	sol := &asmSolver{
		doc:          doc,
		compIdx:      make(map[string]int),
		compByID:     make(map[string]*AssemblyComponent),
		ls:           ls,
		invLs:        1.0 / ls,
		alignSign:    make(map[string]float64),
		invalidMates: make(map[string]string),
	}

	for _, c := range doc.Components {
		c.Pose = c.Pose.Normalized()
		sol.compByID[c.ID] = c
		if c.Suppressed {
			continue
		}
		if c.Fixed {
			sol.compIdx[c.ID] = -1
			res.CompDOF[c.ID] = ComponentDOFInfo{
				ComponentID: c.ID,
				Status:      "fixed",
				Prefix:      "(f)",
			}
		} else {
			idx := len(sol.freeComps)
			sol.compIdx[c.ID] = idx
			sol.freeComps = append(sol.freeComps, c)
			sol.poses = append(sol.poses, c.Pose)
			sol.initPoses = append(sol.initPoses, c.Pose)
		}
	}

	// Capture default LockRelPose and auto alignment signs before iterations.
	sol.prepareMates()
	sol.prepareTransmissions()

	// Pre-condition 180-degree saddle points and exact-zero angle gradients.
	sol.escapeSaddles()

	isDrag := opts.DragCompID != "" && (opts.DragTargetPos != nil || opts.DragTargetRot != nil)
	if len(sol.freeComps) > 0 {
		if isDrag {
			opts = sol.clampDragTargetPos(sol.clampDragTargetRot(opts))
			// Stage 1: soft-drag pull + hard mates + tiny stay-still regularization.
			dragIters := opts.MaxIter
			if dragIters > 25 {
				dragIters = 25
			}
			it1 := sol.runLM(dragIters, opts.Tolerance, true, opts)
			// Stage 2: hard-only polish so active mates stay exact to < 1e-5 mm.
			it2 := sol.runLM(10, opts.Tolerance*0.1, false, AssemblySolveOptions{})
			res.Iterations = it1 + it2
		} else {
			if len(sol.transmissions) == 0 {
				sol.seedConcentricFrames()
			}
			res.Iterations = sol.runLM(opts.MaxIter, opts.Tolerance, false, AssemblySolveOptions{})
		}
		// Write solved poses back into the document components.
		for i, c := range sol.freeComps {
			c.Pose = sol.poses[i].Normalized()
		}
	}

	// Evaluate the same signed alignment constraints used by the solver.
	rHard, jHard, spans := sol.assemble(false, AssemblySolveOptions{}, false)
	maxResid := 0.0
	for _, v := range rHard {
		if av := math.Abs(v); av > maxResid {
			maxResid = av
		}
	}
	res.MaxResid = maxResid
	res.Converged = maxResid < 1e-2

	// Populate per-mate residual & status.
	unsatComps := make(map[string]bool)
	mateResids := make(map[string]float64)
	for _, m := range doc.Mates {
		if m.Suppressed {
			res.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "suppressed"}
			continue
		}
		if len(m.BrokenRefs) > 0 {
			res.Converged = false
			markMateComponents(m, unsatComps)
			res.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "dangling", Error: m.Error}
			continue
		}
		if errMsg, bad := sol.invalidMates[m.ID]; bad {
			m.Error = errMsg
			res.Converged = false
			markMateComponents(m, unsatComps)
			res.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "unsatisfied", Error: errMsg}
			continue
		}
		m.Error = ""
		res.MateStates[m.ID] = MateSolveInfo{MateID: m.ID, Status: "satisfied"}
	}
	for _, sp := range spans {
		mMax := 0.0
		for i := sp.start; i < sp.start+sp.count; i++ {
			if av := math.Abs(rHard[i]); av > mMax {
				mMax = av
			}
		}
		mateResids[sp.mate.ID] = mMax
		st := "satisfied"
		errMsg := ""
		residTol := 1e-2
		if sp.mate.Kind.IsLimit() {
			residTol = 1e-5
		}
		if mMax > residTol {
			res.Converged = false
			st = "unsatisfied"
			errMsg = fmt.Sprintf("配合残差 %.6g mm 超出容差", mMax)
			markMateComponents(sp.mate, unsatComps)
		}
		sp.mate.Error = errMsg
		res.MateStates[sp.mate.ID] = MateSolveInfo{
			MateID:   sp.mate.ID,
			Status:   st,
			Residual: mMax,
			Error:    errMsg,
		}
	}

	sol.finishTransmissions(&res, unsatComps)
	if opts.SkipDOF {
		// Fast path during interactive pointermove ticks.
		for _, c := range sol.freeComps {
			st, pref := "under_defined", "(-)"
			if unsatComps[c.ID] {
				st, pref = "unsatisfied", "(!)"
			}
			res.CompDOF[c.ID] = ComponentDOFInfo{
				ComponentID: c.ID,
				Status:      st,
				Prefix:      pref,
			}
		}
		if !res.Converged {
			res.Status = "unsatisfied"
			res.Message = "存在无法满足的配合"
		} else {
			res.Status = "under_defined"
			res.Message = "拖动中"
		}
		return res
	}

	// QR-based row-space analysis for exact per-component DOF and redundancy detection.
	// Exclude non-degenerate inequality rows so bounded DOFs are never locked as equalities.
	spansDOF := spans
	for _, span := range spans {
		if span.hasInequality {
			_, jHard, spansDOF = sol.assemble(false, AssemblySolveOptions{}, true)
			break
		}
	}
	nFree := len(sol.freeComps)
	nCols := nFree * 6
	redundantComps := make(map[string]bool)
	var rank int
	var qCols [][]float64
	if nCols > 0 && len(jHard) > 0 {
		var rowOrder []int
		rank, rowOrder, qCols = pivotedQRRowSpace(jHard, 1e-5)
		if len(jHard) > rank {
			kept := make([]bool, len(jHard))
			for i := 0; i < rank; i++ {
				kept[rowOrder[i]] = true
			}
			// A mate is truly redundant only if removing all of its rows does NOT reduce
			// the Jacobian rank. Partial row overlap between two essential mates (such as
			// Concentric + planar Coincident on a shaft-in-hole, which share normal alignment
			// while each removing unique DOFs) is geometrically consistent and NOT over-defined!
			activeSpan := make([]bool, len(spansDOF))
			for si := range spansDOF {
				activeSpan[si] = true
			}
			// Check in reverse order so later duplicate mates are flagged redundant first.
			for si := len(spansDOF) - 1; si >= 0; si-- {
				sp := spansDOF[si]
				if sp.hasInequality {
					// A non-degenerate limit mate carries an independent bound constraint
					// even when its always-on parallel rows overlap another mate.
					continue
				}
				hasUnkept := false
				for r := sp.start; r < sp.start+sp.count; r++ {
					if !kept[r] {
						hasUnkept = true
						break
					}
				}
				// A locked angle uses a unit angular derivative, while a
				// regular angle uses a cosine derivative. Pivoting can select
				// the later duplicate solely because its gradient is larger.
				if !hasUnkept && !sp.mate.Kind.IsLimit() {
					continue
				}
				if nCols >= 36 && sol.addsLocalRank(jHard, sp) {
					continue
				}
				// Build J without span si (and any already-flagged redundant spans).
				subJ := make([][]float64, 0, len(jHard)-sp.count)
				for sj, other := range spansDOF {
					if sj == si || !activeSpan[sj] {
						continue
					}
					for r := other.start; r < other.start+other.count; r++ {
						subJ = append(subJ, jHard[r])
					}
				}
				subRank := 0
				if len(subJ) > 0 {
					subRank, _, _ = pivotedQRRowSpace(subJ, 1e-5)
				}
				if subRank == rank {
					activeSpan[si] = false
					ms := res.MateStates[sp.mate.ID]
					if ms.Status == "satisfied" {
						ms.Status = "redundant"
						res.MateStates[sp.mate.ID] = ms
					}
					markMateComponents(sp.mate, redundantComps)
				}
			}
		}
	}

	totalDOF := nCols - rank
	if totalDOF < 0 {
		totalDOF = 0
	}
	res.TotalDOF = totalDOF

	hasUnsat := false
	hasOver := false
	hasUnder := false

	for i, c := range sol.freeComps {
		tDOF, rDOF, remDOF := 3, 3, 6
		if rank > 0 && len(qCols) == nCols {
			tDOF, rDOF, remDOF = componentNullSpaceDOF(qCols, i*6, rank)
		}
		info := ComponentDOFInfo{
			ComponentID:  c.ID,
			RemainingDOF: remDOF,
			TransDOF:     tDOF,
			RotDOF:       rDOF,
		}
		switch {
		case unsatComps[c.ID]:
			info.Status = "unsatisfied"
			info.Prefix = "(!)"
			hasUnsat = true
		case remDOF == 0 && redundantComps[c.ID]:
			info.Status = "over_defined"
			info.Prefix = "(+)"
			hasOver = true
		case remDOF == 0:
			info.Status = "fully_defined"
			info.Prefix = ""
		default:
			info.Status = "under_defined"
			info.Prefix = "(-)"
			hasUnder = true
		}
		res.CompDOF[c.ID] = info
	}

	// Also check if all components are fixed yet a mate failed (fixed-vs-fixed conflict).
	for _, ms := range res.MateStates {
		if ms.Status == "unsatisfied" {
			hasUnsat = true
		}
	}

	res.setDefinition(hasUnsat, hasOver, hasUnder)
	return res
}

func (res *AssemblySolveResult) setDefinition(hasUnsat, hasOver, hasUnder bool) {
	switch {
	case hasUnsat || !res.Converged:
		res.Status = "unsatisfied"
		res.Message = "存在无法满足的配合"
	case hasOver:
		res.Status = "over_defined"
		res.Message = "过定义（存在冗余配合）"
	case hasUnder || res.TotalDOF > 0:
		res.Status = "under_defined"
		res.Message = fmt.Sprintf("欠定义（剩余 %d 个自由度）", res.TotalDOF)
	default:
		res.Status = "fully_defined"
		res.Message = "完全定义"
	}
}

func markMateComponents(m *Mate, set map[string]bool) {
	if m.RefA.ComponentID != "" {
		set[m.RefA.ComponentID] = true
	}
	if m.RefB.ComponentID != "" {
		set[m.RefB.ComponentID] = true
	}
	if m.RefC != nil && m.RefC.ComponentID != "" {
		set[m.RefC.ComponentID] = true
	}
	if m.RefD != nil && m.RefD.ComponentID != "" {
		set[m.RefD.ComponentID] = true
	}
}

// componentNullSpaceDOF computes exact translational (0..3), rotational (0..3), and total (0..6)
// remaining DOF for component at column offset colStart from orthonormal rowspace basis qCols.
func componentNullSpaceDOF(qCols [][]float64, colStart, rank int) (transDOF, rotDOF, totalDOF int) {
	// N_ii[a][b] = delta_ab - sum_{p=0}^{rank-1} qCols[colStart+a][p] * qCols[colStart+b][p]
	nii := make([][]float64, 6)
	for a := 0; a < 6; a++ {
		nii[a] = make([]float64, 6)
		for b := 0; b < 6; b++ {
			var dot float64
			for p := 0; p < rank; p++ {
				dot += qCols[colStart+a][p] * qCols[colStart+b][p]
			}
			if a == b {
				nii[a][b] = 1.0 - dot
			} else {
				nii[a][b] = -dot
			}
		}
	}
	tBlock := [][]float64{
		nii[0][:3],
		nii[1][:3],
		nii[2][:3],
	}
	rBlock := [][]float64{
		nii[3][3:],
		nii[4][3:],
		nii[5][3:],
	}
	tRank, _, _ := pivotedQRRowSpace(tBlock, 1e-3)
	rRank, _, _ := pivotedQRRowSpace(rBlock, 1e-3)
	allRank, _, _ := pivotedQRRowSpace(nii, 1e-3)
	if tRank > 3 {
		tRank = 3
	}
	if rRank > 3 {
		rRank = 3
	}
	if allRank > 6 {
		allRank = 6
	}
	return tRank, rRank, allRank
}

func (s *asmSolver) poseOf(compID string) (Pose, int, bool) {
	if compID == "" {
		return IdentityPose(), -1, true
	}
	c, ok := s.compByID[compID]
	if !ok || c == nil || c.Suppressed {
		return IdentityPose(), -1, false
	}
	idx, ok := s.compIdx[compID]
	if !ok {
		return IdentityPose(), -1, false
	}
	if idx < 0 {
		return c.Pose.Normalized(), -1, true
	}
	return s.poses[idx], idx, true
}

func (s *asmSolver) evalRef(ref MateRef) worldRef {
	pose, idx, ok := s.poseOf(ref.ComponentID)
	if !ok {
		return worldRef{}
	}
	return mateWorldRef(ref, pose, idx)
}

func mateWorldRef(ref MateRef, pose Pose, idx int) worldRef {
	if ref.ComponentID == "" {
		// Assembly standard reference plane / origin.
		p := ref.LocalPoint
		u := ref.LocalNormal.Unit()
		if u.Len() < 0.5 {
			u = ref.LocalAxis.Unit()
		}
		if ref.RefKind == "plane" && u.Len() < 0.5 {
			u = mirrorSupport(string(ref.TopoID)).Normal()
		}
		pl := PlaneFromNormal(Vec3{}, u)
		return worldRef{
			compIdx: -1,
			p:       p,
			r:       Vec3{},
			u:       u,
			t1:      pl.XDir,
			t2:      pl.YDir,
			radius:  ref.Radius,
			kind:    classifyMateRefKind(ref),
			valid:   true,
		}
	}
	r := pose.TransformDir(ref.LocalPoint)
	p := pose.Pos.Add(r)

	uLoc := ref.LocalNormal.Unit()
	if uLoc.Len() < 0.5 {
		uLoc = ref.LocalAxis.Unit()
	}
	if ref.RefKind == "axis" || (ref.RefKind == "edge" && ref.LocalAxis.Len() > 0.5) {
		if ref.LocalAxis.Len() > 0.5 {
			uLoc = ref.LocalAxis.Unit()
		}
	}
	var u, t1, t2 Vec3
	if uLoc.Len() > 0.5 {
		pl := PlaneFromNormal(Vec3{}, uLoc)
		u = pose.TransformDir(uLoc).Unit()
		t1 = pose.TransformDir(pl.XDir).Unit()
		t2 = pose.TransformDir(pl.YDir).Unit()
	}
	return worldRef{
		compIdx: idx,
		p:       p,
		r:       r,
		u:       u,
		t1:      t1,
		t2:      t2,
		radius:  ref.Radius,
		kind:    classifyMateRefKind(ref),
		valid:   true,
	}
}

func (s *asmSolver) prepareMates() {
	for _, m := range s.doc.Mates {
		if m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		if m.Kind.IsLimit() {
			if _, _, err := m.limitRefs(func(id string) *AssemblyComponent { return s.compByID[id] }); err != nil {
				s.invalidMates[m.ID] = err.Error()
				continue
			}
		}
		// port-assembly-ext
		if s.prepareExtMate(m) {
			continue
		}
		// Initialize LockRelPose for MateLock or Concentric with LockRotation.
		if (m.Kind == MateLock || (m.Kind == MateConcentric && m.LockRotation)) && m.LockRelPose == nil {
			pA, _, okA := s.poseOf(m.RefA.ComponentID)
			pB, _, okB := s.poseOf(m.RefB.ComponentID)
			if okA && okB {
				rel := pA.Inverse().Mul(pB)
				m.LockRelPose = &rel
			}
		}

		// Determine alignment sign (+1 aligned, -1 antiAligned).
		switch m.Alignment {
		case "aligned":
			s.alignSign[m.ID] = 1.0
		case "antiAligned":
			s.alignSign[m.ID] = -1.0
		default: // "auto" or ""
			rA := s.evalRef(m.RefA)
			rB := s.evalRef(m.RefB)
			if m.Kind == MateCoincident && rA.kind == "plane" && rB.kind == "plane" {
				// SolidWorks default: opposing outward normals meet.
				s.alignSign[m.ID] = -1.0
			} else if m.Kind == MateTangent && ((rA.kind == "plane" && rB.kind == "cyl") || (rA.kind == "cyl" && rB.kind == "plane")) {
				// Choose whichever side of the plane the cylinder currently sits on (default +1).
				var pl, cy worldRef
				if rA.kind == "plane" {
					pl, cy = rA, rB
				} else {
					pl, cy = rB, rA
				}
				side := cy.p.Sub(pl.p).Dot(pl.u)
				sign := 1.0
				if side < -1e-6 {
					sign = -1.0
				}
				if m.Flip {
					sign = -sign
				}
				s.alignSign[m.ID] = sign
			} else if rA.u.Len() > 0.5 && rB.u.Len() > 0.5 {
				if rA.u.Dot(rB.u) < 0 {
					s.alignSign[m.ID] = -1.0
				} else {
					s.alignSign[m.ID] = 1.0
				}
			} else {
				s.alignSign[m.ID] = 1.0
			}
		}
	}
}

// escapeSaddles nudges free components out of exact 180-degree parallel/concentric
// saddle points and zero-gradient angle configurations before LM starts.
func (s *asmSolver) escapeSaddles() {
	for _, m := range s.doc.Mates {
		if m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		rA := s.evalRef(m.RefA)
		rB := s.evalRef(m.RefB)
		if !rA.valid || !rB.valid {
			continue
		}
		if m.Kind.IsLimit() {
			s.escapeLimitSaddle(m, rA, rB)
			continue
		}
		// port-assembly-ext
		if s.escapeExtSaddle(m, rA, rB) {
			continue
		}
		if rA.u.Len() < 0.5 || rB.u.Len() < 0.5 {
			continue
		}
		switch m.Kind {
		case MateCoincident, MateConcentric, MateParallel, MateDistance:
			if m.Kind == MateCoincident && !(rA.kind == "plane" && rB.kind == "plane") &&
				!((rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl")) {
				continue
			}
			if m.Kind == MateDistance && !(rA.kind == "plane" && rB.kind == "plane") &&
				!((rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl")) {
				continue
			}
			sign := s.alignSign[m.ID]
			dot := sign * rA.u.Dot(rB.u)
			if dot < -0.95 {
				// Flip the free component 180 degrees around rA.t1 to escape the unstable saddle.
				if rB.compIdx >= 0 {
					qFlip := QuatFromAxisAngle(rA.t1, math.Pi)
					s.poses[rB.compIdx].Rot = qFlip.Mul(s.poses[rB.compIdx].Rot).Normalize()
				} else if rA.compIdx >= 0 {
					qFlip := QuatFromAxisAngle(rB.t1, math.Pi)
					s.poses[rA.compIdx].Rot = qFlip.Mul(s.poses[rA.compIdx].Rot).Normalize()
				}
			}
		case MateAngle:
			theta := m.Value * math.Pi / 180.0
			if m.Flip {
				theta = math.Pi - theta
			}
			if theta > 0.01 && theta < math.Pi-0.01 {
				if rA.u.Cross(rB.u).Len() < 1e-5 && math.Abs(rA.u.Dot(rB.u)-math.Cos(theta)) > 1e-3 {
					if rB.compIdx >= 0 {
						qNudge := QuatFromAxisAngle(rA.t1, 0.08)
						s.poses[rB.compIdx].Rot = qNudge.Mul(s.poses[rB.compIdx].Rot).Normalize()
					} else if rA.compIdx >= 0 {
						qNudge := QuatFromAxisAngle(rB.t1, 0.08)
						s.poses[rA.compIdx].Rot = qNudge.Mul(s.poses[rA.compIdx].Rot).Normalize()
					}
				}
			}
		}
	}
}

func (s *asmSolver) runLM(maxIter int, tol float64, includeDrag bool, opts AssemblySolveOptions) int {
	nCols := len(s.freeComps) * 6
	if nCols == 0 {
		return 0
	}
	lambda := 1e-3
	iters := 0
	r, jac, _ := s.assemble(includeDrag, opts, false)
	if len(r) == 0 {
		return 0
	}
	cost := 0.5 * dotSlice(r, r)

	for iter := 0; iter < maxIter; iter++ {
		iters = iter + 1
		maxR := 0.0
		for _, v := range r {
			if av := math.Abs(v); av > maxR {
				maxR = av
			}
		}
		if !includeDrag && maxR < tol {
			break
		}

		// Build normal equations A = J^T J, g = -J^T r.
		ata := make([][]float64, nCols)
		g := make([]float64, nCols)
		for i := 0; i < nCols; i++ {
			ata[i] = make([]float64, nCols)
		}
		for ri := range r {
			row := jac[ri]
			rv := r[ri]
			for i := 0; i < nCols; i++ {
				ji := row[i]
				if ji == 0 {
					continue
				}
				g[i] -= ji * rv
				for j := i; j < nCols; j++ {
					if jj := row[j]; jj != 0 {
						ata[i][j] += ji * jj
					}
				}
			}
		}
		for i := 0; i < nCols; i++ {
			for j := i + 1; j < nCols; j++ {
				ata[j][i] = ata[i][j]
			}
		}

		accepted := false
		for try := 0; try < 10; try++ {
			damped := make([][]float64, nCols)
			for i := 0; i < nCols; i++ {
				damped[i] = append([]float64{}, ata[i]...)
			}
			// Use SO(3)-isotropic damping per component's 6-DOF block (translation and
			// length-scaled rotation share mm units) so rank-deficient minimum-norm steps
			// stay rotationally invariant, do not overshoot unilateral limit boundaries
			// sideways, and do not amplify near-zero rotational lever arms over translation.
			for ci := 0; ci < len(s.freeComps); ci++ {
				b := ci * 6
				diag := (ata[b+0][b+0] + ata[b+1][b+1] + ata[b+2][b+2] +
					ata[b+3][b+3] + ata[b+4][b+4] + ata[b+5][b+5]) / 6.0
				if diag < 1e-4 {
					diag = 1e-4
				}
				dVal := lambda*diag + 1e-9
				for k := 0; k < 6; k++ {
					damped[b+k][b+k] += dVal
				}
			}
			dx, ok := solveDense(damped, g)
			if !ok {
				lambda = math.Min(lambda*5, 1e8)
				continue
			}

			// Clamp excessive rotation step per iteration for numerical stability.
			maxAng := 0.0
			for ci := 0; ci < len(s.freeComps); ci++ {
				dw := V3(dx[ci*6+3], dx[ci*6+4], dx[ci*6+5]).Scale(s.invLs)
				if l := dw.Len(); l > maxAng {
					maxAng = l
				}
			}
			if maxAng > 0.6 {
				scale := 0.6 / maxAng
				for i := range dx {
					dx[i] *= scale
				}
			}

			saved := append([]Pose{}, s.poses...)
			for ci := 0; ci < len(s.freeComps); ci++ {
				dt := V3(dx[ci*6+0], dx[ci*6+1], dx[ci*6+2])
				dw := V3(dx[ci*6+3], dx[ci*6+4], dx[ci*6+5]).Scale(s.invLs)
				s.poses[ci] = saved[ci].Perturb(dt, dw)
			}

			rNew, jNew, _ := s.assemble(includeDrag, opts, false)
			costNew := 0.5 * dotSlice(rNew, rNew)
			if costNew < cost || math.Abs(cost-costNew) < 1e-18 {
				r, jac, cost = rNew, jNew, costNew
				lambda = math.Max(lambda/3.0, 1e-9)
				accepted = true
				if norm(dx) < 1e-11 {
					return iters
				}
				break
			}
			s.poses = saved
			lambda = math.Min(lambda*5.0, 1e8)
		}
		if !accepted {
			break
		}
	}
	return iters
}

func dotSlice(a, b []float64) float64 {
	var sum float64
	for i := range a {
		sum += a[i] * b[i]
	}
	return sum
}

func (s *asmSolver) assemble(includeDrag bool, opts AssemblySolveOptions, forDOF bool) ([]float64, [][]float64, []mateRowSpan) {
	nCols := len(s.freeComps) * 6
	var res []float64
	var jac [][]float64
	var spans []mateRowSpan

	emit := func(rVal float64, row []float64) {
		res = append(res, rVal)
		jac = append(jac, row)
	}
	newRow := func() []float64 {
		return make([]float64, nCols)
	}

	addGradPoint := func(row []float64, compIdx int, rVec, gp Vec3) {
		if compIdx < 0 {
			return
		}
		base := compIdx * 6
		row[base+0] += gp.X
		row[base+1] += gp.Y
		row[base+2] += gp.Z
		gw := rVec.Cross(gp).Scale(s.invLs)
		row[base+3] += gw.X
		row[base+4] += gw.Y
		row[base+5] += gw.Z
	}
	addGradDir := func(row []float64, compIdx int, uVec, gu Vec3) {
		if compIdx < 0 {
			return
		}
		base := compIdx * 6
		gw := uVec.Cross(gu).Scale(s.invLs)
		row[base+3] += gw.X
		row[base+4] += gw.Y
		row[base+5] += gw.Z
	}

	// Primitive P1: (pB - pA) · nA - dist = 0
	emitP1 := func(a, b worldRef, nA Vec3, dist float64) {
		d := b.p.Sub(a.p)
		row := newRow()
		addGradPoint(row, b.compIdx, b.r, nA)
		addGradPoint(row, a.compIdx, a.r, nA.Scale(-1))
		addGradDir(row, a.compIdx, nA, d)
		emit(d.Dot(nA)-dist, row)
	}

	// Primitive P2: Ls * (vA · vB - targetCos) = 0
	emitP2 := func(compA int, vA Vec3, compB int, vB Vec3, targetCos float64) {
		row := newRow()
		addGradDir(row, compA, vA, vB.Scale(s.ls))
		addGradDir(row, compB, vB, vA.Scale(s.ls))
		emit(s.ls*(vA.Dot(vB)-targetCos), row)
	}

	// The two tangent projections alone also vanish at the antipode.
	// Complete the orthonormal frame so the squared error is the smooth
	// chord distance 2*(1 - sign*dot). The third row vanishes to first
	// order at the solution and adds no spurious rotational constraint.
	emitParallel := func(a, b worldRef, sign float64) {
		emitP2(a.compIdx, a.t1, b.compIdx, b.u, 0)
		emitP2(a.compIdx, a.t2, b.compIdx, b.u, 0)
		emitP2(a.compIdx, a.u, b.compIdx, b.u, sign)
	}

	// Primitive P3: pB - pA = 0 (3 rows)
	emitP3 := func(a, b worldRef) {
		axes := [3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
		d := b.p.Sub(a.p)
		vals := [3]float64{d.X, d.Y, d.Z}
		for k := 0; k < 3; k++ {
			row := newRow()
			addGradPoint(row, b.compIdx, b.r, axes[k])
			addGradPoint(row, a.compIdx, a.r, axes[k].Scale(-1))
			emit(vals[k], row)
		}
	}

	// Radial axis-axis distance: |(pB - pA)_perp_uA| - target = 0
	emitAxisRadialDist := func(a, b worldRef, target float64) {
		d := b.p.Sub(a.p)
		proj := d.Dot(a.u)
		dPerp := d.Sub(a.u.Scale(proj))
		dist := dPerp.Len()
		dir := dPerp.Unit()
		if dist < 1e-9 {
			dir = a.t1.Add(a.t2.Scale(0.618)).Unit()
			if dir.Len() < 0.5 {
				dir = a.t1
			}
		}
		row := newRow()
		addGradPoint(row, b.compIdx, b.r, dir)
		addGradPoint(row, a.compIdx, a.r, dir.Scale(-1))
		addGradDir(row, a.compIdx, a.u, dir.Scale(-proj))
		emit(dist-target, row)
	}

	// Point-point Euclidean distance: |pB - pA| - target = 0
	emitPointDist := func(a, b worldRef, target float64) {
		d := b.p.Sub(a.p)
		dist := d.Len()
		dir := d.Unit()
		if dist < 1e-9 {
			dir = V3(1, 0.618, 0.382).Unit()
		}
		row := newRow()
		addGradPoint(row, b.compIdx, b.r, dir)
		addGradPoint(row, a.compIdx, a.r, dir.Scale(-1))
		emit(dist-target, row)
	}

	// Direct angle row: Ls * (theta - targetRad) = 0 with unit-norm analytical Jacobian.
	emitAngleRow := func(a, b worldRef, flip bool, targetRad float64) {
		theta, cross, sinT := limitAngleMeasured(a.u, b.u, flip)
		var kHat Vec3
		if sinT > 1e-9 {
			kHat = cross.Scale(1.0 / sinT)
		} else {
			kHat = a.t1.Add(a.t2.Scale(0.618)).Unit()
			if kHat.Len() < 0.5 {
				kHat = a.t1
			}
		}
		row := newRow()
		if a.compIdx >= 0 {
			base := a.compIdx * 6
			row[base+3] -= kHat.X
			row[base+4] -= kHat.Y
			row[base+5] -= kHat.Z
		}
		if b.compIdx >= 0 {
			base := b.compIdx * 6
			row[base+3] += kHat.X
			row[base+4] += kHat.Y
			row[base+5] += kHat.Z
		}
		emit(s.ls*(theta-targetRad), row)
	}

	for _, m := range s.doc.Mates {
		if m.Suppressed || len(m.BrokenRefs) > 0 {
			continue
		}
		if _, bad := s.invalidMates[m.ID]; bad {
			continue
		}
		rA := s.evalRef(m.RefA)
		rB := s.evalRef(m.RefB)
		if !rA.valid || !rB.valid {
			continue
		}
		startRow := len(res)
		hasInequality := m.Kind.IsLimit() && !m.limitLocked()
		sign := s.alignSign[m.ID]
		if sign == 0 {
			sign = 1.0
		}

		switch m.Kind {
		case MateGear, MateRack, MateScrew, MateBelt, MateChain, MateCam:
			st, ok := s.transmissions[m]
			if !ok {
				continue
			}
			pa, _, _ := s.poseOf(m.RefA.ComponentID)
			pb, _, _ := s.poseOf(m.RefB.ComponentID)
			e, err := st.Evaluate(pa, pb)
			if err != nil || !isFinite(e.Residual) {
				emit(1e3, newRow())
				break
			}
			row := newRow()
			if err = e.AddToSolverRow(row, rA.compIdx, rB.compIdx, s.ls); err != nil {
				emit(1e3, newRow())
				break
			}
			emit(e.Residual, row)
		case MateCoincident:
			switch {
			case rA.kind == "plane" && rB.kind == "plane":
				emitP1(rA, rB, rA.u, 0)
				emitParallel(rA, rB, sign)
			case rA.kind == "point" && rB.kind == "point":
				emitP3(rA, rB)
			case rA.kind == "plane" && rB.kind == "point":
				emitP1(rA, rB, rA.u, 0)
			case rA.kind == "point" && rB.kind == "plane":
				emitP1(rB, rA, rB.u, 0)
			case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "point":
				emitP1(rA, rB, rA.t1, 0)
				emitP1(rA, rB, rA.t2, 0)
			case rA.kind == "point" && (rB.kind == "axis" || rB.kind == "cyl"):
				emitP1(rB, rA, rB.t1, 0)
				emitP1(rB, rA, rB.t2, 0)
			case rA.kind == "plane" && (rB.kind == "axis" || rB.kind == "cyl"):
				emitP1(rA, rB, rA.u, 0)
				emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, 0)
			case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "plane":
				emitP1(rB, rA, rB.u, 0)
				emitP2(rB.compIdx, rB.u, rA.compIdx, rA.u, 0)
			default: // axis-axis / cyl-cyl collinear
				emitP1(rA, rB, rA.t1, 0)
				emitP1(rA, rB, rA.t2, 0)
				emitParallel(rA, rB, sign)
			}

		case MateConcentric:
			// 2 positional eqs + 2 parallel direction eqs = 4 DOF removed.
			emitP1(rA, rB, rA.t1, 0)
			emitP1(rA, rB, rA.t2, 0)
			emitParallel(rA, rB, sign)
			if m.LockRotation {
				vB := s.lockedTangent(m, rA, rB)
				// A signed pair distinguishes a half-turn from the captured angle.
				emitP2(rA.compIdx, rA.t1, rB.compIdx, vB, 0)
				emitP2(rA.compIdx, rA.t2, rB.compIdx, vB, 1)
			}

		case MateParallel:
			emitParallel(rA, rB, sign)

		case MatePerpendicular:
			emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, 0)

		case MateTangent:
			switch {
			case rA.kind == "plane" && rB.kind == "cyl":
				emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, 0)
				emitP1(rA, rB, rA.u, sign*rB.radius)
			case rA.kind == "cyl" && rB.kind == "plane":
				emitP2(rB.compIdx, rB.u, rA.compIdx, rA.u, 0)
				emitP1(rB, rA, rB.u, sign*rA.radius)
			case rA.kind == "cyl" && rB.kind == "cyl":
				emitParallel(rA, rB, sign)
				targetR := rA.radius + rB.radius
				if m.Flip {
					targetR = math.Abs(rA.radius - rB.radius)
				}
				emitAxisRadialDist(rA, rB, targetR)
			default:
				emitP1(rA, rB, rA.u, sign*(rA.radius+rB.radius))
			}

		case MateDistance:
			dVal := m.Value
			if m.Flip {
				dVal = -dVal
			}
			switch {
			case rA.kind == "plane" && rB.kind == "plane":
				emitP1(rA, rB, rA.u, dVal)
				emitParallel(rA, rB, sign)
			case rA.kind == "plane" && rB.kind == "point":
				emitP1(rA, rB, rA.u, dVal)
			case rA.kind == "point" && rB.kind == "plane":
				emitP1(rB, rA, rB.u, dVal)
			case (rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl"):
				emitParallel(rA, rB, sign)
				emitAxisRadialDist(rA, rB, math.Abs(m.Value))
			case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "point":
				emitAxisRadialDist(rA, rB, math.Abs(m.Value))
			case rA.kind == "point" && (rB.kind == "axis" || rB.kind == "cyl"):
				emitAxisRadialDist(rB, rA, math.Abs(m.Value))
			default: // point-point distance
				d := rB.p.Sub(rA.p)
				dist := d.Len()
				dir := d.Unit()
				if dist < 1e-9 {
					dir = V3(1, 0, 0)
				}
				row := newRow()
				addGradPoint(row, rB.compIdx, rB.r, dir)
				addGradPoint(row, rA.compIdx, rA.r, dir.Scale(-1))
				emit(dist-math.Abs(m.Value), row)
			}

		case MateAngle:
			theta := m.Value * math.Pi / 180.0
			if m.Flip {
				theta = math.Pi - theta
			}
			// Normalize to [0, pi].
			theta = math.Mod(math.Abs(theta), 2*math.Pi)
			if theta > math.Pi {
				theta = 2*math.Pi - theta
			}
			if theta < 0.01 {
				emitParallel(rA, rB, 1.0)
			} else if math.Abs(theta-math.Pi) < 0.01 {
				emitParallel(rA, rB, -1.0)
			} else {
				emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, math.Cos(theta))
			}

		case MateLimitDistance:
			isEq := m.limitLocked()
			emitSignedLimit := func(a, b worldRef, nA Vec3) {
				lo, hi := m.Min, m.Max
				if m.Flip {
					lo, hi = -m.Max, -m.Min
				}
				if isEq {
					emitP1(a, b, nA, lo)
					return
				}
				if forDOF {
					return
				}
				d := b.p.Sub(a.p).Dot(nA)
				if d < lo {
					emitP1(a, b, nA, lo)
				} else if d > hi {
					emitP1(a, b, nA, hi)
				}
			}
			emitRadialLimit := func(a, b worldRef) {
				if isEq {
					if m.Min <= limitEqualTol {
						emitP1(a, b, a.t1, 0)
						emitP1(a, b, a.t2, 0)
					} else {
						emitAxisRadialDist(a, b, m.Min)
					}
					return
				}
				if forDOF {
					return
				}
				d := b.p.Sub(a.p)
				dPerp := d.Sub(a.u.Scale(d.Dot(a.u)))
				dist := dPerp.Len()
				if dist < m.Min {
					emitAxisRadialDist(a, b, m.Min)
				} else if dist > m.Max {
					emitAxisRadialDist(a, b, m.Max)
				}
			}
			switch {
			case rA.kind == "plane" && rB.kind == "plane":
				emitParallel(rA, rB, sign)
				emitSignedLimit(rA, rB, rA.u)
			case rA.kind == "plane" && rB.kind == "point":
				emitSignedLimit(rA, rB, rA.u)
			case rA.kind == "point" && rB.kind == "plane":
				emitSignedLimit(rB, rA, rB.u)
			case rA.kind == "plane" && (rB.kind == "axis" || rB.kind == "cyl"):
				emitP2(rA.compIdx, rA.u, rB.compIdx, rB.u, 0)
				emitSignedLimit(rA, rB, rA.u)
			case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "plane":
				emitP2(rB.compIdx, rB.u, rA.compIdx, rA.u, 0)
				emitSignedLimit(rB, rA, rB.u)
			case (rA.kind == "axis" || rA.kind == "cyl") && (rB.kind == "axis" || rB.kind == "cyl"):
				emitParallel(rA, rB, sign)
				emitRadialLimit(rA, rB)
			case (rA.kind == "axis" || rA.kind == "cyl") && rB.kind == "point":
				emitRadialLimit(rA, rB)
			case rA.kind == "point" && (rB.kind == "axis" || rB.kind == "cyl"):
				emitRadialLimit(rB, rA)
			default: // point-point distance
				if isEq {
					if m.Min <= limitEqualTol {
						emitP3(rA, rB)
					} else {
						emitPointDist(rA, rB, m.Min)
					}
				} else if !forDOF {
					dist := rB.p.Sub(rA.p).Len()
					if dist < m.Min {
						emitPointDist(rA, rB, m.Min)
					} else if dist > m.Max {
						emitPointDist(rA, rB, m.Max)
					}
				}
			}

		case MateLimitAngle:
			lo := m.Min * math.Pi / 180.0
			hi := m.Max * math.Pi / 180.0
			isEq := m.limitLocked()
			if isEq {
				if lo <= limitEqualTol {
					pSign := 1.0
					if m.Flip {
						pSign = -1.0
					}
					emitParallel(rA, rB, pSign)
				} else if math.Abs(lo-math.Pi) <= limitEqualTol {
					pSign := -1.0
					if m.Flip {
						pSign = 1.0
					}
					emitParallel(rA, rB, pSign)
				} else {
					emitAngleRow(rA, rB, m.Flip, lo)
				}
			} else if !forDOF {
				theta, _, _ := limitAngleMeasured(rA.u, rB.u, m.Flip)
				if theta < lo {
					emitAngleRow(rA, rB, m.Flip, lo)
				} else if theta > hi {
					emitAngleRow(rA, rB, m.Flip, hi)
				}
			}

		case MateLock:
			pA, idxA, okA := s.poseOf(m.RefA.ComponentID)
			pB, idxB, okB := s.poseOf(m.RefB.ComponentID)
			if !okA || !okB || m.LockRelPose == nil {
				continue
			}
			rel := *m.LockRelPose
			rTarget := pA.TransformDir(rel.Pos)
			pTarget := pA.Pos.Add(rTarget)
			dp := pB.Pos.Sub(pTarget)
			axes := [3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
			vals := [3]float64{dp.X, dp.Y, dp.Z}
			for k := 0; k < 3; k++ {
				row := newRow()
				addGradPoint(row, idxB, Vec3{}, axes[k])
				addGradPoint(row, idxA, rTarget, axes[k].Scale(-1))
				emit(vals[k], row)
			}
			qTarget := pA.Rot.Mul(rel.Rot).Normalize()
			eRot := QuatToRotVec(pB.Rot.Mul(qTarget.Conj())).Scale(s.ls)
			rotVals := [3]float64{eRot.X, eRot.Y, eRot.Z}
			for k := 0; k < 3; k++ {
				row := newRow()
				if idxB >= 0 {
					row[idxB*6+3+k] += 1.0
				}
				if idxA >= 0 {
					row[idxA*6+3+k] -= 1.0
				}
				emit(rotVals[k], row)
			}

		case MateWidth:
			// Group A: RefA (+ optional RefC); Group B: RefB (+ optional RefD).
			pMA := rA.p
			hasC := m.RefC != nil
			var rC worldRef
			if hasC {
				rC = s.evalRef(*m.RefC)
				if rC.valid {
					pMA = rA.p.Add(rC.p).Scale(0.5)
				} else {
					hasC = false
				}
			}
			pMB := rB.p
			hasD := m.RefD != nil
			var rD worldRef
			if hasD {
				rD = s.evalRef(*m.RefD)
				if rD.valid {
					pMB = rB.p.Add(rD.p).Scale(0.5)
				} else {
					hasD = false
				}
			}
			uMA := rA.u
			d := pMB.Sub(pMA)
			row := newRow()
			if hasC {
				addGradPoint(row, rA.compIdx, rA.r, uMA.Scale(-0.5))
				addGradPoint(row, rC.compIdx, rC.r, uMA.Scale(-0.5))
			} else {
				addGradPoint(row, rA.compIdx, rA.r, uMA.Scale(-1))
			}
			if hasD {
				addGradPoint(row, rB.compIdx, rB.r, uMA.Scale(0.5))
				addGradPoint(row, rD.compIdx, rD.r, uMA.Scale(0.5))
			} else {
				addGradPoint(row, rB.compIdx, rB.r, uMA)
			}
			addGradDir(row, rA.compIdx, uMA, d)
			emit(d.Dot(uMA), row)
			if rB.u.Len() > 0.5 {
				emitParallel(rA, rB, sign)
			}

		case MateSymmetric:
			if m.RefC == nil {
				continue
			}
			rS := s.evalRef(*m.RefC)
			if !rS.valid || rS.u.Len() < 0.5 {
				continue
			}
			nS := rS.u
			pS := rS.p
			if rA.kind == "point" || rB.kind == "point" {
				// Point symmetry: (pB - pS) = H (pA - pS) => pB - pA + 2((pA-pS)·nS)nS = 0
				da := rA.p.Sub(pS)
				daN := da.Dot(nS)
				errV := rB.p.Sub(rA.p).Add(nS.Scale(2 * daN))
				axes := [3]Vec3{V3(1, 0, 0), V3(0, 1, 0), V3(0, 0, 1)}
				vals := [3]float64{errV.X, errV.Y, errV.Z}
				for k := 0; k < 3; k++ {
					ek := axes[k]
					nk := nS.Dot(ek)
					row := newRow()
					addGradPoint(row, rB.compIdx, rB.r, ek)
					addGradPoint(row, rA.compIdx, rA.r, nS.Scale(2*nk).Sub(ek))
					addGradPoint(row, rS.compIdx, rS.r, nS.Scale(-2*nk))
					addGradDir(row, rS.compIdx, nS, da.Scale(2*nk).Add(ek.Scale(2*daN)))
					emit(vals[k], row)
				}
			} else {
				// Plane symmetry: midpoint lies on symmetry plane + reflected normal parallel to uB.
				mid := rA.p.Add(rB.p).Scale(0.5).Sub(pS)
				row0 := newRow()
				addGradPoint(row0, rA.compIdx, rA.r, nS.Scale(0.5))
				addGradPoint(row0, rB.compIdx, rB.r, nS.Scale(0.5))
				addGradPoint(row0, rS.compIdx, rS.r, nS.Scale(-1))
				addGradDir(row0, rS.compIdx, nS, mid)
				emit(mid.Dot(nS), row0)

				// Reflected normal uA* = uA - 2*(uA·nS)*nS must be orthogonal to B.t1 and B.t2.
				uAN := rA.u.Dot(nS)
				uAStar := rA.u.Sub(nS.Scale(2 * uAN))
				emitSymAlign := func(wB Vec3) {
					nW := nS.Dot(wB)
					row := newRow()
					addGradDir(row, rB.compIdx, wB, uAStar.Scale(s.ls))
					addGradDir(row, rA.compIdx, rA.u, wB.Sub(nS.Scale(2*nW)).Scale(s.ls))
					addGradDir(row, rS.compIdx, nS, rA.u.Scale(nW).Add(wB.Scale(uAN)).Scale(-2*s.ls))
					emit(s.ls*uAStar.Dot(wB), row)
				}
				if rB.u.Len() > 0.5 && rA.u.Len() > 0.5 {
					emitSymAlign(rB.t1)
					emitSymAlign(rB.t2)
				}
			}
		// port-assembly-ext
		default:
			if IsExtendedMateKind(m.Kind) {
				s.assembleExtMate(m, rA, rB, sign, forDOF, extEmitHooks{
					emit:               emit,
					newRow:             newRow,
					addGradPoint:       addGradPoint,
					addGradDir:         addGradDir,
					emitP1:             emitP1,
					emitP2:             emitP2,
					emitParallel:       emitParallel,
					emitAxisRadialDist: emitAxisRadialDist,
				})
			}
		}

		if len(res) > startRow {
			spans = append(spans, mateRowSpan{
				mate:          m,
				start:         startRow,
				count:         len(res) - startRow,
				hasInequality: hasInequality,
			})
		}
	}

	// Optional soft-drag rows + minimal stay-still regularization for smooth live dragging.
	if includeDrag && opts.DragCompID != "" {
		if dIdx, ok := s.compIdx[opts.DragCompID]; ok && dIdx >= 0 {
			const wPos = 0.02
			const wRot = 0.02
			if opts.DragTargetPos != nil {
				dp := s.poses[dIdx].Pos.Sub(*opts.DragTargetPos)
				vals := [3]float64{dp.X, dp.Y, dp.Z}
				for k := 0; k < 3; k++ {
					row := newRow()
					row[dIdx*6+k] = wPos
					emit(wPos*vals[k], row)
				}
			}
			if opts.DragTargetRot != nil {
				qT := opts.DragTargetRot.Normalize()
				eRot := QuatToRotVec(s.poses[dIdx].Rot.Mul(qT.Conj())).Scale(s.ls)
				vals := [3]float64{eRot.X, eRot.Y, eRot.Z}
				for k := 0; k < 3; k++ {
					row := newRow()
					row[dIdx*6+3+k] = wRot
					emit(wRot*vals[k], row)
				}
			}
		}
		// Tiny stay-still regularization keeps unrelated under-defined components anchored.
		wStay := 1e-4
		if opts.NumericTarget {
			wStay = 1e-7
		}
		for ci := 0; ci < len(s.freeComps); ci++ {
			dp := s.poses[ci].Pos.Sub(s.initPoses[ci].Pos)
			pVals := [3]float64{dp.X, dp.Y, dp.Z}
			for k := 0; k < 3; k++ {
				row := newRow()
				row[ci*6+k] = wStay
				emit(wStay*pVals[k], row)
			}
			eRot := QuatToRotVec(s.poses[ci].Rot.Mul(s.initPoses[ci].Rot.Conj())).Scale(s.ls)
			rVals := [3]float64{eRot.X, eRot.Y, eRot.Z}
			for k := 0; k < 3; k++ {
				row := newRow()
				row[ci*6+3+k] = wStay
				emit(wStay*rVals[k], row)
			}
		}
	}

	return res, jac, spans
}
