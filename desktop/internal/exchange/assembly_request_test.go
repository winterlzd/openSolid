package exchange

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func sampleExactPart(brep []byte, steps ...cad.ExactStep) *cad.ExactPlan {
	return &cad.ExactPlan{BRep: brep, Steps: steps}
}

func sampleAssemblyPlan() *cad.ExactAssemblyPlan {
	var id0, id1 [16]byte
	for i := range id0 {
		id0[i] = byte(i + 1)
		id1[i] = byte(0x80 + i)
	}
	return &cad.ExactAssemblyPlan{
		Parts: []*cad.ExactPlan{
			sampleExactPart(
				[]byte("BREP-DATA-0"),
				cad.ExactStep{ID: id0, Kind: 12, Values: []float64{1.5, -2.25, 3.75}},
			),
			sampleExactPart(
				nil,
				cad.ExactStep{ID: id1, Kind: 7, Values: []float64{0.5}},
			),
		},
		Instances: []cad.ExactInstance{
			{
				ID:   "inst-0",
				Name: "支架-A",
				Part: 0,
				Pose: cad.Pose{
					Pos: cad.V3(10.5, -20.25, 30.125),
					Rot: cad.QuatFromAxisAngle(cad.V3(1, 2, -1), 0.75),
				},
			},
			{
				ID:   "inst-1/子件",
				Name: strings.Repeat("a", maxAssemblyStringBytes),
				Part: 1,
				Pose: cad.Pose{
					Pos: cad.V3(-0.0, 0, 100),
					Rot: cad.Quat{X: 0, Y: 0, Z: 0, W: -1},
				},
			},
			{
				ID:   "inst-2",
				Name: "支架-A", // duplicate display name is allowed when ID is unique
				Part: 0,
				Pose: cad.IdentityPose(),
			},
		},
	}
}

func TestWriteAssemblyRequestLayout(t *testing.T) {
	plan := sampleAssemblyPlan()

	var buf bytes.Buffer
	if err := writeAssemblyRequest(&buf, plan); err != nil {
		t.Fatalf("writeAssemblyRequest failed: %v", err)
	}

	r := bytes.NewReader(buf.Bytes())

	var magic [4]byte
	if _, err := io.ReadFull(r, magic[:]); err != nil {
		t.Fatalf("read magic: %v", err)
	}
	if string(magic[:]) != "OSA1" {
		t.Fatalf("magic = %q, want %q", string(magic[:]), "OSA1")
	}

	var partCount, instCount uint32
	if err := binary.Read(r, binary.LittleEndian, &partCount); err != nil {
		t.Fatalf("read partCount: %v", err)
	}
	if err := binary.Read(r, binary.LittleEndian, &instCount); err != nil {
		t.Fatalf("read instCount: %v", err)
	}
	if int(partCount) != len(plan.Parts) || int(instCount) != len(plan.Instances) {
		t.Fatalf("counts = (%d, %d), want (%d, %d)", partCount, instCount, len(plan.Parts), len(plan.Instances))
	}

	// Each part definition must match writeRequest verbatim with no length prefix.
	for i, part := range plan.Parts {
		var wantPart bytes.Buffer
		if err := writeRequest(&wantPart, part); err != nil {
			t.Fatalf("writeRequest part %d: %v", i, err)
		}
		gotPart := make([]byte, wantPart.Len())
		if _, err := io.ReadFull(r, gotPart); err != nil {
			t.Fatalf("read part %d: %v", i, err)
		}
		if !bytes.Equal(gotPart, wantPart.Bytes()) {
			t.Fatalf("part %d bytes mismatch:\ngot:  %x\nwant: %x", i, gotPart, wantPart.Bytes())
		}
	}

	readLenString := func(label string) string {
		t.Helper()
		var n uint32
		if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
			t.Fatalf("read %s len: %v", label, err)
		}
		raw := make([]byte, n)
		if _, err := io.ReadFull(r, raw); err != nil {
			t.Fatalf("read %s bytes: %v", label, err)
		}
		return string(raw)
	}

	for i, want := range plan.Instances {
		var partIdx uint32
		if err := binary.Read(r, binary.LittleEndian, &partIdx); err != nil {
			t.Fatalf("read instance %d part: %v", i, err)
		}
		if int(partIdx) != want.Part {
			t.Fatalf("instance %d part = %d, want %d", i, partIdx, want.Part)
		}
		if gotID := readLenString("ID"); gotID != want.ID {
			t.Fatalf("instance %d ID = %q, want %q", i, gotID, want.ID)
		}
		if gotName := readLenString("Name"); gotName != want.Name {
			t.Fatalf("instance %d Name = %q, want %q", i, gotName, want.Name)
		}
		var gotPose [7]float64
		if err := binary.Read(r, binary.LittleEndian, &gotPose); err != nil {
			t.Fatalf("read instance %d pose: %v", i, err)
		}
		wantPose := [7]float64{
			want.Pose.Pos.X, want.Pose.Pos.Y, want.Pose.Pos.Z,
			want.Pose.Rot.X, want.Pose.Rot.Y, want.Pose.Rot.Z, want.Pose.Rot.W,
		}
		for k := range wantPose {
			if math.Float64bits(gotPose[k]) != math.Float64bits(wantPose[k]) {
				t.Fatalf("instance %d pose[%d] = %v (%x), want %v (%x)",
					i, k, gotPose[k], math.Float64bits(gotPose[k]), wantPose[k], math.Float64bits(wantPose[k]))
			}
		}
	}

	if r.Len() != 0 {
		t.Fatalf("unexpected %d trailing bytes", r.Len())
	}
}

