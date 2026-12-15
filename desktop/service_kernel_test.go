package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

func TestRebuildConcurrentChangeCannotPublish(t *testing.T) {
	s := newSolid()
	_, id := buildPlateInActivePart(t, s, 10)
	in, err := s.GetFeature(id)
	if err != nil {
		t.Fatal(err)
	}
	in.Depth = 37
	entered, release := make(chan struct{}), make(chan struct{})
	s.activatePart = func(d *cad.Document, b, previous *cad.BuildResult) error {
		close(entered)
		<-release
		return nil
	}
	done := make(chan error, 1)
	go func() { _, err := s.UpdateFeature(id, in); done <- err }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatalf("no kernel job: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("blocked before kernel job")
	}
	stamp := s.New()
	close(release)
	if err = <-done; err == nil || !strings.Contains(err.Error(), "过期") {
		t.Fatalf("stale update: %v", err)
	}
	tab := s.ws.activeTab()
	if tab.rev != stamp.Revision || len(tab.partDoc.Features) != 0 || len(tab.undo) != 0 {
		t.Fatal("stale result overwrote new document")
	}
}

func TestFailedTrialPreservesHistoryIncludingUndo(t *testing.T) {
	s := newSolid()
	_, id := buildPlateInActivePart(t, s, 10)
	tab := s.ws.activeTab()
	prev, b, rev, n := tab.partDoc, tab.partBuild, tab.rev, len(tab.undo)
	s.activatePart = func(*cad.Document, *cad.BuildResult, *cad.BuildResult) error { return fmt.Errorf("native job failed") }
	in, _ := s.GetFeature(id)
	in.Depth = 20
	if _, err := s.UpdateFeature(id, in); err == nil {
		t.Fatal("failed job committed")
	}
	if _, err := s.checkedRollback("__start__"); err == nil {
		t.Fatal("failed rollback committed")
	}
	if _, err := s.SetRequireExact(true, tab.id, tab.rev); err == nil {
		t.Fatal("failed mode change committed")
	}
	if msg := s.Undo().Message; !strings.Contains(msg, "native job failed") {
		t.Fatal(msg)
	}
	if tab.partDoc != prev || tab.partBuild != b || tab.rev != rev || len(tab.undo) != n || len(tab.redo) > 0 {
		t.Fatal("corrupt history after failed worker")
	}
	s.activatePart = nil
	if got := s.Undo(); len(got.Features) != 0 {
		t.Fatal("lost undo")
	}
	if got := s.Redo(); len(got.Features) != 1 || tab.partDoc.Feature(id).Depth != 10 {
		t.Fatal("lost redo")
	}
}

func TestRepairRebuildRetentionAndRecovery(t *testing.T) {
	s, id, top := staleSupportFixture(t)
	tab := s.ws.activeTab()
	rev, n, doc := tab.rev, len(tab.undo), tab.partDoc
	state := s.State()
	if !tab.partBuild.Retained || len(state.Bodies) == 0 || state.Kernel.Source != "retained" || len(state.RebuildIssues) < 2 || state.RebuildIssues[0].ID != id || state.RebuildIssues[1].BlockedBy != id {
		t.Fatalf("missing issue chain %+v %+v", state.Kernel, state.RebuildIssues)
	}
	path := filepath.Join(t.TempDir(), "invalid.stl")
	if err := s.ExportPath("stl", path); err == nil {
		t.Fatal("exported stale display")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("wrote stale output")
	}
	if s.MassProperties(1000).Error == "" {
		t.Fatal("measured stale display")
	}
	list, err := s.RepairOptions(id, "obsolete")
	if err != nil || len(list.Targets) == 0 {
		t.Fatalf("historical choices: %v", err)
	}
	req := RepairRequest{tab.id, tab.rev, id, map[string]string{"obsolete": top}, true}
	for _, to := range []string{"obsolete", "missing", tab.partDoc.Features[1].ID + ":cap_top"} {
		req.Replacements["obsolete"] = to
		if _, err := s.RepairReference(req); err == nil {
			t.Fatal("invalid target accepted", to)
		}
	}
	req.Replacements["obsolete"] = top
	report, err := s.RepairReference(req)
	if err != nil || report.Remaining != 0 || !report.Preview || report.Dependents == 0 || report.Volume <= 0 {
		t.Fatal(report, err)
	}
	if tab.rev != rev || tab.partDoc != doc || len(tab.undo) != n {
		t.Fatal("preview mutated document")
	}
	req.Preview = false
	if _, err := s.RepairReference(req); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RepairReference(req); err == nil {
		t.Fatal("stale request accepted")
	}
	if tab.rev != rev+1 || len(tab.undo) != n+1 || tab.partBuild.Retained || len(tab.partBuild.Issues) > 0 {
		t.Fatal("repair not committed once")
	}
	if s.Undo().Sketches[1].SupportError == "" || s.Redo().Sketches[1].SupportError != "" {
		t.Fatal("lost undo/redo")
	}
}
