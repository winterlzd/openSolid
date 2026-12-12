package cad

import (
	"bufio"
	"fmt"
	"io"
	"math"
	"slices"
)

const (
	sheetMinDim      = 1e-3
	sheetMaxDim      = 1e5
	sheetMaxTotalLen = 1e6
	sheetMaxSegments = 256
	sheetMinAngleDeg = 1e-3
	sheetMaxAngleDeg = 180.0
)

// SheetSpec describes a constant-thickness bent sheet with parallel bend axes.
// Lengths are straight tangent-to-tangent lengths in mm; Angles are signed bend
// turn angles in degrees (0 < |angle| < 180), with len(Angles) == len(Lengths)-1.
type SheetSpec struct {
	Holes        []SheetHole `json:"holes,omitempty"`
	Width        float64     `json:"width"`
	Thickness    float64     `json:"thickness"`
	InsideRadius float64     `json:"insideRadius"`
	KFactor      float64     `json:"kFactor"`
	Lengths      []float64   `json:"lengths"`
	Angles       []float64   `json:"angles"`
}

func (p SheetSpec) validate() error {
	if !isFinite(p.Width) || p.Width < sheetMinDim || p.Width > sheetMaxDim {
		return fmt.Errorf("板宽无效: %v", p.Width)
	}
	if !isFinite(p.Thickness) || p.Thickness < sheetMinDim || p.Thickness > sheetMaxDim {
		return fmt.Errorf("板厚无效: %v", p.Thickness)
	}
	if !isFinite(p.KFactor) || p.KFactor < 0 || p.KFactor > 1 {
		return fmt.Errorf("K 因子必须在 [0, 1] 范围内: %v", p.KFactor)
	}
	if len(p.Lengths) == 0 || len(p.Lengths) > sheetMaxSegments {
		return fmt.Errorf("直段数量无效: %d", len(p.Lengths))
	}
	if len(p.Angles) != len(p.Lengths)-1 {
		return fmt.Errorf("折弯角数量 %d 与直段数量 %d 不匹配", len(p.Angles), len(p.Lengths))
	}
	minR := 0.0
	if len(p.Angles) > 0 {
		minR = sheetMinDim
	}
	if !isFinite(p.InsideRadius) || p.InsideRadius < minR || p.InsideRadius > sheetMaxDim {
		return fmt.Errorf("内折弯半径无效: %v", p.InsideRadius)
	}
	for i, l := range p.Lengths {
		if !isFinite(l) || l < sheetMinDim || l > sheetMaxDim {
			return fmt.Errorf("第 %d 段直段长度无效：%v", i+1, l)
		}
	}
	for i, a := range p.Angles {
		aa := math.Abs(a)
		if !isFinite(a) || aa < sheetMinAngleDeg || aa >= sheetMaxAngleDeg {
			return fmt.Errorf("第 %d 处折弯角无效：%v", i+1, a)
		}
	}
	return p.validateHoles()
}

// Copy separates editable inputs, snapshots, and cached geometry.
func (p *SheetSpec) Copy() *SheetSpec {
	if p == nil {
		return nil
	}
	q := *p
	q.Holes = slices.Clone(p.Holes)
	q.Lengths = slices.Clone(p.Lengths)
	q.Angles = slices.Clone(p.Angles)
	return &q
}

type BendLine struct {
	Center    float64 `json:"center"`
	Angle     float64 `json:"angle"`
	Allowance float64 `json:"allowance"`
}
type FlatPattern struct {
	Holes     []FlatHole `json:"holes,omitempty"`
	Length    float64    `json:"length"`
	Width     float64    `json:"width"`
	Thickness float64    `json:"thickness"`
	Bends     []BendLine `json:"bends"`
}

func (p SheetSpec) bendAllowance(angle float64) float64 {
	return math.Abs(angle) * (math.Pi / 180) * (p.InsideRadius + p.KFactor*p.Thickness)
}

// FlatLength returns the developed neutral-axis length in mm:
// sum(Lengths) + sum(|rad| * (InsideRadius + KFactor*Thickness)).
func (p SheetSpec) FlatLength() (float64, error) {
	if err := p.validate(); err != nil {
		return 0, err
	}
	total := 0.0
	for _, l := range p.Lengths {
		total += l
	}
	for _, a := range p.Angles {
		total += p.bendAllowance(a)
	}
	if !isFinite(total) || total <= 0 || total > sheetMaxTotalLen {
		return 0, fmt.Errorf("展开总长度超出合理范围: %v", total)
	}
	return total, nil
}