func TestWriteAssemblyRequestInvalid(t *testing.T) {
	base := func() *cad.ExactAssemblyPlan {
		return &cad.ExactAssemblyPlan{
			Parts: []*cad.ExactPlan{sampleExactPart([]byte("p0"))},
			Instances: []cad.ExactInstance{
				{ID: "c0", Name: "Part 0", Part: 0, Pose: cad.IdentityPose()},
			},
		}
	}

	manyParts := func(n int) *cad.ExactAssemblyPlan {
		parts := make([]*cad.ExactPlan, n)
		insts := make([]cad.ExactInstance, n)
		p := sampleExactPart([]byte("x"))
		for i := range n {
			parts[i] = p
			insts[i] = cad.ExactInstance{
				ID:   fmt.Sprintf("id-%d", i),
				Name: "n",
				Part: i,
				Pose: cad.IdentityPose(),
			}
		}
		return &cad.ExactAssemblyPlan{Parts: parts, Instances: insts}
	}

	manyInstances := func(n int) *cad.ExactAssemblyPlan {
		insts := make([]cad.ExactInstance, n)
		for i := range n {
			insts[i] = cad.ExactInstance{
				ID:   fmt.Sprintf("id-%d", i),
				Name: "n",
				Part: 0,
				Pose: cad.IdentityPose(),
			}
		}
		return &cad.ExactAssemblyPlan{
			Parts:     []*cad.ExactPlan{sampleExactPart([]byte("x"))},
			Instances: insts,
		}
	}

	cases := []struct {
		name      string
		nilWriter bool
		plan      func() *cad.ExactAssemblyPlan
	}{
		{name: "nil_writer", nilWriter: true, plan: base},
		{name: "nil_plan", plan: func() *cad.ExactAssemblyPlan { return nil }},
		{name: "zero_parts", plan: func() *cad.ExactAssemblyPlan {
			return &cad.ExactAssemblyPlan{Instances: []cad.ExactInstance{{ID: "a", Name: "b", Part: 0, Pose: cad.IdentityPose()}}}
		}},
		{name: "too_many_parts", plan: func() *cad.ExactAssemblyPlan { return manyParts(maxAssemblyParts + 1) }},
		{name: "fewer_instances_than_parts", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts = append(p.Parts, sampleExactPart([]byte("p1")))
			return p
		}},
		{name: "too_many_instances", plan: func() *cad.ExactAssemblyPlan { return manyInstances(maxAssemblyInstances + 1) }},
		{name: "nil_part_definition", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts[0] = nil
			return p
		}},
		{name: "part_too_many_steps", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts[0] = &cad.ExactPlan{Steps: make([]cad.ExactStep, 2049)}
			return p
		}},
		{name: "part_brep_too_large", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts[0] = &cad.ExactPlan{BRep: make([]byte, (128<<20)+1)}
			return p
		}},
		{name: "part_too_many_step_values", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts[0] = &cad.ExactPlan{Steps: []cad.ExactStep{{Values: make([]float64, (1<<20)+1)}}}
			return p
		}},
		{name: "part_index_negative", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Part = -1
			return p
		}},
		{name: "part_index_out_of_range", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Part = 1
			return p
		}},
		{name: "unreferenced_part", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Parts = append(p.Parts, sampleExactPart([]byte("unused")))
			p.Instances = append(p.Instances, cad.ExactInstance{ID: "c1", Name: "Part 0 copy", Part: 0, Pose: cad.IdentityPose()})
			return p
		}},
		{name: "empty_id", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].ID = ""
			return p
		}},
		{name: "empty_name", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = ""
			return p
		}},
		{name: "id_too_long_ascii", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].ID = strings.Repeat("x", maxAssemblyStringBytes+1)
			return p
		}},
		{name: "name_too_long_utf8_bytes", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = strings.Repeat("件", maxAssemblyStringBytes/3+1) // 4098 bytes
			return p
		}},
		{name: "invalid_utf8_id", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].ID = string([]byte{0xff, 0xfe})
			return p
		}},
		{name: "invalid_utf8_name", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = "ok" + string([]byte{0xc3, 0x28})
			return p
		}},
		{name: "control_nul_in_id", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].ID = "a\x00b"
			return p
		}},
		{name: "control_newline_in_name", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = "line1\nline2"
			return p
		}},
		{name: "control_tab_in_id", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].ID = "a\tb"
			return p
		}},
		{name: "control_del_in_name", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = "part\x7f"
			return p
		}},
		{name: "control_c1_in_name", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Name = "part\u0085"
			return p
		}},
		{name: "duplicate_id", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances = append(p.Instances, cad.ExactInstance{ID: "c0", Name: "Other", Part: 0, Pose: cad.IdentityPose()})
			return p
		}},
		{name: "nan_translation", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Pos.X = math.NaN()
			return p
		}},
		{name: "pos_inf_translation", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Pos.Y = math.Inf(1)
			return p
		}},
		{name: "neg_inf_translation", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Pos.Z = math.Inf(-1)
			return p
		}},
		{name: "nan_quat", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot.W = math.NaN()
			return p
		}},
		{name: "inf_quat", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot.X = math.Inf(1)
			return p
		}},
		{name: "zero_quat", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot = cad.Quat{}
			return p
		}},
		{name: "non_unit_quat_scaled", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot = cad.Quat{W: 2}
			return p
		}},
		{name: "non_unit_quat_slight", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot = cad.Quat{W: 1.001}
			return p
		}},
		{name: "overflow_norm_quat", plan: func() *cad.ExactAssemblyPlan {
			p := base()
			p.Instances[0].Pose.Rot = cad.Quat{X: 1e200}
			return p
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			var w io.Writer = &buf
			if tc.nilWriter {
				w = nil
			}
			err := writeAssemblyRequest(w, tc.plan())
			if err == nil {
				t.Fatalf("expected error for %s, got nil", tc.name)
			}
			if buf.Len() != 0 {
				t.Fatalf("expected 0 bytes written on validation error, got %d", buf.Len())
			}
		})
	}
}

