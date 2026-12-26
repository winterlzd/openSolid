package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/winterlzd/openSolid/desktop/internal/cad"
)

// Poses are absolute. Dropping an intermediate playback frame is harmless,
// and dragging the playhead needs neither RPCs nor geometry allocation.
type MotionTrack struct {
	ID    string     `json:"id"`
	Poses []cad.Pose `json:"poses"`
}

type MotionPreview struct {
	DocID    string            `json:"docId"`
	Revision int               `json:"revision"`
	BodyRev  int               `json:"bodyRev"`
	Result   *cad.MotionResult `json:"result"`
	Tracks   []MotionTrack     `json:"tracks"`
}

// The build belongs to the tab. Copy only its occurrence paths, rigid
// offsets and instance transforms under the lock. Source is resolved once,
// against the private trial, never the live assembly.
type motionOccurrence struct {
	id, sourceID   string
	parent         int
	pattern, local cad.Pose
	source         *cad.AssemblyComponent
	first, world   cad.Pose
	track          int
	emit           bool
}

type motionScene struct {
	occurrences []motionOccurrence
	tracks      []MotionTrack
	count       int
}

func (s *motionScene) prepare(build *cad.AssemblyBuildResult, prefix string, parent int) {
	for _, r := range build.Roots {
		c := r.Comp
		if c == nil || c.Suppressed || c.Hidden {
			continue
		}
		id := prefix + c.ID
		o := motionOccurrence{id: id, sourceID: c.ID, parent: parent, pattern: cad.IdentityPose(), track: -1, emit: parent < 0 || r.SubBuild == nil}
		if r.IsPattern {
			o.sourceID = r.SourceID
			o.pattern = r.PatternTransform
		}
		at := len(s.occurrences)
		s.occurrences = append(s.occurrences, o)
		if r.SubBuild == nil {
			continue
		}
		if c.Flexible {
			s.prepare(r.SubBuild, id+"/", at)
			continue
		}
		for _, leaf := range r.SubBuild.Components {
			if leaf.Comp == nil || leaf.Comp.Suppressed || leaf.Comp.Hidden {
				continue
			}
			s.occurrences = append(s.occurrences, motionOccurrence{id: id + "/" + leaf.Comp.ID, parent: at, local: leaf.Comp.Pose, track: -1, emit: true})
		}
	}
}

func (s *motionScene) sample(i int, trial *cad.AssemblyDoc) error {
	for k := range s.occurrences {
		o := &s.occurrences[k]
		parent := cad.IdentityPose()
		if o.parent >= 0 {
			parent = s.occurrences[o.parent].world
		}
		if o.sourceID == "" {
			o.world = parent.Mul(o.local)
		} else {
			if i == 0 {
				doc := trial
				if o.parent >= 0 {
					doc = s.occurrences[o.parent].source.EmbeddedAssembly
				}
				if doc == nil {
					return fmt.Errorf("无法读取运动子装配 %s", o.id)
				}
				o.source = doc.Component(o.sourceID)
				if o.source == nil {
					return fmt.Errorf("无法读取运动零部件 %s", o.id)
				}
			}
			o.world = parent.Mul(o.pattern.Mul(o.source.Pose))
		}
		if !o.emit {
			continue
		}
		if i == 0 {
			o.first = o.world
			continue
		}
		if o.track < 0 {
			if o.world == o.first {
				continue
			}
			if (len(s.tracks)+1)*s.count > 40000 {
				return fmt.Errorf("运动位姿数据过多，请缩短时长或降低采样率")
			}
			poses := make([]cad.Pose, s.count)
			for j := 0; j < i; j++ {
				poses[j] = o.first
			}
			o.track = len(s.tracks)
			s.tracks = append(s.tracks, MotionTrack{ID: o.id, Poses: poses})
		}
		s.tracks[o.track].Poses[i] = o.world
	}
	return nil
}

type motionRun struct {
	tab     *docTab
	preview MotionPreview
	// Captured private poses only when explicitly applying a playhead frame.
	selected *cad.AssemblyDoc
}

func (r *motionRun) check(active *docTab) error {
	if active != r.tab || active.id != r.preview.DocID || active.rev != r.preview.Revision || active.bodyRev != r.preview.BodyRev || active.asmDrag != nil || active.explodeFactor != 0 {
		return fmt.Errorf("装配体已更改，请重新计算运动研究")
	}
	return nil
}

