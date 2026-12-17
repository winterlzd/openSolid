package cad

import (
	"fmt"
	"slices"
)

// RebuildIssue identifies both the broken node and its nearest broken parent.
// It deliberately contains no geometry. The caller can query Impact by ID.
type RebuildIssue struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Message   string `json:"message"`
	BlockedBy string `json:"blockedBy,omitempty"`
}

func (i RebuildIssue) Error() string {
	if i.ID == "" {
		return i.Message
	}
	return fmt.Sprintf("%s（%s）重建失败，%s", i.Name, i.ID, i.Message)
}

// Explicit dependency edges also pass through datums, projected sketches and
// curves. Never evaluate a child against stale geometry from a failed parent.
func (g historyGraph) blockChildren(id string, blocked map[string]string) {
	root := g.find(id)
	if root == nil {
		return
	}
	queue := slices.Clone(root.Children)
	for i := 0; i < len(queue); i++ {
		key := queue[i]
		if key == id || blocked[key] != "" {
			continue
		}
		blocked[key] = id
		if node := g.find(key); node != nil {
			queue = append(queue, node.Children...)
		}
	}
}

func (d *Document) collectIssues(b *BuildResult) {
	g := d.historyGraph(b)
	// Dependency failures are reported in document order, with root causes
	// ahead of blocked nodes. Use breadth first search to avoid recursion.
	for _, n := range g.nodes {
		if n.Problem == "" || n.Suppressed || b.RolledBack[n.ID] {
			continue
		}
		issue := RebuildIssue{ID: n.ID, Kind: n.Kind, Name: n.Name, Message: n.Problem}
		seen := map[string]bool{n.ID: true}
		queue := slices.Clone(n.Parents)
		for i := 0; i < len(queue); i++ {
			id := queue[i]
			if seen[id] {
				continue
			}
			seen[id] = true
			p := g.find(id)
			if p == nil {
				continue
			}
			if p.Problem != "" || p.Suppressed || b.RolledBack[id] {
				issue.BlockedBy = id
				break
			}
			queue = append(queue, p.Parents...)
		}
		b.Issues = append(b.Issues, issue)
	}
	if len(b.Issues) == 0 && b.Error != "" {
		b.Issues = append(b.Issues, RebuildIssue{Kind: "model", Message: b.Error})
	}
	slices.SortStableFunc(b.Issues, func(a, b RebuildIssue) int {
		if (a.BlockedBy == "") == (b.BlockedBy == "") {
			return 0
		}
		if a.BlockedBy == "" {
			return -1
		}
		return 1
	})
}

// A repair can be made in several steps; an unrelated pre-existing error
// must not prevent progress or be mistaken for a new failure.
func (b *BuildResult) CheckRebuildChanges(before *BuildResult) error {
	if b == nil {
		return fmt.Errorf("缺少重建结果")
	}
	known := map[string]bool{}
	if before != nil {
		for _, i := range before.Issues {
			known[i.Kind+"\x00"+i.ID] = true
		}
	}
	for _, i := range b.Issues {
		if !known[i.Kind+"\x00"+i.ID] {
			return i
		}
	}
	if b.Error != "" && (before == nil || before.Error == "") {
		return fmt.Errorf("%s", b.Error)
	}
	return nil
}

// Retain the last good geometry for display only. Keep the failed attempt's
// diagnostics so that invalid references cannot be measured or exported.
func (b *BuildResult) RetainDisplay(last *BuildResult, reason string) {
	b.Error = reason
	b.cache = nil
	b.checkpoint = nil
	b.olderCheckpoints = nil
	b.Retained = false
	if last == nil {
		return
	}
	b.Retained = true
	b.Bodies, b.BodyTess, b.Surfaces = last.Bodies, last.BodyTess, last.Surfaces
	b.Effects, b.Ops, b.Volume = last.Effects, last.Ops, last.ReportedVolume()
	b.Kernel = KernelStatus{Source: "retained", Required: last.Kernel.Required, Reason: reason}
}
