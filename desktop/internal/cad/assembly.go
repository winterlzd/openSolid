package cad

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"
)

// AssemblyVersion is the JSON document format version for .osa assembly files.
const AssemblyVersion = 2

// Quat is a unit quaternion (x, y, z, w) representing an SO(3) rotation.
type Quat struct {
	X float64 `json:"x"`
	Y float64 `json:"y"`
	Z float64 `json:"z"`
	W float64 `json:"w"`
}

// IdentityQuat returns the identity rotation quaternion.
func IdentityQuat() Quat { return Quat{0, 0, 0, 1} }

// Normalize returns a unit quaternion (or identity if degenerate).
func (q Quat) Normalize() Quat {
	n := math.Sqrt(q.X*q.X + q.Y*q.Y + q.Z*q.Z + q.W*q.W)
	if n < 1e-12 {
		return IdentityQuat()
	}
	inv := 1.0 / n
	return Quat{q.X * inv, q.Y * inv, q.Z * inv, q.W * inv}
}

// Conj returns the quaternion conjugate (inverse for unit quaternions).
func (q Quat) Conj() Quat { return Quat{-q.X, -q.Y, -q.Z, q.W} }

// Mul returns the Hamilton product q * o.
func (q Quat) Mul(o Quat) Quat {
	return Quat{
		X: q.W*o.X + q.X*o.W + q.Y*o.Z - q.Z*o.Y,
		Y: q.W*o.Y - q.X*o.Z + q.Y*o.W + q.Z*o.X,
		Z: q.W*o.Z + q.X*o.Y - q.Y*o.X + q.Z*o.W,
		W: q.W*o.W - q.X*o.X - q.Y*o.Y - q.Z*o.Z,
	}
}

// Rotate applies the unit quaternion rotation to vector v.
func (q Quat) Rotate(v Vec3) Vec3 {
	u := q.Normalize()
	qv := V3(u.X, u.Y, u.Z)
	t := qv.Cross(v).Scale(2.0)
	return v.Add(t.Scale(u.W)).Add(qv.Cross(t))
}

// QuatFromAxisAngle builds a unit quaternion rotating by rad radians about axis.
func QuatFromAxisAngle(axis Vec3, rad float64) Quat {
	a := axis.Unit()
	if a.Len() < 0.5 || math.Abs(rad) < 1e-15 {
		return IdentityQuat()
	}
	half := 0.5 * rad
	s := math.Sin(half)
	return Quat{X: a.X * s, Y: a.Y * s, Z: a.Z * s, W: math.Cos(half)}.Normalize()
}

// QuatFromRotVec evaluates the exact SO(3) exponential map exp(w/2) with
// small-angle Taylor expansion for |w| < 1e-8.
func QuatFromRotVec(w Vec3) Quat {
	theta := w.Len()
	if theta < 1e-8 {
		t2 := theta * theta
		k := 0.5 - t2/48.0
		return Quat{X: k * w.X, Y: k * w.Y, Z: k * w.Z, W: 1.0 - t2/8.0}.Normalize()
	}
	half := 0.5 * theta
	s := math.Sin(half) / theta
	return Quat{X: s * w.X, Y: s * w.Y, Z: s * w.Z, W: math.Cos(half)}.Normalize()
}

// QuatToRotVec evaluates the exact SO(3) logarithm log(q) in R^3 (rotation axis * angle in [0, pi]).
func QuatToRotVec(q Quat) Vec3 {
	u := q.Normalize()
	if u.W < 0 {
		u = Quat{-u.X, -u.Y, -u.Z, -u.W}
	}
	v := V3(u.X, u.Y, u.Z)
	sinHalf := v.Len()
	if sinHalf < 1e-8 {
		return v.Scale(2.0)
	}
	theta := 2.0 * math.Atan2(sinHalf, u.W)
	return v.Scale(theta / sinHalf)
}

// Pose is a rigid SE(3) transform: p_world = Pos + Rot * p_local.
type Pose struct {
	Pos Vec3 `json:"pos"`
	Rot Quat `json:"rot"`
}

// IdentityPose returns the identity rigid transform.
func IdentityPose() Pose { return Pose{Rot: IdentityQuat()} }

// Normalized returns a copy of p with a normalized rotation quaternion.
func (p Pose) Normalized() Pose {
	return Pose{Pos: p.Pos, Rot: p.Rot.Normalize()}
}

// ToMat4 converts the rigid pose to a column-major 4x4 matrix matching Mat4 / Three.js.
func (p Pose) ToMat4() Mat4 {
	q := p.Rot.Normalize()
	x, y, z, w := q.X, q.Y, q.Z, q.W
	xx, yy, zz := x*x, y*y, z*z
	xy, xz, yz := x*y, x*z, y*z
	wx, wy, wz := w*x, w*y, w*z
	return Mat4{M: [16]float64{
		1 - 2*(yy+zz), 2 * (xy + wz), 2 * (xz - wy), 0,
		2 * (xy - wz), 1 - 2*(xx+zz), 2 * (yz + wx), 0,
		2 * (xz + wy), 2 * (yz - wx), 1 - 2*(xx+yy), 0,
		p.Pos.X, p.Pos.Y, p.Pos.Z, 1,
	}}
}

