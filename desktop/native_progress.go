package main

import (
	"fmt"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

// All fields except the published diagnostic snapshot belong to the window
// thread. Workers only post messages, including while holding the CAD lock.
type progressInfo struct {
	cancel     *progressCancel
	Cancelable bool   `json:"cancelable,omitempty"`
	Operation  string `json:"operation"`
	Stage      string `json:"stage"`
	Current    int    `json:"current,omitempty"`
	Total      int    `json:"total,omitempty"`
	System     bool   `json:"system"`
}

// Each callback holds the cancellation function of one private trial. Never
// resolve a later active document when a platform control sends its action.
type progressCancel struct{ request func() }

var progressCancels sync.Map // native panel handle -> *progressCancel

func setProgressCancel(handle uintptr, action *progressCancel) {
	if action == nil {
		progressCancels.Delete(handle)
	} else {
		progressCancels.Store(handle, action)
	}
}

func requestProgressCancel(handle uintptr) {
	if action, ok := progressCancels.Load(handle); ok {
		action.(*progressCancel).request()
	}
}

func (i progressInfo) detail() string {
	if i.Total > 0 {
		return fmt.Sprintf("%s %d / %d", i.Stage, i.Current, i.Total)
	}
	return i.Stage
}

type progressPanel interface {
	update(title, detail string)
	close()
}

type windowProgress struct {
	post     func(func())
	show     func() progressPanel
	jobs     []*progressJob
	panel    progressPanel
	fallback *ui.Signal[*progressInfo]
	visible  atomic.Pointer[progressInfo]
	closed   bool
	frame    uint64
	docID    string
	revision int
}

type progressJob struct {
	host       *windowProgress
	info       progressInfo
	ready      bool
	timer      *time.Timer
	expiry     *time.Timer
	startFrame uint64
	docID      string
	revision   int
}

func (s *nativeWorkspace) attachProgress(w *mygo.Window) {
	h := &s.progress
	h.post = w.Update
	h.show = func() progressPanel { return systemProgress(w.NativeHandle()) }
	w.OnClosed(h.shutdown)
}

// Headless services never call the window system. Capture the owner once,
// before a progress sheet can change the focused native window.
func (s *Solid) activeProgress() *windowProgress {
	appReg.mu.Lock()
	attached := appReg.svc == s && len(appReg.windows) != 0
	appReg.mu.Unlock()
	if attached {
		if v, ok := workspaces.Load(activeWindow()); ok {
			return &v.(*nativeWorkspace).progress
		}
	}
	return nil
}

func (s *Solid) startProgress(operation, stage string) *progressJob {
	if h := s.activeProgress(); h != nil {
		return h.begin(operation, stage)
	}
	return nil
}

func (h *windowProgress) begin(operation, stage string) *progressJob {
	j := &progressJob{host: h, info: progressInfo{Operation: operation, Stage: stage}}
	h.post(func() {
		if h.closed {
			return
		}
		j.startFrame = h.frame
		h.jobs = append(h.jobs, j)
		// Avoid flashing the sheet for quick operations and validation errors.
		j.timer = time.AfterFunc(150*time.Millisecond, func() { h.post(j.reveal) })
	})
	return j
}

func (j *progressJob) reveal() {
	if !slices.Contains(j.host.jobs, j) {
		return
	}
	j.ready = true
	j.host.refresh()
}

func (j *progressJob) stage(text string) { j.item(text, 0, 0) }

func (j *progressJob) allowCancel(cancel func()) {
	if j == nil {
		return
	}
	j.host.post(func() {
		if !slices.Contains(j.host.jobs, j) {
			return
		}
		j.info.cancel = &progressCancel{cancel}
		j.info.Cancelable = true
		j.host.refresh()
	})
}

func (j *progressJob) item(text string, current, total int) {
	if j == nil {
		return
	}
	j.host.post(func() {
		if !slices.Contains(j.host.jobs, j) {
			return
		}
		j.info.Stage, j.info.Current, j.info.Total = text, current, total
		j.host.refresh()
	})
}

func (j *progressJob) view(current, total int) { j.item("正在投影视图", current, total) }

func (j *progressJob) finish() { j.complete("", 0) }
func (j *progressJob) finishFrame(out *Snapshot, err *error) {
	if *err != nil {
		j.finish()
		return
	}
	j.complete(out.DocID, out.Revision)
}

// Keep the bar running through IPC decoding, scene installation and the
// first canvas frame. A hidden or crashed canvas must not strand a sheet.
func (j *progressJob) complete(docID string, revision int) {
	if j == nil {
		return
	}
	h := j.host
	h.post(func() {
		if !slices.Contains(h.jobs, j) {
			return
		}
		if docID == "" || (h.frame > j.startFrame && h.docID == docID && h.revision >= revision) {
			h.remove(j)
			return
		}
		j.docID, j.revision = docID, revision
		j.info.cancel, j.info.Cancelable = nil, false
		j.info.Stage, j.info.Current, j.info.Total = "正在显示文档…", 0, 0
		h.refresh()
		j.expiry = time.AfterFunc(5*time.Second, func() { h.post(func() { h.remove(j) }) })
	})
}

func (h *windowProgress) presented(docID string, revision int) {
	h.frame++
	h.docID, h.revision = docID, revision
	for i := len(h.jobs) - 1; i >= 0; i-- {
		j := h.jobs[i]
		if j.docID != "" && j.docID == docID && revision >= j.revision {
			h.remove(j)
		}
	}
}

func (j *progressJob) stopTimers() {
	j.timer.Stop()
	if j.expiry != nil {
		j.expiry.Stop()
	}
}

func (h *windowProgress) remove(j *progressJob) {
	if idx := slices.Index(h.jobs, j); idx >= 0 {
		j.stopTimers()
		h.jobs = slices.Delete(h.jobs, idx, idx+1)
		h.refresh()
	}
}

func (h *windowProgress) shutdown() {
	h.closed = true
	for _, j := range h.jobs {
		if j.info.cancel != nil {
			j.info.cancel.request()
		}
		j.stopTimers()
	}
	h.jobs = nil
	h.refresh()
}

func (h *windowProgress) refresh() {
	for i := len(h.jobs) - 1; i >= 0; i-- {
		j := h.jobs[i]
		if !j.ready {
			continue
		}
		info := j.info
		info.Operation, info.Stage = tr(info.Operation), tr(info.Stage)
		if h.panel == nil && h.visible.Load() == nil {
			h.panel = h.show()
		}
		info.System = h.panel != nil
		if prev := h.visible.Load(); prev != nil && *prev == info {
			return
		}
		if h.panel != nil {
			if panel, ok := h.panel.(interface{ setCancel(*progressCancel) }); ok {
				panel.setCancel(info.cancel)
			}
			h.panel.update(info.Operation, info.detail())
		} else {
			h.fallback.Set(&info)
		}
		h.visible.Store(&info)
		return
	}
	if h.panel != nil {
		h.panel.close()
		h.panel = nil
	}
	h.fallback.Set(nil)
	h.visible.Store(nil)
}
