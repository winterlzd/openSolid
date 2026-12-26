package exchange

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Build a candidate from ordinary openSolid features, without a B-Rep
// underlay. A successful rebuild is necessary but insufficient: both
// directional differences against the separately translated solid must
// be empty. Never fall back to a different history or publish a prefix.
func (idx *swFeatureIndex) reconstruct(source *cad.Document) (*cad.Document, error) {
	if idx == nil || source == nil || source.Imported == nil || source.Imported.Parasolid == nil {
		return nil, fmt.Errorf("缺少可重建的草图特征索引")
	}
	info := source.Imported.Parasolid
	defeatured := info.SketchStatus == "defeatured" && len(idx.items) == 1 && idx.items[0].Type == "Defeatured" && len(source.Sketches) == 0 && info.SketchesFound == 0
	if !defeatured && (info.SketchStatus != "geometry" || len(source.Sketches) == 0 || len(source.Sketches) > cad.MaxReconstructedSteps || len(source.Sketches) != info.SketchesFound) {
		return nil, fmt.Errorf("特征重建需要完整的平面草图（上限 %d）", cad.MaxReconstructedSteps)
	}
	ref, brep, err := source.Imported.ExchangeData()
	if err != nil {
		return nil, err
	}
	if ref.Solids != 1 || ref.SurfaceFaces != 0 {
		return nil, fmt.Errorf("特征重建仅支持单一封闭实体")
	}
	reference := source.Rebuild()
	if err := source.CheckModel(reference); err != nil {
		return nil, err
	}
	// A display dimension gives the two lengths or the angle but omits
	// direction. Test both signs of one such step, rebuilding the entire
	// downstream history. A symmetric result cannot determine that sign.
	trials := 1
	for _, rec := range idx.records {
		k := rec.key
		if k.XMLName.Local == "Extrusion" && len(k.Dims) == 2 {
			a, ea := k.value("D1", "", "")
			b, eb := k.value("D2", "", "")
			if ea == nil && eb == nil && a != b {
				trials++
			}
		} else if k.XMLName.Local == "Feature" && k.Type == "Revolve" {
			if angle, e := k.value("D1", "", "°"); e == nil && angle < 360 {
				trials++
			}
		}
	}
	if trials > 2 {
		return nil, fmt.Errorf("暂只支持一项需核对方向的非对称双向拉伸或部分旋转")
	}
	var matched *cad.Document
	var failure error
	for trial := range trials {
		var doc *cad.Document
		var steps []cad.ReconstructedStep
		if defeatured {
			doc, steps, err = swTurnedPart(reference, uint32(idx.items[0].ID))
		} else {
			doc, steps, err = idx.candidateDirection(source, reference, trial == 1)
		}
		if err != nil {
			failure = err
			continue
		}
		diff, err := verifySWHistory(doc, brep)
		if err != nil {
			return nil, err
		}
		if !diff.Match {
			failure = fmt.Errorf("重建几何与导入实体不一致，缺少 %.9g mm³，多出 %.9g mm³，表面积差 %.9g mm²", diff.Missing.Volume, diff.Extra.Volume, diff.Candidate.Area-diff.Reference.Area)
			continue
		}
		if matched != nil {
			return nil, fmt.Errorf("正反两个方向均与最终实体一致，无法唯一确定特征方向")
		}
		doc.Reconstruction = &cad.SolidWorksReconstruction{Source: *info, Reference: diff.Reference, Initial: diff.Candidate, ToleranceMM: diff.Tolerance, Steps: steps}
		doc.MaterialID, doc.SourceDensity = source.MaterialID, source.SourceDensity
		matched = doc
	}
	if matched == nil {
		return nil, failure
	}
	return matched, nil
}

