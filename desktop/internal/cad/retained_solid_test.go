package cad

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestRetainedSolidWorksGeometry(t *testing.T) {
	b := makeSolidOSM1ImportedBody(t, "probe.SLDPRT", 4, 5, 6, []byte("stock-brep"))
	const packet = "analytic-topology-test"
	b.RetainSolidWorksGeometry(packet)
	if b.retained != nil {
		t.Fatal("accepted a STEP import")
	}
	b.Format, b.Parasolid = "sldprt", &ParasolidInfo{}
	b.RetainSolidWorksGeometry(packet)
	d := NewDocument()
	d.Imported = b
	cp, err := d.RebuildInput()
	if err != nil {
		t.Fatal(err)
	}
	build := cp.Rebuild()
	p, err := cp.ExactHistory(build)
	if err != nil || p.SolidWorksGeometry() != packet {
		t.Fatal("lost the pristine geometry during a rebuild", err)
	}
	if err = build.ActivateNative(cp, nil, func(*ExactPlan) (*ImportedBody, *ExactMetrics, error) {
		return b, nil, nil
	}); err != nil {
		t.Fatal(err)
	}
	if exported := build.ExportPlan(p); exported == p || exported.SolidWorksGeometry() != packet {
		t.Fatal("lost the pristine geometry in a fresh import checkpoint")
	}
	changed := *p
	changed.Steps = []ExactStep{{Kind: exactMirrorAll}}
	if changed.SolidWorksGeometry() != "" {
		t.Fatal("retained geometry after a model operation")
	}
	changed.Steps = nil
	changed.BRep = []byte("different-brep")
	if changed.SolidWorksGeometry() != "" {
		t.Fatal("retained geometry after replacing the base solid")
	}
	for _, item := range []any{b, p} {
		data, err := json.Marshal(item)
		if err != nil || bytes.Contains(data, []byte(packet)) {
			t.Fatal("private geometry leaked into serialized data", err)
		}
	}
	var untrusted ExactPlan
	if err := json.Unmarshal([]byte("{\"retained\":{\"packet\":\"untrusted\"}}"), &untrusted); err != nil || untrusted.retained != nil {
		t.Fatal("accepted a document-supplied geometry packet", err)
	}
}

func TestRetainedSolidWorksAssembly(t *testing.T) {
	b := makeSolidOSM1ImportedBody(t, "probe.SLDPRT", 4, 5, 6, []byte("stock-brep"))
	b.Format, b.Parasolid = "sldprt", &ParasolidInfo{Configuration: "0"}
	b.RetainSolidWorksGeometry("part-packet")
	a, err := NewImportedAssembly("assembly", []*ImportedBody{b}, []ImportedNode{{Name: "A", Part: 0, Pose: IdentityPose()}})
	if err != nil {
		t.Fatal(err)
	}
	check := func(want string) {
		t.Helper()
		plan, err := a.ExactAssembly(a.Rebuild(nil))
		if err != nil || len(plan.Parts) != 1 || plan.Parts[0].SolidWorksGeometry() != want {
			t.Fatal("wrong geometry for assembled component", err)
		}
	}
	check("part-packet")
	a.Components[0].Mirrored = true
	check("")
}
