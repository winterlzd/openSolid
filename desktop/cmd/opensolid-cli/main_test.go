package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func testdataPath(rel string) string {
	return filepath.Join("..", "..", "testdata", rel)
}

func runCLI(args ...string) (int, string, string) {
	var out, errBuf bytes.Buffer
	code := run(args, &out, &errBuf)
	return code, out.String(), errBuf.String()
}

func requireOCCTWorker(t *testing.T) {
	t.Helper()
	if !exchange.Available() {
		t.Skip("OPEN_SOLID_OCCT_WORKER not available; skipping OCCT exact worker subtest")
	}
}

func TestCLISolidWorksExport(t *testing.T) {
	for _, tc := range []struct {
		src, ext string
		volume   float64
	}{
		{"r2/countersunk-plate.osd", "sldprt", 86627.5414196},
		{"advanced/loft.osd", "sldprt", 4696.23901815},
		{"advanced/normal-wall.osd", "sldprt", 334.30796225},
		{"r2/return-tube.osd", "sldprt", 18258.55207913},
		{"mechanical/drive-train.osa", "sldasm", 0},
		{"r6/inspection-plate.osdrw", "slddrw", 0},
	} {
		t.Run(tc.ext+"/"+filepath.Base(tc.src), func(t *testing.T) {
			if tc.ext != "slddrw" {
				requireOCCTWorker(t)
			}
			dir := t.TempDir()
			path := filepath.Join(dir, "测试."+strings.ToUpper(tc.ext))
			if code, out, msg := runCLI("export", testdataPath(tc.src), "--format", tc.ext, "--out", path, "--json"); code != 0 || !json.Valid([]byte(out)) {
				t.Fatalf("export %d %s %s", code, out, msg)
			}
			reopened := path + filepath.Ext(tc.src)
			if _, err := os.Stat(reopened); !os.IsNotExist(err) {
				t.Fatal("unexpected companion", err)
			}
			if code, out, msg := runCLI("solidworks", path, "--out", reopened); code != 0 || !json.Valid([]byte(out)) {
				t.Fatalf("reopen %d %s %s", code, out, msg)
			}
			d, err := loadDocument(reopened)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.ext {
			case "sldprt":
				if d.part.Imported == nil {
					t.Fatal("missing solid")
				}
				m, _, err := d.part.Imported.ExchangeData()
				if err != nil || m.Solids != 1 || math.Abs(m.Volume-tc.volume) > 1e-5 {
					t.Fatal("changed solid", m, err)
				}
			case "sldasm":
				if len(d.assembly.Components) != 5 {
					t.Fatal("lost instances")
				}
			case "slddrw":
				bg := d.drawing.ActiveSheet().Background
				if bg == nil || bg.SourceWidthMM != 420 || bg.SourceHeightMM != 297 || bg.PNG == "" {
					t.Fatal("missing A3 sheet")
				}
			}
		})
	}
}

func TestCLISolidWorksExportPaths(t *testing.T) {
	part, drw := testdataPath("r2/countersunk-plate.osd"), testdataPath("r6/inspection-plate.osdrw")
	dir := t.TempDir()
	for _, args := range [][]string{
		{"export", part, "--format", "step-exact", "--out", "other.sldasm"},
		{"export", part, "--format", "sldprt", "--out", "other.osd"},
		{"export", part, "--format", "sldasm", "--out", "other.sldasm"},
		{"drawing", drw, "--export", "slddrw", "--out", "other.pdf"},
		{"drawing", drw, "--export", "pdf", "--out", "other.SLDDRW"},
		{"drawing", drw, "--export", "slddrw", "--sheet", "sh1", "--out", "other.slddrw"},
	} {
		path := filepath.Join(dir, args[len(args)-1])
		args[len(args)-1] = path
		if err := os.WriteFile(path, []byte("previous"), 0600); err != nil {
			t.Fatal(err)
		}
		if code, _, msg := runCLI(args...); code == 0 || msg == "" {
			t.Fatal("accepted invalid export", args)
		}
		if b, err := os.ReadFile(path); err != nil || string(b) != "previous" {
			t.Fatal("destination changed", args, err)
		}
	}
}

func TestCLISiblingLinksStayWithTheirSource(t *testing.T) {
	drawing, assembly := t.TempDir(), t.TempDir()
	r := newDiskPartResolver(filepath.Join(drawing, "sheet.osdrw"))
	if p := r.resolveFilePath("./missing.osd"); p != filepath.Join(drawing, "missing.osd") {
		t.Fatalf("missing sibling resolved outside drawing folder: %s", p)
	}
	for dir, title := range map[string]string{drawing: "unrelated", assembly: "source"} {
		part := cad.NewDocument()
		part.Title = title
		data, err := part.Marshal()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "part.osd"), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	a := cad.NewAssemblyDoc("source")
	a.Components = []*cad.AssemblyComponent{{ID: "c1", SourcePath: "./part.osd", Fixed: true}}
	raw, err := a.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(assembly, "source.osa")
	if err := os.WriteFile(p, raw, 0600); err != nil {
		t.Fatal(err)
	}
	_, build, err := r.ResolveAssembly("", p)
	if err != nil {
		t.Fatal(err)
	}
	if len(build.Components) != 1 || build.Components[0].PartDoc == nil || build.Components[0].PartDoc.Title != "source" {
		t.Fatalf("resolved wrong part for external assembly: %+v", build.Components)
	}
	if r.resolveFilePath("./part.osd") != filepath.Join(drawing, "part.osd") {
		t.Fatal("assembly changed drawing resolver")
	}
}

