package main

import (
	"math"
	"path/filepath"
	"testing"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestTransmissionPreviewSaveAndEdit(t *testing.T) {
	s, initial, in := driveFixture(t)
	in.Value = 0
	in.Kind = "belt"
	in.Transmission = &cad.TransmissionSpec{DiameterA: 16, DiameterB: 32}
	preview, err := s.PreviewMate(in)
	if err != nil || s.State().Revision != initial.Revision {
		t.Fatal("preview", err)
	}
	view := preview.Assembly.Mates[0]
	if view.Drive == nil || view.Drive.Path == nil || view.Drive.Path.Centers != 30 || view.Value != .5 || view.Transmission == nil {
		t.Fatal("preview readout", view)
	}
	snap, err := s.AddMate(in)
	if err != nil {
		t.Fatal(err)
	}
	id := snap.Created
	in.Transmission.DiameterA = 1000
	snap.Assembly.Mates[0].Transmission.DiameterA = 1000
	if _, err := s.UpdateMate(id, in); err == nil || s.State().Revision != snap.Revision {
		t.Fatal("overlapping pitch circles")
	}
	if _, err := s.DriveMate(id, "A", 540, snap.DocID, snap.Revision); err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, s.State(), 540, 270, 0)
	filename := filepath.Join(t.TempDir(), "belt.osa")
	if err := s.SavePath(filename); err != nil {
		t.Fatal(err)
	}
	restored := newSolid()
	re, err := restored.OpenPath(filename)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, re, 540, 270, 0)
	flip, err := restored.FlipMateAlignment(id)
	if err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, flip, 0, 0, 0)
	if _, err = restored.DriveMate(id, "B", 180, "", 0); err != nil {
		t.Fatal(err)
	}
	assertServiceDrive(t, restored.State(), -360, 180, 0)
	in.Kind = "chain"
	in.Transmission = &cad.TransmissionSpec{TeethA: 12, TeethB: 20, Pitch: 3}
	changed, err := restored.UpdateMate(id, in)
	if err != nil {
		t.Fatal(err)
	}
	mm := changed.Assembly.Mates[0]
	if mm.Drive.Path.Links != 36 || math.Abs(mm.Value-.6) > 1e-10 {
		t.Fatal(mm)
	}
	if _, err = restored.FlipMateAlignment(id); err == nil || restored.State().Revision != changed.Revision {
		t.Fatal("crossed chain")
	}
	assertServiceDrive(t, restored.Undo(), -360, 180, 0)
}
