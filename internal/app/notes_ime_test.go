package app

import (
	"testing"

	"github.com/egoist/mygo/ui"
)

// While the input method composes, Return, the arrows and Esc are its own.
func TestPortComposing(t *testing.T) {
	for _, k := range []ui.Key{ui.KeyEnter, ui.KeyDown, ui.KeyEscape} {
		nt := notesTester(t, "one\n", "two\n")
		nt.key(ui.Cmd, ui.KeyP)
		nt.tt.Compose("o", 1)
		cur, chosen := nt.cur, nt.browse.chosen
		nt.key(0, k)
		if !nt.browse.open || nt.cur != cur || nt.browse.chosen != chosen {
			t.Errorf("Browse Notes, key %v: open %v, chosen %d (was %d)", k, nt.browse.open, nt.browse.chosen, chosen)
		}
		nt = notesTester(t, "one\n", "two\n")
		nt.key(ui.Cmd, ui.KeyK)
		nt.tt.Compose("n", 1)
		nt.key(0, k)
		if !nt.menu.open || nt.menu.chosen != 0 {
			t.Errorf("the actions menu, key %v: open %v, chosen %d", k, nt.menu.open, nt.menu.chosen)
		}
		nt = notesTester(t, "one\n", "two\n")
		nt.key(ui.Cmd, ui.KeyF)
		nt.tt.Compose("n", 1)
		nt.key(0, k)
		if !nt.find.open {
			t.Errorf("find, key %v: closed", k)
		}
	}
}
