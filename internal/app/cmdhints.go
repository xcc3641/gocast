package app

// cmdhints.go is the floating terminal's shortcut hints while Command is
// held alone (design.md 3.5a, copy.md 14): a number on each of the first
// nine tabs, in place of their close buttons, and a card of the
// terminal's shortcuts at the bottom right.

import (
	"math"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// The hints' timing and measures (design.md 3.5a), in DIPs.
const (
	// cmdHintDelay is how long Command is held alone before the hints
	// show: longer than a Cmd-C or Cmd-V takes, short enough not to feel
	// slow.
	cmdHintDelay = 500 * time.Millisecond
	cmdHintFade  = 120 * time.Millisecond
	// The card's rows and padding, and the smaller ones of a terminal too
	// short for them (its height less than the card's and 24).
	hintRowH, hintPad           = 28, 8
	hintRowHShort, hintPadShort = 22, 4
	hintShortTop                = 8  // the least over the card, short
	hintRowPad                  = 8  // a row's, left and right
	hintNameGap                 = 16 // the least between a row's name and keys
	hintComboGap                = 8  // between the two shortcuts of a row
	// The card's least and most width: it is as wide as its widest row,
	// whose name is cut at its end past the most.
	hintCardMinW, hintCardMaxW = 220, 300
)

// cmdHints follows Command in the floating terminal's frames: pressed
// alone (no other modifier, no key held), with the panel showing and
// focused, it starts the timer; held cmdHintDelay, the hints show. A key,
// a click, Control or Option ends them at once, and Command has to be
// let go of and pressed again for them to come back (Shift keeps them).
type cmdHints struct {
	held  bool      // Command was down in the frame before, or is taken to be
	since time.Time // when Command went down alone; zero while it doesn't count
	shown bool
}

// update follows the frame at now, with the modifiers mods and keys keys
// held, open while the panel shows and has the keyboard: it reports
// whether the hints show, and else how long until they do (0 for never).
func (h *cmdHints) update(now time.Time, mods ui.Modifiers, keys int, open bool) (bool, time.Duration) {
	held := mods&ui.Cmd != 0
	pressed := held && !h.held
	h.held = held
	switch {
	case pressed && mods == ui.Cmd && keys == 0 && open:
		h.since, h.shown = now, false
	case !held || !open || keys > 0 || mods&(ui.Ctrl|ui.Alt) != 0:
		h.cancel()
	}
	if h.since.IsZero() {
		return false, 0
	}
	if !h.shown {
		if wait := h.since.Add(cmdHintDelay).Sub(now); wait > 0 {
			return false, wait
		}
		h.shown = true
	}
	return true, 0
}

// cancel hides the hints, or stops their timer: they wait for Command
// pressed again.
func (h *cmdHints) cancel() { h.since, h.shown = time.Time{}, false }

// reset is the hints of a panel that shows: Command held as it appears
// (as part of the shortcut that showed it) does not count.
func (h *cmdHints) reset() { *h = cmdHints{held: true} }

// input follows what is pressed in the panel: any key but a modifier, a
// command of the menus (Cmd-C, Cmd-V), text and a click end the hints;
// Command held with it then has to be let go of first, even if the frame
// never saw it down without the key.
func (h *cmdHints) input(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputKeyDown:
		switch ev.Code {
		case ui.CodeSuperLeft, ui.CodeSuperRight, ui.CodeShiftLeft, ui.CodeShiftRight,
			ui.CodeControlLeft, ui.CodeControlRight, ui.CodeAltLeft, ui.CodeAltRight:
			if ev.Key == ui.KeyUnknown {
				return // a modifier on its own: the frame follows it
			}
		}
	case ui.InputText, ui.InputCompose, ui.InputCommand, ui.InputPointerDown:
	default:
		return
	}
	h.cancel()
	if ev.Mods&ui.Cmd != 0 {
		h.held = true
	}
}

// hintsShown follows Command in this frame (cmdHints): whether the hints
// show, asking for the frame they show in.
func (p *termPanel) hintsShown() bool {
	// None while a tab is renamed: ⌘ there is the field's (design.md 3.4a).
	c := ui.Current()
	// TODO(mygo 1.0): c.WindowActive() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	open := p.shown && c.WindowActive() && !p.g.suspended && p.ren == nil
	show, wait := p.hints.update(c.Now(), c.Modifiers(), len(c.KeysDown()), open)
	if wait > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(wait)
	}
	return show
}

// hintFade is how the hints come in: fading in over cmdHintFade, at once
// with Reduce Motion; they go at once.
func hintFade(e ui.Element) ui.Element {
	c := ui.Current()
	if c.Preferences().ReduceMotion {
		return e
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
	// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
	return e.Transition(ui.ElementTransition{Enter: &ui.Motion{Opacity: 0}, Duration: cmdHintFade, ExitDuration: -1, Colors: true})
}

// tabNumber is the keycap of a tab's number, 1 to 9, in place of its
// close button (design.md 3.5a): read by no assistive technology.
func tabNumber(k tokens, n int) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("number")
	// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	e := ui.Box().Style(s.Width(20), s.Height(20), s.Radius(5), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).IgnoreInput(true)
	hintFade(e).Children(func() {
		capLabel(string(rune('0'+n)), 12, k.keycapText).Style(s.FontFeatures("tnum"))
	})
}

// hintRow is a row of the hint card: what a shortcut does, and its keys,
// one or two shortcuts of keycaps; spare, a shortcut every Mac app has,
// which a terminal too short for every row leaves out (hintCardFor).
type hintRow struct {
	name   string
	combos [][]string
	spare  bool
}