func TestCLISolidWorksMateOptions(t *testing.T) {
	out := filepath.Join(t.TempDir(), "test.osa")
	for _, args := range [][]string{
		{"assembly.sldasm", "--recover-mates"},
		{"assembly.sldasm", "--recover-mates", "--partial", "--out", out},
		{"assembly.sldasm", "--recover-mates", "--sketch-mode", "auto", "--out", out},
		{"part.sldprt", "--recover-mates", "--out", out + ".osd"},
		{"sheet.slddrw", "--recover-mates", "--out", out + ".osdrw"},
	} {
		if code, _, stderr := runCLI(append([]string{"solidworks"}, args...)...); code != 2 || !strings.Contains(stderr, "unsupported") {
			t.Fatalf("%v: %d %s", args, code, stderr)
		}
	}
	if code, _, stderr := runCLI("solidworks", "missing.sldasm", "--recover-mates", "--out", out); code != 1 {
		t.Fatalf("expected import error, got %d %s", code, stderr)
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Fatal("failed recovery created a document", err)
	}
}

func TestCLICommands(t *testing.T) {
	code, out, errOut := runCLI("commands")
	if code != 0 {
		t.Fatalf("commands exited %d: %s", code, errOut)
	}
	var payload struct {
		Count    int              `json:"count"`
		Commands []map[string]any `json:"commands"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("invalid JSON from commands: %v\n%s", err, out)
	}
	if payload.Count < 25 || len(payload.Commands) != payload.Count {
		t.Fatalf("unexpected command count: count=%d len=%d", payload.Count, len(payload.Commands))
	}

	// Category filter.
	code, out, errOut = runCLI("commands", "--category", "sketch")
	if code != 0 {
		t.Fatalf("commands --category sketch exited %d: %s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("invalid filtered JSON: %v", err)
	}
	if payload.Count == 0 {
		t.Fatal("expected sketch commands")
	}
	for _, cmd := range payload.Commands {
		if cmd["category"] != "sketch" {
			t.Fatalf("expected category sketch, got %v", cmd["category"])
		}
	}
}

func TestCLIBuildConfigAndParameters(t *testing.T) {
	tmp := t.TempDir()
	src := testdataPath("r3/plate-family.osd")

	// 1. Build with --config 加厚板 (depth = 2*12 = 24mm, hole dia = 24mm)
	outCfg := filepath.Join(tmp, "thick.osd")
	code, out, errOut := runCLI("build", src, "--config", "加厚板", "--out", outCfg, "--json")
	if code != 0 {
		t.Fatalf("build --config failed (%d): %s", code, errOut)
	}
	var buildRes struct {
		ActiveID  string  `json:"activeId"`
		BodyCount int     `json:"bodyCount"`
		Volume    float64 `json:"volume"`
	}
	if err := json.Unmarshal([]byte(out), &buildRes); err != nil {
		t.Fatalf("decode build json: %v\n%s", err, out)
	}
	if buildRes.ActiveID != "cfg18" || buildRes.BodyCount != 1 {
		t.Fatalf("unexpected build result: %+v", buildRes)
	}

	// 2. Build with --set variable overrides (thickness=20mm, hole dia=10mm)
	outSet := filepath.Join(tmp, "custom.osd")
	code, out, errOut = runCLI("build", src, "--set", "厚度=20mm", "--set", "孔径=10mm", "--out", outSet, "--json")
	if code != 0 {
		t.Fatalf("build --set failed (%d): %s", code, errOut)
	}
	if err := json.Unmarshal([]byte(out), &buildRes); err != nil {
		t.Fatalf("decode build --set json: %v", err)
	}
	if buildRes.Volume <= 80000 {
		t.Fatalf("expected thicker plate volume > 80000, got %v", buildRes.Volume)
	}

	// Reload saved file and confirm persisted parameters & geometry.
	raw, err := os.ReadFile(outSet)
	if err != nil {
		t.Fatalf("read saved file: %v", err)
	}
	reloaded, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatalf("unmarshal saved file: %v", err)
	}
	if b := reloaded.Rebuild(); len(b.Bodies) != 1 {
		t.Fatalf("reloaded rebuild bodies=%d", len(b.Bodies))
	}

	// 3. In-place build without --out on a copied fixture without initial DesignTable.
	copyPath := filepath.Join(tmp, "countersunk.osd")
	origRaw, err := os.ReadFile(testdataPath("r2/countersunk-plate.osd"))
	if err != nil {
		t.Fatalf("read countersunk-plate: %v", err)
	}
	if err := os.WriteFile(copyPath, origRaw, 0o644); err != nil {
		t.Fatalf("write copy: %v", err)
	}
	origDoc, err := cad.UnmarshalDocument(origRaw)
	if err != nil {
		t.Fatalf("unmarshal countersunk-plate: %v", err)
	}
	ds := origDoc.DesignState()
	if len(ds.Parameters) == 0 {
		t.Fatal("expected parameters in countersunk-plate")
	}
	firstParam := ds.Parameters[0].Key
	code, _, errOut = runCLI("build", copyPath, "--set", firstParam+"=18")
	if code != 0 {
		t.Fatalf("in-place build failed (%d): %s", code, errOut)
	}

	// 4. Error paths: unknown parameter, unknown config.
	if code, _, _ := runCLI("build", src, "--set", "nonexistent=10", "--out", filepath.Join(tmp, "bad.osd")); code == 0 {
		t.Fatal("expected non-zero exit for unknown --set parameter")
	}
	if code, _, _ := runCLI("build", src, "--config", "does-not-exist", "--out", filepath.Join(tmp, "bad2.osd")); code == 0 {
		t.Fatal("expected non-zero exit for unknown --config")
	}
}

func TestCLIInspectFixtures(t *testing.T) {
	// Part inspect (JSON + Exact when OCCT worker is available).
	code, out, errOut := runCLI("inspect", testdataPath("r3/plate-family.osd"), "--json")
	if code != 0 {
		t.Fatalf("inspect part failed (%d): %s", code, errOut)
	}
	var partInfo map[string]any
	if err := json.Unmarshal([]byte(out), &partInfo); err != nil {
		t.Fatalf("decode inspect part json: %v", err)
	}
	if partInfo["docKind"] != "part" || partInfo["watertight"] != true {
		t.Fatalf("unexpected part inspect: %+v", partInfo)
	}
	if partInfo["volume"].(float64) <= 0 || partInfo["mass"].(float64) <= 0 {
		t.Fatalf("expected positive volume and mass: %+v", partInfo)
	}

	// Assembly inspect (JSON).
	code, out, errOut = runCLI("inspect", testdataPath("r5/rigid-guide.osa"), "--json")
	if code != 0 {
		t.Fatalf("inspect assembly failed (%d): %s", code, errOut)
	}
	var asmInfo map[string]any
	if err := json.Unmarshal([]byte(out), &asmInfo); err != nil {
		t.Fatalf("decode inspect assembly json: %v", err)
	}
	if asmInfo["docKind"] != "assembly" || int(asmInfo["componentCount"].(float64)) == 0 {
		t.Fatalf("unexpected assembly inspect: %+v", asmInfo)
	}

	// Drawing inspect (JSON).
	code, out, errOut = runCLI("inspect", testdataPath("r1/plate.osdrw"), "--json")
	if code != 0 {
		t.Fatalf("inspect drawing failed (%d): %s", code, errOut)
	}
	var drwInfo map[string]any
	if err := json.Unmarshal([]byte(out), &drwInfo); err != nil {
		t.Fatalf("decode inspect drawing json: %v", err)
	}
	if drwInfo["docKind"] != "drawing" || drwInfo["exportReady"] != true {
		t.Fatalf("unexpected drawing inspect: %+v", drwInfo)
	}

	// Exact OCCT inspection on part and assembly.
	t.Run("exact-occt", func(t *testing.T) {
		requireOCCTWorker(t)
		code, out, errOut := runCLI("inspect", testdataPath("r3/plate-family.osd"), "--json", "--exact")
		if code != 0 {
			t.Fatalf("inspect part --exact failed (%d): %s", code, errOut)
		}
		var rep map[string]any
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("decode exact part inspect json: %v", err)
		}
		if rep["exactReport"] == nil {
			t.Fatalf("expected exactReport in inspect --exact output")
		}

		code, out, errOut = runCLI("inspect", testdataPath("r5/rigid-guide.osa"), "--json", "--exact")
		if code != 0 {
			t.Fatalf("inspect assembly --exact failed (%d): %s", code, errOut)
		}
		if err := json.Unmarshal([]byte(out), &rep); err != nil {
			t.Fatalf("decode exact assembly inspect json: %v", err)
		}
		if rep["exactReport"] == nil {
			t.Fatalf("expected exactReport in assembly inspect --exact output")
		}
	})
}

func TestCLIExportPartBatchAndFormats(t *testing.T) {
	tmp := t.TempDir()
	partPath := testdataPath("r3/plate-family.osd")

	// Mesh & 2D formats on part.
	for _, tc := range []struct {
		format string
		file   string
		check  func(t *testing.T, data []byte)
	}{
		{
			format: "stl",
			file:   "part.stl",
			check: func(t *testing.T, data []byte) {
				if len(data) < 84 {
					t.Fatalf("STL too short: %d", len(data))
				}
			},
		},
		{
			format: "obj",
			file:   "part.obj",
			check: func(t *testing.T, data []byte) {
				if !strings.Contains(string(data), "v ") || !strings.Contains(string(data), "f ") {
					t.Fatal("invalid OBJ content")
				}
			},
		},
		{
			format: "3mf",
			file:   "part.3mf",
			check: func(t *testing.T, data []byte) {
				zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
				if err != nil || len(zr.File) < 3 {
					t.Fatalf("invalid 3MF zip: %v", err)
				}
			},
		},
		{
			format: "step",
			file:   "part.step",
			check: func(t *testing.T, data []byte) {
				if !strings.Contains(string(data), "ISO-10303-21;") {
					t.Fatal("invalid STEP header")
				}
			},
		},
		{
			format: "dxf",
			file:   "sketch.dxf",
			check: func(t *testing.T, data []byte) {
				if !strings.Contains(string(data), "ENTITIES") || !strings.Contains(string(data), "EOF") {
					t.Fatal("invalid DXF content")
				}
			},
		},
	} {
		outPath := filepath.Join(tmp, tc.file)
		code, _, errOut := runCLI("export", partPath, "--format", tc.format, "--out", outPath)
		if code != 0 {
			t.Fatalf("export %s failed (%d): %s", tc.format, code, errOut)
		}
		data, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read exported %s: %v", tc.file, err)
		}
		tc.check(t, data)
	}

	// Batch export (--config all) to STL.
	batchDir := filepath.Join(tmp, "batch-stl")
	code, out, errOut := runCLI("export", partPath, "--format", "stl", "--config", "all", "--out", batchDir, "--json")
	if code != 0 {
		t.Fatalf("batch export stl failed (%d): %s", code, errOut)
	}
	var batchRes struct {
		Exports []batchExportItem `json:"exports"`
	}
	if err := json.Unmarshal([]byte(out), &batchRes); err != nil {
		t.Fatalf("decode batch export json: %v", err)
	}
	if len(batchRes.Exports) != 3 {
		t.Fatalf("expected 3 batch exports for plate-family, got %d", len(batchRes.Exports))
	}
	for _, item := range batchRes.Exports {
		if st, err := os.Stat(item.Path); err != nil || st.Size() < 84 {
			t.Fatalf("missing or invalid batch output %+v: %v", item, err)
		}
	}

	// Assembly export (STEP + STL + 3MF).
	asmPath := testdataPath("r5/rigid-guide.osa")
	for _, fmtName := range []string{"step", "stl", "3mf"} {
		dst := filepath.Join(tmp, "asm."+fmtName)
		if code, _, errOut := runCLI("export", asmPath, "--format", fmtName, "--out", dst); code != 0 {
			t.Fatalf("assembly export %s failed (%d): %s", fmtName, code, errOut)
		}
	}

	// Exact OCCT STEP & IGES export + batch STEP export.
	t.Run("exact-occt-export", func(t *testing.T) {
		requireOCCTWorker(t)
		igesOut := filepath.Join(tmp, "part.iges")
		code, out, errOut := runCLI("export", partPath, "--format", "iges", "--out", igesOut, "--json")
		if code != 0 {
			t.Fatalf("export iges failed (%d): %s", code, errOut)
		}
		var igRes map[string]any
		if err := json.Unmarshal([]byte(out), &igRes); err != nil || igRes["mode"] != "exact" {
			t.Fatalf("unexpected iges export output: %s", out)
		}

		batchStepDir := filepath.Join(tmp, "batch-step")
		code, out, errOut = runCLI("export", partPath, "--format", "step-exact", "--config", "all", "--out", batchStepDir, "--json")
		if code != 0 {
			t.Fatalf("batch export step-exact failed (%d): %s", code, errOut)
		}
		if err := json.Unmarshal([]byte(out), &batchRes); err != nil || len(batchRes.Exports) != 3 {
			t.Fatalf("unexpected batch step-exact result: %v %s", err, out)
		}
		for _, item := range batchRes.Exports {
			data, err := os.ReadFile(item.Path)
			if err != nil || !strings.Contains(string(data), "ISO-10303-21;") || item.Mode != "exact" {
				t.Fatalf("invalid exact STEP batch file %+v: %v", item, err)
			}
		}
	})
}

func TestCLIExportGLBAndURDF(t *testing.T) {
	tmp := t.TempDir()
	partPath := testdataPath("r3/plate-family.osd")
	asmPath := testdataPath("r5/rigid-guide.osa")

	// 1. Part GLB export + ImportGLB verification.
	partGLB := filepath.Join(tmp, "part.glb")
	code, out, errOut := runCLI("export", partPath, "--format", "glb", "--out", partGLB, "--json")
	if code != 0 {
		t.Fatalf("export part glb failed (%d): %s", code, errOut)
	}
	var partRes map[string]any
	if err := json.Unmarshal([]byte(out), &partRes); err != nil || partRes["format"] != "glb" {
		t.Fatalf("unexpected part glb json: %v %s", err, out)
	}
	rawPartGLB, err := os.ReadFile(partGLB)
	if err != nil || len(rawPartGLB) < 20 || binary.LittleEndian.Uint32(rawPartGLB[0:4]) != 0x46546C67 {
		t.Fatalf("invalid part GLB output: err=%v len=%d", err, len(rawPartGLB))
	}
	partScene, err := exchange.ImportGLB(rawPartGLB)
	if err != nil || len(partScene.WorldMeshes()) == 0 || partScene.WorldMeshes()[0].Volume() <= 0 {
		t.Fatalf("ImportGLB part failed: err=%v meshes=%d", err, len(partScene.WorldMeshes()))
	}

	// 2. Part batch GLB export (--config all).
	batchGLBDir := filepath.Join(tmp, "batch-glb")
	code, out, errOut = runCLI("export", partPath, "--format", "glb", "--config", "all", "--out", batchGLBDir, "--json")
	if code != 0 {
		t.Fatalf("batch export glb failed (%d): %s", code, errOut)
	}
	var batchRes struct {
		Exports []batchExportItem `json:"exports"`
	}
	if err := json.Unmarshal([]byte(out), &batchRes); err != nil || len(batchRes.Exports) != 3 {
		t.Fatalf("unexpected batch glb result: %v %s", err, out)
	}
	for _, item := range batchRes.Exports {
		raw, err := os.ReadFile(item.Path)
		if err != nil {
			t.Fatalf("read batch glb %s: %v", item.Path, err)
		}
		if _, err := exchange.ImportGLB(raw); err != nil {
			t.Fatalf("invalid batch glb %s: %v", item.Path, err)
		}
	}

	// 3. Assembly GLB export.
	asmGLB := filepath.Join(tmp, "asm.glb")
	code, _, errOut = runCLI("export", asmPath, "--format", "glb", "--out", asmGLB)
	if code != 0 {
		t.Fatalf("export assembly glb failed (%d): %s", code, errOut)
	}
	rawAsmGLB, err := os.ReadFile(asmGLB)
	if err != nil {
		t.Fatalf("read asm.glb: %v", err)
	}
	asmScene, err := exchange.ImportGLB(rawAsmGLB)
	if err != nil || len(asmScene.WorldMeshes()) != 6 {
		t.Fatalf("ImportGLB assembly failed: err=%v meshes=%d", err, len(asmScene.WorldMeshes()))
	}

	// 4. Assembly URDF export (package directory mode).
	urdfDir := filepath.Join(tmp, "urdf-pkg")
	code, out, errOut = runCLI("export", asmPath, "--format", "urdf", "--out", urdfDir, "--json")
	if code != 0 {
		t.Fatalf("export assembly urdf dir failed (%d): %s", code, errOut)
	}
	var urdfRes map[string]any
	if err := json.Unmarshal([]byte(out), &urdfRes); err != nil || urdfRes["mode"] != "urdf" {
		t.Fatalf("unexpected urdf dir json: %v %s", err, out)
	}
	if urdfRes["bytes"].(float64) <= 0 {
		t.Fatalf("expected positive urdf package bytes: %v", urdfRes)
	}
	xmlBytes, err := os.ReadFile(filepath.Join(urdfDir, "robot.urdf"))
	if err != nil {
		t.Fatalf("missing robot.urdf: %v", err)
	}
	if err := exchange.ValidateURDF(xmlBytes); err != nil {
		t.Fatalf("ValidateURDF failed: %v", err)
	}
	meshEntries, err := os.ReadDir(filepath.Join(urdfDir, "meshes"))
	if err != nil || len(meshEntries) != 6 {
		t.Fatalf("expected 6 URDF link meshes, got err=%v count=%d", err, len(meshEntries))
	}

	// 5. Assembly URDF export (.urdf file path mode).
	urdfFile := filepath.Join(tmp, "urdf-file", "guide_robot.urdf")
	code, _, errOut = runCLI("export", asmPath, "--format", "urdf", "--out", urdfFile)
	if code != 0 {
		t.Fatalf("export assembly urdf file failed (%d): %s", code, errOut)
	}
	xmlFileBytes, err := os.ReadFile(urdfFile)
	if err != nil {
		t.Fatalf("missing guide_robot.urdf: %v", err)
	}
	if err := exchange.ValidateURDF(xmlFileBytes); err != nil {
		t.Fatalf("ValidateURDF file mode failed: %v", err)
	}
	meshFileEntries, err := os.ReadDir(filepath.Join(filepath.Dir(urdfFile), "meshes"))
	if err != nil || len(meshFileEntries) != 6 {
		t.Fatalf("expected 6 URDF meshes beside .urdf file, got err=%v count=%d", err, len(meshFileEntries))
	}

	// 6. Part URDF export must be rejected cleanly.
	if code, _, _ := runCLI("export", partPath, "--format", "urdf", "--out", filepath.Join(tmp, "bad.urdf")); code == 0 {
		t.Fatal("expected non-zero exit when exporting part as URDF")
	}
}

func TestCLIDrawingExport(t *testing.T) {
	tmp := t.TempDir()
	drwPath := testdataPath("r1/plate.osdrw")

	for _, tc := range []struct {
		format string
		file   string
		prefix string
	}{
		{"pdf", "plate.pdf", "%PDF-1.4"},
		{"svg", "plate.svg", "<?xml"},
		{"dxf", "plate.dxf", "0\nSECTION"},
	} {
		outPath := filepath.Join(tmp, tc.file)
		code, _, errOut := runCLI("drawing", drwPath, "--export", tc.format, "--out", outPath)
		if code != 0 {
			t.Fatalf("drawing --export %s failed (%d): %s", tc.format, code, errOut)
		}
		data, err := os.ReadFile(outPath)
		if err != nil {
			t.Fatalf("read %s: %v", tc.file, err)
		}
		if !strings.Contains(string(data), tc.prefix) {
			t.Fatalf("unexpected %s output header", tc.format)
		}
	}

	// Drawing with broken dimension must fail export.
	badOut := filepath.Join(tmp, "broken.pdf")
	if code, _, _ := runCLI("drawing", testdataPath("r1/missing-hole.osdrw"), "--export", "pdf", "--out", badOut); code == 0 {
		t.Fatal("expected non-zero exit for drawing with broken dimension link")
	}
}

func TestCLICheckHealthAndStrictExact(t *testing.T) {
	// Passing part & assembly & drawing.
	for _, f := range []string{
		testdataPath("r2/countersunk-plate.osd"),
		testdataPath("advanced/shell.osd"),
		testdataPath("advanced/loft.osd"),
		testdataPath("phase0/sketch2d-adv-plate.osd"),
		testdataPath("phase0/weldment-frame.osd"),
		testdataPath("r3/plate-family.osd"),
		testdataPath("r5/rigid-guide.osa"),
		testdataPath("r1/plate.osdrw"),
	} {
		code, out, errOut := runCLI("check", f, "--strict-exact", "--json")
		if code != 0 {
			t.Fatalf("expected PASS for %s, got exit %d: out=%s err=%s", f, code, out, errOut)
		}
		var rep map[string]any
		if err := json.Unmarshal([]byte(out), &rep); err != nil || rep["passed"] != true {
			t.Fatalf("expected passed=true JSON for %s, got: %s", f, out)
		}
	}

	// Failing empty-body part (loose-end.osd).
	if code, _, _ := runCLI("check", testdataPath("r4/loose-end.osd")); code == 0 {
		t.Fatal("expected non-zero exit for loose-end.osd")
	}

	// Broken drawing (missing-hole.osdrw): fails check.
	if code, _, _ := runCLI("check", testdataPath("r1/missing-hole.osdrw")); code == 0 {
		t.Fatal("expected missing-hole.osdrw to fail check")
	}
}

func TestCLICheckRecognizesOpenExactKnit(t *testing.T) {
	for _, file := range []string{"advanced/knit-analytic.osd", "advanced/knit.osd"} {
		code, out, stderr := runCLI("check", testdataPath(file), "--strict-exact", "--json")
		var report map[string]any
		if code != 0 || json.Unmarshal([]byte(out), &report) != nil || report["passed"] != true ||
			report["watertight"] != false || report["bodyCount"] != float64(0) ||
			report["surfaceCount"] != float64(1) || report["surfaceBoundaryLoops"] != float64(1) ||
			report["scope"] != "surfaceBoundaries" || report["openEdges"] != nil {
			t.Fatalf("%s: exact open sheet was misclassified: %d out=%s err=%s", file, code, out, stderr)
		}
	}
}

func TestCLICheckRejectsLegacyInwardArc(t *testing.T) {
	raw, err := os.ReadFile(testdataPath("advanced/knit.osd"))
	if err != nil {
		t.Fatal(err)
	}
	doc, err := cad.UnmarshalDocument(raw)
	if err != nil {
		t.Fatal(err)
	}
	arc := doc.Sketch("sk4").Entities[0]
	arc.Pts[0].X = 22
	arc.CW = true
	raw, err = doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "inward.osd")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if code, out, stderr := runCLI("check", path); code != 0 {
		t.Fatalf("open mesh should pass its boundary check: %d, %s, %s", code, out, stderr)
	}
	code, out, _ := runCLI("check", path, "--strict-exact", "--json")
	if code == 0 || !strings.Contains(out, "Mesh STEP/STL does not preserve open sheets") {
		t.Fatalf("strict check accepted a legacy inward arc or suggested an incompatible export: %d %s", code, out)
	}
}

func TestCLICheckRecognizesClosedExactKnit(t *testing.T) {
	requireOCCTWorker(t)
	for _, file := range []string{"advanced/knit-solid.osd", "advanced/knit-staged.osd"} {
		t.Run(file, func(t *testing.T) {
			code, out, stderr := runCLI("check", testdataPath(file), "--strict-exact", "--json")
			var report map[string]any
			if code != 0 || json.Unmarshal([]byte(out), &report) != nil || report["passed"] != true ||
				report["exactVerified"] != true || report["watertight"] != true || report["bodyCount"] != float64(1) ||
				report["surfaceCount"] != nil || report["openEdges"] != float64(0) ||
				report["nonManifoldEdges"] != float64(0) || report["invertedBodies"] != float64(0) {
				t.Fatalf("exact closed knit was misclassified: %d out=%s err=%s", code, out, stderr)
			}
		})
	}
}

func TestCLIBinaryExecutionSmoke(t *testing.T) {
	binName := "opensolid-cli"
	if runtime.GOOS == "windows" {
		binName += ".exe"
	}
	binPath := filepath.Join(t.TempDir(), binName)
	buildCmd := exec.Command("go", "build", "-o", binPath, ".")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build opensolid-cli failed: %v\n%s", err, string(out))
	}

	cmd := exec.Command(binPath, "check", testdataPath("r3/plate-family.osd"), "--strict-exact")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("opensolid-cli binary check failed: %v\n%s", err, string(out))
	}
	if !strings.Contains(string(out), "PASS:") {
		t.Fatalf("unexpected binary output: %s", string(out))
	}
}

func TestCLIExactInspectionUsesNativeMeasurements(t *testing.T) {
	requireOCCTWorker(t)
	for _, file := range []string{"advanced/loft.osd", "r5/rigid-guide.osa"} {
		args := []string{"inspect", testdataPath(file), "--exact"}
		if strings.HasSuffix(file, ".osd") {
			args = append(args, "--density", "2700")
		}
		code, out, stderr := runCLI(append(args, "--json")...)
		if code != 0 {
			t.Fatal(stderr)
		}
		var data struct {
			Volume, Area, Mass, Density float64
			CenterOfMass                cad.Vec3
			ExactReport                 exchange.Report
		}
		if err := json.Unmarshal([]byte(out), &data); err != nil {
			t.Fatal(err)
		}
		mass := data.ExactReport.MassProperties
		if mass == nil || data.Volume != data.ExactReport.Model.Volume || data.Area != data.ExactReport.Model.Area ||
			data.Mass != mass.Mass || data.CenterOfMass != mass.CenterOfMass || data.Density != mass.Density {
			t.Fatalf("%s: conflicting exact and preview totals: %+v", file, data)
		}
		if strings.HasSuffix(file, ".osd") {
			want := 25 * math.Pi * (50 + 25*181./462)
			if math.Abs(data.Volume-want) > 1e-6 || math.Abs(data.Mass-want*2700e-9) > 1e-9 {
				t.Fatalf("wrong loft mass and volume: %+v", data)
			}
			if code, out, _ := runCLI(args...); code != 0 || !strings.Contains(out, "Volume: 4696.239") {
				t.Fatalf("text summary retained preview: %s", out)
			}
		}
	}
}

func TestCLIExactMixedBodyMassIsNotUniform(t *testing.T) {
	requireOCCTWorker(t)
	doc := cad.NewPresetPart("shaft")
	other := *doc.Features[0]
	other.ID, other.Reverse, other.Merge, other.Depth = doc.NewID("f"), true, false, 30
	doc.Features = append(doc.Features, &other)
	doc.MaterialID = "aluminum_6061_t6"
	doc.BodyMaterials = map[string]string{"body2": "brass"}
	path := filepath.Join(t.TempDir(), "materials.osd")
	data, err := doc.Marshal()
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	code, out, stderr := runCLI("inspect", path, "--exact", "--json")
	if code != 0 {
		t.Fatal(stderr)
	}
	var result struct {
		MassSource   string
		Volume, Mass float64
		ExactReport  exchange.Report
	}
	if err = json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	want := (6000*2700 + 3000*8500) * math.Pi * 1e-9
	if result.MassSource != "occt_per_body" || result.ExactReport.MassProperties == nil || math.Abs(result.Mass-want) > 1e-10 || math.Abs(result.Volume-9000*math.Pi) > 1e-5 {
		t.Fatalf("reported a uniform exact mass for mixed materials: %+v", result)
	}
	if code, out, _ := runCLI("inspect", path, "--exact", "--density", "1200", "--json"); code != 0 || json.Unmarshal([]byte(out), &result) != nil || math.Abs(result.Mass-9000*math.Pi*1200e-9) > 1e-10 {
		t.Fatal("override ignored")
	}
}

func TestStrictSTEPDoesNotReplaceWithMesh(t *testing.T) {
	d := cad.NewPresetPart("block")
	d.RequireExact = true
	dir := t.TempDir()
	path := filepath.Join(dir, "result.step")
	if err := os.WriteFile(path, []byte("preserve"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("OPEN_SOLID_OCCT_WORKER", filepath.Join(dir, "missing-worker"))
	if _, _, err := exportPartSingle(d, nil, "step", path, ""); err == nil {
		t.Fatal("silently exported a mesh despite requireExact")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "preserve" {
		t.Fatal("a failed exact export overwrote the destination", err)
	}
}

// A blind drill entirely inside the scaled body could pass a volume-only
// check. Inspect the number of shells and the area after a second STEP read.
func TestCLIExactScaleRebuild(t *testing.T) {
	requireOCCTWorker(t)
	for _, tc := range []struct {
		file         string
		faces        uint32
		volume, area float64
	}{
		{"scale-after-cut", 9, (2400-25*math.Pi)*18*8 - 2*math.Pi, (2*(2400-25*math.Pi)+(200+10*math.Pi)*18)*4 + 4*math.Pi},
		{"scale-arc-wall", 6, 3198 * math.Pi, 400*math.Pi + (2*math.Pi+4)*160 + 4*math.Pi},
	} {
		t.Run(tc.file, func(t *testing.T) {
			path := testdataPath("advanced/" + tc.file + ".osd")
			code, output, errOut := runCLI("inspect", path, "--exact", "--json")
			if code != 0 {
				t.Fatal("cold inspect", code, errOut)
			}
			var response struct {
				Report exchange.Report `json:"exactReport"`
			}
			if err := json.Unmarshal([]byte(output), &response); err != nil {
				t.Fatal(err)
			}
			out := filepath.Join(t.TempDir(), "scaled.step")
			if code, _, msg := runCLI("export", path, "--format", "step-exact", "--out", out); code != 0 {
				t.Fatal("cold STEP export", code, msg)
			}
			readback, err := exchange.Import(out, "step")
			if err != nil {
				t.Fatal(err)
			}
			metrics, _, err := readback.ExchangeData()
			if err != nil {
				t.Fatal(err)
			}
			for _, m := range []cad.ExactMetrics{response.Report.Model, metrics} {
				if m.Solids != 1 || m.Shells != 1 || m.Faces != tc.faces || math.Abs(m.Volume-tc.volume) > 1e-5 || math.Abs(m.Area-tc.area) > 1e-5 {
					t.Fatalf("scaled side drill not open on expected wall: %+v, want volume %g and area %g", m, tc.volume, tc.area)
				}
			}
		})
	}
}

// Independent horizontal slices of the three v54 parts. At each height
// the lens width is 2*sqrt(r²-y²)-12, the slot width 2*sqrt(r²-y²)+.4.
// Clip at y=(5-z)/slope on the inclined parts and subtract each offset
// disk at its own height. Integrate the width and its first moments,
// then include the inclined plate or the two independent gauge posts.
func TestCLIDraftReferenceMoments(t *testing.T) {
	requireOCCTWorker(t)
	const density = 2700.
	for _, tc := range []struct {
		file   string
		solids uint32
		volume float64
		center cad.Vec3
	}{
		{"draft-gauges", 3, 905.164705279634, cad.V3(.29828825453, -.06464234643, .69465012080)},
		{"lens-inclined-pilots", 1, 3155.195679050717, cad.V3(0, 1.49568294519, 5.06003761231)},
		{"short-slot-inclined-draft", 2, 866.310268221296, cad.V3(0, .27118127550, 3.90316531960)},
	} {
		t.Run(tc.file, func(t *testing.T) {
			path := testdataPath("advanced/" + tc.file + ".osd")
			if code, out, msg := runCLI("check", path, "--strict-exact", "--json"); code != 0 {
				t.Fatalf("strict check: %s %s", msg, out)
			}
			code, out, msg := runCLI("inspect", path, "--exact", "--density", "2700", "--json")
			if code != 0 {
				t.Fatal(msg)
			}
			var got struct {
				Volume, Mass float64
				CenterOfMass cad.Vec3
				ExactReport  exchange.Report
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			if got.ExactReport.Model.Solids != tc.solids || math.Abs(got.Volume-tc.volume) > 1e-5 ||
				math.Abs(got.Mass-density*tc.volume*1e-9) > 1e-10 || got.CenterOfMass.Dist(tc.center) > 1e-6 {
				t.Fatalf("got %d solids, %.12g mm³, %.12g kg, center %v. Expected %d, %.12g mm³, center %v", got.ExactReport.Model.Solids, got.Volume, got.Mass, got.CenterOfMass, tc.solids, tc.volume, tc.center)
			}
		})
	}
}
