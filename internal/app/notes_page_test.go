package app

import (
	"github.com/egoist/mygo/ui"
	"gocast/locales"
	"testing"
	"time"
)

func TestPortPageTakesPointer(t *testing.T) {
	for _, reduce := range []bool{false, true} {
		for _, how := range []string{"hold", "browse", "menu", "toc", "dashes", "notice", "find", "rowclick"} {
			nt := notesTester(t, "one\n", "two\n")
			nt.tt.SetReduceMotion(reduce)
			nt.withPage(t)
			nt.pageReport(NotesReport{Key: nt.cur.key, Heads: []NotesHead{{1, "A"}, {2, "B"}}, Current: 1})
			nt.frame()
			at := ui.Point{X: 280, Y: 400}
			takes := func(p ui.Point) bool { return nt.tt.WebViewAt(p) != nil }
			settle := func() { nt.frame(); nt.tt.Advance(time.Second); nt.frame() }
			want := func(p ui.Point, w bool, s string) {
				t.Helper()
				if takes(p) != w {
					t.Errorf("reduce %v, %s: %s: page takes %v at %v", reduce, how, s, !w, p)
				}
			}
			want(at, true, "before")
			switch how {
			case "hold":
				nt.hold()
				nt.redraw()
				settle()
				want(at, false, "on")
				nt.fire()
				want(at, true, "off")
			case "browse", "menu":
				k := ui.KeyP
				if how == "menu" {
					k = ui.KeyK
				}
				nt.key(ui.Cmd, k)
				settle()
				want(at, false, "on")
				nt.key(0, ui.KeyEscape)
				want(at, true, "off at once")
				settle()
				want(ui.Point{X: 400, Y: 120}, true, "under the card")
			case "toc":
				nt.tt.Click(locales.NotesContentsLabel(2))
				settle()
				want(at, false, "on")
				want(ui.Point{X: 500, Y: 80}, false, "card")
				nt.tt.ClickAt(at)
				nt.frame()
				want(at, true, "off")
				settle()
				want(ui.Point{X: 500, Y: 80}, true, "under the card")
			case "dashes":
				z, _ := nt.tt.AccessNamed(locales.NotesContentsLabel(2))
				p := z.Bounds.Center()
				want(p, false, "dashes")
				nt.typ("x")
				settle()
				want(p, true, "dashes hidden")
			case "notice":
				p := ui.Point{X: 40, Y: 414}
				want(p, true, "none")
				nt.togglePin(nt.cur.id)
				settle()
				t.Log("notice: page takes", takes(p))
				nt.fire()
				settle()
				want(p, true, "gone")
			case "find":
				p := ui.Point{X: 100, Y: 70}
				nt.key(ui.Cmd, ui.KeyF)
				settle()
				want(p, false, "bar")
				nt.key(0, ui.KeyEscape)
				settle()
				want(p, true, "bar gone")
			case "rowclick":
				nt.key(ui.Cmd, ui.KeyP)
				nt.tt.Click(nt.rowLabel(t, noteID(1)))
				settle()
				want(at, false, "held")
				nt.fire()
				want(at, true, "let go")
				want(ui.Point{X: 200, Y: 120}, true, "under the card")
			}
		}
	}
}

func TestNotesFocusWaitsForThePage(t *testing.T) {
	// Opened as Gocast opens, as gocast note open does, the page still
	// loading: the text takes the focus once it is ready. It never did.
	nt := notesTester(t, "one")
	nt.pageLoaded = false
	nt.withPage(t)
	nt.events = nil
	nt.hide()
	nt.open(notesShow)
	nt.frame()
	if nt.shown || nt.last(notesFocusEvent.Name()) != nil {
		t.Fatal("shown or focused before the page is there")
	}
	nt.pageReady()
	nt.frame()
	if !nt.shown {
		t.Fatal("not shown with the page there")
	}
	if s, ok := nt.last(notesShowEvent.Name()).(pageShow); !ok || !s.Focus {
		t.Errorf("shown without the focus: %+v", s)
	}
	if nt.last(notesFocusEvent.Name()) == nil {
		t.Error("the page did not get the focus")
	}
	nt.events = nil
	nt.redraw()
	nt.frame()
	if nt.last(notesFocusEvent.Name()) != nil {
		t.Error("focused again")
	}
}

// A page that takes too long, or never comes, keeps the window from showing
// for a moment only, and once; hidden meanwhile, it does not show.
func TestNotesShowWithoutThePage(t *testing.T) {
	nt := notesTester(t, "one")
	nt.pageLoaded = false
	nt.withPage(t)
	nt.hide()
	nt.open(notesShow)
	nt.open(notesShow)
	wait := *nt.timers[len(nt.timers)-1]
	nt.hide()
	if *nt.timers[len(nt.timers)-1] != nil {
		t.Error("hidden, it still waits to show")
	}
	nt.open(notesShow)
	if nt.shown {
		t.Fatal("shown at once")
	}
	wait()
	if !nt.shown {
		t.Fatal("not shown though it waited")
	}
	nt.hide()
	nt.open(notesShow)
	if !nt.shown {
		t.Error("it waits again")
	}
	nt.pageReady()
	nt.frame()
	if nt.last(notesFocusEvent.Name()) == nil {
		t.Error("the page did not get the focus as it came")
	}
}
