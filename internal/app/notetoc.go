package app

// The note's contents (design.md 11.4a, copy.md 16.9b): at the window's
// top right, a short dash for each heading 1 to 3, the one of the section
// in view darker; the pointer resting on them, or a click, opens a card
// of the headings (opened by the click, a press elsewhere closes it), and
// a click on one glides the text to it and flashes it. The page finds
// the headings and the section in view, and glides and flashes
// (notesweb/src/toc.ts); the dashes and the card are Gocast's, over the
// page.

import (
	"strconv"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// The contents' measures and times (design.md 11.4a), in DIPs; the
// glide's and the flash's are the page's.
const (
	tocMinHeads   = 2
	tocMinWidth   = 480
	tocTop        = 12 // the first dash below the top bar
	tocRight      = 8  // the dashes' and the card's right, from the window's
	tocDashH      = 2
	tocPitch      = 8 // from a dash's center to the next's
	tocPitchMin   = 4
	tocRoomBelow  = 20
	tocZonePad    = 8 // the pointer's room around the dashes
	tocZoneMinW   = 28
	tocCardPad    = 6
	tocCardMinW   = 180
	tocCardMaxW   = 280
	tocCardInsetW = 48 // the card no wider than the window less this
	tocCardBelow  = 16
	tocRowH       = 28
	tocRowPad     = 8
	tocIndent     = 12 // a level below the highest present

	tocTypeFade = 150 * time.Millisecond
	tocDwell    = 150 * time.Millisecond
	tocLinger   = 200 * time.Millisecond
	tocCardIn   = 120 * time.Millisecond
	tocCardOut  = 100 * time.Millisecond
)

// tocDashLen is a dash's length by its heading's level.
var tocDashLen = [4]float32{0, 14, 10, 6}

// noteToc is the contents' state.
type noteToc struct {
	// The headings the page reported of the note key, and the current
	// one, -1 for none.
	key   int
	heads []NotesHead
	cur   int

	// ed is the editing area.
	ed ui.Element

	// typed hides the contents since a key changed the text, until the
	// pointer moves: from (px, py) over Gocast's own, or over the page
	// (NotesPage.PointerMoved).
	typed  bool
	px, py float32

	open bool
	// byClick: the card was opened by a click on the dashes, as a menu
	// is, not by the pointer resting on them.
	byClick bool
	// hot: the pointer is over the dashes or the card (overDashes,
	// overCard); wait stops the timer that opens or closes the card as it
	// comes or goes.
	hot        bool
	overDashes bool
	overCard   bool
	wait       func()
	waitGen    int
	scrollTo   bool // show the current row as the card opens
}

// current is the heading of the section in view, -1 for none.
func (t *noteToc) current() int {
	if t.cur < 0 || t.cur >= len(t.heads) {
		return -1
	}
	return t.cur
}

// closeToc closes the card.
func (n *notesWindow) closeToc() {
	t := &n.toc
	t.open, t.byClick = false, false
	if t.wait != nil {
		t.wait()
		t.wait = nil
	}
}

// openToc opens the card, scrolled to the current heading.
func (n *notesWindow) openToc() {
	t := &n.toc
	if t.wait != nil {
		t.wait()
		t.wait = nil
	}
	if !t.open {
		t.open, t.scrollTo = true, true
	}
	n.redraw()
}

// tocWait opens or closes the card after d, as the pointer rests on the
// dashes or leaves them and the card.
func (n *notesWindow) tocWait(d time.Duration, open bool) {
	t := &n.toc
	if t.wait != nil {
		t.wait()
	}
	t.waitGen++
	gen := t.waitGen
	t.wait = n.after(d, func() {
		if t.waitGen != gen {
			return
		}
		t.wait = nil
		if t.hot != open {
			return
		}
		if open {
			n.openToc()
		} else {
			t.open, t.byClick = false, false
			n.redraw()
		}
	})
}

// jumpTo closes the card and glides the text to heading i, which
// flashes; the caret stays where it is.
func (n *notesWindow) jumpTo(i int) {
	t := &n.toc
	if i < 0 || i >= len(t.heads) {
		return
	}
	n.closeToc()
	toPage(n, notesJumpEvent, pageJump{Index: i})
	n.redraw()
}

// tocShows reports whether the contents show in a window w wide: two
// headings or more, the window wide enough, no card over them.
func (n *notesWindow) tocShows(w float32) bool {
	return n.cur != nil && n.toc.key == n.cur.key && len(n.toc.heads) >= tocMinHeads && w >= tocMinWidth &&
		!n.browse.open && !n.menu.open
}

// tocPlace is where the contents are, in the window.
type tocPlace struct {
	top   float32 // the first dash's
	pitch float32 // from a dash to the next
	shown int     // the dashes there is room for
	zoneW float32
}

// tocPlace lays the dashes out in a window h high, the editor's top at
// edTop: under the top bar, the find bar or the banner.
func (n *notesWindow) tocPlace(edTop, h float32) tocPlace {
	heads := n.toc.heads
	p := tocPlace{top: max(edTop-panelBorderWidth, notesBarHeight) + tocTop, pitch: tocPitch, shown: len(heads)}
	if room := h - tocRoomBelow - p.top - tocDashH; p.shown > 1 && float32(p.shown-1)*p.pitch > room {
		p.pitch = max(room/float32(p.shown-1), tocPitchMin)
		p.shown = min(p.shown, int(room/p.pitch)+1)
	}
	p.shown = max(p.shown, 0)
	var longest float32
	for _, hd := range heads[:p.shown] {
		longest = max(longest, tocDashLen[tocLevel(hd)])
	}
	p.zoneW = max(tocZoneMinW, longest+tocRight+tocZonePad)
	return p
}

// tocLevel is a heading's level, 1 to 3.
func tocLevel(hd NotesHead) int { return min(max(hd.Level, 1), 3) }

// tocDash is a dash: heading i's, of its level.
type tocDash struct{ i, level int }

// contents draws the dashes and the card (design.md 11.4a).
func (n *notesWindow) contents(k tokens) {
	c := ui.Current()
	t := &n.toc
	size := c.Size()
	reduce := ui.Untrack(c.Preferences).ReduceMotion
	place := n.of(func() tocPlace {
		var edTop float32
		if t.ed.Valid() {
			t.ed.Size().Get() // where it is changes with its size: a bar over it came or went
			edTop = t.ed.Bounds().Y
		}
		return n.tocPlace(edTop, size.Get().Height)
	})
	// Typing hides them until the pointer moves; settle closes the card
	// where they don't show.
	shows := n.of(func() bool { return n.tocShows(size.Get().Width) && !t.typed })
	// Opened as a menu, by a click: a press elsewhere closes the card,
	// and only that. Opened as the pointer rests, the page under keeps
	// its clicks and scrolling.
	n.backdrop(notesBarHeight, func() bool { return shows() && n.of(func() bool { return t.open && t.byClick })() }, func() {
		n.closeToc()
		n.redraw()
	})
	ui.Show(shows, func() {
		zone := ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(func() float32 { return place().top - tocZonePad }),
			s.Width(func() float32 { return place().zoneW }), s.Height(func() float32 {
				p := place()
				return float32(p.shown-1)*p.pitch + tocDashH + 2*tocZonePad
			})).
			Role(ui.RoleButton).Label(n.of(func() string { return locales.NotesContentsLabel(len(t.heads)) })).
			HasPopup(ui.PopupDialog).Expanded(n.of(func() bool { return t.open })).KeepFocus()
		if !reduce {
			zone.Style(fadeInOut(tocTypeFade, 0))
		}
		zone.OnClick(func() {
			n.openToc()
			t.byClick = true
			n.redraw()
		})
		zone.OnHover(func(in bool) {
			t.overDashes = in
			n.tocHover()
		})
		ui.OnCleanup(func() {
			t.overDashes = false
			n.tocHover()
		})
		zone.Children(func() {
			ui.For(func() []tocDash {
				p := place()
				dashes := make([]tocDash, p.shown)
				for i, hd := range t.heads[:p.shown] {
					dashes[i] = tocDash{i: i, level: tocLevel(hd)}
				}
				return dashes
			}, func(d tocDash) int { return d.i }, func(d tocDash) {
				ui.Box().Style(s.Position(s.Absolute), s.Right(tocRight), s.Top(func() float32 { return tocZonePad + float32(d.i)*place().pitch }),
					s.Width(tocDashLen[d.level]), s.Height(tocDashH), s.Radius(1), s.Background(k.textOnGlass.Alpha(0.45)),
					s.When(n.of(func() bool { return t.current() == d.i }), s.Background(k.text))).AccessHidden(true)
			})
		})
	})
	ui.Show(func() bool { return shows() && n.of(func() bool { return t.open })() }, func() {
		n.tocCard(k, func() float32 { return place().top })
	})
}