// PoseFromMat4 extracts a rigid Pose from a column-major 4x4 matrix using Shepperd's method.
func PoseFromMat4(m Mat4) Pose {
	pos := V3(m.M[12], m.M[13], m.M[14])
	// Column-major entries: r_{row,col} = m.M[col*4+row]
	r00, r01, r02 := m.M[0], m.M[4], m.M[8]
	r10, r11, r12 := m.M[1], m.M[5], m.M[9]
	r20, r21, r22 := m.M[2], m.M[6], m.M[10]
	trace := r00 + r11 + r22
	var q Quat
	switch {
	case trace > 0:
		s := 2.0 * math.Sqrt(trace+1.0)
		q = Quat{
			X: (r21 - r12) / s,
			Y: (r02 - r20) / s,
			Z: (r10 - r01) / s,
			W: 0.25 * s,
		}
	case r00 > r11 && r00 > r22:
		s := 2.0 * math.Sqrt(1.0+r00-r11-r22)
		q = Quat{
			X: 0.25 * s,
			Y: (r01 + r10) / s,
			Z: (r02 + r20) / s,
			W: (r21 - r12) / s,
		}
	case r11 > r22:
		s := 2.0 * math.Sqrt(1.0+r11-r00-r22)
		q = Quat{
			X: (r01 + r10) / s,
			Y: 0.25 * s,
			Z: (r12 + r21) / s,
			W: (r02 - r20) / s,
		}
	default:
		s := 2.0 * math.Sqrt(1.0+r22-r00-r11)
		q = Quat{
			X: (r02 + r20) / s,
			Y: (r12 + r21) / s,
			Z: 0.25 * s,
			W: (r10 - r01) / s,
		}
	}
	return Pose{Pos: pos, Rot: q.Normalize()}
}

// Inverse returns the inverse rigid transform p^-1.
func (p Pose) Inverse() Pose {
	qi := p.Rot.Normalize().Conj()
	return Pose{
		Pos: qi.Rotate(p.Pos.Scale(-1)),
		Rot: qi,
	}
}

// Mul composes two rigid transforms: (p * o)(v) = p(o(v)).
func (p Pose) Mul(o Pose) Pose {
	pr := p.Rot.Normalize()
	return Pose{
		Pos: p.Pos.Add(pr.Rotate(o.Pos)),
		Rot: pr.Mul(o.Rot).Normalize(),
	}
}

// TransformPoint maps a local point into world space.
func (p Pose) TransformPoint(v Vec3) Vec3 { return p.Pos.Add(p.Rot.Rotate(v)) }

// TransformDir maps a local direction vector into world space.
func (p Pose) TransformDir(v Vec3) Vec3 { return p.Rot.Rotate(v) }

// Perturb applies a world-aligned body-origin incremental twist (dt, dw) on SE(3).
func (p Pose) Perturb(dt, dw Vec3) Pose {
	return Pose{
		Pos: p.Pos.Add(dt),
		Rot: QuatFromRotVec(dw).Mul(p.Rot.Normalize()).Normalize(),
	}
}

// AssemblyComponent represents one part instance placed inside an assembly.
type AssemblyComponent struct {
	ConfigurationID string    `json:"configurationId,omitempty"` // empty follows active source row
	ID              string    `json:"id"`
	Name            string    `json:"name"`                   // e.g. "Part1<1>"
	PartName        string    `json:"partName"`               // base part name e.g. "Part1"
	InstanceNum     int       `json:"instanceNum"`            // 1, 2, ...
	SourceDocID     string    `json:"sourceDocId,omitempty"`  // open workspace tab ID
	SourcePath      string    `json:"sourcePath,omitempty"`   // .osd path
	EmbeddedPart    *Document `json:"embeddedPart,omitempty"` // portable/virtual part fallback
	Pose            Pose      `json:"pose"`
	Fixed           bool      `json:"fixed"`
	Suppressed      bool      `json:"suppressed,omitempty"`
	Hidden          bool      `json:"hidden,omitempty"`
	Transparent     bool      `json:"transparent,omitempty"`
	DisplayStyle    string    `json:"displayStyle,omitempty"` // "" inherits viewport, or shadedEdges/shaded/hlv/hidden/wire
	Color           string    `json:"color,omitempty"`        // hex e.g. "#b7c3cf"
	Material        string    `json:"material,omitempty"`     // e.g. "合金钢"
	Density         float64   `json:"density,omitempty"`      // kg/m^3, default 7850
	Description      string       `json:"description,omitempty"`      // for BOM table
	PatternID        string       `json:"patternId,omitempty"`        // non-empty if generated by a ComponentPattern
	IsSubAssembly    bool         `json:"isSubAssembly,omitempty"`    // true when referencing a nested .osa sub-assembly
	EmbeddedAssembly *AssemblyDoc `json:"embeddedAssembly,omitempty"` // portable nested sub-assembly fallback
	Mirrored         bool         `json:"mirrored,omitempty"`         // true for opposite-hand mirrored part copy
	ToolboxSpec      *ToolboxSpec `json:"toolboxSpec,omitempty"`      // non-nil for Toolbox standard fasteners/bearings
}

