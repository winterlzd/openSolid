package cad

import (
	"fmt"
	"math"
)

// PipeInfo describes the untrimmed sweep tool. Boolean operations can change
// the resulting part volume. Center length and wall area are analytic.
type PipeInfo struct {
	Length      float64 `json:"length"`
	Volume      float64 `json:"volume"`
	Area        float64 `json:"area"`
	Bends       int     `json:"bends"`
	Closed      bool    `json:"closed"`
	InnerRadius float64 `json:"innerRadius"`
}

func (b *BuildResult) Pipe(id string) *PipeInfo {
	if b != nil {
		if value, ok := b.pipes[id]; ok {
			return &value
		}
	}
	return nil
}

func (f *Feature) validatePipe() error {
	if f.Op != "" && f.Op != "boss" && f.Op != "cut" {
		return fmt.Errorf("圆形扫描只支持凸台或切除")
	}
	if f.PathSketchID == "" || f.SketchID != "" || f.SecondSketchID != "" || len(f.ProfileSketchIDs) != 0 || len(f.GuideSketchIDs) != 0 || f.SourceFeature != "" {
		return fmt.Errorf("圆形扫描需要一条路径草图，无需截面或引导线")
	}
	if f.Ruled || f.Through || f.Midplane || f.Reverse || f.Both || f.Depth != 0 || f.Depth2 != 0 || f.EndCondition != "" || f.Thin || f.TwistDeg != 0 || f.Draft != 0 || f.Draft2 != 0 || f.TrimPlane != "" || f.TrimOffset != 0 {
		return fmt.Errorf("圆形扫描按路径全长生成，空心管请使用壁厚参数")
	}
	if !isFinite(f.Radius) || f.Radius <= surfaceJoinTol || f.Radius > 1e7 {
		return fmt.Errorf("扫描外半径需大于 0 且不超过 10⁷ mm")
	}
	if !isFinite(f.Thickness) || f.Thickness != 0 && (f.Thickness <= pipeClearanceTol(f.Radius) || f.Radius-f.Thickness <= surfaceJoinTol) {
		return fmt.Errorf("管壁厚度必须小于外半径并保留有效内孔，设为 0 可生成实心圆棒")
	}
	if !isFinite(f.BendRadius) || f.BendRadius != 0 && (f.BendRadius <= f.Radius+pipeClearanceTol(f.Radius) || f.BendRadius > 1e7) {
		return fmt.Errorf("自动弯曲的中心线半径必须大于扫描外半径且不超过 10⁷ mm")
	}
	return nil
}

func (f *Feature) pipeInnerRadius() float64 {
	if f.Thickness > 0 {
		return f.Radius - f.Thickness
	}
	return 0
}

func (d *Document) pipePath(f *Feature) (surfaceSection, error) {
	if err := f.validatePipe(); err != nil {
		return surfaceSection{}, err
	}
	original := d.Sketch(f.PathSketchID)
	s := original
	if s == nil {
		return surfaceSection{}, fmt.Errorf("管路路径草图不存在")
	}
	if f.BendRadius > 0 {
		var err error
		s, err = roundedPipePath(s, f.BendRadius)
		if err != nil {
			return surfaceSection{}, err
		}
	}
	path, err := validatedPipePath(s, f.Radius)
	if err != nil {
		return surfaceSection{}, err
	}
	for i := range path.segs {
		path.segs[i].sourceID = original.ID + ":" + path.segs[i].sourceID
	}
	if !path.closed {
		for i, pt := range []Vec2{path.segs[0].p0, path.segs[len(path.segs)-1].p1} {
			// Resolve against the input sketch, even if the first or last
			// straight was completely replaced by an automatic bend.
			for _, e := range original.Entities {
				if e == nil || e.Construction || e.Kind != EntityLine && e.Kind != EntityArc {
					continue
				}
				for k := len(e.Pts) - 2; k < len(e.Pts); k++ {
					if pt.Dist(e.Pts[k]) <= surfaceJoinTol {
						if path.endRefs[i] != "" {
							return surfaceSection{}, fmt.Errorf("管路端点引用不唯一")
						}
						path.endRefs[i] = fmt.Sprintf("cap:%s:%s:%d", original.ID, e.ID, k)
					}
				}
			}
			if path.endRefs[i] == "" {
				return surfaceSection{}, fmt.Errorf("找不到管路端点引用")
			}
		}
	}
	return path, nil
}

func (f *Feature) pipeInfo(path surfaceSection) PipeInfo {
	inner := f.pipeInnerRadius()
	info := PipeInfo{Closed: path.closed, InnerRadius: inner}
	for _, seg := range path.segs {
		info.Length += exactSegLength(seg)
		if seg.kind == 1 {
			info.Bends++
		}
	}
	if path.circle {
		info.Bends = 1
	}
	sum := f.Radius + inner
	crossArea := math.Pi * sum * (f.Radius - inner)
	info.Volume = crossArea * info.Length
	info.Area = 2 * math.Pi * sum * info.Length
	if !info.Closed {
		info.Area += 2 * crossArea
	}
	return info
}

// Private OSG1 worker step. Each segment is a signed arc angle (zero for
// lines), start, end and center. No display vertices are used for exchange.
const exactPipeBody int32 = 15

func (d *Document) exactPipe(f *Feature) (ExactStep, error) {
	path, err := d.pipePath(f)
	if err != nil {
		return ExactStep{}, err
	}
	n := path.plane.Normal()
	data := []float64{f.solidMode(), f.Radius, f.pipeInnerRadius(), 0, float64(len(path.segs)), n.X, n.Y, n.Z}
	if path.closed {
		data[3] = 1
	}
	for _, seg := range path.segs {
		data = append(data, seg.sweep)
		for _, v := range []Vec2{seg.p0, seg.p1, seg.center} {
			p := path.plane.ToWorld(v)
			data = append(data, p.X, p.Y, p.Z)
		}
	}
	return ExactStep{Kind: exactPipeBody, Values: data}, nil
}
