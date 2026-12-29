package cad

import (
	"fmt"
	"math"
	"strings"
	"time"
)

// AssemblyVersion is the JSON document format version for .osa assembly files.
const (
	nestedAssemblyVersion       = 4
	limitAssemblyVersion        = 5
	drillAssemblyVersion        = 6
	sourceAssemblyVersion       = 7
	drillMountAssemblyVersion   = 8
	flexibleAssemblyVersion     = 9
	sharedArchiveVersion        = 10
	transmissionAssemblyVersion = 11
	motorKeysAssemblyVersion    = 12
	camLawAssemblyVersion       = 13
	AssemblyVersion             = camLawAssemblyVersion
)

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

// SolidWorksInstance is descriptive provenance from an offline assembly.
// File holds a basename only. It is never used to resolve a document.
type SolidWorksInstance struct {
	ResolvedFile    string `json:"resolvedFile,omitempty"`    // Imported basename only. Never used for path resolution.
	EmptyAssembly   bool   `json:"emptyAssembly,omitempty"`   // Resolved configuration has no child references.
	BodyPartition   bool   `json:"bodyPartition,omitempty"`   // Saved Parasolid body after assembly machining.
	BearingBalls    int    `json:"bearingBalls,omitempty"`    // Rolling elements in a verified one-piece bearing.
	TurnedBodies    int    `json:"turnedBodies,omitempty"`    // Separate solids reconstructed from paired display shells.
	CylinderOverlay bool   `json:"cylinderOverlay,omitempty"` // A verified duplicate shank display band was separated.
	Inferred        bool   `json:"inferred,omitempty"`        // New geometry fitted to a saved mesh, not original SOLIDWORKS history.
	MeshOnly        bool   `json:"meshOnly,omitempty"`
	File            string `json:"file,omitempty"`
	InstanceID      string `json:"instanceId,omitempty"`
	Configuration   string `json:"configuration,omitempty"`
	ConfigurationID string `json:"configurationId,omitempty"`
	Virtual         bool   `json:"virtual,omitempty"`
	Unavailable     bool   `json:"unavailable,omitempty"`
}

// A resolved, empty SOLIDWORKS subassembly has a frame but no physical
// occurrences. Keep normal validation for missing references and for
// assemblies with mates, geometry or other operations.
func (c *AssemblyComponent) emptySWFrame() bool {
	d, sw := c.EmbeddedAssembly, c.SolidWorks
	return sw != nil && sw.EmptyAssembly && !sw.Unavailable && !c.Flexible &&
		d != nil && len(d.Components) == 0 && len(d.Mates) == 0 &&
		len(d.Patterns) == 0 && len(d.Features) == 0
}

// AssemblyComponent represents one part instance placed inside an assembly.
type AssemblyComponent struct {
	SolidWorks       *SolidWorksInstance `json:"solidWorks,omitempty"`
	ExcludeFromBOM   bool                `json:"excludeFromBom,omitempty"`
	ConfigurationID  string              `json:"configurationId,omitempty"` // empty follows active source row
	ID               string              `json:"id"`
	Name             string              `json:"name"`                       // e.g. "Part1<1>"
	PartName         string              `json:"partName"`                   // base part name e.g. "Part1"
	InstanceNum      int                 `json:"instanceNum"`                // 1, 2, ...
	SourceDocID      string              `json:"sourceDocId,omitempty"`      // open workspace tab ID
	SourcePath       string              `json:"sourcePath,omitempty"`       // .osd path
	EmbeddedPart     *Document           `json:"embeddedPart,omitempty"`     // portable/virtual part fallback
	EmbeddedAssembly *AssemblyDoc        `json:"embeddedAssembly,omitempty"` // independent occurrence snapshot
	Flexible         bool                `json:"flexible,omitempty"`         // expose moving members to the parent solve
	Pose             Pose                `json:"pose"`
	Fixed            bool                `json:"fixed"`
	Suppressed       bool                `json:"suppressed,omitempty"`
	Hidden           bool                `json:"hidden,omitempty"`
	Transparent      bool                `json:"transparent,omitempty"`
	DisplayStyle     string              `json:"displayStyle,omitempty"` // "" inherits viewport, or shadedEdges/shaded/hlv/hidden/wire
	Color            string              `json:"color,omitempty"`        // hex e.g. "#b7c3cf"
	Material         string              `json:"material,omitempty"`     // e.g. "合金钢"
	Density          float64             `json:"density,omitempty"`      // kg/m^3, default 7850
	Description      string              `json:"description,omitempty"`  // for BOM table
	PatternID        string              `json:"patternId,omitempty"`    // non-empty if generated by a ComponentPattern
	// port-assembly-ext
	Mirrored    bool         `json:"mirrored,omitempty"`    // true for opposite-hand mirrored part copy
	ToolboxSpec *ToolboxSpec `json:"toolboxSpec,omitempty"` // non-nil for Toolbox standard fasteners/bearings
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
	MateGear          MateKind = "gear"
	MateRack          MateKind = "rack"
	MateScrew         MateKind = "screw"
	MateBelt          MateKind = "belt"
	MateChain         MateKind = "chain"
	MateCam           MateKind = "cam"
	MateLimitDistance MateKind = "limitDistance"
	MateLimitAngle    MateKind = "limitAngle"
)

