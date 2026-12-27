package exchange

import (
	"context"
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// The display writer groups triangle strips by source face. The primitive
// mesh builders interleave them when producing a ring.
func groupedDisplay(t *testing.T, m *cad.Mesh) *cad.ImportedBody {
	t.Helper()
	grouped := &cad.Mesh{Verts: m.Verts}
	seen := map[cad.TopoID]bool{}
	for _, id := range m.FaceIDs {
		if seen[id] {
			continue
		}
		seen[id] = true
		for i, face := range m.FaceIDs {
			if face == id {
				grouped.Tris = append(grouped.Tris, m.Tris[i])
				grouped.FaceIDs = append(grouped.FaceIDs, id)
			}
		}
	}
	b, err := cad.NewImportedMesh("sample", grouped)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestInferredObliqueAndCoarseSolids(t *testing.T) {
	requireOCCT(t)
	base, axis := cad.V3(7.5, 8, -9), cad.V3(1, 2, 3).Unit()
	block := cad.BoxMesh(cad.Vec3{}, cad.V3(12, 18, 4))
	plane := cad.AxisAlignedPlane(base, axis)
	for i, v := range block.Verts {
		block.Verts[i] = plane.ToWorld(cad.V2(v.X, v.Y)).Add(axis.Scale(v.Z))
	}
	for _, tc := range []struct {
		name string
		mesh *cad.Mesh
		vol  float64
	}{
		{"inclined prism", block, 12 * 18 * 4},
		{"offset cylinder", cad.CylinderMesh(base, axis, 4, 17, 24), math.Pi * 16 * 17},
		{"inclined frustum", cad.ConeMesh(base, axis, 4, 2, 17, 48), math.Pi * 28 * 17 / 3},
		{"pointed cone", cad.ConeMesh(base, axis, 4, 0, 17, 48), math.Pi * 16 * 17 / 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			b := groupedDisplay(t, tc.mesh)
			d := validatedFeatures(context.Background(), b)
			if d == nil || len(d.Features) != 1 {
				t.Fatal("no verified analytic feature")
			}
			plan, err := d.ExactHistory(d.Rebuild())
			if err != nil {
				t.Fatal(err)
			}
			r, err := Evaluate(plan, "", nil)
			if err != nil {
				t.Fatal(err)
			}
			assertRelNear(t, "volume", r.Model.Volume, tc.vol, 1e-5)
		})
	}
	m := cad.CylinderMesh(cad.Vec3{}, cad.V3(0, 0, 1), 3, 7, 24)
	d, ref := groupedDisplay(t, m).InferFeatures()
	step := 2 * math.Pi / 24
	ratio := math.Sin(step) / step
	if d == nil || !regularSectorVolume(d, ref, ratio) || regularSectorVolume(d, ref, ratio-.0001) {
		t.Fatal("missing or loose volume correction")
	}
	for i, v := range ref.Verts {
		if math.Hypot(v.X, v.Y) > 1 {
			ref.Verts[i] = v.Add(cad.V3(-v.Y, v.X, 0).Scale(.001))
			break
		}
	}
	if regularSectorVolume(d, ref, ratio) {
		t.Fatal("irregular angular sample accepted")
	}
}

func TestInferTiltedPlateWithArcAndHole(t *testing.T) {
	requireOCCT(t)
	// An asymmetric bracket with a semicircular end and an off-centre hole.
	// Its placement and feature order are independent of any assembly file.
	plane := cad.AxisAlignedPlane(cad.V3(12, -5, 9), cad.V3(-2, 3, 5).Unit())
	a, b, c, d := cad.V2(0, -6), cad.V2(19, -6), cad.V2(19, 6), cad.V2(0, 6)
	s := &cad.Sketch{ID: "s", Plane: plane, Entities: []*cad.Entity{
		{ID: "bottom", Kind: cad.EntityLine, Pts: []cad.Vec2{a, b}},
		{ID: "end", Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(19, 0), b, c}},
		{ID: "top", Kind: cad.EntityLine, Pts: []cad.Vec2{c, d}},
		{ID: "back", Kind: cad.EntityLine, Pts: []cad.Vec2{d, a}},
		{ID: "hole", Kind: cad.EntityCircle, Pts: []cad.Vec2{cad.V2(7, -1)}, Radius: 2},
	}}
	m, err := cad.ExtrudeSketchTagged(s, cad.ExtrudeOptions{Depth: 3.75}, "bracket")
	if err != nil {
		t.Fatal(err)
	}
	// Saved display vertices have single precision in metres.
	mm := func(x float64) float64 { return float64(float32(x/1000)) * 1000 }
	for i, p := range m.Verts {
		m.Verts[i] = cad.V3(mm(p.X), mm(p.Y), mm(p.Z))
	}
	model := validatedFeatures(context.Background(), groupedDisplay(t, m))
	if model == nil || len(model.Features) != 2 || model.Features[0].Op != "boss" || model.Features[1].Op != "cut" {
		t.Fatal("missing independent plate and hole features")
	}
	cut := model.Sketches[1].Entities
	if len(cut) != 1 || cut[0].Kind != cad.EntityCircle || math.Abs(cut[0].Radius-2) > 1e-5 {
		t.Fatal("hole did not retain its analytic radius")
	}
	plan, err := model.ExactHistory(model.Rebuild())
	if err != nil {
		t.Fatal(err)
	}
	report, err := Evaluate(plan, "", nil)
	if err != nil {
		t.Fatal(err)
	}
	assertRelNear(t, "volume", report.Model.Volume, 3.75*(19*12+math.Pi*(18-4)), 1e-5)
}

