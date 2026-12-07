package app

// The note's contents (design.md 11.4a, copy.md 16.9b): at the window's
// top right, a short dash for each heading 1 to 3, the one of the section
// in view darker; the pointer resting on them opens a card of the
// headings, and a click on one glides the text to it and flashes it.

import (
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/richtext"

	"gocast/locales"
)

// The contents' measures and times (design.md 11.4a), in DIPs.
const (
	tocMinHeads   = 2
	tocMinWidth   = 480
	tocTop        = 12 // the first dash, and a heading jumped to, below the top bar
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
	tocFlashPadX  = 4
	tocFlashPadY  = 2

	tocTypeFade   = 150 * time.Millisecond
	tocDwell      = 150 * time.Millisecond
	tocLinger     = 200 * time.Millisecond
	tocCardIn     = 120 * time.Millisecond
	tocCardOut    = 100 * time.Millisecond
	tocGlideFor   = 220 * time.Millisecond
	tocFlashHold  = 300 * time.Millisecond
	tocFlashFade  = 600 * time.Millisecond
	tocFlashStill = 600 * time.Millisecond // with less motion: held, then gone
)

// tocDashLen is a dash's length by its heading's level.
var tocDashLen = [4]float32{0, 14, 10, 6}

// tocHead is a heading of the note: its paragraph, its level (1 to 3)
// and its text, plain.
type tocHead struct {
	para, level int
	text        string
}

// noteToc is the contents' state.
type noteToc struct {
	// The headings of doc as of version ver, and how many paragraphs it
	// has.
	doc   *richtext.Document
	ver   uint64
	heads []tocHead
	paras int

	// The editor as the last frame laid it out, in the window, the text's
	// room from its sides, and its paragraphs in view.
	ed   ui.Rect
	padX float32
	vis  []richtext.ParagraphBox

	// typed hides the contents since a key changed the text, until the
	// pointer leaves (px, py); edDoc and edVer are the text as last seen.
	typed  bool
	px, py float32
	edDoc  *richtext.Document
	edVer  uint64

	open bool
	// hot: the pointer is over the dashes or the card; wait stops the
	// timer that opens or closes the card as it comes or goes.
	hot      bool
	wait     func()
	waitGen  int
	scrollTo bool // show the current row as the card opens

	// jump is the paragraph to glide to, plus 1: 0 for none.
	jump  int
	glide tocGlide

	// flash is the paragraph of the heading flashing, plus 1, in
	// flashDoc: 0 for none.
	flash     int
	flashDoc  *richtext.Document
	flashStop func()
}

// tocGlide is the text gliding to a heading: dist DIPs from start, done
// of them scrolled.
type tocGlide struct {
	on         bool
	doc        *richtext.Document
	para       int
	start      time.Time
	dist, done float32
}

// tocKey keys the flash by its heading: another, another box.
type tocKey struct {
	doc  *richtext.Document
	para int
}

// headsOf returns the headings 1 to 3 of doc, in order.
func (t *noteToc) headsOf(doc *richtext.Document) []tocHead {
	if v := doc.Version(); doc == t.doc && v == t.ver {
		return t.heads
	}
	t.doc, t.ver = doc, doc.Version()
	t.heads, t.paras = tocHeads(doc.Text())
	return t.heads
}

// tocHeads returns the headings 1 to 3 of the text, their text plain,
// and how many paragraphs it has.
func tocHeads(tx richtext.Text) ([]tocHead, int) {
	var heads []tocHead
	i := 0
	for _, p := range tx.Paragraphs() {
		if st := p.Style; st.Heading >= 1 && st.Heading <= 3 && !st.CodeBlock && st.Row == richtext.NoRow {
			s := strings.ReplaceAll(paraString(p), string(richtext.ObjectReplacement), "")
			heads = append(heads, tocHead{para: i, level: st.Heading, text: strings.TrimSpace(s)})
		}
		i++
	}
	return heads, i
}

// boxOf returns paragraph para's box among those in view.
func boxOf(vis []richtext.ParagraphBox, para int) (richtext.ParagraphBox, bool) {
	for _, b := range vis {
		if b.Index == para {
			return b, true
		}
	}
	return richtext.ParagraphBox{}, false
}

