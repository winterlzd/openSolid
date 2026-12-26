package main

import (
	"strings"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Rank exact labels ahead of partial matches and aliases. A disabled first
// result must not redirect Enter to a different (enabled) command.
type nativeSearchResult struct {
	id, text string
}

func nativeSearch(catalog *commandCatalog, docType, query string) []nativeSearchResult {
	q := strings.ToLower(strings.TrimSpace(query))
	var buckets [5][]nativeSearchResult
	seen := map[string]bool{}
	add := func(tab string, cmd commandSpec) {
		if cmd.ID == "" || seen[cmd.ID] {
			return
		}
		seen[cmd.ID] = true
		label, id := strings.ToLower(tr(cmd.Label)), strings.ToLower(cmd.ID)
		rank := 0
		switch {
		case q == "" || label == q || id == q:
		case strings.HasPrefix(label, q):
			rank = 1
		case strings.Contains(label, q):
			rank = 2
		case strings.Contains(id, q):
			rank = 3
		case strings.Contains(strings.ToLower(cmd.Label+" "+cmd.Keywords+" "+cmd.Hint), q):
			rank = 4
		default:
			return
		}
		buckets[rank] = append(buckets[rank], nativeSearchResult{cmd.ID, tr(catalog.Labels[tab]) + "  ·  " + tr(cmd.Label)})
	}
	for _, tab := range nativeCommandTabs(docType) {
		for _, group := range catalog.Groups[tab] {
			for _, item := range group.Items {
				if len(item.Stack) == 0 {
					add(tab, item)
				}
				for _, nested := range item.Stack {
					add(tab, nested)
				}
			}
		}
	}
	var results []nativeSearchResult
	for _, bucket := range buckets {
		results = append(results, bucket...)
	}
	return results
}

func (s *nativeWorkspace) searchCommands() {
	activate := func(id string) {
		if s.state.Peek().Disabled[id] != "" {
			return
		}
		s.searchOpen.Set(false)
		s.run(id)
	}
	ui.TextInput(s.query).Placeholder(tr("搜索命令…")).OnSubmit(func() {
		if strings.TrimSpace(s.query.Peek()) == "" {
			return
		}
		items := nativeSearch(s.catalog.Peek(), s.state.Peek().DocType, s.query.Peek())
		if len(items) > 0 {
			activate(items[0].id)
		}
	}).AutoFocus()
	// The list depends on the document kind, not on a new camera, hover
	// or preview in the same document. React to availability in place.
	type searchKey struct {
		catalog    *commandCatalog
		doc, query string
	}
	ui.ScrollView().Style(style.Grow(1), style.MinHeight(0)).Children(func() {
		ui.DynamicOn(func() searchKey {
			return searchKey{s.catalog.Get(), s.state.Get().DocType, s.query.Get()}
		}, func(key searchKey) {
			items := nativeSearch(key.catalog, key.doc, key.query)
			if len(items) == 0 {
				ui.Text(tr("没有匹配的命令"))
			}
			for i, a := range items {
				reason := func() string { return tr(s.state.Get().Disabled[a.id]) }
				ui.Button(a.text).Disabled(func() bool { return reason() != "" }).Tooltip(reason).
					OnClick(func() { activate(a.id) })
				if i == 0 && strings.TrimSpace(key.query) != "" {
					ui.Show(func() bool { return reason() != "" }, func() { ui.Text(reason) })
				}
			}
		})
	})
}