// hintRows are the card's rows (copy.md 14): ⌘W's, in a tab split, Close
// Pane, which it closes first (design.md 3.5).
func hintRows(split bool) []hintRow {
	one := func(name string, caps ...string) hintRow { return hintRow{name: name, combos: [][]string{caps}} }
	spare := func(r hintRow) hintRow { r.spare = true; return r }
	closeName := locales.TermHintCloseTab()
	if split {
		closeName = locales.TermHintClosePane()
	}
	return []hintRow{
		one(locales.TermHintNewTab(), "⌘", "T"),
		one(closeName, "⌘", "W"),
		one(locales.TermHintHide(), "⌘", "W"),
		one(locales.TermHintPrevTab(), "⌘", "⇧", "["),
		one(locales.TermHintNextTab(), "⌘", "⇧", "]"),
		one(locales.TermHintGoToTab(), "⌘", "1–9"),
		one(locales.TermHintSplitRight(), "⌘", "D"),
		one(locales.TermHintSplitDown(), "⌘", "⇧", "D"),
		one(locales.TermHintSwitchPane(), "⌘", "⌥", "←↑↓→"),
		spare(one(locales.TermHintCopy(), "⌘", "C")),
		spare(one(locales.TermHintPaste(), "⌘", "V")),
		{name: locales.TermHintTextSize(), combos: [][]string{{"⌘", "+"}, {"⌘", "-"}}},
		spare(one(locales.TermHintActualSize(), "⌘", "0")),
	}
}

// hintSize is the hint card's width, row height and padding, and its rows.
type hintSize struct {
	w, rowH, pad float32
	rows         []hintRow
}

// hintCardSize is the size of the hint card in this frame.
func (p *termPanel) hintCardSize() hintSize {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	_, h := c.Size()
	t := p.currentTab()
	return hintCardFor(hintRows(t != nil && t.isSplit()), h-tabBarH, func(text string, size float32) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		tw, _ := c.MeasureText(0, ui.Span{Text: text, Style: s.FontSize(size)})
		return tw
	})
}

// hintCardFor is the size of the card of rows in a terminal area termH
// high: as wide as its widest row, within hintCardMinW and hintCardMaxW;
// rows of hintRowH, or of hintRowHShort where the area is too short for
// them, without the spare rows, the last first, where it is too short for
// all of those, termInset under the card and hintShortTop over it, as the
// shortest terminal is; measure gives a text's width at a size.
func hintCardFor(rows []hintRow, termH float32, measure func(text string, size float32) float32) hintSize {
	sz := hintSize{rowH: hintRowH, pad: hintPad, rows: rows}
	if termH < float32(len(rows))*hintRowH+2*hintPad+2*termInset {
		sz.rowH, sz.pad = hintRowHShort, hintPadShort
		for i := len(rows) - 1; i >= 0 && termH < float32(len(sz.rows))*hintRowHShort+2*hintPadShort+termInset+hintShortTop; i-- {
			if rows[i].spare {
				sz.rows = append(sz.rows[:i:i], sz.rows[i+1:]...)
			}
		}
	}
	rows = sz.rows
	var widest float32
	for _, r := range rows {
		widest = max(widest, measure(r.name, 13)+hintNameGap+combosWidth(r.combos, measure))
	}
	w := float32(math.Ceil(float64(widest))) + 2*hintRowPad + 2*sz.pad
	sz.w = min(max(w, hintCardMinW), hintCardMaxW)
	return sz
}

// combosWidth is the width of a row's keycaps (keycap: 20 at least, the
// label and 5 at each side).
func combosWidth(combos [][]string, measure func(text string, size float32) float32) float32 {
	var w float32
	for i, caps := range combos {
		if i > 0 {
			w += hintComboGap
		}
		for j, cp := range caps {
			if j > 0 {
				w += 4
			}
			w += max(20, measure(cp, 12)+10)
		}
	}
	return w
}

// hintCard is the card of the terminal's shortcuts, at the bottom right
// of the terminal area, 12 from its edges, as the capsules (design.md
// 3.5a): on the ⌘K menu's glass, its padding counted from its outer edge
// (the border inside it), taking no pointer (a click goes through to the
// terminal) and read by no assistive technology.
func (p *termPanel) hintCard(k tokens, sz hintSize) {
	c := ui.Current()
	rows := sz.rows
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("hint-card")
	// TODO(mygo 1.0): .Width(sz.w) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Padding(sz.pad - 1) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Padding(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	card := ui.Column().Style(s.Position(s.Absolute), s.Right(termInset), s.Bottom(termInset), s.Width(sz.w), s.Padding(sz.pad-1), s.Radius(12)).AccessHidden(true).IgnoreInput(true)
	if k.overlay.A > 0 {
		overlaid(card, k)
	} else {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		card.Material(panelGlass{fallback: k.surface, tint: k.glassTint.Alpha(searchTint)}).Border(1, k.capsuleBorder).
			Shadow(0, 8, 24, 0, s.RGBA(0, 0, 0, 0.20))
	}
	hintFade(card).Children(func() {
		for _, r := range rows {
			// TODO(mygo 1.0): .Height(sz.rowH) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Height(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Row().Style(s.Height(sz.rowH), s.NoShrink(true), s.Padding(0, hintRowPad), s.Gap(hintNameGap), s.Align(s.Center)).Children(func() {
				// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Text(r.name).Style(s.FontSize(13), s.TextColor(k.text), s.SingleLine(true), s.Grow(1), s.Shrink(1))
				ui.Row().Style(s.Gap(hintComboGap), s.NoShrink(true), s.Align(s.Center)).Children(func() {
					for _, caps := range r.combos {
						keycaps(k, caps, 12)
					}
				})
			})
		}
	})
}