func verifySWHistory(doc *cad.Document, brep []byte) (PartDifference, error) {
	// Start from scratch, just as after save/open. No incremental state from
	// the imported reference or exploratory builds may influence the result.
	doc.RequireExact = true
	build := doc.Rebuild()
	plan, err := doc.ExactHistory(build)
	if err != nil {
		return PartDifference{}, err
	}
	if len(plan.BRep) != 0 || len(plan.Steps) == 0 {
		return PartDifference{}, fmt.Errorf("候选历史中仍含导入基体或缺少建模步骤")
	}
	diff, err := CompareParts(plan, &cad.ExactPlan{BRep: brep})
	if err != nil {
		return PartDifference{}, fmt.Errorf("重建几何校验失败：%w", err)
	}
	return diff, nil
}

// The XML groups records by category. Creation order comes exclusively
// from the active configuration's ResolvedFeatures. A Cut may consume an
// older sketch even when another sketch was added more recently.
func (idx *swFeatureIndex) candidate(source *cad.Document, reference *cad.BuildResult) (*cad.Document, []cad.ReconstructedStep, error) {
	return idx.candidateDirection(source, reference, false)
}

func (idx *swFeatureIndex) candidateDirection(source *cad.Document, reference *cad.BuildResult, reverse bool) (*cad.Document, []cad.ReconstructedStep, error) {
	doc := cad.NewDocument()
	doc.NextID = source.NextID
	sketches := map[uint32]*cad.Sketch{}
	budget := 512
	for _, sk := range source.Sketches {
		budget -= len(sk.Entities)
		if budget < 0 || sk.SolidWorks == nil || sketches[sk.SolidWorks.ID] != nil {
			return nil, nil, fmt.Errorf("草图来源不唯一或图元总数超过 512")
		}
		cp := sk.Clone()
		doc.Sketches = append(doc.Sketches, cp)
		sketches[sk.SolidWorks.ID] = cp
	}
	legacy := false
	for _, rec := range idx.records {
		if rec.key.isSketch() && len(rec.data) >= 53 && rec.data.long(49) == 4700 {
			legacy = true
		}
	}
	count := 0
	for i := range idx.items {
		k := &idx.items[i]
		if k.isSketch() || k.XMLName.Local == "Extrusion" || k.Type == "Fillet" || k.Type == "Revolve" || k.Type == "Shell" {
			if idx.hits[k] != 1 {
				return nil, nil, fmt.Errorf("特征 %q 在当前配置中的记录缺失或不唯一", k.Name)
			}
			if !k.isSketch() {
				count++
			}
		}
	}
	if count < 1 || count > cad.MaxReconstructedSteps {
		return nil, nil, fmt.Errorf("仅支持 1 至 %d 步的连续零件历史", cad.MaxReconstructedSteps)
	}
	var prev *cad.BuildResult
	var steps []cad.ReconstructedStep
	pending := map[uint32]*cad.Sketch{}
	for _, rec := range idx.records {
		k := rec.key
		id := uint32(k.ID)
		if k.isSketch() {
			sk := sketches[id]
			if sk == nil {
				return nil, nil, fmt.Errorf("草图 %s 无解析记录", k.Name)
			}
			if bytes.Contains(rec.data, []byte(swContourClass)) {
				return nil, nil, fmt.Errorf("草图 %s 使用了指定轮廓，尚无法核对特征所用区域", k.Name)
			}
			if profile := sk.ExactProfile(); !profile.Eligible {
				return nil, nil, fmt.Errorf("草图 %s 没有可精确建模的轮廓：%s", k.Name, profile.Error)
			}
			if sk.SupportRef == nil {
				fg, err := swSupportFace(prev, sk.Plane, nil)
				if err != nil {
					return nil, nil, fmt.Errorf("草图 %s 的支撑面无法确认：%w", sk.Name, err)
				}
				sk.SupportRef = &cad.SupportRef{Kind: "face", Face: &fg}
				sk.Support = "重建的实体面"
			}
			pending[id] = sk
			continue
		}
		if k.XMLName.Local == "Configuration" || k.XMLName.Local == "Sketch" && k.Type == "Origin" {
			continue
		}
		// These are administrative nodes, including the three default planes.
		if k.XMLName.Local == "Feature" {
			switch k.Type {
			case "Comments", "Favorites", "History", "Selection Sets", "Sensors", "Design Binder", "Annotations", "Notes", "Folder", "Surface Bodies", "Solid Bodies", "Markups", "Equations", "SOLIDWORKS Materials", "SolidWorks Materials", "Plane", "Tables", "Configuration Table", "Ambient", "Directional", "Lights, Cameras and Scene", "Lights and Cameras", "Exploded Views":
				continue
			}
		}
		if legacy && !(k.XMLName.Local == "Extrusion" && k.Type == "Boss-Extrude" && prev == nil && len(k.Dims) == 1 ||
			k.XMLName.Local == "Feature" && k.Type == "Shell" && prev != nil) {
			return nil, nil, fmt.Errorf("旧版历史只支持一次单向凸台和可选的末步抽壳")
		}
		f := &cad.Feature{ID: doc.NewID("f"), Name: k.Name, Op: "boss", Merge: prev != nil}
		step := cad.ReconstructedStep{ID: f.ID, SourceID: id}
		var err error
		switch {
		case k.XMLName.Local == "Feature" && k.Type == "Shell":
			if len(steps)+1 != count {
				return nil, nil, fmt.Errorf("仅可从最终实体核对末步抽壳")
			}
			step.Rule = "inwardShell"
			err = rec.addInwardShell(f, prev, reference)
		case k.XMLName.Local == "Feature" && k.Type == "Fillet":
			step.Rule = "rootFillet"
			err = rec.addRootFillet(f, prev)
		case k.XMLName.Local == "Extrusion" || k.XMLName.Local == "Feature" && k.Type == "Revolve":
			var sk *cad.Sketch
			sk, err = rec.consume(pending)
			if err != nil {
				break
			}
			idx.linkReferences(doc, sk, prev, steps)
			f.SketchID = sk.ID
			step.SketchSourceID = sk.SolidWorks.ID
			step.FaceSupport = sk.SupportRef != nil && sk.SupportRef.Kind == "face"
			if k.Type == "Revolve" {
				step.Rule = "revolve"
				err = rec.addRevolve(f, sk)
				if err == nil && f.Angle < 360 {
					step.Rule, f.Reverse = "partialRevolve", reverse
				}
			} else {
				err = rec.addExtrusion(f, sk, prev, reference, legacy)
				step.Rule = f.EndCondition
				if f.Thin {
					step.Rule = "thinRing"
				}
				if f.Both {
					f.Reverse = reverse
				}
			}
		default:
			return nil, nil, fmt.Errorf("暂不支持 %s（%s %s）的特征重建", k.Name, k.XMLName.Local, k.Type)
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s：%w", k.Name, err)
		}
		doc.Features = append(doc.Features, f)
		prev = doc.RebuildFrom(prev)
		if err := doc.CheckModel(prev); err != nil {
			return nil, nil, fmt.Errorf("%s：%w", k.Name, err)
		}
		if len(prev.Bodies) != 1 || len(prev.BodyTess) != 1 || prev.BodyTess[0] == nil {
			return nil, nil, fmt.Errorf("%s 未形成单一实体", k.Name)
		}
		steps = append(steps, step)
	}
	if len(steps) != count || len(pending) != 0 {
		return nil, nil, fmt.Errorf("源草图和建模特征无法一一对应")
	}
	return doc, steps, nil
}

