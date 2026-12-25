package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/locales"
)

// withPage gives the window a page that takes the pointer as the web
// view does, and returns a point on it.
func (nt *notesTest) withPage(t *testing.T) (x, y float32) {
	t.Helper()
	nt.testPage = &ui.TestWebView{}
	nt.redraw()
	nt.frame()
	x, y = notesWidth/2, notesHeight-60
	if nt.tt.WebViewAt(ui.Point{X: x, Y: y}) == nil {
		t.Fatal("the page takes no pointer")
	}
	return x, y
}

// rowLabel is the label of the row of the note id in Browse Notes.
func (nt *notesTest) rowLabel(t *testing.T, id string) string {
	t.Helper()
	for _, r := range nt.browse.rows {
		if r.m.Note.ID == id {
			return nt.browseLabel(r)
		}
	}
	t.Fatalf("no row of %s", id)
	return ""
}

// rowIDs are the notes of Browse Notes' rows, in order.
func (nt *notesTest) rowIDs() []string {
	var ids []string
	for _, r := range nt.browse.rows {
		ids = append(ids, r.m.Note.ID)
	}
	return ids
}

func TestNotesBrowseClickOpens(t *testing.T) {
	// A click on a row of Browse Notes opens its note, the card closed;
	// a press dragged off the row opens nothing (design.md 11.6). A double
	// click was needed before.
	nt := notesTester(t, "one\n", "two\n", "three\n")
	nt.key(ui.Cmd, ui.KeyP)
	if err := nt.tt.Click(nt.rowLabel(t, noteID(1))); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if nt.browse.open || nt.cur.id != noteID(1) {
		t.Fatalf("open %v, showing %q", nt.browse.open, nt.cur.id)
	}
	nt.key(ui.Cmd, ui.KeyP)
	row, _ := nt.tt.AccessNamed(nt.rowLabel(t, noteID(2)))
	nt.tt.Press(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + row.Bounds.H/2}, 0)
	nt.tt.MoveTo(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + row.Bounds.H + 60})
	nt.tt.Release(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + row.Bounds.H + 60})
	nt.frame()
	if !nt.browse.open || nt.cur.id != noteID(1) {
		t.Errorf("dragged off: open %v, showing %q", nt.browse.open, nt.cur.id)
	}
}

