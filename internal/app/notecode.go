package app

import (
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"gocast/locales"
)

// The copy button of a block of code (design.md 11.4, copy.md 16.9a):
// with the pointer over a block of code with text in it, a 24 button at
// its top right, 6 from its edges, fades in; a click copies the code
// alone, no fences, and the button shows a check in the accent color
// for 1.5 seconds, staying while it does. Typing hides it until the
// pointer moves.
const (
	codeCopySize   = 24
	codeCopyInset  = 6
	codeCopyFade   = 120 * time.Millisecond
	codeCopiedFor  = 1500 * time.Millisecond
	codeCopySymbol = 12
)

// noteCodeCopy is the copy button's state.
type noteCodeCopy struct {
	// typed hides the button since a key changed the text, until the
	// pointer leaves (px, py).
	typed  bool
	px, py float32
	ver    uint64
	doc    *richtext.Document
	// copied is the paragraph that the block copied starts at, plus 1,
	// while its check shows: 0 for none.
	copied int
	stop   func()
}

// codeCopyKey keys the button by its block: another block, another
// button, fading in.
type codeCopyKey struct {
	d     *noteDoc
	first int
}

// codeBlock is a block of code in view: its paragraphs, from first to
// last, and its background's box in the editor.
type codeBlock struct {
	first, last int
	box         ui.Rect
}

// codeBlocks returns the blocks of code whose first line is in view,
// their boxes as the editor paints them: its lines and the block's
// padding, as wide as the text, less a list's indent.
func (n *notesWindow) codeBlocks(doc *richtext.Document, width, padX float32) []codeBlock {
	t := doc.Text()
	z := n.design.z()
	padY := 10 * z // CodeBlockPadding's 10 down (notedesign.go)
	var blocks []codeBlock
	var prevIndex = -2
	prevCode := false
	for _, p := range doc.VisibleParagraphs() {
		st := t.ParagraphStyleAt(p.Start)
		code := st.CodeBlock && st.Row == richtext.NoRow
		switch {
		case code && prevCode && p.Index == prevIndex+1 && len(blocks) > 0:
			b := &blocks[len(blocks)-1]
			b.last = p.Index
			b.box.H = p.Top + p.Height + padY - b.box.Y
		case code && (p.Index == 0 || !t.ParagraphStyleAt(p.Start-1).CodeBlock):
			left := padX + float32(st.Indent)*20*z
			blocks = append(blocks, codeBlock{first: p.Index, last: p.Index, box: ui.Rect{X: left, Y: p.Top - padY, W: width - padX - left, H: p.Height + 2*padY}})
		case code:
			// The block starts above the view: its button is out of it.
			code = false
		}
		prevIndex, prevCode = p.Index, code
	}
	return blocks
}

// codeOf returns the text of the block of code from paragraph first: its
// lines, as they are.
func codeOf(t richtext.Text, first int) string {
	var lines []string
	i := 0
	for _, p := range t.Paragraphs() {
		if i >= first {
			if !p.Style.CodeBlock {
				break
			}
			lines = append(lines, paraString(p))
		}
		i++
	}
	return strings.Join(lines, "\n")
}

// codeCopyButton draws the copy button of the block of code the pointer
// is over, in the editor e of d, whose text is padX from its sides.
func (n *notesWindow) codeCopyButton(k tokens, e ui.Element, d *noteDoc, padX float32) {
	c := ui.Current()
	cc := &n.codeCopy
	px, py, over := e.PointerPosition()
	if v := d.doc.Version(); cc.doc != d.doc {
		cc.doc, cc.ver, cc.typed = d.doc, v, false
	} else if v != cc.ver {
		cc.ver = v
		if e.Focused() {
			cc.typed, cc.px, cc.py = true, px, py
		}
	}
	if cc.typed && (px != cc.px || py != cc.py) {
		cc.typed = false
	}
	w := e.Bounds().W
	var shown *codeBlock
	for _, b := range n.codeBlocks(d.doc, w, padX) {
		if cc.copied == b.first+1 {
			shown = &b
			break
		}
		if over && !cc.typed && px >= b.box.X && px < b.box.X+b.box.W && py >= b.box.Y && py < b.box.Y+b.box.H {
			if strings.TrimSpace(codeOf(d.doc.Text(), b.first)) != "" {
				shown = &b
			}
		}
	}
	if shown == nil {
		return
	}
	b := *shown
	copied := cc.copied == b.first+1
	tip := locales.NotesCopyCode()
	if copied {
		tip = locales.NotesCodeCopied()
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(codeCopyKey{d, b.first})
	// TODO(mygo 1.0): .Left(b.box.X + b.box.W - codeCopyInset - codeCopySize) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(b.box.Y + codeCopyInset) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(codeCopyFill(n.design.dark)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Border(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	btn := ui.Box().Style(s.Position(s.Absolute), s.Left(b.box.X+b.box.W-codeCopyInset-codeCopySize), s.Top(b.box.Y+codeCopyInset), s.Radius(6), s.Align(s.Center), s.Justify(s.Center), s.Background(codeCopyFill(n.design.dark)), s.BorderWidth(1), s.BorderColor(k.hairline)).Size(codeCopySize, codeCopySize).
		Role(ui.RoleButton).Label(tip).Tooltip(tip).KeepFocus() // the caret stays in the text
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if btn.Pressed() {
		// TODO(mygo 1.0): .Opacity is an attribute now: put s.Opacity(…) in the element's Style, given a signal or a function of the state
		btn.Style(ui.LiveOpacity(0.7))
	}
	if !c.Preferences().ReduceMotion {
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		fade := &ui.Motion{Opacity: 0}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		btn.Transition(ui.ElementTransition{Enter: fade, Exit: fade, Duration: codeCopyFade})
	}
	first := b.first
	btn.OnClick(func() { n.copyCode(d, first) })
	btn.Children(func() {
		if copied {
			sfsymbols.Symbol("checkmark").Size(codeCopySymbol).Weight(sfsymbols.Semibold).Color(n.design.accent)
			return
		}
		color := k.textOnGlass
		// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
		if btn.Hovered() {
			color = k.text
		}
		sfsymbols.Symbol("doc.on.doc").Size(codeCopySymbol).Color(color)
	})
}

// codeCopyFill is the copy button's background: white over the block's
// gray, light or dark.
func codeCopyFill(dark bool) s.Color {
	if dark {
		return s.RGBA(255, 255, 255, 0.10)
	}
	return s.RGBA(255, 255, 255, 0.85)
}

// copyCode copies the block of code from paragraph first of d, and shows
// the check for codeCopiedFor.
func (n *notesWindow) copyCode(d *noteDoc, first int) {
	n.services.WriteClipboard(codeOf(d.doc.Text(), first))
	cc := &n.codeCopy
	if cc.stop != nil {
		cc.stop()
	}
	cc.copied = first + 1
	n.say = locales.NotesCodeCopied()
	cc.stop = n.after(codeCopiedFor, func() {
		cc.copied, cc.stop = 0, nil
		n.redraw()
	})
	n.redraw()
}
