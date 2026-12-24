package cad

import (
	"fmt"
	"math"
)

// SheetStageInput addresses one-based rows in the bend table, followed by
// the transverse flanges in the same order as the flat pattern. Percent
// controls how far those bends open. No source parameters are changed.
type SheetStageInput struct {
	FixedPanel int   `json:"fixedPanel,omitempty"`
	Unfold     []int `json:"unfold"`
	Percent    *int  `json:"percent,omitempty"`
}

type StageBend struct {
	Index     int     `json:"index"`
	Edge      string  `json:"edge,omitempty"`
	Kind      string  `json:"kind,omitempty"`
	Original  float64 `json:"original"`
	Angle     float64 `json:"angle"`
	Radius    float64 `json:"radius"` // 0 for a completely developed strip
	Allowance float64 `json:"allowance"`
	Selected  bool    `json:"selected"`
	// The actual midpoint generators on both skins, in model coordinates.
	From     Vec3 `json:"from"`
	To       Vec3 `json:"to"`
	BackFrom Vec3 `json:"backFrom"`
	BackTo   Vec3 `json:"backTo"`
}

type SheetStage struct {
	FixedPanel int         `json:"fixedPanel"`
	PanelCount int         `json:"panelCount"`
	Percent    int         `json:"percent"`
	Bends      []StageBend `json:"bends"`
	// Transient topology keys for picking either skin in this preview.
	// IDs refer to stable panel/bend keys and need not equal table rows.
	PanelFaces map[string]int `json:"panelFaces"`
	BendFaces  map[string]int `json:"bendFaces"`
}

// BendStage returns an inspection mesh and surface guides. It deliberately
// does not publish persistent topology or change a flat export. Each bend
// retains its own neutral length and effective K (including BA/BD overrides).
// Intermediate states are geometric previews, not a forming simulation.
func (p SheetSpec) BendStage(req SheetStageInput) (*SheetStage, *Mesh, error) {
	const id = "stage"
	folded, err := p.Profile(id, PlaneXY())
	if err != nil {
		return nil, nil, err
	}
	fixed := req.FixedPanel
	if fixed == 0 {
		fixed = max(1, p.FixedPanel)
	}
	if fixed < 1 || fixed > len(p.Lengths) {
		return nil, nil, fmt.Errorf("请在 1 至 %d 之间选择固定直段", len(p.Lengths))
	}
	n := p.bendCount()
	if n == 0 {
		return nil, nil, fmt.Errorf("当前钣金还没有折弯")
	}
	s := &SheetStage{FixedPanel: fixed, PanelCount: len(p.Lengths), Percent: 100, Bends: make([]StageBend, n)}
	if req.Percent != nil {
		s.Percent = *req.Percent
	}
	if s.Percent < 0 || s.Percent > 100 {
		return nil, nil, fmt.Errorf("展开程度必须在 0%% 至 100%% 之间")
	}
	for _, idx := range req.Unfold {
		if idx < 1 || idx > n {
			return nil, nil, fmt.Errorf("折弯序号超出范围，请选择 1 至 %d", n)
		}
		if s.Bends[idx-1].Selected {
			return nil, nil, fmt.Errorf("第 %d 道折弯重复", idx)
		}
		s.Bends[idx-1].Selected = true
	}
	for i := range s.Bends {
		b := &s.Bends[i]
		a, d := p.processBend(i)
		_, ba, _, k, err := p.resolveBend(i)
		if err != nil {
			return nil, nil, err
		}
		b.Index, b.Original, b.Kind, b.Angle, b.Radius, b.Allowance = i+1, a, d.Kind, a, d.Radius, ba
		if i >= len(p.Angles) {
			b.Edge = p.SideFlanges[i-len(p.Angles)].Edge
		}
		if b.Selected && s.Percent > 0 {
			b.Angle = a * (float64(100-s.Percent) / 100)
			if s.Percent == 100 {
				b.Radius = 0
			} else {
				b.Radius = ba/(math.Abs(b.Angle)*math.Pi/180) - k*p.Thickness
				if !isFinite(b.Radius) || b.Radius <= 0 {
					return nil, nil, fmt.Errorf("第 %d 道折弯无法保持中性层长度", i+1)
				}
			}
		}
	}
	// Anchor the chosen tangent panel at its original world transform,
	// independently of the design's persistent fixed panel or panel keys.
	plane := PlaneXY()
	if fixed != max(p.FixedPanel, 1) {
		plane = panelFrame(folded, fixed-1)
	}
	p.FixedPanel = fixed
	profile, err := p.formingProfile(id, plane, s)
	if err != nil {
		return nil, nil, fmt.Errorf("此展开状态无效，%w", err)
	}
	mesh, err := p.formingMesh(id, profile, s)
	if err != nil {
		return nil, nil, err
	}
	p.stageGuides(id, profile, s)
	return s, mesh, nil
}

