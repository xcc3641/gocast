package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// codeBox returns the box of the n-th block of code in view, in the
// window, and the editor's place.
func (nt *notesTest) codeBox(t *testing.T, n int) ui.Rect {
	t.Helper()
	a, ok := nt.tt.Access(locales.NotesEditorLabel(nt.title()))
	if !ok {
		t.Fatal("no editor")
	}
	blocks := nt.codeBlocks(nt.cur.doc, a.Bounds.W, notePadX-panelBorderWidth)
	if len(blocks) <= n {
		t.Fatalf("%d blocks of code", len(blocks))
	}
	b := blocks[n].box
	b.X += a.Bounds.X
	b.Y += a.Bounds.Y
	return b
}

func TestNotesCodeCopy(t *testing.T) {
	// design.md 11.4, copy.md 16.9a: the pointer over a block of code
	// shows its button at its top right, 6 from its edges; a click copies
	// the code alone, the button Copied for 1.5 seconds, staying while
	// the pointer is away; typing hides it until the pointer moves; an
	// empty block has none.
	nt := notesTester(t, "Title\nText.\n```\nfunc f() {\n    return 1\n}\n```\nAfter.\n```\n\n```\n")
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code"); ok {
		t.Fatal("a button with the pointer away")
	}
	b := nt.codeBox(t, 0)
	nt.tt.Move(b.X+20, b.Y+b.H/2)
	nt.frame()
	btn, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code")
	if !ok {
		t.Fatal("no button with the pointer over the block")
	}
	if r := btn.Bounds; abs32(r.X+r.W-(b.X+b.W-codeCopyInset)) > 0.5 || abs32(r.Y-(b.Y+codeCopyInset)) > 0.5 || r.W != codeCopySize || r.H != codeCopySize {
		t.Errorf("button at %v, block %v", r, b)
	}
	before := nt.md()
	nt.tt.ClickAt(btn.Bounds.X+btn.Bounds.W/2, btn.Bounds.Y+btn.Bounds.H/2)
	nt.frame()
	if got, want := nt.tt.Clipboard(), "func f() {\n    return 1\n}"; got != want {
		t.Errorf("copied %q, want %q", got, want)
	}
	if nt.md() != before {
		t.Errorf("the click changed the note: %q", nt.md())
	}
	nt.tt.Move(2, 2)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copied"); !ok {
		t.Error("no Copied with the pointer away, the check showing")
	}
	nt.fire()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copied"); ok {
		t.Error("Copied after its time")
	}
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code"); ok {
		t.Error("a button with the pointer away")
	}
	// Typing in the block hides it; the pointer moving brings it back.
	nt.tt.Move(b.X+20, b.Y+b.H/2)
	nt.frame()
	nt.cur.doc.SetSelection(nt.paraEnd(3), nt.paraEnd(3))
	nt.typ("x")
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code"); ok {
		t.Error("the button while typing")
	}
	nt.tt.Move(b.X+24, b.Y+b.H/2)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code"); !ok {
		t.Error("no button after the pointer moved")
	}
	// The empty block has none.
	e := nt.codeBox(t, 1)
	nt.tt.Move(e.X+20, e.Y+e.H/2)
	nt.frame()
	if _, ok := nt.tt.AccessByRole(ui.RoleButton, "Copy Code"); ok {
		t.Error("a button over an empty block")
	}
}

// paraEnd is where paragraph i of the note ends.
func (nt *notesTest) paraEnd(i int) int {
	t := nt.cur.doc.Text()
	j := 0
	for start, p := range t.Paragraphs() {
		if j == i {
			return start + len([]rune(paraString(p)))
		}
		j++
	}
	return t.Len()
}
