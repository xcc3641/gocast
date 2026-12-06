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

func TestNotesPasteHTML(t *testing.T) {
	// A web page's copy keeps the note's formats; fonts, colors, sizes
	// and pictures go, a table's rows are lines, <hr> a rule.
	nt := notesTester(t)
	html := `<meta charset="utf-8"><h2 style="font-family:Arial;color:red;font-size:30px"><b>Title</b></h2>` +
		`<p><span style="color:#888;font-size:18px">Some </span><b>bold</b>, <i>italic</i>, <s>gone</s>, <a href="https://example.com">link</a> and <code>code</code></p>` +
		`<ul><li>one</li><li>two</li></ul><ol><li>first</li><li>second</li></ol>` +
		`<blockquote>quoted</blockquote><pre><code>let x = 1</code></pre><hr><table><tr><td>a</td><td>b</td></tr></table><p><img src="x.png"> after</p><p><img src="y.png"></p><p>end</p>`
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.HTML, []byte(html)), transfer.Bytes(transfer.Text, []byte("Title"))))
	nt.key(ui.Cmd, ui.KeyV)
	want := "## Title\nSome **bold**, *italic*, ~~gone~~, [link](https://example.com) and `code`\n- one\n- two\n1. first\n2. second\n> quoted\n```\nlet x = 1\n```\n***\na b\nafter\nend\n"
	if got := nt.md(); got != want {
		t.Errorf("pasted\n%s\nwant\n%s", got, want)
	}
	// One ⌘Z takes the paste back whole.
	nt.key(ui.Cmd, ui.KeyZ)
	if got := nt.md(); got != "\n" && got != "" {
		t.Errorf("after undo %q", got)
	}
}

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

func TestNotesPasteMarkdownText(t *testing.T) {
	// Markdown copied as text, or as HTML of its text alone (code
	// editors, chats), reads as the formats it writes.
	for _, c := range []struct {
		name string
		data transfer.Data
	}{
		{"text", clipData(transfer.Bytes(transfer.Text, []byte("## Plan\n- **milk**\n- [ ] eggs\n")))},
		{"html of text", clipData(transfer.Bytes(transfer.HTML, []byte(`<meta charset="utf-8"><span style="color:#ccc">## Plan<br>- **milk**<br>- [ ] eggs</span>`)), transfer.Bytes(transfer.Text, []byte("## Plan\n- **milk**\n- [ ] eggs")))},
	} {
		nt := notesTester(t)
		nt.tt.SetClipboardData(c.data)
		nt.key(ui.Cmd, ui.KeyV)
		if got, want := nt.md(), "## Plan\n- **milk**\n- [ ] eggs\n"; got != want {
			t.Errorf("%s: pasted %q, want %q", c.name, got, want)
		}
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

func TestNotesPasteRTF(t *testing.T) {
	nt := notesTester(t)
	rtf := `{\rtf1\ansi{\fonttbl\f0 Helvetica;}\f0\fs24 plain {\b bold} {\i it}\par}`
	nt.tt.SetClipboardData(clipData(transfer.Bytes("text/rtf", []byte(rtf)), transfer.Bytes(transfer.Text, []byte("plain bold it"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "plain **bold** *it*\n" {
		t.Errorf("pasted %q", got)
	}
}

func TestNotesPasteURLOverSelection(t *testing.T) {
	// A URL over a selection still links it (design.md 11.9).
	nt := notesTester(t, "see docs\n")
	nt.cur.doc.SetSelection(4, 8)
	nt.frame()
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.Text, []byte("https://example.com"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "see [docs](https://example.com)\n" {
		t.Errorf("pasted %q", got)
	}
}

func TestNotesPasteRichOfText(t *testing.T) {
	// Rich text of no format a note keeps pastes its text, not its font.
	nt := notesTester(t)
	rtf := `{\rtf1\ansi{\fonttbl\f0 Courier;}\f0\fs40 just words\par}`
	nt.tt.SetClipboardData(clipData(transfer.Bytes("text/rtf", []byte(rtf)), transfer.Bytes(transfer.Text, []byte("just words"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got := nt.md(); got != "just words\n" {
		t.Errorf("pasted %q", got)
	}
	for _, r := range nt.cur.doc.Text().Paragraphs() {
		for _, run := range r.Runs {
			if run.Attributes.Font != "" || run.Attributes.Size != 0 {
				t.Errorf("run %q keeps font %q size %v", run.Text, run.Attributes.Font, run.Attributes.Size)
			}
		}
	}
}

func TestNotesPasteSpacesOutsideMarks(t *testing.T) {
	// The spaces at the ends of bold, italic, struck or linked text go
	// outside its marks (Colo, msg 1223).
	nt := notesTester(t)
	html := `<p>a<b> bold </b>b<i>it </i>c<s> gone</s> d<a href="https://x.com"> link </a>e</p>`
	nt.tt.SetClipboardData(clipData(transfer.Bytes(transfer.HTML, []byte(html)), transfer.Bytes(transfer.Text, []byte("x"))))
	nt.key(ui.Cmd, ui.KeyV)
	if got, want := nt.md(), "a **bold** b*it* c ~~gone~~ d [link](https://x.com) e\n"; got != want {
		t.Errorf("pasted %q, want %q", got, want)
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
