package main

import (
	"archive/zip"
	"bytes"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

func buildBoxPartInSolid(t *testing.T, s *Solid, w, h, d float64) {
	t.Helper()
	sk, err := s.BeginSketch("Front")
	if err != nil {
		t.Fatalf("BeginSketch: %v", err)
	}
	if _, err := s.AddRectangle(cad.V2(0, 0), cad.V2(w, h)); err != nil {
		t.Fatalf("AddRectangle: %v", err)
	}
	if _, err := s.FinishSketch(); err != nil {
		t.Fatalf("FinishSketch: %v", err)
	}
	if _, err := s.AddFeature(FeatureInput{Kind: "extrude", SketchID: sk.Sketch.ID, Op: "boss", Depth: d}); err != nil {
		t.Fatalf("AddFeature extrude: %v", err)
	}
}

func TestServiceGLBPartAndFrameExport(t *testing.T) {
	s := newSolid()

	// Empty part cannot export.
	if _, err := s.ExportFileInFrame("glb", ""); err == nil {
		t.Fatal("expected error when exporting empty part")
	}

	buildBoxPartInSolid(t, s, 20, 10, 5)
	ptSnap, err := s.ApplyDatum(cad.DatumInput{Name: "OriginShift", Kind: "xyz", Pos: cad.V3(10, 0, 0)}, "", 0)
	if err != nil {
		t.Fatalf("ApplyDatum point: %v", err)
	}
	frSnap, err := s.ApplyDatum(cad.DatumInput{Name: "LocalFrame", Kind: "frame", OriginID: ptSnap.Created}, "", 0)
	if err != nil {
		t.Fatalf("ApplyDatum frame: %v", err)
	}
	frameID := frSnap.Created

	// Headless mode validates document and returns clean instruction to use ExportPath.
	if _, err := s.ExportFileInFrame("glb", ""); err == nil || !strings.Contains(err.Error(), "ExportPath") {
		t.Fatalf("expected headless ExportPath error, got: %v", err)
	}
	// Part URDF export must be rejected cleanly before GUI check.
	if _, err := s.ExportFileInFrame("urdf", ""); err == nil || !strings.Contains(err.Error(), "URDF") {
		t.Fatalf("expected URDF assembly-only error for part, got: %v", err)
	}

	// Simulate GUI save dialog via s.saveDialog hook to exercise ExportFileInFrame end-to-end.
	tmp := t.TempDir()
	var capturedOpts mygo.SaveDialogOptions
	s.gui = true
	partOut := filepath.Join(tmp, "part.glb")
	s.saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		capturedOpts = opts
		return partOut, nil
	}
	gotPath, err := s.ExportFileInFrame("glb", "")
	if err != nil {
		t.Fatalf("ExportFileInFrame(glb) failed: %v", err)
	}
	if gotPath != partOut {
		t.Fatalf("returned path = %q, want %q", gotPath, partOut)
	}
	if !strings.HasSuffix(capturedOpts.DefaultPath, ".glb") || len(capturedOpts.Filters) == 0 || capturedOpts.Filters[0].Extensions[0] != "glb" {
		t.Fatalf("unexpected SaveDialogOptions for GLB: %+v", capturedOpts)
	}
	rawGLB, err := os.ReadFile(partOut)
	if err != nil || len(rawGLB) < 20 || binary.LittleEndian.Uint32(rawGLB[0:4]) != 0x46546C67 {
		t.Fatalf("invalid GLB file: err=%v len=%d", err, len(rawGLB))
	}
	scene, err := exchange.ImportGLB(rawGLB)
	if err != nil || len(scene.WorldMeshes()) != 1 {
		t.Fatalf("ImportGLB part failed: err=%v meshes=%d", err, len(scene.WorldMeshes()))
	}
	if gotVol := scene.WorldMeshes()[0].Volume(); math.Abs(gotVol-1000) > 1e-1 {
		t.Fatalf("part GLB volume = %.3f, want 1000", gotVol)
	}

	// Export in custom reference frame (shifted by -10 along X).
	frameOut := filepath.Join(tmp, "part-frame.glb")
	s.saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		capturedOpts = opts
		return frameOut, nil
	}
	if _, err := s.ExportFileInFrame("glb", frameID); err != nil {
		t.Fatalf("ExportFileInFrame(glb, frameID) failed: %v", err)
	}
	if !strings.Contains(capturedOpts.DefaultPath, frameID+".glb") {
		t.Fatalf("expected frameID in DefaultPath, got %q", capturedOpts.DefaultPath)
	}
	frameRaw, err := os.ReadFile(frameOut)
	if err != nil {
		t.Fatalf("read frame GLB: %v", err)
	}
	frameScene, err := exchange.ImportGLB(frameRaw)
	if err != nil || len(frameScene.WorldMeshes()) != 1 {
		t.Fatalf("ImportGLB frame failed: %v", err)
	}
	bMin, bMax := frameScene.WorldMeshes()[0].Bounds()
	if math.Abs(bMin.X-(-10)) > 1e-3 || math.Abs(bMax.X-10) > 1e-3 {
		t.Fatalf("frame-transformed GLB bounds X = [%.3f, %.3f], want [-10, 10]", bMin.X, bMax.X)
	}
}

