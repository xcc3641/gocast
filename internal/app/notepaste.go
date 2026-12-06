package app

import (
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui/richtext"

	"gocast/internal/notes"
)

// Pasting into a note keeps the formats a note has (design.md 11.9):
// what a browser, Notes, Notion or Word copies as HTML or RTF, and
// Markdown copied as text, become the note's headings, bold, lists,
// links, code, quotes and rules. Fonts, colors and sizes go, pictures
// go, a table's rows are lines of text. Plain text pastes as it is, and
// ⇧⌘V pastes any copy as plain text (the editor's Paste and Match
// Style). One ⌘Z takes the whole paste back.

// ruleSentinel stands for an <hr> in HTML as it is parsed, which the
// parser drops: a paragraph of it alone becomes the note's rule.
const ruleSentinel = "\ue000gocast-rule\ue000"

var hrTag = regexp.MustCompile(`(?i)<hr\b[^>]*>`)

// preStyle is the style of code as code editors copy it (VS Code, Xcode
// through WebKit): its text is code, a "# " in it a comment, not a
// heading.
var preStyle = regexp.MustCompile(`(?i)white-space:\s*pre\b`)

// mdLine and mdInline are what makes text copied as text Markdown: a
// line that starts as a heading, a quote, a list item, a fence or a
// rule does, or bold, strikethrough, code or a link in a line.
var (
	mdLine   = regexp.MustCompile(`(?m)^ {0,3}(#{1,6} \S|> ?\S|[-*+] \S|\d{1,9}[.)] \S|` + "```" + `|(\*\s*){3,}$|(-\s*){3,}$|(_\s*){3,}$)`)
	mdInline = regexp.MustCompile("\\*\\*[^*\\n]+\\*\\*|__[^_\\n]+__|~~[^~\\n]+~~|`[^`\\n]+`|\\[[^\\]\\n]+\\]\\([^)\\s]+\\)")
)

// looksMarkdown reports whether text copied as text is Markdown, to be
// read as the note's formats rather than shown with its marks.
func looksMarkdown(s string) bool {
	return mdLine.MatchString(s) || mdInline.MatchString(s)
}

// pasted is what a paste puts in a note: rich text, plain text in the
// typing attributes, or nothing of Gocast's (none: the editor pastes).
type pasted struct {
	rich  richtext.Text
	plain string
	kind  pasteKind
}

type pasteKind int

const (
	pasteNone pasteKind = iota
	pasteRich
	pastePlain
)

// pasteText is what pasting the clipboard's data puts in a note: a copy
// from a note (the editor's own format, rules and all) and plain text
// are the editor's to paste.
func pasteText(d transfer.Data, ink notes.Ink) pasted {
	if b, err := d.Read(richtext.Format); err == nil && len(b) > 0 {
		return pasted{}
	}
	text := ""
	if b, err := d.Read(transfer.Text); err == nil {
		text = string(b)
	}
	// rich is whether another app copied rich text, of no format a note
	// keeps: its text pastes, not its fonts.
	rich := false
	if b, err := d.Read(transfer.HTML); err == nil && len(b) > 0 {
		t := richtext.ParseHTML(hrTag.ReplaceAllString(string(b), "<p>"+ruleSentinel+"</p>"))
		if t.Len() > 0 {
			if t, ok := noteFormats(t, ink); ok {
				return pasted{rich: t, kind: pasteRich}
			}
			rich = true
			if text == "" {
				text = strings.ReplaceAll(t.String(), ruleSentinel, "")
			}
			// HTML of text alone, as chat apps copy beside their text:
			// the text decides; but code copied from a code editor is
			// text, a "# " in it a comment.
			if preStyle.Match(b) {
				return pasted{plain: text, kind: pastePlain}
			}
		}
	}
	if b, err := d.Read(richtext.RTF); err == nil && len(b) > 0 && !rich {
		if t := richtext.ParseRTF(b); t.Len() > 0 {
			if t, ok := noteFormats(t, ink); ok {
				return pasted{rich: t, kind: pasteRich}
			}
			rich = true
			if text == "" {
				text = t.String()
			}
		}
	}
	if b, err := d.Read(transfer.Markdown); err == nil && len(b) > 0 {
		text = string(b)
	} else if !looksMarkdown(text) {
		if rich && text != "" {
			return pasted{plain: text, kind: pastePlain}
		}
		return pasted{}
	}
	if t := notes.Decode(text, ink); t.Len() > 0 {
		return pasted{rich: t, kind: pasteRich}
	}
	return pasted{}
}