func (r swFeatureRecord) consume(pending map[uint32]*cad.Sketch) (*cad.Sketch, error) {
	k := r.key
	var sk *cad.Sketch
	if k.Children != "" {
		id, err := strconv.ParseUint(strings.TrimSpace(k.Children), 10, 31)
		if err == nil {
			sk = pending[uint32(id)]
		}
	} else if len(pending) == 1 {
		for _, s := range pending {
			sk = s
		}
	}
	if sk == nil {
		return nil, fmt.Errorf("无法唯一确定所用草图")
	}
	delete(pending, sk.SolidWorks.ID)
	return sk, nil
}

// XML display labels are only candidate values. Fractions, expressions,
// unsupported units and ambiguous names are rejected, never executed.
// A rounded label inconsistent with geometry will fail B-Rep comparison.
func (k *swKeyword) value(name, prefix, suffix string) (float64, error) {
	var x float64
	for _, d := range k.Dims {
		if d.Name != name {
			continue
		}
		s := strings.TrimSpace(d.Value)
		if x != 0 || !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, suffix) {
			return 0, fmt.Errorf("%s 标注重复或单位不支持", name)
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(s, prefix), suffix))
		if len(s) == 0 || len(s) > 40 || strings.Trim(s, ".0123456789") != "" {
			return 0, fmt.Errorf("%s 标注不是数值", name)
		}
		n, err := strconv.ParseFloat(s, 64)
		if err != nil || !(n > 1e-6 && n <= 1e6) {
			return 0, fmt.Errorf("%s 超出尺寸范围", name)
		}
		x = n
	}
	if x == 0 {
		return 0, fmt.Errorf("缺少 %s 标注", name)
	}
	return x, nil
}