func TestServiceGLBAssemblyAndURDFExport(t *testing.T) {
	s := newSolid()
	if _, err := s.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatalf("OpenPath rigid-guide.osa: %v", err)
	}

	// Headless ExportFileInFrame returns ExportPath hint without popping dialogs.
	if _, err := s.ExportFileInFrame("glb", ""); err == nil || !strings.Contains(err.Error(), "ExportPath") {
		t.Fatalf("expected headless ExportPath error for assembly glb, got: %v", err)
	}
	if _, err := s.ExportFileInFrame("urdf", ""); err == nil || !strings.Contains(err.Error(), "ExportPath") {
		t.Fatalf("expected headless ExportPath error for assembly urdf, got: %v", err)
	}

	tmp := t.TempDir()
	s.gui = true

	// 1. Assembly GLB via ExportFileInFrame.
	asmGLB := filepath.Join(tmp, "rigid-guide.glb")
	s.saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		if opts.Filters[0].Extensions[0] != "glb" {
			t.Fatalf("unexpected filter for assembly GLB: %+v", opts.Filters)
		}
		return asmGLB, nil
	}
	gotGLB, err := s.ExportFileInFrame("glb", "")
	if err != nil || gotGLB != asmGLB {
		t.Fatalf("ExportFileInFrame assembly glb failed: path=%q err=%v", gotGLB, err)
	}
	rawAsmGLB, err := os.ReadFile(asmGLB)
	if err != nil {
		t.Fatalf("read assembly GLB: %v", err)
	}
	asmScene, err := exchange.ImportGLB(rawAsmGLB)
	if err != nil || len(asmScene.WorldMeshes()) != 6 {
		t.Fatalf("ImportGLB assembly failed: err=%v meshes=%d", err, len(asmScene.WorldMeshes()))
	}

	// 2. Assembly URDF (.urdf file path) via ExportFileInFrame.
	urdfDir := filepath.Join(tmp, "urdf-via-dialog")
	urdfFile := filepath.Join(urdfDir, "guide.urdf")
	s.saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		if !strings.HasSuffix(opts.DefaultPath, ".urdf") || opts.Filters[0].Extensions[0] != "urdf" {
			t.Fatalf("unexpected SaveDialogOptions for URDF: %+v", opts)
		}
		return urdfFile, nil
	}
	gotURDF, err := s.ExportFileInFrame("urdf", "")
	if err != nil || gotURDF != urdfFile {
		t.Fatalf("ExportFileInFrame assembly urdf failed: path=%q err=%v", gotURDF, err)
	}
	xmlBytes, err := os.ReadFile(urdfFile)
	if err != nil {
		t.Fatalf("read guide.urdf: %v", err)
	}
	if err := exchange.ValidateURDF(xmlBytes); err != nil {
		t.Fatalf("ValidateURDF failed: %v", err)
	}
	var parsed struct {
		Links []struct {
			Name   string `xml:"name,attr"`
			Visual *struct {
				Geometry struct {
					Mesh *struct {
						Filename string `xml:"filename,attr"`
					} `xml:"mesh"`
				} `xml:"geometry"`
			} `xml:"visual"`
		} `xml:"link"`
	}
	if err := xml.Unmarshal(xmlBytes, &parsed); err != nil {
		t.Fatalf("xml.Unmarshal URDF: %v", err)
	}
	meshCount := 0
	for _, l := range parsed.Links {
		if l.Visual != nil && l.Visual.Geometry.Mesh != nil {
			rel := l.Visual.Geometry.Mesh.Filename
			meshPath := filepath.Join(urdfDir, filepath.FromSlash(rel))
			st, err := os.Stat(meshPath)
			if err != nil || st.Size() < 84 {
				t.Fatalf("missing or invalid URDF link mesh %s: err=%v", meshPath, err)
			}
			meshCount++
		}
	}
	if meshCount != 6 {
		t.Fatalf("URDF mesh count = %d, want 6", meshCount)
	}

	// 3. Assembly URDF package directory via ExportPath.
	pkgDir := filepath.Join(tmp, "urdf-package-dir")
	if err := s.ExportPath("urdf", pkgDir); err != nil {
		t.Fatalf("ExportPath(urdf, dir) failed: %v", err)
	}
	pkgXML, err := os.ReadFile(filepath.Join(pkgDir, "robot.urdf"))
	if err != nil {
		t.Fatalf("missing robot.urdf in package dir: %v", err)
	}
	if err := exchange.ValidateURDF(pkgXML); err != nil {
		t.Fatalf("ValidateURDF package dir failed: %v", err)
	}
}