type countWriter struct {
	n int64
}

func (cw *countWriter) Write(p []byte) (int, error) {
	cw.n += int64(len(p))
	return len(p), nil
}

func TestWriteAssemblyRequestFileLimit(t *testing.T) {
	// Share one 112 MiB backing slice across two parts so two parts sum to ~224 MiB.
	const half = fileLimit / 2
	shared := make([]byte, half)
	// Overhead: 12 (OSA1 header) + 2*12 (two OSG1 headers) + 2*(68+2+2) (two instances with 2-byte ID & Name) = 180.
	const overhead = 12 + 2*12 + 2*(68+2+2)

	makePlan := func(extra int) *cad.ExactAssemblyPlan {
		return &cad.ExactAssemblyPlan{
			Parts: []*cad.ExactPlan{
				{BRep: shared[:half-overhead+extra]},
				{BRep: shared[:half]},
			},
			Instances: []cad.ExactInstance{
				{ID: "p0", Name: "n0", Part: 0, Pose: cad.IdentityPose()},
				{ID: "p1", Name: "n1", Part: 1, Pose: cad.IdentityPose()},
			},
		}
	}

	t.Run("exact_fileLimit", func(t *testing.T) {
		var cw countWriter
		if err := writeAssemblyRequest(&cw, makePlan(0)); err != nil {
			t.Fatalf("expected success at exact fileLimit, got: %v", err)
		}
		if cw.n != fileLimit {
			t.Fatalf("wrote %d bytes, want %d", cw.n, fileLimit)
		}
	})

	t.Run("exceeds_fileLimit", func(t *testing.T) {
		var cw countWriter
		if err := writeAssemblyRequest(&cw, makePlan(1)); err == nil {
			t.Fatalf("expected error when total size exceeds fileLimit")
		}
		if cw.n != 0 {
			t.Fatalf("expected 0 bytes written when exceeding fileLimit, got %d", cw.n)
		}
	})
}