// For an unlabelled added boss accept only one preceding parallel plane
// at a nonzero distance explicitly present as an SI double in the source
// feature. The distance is a hint, not a file offset or a guessed default.
// For a sketch support require a unique oriented plane through its origin.
func swSupportFace(prev *cad.BuildResult, pl cad.Plane, record swRecord) (cad.FaceRef, error) {
	var ref cad.FaceRef
	if prev == nil || len(prev.BodyTess) != 1 || prev.BodyTess[0] == nil {
		return ref, fmt.Errorf("需要前序实体")
	}
	n := pl.Normal()
	// Values in the feature stream are metres. SI conversion and projection
	// can differ by several floating point ulps. Compare on a 1e-8 mm grid,
	// scanning the variable-length payload once, independently of face count.
	var hints map[int64]bool
	if record != nil {
		if len(record) > 1<<20 {
			return ref, fmt.Errorf("终止条件记录过大")
		}
		hints = make(map[int64]bool)
		for i := 0; i+8 <= len(record); i++ {
			if mm := record.real(i) * 1000; mm > 1e-6 && mm <= 1e6 {
				hints[int64(math.Round(mm*1e8))] = true
			}
		}
	}
	problems := cad.TopologyProblems(prev.BodyTess)
	for _, g := range prev.BodyTess[0].FaceGroups {
		if !g.Planar || g.SurfaceKind != cad.SurfacePlane || g.Normal.Unit().Cross(n).Len() > 1e-9 {
			continue
		}
		dist := g.Origin.Sub(pl.Origin).Dot(n)
		if record == nil {
			if math.Abs(dist) > 1e-6 || g.Normal.Dot(n) < .999999 {
				continue
			}
		} else {
			if math.Abs(dist) < 1e-6 || dist*g.Normal.Dot(n) <= 0 ||
				!hints[int64(math.Round(math.Abs(dist)*1e8))] {
				continue
			}
		}
		if g.Disconnected || g.ID == "" || problems[g.ID] != "" || ref.TopoID != "" {
			return ref, fmt.Errorf("平面引用分裂或不唯一")
		}
		ref = cad.FaceRef{TopoID: g.ID, SurfaceKind: cad.SurfacePlane, Point: g.Origin, Normal: g.Normal}
	}
	if ref.TopoID == "" {
		return ref, fmt.Errorf("未找到满足记录的唯一平面")
	}
	return ref, nil
}