func TestServiceGLBSendToSlicerAnd3MFStaging(t *testing.T) {
	s := newSolid()
	s.slicerDir = t.TempDir()

	// Drawing or empty part cannot stage for slicer.
	if _, err := s.ExportForSlicer("3mf"); err == nil {
		t.Fatal("expected error staging empty part for slicer")
	}

	buildBoxPartInSolid(t, s, 30, 20, 10)
	if _, err := s.ExportForSlicer("glb"); err == nil {
		t.Fatal("expected error for unsupported slicer format glb")
	}

	// Deterministic 3MF staging.
	res3mf, err := s.ExportForSlicer("")
	if err != nil {
		t.Fatalf("ExportForSlicer(\"\") failed: %v", err)
	}
	if res3mf.Format != "3mf" || !strings.HasSuffix(res3mf.Path, ".3mf") {
		t.Fatalf("unexpected 3MF staging result: %+v", res3mf)
	}
	raw3mf, err := os.ReadFile(res3mf.Path)
	if err != nil {
		t.Fatalf("read staged 3MF: %v", err)
	}
	zr, err := zip.NewReader(bytes.NewReader(raw3mf), int64(len(raw3mf)))
	if err != nil || len(zr.File) < 3 {
		t.Fatalf("invalid staged 3MF archive: err=%v files=%d", err, len(zr.File))
	}
	// Deterministic path check: second run stages to exact same path.
	res3mfAgain, err := s.ExportForSlicer("3mf")
	if err != nil || res3mfAgain.Path != res3mf.Path {
		t.Fatalf("expected deterministic staging path %q, got %q (err=%v)", res3mf.Path, res3mfAgain.Path, err)
	}

	// Deterministic STL staging.
	resSTL, err := s.ExportForSlicer("stl")
	if err != nil {
		t.Fatalf("ExportForSlicer(stl) failed: %v", err)
	}
	rawSTL, err := os.ReadFile(resSTL.Path)
	if err != nil || len(rawSTL) <= 84 {
		t.Fatalf("invalid staged STL: err=%v len=%d", err, len(rawSTL))
	}

	// SendToSlicer when NO slicer is installed must succeed cleanly with staged file.
	s.slicerDetect = func() []SlicerInfo { return nil }
	noSlicerRes, err := s.SendToSlicer("3mf")
	if err != nil {
		t.Fatalf("SendToSlicer with no slicer installed failed: %v", err)
	}
	if noSlicerRes.Launched || noSlicerRes.Path == "" || !strings.Contains(noSlicerRes.Message, noSlicerRes.Path) {
		t.Fatalf("unexpected no-slicer result: %+v", noSlicerRes)
	}

	// SendToSlicer when a slicer is detected and launcher succeeds.
	var launchedSlicer SlicerInfo
	var launchedFile string
	s.slicerDetect = func() []SlicerInfo {
		return []SlicerInfo{{Name: "OrcaSlicer", Path: "/Applications/OrcaSlicer.app"}}
	}
	s.slicerLaunch = func(sl SlicerInfo, file string) error {
		launchedSlicer = sl
		launchedFile = file
		return nil
	}
	okRes, err := s.SendToSlicer("3mf")
	if err != nil {
		t.Fatalf("SendToSlicer with mock launcher failed: %v", err)
	}
	if !okRes.Launched || okRes.SlicerName != "OrcaSlicer" || launchedSlicer.Name != "OrcaSlicer" || launchedFile != okRes.Path {
		t.Fatalf("unexpected launched slicer result: %+v (launched=%+v file=%q)", okRes, launchedSlicer, launchedFile)
	}

	// SendToSlicer launcher error propagates clearly while keeping staged file.
	s.slicerLaunch = func(SlicerInfo, string) error { return errors.New("boom") }
	if _, err := s.SendToSlicer("stl"); err == nil || !strings.Contains(err.Error(), "启动 OrcaSlicer 失败") {
		t.Fatalf("expected launcher error, got: %v", err)
	}
	s.slicerLaunch = nil
	s.slicerDetect = nil

	// Assembly SendToSlicer staging (no slicer installed).
	asmSolid := newSolid()
	asmSolid.slicerDir = t.TempDir()
	asmSolid.slicerDetect = func() []SlicerInfo { return nil }
	if _, err := asmSolid.OpenPath("testdata/r5/rigid-guide.osa"); err != nil {
		t.Fatalf("OpenPath rigid-guide.osa: %v", err)
	}
	asmSlicerRes, err := asmSolid.SendToSlicer("3mf")
	if err != nil {
		t.Fatalf("assembly SendToSlicer(3mf) failed: %v", err)
	}
	asm3mf, err := os.ReadFile(asmSlicerRes.Path)
	if err != nil {
		t.Fatalf("read assembly staged 3MF: %v", err)
	}
	if _, err := zip.NewReader(bytes.NewReader(asm3mf), int64(len(asm3mf))); err != nil {
		t.Fatalf("invalid assembly 3MF zip: %v", err)
	}

	// Cross-platform slicer detection logic.
	macFound := detectSlicersForOS("darwin", "/Users/tester", nil, func(p string) bool {
		return p == "/Applications/BambuStudio.app" || p == "/Users/tester/Applications/PrusaSlicer.app"
	}, nil)
	if len(macFound) != 2 || macFound[0].Name != "Bambu Studio" || macFound[1].Name != "PrusaSlicer" {
		t.Fatalf("unexpected macOS detected slicers: %+v", macFound)
	}

	winFound := detectSlicersForOS("windows", "", map[string]string{
		"ProgramFiles": `C:\Program Files`,
	}, func(p string) bool {
		return p == filepath.Join(`C:\Program Files`, `OrcaSlicer\orca-slicer.exe`)
	}, nil)
	if len(winFound) != 1 || winFound[0].Name != "OrcaSlicer" {
		t.Fatalf("unexpected Windows detected slicers: %+v", winFound)
	}

	linuxFound := detectSlicersForOS("linux", "/home/tester", nil, func(string) bool { return false }, func(bin string) (string, error) {
		if bin == "prusa-slicer" {
			return "/usr/bin/prusa-slicer", nil
		}
		return "", errors.New("not found")
	})
	if len(linuxFound) != 1 || linuxFound[0].Name != "PrusaSlicer" || linuxFound[0].Path != "/usr/bin/prusa-slicer" {
		t.Fatalf("unexpected Linux detected slicers: %+v", linuxFound)
	}

	// Verify SupportedExportFormats includes GLB and URDF where appropriate.
	partFmts := strings.Join(SupportedExportFormats(DocKindPart), ",")
	asmFmts := strings.Join(SupportedExportFormats(DocKindAssembly), ",")
	if !strings.Contains(partFmts, "glb") || strings.Contains(partFmts, "urdf") {
		t.Fatalf("unexpected part export formats: %s", partFmts)
	}
	if !strings.Contains(asmFmts, "glb") || !strings.Contains(asmFmts, "urdf") {
		t.Fatalf("unexpected assembly export formats: %s", asmFmts)
	}
}