// MateKind names an assembly mate constraint type.
type MateKind string

const (
	MateCoincident    MateKind = "coincident"
	MateConcentric    MateKind = "concentric"
	MateParallel      MateKind = "parallel"
	MatePerpendicular MateKind = "perpendicular"
	MateTangent       MateKind = "tangent"
	MateDistance      MateKind = "distance"
	MateAngle         MateKind = "angle"
	MateLock          MateKind = "lock"
	MateWidth         MateKind = "width"
	MateSymmetric     MateKind = "symmetric"
)

// MateRef identifies a geometric entity on a component (or assembly reference plane/origin when ComponentID == "").
type MateRef struct {
	SourceClass string  `json:"sourceClass,omitempty"` // resolved face/edge class, retained when the source is lost
	ComponentID string  `json:"componentId"`           // "" = assembly ref ("Front"|"Top"|"Right"|"Origin")
	RefKind     string  `json:"refKind"`               // "face"|"edge"|"axis"|"vertex"|"plane"|"origin"
	TopoID      TopoID  `json:"topoId,omitempty"`
	LocalPoint  Vec3    `json:"localPoint"`
	LocalNormal Vec3    `json:"localNormal,omitempty"`
	LocalAxis   Vec3    `json:"localAxis,omitempty"`
	Radius      float64 `json:"radius,omitempty"`
}

// Mate defines a 3D geometric constraint between components or assembly reference geometry.
type Mate struct {
	BrokenRefs   []string `json:"-"`
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         MateKind `json:"kind"`
	RefA         MateRef  `json:"refA"`
	RefB         MateRef  `json:"refB"`
	RefC         *MateRef `json:"refC,omitempty"`      // Symmetric: symmetry plane; Width: 2nd face of group A
	RefD         *MateRef `json:"refD,omitempty"`      // Width: 2nd face of group B
	Alignment    string   `json:"alignment,omitempty"` // "aligned" | "antiAligned" | "auto"
	Value        float64  `json:"value,omitempty"`     // mm for Distance, degrees for Angle
	Flip         bool     `json:"flip,omitempty"`
	LockRotation bool     `json:"lockRotation,omitempty"` // Concentric lock-rotation option
	Suppressed   bool     `json:"suppressed,omitempty"`
	LockRelPose      *Pose    `json:"lockRelPose,omitempty"`      // cached T_A^-1 * T_B for MateLock & LockRotation
	MinValue         float64  `json:"minValue,omitempty"`         // LimitDistance/LimitAngle/Hinge min bound
	MaxValue         float64  `json:"maxValue,omitempty"`         // LimitDistance/LimitAngle/Hinge max bound
	Ratio            float64  `json:"ratio,omitempty"`            // Gear/LinearCoupler ratio
	RatioA           float64  `json:"ratioA,omitempty"`           // Gear teeth/pitch A or LinearCoupler displacement A
	RatioB           float64  `json:"ratioB,omitempty"`           // Gear teeth/pitch B or LinearCoupler displacement B
	Pitch            float64  `json:"pitch,omitempty"`            // Screw pitch or Rack travel/rev (mm/rev)
	PitchDiameter    float64  `json:"pitchDiameter,omitempty"`    // Rack & Pinion pinion pitch diameter (mm)
	PitchMode        string   `json:"pitchMode,omitempty"`        // Screw: "mm_per_rev" | "rev_per_mm"
	Reverse          bool     `json:"reverse,omitempty"`          // Gear/RackPinion/Screw/LinearCoupler reverse direction
	SlotLength       float64  `json:"slotLength,omitempty"`       // Slot travel length (mm)
	SlotMode         string   `json:"slotMode,omitempty"`         // Slot: "free"|"center"|"distance"|"percent"
	UseAngleLimits   bool     `json:"useAngleLimits,omitempty"`   // Hinge optional angle limit toggle
	CoupledInitPoseA *Pose    `json:"coupledInitPoseA,omitempty"` // Reference pose A for mechanical coupling mates
	CoupledInitPoseB *Pose    `json:"coupledInitPoseB,omitempty"` // Reference pose B for mechanical coupling mates
	Error            string   `json:"error,omitempty"`
}