// tocCurrent is the heading of the section in view (design.md 11.4a), -1
// for none: the last whose top is above line (a quarter down the editor);
// at the end of the text, the last in view. Headings above the view are
// above the line.
func tocCurrent(heads []tocHead, vis []richtext.ParagraphBox, line float32, atEnd bool) int {
	if len(vis) == 0 {
		return -1
	}
	first, last := vis[0].Index, vis[len(vis)-1].Index
	if atEnd {
		for i := len(heads) - 1; i >= 0; i-- {
			if p := heads[i].para; p >= first && p <= last {
				return i
			}
		}
	}
	cur := -1
	for i, h := range heads {
		if h.para < first {
			cur = i
			continue
		}
		if b, ok := boxOf(vis, h.para); ok && b.Top <= line {
			cur = i
			continue
		}
		break
	}
	return cur
}

// current is the heading of the section in view, -1 for none.
func (t *noteToc) current() int {
	vis := t.vis
	if len(vis) == 0 {
		return -1
	}
	scrolled := vis[0].Index > 0 || vis[0].Top < notePadTop-0.5
	end := vis[len(vis)-1]
	atEnd := scrolled && end.Index == t.paras-1 && end.Top+end.Height <= t.ed.H+0.5
	return tocCurrent(t.heads, vis, t.ed.H/4, atEnd)
}