// Infer a one-sided direction only if the entire previous solid lies to
// one side. A face support supplies an inward cutting direction even when
// other features extend beyond that face. Through depth is recomputed by
// the usual extrusion evaluator on every edit.
func swOneSide(b *cad.BuildResult, p cad.Plane, attached bool) (bool, float64, error) {
	if b == nil || len(b.Bodies) != 1 || b.Bodies[0] == nil {
		return false, 0, fmt.Errorf("需要单一参照实体")
	}
	var lo, hi float64
	n := p.Normal()
	for _, v := range b.Bodies[0].Verts {
		x := v.Sub(p.Origin).Dot(n)
		lo, hi = math.Min(lo, x), math.Max(hi, x)
	}
	if lo < -1e-6 && (attached || hi <= 1e-6) {
		return true, -lo, nil
	}
	if !attached && lo >= -1e-6 && hi > 1e-6 {
		return false, hi, nil
	}
	return false, 0, fmt.Errorf("草图两侧均有材料或无法确定方向")
}

func (r swFeatureRecord) addExtrusion(f *cad.Feature, sk *cad.Sketch, prev, reference *cad.BuildResult, legacy bool) error {
	k := r.key
	f.Kind = cad.FeatExtrude
	switch {
	case k.Type == "Extrude-Thin" && prev == nil:
		return r.addThinRing(f, sk)
	case k.Type == "Boss-Extrude":
	case (k.Type == "" || k.Type == "Cut-Extrude") && k.Children != "" && prev != nil:
		f.Op, f.Merge = "cut", false
	default:
		return fmt.Errorf("拉伸类型无法确认")
	}
	attached := sk.SupportRef != nil && sk.SupportRef.Kind == "face"
	switch len(k.Dims) {
	case 2:
		a, err := k.value("D1", "", "")
		if err != nil {
			return err
		}
		b, err := k.value("D2", "", "")
		if err != nil {
			return err
		}
		if a != b {
			f.EndCondition, f.Depth, f.Depth2, f.Both = "twoDir", a, b, true
		} else {
			f.EndCondition, f.Depth, f.Midplane = "midplane", a+b, true
		}
	case 1:
		depth, err := k.value("D1", "", "")
		if err != nil {
			return err
		}
		if legacy && !swLegacyLength(r.data, depth, 43) {
			return fmt.Errorf("无法核对拉伸深度与原始长度参数")
		}
		f.EndCondition, f.Depth = "blind", depth
		solid := prev
		if solid == nil {
			solid = reference
		}
		f.Reverse, _, err = swOneSide(solid, sk.Plane, attached)
		if err != nil {
			return err
		}
		if prev != nil && f.Op == "boss" {
			f.Reverse = !f.Reverse
		}
	case 0:
		if f.Op == "cut" {
			reverse, span, err := swOneSide(prev, sk.Plane, attached)
			if err != nil {
				return err
			}
			f.Through, f.EndCondition, f.Depth, f.Reverse = true, "through", span, reverse
		} else {
			if len(r.data) < 8 {
				return fmt.Errorf("缺少拉伸终止条件")
			}
			face, err := swSupportFace(prev, sk.Plane, r.data)
			if err != nil {
				return err
			}
			d := face.Point.Sub(sk.Plane.Origin).Dot(sk.Plane.Normal())
			f.EndCondition, f.Depth, f.Reverse = "upToSurface", math.Abs(d), d < 0
			f.TargetFaces = []cad.FaceRef{face}
		}
	default:
		return fmt.Errorf("暂不支持带拔模或多参数的拉伸")
	}
	return nil
}

