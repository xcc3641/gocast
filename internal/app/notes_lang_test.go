package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

func TestPortLanguage(t *testing.T) {
	for _, c := range []struct {
		name string
		do   func(nt *notesTest)
	}{
		{"plain", func(nt *notesTest) {}},
		{"browse", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyP) }},
		{"none", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyP); nt.tt.Type("zzz"); nt.frame() }},
		{"menu", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyK) }},
		{"find", func(nt *notesTest) { nt.key(ui.Cmd, ui.KeyF) }},
		{"toc", func(nt *notesTest) {
			nt.pageReport(NotesReport{Key: nt.cur.key, Heads: []NotesHead{{1, "A"}, {2, ""}}, Current: 1})
			nt.openToc()
		}},
		{"banner", func(nt *notesTest) { nt.cur.failed = true; nt.redraw() }},
		{"notice", func(nt *notesTest) { nt.togglePin(nt.cur.id) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			nt := notesTester(t, "one", "two")
			nt.withPage(t)
			el := nt.toc.ed
			c.do(nt)
			nt.frame()
			nt.tt.SetLocale("zh-Hans")
			nt.frame()
			if nt.toc.ed != el || !el.Valid() {
				t.Error("language: the page's element was remade")
			}
			nt.tt.SetDark(true)
			nt.tt.SetPreferences(ui.Preferences{HighContrast: true})
			nt.frame()
			if c.name != "x" && nt.toc.ed != el && el.Valid() {
				t.Error("contrast: remade")
			}
			for _, s := range nt.tt.Texts() {
				t.Log(s)
			}
			nt.tt.SetLocale("")
			_ = locales.NotesNewTip
		})
	}
}