// MateRef identifies a geometric entity on a component (or assembly reference plane/origin when ComponentID == "").
type MateRef struct {
	SourceClass string  `json:"sourceClass,omitempty"` // resolved face/edge class, retained when the source is lost
	ComponentID string  `json:"componentId"`           // "" = assembly ref ("Front"|"Top"|"Right"|"Left"|"Origin")
	SubPath     string  `json:"subPath,omitempty"`     // relative leaf path inside sub-assembly ("/" levels, ":" pattern)
	RefKind     string  `json:"refKind"`               // "face"|"edge"|"axis"|"vertex"|"plane"|"origin"
	TopoID      TopoID  `json:"topoId,omitempty"`
	LocalPoint  Vec3    `json:"localPoint"`
	LocalNormal Vec3    `json:"localNormal,omitempty"`
	LocalAxis   Vec3    `json:"localAxis,omitempty"`
	Radius      float64 `json:"radius,omitempty"`
}

// Mate defines a 3D geometric constraint between components or assembly reference geometry.
type Mate struct {
	DrillMount   *DrillMount            `json:"drillMount,omitempty"`
	Motion       *TransmissionReference `json:"motion,omitempty"`
	Transmission *TransmissionSpec      `json:"transmission,omitempty"`
	BrokenRefs   []string               `json:"-"`
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Kind         MateKind               `json:"kind"`
	RefA         MateRef                `json:"refA"`
	RefB         MateRef                `json:"refB"`
	RefC         *MateRef               `json:"refC,omitempty"`      // Symmetric: symmetry plane; Width: 2nd face of group A
	RefD         *MateRef               `json:"refD,omitempty"`      // Width: 2nd face of group B
	Alignment    string                 `json:"alignment,omitempty"` // "aligned" | "antiAligned" | "auto"
	Value        float64                `json:"value,omitempty"`     // distance mm, angle degrees, gear ratio A/B, rack/screw mm/rev
	Min          float64                `json:"min"`                 // limit distance mm or limit angle degrees lower bound
	Max          float64                `json:"max"`                 // limit distance mm or limit angle degrees upper bound
	Flip         bool                   `json:"flip,omitempty"`
	LockRotation bool                   `json:"lockRotation,omitempty"` // Concentric lock-rotation option
	Suppressed   bool                   `json:"suppressed,omitempty"`
	LockRelPose  *Pose                  `json:"lockRelPose,omitempty"` // cached T_A^-1 * T_B for MateLock & LockRotation
	// port-assembly-ext
	MinValue         float64 `json:"minValue,omitempty"`         // Hinge/Slot optional min bound
	MaxValue         float64 `json:"maxValue,omitempty"`         // Hinge/Slot optional max bound
	Ratio            float64 `json:"ratio,omitempty"`            // LinearCoupler ratio
	RatioA           float64 `json:"ratioA,omitempty"`           // LinearCoupler displacement A
	RatioB           float64 `json:"ratioB,omitempty"`           // LinearCoupler displacement B
	Reverse          bool    `json:"reverse,omitempty"`          // LinearCoupler reverse direction
	SlotLength       float64 `json:"slotLength,omitempty"`       // Slot travel length (mm)
	SlotMode         string  `json:"slotMode,omitempty"`         // Slot: "free"|"center"|"distance"|"percent"
	UseAngleLimits   bool    `json:"useAngleLimits,omitempty"`   // Hinge optional angle limit toggle
	CoupledInitPoseA *Pose   `json:"coupledInitPoseA,omitempty"` // Reference pose A for coupled extended mates
	CoupledInitPoseB *Pose   `json:"coupledInitPoseB,omitempty"` // Reference pose B for coupled extended mates
	Error            string  `json:"error,omitempty"`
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
	EqualSpacing bool     `json:"equalSpacing,omitempty"`
	// port-assembly-ext
	HostCompID    string `json:"hostCompId,omitempty"`    // pattern_driven: host component ID
	HostFeatureID string `json:"hostFeatureId,omitempty"` // pattern_driven: host hole/pattern feature ID
	Suppressed    bool   `json:"suppressed,omitempty"`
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
	Study      *MotionStudy         `json:"study,omitempty"`
	Version    int                  `json:"version"`
	DocKind    string               `json:"docKind"` // always "assembly"
	Title      string               `json:"title"`
	Units      string               `json:"units"`
	Components []*AssemblyComponent `json:"components"`
	Mates      []*Mate              `json:"mates"`
	Patterns   []*ComponentPattern  `json:"patterns,omitempty"`
	// port-assembly-ext
	Features           []*AssemblyFeature `json:"features,omitempty"`
	ExplodedViews      []*ExplodedView    `json:"explodedViews,omitempty"`
	ActiveExplodeID    string             `json:"activeExplodeId,omitempty"`
	SavedExplodeFactor float64            `json:"savedExplodeFactor,omitempty"`
	NextID             int                `json:"nextId"`
	Created            time.Time          `json:"created"`
}

