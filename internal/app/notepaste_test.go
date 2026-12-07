package app

import (
	"slices"
	"strings"
	"testing"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gocast/internal/notes"
)

func clipData(reps ...transfer.Representation) transfer.Data {
	return transfer.New(transfer.NewItem(reps...))
}

func (nt *notesTest) md() string { return notes.Encode(nt.cur.doc.Text()) }

func TestNotesPasteUndoAfterTyping(t *testing.T) {
	nt := notesTester(t)
	nt.typ("abc ")
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.HTML, []byte("<b>bold</b> text")), transfer.Bytes(transfer.Text, []byte("bold text"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "abc **bold** text\n" {
		t.Errorf("pasted %q", got)
	}
	nt.key(ui.Cmd, ui.KeyZ)
	if got := nt.md(); got != "abc \n" && got != "abc\n" {
		t.Errorf("after undo %q", got)
	}
}

func TestNotesPastePlain(t *testing.T) {
	// Plain text pastes as it is; ⇧⌘V pastes any copy as its text.
	nt := notesTester(t)
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.Text, []byte("just 2 * 3 words"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "just 2 \\* 3 words\n" && got != "just 2 * 3 words\n" {
		t.Errorf("plain pasted %q", got)
	}
	nt = notesTester(t)
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.HTML, []byte("<h1>Big</h1><b>bold</b>")), transfer.Bytes(transfer.Text, []byte("Big\nbold"))))
	nt.key(ui.Cmd|ui.Shift, ui.KeyV)
	if got := nt.md(); got != "Big\nbold\n" {
		t.Errorf("⇧⌘V pasted %q", got)
	}
}

func TestNotesPasteCode(t *testing.T) {
	// Code copied from a code editor stays text: its "# " is a comment.
	nt := notesTester(t)
	code := "# install\nnpm i"
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.HTML, []byte(`<div style="color:#ccc;font-family:Menlo;white-space: pre;"><div><span># install</span></div><div><span>npm i</span></div></div>`)), transfer.Bytes(transfer.Text, []byte(code))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "\\# install\nnpm i\n" {
		t.Errorf("pasted %q", got)
	}
}

func TestNotesPasteInCode(t *testing.T) {
	// Hugo, msg 1232: in a block of code, or after a "```" typed for one,
	// a paste is the clipboard's text as code, as it is: indents and
	// blank lines kept, no formats, no Markdown read, a "```" in it a
	// line of code that does not close the block when the note is read
	// back. One ⌘Z takes it back.
	code := "## Plan\n    - **milk**\n\n```\nx\n```"
	copies := map[string]transfer.Data{
		"text": clipData(transfer.Bytes(transfer.Text, []byte(code))),
		"html": clipData(transfer.Bytes(transfer.HTML, []byte("<h2>Plan</h2><p><b>bold</b></p>")), transfer.Bytes(transfer.Text, []byte(code))),
	}
	starts := []struct {
		name, before string
		typing       func(nt *notesTest)
	}{
		{"fence", "", func(nt *notesTest) { nt.typ("```") }},
		{"fence go", "", func(nt *notesTest) { nt.typ("```go") }},
		{"empty block", "", func(nt *notesTest) { nt.typ("```"); nt.key(0, ui.KeyEnter) }},
		{"in a block", "x = 1", func(nt *notesTest) { nt.typ("```"); nt.key(0, ui.KeyEnter); nt.typ("x = 1") }},
	}
	for name, data := range copies {
		for _, s := range starts {
			for _, keys := range []ui.Modifiers{ui.Cmd, ui.Cmd | ui.Shift} {
				nt := notesTester(t)
				s.typing(nt)
				before := nt.md()
				nt.tt.SetClipboardData(data)
				nt.key(keys, ui.KeyV)
				want := strings.Split(s.before+code, "\n")
				var got []string
				for _, p := range nt.cur.doc.Text().Paragraphs() {
					if !p.Style.CodeBlock {
						t.Errorf("%s, %s, %v: a paragraph not code: %q", name, s.name, keys, paraString(p))
					}
					got = append(got, paraString(p))
				}
				if !slices.Equal(got, want) {
					t.Errorf("%s, %s, %v: code %q, want %q", name, s.name, keys, got, want)
				}
				// Read back from its file, the block is what was pasted.
				back := notes.Decode(nt.md(), nt.ruleInk)
				var again []string
				for _, p := range back.Paragraphs() {
					if p.Style.CodeBlock {
						again = append(again, paraString(p))
					}
				}
				if !slices.Equal(again, want) {
					t.Errorf("%s, %s, %v: read back %q from\n%s", name, s.name, keys, again, nt.md())
				}
				nt.key(ui.Cmd, ui.KeyZ)
				if got := nt.md(); got != before {
					t.Errorf("%s, %s, %v: after undo %q, want %q", name, s.name, keys, got, before)
				}
			}
		}
	}
}