func TestInferredProfileSweep(t *testing.T) {
	requireOCCT(t)
	// Sweep a rectangle around a single elbow. Both the cross section and
	// the number of bends differ from a rounded strap with a return bend.
	d := cad.NewDocument()
	profile := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneYZ()}
	pts := []cad.Vec2{cad.V2(-1, -2), cad.V2(1, -2), cad.V2(1, 2), cad.V2(-1, 2)}
	for i, p := range pts {
		profile.Entities = append(profile.Entities, &cad.Entity{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{p, pts[(i+1)%len(pts)]}})
	}
	path := &cad.Sketch{ID: d.NewID("s"), Plane: cad.PlaneXY(), Entities: []*cad.Entity{
		{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{{}, cad.V2(10, 0)}},
		{ID: d.NewID("e"), Kind: cad.EntityArc, Pts: []cad.Vec2{cad.V2(10, 8), cad.V2(10, 0), cad.V2(18, 8)}},
		{ID: d.NewID("e"), Kind: cad.EntityLine, Pts: []cad.Vec2{cad.V2(18, 8), cad.V2(18, 22)}},
	}}
	d.Sketches = []*cad.Sketch{profile, path}
	d.Features = []*cad.Feature{{ID: d.NewID("f"), Kind: cad.FeatSweep, SketchID: profile.ID, PathSketchID: path.ID, Op: "boss", Merge: true}}
	build := d.Rebuild()
	if err := d.CheckModel(build); err != nil {
		t.Fatal(err)
	}
	m := build.Bodies[0].Translate(cad.V3(3, -5, 14))
	inferred := validatedFeatures(context.Background(), groupedDisplay(t, m))
	if inferred == nil || len(inferred.Features) != 1 || inferred.Features[0].Kind != cad.FeatSweep || len(inferred.Sketches) != 2 {
		t.Fatal("elbow was not verified as a sweep")
	}
	for i, p := range m.Verts {
		if p.Y > 16 {
			m.Verts[i].Z += (p.Z - 14) * .001
		}
	}
	if validatedFeatures(context.Background(), groupedDisplay(t, m)) != nil {
		t.Fatal("accepted a changed end profile")
	}
}