// PartResolver resolves external part or assembly documents (open tabs, disk paths, etc.).
type PartResolver interface {
	ResolvePart(docID, path string) (*Document, *BuildResult, error)
	ResolveAssembly(docID, path string) (*AssemblyDoc, *AssemblyBuildResult, error)
}

// ResolvedComponent holds the evaluated local & world geometry for a real or patterned instance.
type ResolvedComponent struct {
	assemblyOps []ExactStep // immutable cuts in local coordinates, inner assembly first
	// A cut can remove an entire body. Track surviving source ordinals
	// separately from the compacted display order for subsequent cuts.
	sourceBodies []int
	// Only roots used by the mate solver own a child build. The manufactured
	// parts in Components carry their owning root ID and rigid local pose.
	SubBuild           *AssemblyBuildResult
	OwnerID            string
	PatternTransform   Pose
	RelativePose       Pose
	SourcePart         *Document
	ResolvedID         string
	ConfigurationName  string
	ConfigurationError string
	Comp               *AssemblyComponent
	PartDoc            *Document
	PartBuild          *BuildResult
	LocalMeshes        []*Mesh
	LocalTess          []*Tessellation
	WorldMeshes        []*Mesh // read-only, rigid instances share local triangle indices and face IDs
	BoundsMin          Vec3
	BoundsMax          Vec3
	Volume             float64
	IsPattern          bool
	SourceID           string
}

func (rc *ResolvedComponent) sourceBody(i int) int {
	if i >= 0 && i < len(rc.sourceBodies) {
		return rc.sourceBodies[i]
	}
	return i
}

func (rc *ResolvedComponent) BodyFinish(i int) (MaterialSpec, bool) {
	if rc.PartDoc == nil || i < 0 || i >= len(rc.LocalMeshes) {
		return MaterialSpec{}, false
	}
	if len(rc.PartDoc.BodyMaterials) == 0 {
		return rc.PartDoc.MaterialForBody("")
	}
	return rc.PartDoc.MaterialForBody(fmt.Sprintf("body%d", rc.sourceBody(i)+1))
}