// The two displayed lengths alone do not identify the side of a thin wall.
// Check both 3D witness-point pairs in the feature against the source circle.
// D1 starts on the circle and runs along the normal. D5 starts on the same
// circle and runs radially in its plane. The full solid is compared separately.
func (r swFeatureRecord) addThinRing(f *cad.Feature, sk *cad.Sketch) error {
	bad := fmt.Errorf("无法核对单圆薄壁拉伸的深度、壁厚或偏移方向")
	b := r.data
	if len(b) < 63 || len(b) > 1<<20 || b.long(51) != 14000 || b.long(59) != 14000 || len(r.key.Dims) != 2 ||
		len(sk.Entities) != 1 || sk.Entities[0].Kind != cad.EntityCircle || sk.Entities[0].Construction || len(sk.Entities[0].Pts) != 1 {
		return bad
	}
	circle := sk.Entities[0]
	center, normal := sk.Plane.ToWorld(circle.Pts[0]), sk.Plane.Normal()
	length := func(name string, axial bool) (float64, bool) {
		mm, err := r.key.value(name, "", "")
		label := swString(name)
		i := bytes.Index(b, label)
		if err != nil || i < 63 || i+109 > len(b) || bytes.Contains(b[i+len(label):], label) {
			return 0, false
		}
		d := b[i:]
		if d.real(8) != 2 || d.long(16) != 0xffffffff || d.long(24) != 0xfffeff || !(math.Abs(d.real(30)*1000-mm) < 1e-8) {
			return 0, false
		}
		point := func(j int) cad.Vec3 { return cad.V3(d.real(j), d.real(j+8), d.real(j+16)).Scale(1000) }
		radial := point(61).Sub(center)
		if !(math.Abs(radial.Len()-circle.Radius) < 1e-7 && math.Abs(radial.Dot(normal)) < 1e-7) {
			return 0, false
		}
		axis := radial.Unit()
		if axial {
			axis = normal
		}
		delta := point(85).Sub(point(61))
		signed := math.Copysign(mm, delta.Dot(axis))
		return signed, delta.Dist(axis.Scale(signed)) < 1e-7
	}
	depth, ok := length("D1", true)
	wall, valid := length("D5", false)
	if !ok || !valid || circle.Radius+wall <= 1e-7 {
		return bad
	}
	f.EndCondition, f.Depth, f.Reverse = "blind", math.Abs(depth), depth < 0
	f.Thin, f.ThinThickness, f.ThinType = true, math.Abs(wall), "one"
	if wall < 0 {
		f.ThinType = "reverse"
	}
	return nil
}

func (r swFeatureRecord) addRevolve(f *cad.Feature, sk *cad.Sketch) error {
	angle, err := r.key.value("D1", "", "°")
	if err != nil || len(r.key.Dims) != 1 || angle > 360 {
		return fmt.Errorf("需要唯一的旋转角度，范围为大于 0° 至 360°")
	}
	for _, e := range sk.Entities {
		if e.Construction && (e.Kind == cad.EntityLine || e.Kind == cad.EntityCenterline) && len(e.Pts) == 2 {
			if f.AxisEntityID != "" {
				return fmt.Errorf("旋转轴不唯一")
			}
			f.AxisEntityID = e.ID
		}
	}
	if f.AxisEntityID == "" {
		return fmt.Errorf("缺少构造轴线")
	}
	f.Kind, f.Angle = cad.FeatRevolve, angle
	return nil
}

func (r swFeatureRecord) addRootFillet(f *cad.Feature, prev *cad.BuildResult) error {
	radius, err := r.key.value("D1", "R", "")
	if err != nil || len(r.key.Dims) != 1 || prev == nil {
		return fmt.Errorf("只支持固定半径的圆柱根部圆角")
	}
	f.Kind, f.Op, f.Radius, f.Merge = cad.FeatFillet, "cut", radius, false
	var wall cad.TopoID
	for _, e := range prev.BodyTess[0].EdgeGroups {
		if !e.CylinderRoot || e.Ambiguous {
			continue
		}
		for _, id := range e.FaceIDs {
			if prev.Bodies[0].Faces[id].Kind == cad.SurfaceCylinder {
				if wall != "" && id != wall {
					return fmt.Errorf("存在多个圆柱根部，无法确认圆角边")
				}
				wall = id
			}
		}
		f.Edges = append(f.Edges, cad.EdgeRef{TopoID: e.ID, A: e.Start, B: e.End})
	}
	if wall == "" || len(f.Edges) == 0 || len(f.Edges) > 2 {
		return fmt.Errorf("无法确定单个圆柱的根部边")
	}
	return nil
}
