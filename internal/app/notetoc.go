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

	// ed is the editing area as the last frame laid it out, in the
	// window.
	ed ui.Rect

	// typed hides the contents since a key changed the text, until the
	// pointer moves: from (px, py) over Gocast's own, or over the page
	// (NotesPage.PointerMoved).
	typed  bool
	px, py float32

	open bool
	// byClick: the card was opened by a click on the dashes, as a menu
	// is, not by the pointer resting on them.
	byClick bool
	// hot: the pointer is over the dashes or the card; wait stops the
	// timer that opens or closes the card as it comes or goes.
	hot      bool
	wait     func()
	waitGen  int
	scrollTo bool // show the current row as the card opens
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

// contents draws the dashes and the card (design.md 11.4a) in a window
// w by h.
func (n *notesWindow) contents(k tokens, w, h float32) {
	c := ui.Current()
	t := &n.toc
	if !n.tocShows(w) {
		n.closeToc()
		t.hot = false
		return
	}
	if t.typed && (n.pointerX != t.px || n.pointerY != t.py) {
		t.typed = false
	}
	if t.typed {
		t.hot = false
		return
	}
	reduce := c.Preferences().ReduceMotion
	heads := t.heads
	cur := t.current()
	// The editor's top, under the top bar, the find bar or the banner.
	top := max(t.ed.Y-panelBorderWidth, notesBarHeight) + tocTop
	pitch := float32(tocPitch)
	shown := len(heads)
	if room := h - tocRoomBelow - top - tocDashH; float32(shown-1)*pitch > room {
		pitch = max(room/float32(shown-1), tocPitchMin)
		shown = min(shown, int(room/pitch)+1)
	}
	var longest float32
	for _, hd := range heads[:shown] {
		longest = max(longest, tocDashLen[min(max(hd.Level, 1), 3)])
	}
	label := locales.NotesContentsLabel(len(heads))
	zoneW := max(tocZoneMinW, longest+tocRight+tocZonePad)
	dashesH := float32(shown-1)*pitch + tocDashH
	if t.open && t.byClick {
		// Opened as a menu, by a click: a press elsewhere closes the card,
		// and only that. Opened as the pointer rests, the page under keeps
		// its clicks and scrolling.
		// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
		c.Key("tocBackdrop")
		n.backdrop(notesBarHeight, func() {
			n.closeToc()
			n.redraw()
		})
	}
	c.Key("tocDashes")
	// TODO(mygo 1.0): .Top(top - tocZonePad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Size(zoneW) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	zone := ui.Box().Style(s.Position(s.Absolute), s.Right(0), s.Top(top-tocZonePad), s.Width(zoneW), s.Height(dashesH+2*tocZonePad)).
		Role(ui.RoleButton).Label(label).HasPopup(ui.PopupDialog).Expanded(t.open).KeepFocus()
	if !reduce {
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		fade := &ui.Motion{Opacity: 0}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		zone.Transition(ui.ElementTransition{Enter: fade, Exit: fade, Duration: tocTypeFade, Colors: true})
	}
	zone.OnClick(func() {
		n.openToc()
		t.byClick = true
	})
	zone.Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, hd := range heads[:shown] {
			color := k.textOnGlass.Alpha(0.45)
			if i == cur {
				color = k.text
			}
			// TODO(mygo 1.0): .Top(tocZonePad + float32(i)*pitch) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Size(tocDashLen[min(max(hd.Level, 1), 3)]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Position(s.Absolute), s.Right(tocRight), s.Top(tocZonePad+float32(i)*pitch), s.Width(tocDashLen[min(max(hd.Level, 1), 3)]), s.Height(tocDashH), s.Radius(1), s.Background(color)).AccessHidden(true)
		}
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	hot := zone.Hovered()
	if t.open {
		if n.tocCard(k, w, h, top, cur) {
			hot = true
		}
	}
	if hot != t.hot {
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
}

// tocCard draws the card of the headings, cur the current, its top 6
// above the first dash's (top), and reports whether the pointer is over
// it.
func (n *notesWindow) tocCard(k tokens, w, h, top float32, cur int) bool {
	c := ui.Current()
	t := &n.toc
	heads := t.heads
	high := 3
	for _, hd := range heads {
		high = min(high, hd.Level)
	}
	texts := make([]string, len(heads))
	var widest float32
	for i, hd := range heads {
		texts[i] = hd.Text
		if texts[i] == "" {
			texts[i] = locales.NotesUntitledHeading()
		}
		weight := 400
		if i == cur {
			weight = 500
		}
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		tw, _ := c.MeasureText(0, ui.Span{Text: texts[i], Style: s.Of(s.FontSize(13), s.FontWeight(s.Weight(weight)))})
		widest = max(widest, tocRowPad+float32(hd.Level-high)*tocIndent+tw+tocRowPad)
	}
	width := min(max(widest+2*tocCardPad+2, tocCardMinW), tocCardMaxW, w-tocCardInsetW)
	maxH := h - top - tocCardBelow
	// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
	// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
	tr := ui.ElementTransition{Enter: &ui.Motion{Opacity: 0, Scale: 0.98}, Exit: &ui.Motion{Opacity: 0}, Duration: tocCardIn, ExitDuration: tocCardOut}
	if c.Preferences().ReduceMotion {
		tr.Enter = &ui.Motion{Opacity: 0}
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("tocCard")
	// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	card := popupMenu(k, 1, 0).Style(s.Top(top-tocCardPad), s.Right(tocRight), s.Width(width), s.MaxHeight(maxH)).
		Transition(tr).Role(ui.RoleGroup).Label(locales.NotesContentsLabel(len(heads)))
	scrollTo := t.scrollTo
	t.scrollTo = false
	card.Children(func() {
		ui.ScrollView().Style(s.Shrink(1)).Children(func() {
			ui.Column().Style(s.Padding(tocCardPad)).Children(func() {
				for i, hd := range heads {
					n.tocRow(k, i, hd, texts[i], high, i == cur, scrollTo)
				}
			})
		})
	})
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	return card.Hovered()
}

// tocRow draws heading i's row.
func (n *notesWindow) tocRow(k tokens, i int, hd NotesHead, text string, high int, cur, scrollTo bool) {
	c := ui.Current()
	level := strconv.Itoa(hd.Level)
	label := locales.NotesContentsItem(text, level)
	if cur {
		label = locales.NotesContentsItemCurrent(text, level)
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(i)
	// TODO(mygo 1.0): .Padding(tocRowPad + float32(hd.Level-high)*tocIndent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(s.Height(tocRowH), s.NoShrink(true), s.Radius(8), s.Align(s.Center), s.Padding(0, tocRowPad, 0, tocRowPad+float32(hd.Level-high)*tocIndent)).
		Role(ui.RoleButton).Label(label).KeepFocus()
	// TODO(mygo 1.0): Hovered() is gone: style the hover with s.Hover(…), or follow it with .OnHover(func(in bool) { … })
	if row.Hovered() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		row.Background(k.selection)
	}
	row.OnClick(func() { n.jumpTo(i) })
	color, weight := k.textOnGlass, 400
	if cur {
		weight = 500
		if hd.Text != "" { // Untitled Heading stays secondary
			color = k.text
		}
	}
	row.Children(func() {
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(s.FontSize(13), s.FontWeight(s.Weight(weight)), s.TextColor(color), s.SingleLine(true), s.Shrink(1)).AccessHidden(true)
	})
	if cur && scrollTo {
		// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
		row.ScrollIntoView()
	}
}