// ComponentPattern generates derived linear or circular patterned instances from source components.
type ComponentPattern struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	Kind         string   `json:"kind"` // "linear" | "circular"
	SourceIDs    []string `json:"sourceIds"`
	Dir1         Vec3     `json:"dir1,omitempty"`
	Spacing1     float64  `json:"spacing1,omitempty"`
	Count1       int      `json:"count1,omitempty"`
	Dir2         Vec3     `json:"dir2,omitempty"`
	Spacing2     float64  `json:"spacing2,omitempty"`
	Count2       int      `json:"count2,omitempty"`
	AxisOrigin   Vec3     `json:"axisOrigin,omitempty"`
	AxisDir      Vec3     `json:"axisDir,omitempty"`
	AngleDeg     float64  `json:"angleDeg,omitempty"`
	EqualSpacing  bool     `json:"equalSpacing,omitempty"`
	HostCompID    string   `json:"hostCompId,omitempty"`    // pattern_driven: host component ID
	HostFeatureID string   `json:"hostFeatureId,omitempty"` // pattern_driven: host hole/pattern feature ID
	Suppressed    bool     `json:"suppressed,omitempty"`
}

// ExplodeStep defines one translational displacement step in an exploded view.
type ExplodeStep struct {
	ID           string   `json:"id"`
	Name         string   `json:"name"`
	ComponentIDs []string `json:"componentIds"`
	Direction    Vec3     `json:"direction"`
	Distance     float64  `json:"distance"` // mm
}

// ExplodedView is an ordered list of explode displacement steps.
type ExplodedView struct {
	ID    string        `json:"id"`
	Name  string        `json:"name"`
	Steps []ExplodeStep `json:"steps"`
}

// AssemblyDoc is the root persistent document for an openSolid assembly (.osa).
type AssemblyDoc struct {
	Version         int                  `json:"version"`
	DocKind         string               `json:"docKind"` // always "assembly"
	Title           string               `json:"title"`
	Units           string               `json:"units"`
	Components      []*AssemblyComponent `json:"components"`
	Mates           []*Mate              `json:"mates"`
	Patterns        []*ComponentPattern  `json:"patterns,omitempty"`
	Features        []*AssemblyFeature   `json:"features,omitempty"`
	ExplodedViews   []*ExplodedView      `json:"explodedViews,omitempty"`
	ActiveExplodeID string               `json:"activeExplodeId,omitempty"`
	NextID          int                  `json:"nextId"`
	Created         time.Time            `json:"created"`
}

// PartResolver resolves external part or assembly documents (open tabs, disk paths, etc.).
type PartResolver interface {
	ResolvePart(docID, path string) (*Document, *BuildResult, error)
	ResolveAssembly(docID, path string) (*AssemblyDoc, *AssemblyBuildResult, error)
}

// ResolvedComponent holds the evaluated local & world geometry for a real or patterned instance.
type ResolvedComponent struct {
	SourcePart         *Document
	ResolvedID         string
	ConfigurationName  string
	ConfigurationError string
	Comp               *AssemblyComponent
	PartDoc            *Document
	PartBuild          *BuildResult
	LocalMeshes        []*Mesh
	LocalTess          []*Tessellation
	WorldMeshes        []*Mesh
	BoundsMin          Vec3
	BoundsMax          Vec3
	Volume             float64
	IsPattern          bool
	SourceID           string
	IsSubAssembly      bool
	ParentSubID        string
	SubPath            []string
	SubAssemblyDoc     *AssemblyDoc
	SubBuild           *AssemblyBuildResult
}

// AssemblyBuildResult is the complete rebuilt geometry and mate solver state of an assembly.
type AssemblyBuildResult struct {
	Components []*ResolvedComponent
	ByID       map[string]*ResolvedComponent
	Solve      AssemblySolveResult
	Warnings   []string
}

// NewAssemblyDoc creates an empty assembly document with initialized non-nil slices.
func NewAssemblyDoc(title string) *AssemblyDoc {
	if strings.TrimSpace(title) == "" {
		title = "装配体1"
	}
	return &AssemblyDoc{
		Version:       AssemblyVersion,
		DocKind:       "assembly",
		Title:         title,
		Units:         "mm",
		Components:    []*AssemblyComponent{},
		Mates:         []*Mate{},
		Patterns:      []*ComponentPattern{},
		Features:      []*AssemblyFeature{},
		ExplodedViews: []*ExplodedView{},
		NextID:        1,
		Created:       time.Now().UTC(),
	}
}

// NewID generates a stable monotonically increasing identifier with the given prefix.
func (a *AssemblyDoc) NewID(prefix string) string {
	a.NextID++
	return fmt.Sprintf("%s%d", prefix, a.NextID)
}

// Component finds a direct component by ID.
func (a *AssemblyDoc) Component(id string) *AssemblyComponent {
	for _, c := range a.Components {
		if c.ID == id {
			return c
		}
	}
	return nil
}

// Mate finds a mate by ID.
func (a *AssemblyDoc) Mate(id string) *Mate {
	for _, m := range a.Mates {
		if m.ID == id {
			return m
		}
	}
	return nil
}

// Pattern finds a component pattern by ID.
func (a *AssemblyDoc) Pattern(id string) *ComponentPattern {
	for _, p := range a.Patterns {
		if p.ID == id {
			return p
		}
	}
	return nil
}