func TestSWBodyPartitionRequiresUniqueWholeOccurrence(t *testing.T) {
	if !CanReadSolidWorksLocally() {
		t.Skip("requires local SOLIDWORKS reader")
	}
	path := filepath.Join("..", "..", "node_modules", "sldprt", "samples", "sw2022", "C00_cube_10mm.SLDPRT")
	f, streams, err := openSWFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw := streams.read("Contents/Config-0-Partition", partLimit)
	if len(raw) < 36 {
		t.Fatal("missing cube partition")
	}
	part, err := ImportSolidWorks(path, "skip")
	if err != nil {
		t.Fatal(err)
	}
	mesh := part.Rebuild().Bodies[0]
	const identity = "1 0 0 0 0 1 0 0 0 0 1 0 0 0 0 1"
	pose := cad.IdentityPose()
	root := &swAssemblyModel{ID: "1", FileID: "1", Affected: "2", Users: []swUserComponent{{Reference: "a-1@main", Value: "[39]", Transform: identity}, {Reference: "a-2@main", Value: "[41]", Transform: identity}}}
	model := &swAssemblyModel{FileID: "2", Name: "item"}
	scene := &swScene{tree: &swAssemblyTree{Configs: []SolidWorksAssemblyConfig{{ID: "0", Model: "1"}}, files: map[string]*swSourceFile{"1": {Kind: "ASSEMBLY"}}, models: map[string]*swAssemblyModel{"1": root}}, streams: swContainer{"Attachments/Config-0_caBodyPartition_opaque": func(int) swRecord { return raw }}}
	first := &SolidWorksOccurrence{displayPath: "a-1@main", displayModel: model, World: &pose, Issue: "unavailable"}
	second := &SolidWorksOccurrence{displayPath: "a-2@main", displayModel: model, World: &pose, Issue: "unavailable"}
	s := &swImport{ctx: context.Background(), report: &SolidWorksAssemblyReport{HasAssemblyFeatures: true, ConfigurationID: "0", Instances: []*SolidWorksOccurrence{first, second}}}
	match := func(a, b *cad.Mesh) bool {
		return s.matchBodyPartitions(scene, map[*SolidWorksOccurrence]*cad.Mesh{first: a, second: b})[first] != nil
	}
	if !match(mesh, nil) || match(mesh, mesh) {
		t.Fatal("expected exactly one compatible occurrence")
	}
	const bound = "Config-0_caBodyPartition_00000000513DD880"
	scene.streams = swContainer{"Attachments/" + bound: func(int) swRecord { return raw }}
	root.Users[1].Streams = "[" + bound + "]"
	if match(mesh, nil) {
		t.Fatal("borrowed the other occurrence's named partition")
	}
	root.Users[0].Streams = "[" + bound + "]"
	if match(mesh, nil) {
		t.Fatal("accepted duplicate stream bindings")
	}
	root.Users[1].Streams = ""
	if !match(mesh, mesh) {
		t.Fatal("an explicit binding did not disambiguate the two occurrences")
	}
	// A separate fleck near the surface can pass the global area, volume
	// and distance thresholds. Never drop it to force a one-body match.
	compound := mesh.Clone()
	lo, hi := mesh.Bounds()
	p := lo.Add(hi).Scale(.5)
	p.Z = hi.Z + .001
	compound.Append(cad.BoxMesh(p, p.Add(cad.V3(.003, .003, .003))))
	if match(compound, nil) {
		t.Fatal("one body replaced a multi-body part")
	}
	pose.Pos.X = 2
	if match(mesh, nil) {
		t.Fatal("ignored placement mismatch")
	}
	pose.Pos.X = 0
	root.Affected = "3"
	if match(mesh, nil) {
		t.Fatal("unrelated model matched")
	}
}

