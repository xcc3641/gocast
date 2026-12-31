package app

// What the notes window says of a note edited on two devices (design.md
// 11.14, copy.md 25.4): the capsule at the bottom left that both copies
// were kept, which stays till the user is done with it; and that the note
// showing was deleted on another device.

import (
	"slices"
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// The capsule's measures (design.md 11.14), in DIPs; its button and × are
// the new version pill's.
const (
	keptPadY      = 5
	keptPadR      = 6
	keptLine      = 16
	keptLines     = 3
	keptTitle     = 120 // the title's width at most
	keptTitleLess = 24  // and at least, where the lines are too few for it
	keptButtonGap = 12
	keptFootGap   = 8 // between the text's last line and the capsule
)

// copyPair is a note edited on two devices: id the note that stayed, other
// its other copy, title the title the capsule says, the same whichever
// shows.
type copyPair struct{ id, other, title string }

// noteCopies is the capsule's state: the notes it says, one or several,
// waiting while the window does not show.
type noteCopies struct {
	pairs   []copyPair
	turning bool   // its button is showing the other copy
	said    string // what was read out
}

// keptBoth says that the note id was edited on two devices, both copies
// kept, other the other one's ID: at once, or as the window next shows.
func (n *notesWindow) keptBoth(id, other string) {
	c := &n.kept
	pair := copyPair{id, other, n.titleOf(id)}
	if i := slices.IndexFunc(c.pairs, func(p copyPair) bool { return p.id == id }); i >= 0 {
		c.pairs[i] = pair // again: the copy made last
	} else {
		c.pairs = append(c.pairs, pair)
	}
	n.redraw()
}

// titleOf is the title of the note id as it is now, Untitled for none.
func (n *notesWindow) titleOf(id string) string {
	title := ""
	if d := n.docs[id]; d != nil {
		title = noteTitle(d.text)
	} else if note := n.store.Note(id); note != nil {
		title = note.Title()
	}
	if title == "" {
		return locales.NotesUntitled()
	}
	return title
}

// keptShows reports whether the capsule shows: another notice takes its
// place while it lasts.
func (n *notesWindow) keptShows() bool {
	return n.shown && n.notice == nil && len(n.kept.pairs) > 0
}

// keptFoot is the room the page leaves under its text in a window width wide
// for the capsule, which stays until it is closed: the last lines, and the
// one being typed, are to be seen above it (design.md 11.14). It is there
// while another notice takes the capsule's place too: the text does not move.
func (n *notesWindow) keptFoot(width float32) float32 {
	if !n.shown || len(n.kept.pairs) == 0 {
		return 0
	}
	l := n.keptLookIn(width)
	high := max(float32(textLines(l.text, 12, keptRoom(width, l.button))*keptLine+2*keptPadY+2), capsuleHeight)
	return noteNoticeIn + high + keptFootGap - (notePadBottom - notePadTop)
}

// dropKept is done with the capsule: closed, or the window hidden.
func (n *notesWindow) dropKept() { n.kept = noteCopies{} }

// keptLeft follows another note shown: done with, unless its own button
// did it, or the window is only about to show it.
func (n *notesWindow) keptLeft() {
	if n.shown && !n.kept.turning {
		n.dropKept()
	}
}

// keptGone follows the note id deleted: there are no two copies of it.
func (n *notesWindow) keptGone(id string) {
	n.kept.pairs = slices.DeleteFunc(n.kept.pairs, func(p copyPair) bool { return p.id == id || p.other == id })
}

// openOther shows the other copy, or the note again from it; the capsule
// stays, to go back and forth.
func (n *notesWindow) openOther() {
	c := &n.kept
	if len(c.pairs) == 0 {
		return
	}
	p := c.pairs[0]
	to := p.other
	if n.curID() == p.other {
		to = p.id
	}
	if n.store.Note(to) == nil {
		n.scan() // just written, or gone
	}
	if n.store.Note(to) == nil {
		n.dropKept()
		n.redraw()
		return
	}
	c.turning = true
	n.showNote(to)
	c.turning = false
	if n.curID() == to {
		n.say = locales.SyncOtherSpoken(n.titleOf(to))
	}
	n.redraw()
}

// browseKept opens Browse Notes from the capsule of several notes.
func (n *notesWindow) browseKept() {
	n.dropKept()
	n.openBrowse()
	n.redraw()
}

// deletedElsewhere says that the note titled title, which showed, was
// deleted on another device, for a while as any notice, on more lines if
// it must, the title cut before the rest is: where the note went is to be
// seen (design.md 11.14).
func (n *notesWindow) deletedElsewhere(title string) {
	if title == "" {
		title = locales.NotesUntitled()
	}
	width := float32(notesWidth)
	if n.ctx != nil {
		width = n.ctx.Size().Peek().Width
	}
	room := width - 2*noteNoticeIn - 2 - 2*noticeCapsulePadL - 14 - pillTextIconGap
	n.tell(notice{icon: "trash", text: keptText(locales.SyncDeletedElsewhere, title, room, keptLines), wraps: true})
	n.say = locales.SyncDeletedElsewhere(title)
}

// backToText has the typing go on in the text after a click on a ×, unless
// the find bar has it.
func (n *notesWindow) backToText() {
	n.focusText = n.focusText || !n.find.open
	n.redraw()
}

// keptLook is what the capsule shows: its text, whole and as cut to fit,
// and its button.
type keptLook struct {
	whole, text, button string
	several             bool
}

// keptLookIn is the capsule's look in a window width wide.
func (n *notesWindow) keptLookIn(width float32) keptLook {
	switch pairs := n.kept.pairs; len(pairs) {
	case 0:
		return keptLook{}
	case 1:
		l := keptLook{whole: locales.SyncKeptBoth(pairs[0].title), button: locales.SyncOpenOther()}
		l.text = keptText(locales.SyncKeptBoth, pairs[0].title, keptRoom(width, l.button), keptLines)
		return l
	default:
		text := locales.SyncKeptSeveral(len(pairs))
		return keptLook{whole: text, text: text, button: locales.NotesBrowse(), several: true}
	}
}

// keptRoom is the room for the capsule's text in a window width wide,
// beside its icon, its button and its ×.
func keptRoom(width float32, button string) float32 {
	b := ui.ShapeText(button, s.Of(s.FontSize(12), s.FontWeight(500)), 0).Width + 2*pillButtonPad
	return width - 2*noteNoticeIn - 2 - noticeCapsulePadL - 14 - pillTextIconGap - keptButtonGap - b - pillDismissGap - pillDismissSize - keptPadR
}

// keptText is what say says of the note titled title, its title cut, to
// keptTitle at most, for all of it to go in lines lines, room wide: that
// both copies were kept is to be seen (design.md 11.14).
func keptText(say func(title string) string, title string, room float32, lines int) string {
	for most := float32(keptTitle); ; most -= 8 {
		text := say(cutText(title, 12, most))
		if most <= keptTitleLess || textLines(text, 12, room) <= lines {
			return text
		}
	}
}

// cutText is text, on one line at size, cut at its end with "…" if it is
// over most wide.
func cutText(text string, size, most float32) string {
	l := ui.ShapeText(text, s.FontSize(size), 0)
	if l.Width <= most {
		return text
	}
	room := most - textWidth("…", size)
	at, runes := l.PositionAt(room, 0), []rune(text)
	for at.Index > 0 && textWidth(string(runes[:at.Index]), size) > room {
		at = l.MoveCaret(at, -1)
	}
	return strings.TrimRight(string(runes[:at.Index]), " ") + "…"
}

// keptCapsule draws the capsule: a notice's, but for its text, which
// wraps, its button and its ×. It keeps what it said as it fades out.
func (n *notesWindow) keptCapsule(k tokens) {
	c := ui.Current()
	size := c.Size()
	var last keptLook
	look := n.of(func() keptLook {
		if l := n.keptLookIn(size.Get().Width); l.text != "" {
			last = l
		}
		return last
	})
	whole := func() string { return look().whole }
	e := capsule(k, float32(noteNoticeIn)).Style(s.Left(noteNoticeIn), s.Height(s.Auto), s.MinHeight(capsuleHeight), s.MaxWidth(func() float32 { return size.Get().Width - 2*noteNoticeIn }),
		s.Padding(keptPadY, keptPadR, keptPadY, noticeCapsulePadL)).Role(ui.RoleGroup).Label(whole).Tooltip(func() string {
		if l := look(); l.text != l.whole {
			return l.whole
		}
		return "" // all of it is there: it would only cover the text
	})
	if !ui.Untrack(c.Preferences).ReduceMotion {
		e.Style(fadeInOut(noticeFade, 0))
	}
	e.Children(func() {
		ui.DynamicOn(look, func(l keptLook) {
			sfsymbols.Symbol("doc.on.doc").Size(14).Color(k.textOnGlass)
			ui.Text(l.text).Style(s.FontSize(12), s.FixedLineHeight(keptLine), s.TextColor(k.text), s.MaxLines(keptLines), s.Shrink(1), s.Margin(0, 0, 0, pillTextIconGap)).AccessHidden(true)
			act := n.openOther
			if l.several {
				act = n.browseKept
			}
			ui.Row().Style(s.Height(pillButtonHeight), s.Radius(pillButtonHeight/2), s.Padding(0, pillButtonPad), s.Align(s.Center), s.NoShrink(true), s.Margin(0, 0, 0, keptButtonGap),
				s.Background(k.keycap), s.Pressed(s.Background(pressedFill(k)))).
				Role(ui.RoleButton).Label(l.button).OnClick(act).Children(func() {
				ui.Text(l.button).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(k.text), s.SingleLine(true))
			})
			closeButton(k, func() {
				n.dropKept()
				n.backToText()
			}).Style(s.Margin(0, 0, 0, pillDismissGap))
		})
	})
}

// sayKept reads the capsule out the first time it shows.
func (n *notesWindow) sayKept() {
	if !n.keptShows() {
		return
	}
	if whole := n.keptLookIn(notesWidth).whole; whole != n.kept.said {
		n.kept.said = whole
		n.ctx.Announce(whole)
	}
}