// ExplodedViewByID finds an exploded view by ID.
func (a *AssemblyDoc) ExplodedViewByID(id string) *ExplodedView {
	for _, ev := range a.ExplodedViews {
		if ev.ID == id {
			return ev
		}
	}
	return nil
}

// NextInstanceName returns the next SolidWorks-style instance name ("Part1<1>", "Part1<2>", ...)
// and instance number for partName.
func (a *AssemblyDoc) NextInstanceName(partName string) (string, int) {
	base := strings.TrimSpace(partName)
	if base == "" {
		base = "零件"
	}
	maxNum := 0
	for _, c := range a.Components {
		if c.PartName == base && c.InstanceNum > maxNum {
			maxNum = c.InstanceNum
		}
	}
	n := maxNum + 1
	return fmt.Sprintf("%s<%d>", base, n), n
}

// ExplodedPose returns the display pose of compID with the active exploded view applied at factor in [0, 1].
func (a *AssemblyDoc) ExplodedPose(compID string, factor float64) Pose {
	c := a.Component(compID)
	if c == nil {
		return IdentityPose()
	}
	return a.explodedPoseFrom(c.ID, c.PatternID, "", c.Pose, factor, a.ActiveExplodeID)
}

// ExplodedPoseWithView returns the display pose of a resolved component under a specific exploded view ID.
func (a *AssemblyDoc) ExplodedPoseWithView(rc *ResolvedComponent, explodeViewID string, factor float64) Pose {
	if rc == nil || rc.Comp == nil {
		return IdentityPose()
	}
	if explodeViewID == "" {
		explodeViewID = a.ActiveExplodeID
	}
	return a.explodedPoseFrom(rc.Comp.ID, rc.Comp.PatternID, rc.SourceID, rc.Comp.Pose, factor, explodeViewID)
}

func (a *AssemblyDoc) explodedPoseFrom(compID, patID, srcID string, base Pose, factor float64, viewID string) Pose {
	if math.Abs(factor) < 1e-12 || viewID == "" {
		return base.Normalized()
	}
	ev := a.ExplodedViewByID(viewID)
	if ev == nil {
		return base.Normalized()
	}
	delta := Vec3{}
	for _, step := range ev.Steps {
		if !explodeStepApplies(step.ComponentIDs, compID, patID, srcID) {
			continue
		}
		dir := step.Direction.Unit()
		if dir.Len() < 0.5 {
			continue
		}
		delta = delta.Add(dir.Scale(step.Distance * factor))
	}
	return Pose{Pos: base.Pos.Add(delta), Rot: base.Rot.Normalize()}
}

func explodeStepApplies(ids []string, compID, patID, srcID string) bool {
	for _, id := range ids {
		if id == compID || (patID != "" && id == patID) || (srcID != "" && id == srcID) {
			return true
		}
	}
	return false
}

// Marshal serializes the assembly document to indented JSON.
func (a *AssemblyDoc) Marshal() ([]byte, error) {
	return MarshalAssembly(a)
}

// MarshalAssembly serializes an AssemblyDoc to indented JSON with non-nil slice guarantees.
func MarshalAssembly(a *AssemblyDoc) ([]byte, error) {
	if a == nil {
		return nil, fmt.Errorf("装配体为空")
	}
	cp := *a
	cp.Version = 1
	if a.hasPins() {
		cp.Version = AssemblyVersion
	}
	cp.DocKind = "assembly"
	if cp.Units == "" {
		cp.Units = "mm"
	}
	if cp.Components == nil {
		cp.Components = []*AssemblyComponent{}
	}
	if cp.Mates == nil {
		cp.Mates = []*Mate{}
	}
	if cp.Patterns == nil {
		cp.Patterns = []*ComponentPattern{}
	}
	if cp.Features == nil {
		cp.Features = []*AssemblyFeature{}
	}
	if cp.ExplodedViews == nil {
		cp.ExplodedViews = []*ExplodedView{}
	}
	return json.MarshalIndent(&cp, "", "  ")
}

// UnmarshalAssembly parses a saved .osa JSON payload into an AssemblyDoc.
func UnmarshalAssembly(data []byte) (*AssemblyDoc, error) {
	var a AssemblyDoc
	if err := json.Unmarshal(data, &a); err != nil {
		return nil, fmt.Errorf("装配体格式无法识别: %w", err)
	}
	if err := a.validateLoaded(); err != nil {
		return nil, err
	}
	return &a, nil
}