// Profile generates a closed, CCW exact 2D cross-section sketch using EntityLine
// and EntityArc with deterministic entity IDs prefixed by id.
func (p SheetSpec) Profile(id string, plane Plane) (*Sketch, error) {
	if _, err := p.FlatLength(); err != nil {
		return nil, err
	}
	if !isFiniteVec3(plane.Origin) || !isFiniteVec3(plane.XDir) || !isFiniteVec3(plane.YDir) {
		return nil, fmt.Errorf("草图基准平面包含非法数值")
	}
	if id == "" {
		id = "sheet"
	}

	halfT := 0.5 * p.Thickness
	rIn := p.InsideRadius
	rMid := rIn + halfT
	rOut := rIn + p.Thickness

	pos := V2(0, 0)
	dir := V2(1, 0)
	left := dir.Perp()
	rCur := pos.Sub(left.Scale(halfT))
	lCur := pos.Add(left.Scale(halfT))
	rStart, lStart := rCur, lCur

	n := len(p.Lengths)
	rightEnts := make([]*Entity, 0, 2*n-1)
	leftEnts := make([]*Entity, 0, 2*n-1)

	for i, l := range p.Lengths {
		pos = pos.Add(dir.Scale(l))
		rNext := pos.Sub(left.Scale(halfT))
		lNext := pos.Add(left.Scale(halfT))
		rightEnts = append(rightEnts, &Entity{
			ID:   fmt.Sprintf("%s:bot:%d", id, i),
			Kind: EntityLine,
			Pts:  []Vec2{rCur, rNext},
		})
		leftEnts = append(leftEnts, &Entity{
			ID:   fmt.Sprintf("%s:top:%d", id, i),
			Kind: EntityLine,
			Pts:  []Vec2{lCur, lNext},
		})
		rCur, lCur = rNext, lNext

		if i < len(p.Angles) {
			ang := p.Angles[i]
			rad := ang * (math.Pi / 180.0)
			cw := ang < 0
			dirNext := dir.Rotate(rad).Unit()
			leftNext := dirNext.Perp()

			var center Vec2
			var rRad, lRad float64
			if ang > 0 {
				center = pos.Add(left.Scale(rMid))
				pos = center.Sub(leftNext.Scale(rMid))
				rRad, lRad = rOut, rIn
			} else {
				center = pos.Sub(left.Scale(rMid))
				pos = center.Add(leftNext.Scale(rMid))
				rRad, lRad = rIn, rOut
			}
			rEnd := pos.Sub(leftNext.Scale(halfT))
			lEnd := pos.Add(leftNext.Scale(halfT))

			rightEnts = append(rightEnts, &Entity{
				ID:     fmt.Sprintf("%s:bot_arc:%d", id, i),
				Kind:   EntityArc,
				Pts:    []Vec2{center, rCur, rEnd},
				Radius: rRad,
				CW:     cw,
			})
			leftEnts = append(leftEnts, &Entity{
				ID:     fmt.Sprintf("%s:top_arc:%d", id, i),
				Kind:   EntityArc,
				Pts:    []Vec2{center, lCur, lEnd},
				Radius: lRad,
				CW:     cw,
			})
			rCur, lCur = rEnd, lEnd
			dir, left = dirNext, leftNext
		}
	}

	entities := make([]*Entity, 0, len(rightEnts)+len(leftEnts)+2)
	entities = append(entities, rightEnts...)
	entities = append(entities, &Entity{
		ID:   fmt.Sprintf("%s:end", id),
		Kind: EntityLine,
		Pts:  []Vec2{rCur, lCur},
	})
	for i := len(leftEnts) - 1; i >= 0; i-- {
		e := leftEnts[i]
		if e.Kind == EntityArc {
			e.Pts[1], e.Pts[2] = e.Pts[2], e.Pts[1]
			e.CW = !e.CW
		} else {
			e.Pts[0], e.Pts[1] = e.Pts[1], e.Pts[0]
		}
		entities = append(entities, e)
	}
	entities = append(entities, &Entity{
		ID:   fmt.Sprintf("%s:start", id),
		Kind: EntityLine,
		Pts:  []Vec2{lStart, rStart},
	})

	sk := &Sketch{
		ID:       id,
		Name:     id,
		Plane:    plane.Orthonormalize(),
		Entities: entities,
	}
	if _, err := exactProfileParams(sk); err != nil {
		return nil, fmt.Errorf("钣金截面自交或几何无效: %w", err)
	}
	return sk, nil
}

// FlatPattern checks the complete folded outline before exposing a blank.
// Positions are measured from the starting tangent along the neutral axis.
func (p SheetSpec) FlatPattern() (*FlatPattern, error) {
	if _, err := p.Profile("flat", PlaneXY()); err != nil {
		return nil, err
	}
	length, err := p.FlatLength()
	if err != nil {
		return nil, err
	}
	pattern := &FlatPattern{Length: length, Width: p.Width, Thickness: p.Thickness, Bends: make([]BendLine, 0, len(p.Angles))}
	x := 0.0
	for i, a := range p.Angles {
		x += p.Lengths[i]
		allowance := p.bendAllowance(a)
		pattern.Bends = append(pattern.Bends, BendLine{Center: x + allowance/2, Angle: a, Allowance: allowance})
		x += allowance
	}
	for _, hole := range p.Holes {
		start := 0.0
		if hole.Segment > 1 {
			b := pattern.Bends[hole.Segment-2]
			start = b.Center + b.Allowance/2
		}
		pattern.Holes = append(pattern.Holes, FlatHole{Segment: hole.Segment, X: start + hole.Offset, Y: hole.Across, Diameter: hole.Diameter})
	}
	return pattern, nil
}