// tocBefore runs as the editor area builds, before the editor: the glide
// to a heading clicked, and its flash, drawn under the text.
func (n *notesWindow) tocBefore(d *noteDoc, padX float32) {
	c := ui.Current()
	t := &n.toc
	doc := d.doc
	if t.jump > 0 && t.doc == doc && doc.VisibleParagraphs() != nil {
		para := t.jump - 1
		t.jump = 0
		if c.Preferences().ReduceMotion {
			tocLand(doc, para)
			n.flashHeading(doc, para)
		} else {
			t.glide = tocGlide{on: true, doc: doc, para: para, start: c.Now(), dist: tocDistance(doc, para, tocTop, t.ed.H)}
		}
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if g := &t.glide; g.on {
		if g.doc != doc {
			g.on = false
		} else {
			p := min(float32(c.Now().Sub(g.start))/float32(tocGlideFor), 1)
			want := g.dist * ui.EaseOut(p)
			doc.ScrollBy(want - g.done)
			g.done = want
			if p < 1 {
				// TODO(mygo 1.0): c.AnimationFrame is gone: an animated value (ui.NewAnimated, ui.Spring) or ui.OnFrame asks for frames while it moves; in a Draw, p.RepaintNext()
				c.AnimationFrame()
			} else {
				g.on = false
				tocLand(doc, g.para) // where the glide's sum fell short
				n.flashHeading(doc, g.para)
			}
		}
	}
	if t.flash > 0 && t.flashDoc == doc {
		n.flashBox(doc, t.flash-1, padX)
	}
}

// tocLand scrolls the heading of paragraph para to tocTop below the
// editor's top, or as near as the text lets.
func tocLand(doc *richtext.Document, para int) {
	b, ok := boxOf(doc.VisibleParagraphs(), para)
	if !ok {
		doc.ScrollToParagraph(para, style.Start)
		if b, ok = boxOf(doc.VisibleParagraphs(), para); !ok {
			return
		}
	}
	doc.ScrollBy(b.Top - tocTop)
}

// tocDistance returns how far the editor scrolls for paragraph para's
// top to be y below its top, as far as the text goes, and leaves it where
// it was. Only the paragraphs in view are laid out: it steps there a
// third of the view (viewH) at a time, summing how far a paragraph in
// the middle moves.
func tocDistance(doc *richtext.Document, para int, y, viewH float32) float32 {
	vis := doc.VisibleParagraphs()
	if len(vis) == 0 {
		return 0
	}
	from := vis[0]
	var total float32
	step := max(viewH/3, 20)
	for range 100000 {
		vis = doc.VisibleParagraphs()
		if len(vis) == 0 {
			break
		}
		if b, ok := boxOf(vis, para); ok {
			doc.ScrollBy(b.Top - y)
			if a, ok := boxOf(doc.VisibleParagraphs(), para); ok {
				total += b.Top - a.Top
			}
			break
		}
		anchor := vis[0]
		for _, b := range vis[1:] {
			if abs32(b.Top+b.Height/2-viewH/2) < abs32(anchor.Top+anchor.Height/2-viewH/2) {
				anchor = b
			}
		}
		dy := step
		if para < vis[0].Index {
			dy = -step
		}
		if !doc.ScrollBy(dy) {
			break
		}
		a, ok := boxOf(doc.VisibleParagraphs(), anchor.Index)
		if !ok {
			break
		}
		total += anchor.Top - a.Top
	}
	// Back where it was.
	doc.ScrollToParagraph(from.Index, style.Start)
	if b, ok := boxOf(doc.VisibleParagraphs(), from.Index); ok {
		doc.ScrollBy(b.Top - from.Top)
	}
	return total
}

// flashHeading flashes the heading of paragraph para: held, then faded
// (design.md 11.4a).
func (n *notesWindow) flashHeading(doc *richtext.Document, para int) {
	c := ui.Current()
	t := &n.toc
	if t.flashStop != nil {
		t.flashStop()
	}
	t.flash, t.flashDoc = para+1, doc
	hold := tocFlashHold
	if c.Preferences().ReduceMotion {
		hold = tocFlashStill
	}
	t.flashStop = n.after(hold, func() {
		t.flash, t.flashStop = 0, nil
		n.redraw()
	})
}

// flashBox draws the flash behind the heading of paragraph para, as wide
// as its text, 4 more at each side and 2 above and below.
func (n *notesWindow) flashBox(doc *richtext.Document, para int, padX float32) {
	c := ui.Current()
	t := &n.toc
	b, ok := boxOf(doc.VisibleParagraphs(), para)
	if !ok {
		return
	}
	var h *tocHead
	for i := range t.heads {
		if t.heads[i].para == para {
			h = &t.heads[i]
		}
	}
	if h == nil {
		return
	}
	z := n.design.z()
	st := doc.Text().ParagraphStyleAt(b.Start)
	size := blockSize(st) * z
	weight := 600
	if h.level == 1 {
		weight = 700
	}
	area := t.ed.W - 2*padX
	left := padX + float32(st.Indent)*20*z
	area -= left - padX
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	w, _ := c.MeasureText(0, ui.Span{Text: h.text, Style: style.Of(style.FontSize(size), style.FontWeight(style.Weight(weight)))})
	w = min(w, area)
	switch st.Align {
	case style.Center:
		left += (area - w) / 2
	case style.End:
		left += area - w
	}
	// The line is taller than the letters: the box hugs them.
	lineH := [4]float32{0, 32, 27, 24}[h.level] * z
	inset := max(0, (lineH-size*1.25)/2)
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(tocKey{doc, para})
	// TODO(mygo 1.0): .Left(left - tocFlashPadX) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Left(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Top(b.Top + inset - tocFlashPadY) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(n.design.accent.Alpha(0.18)) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Box().Style(style.Position(style.Absolute), style.Left(left-tocFlashPadX), style.Top(b.Top+inset-tocFlashPadY), style.Radius(4), style.Background(n.design.accent.Alpha(0.18))).Size(w+2*tocFlashPadX, b.Height-2*inset+2*tocFlashPadY).
		AccessHidden(true)
	if !c.Preferences().ReduceMotion {
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		box.Transition(ui.ElementTransition{Exit: &ui.Motion{Opacity: 0}, Duration: tocFlashFade, Colors: true})
	}
}

// tocAfter runs after the editor e of d builds: where it is, and typing,
// which hides the contents.
func (n *notesWindow) tocAfter(e ui.Element, d *noteDoc, padX float32) {
	t := &n.toc
	t.headsOf(d.doc)
	t.ed, t.padX = e.Bounds(), padX
	t.vis = d.doc.VisibleParagraphs()
	if v := d.doc.Version(); t.edDoc != d.doc {
		t.edDoc, t.edVer, t.typed = d.doc, v, false
		n.closeToc()
	} else if v != t.edVer {
		t.edVer = v
		if e.Focused() {
			t.typed, t.px, t.py = true, n.pointerX, n.pointerY
			n.closeToc()
		}
	}
}

// closeToc closes the card.
func (n *notesWindow) closeToc() {
	t := &n.toc
	t.open = false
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
			t.open = false
			n.redraw()
		}
	})
}

// jumpTo closes the card and glides the text to heading i.
func (n *notesWindow) jumpTo(i int) {
	t := &n.toc
	if i < 0 || i >= len(t.heads) {
		return
	}
	n.closeToc()
	t.jump = t.heads[i].para + 1
	n.redraw()
}