// noteFormats returns rich text parsed from another app's copy with the
// formats a note keeps alone, as reading its Markdown back gives them,
// and whether it has any: else it is text, to paste as text.
func noteFormats(t richtext.Text, ink notes.Ink) (richtext.Text, bool) {
	var out []richtext.Paragraph
	for _, p := range t.Paragraphs() {
		if strings.TrimSpace(paraString(p)) == ruleSentinel {
			out = append(out, richtext.Paragraph{Runs: []richtext.Run{notes.RuleRun(ink)}})
			continue
		}
		runs := make([]richtext.Run, 0, len(p.Runs))
		pictures := false
		for _, r := range p.Runs {
			a := r.Attributes
			if a.Attachment != nil {
				pictures = true // pictures go
				continue
			}
			if p.Style.Heading > 0 {
				a.Weight = 0 // a heading is bold already
			}
			r.Attributes = a
			r.Text = strings.ReplaceAll(r.Text, ruleSentinel, "")
			runs = append(runs, r)
		}
		if pictures {
			// The spaces beside a picture gone go too, and a line of
			// pictures alone.
			if len(runs) > 0 {
				runs[0].Text = strings.TrimLeft(runs[0].Text, " \u00a0")
				runs[len(runs)-1].Text = strings.TrimRight(runs[len(runs)-1].Text, " \u00a0")
			}
			runs = slices.DeleteFunc(runs, func(r richtext.Run) bool { return r.Text == "" })
			if len(runs) == 0 {
				continue
			}
		}
		p.Runs = runs
		out = append(out, p)
	}
	md := notes.Encode(richtext.TextOf(out...))
	// What was formatted is what Markdown marks, and a plain line's
	// Markdown is itself, escapes aside.
	formatted := false
	for _, p := range out {
		st := p.Style
		if st.Heading > 0 || st.List != richtext.NoList || st.Quote || st.CodeBlock || notes.IsRuleParagraph(p) {
			formatted = true
			break
		}
		for _, r := range p.Runs {
			a := r.Attributes
			if a.Weight >= 600 || a.Italic || a.Strikethrough || a.Code || a.Link != "" || a.Underline {
				formatted = true
				break
			}
		}
	}
	if !formatted {
		return richtext.Text{}, false
	}
	return notes.Decode(md, ink), true
}

func paraString(p richtext.Paragraph) string {
	var b strings.Builder
	for _, r := range p.Runs {
		b.WriteString(r.Text)
	}
	return b.String()
}

// pasteFunc is what ⌘V does in the note, as pasteText reads the
// clipboard; nil leaves the paste to the editor.
func (n *notesWindow) pasteFunc(d *richtext.Document) func() {
	data := n.services.ReadClipboardData(richtext.Format, transfer.HTML, richtext.RTF, transfer.Markdown, transfer.Text)
	if fn := codePasteFunc(d, data); fn != nil {
		return fn
	}
	p := pasteText(data, n.ruleInk)
	switch p.kind {
	case pasteRich:
		return func() { d.Insert(p.rich) }
	case pastePlain:
		return func() { d.InsertText(p.plain) }
	}
	return nil
}

// fenceLine is a line that a block of code starts with as it is typed,
// the editor's Return making it the block: "```", or "```go".
var fenceLine = regexp.MustCompile("^ {0,3}```[^`]*$")

// codePasteFunc is what a paste does with the caret in a block of code,
// or at the end of a fence typed for one ("```" not yet a block): the
// clipboard's text goes in as code, as it is, its indents and blank
// lines kept, a "```" in it a line of code; no formats, no Markdown
// read. Nil where the caret is elsewhere, or the clipboard has no text.
func codePasteFunc(d *richtext.Document, data transfer.Data) func() {
	anchor, caret := d.Selection()
	a, z := min(anchor, caret), max(anchor, caret)
	t := d.Text()
	st := t.ParagraphStyleAt(a)
	ps, pe := t.ParagraphRange(a)
	fence := false
	if !st.CodeBlock {
		if a != z || a != pe || st.Heading > 0 || st.List != richtext.NoList || !fenceLine.MatchString(t.Slice(ps, pe).String()) {
			return nil
		}
		fence = true
	}
	s := clipboardText(data)
	if s == "" {
		return nil
	}
	code := richtext.ParagraphStyle{CodeBlock: true, Indent: st.Indent, Quote: st.Quote, QuoteDepth: st.QuoteDepth}
	return func() {
		d.Edit(func(e *richtext.Edit) {
			start := a
			if fence {
				start = ps
				e.ReplaceString(ps, pe, s, richtext.Attributes{})
			} else {
				e.ReplaceString(a, z, s, richtext.Attributes{})
			}
			end := start + utf8.RuneCountInString(s)
			e.FormatParagraphs(start, end, func(p *richtext.ParagraphStyle) {
				id := p.ID
				*p = code
				p.ID = id
			})
			e.Select(end, end)
		})
	}
}

// clipboardText is the clipboard's text, as code pastes: its plain text,
// else the text of its HTML or RTF, newlines as the note's.
func clipboardText(data transfer.Data) string {
	s := ""
	if b, err := data.Read(transfer.Text); err == nil && len(b) > 0 {
		s = string(b)
	} else if b, err := data.Read(transfer.HTML); err == nil && len(b) > 0 {
		s = richtext.ParseHTML(string(b)).String()
	} else if b, err := data.Read(richtext.RTF); err == nil && len(b) > 0 {
		s = richtext.ParseRTF(b).String()
	}
	s = strings.ReplaceAll(s, "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	s = strings.ReplaceAll(s, "\u2029", "\n")
	s = strings.ReplaceAll(s, "\u2028", "\n")
	return s
}