// tocHover follows the pointer coming over the dashes or the card, or
// leaving both: resting, it opens the card, and gone a while, it closes
// it.
func (n *notesWindow) tocHover() {
	t := &n.toc
	hot := t.overDashes || t.overCard
	if hot == t.hot {
		return
	}
	t.hot = hot
	switch {
	case hot && !t.open:
		n.tocWait(tocDwell, true)
	case !hot && t.open:
		n.tocWait(tocLinger, false)
	default:
		if t.wait != nil {
			t.wait()
			t.wait = nil
		}
	}
}

// high is the highest level of the headings.
func (t *noteToc) high() int {
	high := 3
	for _, hd := range t.heads {
		high = min(high, hd.Level)
	}
	return high
}

// tocText is a heading's text as its row shows it.
func tocText(hd NotesHead) string {
	if hd.Text == "" {
		return locales.NotesUntitledHeading()
	}
	return hd.Text
}

// tocRowLeft is a row's room before its text, the highest level high.
func tocRowLeft(hd NotesHead, high int) float32 {
	return tocRowPad + float32(hd.Level-high)*tocIndent
}

// tocCardWidth is the width of the card in a window w wide.
func (n *notesWindow) tocCardWidth(w float32) float32 {
	t := &n.toc
	high, cur := t.high(), t.current()
	var widest float32
	for i, hd := range t.heads {
		weight := s.Weight(400)
		if i == cur {
			weight = 500
		}
		tw := ui.ShapeText(tocText(hd), s.Of(s.FontSize(13), s.FontWeight(weight)), 0).Width
		widest = max(widest, tocRowLeft(hd, high)+tw+tocRowPad)
	}
	return min(max(widest+2*tocCardPad+2, tocCardMinW), tocCardMaxW, w-tocCardInsetW)
}

