package main

import (
	"context"
	"encoding/csv"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestMotionStudyPreviewApplyAndUndo(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("driveTrain")
	if err != nil || start.Assembly.Study == nil {
		t.Fatal(err)
	}
	study := *start.Assembly.Study
	start.Assembly.Study.RPM = 400
	if s.State().Assembly.Study.RPM != 30 {
		t.Fatal("snapshot aliases motor")
	}
	trial, err := s.PreviewMotionStudy(t.Context(), study, start.DocID, start.Revision)
	if err != nil {
		t.Fatal(err)
	}
	if trial.BodyRev != start.BodyRev || trial.DocID != start.DocID || trial.Revision != start.Revision || len(trial.Tracks) != 4 || len(trial.Result.Times) != 61 {
		t.Fatal(len(trial.Tracks), trial.BodyRev)
	}
	for _, track := range trial.Tracks {
		if len(track.Poses) != 61 || track.ID == start.Assembly.Components[0].ID {
			t.Fatal("invalid track", track.ID)
		}
	}
	if p := trial.Tracks[3].Poses[30]; math.Abs(p.Pos.Y-21) > 1e-6 {
		t.Fatal(p)
	}
	if v := s.State(); v.CanUndo || v.Revision != start.Revision || v.Assembly.Mates[10].Drive.Travel != 0 {
		t.Fatal("preview changed live document")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = s.PreviewMotionStudy(ctx, study, start.DocID, start.Revision); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = s.SaveMotionStudy(t.Context(), study, 61, start.DocID, start.Revision); err == nil {
		t.Fatal("accepted nonexistent frame")
	}
	updated := study
	updated.Profile = "smooth"
	updated.RPM = 60
	saved, err := s.SaveMotionStudy(t.Context(), updated, -1, start.DocID, start.Revision)
	if err != nil || !saved.CanUndo || saved.Assembly.Study.Profile != "smooth" || saved.BodyRev != start.BodyRev || saved.Assembly.Mates[10].Drive.Travel != 0 {
		t.Fatal(err)
	}
	if _, err = s.SaveMotionStudy(t.Context(), study, 30, start.DocID, start.Revision); err == nil {
		t.Fatal("stale frame")
	}
	applied, err := s.SaveMotionStudy(t.Context(), study, 30, saved.DocID, saved.Revision)
	if err != nil || applied.Assembly.Study.RPM != 30 || math.Abs(applied.Assembly.Mates[10].Drive.Travel-10) > 1e-6 {
		t.Fatal(err)
	}
	before := s.Undo()
	if before.Assembly.Study.RPM != 60 || math.Abs(before.Assembly.Mates[10].Drive.Travel) > 1e-6 {
		t.Fatal("undo did not restore pose and profile")
	}
	redo := s.Redo()
	if math.Abs(redo.Assembly.Mates[10].Drive.Travel-10) > 1e-6 || redo.Assembly.Study.RPM != 30 {
		t.Fatal("redo")
	}
	name := filepath.Join(t.TempDir(), "studied.osa")
	if err = s.SavePath(name); err != nil {
		t.Fatal(err)
	}
	restored, err := newSolid().OpenPath(name)
	if err != nil || !restored.Assembly.Study.Equal(study) || math.Abs(restored.Assembly.Mates[10].Drive.Travel-10) > 1e-6 {
		t.Fatal(err)
	}
	cur := s.State()
	removed, err := s.RemoveMotionStudy(cur.DocID, cur.Revision)
	if err != nil || removed.Assembly.Study != nil || math.Abs(removed.Assembly.Mates[10].Drive.Travel-10) > 1e-6 {
		t.Fatal(err)
	}
	s.Undo()
	deleted, err := s.DeleteMate(study.MateID)
	if err != nil || deleted.Assembly.Study != nil {
		t.Fatal("orphan motor", err)
	}
}

func TestMotionStudyCSVGuard(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("driveTrain")
	if err != nil {
		t.Fatal(err)
	}
	dest := filepath.Join(t.TempDir(), "report")
	s.saveDialog = func(opts mygo.SaveDialogOptions) (string, error) {
		if !strings.HasSuffix(opts.DefaultPath, "-运动研究.csv") || len(opts.Filters) != 1 {
			t.Fatal(opts.DefaultPath)
		}
		return dest, nil
	}
	study := *start.Assembly.Study
	study.FPS = 15
	saved, err := s.ExportMotionCSV(t.Context(), study, start.DocID, start.Revision)
	path := saved.Path
	if err != nil || path != dest+".csv" {
		t.Fatal(path, err)
	}
	read := func() string {
		b, e := os.ReadFile(path)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	rows, err := csv.NewReader(strings.NewReader(read())).ReadAll()
	if err != nil || len(rows) != 32 || rows[16][19] != "10" || s.State().Revision != start.Revision {
		t.Fatal(err, len(rows))
	}
	if err = s.ExportPath("motion-csv", path); err != nil {
		t.Fatal(err)
	}
	prior := read()
	s.saveDialog = nil
	download, err := s.ExportMotionCSV(t.Context(), *start.Assembly.Study, start.DocID, start.Revision)
	if err != nil || download.CSV != prior || download.Path != "" || filepath.Ext(download.Name) != ".csv" {
		t.Fatal("browser CSV differs", err)
	}
	if strings.Count(prior, "\n") != 62 {
		t.Fatal("export ignored stored profile")
	}
	s.saveDialog = func(mygo.SaveDialogOptions) (string, error) {
		_, e := s.NewDoc("assembly")
		return path, e
	}
	if _, err = s.ExportMotionCSV(t.Context(), study, start.DocID, start.Revision); err == nil || read() != prior {
		t.Fatal("stale export overwrote file")
	}
	if err = s.ExportPath("motion-csv", path); err == nil || read() != prior {
		t.Fatal("missing study")
	}
	if err = s.ExportPath("motion-csv", dest+".osa"); err == nil {
		t.Fatal("extension guard")
	}
}

func TestMotionStudyKeyframesSnapshotAndUndo(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("driveTrain")
	if err != nil {
		t.Fatal(err)
	}
	study := start.Assembly.Study.Clone()
	study.Profile, study.FPS = "keyframes", 8
	study.Keys = []cad.MotorKey{{Time: 0, Percent: 0}, {Time: .5, Percent: 100}, {Time: 1.5, Percent: 100}, {Time: 2, Percent: 0}}
	want := study.Clone()
	preview, err := s.PreviewMotionStudy(t.Context(), study, start.DocID, start.Revision)
	if err != nil || math.Abs(preview.Result.Series[0].Position[16]-270) > 1e-6 {
		t.Fatal(err)
	}
	preview.Result.Study.Keys[1].Percent = -60
	if !study.Equal(want) {
		t.Fatal("preview retained input")
	}
	saved, err := s.SaveMotionStudy(t.Context(), study, -1, start.DocID, start.Revision)
	if err != nil || saved.Revision <= start.Revision || !saved.Assembly.Study.Equal(want) || saved.BodyRev != start.BodyRev {
		t.Fatal("save", err)
	}
	study.Keys[1].Percent = -100
	saved.Assembly.Study.Keys[2].Percent = -90
	if cur := s.State(); !cur.Assembly.Study.Equal(want) {
		t.Fatal("snapshot or parameter refers to live motor")
	}
	again, err := s.SaveMotionStudy(t.Context(), want, -1, start.DocID, saved.Revision)
	if err != nil || again.Revision != saved.Revision {
		t.Fatal("identical definition created undo record", err)
	}
	applied, err := s.SaveMotionStudy(t.Context(), want, 16, start.DocID, saved.Revision)
	if err != nil || math.Abs(applied.Assembly.Mates[10].Drive.Travel-5) > 1e-6 {
		t.Fatal("frame", err)
	}
	if back := s.Undo(); !back.Assembly.Study.Equal(want) || back.Assembly.Mates[10].Drive.Travel != 0 {
		t.Fatal("undo pose")
	}
	if back := s.Undo(); !back.Assembly.Study.Equal(*start.Assembly.Study) || back.CanUndo {
		t.Fatal("undo motor")
	}
	if again := s.Redo(); !again.Assembly.Study.Equal(want) {
		t.Fatal("redo")
	}
}

func TestCamPreviewAndCSV(t *testing.T) {
	s := newSolid()
	start, err := s.NewDoc("assembly")
	if err != nil {
		t.Fatal(err)
	}
	p := cad.TransmissionSpec{Lift: 14, RiseDeg: 90, DwellDeg: 45, ReturnDeg: 90}
	d, err := s.PreviewCamDiagram(p, true, 30)
	if err != nil || !d.AccelerationJump || d.Period != 2 {
		t.Fatal("cam trial", err)
	}
	download, err := s.ExportCamCSV(t.Context(), p, true, 30)
	if err != nil || download.Path != "" || filepath.Ext(download.Name) != ".csv" {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(strings.NewReader(download.CSV)).ReadAll()
	if err != nil || len(rows) != len(d.Points)+1 || len(rows[0]) != 7 || rows[0][6] != "incoming_mm_s2" {
		t.Fatal("cam CSV", err)
	}
	jumps := 0
	for _, row := range rows[1:] {
		if row[6] != "" {
			jumps++
		}
		if row[0] == "90" && (row[1] != "0.5" || row[2] != "dwell" || row[3] != "-14" || row[6] == "") {
			t.Fatal("cam join", row)
		}
	}
	if jumps != 5 {
		t.Fatal(jumps)
	} // 0 and 360 both include the cycle join
	dest := filepath.Join(t.TempDir(), "trial")
	s.saveDialog = func(o mygo.SaveDialogOptions) (string, error) {
		if o.DefaultPath != download.Name || len(o.Filters) != 1 {
			t.Fatal(o.DefaultPath)
		}
		return dest, nil
	}
	out, err := s.ExportCamCSV(t.Context(), p, true, 30)
	if err != nil || out.Path != dest+".csv" || out.CSV != "" {
		t.Fatal(err)
	}
	target := exportTarget{id: start.DocID, rev: start.Revision + 1}
	if err = s.exportCam(t.Context(), out.Path, d, target); err == nil {
		t.Fatal("stale export")
	}
	if err = s.exportCam(t.Context(), dest+".osa", d, exportTarget{}); err == nil {
		t.Fatal("extension")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err = s.exportCam(ctx, out.Path, d, exportTarget{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	s.saveDialog = func(mygo.SaveDialogOptions) (string, error) { return "", nil }
	if out, e := s.ExportCamCSV(t.Context(), p, false, 60); e != nil || out.Name != "" {
		t.Fatal(e)
	}
	data, err := os.ReadFile(out.Path)
	if err != nil || string(data) != download.CSV || s.State().Revision != start.Revision || s.State().CanUndo {
		t.Fatal("cam export changed document or CSV", err)
	}
}
