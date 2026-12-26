package main

import (
	"context"
	"fmt"

	"github.com/winterlzd/openSolid/desktop/internal/exchange"
)

// InferAssemblyFeatures creates a new tab. The source retains every saved
// mesh, including those for which a different analytic model was inferred.
func (s *Solid) InferAssemblyFeatures(docID string, revision int, only bool) (Snapshot, error) {
	return s.inferAssemblyFeatures(context.Background(), docID, revision, only)
}

func (s *Solid) inferAssemblyFeatures(ctx context.Context, docID string, revision int, only bool) (out Snapshot, resultErr error) {
	progress := s.startProgress("推断特征", "正在检查截面并验证实体…")
	defer progress.finishFrame(&out, &resultErr)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	progress.allowCancel(cancel)
	s.mu.Lock()
	source, err := s.requireAssemblyTab()
	if err != nil {
		s.mu.Unlock()
		return Snapshot{}, err
	}
	conflict := fmt.Errorf("装配体已切换或修改，请重新推断特征")
	if source.id != docID || source.rev != revision {
		s.mu.Unlock()
		return Snapshot{}, conflict
	}
	cp, err := source.asmDoc.Checkpoint()
	s.mu.Unlock()
	if err != nil {
		return Snapshot{}, err
	}
	doc, count, err := exchange.InferAssemblyFeatures(ctx, cp, only)
	if err != nil {
		return Snapshot{}, err
	}
	if only {
		doc.Title += "-仅推断件"
	} else {
		doc.Title += "-推断副本"
	}
	build := doc.Rebuild(nil)
	if err = doc.CheckModel(build); err != nil {
		return Snapshot{}, err
	}
	if only {
		if _, err = doc.ExactAssembly(build); err != nil {
			return Snapshot{}, err
		}
	}
	s.mu.Lock()
	if ctx.Err() != nil {
		s.mu.Unlock()
		return Snapshot{}, ctx.Err()
	}
	if s.ws.activeTab() != source || source.rev != revision {
		s.mu.Unlock()
		return Snapshot{}, conflict
	}
	s.ws.asmSeq++
	t := s.ws.assemblyTab(doc, "", nil, build)
	t.dirty = true
	t.last = fmt.Sprintf("副本中有 %d 个推断实例，尺寸由缓存网格推断，请核对后使用", count)
	if only {
		t.last += " · 仅包含推断件"
	}
	s.attachOpenedTabLocked(t)
	return s.unlockAndNotify(false), nil
}