// tocItem is a row of the card: heading i, the highest level high.
type tocItem struct {
	i, high int
	head    NotesHead
}

// tocCard draws the card of the headings, its top 6 above the first
// dash's (top).
func (n *notesWindow) tocCard(k tokens, top func() float32) {
	c := ui.Current()
	t := &n.toc
	size := c.Size()
	enter := s.Enter(s.Opacity(0), s.Scale(0.98))
	if ui.Untrack(c.Preferences).ReduceMotion {
		enter = s.Enter(s.Opacity(0))
	}
	card := popupMenu(k, 1, 0).Style(s.Top(func() float32 { return top() - tocCardPad }), s.Right(tocRight),
		s.Width(n.of(func() float32 { return n.tocCardWidth(size.Get().Width) })),
		s.MaxHeight(func() float32 { return size.Get().Height - top() - tocCardBelow }),
		enter, s.Exit(s.Opacity(0), s.Scale(1)),
		ui.Animate(&ui.Transition{Opacity: true, Pose: true, Animation: ui.Animation{Duration: tocCardIn, Ease: ui.EaseOut}, ExitDuration: tocCardOut})).
		Role(ui.RoleGroup).Label(n.of(func() string { return locales.NotesContentsLabel(len(t.heads)) }))
	card.OnHover(func(in bool) {
		t.overCard = in
		n.tocHover()
	})
	ui.OnCleanup(func() {
		t.overCard = false
		n.tocHover()
	})
	card.Children(func() {
		ui.ScrollView().Style(s.Shrink(1)).Children(func() {
			ui.Column().Style(s.Padding(tocCardPad)).Children(func() {
				ui.For(n.of(func() []tocItem {
					high := t.high()
					items := make([]tocItem, len(t.heads))
					for i, hd := range t.heads {
						items[i] = tocItem{i: i, high: high, head: hd}
					}
					return items
				}), func(it tocItem) int { return it.i }, func(it tocItem) { n.tocRow(k, it) })
			})
		})
	})
	t.scrollTo = false
}

// tocRow draws a heading's row.
func (n *notesWindow) tocRow(k tokens, it tocItem) {
	t := &n.toc
	level := strconv.Itoa(it.head.Level)
	text := func() string { return tocText(it.head) }
	cur := n.of(func() bool { return t.current() == it.i })
	row := ui.Row().Style(s.Height(tocRowH), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Padding(0, tocRowPad, 0, tocRowLeft(it.head, it.high)),
		s.Hover(s.Background(k.selection))).
		Role(ui.RoleButton).Label(func() string {
		if cur() {
			return locales.NotesContentsItemCurrent(text(), level)
		}
		return locales.NotesContentsItem(text(), level)
	}).KeepFocus().OnClick(func() { n.jumpTo(it.i) })
	current := s.Of(s.FontWeight(500), s.TextColor(k.text))
	if it.head.Text == "" { // Untitled Heading stays secondary
		current = s.FontWeight(500)
	}
	row.Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(400), s.TextColor(k.textOnGlass), s.SingleLine(true), s.Shrink(1),
			s.When(cur, current)).AccessHidden(true)
	})
	if t.scrollTo && t.current() == it.i {
		row.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}
