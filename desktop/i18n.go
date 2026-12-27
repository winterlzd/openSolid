package main

import (
	_ "embed"
	"encoding/json"
	"sync/atomic"

	"github.com/egoist/mygo"
	_ "github.com/egoist/mygo/locales/ja"
	_ "github.com/egoist/mygo/locales/zh-Hans"
)

//go:embed src/translations.json
var messageData []byte

// Chinese source strings map to [English, Japanese], shared with src/i18n.ts.
var messages map[string][2]string
var uiLanguage atomic.Int32

func init() {
	if err := json.Unmarshal(messageData, &messages); err != nil {
		panic(err)
	}
}

func currentLanguage() string {
	return [...]string{"zh-CN", "en", "ja"}[uiLanguage.Load()]
}

func languageIndex(language string) int32 {
	switch language {
	case "en":
		return 1
	case "ja":
		return 2
	default:
		return 0
	}
}

func tr(source string) string {
	if lang := uiLanguage.Load(); lang != 0 {
		if translated := messages[source][lang-1]; translated != "" {
			return translated
		}
	}
	return source
}

// Keep the source labels so switching back to Chinese is lossless. Updating
// in place preserves menu roles, shortcuts, checkmarks and enabled states.
func menuSources(items []*mygo.MenuItem) map[*mygo.MenuItem]menuLabel {
	labels := make(map[*mygo.MenuItem]menuLabel)
	var collect func([]*mygo.MenuItem)
	collect = func(items []*mygo.MenuItem) {
		for _, item := range items {
			if item.Role != "" {
				continue
			}
			if item.Label != "" {
				labels[item] = menuLabel{source: item.Label}
			}
			collect(item.Submenu)
		}
	}
	collect(items)
	return labels
}

func (s *nativeWorkspace) setLanguage(language string) {
	lang := languageIndex(language)
	if uiLanguage.Swap(lang) != lang {
		appReg.mu.Lock()
		for item, source := range appReg.menuLabels {
			item.SetLabel(source.localized())
		}
		appReg.mu.Unlock()
	}
	// Standard roles such as Window, Minimize and Close are localized by
	// MyGo itself. Match them to the language the user chose in openSolid.
	if s.window != nil && mygo.App.Locale() != currentLanguage() {
		mygo.App.SetLocale(currentLanguage())
	}
	// Refresh this window's localized controls independently of the global
	// menu. The canvas stays mounted and retains the active editing session.
	if s.language != lang {
		s.language = lang
		catalog := *s.catalog.Peek()
		s.catalog.Set(&catalog)
	}
}

type menuLabel struct{ source, action string }

func (label menuLabel) localized() string {
	if label.action == "" {
		return tr(label.source)
	}
	return tr(label.source) + " " + tr(label.action)
}

func setMenuLabel(item *mygo.MenuItem, source, action string) {
	appReg.mu.Lock()
	defer appReg.mu.Unlock()
	label := menuLabel{source, action}
	if appReg.menuLabels != nil {
		appReg.menuLabels[item] = label
	}
	item.SetLabel(label.localized())
}
