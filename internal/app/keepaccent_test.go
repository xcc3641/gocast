package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
)

// The lists whose keys a search field takes while it keeps the focus show
// their chosen row in Gocast's own selection whether or not the list has
// the focus, never in MyGo's gray of a list without it (MyGo 0.11): the
// search results, the clipboard history, the notes' browse list and the
// shortcuts in Settings.
func TestKeyedListsKeepAccent(t *testing.T) {
	l, tt := panelTester(t)
	l.enterSearch(time.Now())
	tt.SetWindowHidden(false)
	tt.Frame()
	if !l.list.KeepAccent {
		t.Error("search results: no KeepAccent")
	}

	l, _, _ = clipImageFileView(t, "en", false)
	if len(l.clip.rows) == 0 || !l.clip.list.KeepAccent {
		t.Errorf("clipboard history: %d rows, KeepAccent %v", len(l.clip.rows), l.clip.list.KeepAccent)
	}

	nt := notesTester(t, "Groceries\n- milk\n", "Trip\nbook the train\n")
	nt.key(ui.Cmd, ui.KeyP)
	if !nt.browse.open || !nt.browse.list.KeepAccent {
		t.Errorf("notes' browse list: open %v, KeepAccent %v", nt.browse.open, nt.browse.list.KeepAccent)
	}

	p, _, _ := hotkeyPrefs(t, "en")
	if !p.hk.list.KeepAccent {
		t.Error("Settings' shortcuts: no KeepAccent")
	}
}