// AssemblyBuildResult is the complete rebuilt geometry and mate solver state of an assembly.
type AssemblyBuildResult struct {
	FeatureTargets map[string][]string // instances with a detected material change in the display model
	toolDigest     [32]byte
	Roots          []*ResolvedComponent // direct instances and their patterns
	Components     []*ResolvedComponent // physical leaves only, in path order
	TreeError      string
	ByID           map[string]*ResolvedComponent
	Solve          AssemblySolveResult
	Warnings       []string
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
		ExplodedViews: []*ExplodedView{},
		NextID:        1,
		Created:       documentClock.next(time.Now()),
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
		if c != nil && c.ID == id {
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
	id := rc.Comp.ID
	if rc.OwnerID != "" {
		id = rc.OwnerID
	}
	return a.explodedPoseFrom(id, rc.Comp.PatternID, rc.SourceID, rc.Comp.Pose, factor, explodeViewID)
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

func (a *AssemblyDoc) validateLoaded() error {
	if err := checkAssemblyTree(a); err != nil {
		return err
	}
	return a.normalizeLoaded(make(map[string][]byte), nil)
}

// Rebuild resolves all component parts, refreshes MateRef geometry from TopoIDs,
// solves active mates on SE(3), transforms meshes to world coordinates, and expands patterns.
func (a *AssemblyDoc) Rebuild(resolver PartResolver) *AssemblyBuildResult {
	return (*AssemblyLoad)(nil).Rebuild(a, resolver)
}

// Rebuild consumes this load's display data once, even if the tree is invalid.
func (load *AssemblyLoad) Rebuild(a *AssemblyDoc, resolver PartResolver) *AssemblyBuildResult {
	parts := assemblyParts{configurations: make(map[selectionKey]configuredPart), imports: make(map[*byte]*Document)}
	if load != nil {
		parts.initial = load.initial
		*load = AssemblyLoad{}
	}
	res := &AssemblyBuildResult{Components: []*ResolvedComponent{}, ByID: map[string]*ResolvedComponent{}, Warnings: []string{}}
	if a == nil {
		return res
	}
	// Reject an invalid tree before recursion, pose updates or array expansion.
	if err := checkAssemblyTree(a); err != nil {
		res.failTree(err)
		return res
	}
	a.resolveInstances(resolver, res, parts)
	return res
}

// The root already checked the whole tree. Only local, unmachined part
// builds are reusable across branches, never a solved child or world mesh.
func (a *AssemblyDoc) rebuildChild(parts assemblyParts) *AssemblyBuildResult {
	res := &AssemblyBuildResult{Components: []*ResolvedComponent{}, ByID: map[string]*ResolvedComponent{}, Warnings: []string{}}
	a.resolveInstances(nil, res, parts)
	return res
}

func (a *AssemblyDoc) resolveInstances(resolver PartResolver, res *AssemblyBuildResult, parts assemblyParts) {
	res.Roots = make([]*ResolvedComponent, 0, len(a.Components))
	for _, c := range a.Components {
		c.Pose = c.Pose.Normalized()
		c.Density = effectiveDensity(c.Density)
		rc := &ResolvedComponent{Comp: c}
		if !c.Suppressed {
			if child := c.EmbeddedAssembly; child != nil {
				// Nested documents are standalone snapshots. Never re-resolve
				// their old tab IDs or paths against an unrelated workspace.
				rc.SubBuild = child.rebuildChild(parts)
				if err := child.checkModel(rc.SubBuild, c.emptySWFrame()); err != nil {
					rc.ConfigurationError = fmt.Sprintf("子装配重建失败，%v", err)
					res.Warnings = append(res.Warnings, c.Name+"："+rc.ConfigurationError)
				}
			} else if err := rc.resolvePart(resolver, parts); err != nil {
				res.Warnings = append(res.Warnings, fmt.Sprintf("%s: 无法解析零件 (%v)", c.Name, err))
			}
		}
		res.Roots = append(res.Roots, rc)
		res.ByID[c.ID] = rc
	}
	for _, m := range a.Mates {
		err := m.RefreshReferences(res.ByID)
		if err == nil {
			err = a.refreshDrillMount(m)
		}
		if err != nil {
			res.Warnings = append(res.Warnings, m.Name+"："+err.Error())
		}
	}
	res.Solve = SolveAssembly(a, AssemblySolveOptions{})
	if a.HasFlexible() {
		if !res.Solve.Converged {
			res.Warnings = append(res.Warnings, res.Solve.Message)
		}
		// Regenerate only occurrences that changed internally, so that
		// child patterns, cuts, STEP placements and inertia use solved
		// positions. A pure parent placement reuses the child geometry.
		for _, rc := range res.Roots {
			if !res.Solve.movedFrames[rc.Comp.ID] {
				continue
			}
			child := rc.Comp.EmbeddedAssembly
			rc.SubBuild = child.rebuildChild(parts)
			if err := child.CheckModel(rc.SubBuild); err != nil {
				rc.ConfigurationError = fmt.Sprintf("柔性子装配重新定位失败，%v", err)
				res.Warnings = append(res.Warnings, rc.Comp.Name+"："+rc.ConfigurationError)
			}
		}
	}
	for _, rc := range res.Roots {
		if !rc.Comp.Suppressed && rc.SubBuild == nil {
			populateWorldGeometry(rc, nil)
		}
	}
	for _, pat := range a.Patterns {
		if pat == nil || pat.Suppressed || len(pat.SourceIDs) == 0 {
			continue
		}
		for _, inst := range expandComponentPattern(pat, res.ByID) {
			if res.ByID[inst.Comp.ID] != nil {
				res.failTree(fmt.Errorf("阵列实例标识重复 %s", inst.Comp.ID))
				return
			}
			res.Roots = append(res.Roots, inst)
			res.ByID[inst.Comp.ID] = inst
		}
	}
	for _, rc := range res.Roots {
		if rc.Comp.EmbeddedAssembly == nil {
			res.Components = append(res.Components, rc)
		} else if rc.SubBuild != nil && rc.ConfigurationError == "" {
			res.addRigidLeaves(rc)
		}
	}
	// port-assembly-ext: apply assembly-level Extruded Cuts & Hole Series in world space (without mutating source .osd files).
	applyAssemblyFeatures(a, res)
	a.verifyDrillMounts(res)
}

// A rigid copy has exactly the source volume, including any inner machining.
// Compute world bounds from the placed vertices even for rotated copies.
func populateWorldGeometry(rc *ResolvedComponent, source *ResolvedComponent) {
	mat := rc.Comp.Pose.ToMat4()
	metrics := rc.PartBuild.pristineImport()
	useImportVolume := metrics != nil && len(rc.assemblyOps) == 0
	rc.WorldMeshes = make([]*Mesh, 0, len(rc.LocalMeshes))
	var vol float64
	hasBounds := false
	var bMin, bMax Vec3
	for _, lm := range rc.LocalMeshes {
		if lm == nil || len(lm.Tris) == 0 {
			continue
		}
		wm := lm.rigidInstance(mat)
		rc.WorldMeshes = append(rc.WorldMeshes, wm)
		if source == nil && !useImportVolume {
			vol += lm.Volume()
		}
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
	if source != nil && hasBounds {
		rc.Volume = source.Volume
	}
	// Proper rigid placement and opposite-hand copies preserve volume.
	// Use only the integrals persisted with pristine imported stock here.
	// Native configuration siblings may not share a live OCCT checkpoint.
	// Machined leaves can already contain an inner assembly cut.
	if useImportVolume && hasBounds {
		rc.Volume = metrics.Volume
	}
	rc.BoundsMin = bMin
	rc.BoundsMax = bMax
}

func expandComponentPattern(pat *ComponentPattern, byID map[string]*ResolvedComponent) []*ResolvedComponent {
	var out []*ResolvedComponent
	switch pat.Kind {
	// port-assembly-ext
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
		sourceBodies:       src.sourceBodies,
		SubBuild:           src.SubBuild,
		SourcePart:         src.SourcePart,
		ResolvedID:         src.ResolvedID,
		ConfigurationName:  src.ConfigurationName,
		ConfigurationError: src.ConfigurationError,
		PartDoc:            src.PartDoc,
		PartBuild:          src.PartBuild,
		LocalMeshes:        src.LocalMeshes,
		LocalTess:          src.LocalTess,
		IsPattern:          true,
		PatternTransform:   pose.Mul(src.Comp.Pose.Inverse()),
		SourceID:           src.Comp.ID,
	}
	populateWorldGeometry(rc, src)
	return rc
}

// NewPresetPart generates a realistic parametric sample Part Document ready to insert
// into an assembly or drawing. Supported kinds: "plate", "block", "shaft", "collar", "bracket".
func NewPresetPart(kind string) *Document {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "pulley28", "compound56", "cam10", "follower10":
		return transmissionPreset(kind)
	case "gear20":
		return gearPreset(20)
	case "gear40":
		return gearPreset(40)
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