// Never hold the workspace lock over a solver loop or over CSV generation.
// The selected frame is captured along the actual path (including return
// strokes), not approximated by setting a final component quaternion.
func (s *Solid) runMotion(ctx context.Context, settings *cad.MotionStudy, docID string, revision int, wantScene bool, frame int) (*motionRun, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if docID != "" && docID != t.id || revision != 0 && revision != t.rev || t.asmDrag != nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("请结束拖动并重新打开当前装配的运动研究")
	}
	if t.explodeFactor != 0 {
		s.mu.Unlock()
		return nil, fmt.Errorf("请先收拢爆炸视图")
	}
	if settings == nil {
		settings = t.asmDoc.Study
	}
	if settings == nil {
		s.mu.Unlock()
		return nil, fmt.Errorf("当前装配尚未定义运动研究")
	}
	spec := settings.Clone()
	n, err := spec.Intervals()
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	if frame < -1 || frame > n {
		s.mu.Unlock()
		return nil, fmt.Errorf("请选择 0 到 %d 之间的帧", n)
	}
	if t.asmBuild == nil {
		s.rebuildTabLocked(t)
	}
	if !t.asmBuild.Solve.Converged || t.asmBuild.Solve.MaxResid > 1e-5 || t.asmBuild.TreeError != "" {
		s.mu.Unlock()
		return nil, fmt.Errorf("请先修复未求解的装配配合或子装配")
	}
	trial := t.asmDoc.MotionCopy()
	run := &motionRun{tab: t, preview: MotionPreview{DocID: t.id, Revision: t.rev, BodyRev: t.bodyRev}}
	scene := motionScene{count: n + 1}
	if wantScene {
		scene.prepare(t.asmBuild, "", -1)
	}
	s.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()
	guard := func() error {
		if err := ctx.Err(); err != nil {
			return err
		}
		s.mu.Lock()
		defer s.mu.Unlock()
		return run.check(s.ws.activeTab())
	}
	result, err := trial.SimulateMotion(ctx, spec, func(i int, d *cad.AssemblyDoc) error {
		if i%8 == 0 {
			if err := guard(); err != nil {
				return err
			}
		}
		if i == frame {
			run.selected = d.MotionCopy()
		}
		if wantScene {
			return scene.sample(i, d)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if err = guard(); err != nil {
		return nil, err
	}
	run.preview.Result = result
	run.preview.Tracks = scene.tracks
	return run, nil
}

// PreviewMotionStudy returns solved curves and only changed display poses.
func (s *Solid) PreviewMotionStudy(ctx context.Context, study cad.MotionStudy, docID string, revision int) (MotionPreview, error) {
	r, err := s.runMotion(ctx, &study, docID, revision, true, -1)
	if err != nil {
		return MotionPreview{}, err
	}
	return r.preview, nil
}

// SaveMotionStudy stores a single motor definition per assembly. frame=-1
// preserves the current pose. Applying a frame and saving is one undo step.
func (s *Solid) SaveMotionStudy(ctx context.Context, study cad.MotionStudy, frame int, docID string, revision int) (Snapshot, error) {
	r, err := s.runMotion(ctx, &study, docID, revision, false, frame)
	if err != nil {
		return Snapshot{}, err
	}
	s.mu.Lock()
	if err = r.check(s.ws.activeTab()); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t := r.tab
	label := "保存运动研究"
	var trial *cad.AssemblyDoc
	var build *cad.AssemblyBuildResult
	if r.selected != nil && frame > 0 {
		trial = cloneAssemblyDoc(t.asmDoc)
		if trial == nil {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("无法创建运动快照")
		}
		trial.ApplyMotion(r.selected)
		build = trial.Rebuild(s.ws)
		if !build.Solve.Converged || build.Solve.MaxResid > 1e-5 {
			s.mu.Unlock()
			return Snapshot{}, fmt.Errorf("当前帧重建后无法满足所有配合")
		}
		if err = trial.CheckModel(build); err != nil {
			s.mu.Unlock()
			return Snapshot{}, err
		}
		label = fmt.Sprintf("应用运动研究第 %d 帧", frame)
	} else if t.asmDoc.Study != nil && t.asmDoc.Study.Equal(study) {
		snap := s.snapshot(false)
		s.mu.Unlock()
		return snap, nil
	}
	if err = ctx.Err(); err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	t.pushUndo(label)
	if trial != nil {
		t.asmDoc, t.asmBuild = trial, build
		t.lastInterference = nil
		t.bodyRev++
	}
	saved := study.Clone()
	t.asmDoc.Study = &saved
	t.syncDirty()
	t.rev++
	t.last = "已" + label
	if trial != nil {
		s.propagateAssemblyUpdateLocked(t.id, t.path)
	}
	return s.unlockAndNotify(false), nil
}

// RemoveMotionStudy leaves the mechanism and its pose intact.
func (s *Solid) RemoveMotionStudy(docID string, revision int) (Snapshot, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	if docID != "" && docID != t.id || revision > 0 && t.rev != revision || t.asmDrag != nil || t.asmDoc.Study == nil {
		s.mu.Unlock()
		return Snapshot{}, fmt.Errorf("运动研究不存在或装配已更改")
	}
	t.pushUndo("删除运动研究")
	t.asmDoc.Study = nil
	t.syncDirty()
	t.rev++
	t.last = "已删除运动研究"
	return s.unlockAndNotify(false), nil
}

func (s *Solid) exportMotion(ctx context.Context, path string, settings *cad.MotionStudy, target exportTarget) error {
	if !strings.EqualFold(filepath.Ext(path), ".csv") {
		return fmt.Errorf("运动研究结果请保存为 .csv 文件")
	}
	run, err := s.runMotion(ctx, settings, target.id, target.rev, false, -1)
	if err != nil {
		return err
	}
	return stageFile(path, func(f *os.File) error { return run.preview.Result.WriteCSV(f) }, func(src, dst string) error {
		s.mu.Lock()
		defer s.mu.Unlock()
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := run.check(s.ws.activeTab()); err != nil {
			return err
		}
		return os.Rename(src, dst)
	})
}

// In a headless browser the bridge has no OS window for a file picker.
// Deliver the same CSV bytes to a browser download without exposing a path.
type MotionExport struct {
	Name string `json:"name"`
	Path string `json:"path,omitempty"`
	CSV  string `json:"csv,omitempty"`
}

// ExportMotionCSV can export a draft before committing any settings.
func (s *Solid) ExportMotionCSV(ctx context.Context, study cad.MotionStudy, docID string, revision int) (MotionExport, error) {
	s.mu.Lock()
	t, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return MotionExport{}, err
	}
	if docID != t.id || revision != t.rev {
		s.mu.Unlock()
		return MotionExport{}, fmt.Errorf("装配已更改，请重新计算")
	}
	name := strings.TrimSuffix(t.title(), ".osa") + "-运动研究.csv"
	s.mu.Unlock()
	save := saveDialogFunc
	if s.saveDialog != nil {
		save = s.saveDialog
	} else if !s.gui {
		run, err := s.runMotion(ctx, &study, docID, revision, false, -1)
		if err != nil {
			return MotionExport{}, err
		}
		var buf bytes.Buffer
		if err = run.preview.Result.WriteCSV(&buf); err != nil {
			return MotionExport{}, err
		}
		s.mu.Lock()
		err = run.check(s.ws.activeTab())
		s.mu.Unlock()
		if err != nil {
			return MotionExport{}, err
		}
		return MotionExport{Name: filepath.Base(name), CSV: buf.String()}, ctx.Err()
	}
	path, err := save(mygo.SaveDialogOptions{Parent: mygo.FocusedWindow(), Title: tr("导出运动研究结果"), DefaultPath: name, Filters: []mygo.FileFilter{{Name: tr("CSV 文件"), Extensions: []string{"csv"}}}})
	if err != nil || path == "" {
		return MotionExport{}, err
	}
	if filepath.Ext(path) == "" {
		path += ".csv"
	}
	if err = s.exportMotion(ctx, path, &study, exportTarget{id: docID, rev: revision}); err != nil {
		return MotionExport{}, err
	}
	return MotionExport{Name: filepath.Base(path), Path: path}, nil
}