// Panel local X follows the tangent, local Y points to its left skin.
func panelFrame(sk *Sketch, panel int) Plane {
	k := 2 * panel
	r, l := sk.Entities[k], sk.Entities[len(sk.Entities)-2-k]
	o := sk.Plane.ToWorld(r.Pts[0].Add(l.Pts[1]).Scale(.5))
	x := sk.Plane.ToWorld(r.Pts[1]).Sub(sk.Plane.ToWorld(r.Pts[0])).Unit()
	return Plane{Origin: o, XDir: x, YDir: sk.Plane.Normal().Cross(x).Unit()}
}

func (p SheetSpec) stageSide(s SheetSideFlange, stage *SheetStage) (sideSection, float64) {
	if stage != nil {
		for _, b := range stage.Bends[len(p.Angles):] {
			if b.Edge != s.Edge {
				continue
			}
			if b.Angle == 0 {
				return sideSection{}, b.Allowance
			}
			s.Angle, s.Radius = b.Angle, b.Radius
			break
		}
	}
	return p.sideSection(s), 0
}

func (p SheetSpec) stageGuides(id string, sk *Sketch, stage *SheetStage) {
	stage.PanelFaces = make(map[string]int, 2*stage.PanelCount)
	stage.BendFaces = make(map[string]int, 2*len(stage.Bends))
	for i := range p.Lengths {
		k := 2 * i
		stage.PanelFaces[sk.Entities[k].ID] = i + 1
		stage.PanelFaces[sk.Entities[len(sk.Entities)-2-k].ID] = i + 1
	}
	mid := func(e *Entity) Vec3 {
		if e.Kind == EntityLine {
			return sk.Plane.ToWorld(e.Pts[0].Add(e.Pts[1]).Scale(.5))
		}
		a, z := e.ArcAngles()
		rad := (a + z) / 2
		return sk.Plane.ToWorld(e.Pts[0].Add(V2(math.Cos(rad), math.Sin(rad)).Scale(e.Radius)))
	}
	span := sk.Plane.Normal().Scale(p.Width)
	for i := range p.Angles {
		b, k := &stage.Bends[i], 2*i+1
		stage.BendFaces[sk.Entities[k].ID] = b.Index
		stage.BendFaces[sk.Entities[len(sk.Entities)-2-k].ID] = b.Index
		b.From, b.BackFrom = mid(sk.Entities[k]), mid(sk.Entities[len(sk.Entities)-2-k])
		b.To, b.BackTo = b.From.Add(span), b.BackFrom.Add(span)
	}
	for i, s := range p.SideFlanges {
		b := &stage.Bends[len(p.Angles)+i]
		for _, skin := range []string{"top_arc", "bot_arc"} {
			stage.BendFaces[string(makeFaceID(id, "side:"+s.Edge+":"+skin))] = b.Index
		}
		panel := p.sidePanel(s)
		local := panelFrame(sk, panel)
		axis := local.XDir.Scale(p.panelLength(panel))
		frame := Plane{Origin: local.Origin, XDir: sk.Plane.Normal().Scale(-1), YDir: local.YDir}
		if s.Edge == "far" {
			frame.Origin = frame.Origin.Add(span)
			frame.XDir = sk.Plane.Normal()
		}
		sec, flat := p.stageSide(s, stage)
		r, l := sec.pointPair(.5)
		if flat > 0 {
			r, l = V2(flat/2, -p.Thickness/2), V2(flat/2, p.Thickness/2)
		}
		b.From, b.BackFrom = frame.ToWorld(r), frame.ToWorld(l)
		b.To, b.BackTo = b.From.Add(axis), b.BackFrom.Add(axis)
	}
}