// WriteFlatDXF writes a millimetre-unit ASCII R12 DXF containing the rectangular
// blank outline (OUTLINE), circles (HOLES) and bend midlines (BEND_UP / BEND_DOWN).
func (p SheetSpec) WriteFlatDXF(w io.Writer) error {
	if w == nil {
		return fmt.Errorf("DXF 输出流为空")
	}
	pattern, err := p.FlatPattern()
	if err != nil {
		return err
	}
	flatLen := pattern.Length

	bw := bufio.NewWriter(w)
	dxfLine := func(layer string, x0, y0, x1, y1 float64) {
		fmt.Fprintf(bw, "0\nLINE\n8\n%s\n10\n%.6f\n20\n%.6f\n11\n%.6f\n21\n%.6f\n",
			layer, x0, y0, x1, y1)
	}

	fmt.Fprintln(bw, "0\nSECTION\n2\nHEADER\n9\n$ACADVER\n1\nAC1009\n9\n$INSUNITS\n70\n4\n0\nENDSEC")
	fmt.Fprintln(bw, "0\nSECTION\n2\nTABLES")
	fmt.Fprintln(bw, "0\nTABLE\n2\nLTYPE\n70\n2")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nCONTINUOUS\n70\n0\n3\nSolid line\n72\n65\n73\n0\n40\n0.0")
	fmt.Fprintln(bw, "0\nLTYPE\n2\nDASHED\n70\n0\n3\nDashed __ __ __\n72\n65\n73\n2\n40\n4.0\n49\n2.5\n49\n-1.5")
	fmt.Fprintln(bw, "0\nENDTAB")
	fmt.Fprintln(bw, "0\nTABLE\n2\nLAYER\n70\n4")
	fmt.Fprintln(bw, "0\nLAYER\n2\nOUTLINE\n70\n0\n62\n7\n6\nCONTINUOUS")
	fmt.Fprintln(bw, "0\nLAYER\n2\nHOLES\n70\n0\n62\n7\n6\nCONTINUOUS")
	fmt.Fprintln(bw, "0\nLAYER\n2\nBEND_UP\n70\n0\n62\n3\n6\nDASHED")
	fmt.Fprintln(bw, "0\nLAYER\n2\nBEND_DOWN\n70\n0\n62\n1\n6\nDASHED")
	fmt.Fprintln(bw, "0\nENDTAB\n0\nENDSEC")

	fmt.Fprintln(bw, "0\nSECTION\n2\nENTITIES")
	dxfLine("OUTLINE", 0, 0, flatLen, 0)
	dxfLine("OUTLINE", flatLen, 0, flatLen, p.Width)
	dxfLine("OUTLINE", flatLen, p.Width, 0, p.Width)
	dxfLine("OUTLINE", 0, p.Width, 0, 0)

	for _, h := range pattern.Holes {
		fmt.Fprintf(bw, "0\nCIRCLE\n8\nHOLES\n10\n%.9f\n20\n%.9f\n30\n0\n40\n%.9f\n", h.X, h.Y, h.Diameter/2)
	}
	for _, b := range pattern.Bends {
		layer := "BEND_UP"
		if b.Angle < 0 {
			layer = "BEND_DOWN"
		}
		dxfLine(layer, b.Center, 0, b.Center, p.Width)
	}

	fmt.Fprintln(bw, "0\nENDSEC\n0\nEOF")
	return bw.Flush()
}

func isFiniteVec3(v Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

// SheetStock guards manufacturing output. A folded feature with downstream
// cuts cannot be delivered as an uncut rectangular blank.
func (d *Document) SheetStock(build *BuildResult) (*SheetSpec, error) {
	if d == nil || len(d.Features) == 0 || d.Features[0].Kind != FeatSheet || d.Features[0].Sheet == nil {
		return nil, fmt.Errorf("请先创建钣金基体")
	}
	if d.RollbackAfter != "" {
		return nil, fmt.Errorf("展开前请将回退栏移动至末尾")
	}
	if d.Imported != nil || d.Features[0].Suppressed {
		return nil, fmt.Errorf("钣金基体不可用")
	}
	for _, f := range d.Features[1:] {
		if !f.Suppressed {
			return nil, fmt.Errorf("展开暂不支持后续特征 %s，请先压缩该特征", f.Name)
		}
	}
	if err := d.CheckModel(build); err != nil {
		return nil, err
	}
	return d.Features[0].Sheet.Copy(), nil
}

func (d *Document) checkSheetFeature(index int, f *Feature) error {
	if f.Kind != FeatSheet {
		if f.Sheet != nil {
			return fmt.Errorf("钣金参数仅适用于钣金基体")
		}
		return nil
	}
	if index != 0 || d.Imported != nil {
		return fmt.Errorf("钣金基体必须是零件的第一个实体特征")
	}
	if f.Sheet == nil || f.SketchID != "" || f.Op != "boss" || f.Merge {
		return fmt.Errorf("钣金基体需要独立的折弯参数")
	}
	return f.Sheet.validate()
}