func (a *AssemblyDoc) validateLoaded() error {
	if a.Version > AssemblyVersion {
		return fmt.Errorf("装配体版本 %d 高于本程序支持的 %d", a.Version, AssemblyVersion)
	}
	if a.Version < 1 {
		a.Version = AssemblyVersion
	}
	a.DocKind = "assembly"
	if a.Units == "" {
		a.Units = "mm"
	}
	if a.Components == nil {
		a.Components = []*AssemblyComponent{}
	}
	if a.Mates == nil {
		a.Mates = []*Mate{}
	}
	if a.Patterns == nil {
		a.Patterns = []*ComponentPattern{}
	}
	if a.Features == nil {
		a.Features = []*AssemblyFeature{}
	}
	if a.ExplodedViews == nil {
		a.ExplodedViews = []*ExplodedView{}
	}
	seen := map[string]bool{}
	for _, m := range a.Mates {
		if m == nil || m.ID == "" || seen[m.ID] {
			return fmt.Errorf("装配体包含空配合或重复标识")
		}
		seen[m.ID] = true
	}
	for _, p := range a.Patterns {
		if p == nil || p.ID == "" || seen[p.ID] {
			return fmt.Errorf("装配体包含空阵列或重复标识")
		}
		seen[p.ID] = true
	}
	for _, f := range a.Features {
		if f == nil || f.ID == "" || seen[f.ID] {
			return fmt.Errorf("装配体包含空特征或重复标识")
		}
		seen[f.ID] = true
	}
	for _, ev := range a.ExplodedViews {
		if ev == nil {
			return fmt.Errorf("装配体包含空爆炸视图")
		}
	}
	for _, c := range a.Components {
		if c == nil || c.ID == "" || seen[c.ID] {
			return fmt.Errorf("装配体包含空零部件或重复标识")
		}
		seen[c.ID] = true
		if c.EmbeddedPart != nil {
			if err := c.EmbeddedPart.validateLoaded(); err != nil {
				return fmt.Errorf("%s：%w", c.Name, err)
			}
		}
		if c.EmbeddedAssembly != nil {
			if err := c.EmbeddedAssembly.validateLoaded(); err != nil {
				return fmt.Errorf("%s：%w", c.Name, err)
			}
		}
		c.Pose = c.Pose.Normalized()
		if c.Density <= 0 {
			c.Density = 7850
		}
	}
	return nil
}

// Rebuild resolves all component parts, refreshes MateRef geometry from TopoIDs,
// solves active mates on SE(3), transforms meshes to world coordinates, expands patterns,
// and applies assembly-level cuts/hole series.
func (a *AssemblyDoc) Rebuild(resolver PartResolver) *AssemblyBuildResult {
	return a.rebuildInternal(resolver, map[string]bool{})
}

func (a *AssemblyDoc) rebuildInternal(resolver PartResolver, visited map[string]bool) *AssemblyBuildResult {
	res := &AssemblyBuildResult{
		Components: []*ResolvedComponent{},
		ByID:       make(map[string]*ResolvedComponent),
		Warnings:   []string{},
	}
	if a == nil {
		return res
	}

	// Step 1: Resolve local geometry for every direct component (including nested sub-assemblies).
	cache := configurationCache{}
	directResolved := make([]*ResolvedComponent, 0, len(a.Components))
	for _, c := range a.Components {
		c.Pose = c.Pose.Normalized()
		if c.Density <= 0 {
			c.Density = 7850
		}
		rc := &ResolvedComponent{Comp: c}
		var subLeaves []*ResolvedComponent
		if !c.Suppressed {
			if c.IsSubAssembly {
				leaves, err := resolveSubAssembly(c, rc, resolver, visited)
				if err != nil {
					res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 无法解析子装配体 (%v)", c.Name, err))
				}
				subLeaves = leaves
			} else if err := rc.resolvePart(resolver, cache); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 无法解析零件 (%v)", c.Name, err))
			}
		} else if c.IsSubAssembly {
			rc.IsSubAssembly = true
		}
		directResolved = append(directResolved, rc)
		res.Components = append(res.Components, rc)
		res.ByID[c.ID] = rc
		for _, leaf := range subLeaves {
			res.Components = append(res.Components, leaf)
			res.ByID[leaf.Comp.ID] = leaf
		}
	}

	// Step 2: Refresh MateRef local geometry from resolved TopoIDs so parametric part edits drive mates.
	for _, m := range a.Mates {
		if err := m.RefreshReferences(res.ByID); err != nil {
			res.Warnings = append(res.Warnings, m.Name+"："+err.Error())
		}
	}

	// Step 3: Run SE(3) rigid-body mate solver + QR DOF analysis.
	res.Solve = SolveAssembly(a, AssemblySolveOptions{})

	// Step 4: Transform direct component meshes (and nested sub-assembly leaves) to solved world poses.
	for _, rc := range directResolved {
		if rc.Comp.Suppressed {
			continue
		}
		if rc.IsSubAssembly {
			updateSubAssemblyWorldTransforms(rc, res.Components)
			continue
		}
		populateWorldGeometry(rc)
	}

	// Step 5: Expand active linear, circular & pattern-driven component patterns into virtual ResolvedComponents.
	for _, pat := range a.Patterns {
		if pat == nil || pat.Suppressed || len(pat.SourceIDs) == 0 {
			continue
		}
		expanded := expandComponentPattern(pat, res.ByID)
		for _, erc := range expanded {
			res.Components = append(res.Components, erc)
			res.ByID[erc.Comp.ID] = erc
		}
	}

	// Step 6: Apply assembly-level Extruded Cuts & Hole Series in world space (without mutating source .osd files).
	applyAssemblyFeatures(a, res)

	return res
}

