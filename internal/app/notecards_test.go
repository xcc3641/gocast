package app

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
	"gocast/locales"
)

// fakePage stands for the notes page in tests: placed where the web view
// would be, it shows where the page takes the pointer.
type fakePage struct{}

func (fakePage) NativeView() uintptr { return 1 }

// withPage gives the window a page that takes the pointer as the web
// view does, and returns a point on it.
func (nt *notesTest) withPage(t *testing.T) (x, y float32) {
	t.Helper()
	nt.testPage = fakePage{}
	nt.frame()
	x, y = notesWidth/2, notesHeight-60
	if nt.tt.WebViewAt(x, y) == nil {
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
	row, _ := nt.tt.Access(nt.rowLabel(t, noteID(2)))
	nt.tt.Press(row.Bounds.X+20, row.Bounds.Y+row.Bounds.H/2)
	nt.tt.Move(row.Bounds.X+20, row.Bounds.Y+row.Bounds.H+60)
	nt.tt.Release(row.Bounds.X+20, row.Bounds.Y+row.Bounds.H+60)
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
	if nt.tt.WebViewAt(x, y) != nil {
		t.Fatal("the page takes the pointer under Browse Notes")
	}
	nt.tt.ClickAt(x, y)
	nt.frame()
	if nt.browse.open || nt.cur.id != noteID(0) {
		t.Fatalf("open %v, showing %q", nt.browse.open, nt.cur.id)
	}
	if nt.tt.WebViewAt(x, y) == nil {
		t.Error("the page takes no pointer once the card closed")
	}
	nt.key(ui.Cmd, ui.KeyK)
	nt.tt.RightClickAt(x, y)
	nt.frame()
	if nt.menu.open || nt.tt.Menu() != nil {
		t.Errorf("right-click: menu open %v, context menu %q", nt.menu.open, nt.tt.Menu())
	}
	nt.key(ui.Cmd, ui.KeyP)
	nt.tt.ClickAt(30, notesBarHeight/2) // the top bar, left of the title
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
	// The contents' card open, a press on the page closes it, and the page
	// does not take it (design.md 11.4a, as a menu).
	nt := notesTester(t, "# A\n## B\n")
	x, y := nt.withPage(t)
	nt.pageReport(NotesReport{Key: nt.cur.key, Heads: []NotesHead{{Level: 1, Text: "A"}, {Level: 2, Text: "B"}}, Current: 0})
	nt.openToc()
	nt.frame()
	if !nt.toc.open || nt.tt.WebViewAt(x, y) != nil {
		t.Fatalf("open %v, the page under it %v", nt.toc.open, nt.tt.WebViewAt(x, y))
	}
	nt.tt.ClickAt(x, y)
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