func TestNotesCardsClickOutside(t *testing.T) {
	// A card open, the page under it takes no pointer: a press anywhere
	// outside the card, of either button, on the page or the top bar,
	// closes it and does nothing else; the top bar's buttons act
	// (design.md 11.6, 11.7). The page took the click before, the card
	// staying open.
	nt := notesTester(t, "one\n", "two\n")
	x, y := nt.withPage(t)
	nt.key(ui.Cmd, ui.KeyP)
	if nt.tt.WebViewAt(ui.Point{X: x, Y: y}) != nil {
		t.Fatal("the page takes the pointer under Browse Notes")
	}
	nt.tt.ClickAt(ui.Point{X: x, Y: y})
	nt.frame()
	if nt.browse.open || nt.cur.id != noteID(0) {
		t.Fatalf("open %v, showing %q", nt.browse.open, nt.cur.id)
	}
	if nt.tt.WebViewAt(ui.Point{X: x, Y: y}) == nil {
		t.Error("the page takes no pointer once the card closed")
	}
	nt.key(ui.Cmd, ui.KeyK)
	nt.tt.RightClickAt(ui.Point{X: x, Y: y})
	nt.frame()
	if nt.menu.open || nt.tt.Menu() != nil {
		t.Errorf("right-click: menu open %v, context menu %q", nt.menu.open, nt.tt.Menu())
	}
	nt.key(ui.Cmd, ui.KeyP)
	nt.tt.ClickAt(ui.Point{X: 30, Y: notesBarHeight / 2}) // the top bar, left of the title
	nt.frame()
	if nt.browse.open {
		t.Error("open after a press on the top bar")
	}
	// The buttons: Actions opens the menu over Browse Notes, and closes
	// it; New closes the card for a new note.
	nt.key(ui.Cmd, ui.KeyP)
	if err := nt.tt.Click(locales.FooterActions()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if nt.browse.open || !nt.menu.open {
		t.Fatalf("Actions: browse %v, menu %v", nt.browse.open, nt.menu.open)
	}
	nt.tt.Click(locales.FooterActions())
	nt.frame()
	if nt.menu.open {
		t.Error("Actions again: the menu stays")
	}
	nt.key(ui.Cmd, ui.KeyP)
	if err := nt.tt.Click(locales.NotesNewTip()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if nt.browse.open || nt.cur.id != "" {
		t.Errorf("New: open %v, showing %q", nt.browse.open, nt.cur.id)
	}
}

func TestNotesContentsClickOutside(t *testing.T) {
	// The contents' card opened by a click, a press on the page closes it,
	// and the page does not take it, as a menu; opened as the pointer
	// rests on the dashes, the page keeps its clicks and scrolling
	// (design.md 11.4a).
	nt := notesTester(t, "# A\n## B\n")
	x, y := nt.withPage(t)
	nt.pageReport(NotesReport{Key: nt.cur.key, Heads: []NotesHead{{Level: 1, Text: "A"}, {Level: 2, Text: "B"}}, Current: 0})
	nt.openToc() // as the pointer rests
	nt.frame()
	if !nt.toc.open || nt.tt.WebViewAt(ui.Point{X: x, Y: y}) == nil {
		t.Fatalf("opened resting: open %v, the page under it %v", nt.toc.open, nt.tt.WebViewAt(ui.Point{X: x, Y: y}))
	}
	nt.closeToc()
	nt.redraw()
	nt.frame()
	nt.tt.Advance(time.Second) // the card's fade out
	nt.frame()
	if err := nt.tt.Click(locales.NotesContentsLabel(2)); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if !nt.toc.open || nt.tt.WebViewAt(ui.Point{X: x, Y: y}) != nil {
		t.Fatalf("opened by a click: open %v, the page under it %v", nt.toc.open, nt.tt.WebViewAt(ui.Point{X: x, Y: y}))
	}
	nt.tt.ClickAt(ui.Point{X: x, Y: y})
	nt.frame()
	if nt.toc.open {
		t.Error("the contents stay open")
	}
}

func TestNotesBrowseRowMenu(t *testing.T) {
	// A right-click on a row chooses it, and its menu acts on its note,
	// the card staying: pinning moves the row and the choice with it,
	// deleting chooses the row after it (copy.md 16.4a, design.md 11.6).
	trash := useFakeTrash(t)
	nt := notesTester(t, "one\n", "two\n", "three\n")
	nt.key(ui.Cmd, ui.KeyP)
	if err := nt.tt.RightClick(nt.rowLabel(t, noteID(2))); err != nil {
		t.Fatal(err)
	}
	want := []string{locales.NotesPin(), locales.NotesCopyMarkdown(), "-", locales.NotesDelete()}
	if got := nt.tt.Menu(); !slices.Equal(got, want) {
		t.Errorf("menu %q, want %q", got, want)
	}
	if nt.browse.chosenID() != noteID(2) {
		t.Errorf("chosen %q, want the row right-clicked", nt.browse.chosenID())
	}
	if err := nt.tt.ChooseMenuItem(locales.NotesPin()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if !nt.store.Pinned(noteID(2)) || !nt.browse.open || nt.browse.chosenID() != noteID(2) {
		t.Fatalf("pinned %v, open %v, chosen %q", nt.store.Pinned(noteID(2)), nt.browse.open, nt.browse.chosenID())
	}
	if ids := nt.rowIDs(); !slices.Equal(ids, []string{noteID(2), noteID(0), noteID(1)}) {
		t.Errorf("rows %q", ids)
	}
	nt.tt.RightClick(nt.rowLabel(t, noteID(1)))
	if got := nt.tt.Menu(); len(got) == 0 || got[0] != locales.NotesPin() {
		t.Errorf("menu of a row not pinned: %q", got)
	}
	if err := nt.tt.ChooseMenuItem(locales.NotesCopyMarkdown()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if nt.tt.Clipboard() != "two\n" || nt.notice == nil || nt.notice.text != locales.NotesCopied() {
		t.Errorf("copied %q, notice %+v", nt.tt.Clipboard(), nt.notice)
	}
	// Deleting the note showing, from another row: the editor and the
	// choice on the row after it.
	nt.tt.RightClick(nt.rowLabel(t, noteID(0)))
	if err := nt.tt.ChooseMenuItem(locales.NotesDelete()); err != nil {
		t.Fatal(err)
	}
	nt.frame()
	if _, err := os.Stat(filepath.Join(trash, noteID(0)+notes.Ext)); err != nil {
		t.Fatalf("not in the Trash: %v", err)
	}
	if !nt.browse.open || nt.browse.chosenID() != noteID(1) || nt.cur.id != noteID(1) {
		t.Errorf("open %v, chosen %q, showing %q", nt.browse.open, nt.browse.chosenID(), nt.cur.id)
	}
}

func TestNotesDeleteShowsNext(t *testing.T) {
	// Deleting the note showing shows the one after it in the list, or
	// before it when it was the last (design.md 11.6, 11.7); the first of
	// Recent was shown before.
	trash := useFakeTrash(t)
	nt := notesTester(t, "one\n", "two\n", "three\n", "four\n")
	nt.showNote(noteID(1))
	nt.frame()
	nt.key(ui.Ctrl, ui.KeyX)
	if nt.cur.id != noteID(2) {
		t.Errorf("after the second: showing %q, want the third", nt.cur.id)
	}
	nt.showNote(noteID(3))
	nt.frame()
	nt.key(ui.Ctrl, ui.KeyX)
	if nt.cur.id != noteID(2) {
		t.Errorf("after the last: showing %q, want the one before", nt.cur.id)
	}
	// In Browse Notes, the card stays, the editor showing the note
	// chosen next.
	nt.key(ui.Cmd, ui.KeyP)
	nt.key(ui.Ctrl, ui.KeyX)
	if !nt.browse.open || nt.cur.id != noteID(0) || nt.browse.chosenID() != noteID(0) {
		t.Errorf("open %v, showing %q, chosen %q", nt.browse.open, nt.cur.id, nt.browse.chosenID())
	}
	if entries, _ := os.ReadDir(trash); len(entries) != 3 {
		t.Errorf("in the Trash: %v", entries)
	}
}

func TestNotesBrowseDoubleClick(t *testing.T) {
	// The second click of a double click on a row, the card closed by the
	// first, is not the page's, which would select a word or move the
	// caret, until a double click's time has passed (design.md 11.6). The
	// page took it before.
	nt := notesTester(t, "one\n", "two\n")
	nt.withPage(t)
	nt.key(ui.Cmd, ui.KeyP)
	row, _ := nt.tt.AccessNamed(nt.rowLabel(t, noteID(1)))
	x, y := row.Bounds.X+20, row.Bounds.Y+row.Bounds.H/2
	nt.tt.ClickAt(ui.Point{X: x, Y: y})
	nt.frame()
	if nt.browse.open || nt.cur.id != noteID(1) {
		t.Fatalf("open %v, showing %q", nt.browse.open, nt.cur.id)
	}
	if nt.tt.WebViewAt(ui.Point{X: x, Y: y}) != nil {
		t.Fatal("the page takes the second click")
	}
	nt.tt.ClickAt(ui.Point{X: x, Y: y})
	nt.frame()
	if nt.browse.open || nt.menu.open || nt.cur.id != noteID(1) {
		t.Errorf("after the second click: browse %v, menu %v, showing %q", nt.browse.open, nt.menu.open, nt.cur.id)
	}
	nt.fire()                  // the double click's time
	nt.tt.Advance(time.Second) // the card's fade out
	nt.frame()
	if nt.tt.WebViewAt(ui.Point{X: x, Y: y}) == nil {
		t.Error("the page takes no pointer after a double click's time")
	}
}

func TestNotesBrowseKeepsFieldFocus(t *testing.T) {
	// A press on the chosen row dragged off it, or on the list's padding,
	// leaves the keys in the field (design.md 11.6). The list took the
	// focus before, and the arrows and typing stopped reaching the field.
	nt := notesTester(t, "one\n", "two\n")
	nt.key(ui.Cmd, ui.KeyP)
	field := locales.NotesSearchPlaceholder()
	if !nt.tt.Focused(field) {
		t.Fatal("the field has no focus as the card opens")
	}
	row, _ := nt.tt.AccessNamed(nt.rowLabel(t, noteID(0)))
	nt.tt.Press(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y + row.Bounds.H/2}, 0)
	nt.tt.MoveTo(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y - 30})
	nt.tt.Release(ui.Point{X: row.Bounds.X + 20, Y: row.Bounds.Y - 30})
	nt.frame()
	if !nt.browse.open || !nt.tt.Focused(field) {
		t.Errorf("dragged off the chosen row: open %v, the field focused %v", nt.browse.open, nt.tt.Focused(field))
	}
	nt.tt.ClickAt(ui.Point{X: row.Bounds.X + row.Bounds.W/2, Y: row.Bounds.Y - browsePad/2}) // the padding above the first row
	nt.frame()
	if !nt.browse.open || !nt.tt.Focused(field) {
		t.Errorf("the padding: open %v, the field focused %v", nt.browse.open, nt.tt.Focused(field))
	}
	nt.key(0, ui.KeyDown)
	if nt.browse.chosenID() != noteID(1) {
		t.Errorf("↓ chose %q", nt.browse.chosenID())
	}
}

func TestNotesBlurClosesCards(t *testing.T) {
	// The window losing the focus closes the actions menu, Browse Notes
	// and the contents, the caret back in the text (design.md 11.6, 11.7).
	// The menu closed left the focus nowhere before.
	nt := notesTester(t, "# A\n## B\n", "two\n")
	nt.key(ui.Cmd, ui.KeyK)
	nt.blurred(true)
	if !nt.menu.open {
		t.Fatal("closed with the window focused again")
	}
	nt.events = nil
	nt.blurred(false)
	nt.frame()
	if nt.menu.open {
		t.Fatal("the menu stays")
	}
	if !slices.ContainsFunc(nt.events, func(e pageEvent) bool { return e.name == notesFocusEvent.Name() }) {
		t.Errorf("no focus back to the text: %v", nt.events)
	}
	nt.key(ui.Cmd, ui.KeyP)
	nt.blurred(false)
	nt.frame()
	if nt.browse.open {
		t.Error("Browse Notes stays")
	}
	nt.pageReport(NotesReport{Key: nt.cur.key, Heads: []NotesHead{{Level: 1, Text: "A"}, {Level: 2, Text: "B"}}, Current: 0})
	nt.openToc()
	nt.blurred(false)
	nt.frame()
	if nt.toc.open {
		t.Error("the contents stay")
	}
}

func TestNotesCardsCopy(t *testing.T) {
	// ⇧⌘C in Browse Notes copies the note chosen, as its row's menu does
	// (copy.md 16.4a), and in the actions menu the note showing (16.5).
	// The cards' fields took it for their ⌘C before, copying nothing.
	nt := notesTester(t, "one\n", "two\n")
	nt.key(ui.Cmd, ui.KeyP)
	nt.key(0, ui.KeyDown)
	nt.key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := nt.tt.Clipboard(); got != "two\n" {
		t.Errorf("Browse Notes: copied %q, want the note chosen", got)
	}
	if !nt.browse.open {
		t.Error("the card closed")
	}
	nt.key(0, ui.KeyEscape)
	nt.key(ui.Cmd, ui.KeyK)
	nt.key(ui.Cmd|ui.Shift, ui.KeyC)
	if got := nt.tt.Clipboard(); got != "one\n" {
		t.Errorf("the actions menu: copied %q, want the note showing", got)
	}
}

func TestNotesBrowseCmdBackspace(t *testing.T) {
	// ⌘⌫ in Browse Notes' empty field deletes nothing: deleting is ⌃X
	// alone (design.md 11.6). It deleted the note chosen before.
	trash := useFakeTrash(t)
	nt := notesTester(t, "one\n", "two\n")
	nt.key(ui.Cmd, ui.KeyP)
	nt.key(ui.Cmd, ui.KeyBackspace)
	if entries, _ := os.ReadDir(trash); len(entries) != 0 || len(nt.browse.rows) != 2 {
		t.Errorf("in the Trash: %v, rows %d", entries, len(nt.browse.rows))
	}
}

func TestNotesBarGapsCloseCards(t *testing.T) {
	// A card open, a press between the top bar's buttons or on its
	// hairline closes it, and does not move the window (design.md 11.6).
	// The bar under them took it before, the card staying.
	nt := notesTester(t, "one\n", "two\n")
	nt.scrolled = true // the hairline shows
	nt.redraw()
	for _, at := range [][2]float32{
		{notesWidth - 10 - noteButtonSize - 2, notesBarHeight / 2}, // between New and Actions
		{40, notesBarHeight - 0.5},                                 // the hairline
	} {
		nt.key(ui.Cmd, ui.KeyP)
		nt.tt.ClickAt(ui.Point{X: at[0], Y: at[1]})
		nt.frame()
		if nt.browse.open {
			t.Errorf("a press at %v: the card stays", at)
			nt.key(0, ui.KeyEscape)
		}
	}
}

// inkX gives the left and right ends, in DIPs, of the runs of ink in r
// of the image tt drew last at scale: the columns where a pixel differs
// from the one at r's left edge, its background.
func inkX(tt *ui.Tester, r ui.Rect, scale float32) [][2]float32 {
	img := tt.Image()
	x0, x1 := int(r.X*scale), int((r.X+r.W)*scale)
	y0, y1 := int(r.Y*scale), int((r.Y+r.H)*scale)
	differs := func(x, y int) bool {
		a, b := img.RGBAAt(x, y), img.RGBAAt(x0, y)
		d := func(p, q uint8) int { return max(int(p)-int(q), int(q)-int(p)) }
		return d(a.R, b.R)+d(a.G, b.G)+d(a.B, b.B) > 60
	}
	var runs [][2]float32
	in := false
	for x := x0; x < x1; x++ {
		ink := false
		for y := y0; y < y1 && !ink; y++ {
			ink = differs(x, y)
		}
		switch {
		case ink && !in:
			runs = append(runs, [2]float32{float32(x) / scale, 0})
		case !ink && in:
			runs[len(runs)-1][1] = float32(x) / scale
		}
		in = ink
	}
	if in {
		runs[len(runs)-1][1] = float32(x1) / scale
	}
	return runs
}

func TestNotesTitleCutCentered(t *testing.T) {
	// A title cut short in the narrowest window stays in its middle
	// (design.md 11.3); its text sat at the left of its box, 5 off it.
	nt := notesTester(t, "读书笔记：《设计中的设计》和别的几本书\n")
	nt.tt.SetScale(2)
	nt.tt.Resize(notesMinWidth, notesHeight)
	nt.frame()
	runs := inkX(nt.tt, ui.Rect{X: noteTitleInset - 4, Y: 8, W: notesMinWidth - 2*noteTitleInset + 8, H: 28}, 2)
	if len(runs) == 0 {
		t.Fatal("no title drawn")
	}
	left, right := runs[0][0], runs[len(runs)-1][1]
	if mid := (left + right) / 2; mid < notesMinWidth/2-1.5 || mid > notesMinWidth/2+1.5 {
		t.Errorf("title's ink %v to %v, its middle %v, want %v ± 1.5", left, right, mid, notesMinWidth/2)
	}
}

func TestNotesPinGap(t *testing.T) {
	// The pin before a pinned title, in Browse Notes' rows and the top
	// bar, is 4 from it (design.md 11.3, 11.6), the title moved by no
	// more: the pin's square box left 8 of empty between their inks, and
	// moved the title 14.
	nt := notesTester(t, "Hello\n", "Hold\n")
	nt.tt.SetScale(2)
	nt.togglePin(noteID(0))
	nt.key(ui.Cmd, ui.KeyP)
	nt.tt.Advance(time.Second) // the card's fade in
	nt.frame()
	gap := func(where string, r ui.Rect) (pinLeft, titleLeft float32) {
		t.Helper()
		runs := inkX(nt.tt, r, 2)
		if len(runs) < 2 {
			t.Fatalf("%s: inks %v", where, runs)
		}
		if g := runs[1][0] - runs[0][1]; g < 4 || g > 6 {
			t.Errorf("%s: %v of empty between the pin and the title, want 4 to 6", where, g)
		}
		return runs[0][0], runs[1][0]
	}
	pinned, _ := nt.tt.AccessNamed(nt.rowLabel(t, noteID(0)))
	plain, _ := nt.tt.AccessNamed(nt.rowLabel(t, noteID(1)))
	b := pinned.Bounds
	pinLeft, titleLeft := gap("row", ui.Rect{X: b.X + 1, Y: b.Y + 4, W: b.W / 2, H: b.H/2 - 4})
	if pinLeft < b.X+8-0.5 {
		t.Errorf("the pin at %v, want at the row's padding, %v", pinLeft, b.X+8)
	}
	b = plain.Bounds
	runs := inkX(nt.tt, ui.Rect{X: b.X + 1, Y: b.Y + 4, W: b.W / 2, H: b.H/2 - 4}, 2)
	if len(runs) == 0 {
		t.Fatal("no title in the row not pinned")
	}
	if d := titleLeft - runs[0][0]; d < 9 || d > 11 {
		t.Errorf("the pinned title %v right of the other, want the pin's 6 and 4", d)
	}
	nt.key(0, ui.KeyEscape)
	gap("bar", ui.Rect{X: noteTitleInset, Y: 8, W: notesWidth - 2*noteTitleInset, H: 28})
}
