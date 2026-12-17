package main

import (
	"fmt"
	"math"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func trimmedMode(refs []MeasureRef) bool {
	for _, r := range refs {
		if r.Mode == "trimmed" || r.Kind == "body" || r.BodyIndex != nil {
			return true
		}
	}
	return false
}

type measurementPick struct {
	model *cad.MeasurementModel
	kind  string
	id    cad.TopoID
	index int
	frame cad.Mat4
}

type measurementJob struct {
	tab    *docTab
	rev    int
	picks  []measurementPick
	single MeasureResult
}

// Take one snapshot for the pair. The worker may then rebuild a selected
// manufactured product outside the workspace mutex, using its solved pose.
func (s *Solid) captureMeasurement(refs []MeasureRef, frameID, docID string, revision *int) (measurementJob, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	var job measurementJob
	if t == nil || docID != "" && t.id != docID || revision != nil && *revision != t.rev {
		return job, fmt.Errorf("测量文档或版本已改变")
	}
	if len(refs) < 1 || len(refs) > 2 {
		return job, fmt.Errorf("请选择一个或两个测量对象")
	}
	if t.editID != "" || t.edit3DID != "" || t.dragSession != nil || t.asmDrag != nil {
		return job, fmt.Errorf("请先结束编辑或拖动")
	}
	job.tab, job.rev = t, t.rev
	models := map[string]*cad.MeasurementModel{}
	frames := map[string]cad.Mat4{"": cad.Identity4()}
	switch t.kind {
	case DocKindPart:
		if err := t.usablePartGeometry(); err != nil {
			return job, err
		}
		if t.partBuild == nil || t.partDoc == nil {
			return job, fmt.Errorf("缺少零件几何")
		}
		if frameID != "" {
			pl, err := t.partDoc.ResolveFrame(t.partBuild, frameID)
			if err != nil {
				return job, err
			}
			frames[""] = cad.WorldToFrame(pl)
		}
		plan, err := t.partDoc.ExactHistory(t.partBuild)
		if err != nil {
			return job, err
		}
		models[""] = t.partBuild.MeasurementModel(t.partBuild.ExportPlan(plan))
	case DocKindAssembly:
		if frameID != "" || t.asmDoc == nil {
			return job, fmt.Errorf("装配测量请使用装配坐标系")
		}
		if t.asmBuild == nil {
			s.rebuildTabLocked(t)
		}
		ids := []string{}
		for _, r := range refs {
			if r.ComponentID != "" && (len(ids) == 0 || ids[0] != r.ComponentID) {
				ids = append(ids, r.ComponentID)
			}
		}
		if len(ids) == 0 {
			return job, fmt.Errorf("请选择实体零件实例的完整路径")
		}
		plan, err := t.asmDoc.ExactSelection(t.asmBuild, ids)
		if err != nil {
			return job, err
		}
		for _, instance := range plan.Instances {
			model, err := t.asmBuild.MeasurementModel(instance.ID, plan.Parts[instance.Part])
			if err != nil {
				return job, err
			}
			models[instance.ID], frames[instance.ID] = model, instance.Pose.ToMat4()
		}
	default:
		return job, fmt.Errorf("精确测量需要零件或装配体")
	}
	for i, r := range refs {
		pick := measurementPick{model: models[r.ComponentID], frame: frames[r.ComponentID], kind: r.Kind, index: -1}
		if r.BodyIndex != nil && r.Kind != "body" {
			return job, fmt.Errorf("实体索引不能同时指定点、面或边")
		}
		switch {
		case r.Mode == "center" || r.Mode == "apex" || r.Kind == "point" || r.Kind == "vertex" || r.Kind == "refPoint":
			if r.Mode == "trimmed" {
				r.Mode = "geometry"
			}
			resolved, err := s.measureInFrameLocked([]MeasureRef{r}, frameID)
			if err != nil {
				return job, err
			}
			if resolved.Kind != "point" {
				return job, fmt.Errorf("测量对象 %d 未解析到点", i+1)
			}
			pick = measurementPick{kind: "point", frame: cad.Translate4(resolved.Center)}
		case r.Mode != "" && r.Mode != "geometry" && r.Mode != "trimmed":
			return job, fmt.Errorf("实际边界测量不能同时使用无限延伸的轴线或平面")
		case pick.model == nil:
			return job, fmt.Errorf("测量对象 %d 缺少有效的零件实例", i+1)
		case r.Kind == "body" && r.BodyIndex != nil:
			pick.index = *r.BodyIndex
		case r.Kind == "face" && r.Face.TopoID != "":
			pick.id = r.Face.TopoID
		case r.Kind == "edge" && r.Edge.TopoID != "":
			pick.id = r.Edge.TopoID
		default:
			return job, fmt.Errorf("测量对象 %d 需要面、边或实体引用", i+1)
		}
		if len(refs) == 1 && pick.kind == "face" {
			r.Mode = "geometry"
			var err error
			job.single, err = s.measureInFrameLocked([]MeasureRef{r}, frameID)
			if err != nil {
				return job, err
			}
		}
		job.picks = append(job.picks, pick)
	}
	return job, nil
}

func (s *Solid) measureTrimmed(refs []MeasureRef, frameID, docID string, revision *int) (MeasureResult, error) {
	job, err := s.captureMeasurement(refs, frameID, docID, revision)
	if err != nil {
		return MeasureResult{}, err
	}
	targets := make([]cad.TrimmedReference, len(job.picks))
	for i, p := range job.picks {
		if p.kind == "point" {
			targets[i].Frame = p.frame
			continue
		}
		if err := p.model.Prepare(exchange.RebuildPart); err != nil {
			return MeasureResult{}, err
		}
		targets[i], err = p.model.Reference(p.kind, p.id, p.index, p.frame)
		if err != nil {
			return MeasureResult{}, fmt.Errorf("测量对象 %d，%w", i+1, err)
		}
	}
	measured, err := exchange.MeasureTrimmed(targets)
	if err != nil {
		return MeasureResult{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.ws.activeTab()
	if t != job.tab || t.rev != job.rev || t.asmDrag != nil || t.dragSession != nil || t.editID != "" || t.edit3DID != "" {
		return MeasureResult{}, fmt.Errorf("测量期间文档已改变，请重新选择")
	}
	res := job.single
	res.Basis = "occt"
	if len(targets) == 2 {
		a, b := measured.A, measured.B
		d := b.Sub(a)
		res.Kind, res.Distance = "distance", measured.Primary
		res.Dx, res.Dy, res.Dz = math.Abs(d.X), math.Abs(d.Y), math.Abs(d.Z)
		res.Closest = []cad.Vec3{a, b}
		res.Label = fmt.Sprintf("OCCT 最短距离 %.6g mm", res.Distance)
	} else {
		res.Kind = job.picks[0].kind
		switch res.Kind {
		case "face":
			res.AreaBasis, res.Area, res.Perimeter = "occt", measured.Primary, measured.Secondary
			res.Label = fmt.Sprintf("OCCT 面积 %.6g mm² · 周长 %.6g mm", res.Area, res.Perimeter)
		case "edge":
			res.Length = measured.Primary
			res.Label = fmt.Sprintf("OCCT 边长 %.6g mm", res.Length)
		case "body":
			res.AreaBasis, res.Volume, res.Area = "occt", measured.Primary, measured.Secondary
			res.Label = fmt.Sprintf("OCCT 体积 %.6g mm³ · 表面积 %.6g mm²", res.Volume, res.Area)
		}
	}
	return res, nil
}