func populateWorldGeometry(rc *ResolvedComponent) {
	mat := rc.Comp.Pose.ToMat4()
	rc.WorldMeshes = make([]*Mesh, 0, len(rc.LocalMeshes))
	var vol float64
	hasBounds := false
	var bMin, bMax Vec3
	for _, lm := range rc.LocalMeshes {
		if lm == nil || len(lm.Tris) == 0 {
			continue
		}
		wm := lm.Transform(mat)
		rc.WorldMeshes = append(rc.WorldMeshes, wm)
		vol += wm.Volume()
		mn, mx := wm.Bounds()
		if !hasBounds {
			bMin, bMax = mn, mx
			hasBounds = true
		} else {
			bMin = V3(math.Min(bMin.X, mn.X), math.Min(bMin.Y, mn.Y), math.Min(bMin.Z, mn.Z))
			bMax = V3(math.Max(bMax.X, mx.X), math.Max(bMax.Y, mx.Y), math.Max(bMax.Z, mx.Z))
		}
	}
	rc.Volume = vol
	rc.BoundsMin = bMin
	rc.BoundsMax = bMax
}

func expandComponentPattern(pat *ComponentPattern, byID map[string]*ResolvedComponent) []*ResolvedComponent {
	var out []*ResolvedComponent
	switch pat.Kind {
	case "pattern_driven":
		return expandPatternDrivenComponentPattern(pat, byID)
	case "circular":
		count := pat.Count1
		if count < 2 {
			return nil
		}
		axis := pat.AxisDir.Unit()
		if axis.Len() < 0.5 {
			axis = V3(0, 0, 1)
		}
		stepDeg := pat.AngleDeg
		if pat.EqualSpacing {
			if stepDeg <= 0 {
				stepDeg = 360.0
			}
			stepDeg = stepDeg / float64(count)
		} else if math.Abs(stepDeg) < 1e-9 {
			stepDeg = 360.0 / float64(count)
		}
		for _, srcID := range pat.SourceIDs {
			src := byID[srcID]
			if src == nil || src.Comp == nil || src.Comp.Suppressed {
				continue
			}
			for i := 1; i < count; i++ {
				rad := float64(i) * stepDeg * math.Pi / 180.0
				qRot := QuatFromAxisAngle(axis, rad)
				relPos := src.Comp.Pose.Pos.Sub(pat.AxisOrigin)
				newPose := Pose{
					Pos: pat.AxisOrigin.Add(qRot.Rotate(relPos)),
					Rot: qRot.Mul(src.Comp.Pose.Rot).Normalize(),
				}
				out = append(out, makePatternInstance(pat, src, fmt.Sprintf("%s:%s:%d", pat.ID, srcID, i), i+1, newPose))
			}
		}
	default: // "linear"
		c1 := pat.Count1
		if c1 < 1 {
			c1 = 1
		}
		c2 := pat.Count2
		if c2 < 1 {
			c2 = 1
		}
		if c1 == 1 && c2 == 1 {
			return nil
		}
		d1 := pat.Dir1.Unit()
		if d1.Len() < 0.5 {
			d1 = V3(1, 0, 0)
		}
		d2 := pat.Dir2.Unit()
		if d2.Len() < 0.5 {
			d2 = V3(0, 1, 0)
		}
		for _, srcID := range pat.SourceIDs {
			src := byID[srcID]
			if src == nil || src.Comp == nil || src.Comp.Suppressed {
				continue
			}
			instIdx := 1
			for i := 0; i < c1; i++ {
				for j := 0; j < c2; j++ {
					if i == 0 && j == 0 {
						continue
					}
					instIdx++
					offset := d1.Scale(float64(i) * pat.Spacing1).Add(d2.Scale(float64(j) * pat.Spacing2))
					newPose := Pose{
						Pos: src.Comp.Pose.Pos.Add(offset),
						Rot: src.Comp.Pose.Rot.Normalize(),
					}
					id := fmt.Sprintf("%s:%s:%d:%d", pat.ID, srcID, i, j)
					out = append(out, makePatternInstance(pat, src, id, instIdx, newPose))
				}
			}
		}
	}
	return out
}

func makePatternInstance(pat *ComponentPattern, src *ResolvedComponent, id string, instNum int, pose Pose) *ResolvedComponent {
	cp := *src.Comp
	cp.ID = id
	cp.Name = fmt.Sprintf("%s<%s#%d>", src.Comp.PartName, pat.Name, instNum)
	cp.InstanceNum = instNum
	cp.Pose = pose
	cp.Fixed = true
	cp.PatternID = pat.ID
	rc := &ResolvedComponent{
		Comp:               &cp,
		SourcePart:         src.SourcePart,
		ResolvedID:         src.ResolvedID,
		ConfigurationName:  src.ConfigurationName,
		ConfigurationError: src.ConfigurationError,
		PartDoc:            src.PartDoc,
		PartBuild:          src.PartBuild,
		LocalMeshes:        src.LocalMeshes,
		LocalTess:          src.LocalTess,
		IsPattern:          true,
		SourceID:           src.Comp.ID,
	}
	populateWorldGeometry(rc)
	return rc
}