func TestSWNamedCutUsesOnlyItsOwnOccurrence(t *testing.T) {
	if !CanReadSolidWorksLocally() {
		t.Skip("requires local SOLIDWORKS reader")
	}
	path := filepath.Join("..", "..", "node_modules", "sldprt", "samples", "sw2022", "C00_cube_10mm.SLDPRT")
	f, streams, err := openSWFile(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	raw := streams.read("Contents/Config-0-Partition", partLimit)
	cube, err := ImportSolidWorks(path, "skip")
	if err != nil {
		t.Fatal(err)
	}
	lo, hi := cube.Rebuild().Bodies[0].Bounds()
	stock := func(dx float64) *cad.ImportedBody {
		t.Helper()
		d := cad.NewDocument()
		p := cad.PlaneXY()
		p.Origin.Z = lo.Z
		sk := addRectSketch(d, "Stock", p, lo.X+dx, lo.Y, hi.X+dx, hi.Y)
		d.Features = append(d.Features, &cad.Feature{ID: d.NewID("f"), Kind: cad.FeatExtrude, SketchID: sk.ID, Op: "boss", Depth: hi.Z - lo.Z + 2})
		plan, err := d.ExactHistory(d.Rebuild())
		if err != nil {
			t.Fatal(err)
		}
		body, err := RebuildPart(plan)
		if err != nil {
			t.Fatal(err)
		}
		body.Name = "Stock"
		body.Parasolid = &cad.ParasolidInfo{Material: "Al", MaterialDensity: 2700}
		return body
	}
	const stream = "Config-0_caBodyPartition_00000000513DD880"
	user := swUserComponent{Reference: "a-1@main", Value: "[39][][( -1,-1,-1 )][]", Streams: "[" + stream + "]", Transform: swTransform(cad.IdentityPose())}
	scene := &swScene{streams: swContainer{"Attachments/" + stream: func(int) swRecord { return raw }}}
	var cache ImportCache
	run := func(body *cad.ImportedBody, users []swUserComponent, cut bool) {
		t.Helper()
		pose := cad.IdentityPose()
		model := &swAssemblyModel{FileID: "2"}
		first := &SolidWorksOccurrence{Kind: "part", displayPath: "a-1@main", displayModel: model, World: &pose, Status: "loaded"}
		second := &SolidWorksOccurrence{Kind: "part", displayPath: "a-2@main", displayModel: model, World: &pose, Status: "loaded"}
		nodes := []cad.ImportedNode{{SolidWorks: &first.Source}, {SolidWorks: &second.Source}}
		s := &swImport{cache: &cache, ctx: t.Context(), report: &SolidWorksAssemblyReport{HasAssemblyFeatures: true, ConfigurationID: "0", Instances: []*SolidWorksOccurrence{first, second}},
			parts: []*cad.ImportedBody{body}}
		if err := s.restoreAssemblyCuts(scene, &swAssemblyModel{Affected: "2", Users: users}, nodes); err != nil {
			t.Fatal(err)
		}
		if nodes[1].Part != 0 || second.Source.BodyPartition || first.Source.BodyPartition != cut || s.report.RecoveredInstances() != 0 ||
			(nodes[0].Part != 0) != cut || (s.report.MachinedInstances == 1) != cut {
			t.Fatalf("wrong occurrence %v %v %+v", nodes[0].Part, nodes[1].Part, s.report)
		}
		if !cut && s.report.UnverifiedCuts == 0 {
			t.Fatal("unconfirmed attachment not reported")
		}
		if cut && (s.parts[1].Parasolid.Material != "Al" || s.parts[1].Parasolid.MaterialDensity != 2700 || s.report.UnverifiedCuts != 0) {
			t.Fatal("lost metadata")
		}
	}
	original := stock(0)
	run(original, []swUserComponent{user}, true)
	run(stock(1), []swUserComponent{user}, false) // lower volume but outside the source
	run(original, []swUserComponent{user, user}, false)
	moved := user
	moved.Transform = "1 0 0 0 0 1 0 0 0 0 1 0 0.5 0 0 1"
	run(original, []swUserComponent{moved}, false)
	if user.cutKey("1") != "" {
		t.Fatal("configuration mismatch")
	}
	other := user
	other.Reference = "a-2@main"
	other.Streams += "[Config-0_caBodyPartition_00000000513DD881]"
	run(original, []swUserComponent{user, other}, false)
	missing := user
	user.Streams += user.Streams
	run(original, []swUserComponent{user}, false)
	delete(scene.streams, "Attachments/"+stream)
	run(original, []swUserComponent{missing}, false)
}