type failAfterWriter struct {
	limit   int
	written int
	err     error
}

func (fw *failAfterWriter) Write(p []byte) (int, error) {
	if fw.written >= fw.limit {
		return 0, fw.err
	}
	avail := fw.limit - fw.written
	if len(p) <= avail {
		fw.written += len(p)
		return len(p), nil
	}
	fw.written += avail
	return avail, fw.err
}

func TestWriteAssemblyRequestIOError(t *testing.T) {
	plan := sampleAssemblyPlan()
	var full bytes.Buffer
	if err := writeAssemblyRequest(&full, plan); err != nil {
		t.Fatalf("baseline write failed: %v", err)
	}
	total := full.Len()
	errBoom := errors.New("disk full")

	offsets := []struct {
		name  string
		limit int
	}{
		{"header_start", 0},
		{"header_mid", 6},
		{"part0_osg1", 12},
		{"part0_body", 28},
		{"instance_section", total - 60},
		{"last_byte", total - 1},
	}

	for _, tc := range offsets {
		t.Run(tc.name, func(t *testing.T) {
			fw := &failAfterWriter{limit: tc.limit, err: errBoom}
			err := writeAssemblyRequest(fw, plan)
			if !errors.Is(err, errBoom) {
				t.Fatalf("limit=%d: got err=%v, want errors.Is(_, errBoom)", tc.limit, err)
			}
		})
	}
}

func TestAssemblyRequestTree(t *testing.T) {
	p := sampleAssemblyPlan()
	p.PartNames = []string{"支架", "销轴"}
	p.Groups = []cad.ExactGroup{{Name: "总装配", Pose: cad.IdentityPose()}, {Name: "水平轴", Pose: cad.IdentityPose()}}
	p.Instances[1].Group = 1
	var buf bytes.Buffer
	if err := writeAssemblyRequest(&buf, p); err != nil || !bytes.Contains(buf.Bytes(), []byte("XDE1")) {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*cad.ExactAssemblyPlan){
		"root moved":       func(x *cad.ExactAssemblyPlan) { x.Groups[0].Pose.Pos.X = 10 },
		"not a group":      func(x *cad.ExactAssemblyPlan) { x.Instances[0].Group = 2 },
		"empty":            func(x *cad.ExactAssemblyPlan) { x.Instances[1].Group = 0 },
		"cycle":            func(x *cad.ExactAssemblyPlan) { x.Groups[1].Parent = 1 },
		"missing label":    func(x *cad.ExactAssemblyPlan) { x.PartNames = x.PartNames[:1] },
		"oversized":        func(x *cad.ExactAssemblyPlan) { x.Groups[1].Name = strings.Repeat("件", 1500) },
		"invalid rotation": func(x *cad.ExactAssemblyPlan) { x.Groups[1].Pose.Rot.W = math.NaN() },
	} {
		t.Run(name, func(t *testing.T) {
			trial := *p
			trial.Groups = append([]cad.ExactGroup{}, p.Groups...)
			trial.Instances = append([]cad.ExactInstance{}, p.Instances...)
			change(&trial)
			buf.Reset()
			if err := writeAssemblyRequest(&buf, &trial); err == nil || buf.Len() != 0 {
				t.Fatal("partial invalid request")
			}
		})
	}
}