// NewPresetPart generates a realistic parametric sample Part Document ready to insert
// into an assembly or drawing. Supported kinds: "plate", "block", "shaft", "collar", "bracket".
func NewPresetPart(kind string) *Document {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "plate":
		// 80 x 60 x 12 mm plate centered at XY origin with a central Ø20 mm through-hole.
		doc := NewDocument()
		doc.Title = "安装板"
		sk := &Sketch{
			ID:      doc.NewID("sk"),
			Name:    "草图1",
			Support: "Front",
			Plane:   PlaneXY(),
			Entities: []*Entity{
				{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(-40, -30), V2(40, -30)}},
				{ID: "e2", Kind: EntityLine, Pts: []Vec2{V2(40, -30), V2(40, 30)}},
				{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(40, 30), V2(-40, 30)}},
				{ID: "e4", Kind: EntityLine, Pts: []Vec2{V2(-40, 30), V2(-40, -30)}},
				{ID: "e5", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			},
			Constraints: []*Constraint{},
		}
		doc.Sketches = append(doc.Sketches, sk)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "凸台-拉伸1",
			Kind:     FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    12,
		})
		return doc

	case "shaft":
		// Ø20 mm (R=10) x 60 mm cylindrical shaft along +Z.
		doc := NewDocument()
		doc.Title = "销轴"
		sk := &Sketch{
			ID:      doc.NewID("sk"),
			Name:    "草图1",
			Support: "Front",
			Plane:   PlaneXY(),
			Entities: []*Entity{
				{ID: "e1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			},
			Constraints: []*Constraint{},
		}
		doc.Sketches = append(doc.Sketches, sk)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "凸台-拉伸1",
			Kind:     FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    60,
		})
		return doc

	case "collar":
		// Ø36 mm outer (R=18), Ø20 mm inner (R=10), 15 mm thick collar ring along +Z.
		doc := NewDocument()
		doc.Title = "轴套"
		sk := &Sketch{
			ID:      doc.NewID("sk"),
			Name:    "草图1",
			Support: "Front",
			Plane:   PlaneXY(),
			Entities: []*Entity{
				{ID: "e1", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 18},
				{ID: "e2", Kind: EntityCircle, Pts: []Vec2{V2(0, 0)}, Radius: 10},
			},
			Constraints: []*Constraint{},
		}
		doc.Sketches = append(doc.Sketches, sk)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "凸台-拉伸1",
			Kind:     FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    15,
		})
		return doc

	case "bracket":
		// L-shaped bracket (60 x 60, wall 12 mm) extruded 40 mm along +Z.
		doc := NewDocument()
		doc.Title = "L形支架"
		pts := []Vec2{
			V2(0, 0), V2(60, 0), V2(60, 12),
			V2(12, 12), V2(12, 60), V2(0, 60),
		}
		ents := make([]*Entity, 0, len(pts))
		for i := range pts {
			j := (i + 1) % len(pts)
			ents = append(ents, &Entity{
				ID:   fmt.Sprintf("e%d", i+1),
				Kind: EntityLine,
				Pts:  []Vec2{pts[i], pts[j]},
			})
		}
		sk := &Sketch{
			ID:          doc.NewID("sk"),
			Name:        "草图1",
			Support:     "Front",
			Plane:       PlaneXY(),
			Entities:    ents,
			Constraints: []*Constraint{},
		}
		doc.Sketches = append(doc.Sketches, sk)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "凸台-拉伸1",
			Kind:     FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    40,
		})
		return doc

	default: // "block"
		// 40 x 40 x 30 mm block centered in XY, Z in [0, 30].
		doc := NewDocument()
		doc.Title = "方块"
		sk := &Sketch{
			ID:      doc.NewID("sk"),
			Name:    "草图1",
			Support: "Front",
			Plane:   PlaneXY(),
			Entities: []*Entity{
				{ID: "e1", Kind: EntityLine, Pts: []Vec2{V2(-20, -20), V2(20, -20)}},
				{ID: "e2", Kind: EntityLine, Pts: []Vec2{V2(20, -20), V2(20, 20)}},
				{ID: "e3", Kind: EntityLine, Pts: []Vec2{V2(20, 20), V2(-20, 20)}},
				{ID: "e4", Kind: EntityLine, Pts: []Vec2{V2(-20, 20), V2(-20, -20)}},
			},
			Constraints: []*Constraint{},
		}
		doc.Sketches = append(doc.Sketches, sk)
		doc.Features = append(doc.Features, &Feature{
			ID:       doc.NewID("f"),
			Name:     "凸台-拉伸1",
			Kind:     FeatExtrude,
			SketchID: sk.ID,
			Op:       "boss",
			Depth:    30,
		})
		return doc
	}
}