// tocShows reports whether the contents show in a window w wide: two
// headings or more, the window wide enough, no card over them.
func (n *notesWindow) tocShows(w float32) bool {
	return n.cur != nil && n.toc.doc == n.cur.doc && len(n.toc.heads) >= tocMinHeads && w >= tocMinWidth &&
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
		longest = max(longest, tocDashLen[hd.level])
	}
	label := locales.NotesContentsLabel(len(heads))
	zoneW := max(tocZoneMinW, longest+tocRight+tocZonePad)
	dashesH := float32(shown-1)*pitch + tocDashH
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("tocDashes")
	// TODO(mygo 1.0): .Top(top - tocZonePad) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	zone := ui.Box().Style(style.Position(style.Absolute), style.Right(0), style.Top(top-tocZonePad)).Size(zoneW, dashesH+2*tocZonePad).
		Role(ui.RoleButton).Label(label).HasPopup(ui.PopupDialog).Expanded(t.open).KeepFocus()
	if !reduce {
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		fade := &ui.Motion{Opacity: 0}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		zone.Transition(ui.ElementTransition{Enter: fade, Exit: fade, Duration: tocTypeFade, Colors: true})
	}
	zone.OnClick(n.openToc)
	zone.Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, hd := range heads[:shown] {
			color := k.textOnGlass.Alpha(0.45)
			if i == cur {
				color = k.text
			}
			// TODO(mygo 1.0): .Top(tocZonePad + float32(i)*pitch) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Top(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			// TODO(mygo 1.0): .Background(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Position(style.Absolute), style.Right(tocRight), style.Top(tocZonePad+float32(i)*pitch), style.Radius(1), style.Background(color)).Size(tocDashLen[hd.level], tocDashH).AccessHidden(true)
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
		high = min(high, hd.level)
	}
	texts := make([]string, len(heads))
	var widest float32
	for i, hd := range heads {
		texts[i] = hd.text
		if texts[i] == "" {
			texts[i] = locales.NotesUntitledHeading()
		}
		weight := 400
		if i == cur {
			weight = 500
		}
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		tw, _ := c.MeasureText(0, ui.Span{Text: texts[i], Style: style.Of(style.FontSize(13), style.FontWeight(style.Weight(weight)))})
		widest = max(widest, tocRowPad+float32(hd.level-high)*tocIndent+tw+tocRowPad)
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
	card := popupMenu(k, 1, 0).Style(style.Top(top-tocCardPad), style.Right(tocRight), style.Width(width), style.MaxHeight(maxH)).
		Transition(tr).Role(ui.RoleGroup).Label(locales.NotesContentsLabel(len(heads)))
	scrollTo := t.scrollTo
	t.scrollTo = false
	card.Children(func() {
		ui.ScrollView().Style(style.Shrink(1)).Children(func() {
			ui.Column().Style(style.Padding(tocCardPad)).Children(func() {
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
func (n *notesWindow) tocRow(k tokens, i int, hd tocHead, text string, high int, cur, scrollTo bool) {
	c := ui.Current()
	level := strconv.Itoa(hd.level)
	label := locales.NotesContentsItem(text, level)
	if cur {
		label = locales.NotesContentsItemCurrent(text, level)
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(i)
	// TODO(mygo 1.0): .Padding(tocRowPad + float32(hd.level-high)*tocIndent) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	row := ui.Row().Style(style.Height(tocRowH), style.NoShrink(true), style.Radius(8), style.Align(style.Center), style.Padding(0, tocRowPad, 0, tocRowPad+float32(hd.level-high)*tocIndent)).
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
		if hd.text != "" { // Untitled Heading stays secondary
			color = k.text
		}
	}
	row.Children(func() {
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(13), style.FontWeight(style.Weight(weight)), style.TextColor(color), style.SingleLine(true), style.Shrink(1)).AccessHidden(true)
	})
	if cur && scrollTo {
		// TODO(mygo 1.0): .ScrollIntoView takes ui.ScrollIntoViewOptions{Align: …} in 1.0 (zero: as little as shows it) and returns nothing
		row.ScrollIntoView()
	}
}

func abs32(f float32) float32 {
	if f < 0 {
		return -f
	}
	return f
}
