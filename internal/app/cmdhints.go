package app

// cmdhints.go is the floating terminal's shortcut hints while Command is
// held alone (design.md 3.5a, copy.md 14): a number on each of the first
// nine tabs, in place of their close buttons, and a card of the
// terminal's shortcuts at the bottom right.

import (
	"math"
	"time"

	"github.com/egoist/mygo/style"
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

// cmdHints follows Command in the floating terminal: pressed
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

// followHints follows Command (cmdHints), and returns whether the hints
// show: looked at again as the keys held, the panel or its state change,
// and as cmdHintDelay is over.
func (p *termPanel) followHints() func() bool {
	c := ui.Current()
	active := c.WindowActive()
	type held struct {
		mods ui.Modifiers
		keys int
		open bool
	}
	now := p.of(func() held {
		return held{c.Modifiers(), len(c.KeysDown()),
			// None while a tab is renamed: ⌘ there is the field's
			// (design.md 3.4a).
			p.shown && active.Get() && !p.g.suspended && p.ren == nil}
	})
	shown := ui.NewSignal(false)
	cancel := func() {}
	var follow func(h held)
	follow = func(h held) {
		cancel()
		cancel = func() {}
		show, wait := p.hints.update(c.Now(), h.mods, h.keys, h.open)
		if wait > 0 {
			cancel = c.After(wait, func() { follow(ui.Untrack(now)) })
		}
		shown.Set(show)
	}
	ui.WatchFunc(now, func(h, _ held) { follow(h) }, nil)
	ui.OnCleanup(func() { cancel() })
	return shown.Get
}

// hintFade is how the hints come in: fading in over cmdHintFade, at once
// with Reduce Motion; they go at once.
func hintFade(e ui.Element) ui.Element {
	if ui.Untrack(ui.Current().Preferences).ReduceMotion {
		return e
	}
	return e.Style(style.Enter(style.Opacity(0)),
		ui.Animate(&ui.Transition{Opacity: true, Colors: true, Animation: ui.Animation{Duration: cmdHintFade, Ease: ui.EaseOut}, ExitDuration: -1}))
}

// tabNumber is the keycap of a tab's number, 1 to 9, in place of its
// close button (design.md 3.5a): read by no assistive technology.
func tabNumber(k tokens, n int) {
	e := ui.Box().Style(style.Width(20), style.Height(20), style.Radius(5), style.Background(k.keycap), style.Align(style.Center), style.Justify(style.Center)).
		AccessHidden(true).IgnoreInput(true)
	hintFade(e).Children(func() {
		capLabel(string(rune('0'+n)), 12, k.keycapText).Style(style.FontFeatures("tnum"))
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

// hintCardSize is the size of the hint card in the panel, h high.
func (p *termPanel) hintCardSize(h float32) hintSize {
	t := p.currentTab()
	return hintCardFor(hintRows(t != nil && t.isSplit()), h-tabBarH, textWidth)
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
func (p *termPanel) hintCard(k tokens, size func() hintSize) {
	card := ui.Column().Style(style.Position(style.Absolute), style.Right(termInset), style.Bottom(termInset),
		style.Width(func() float32 { return size().w }), style.Dynamic(func() style.Attr { return style.Padding(size().pad - 1) }), style.Radius(12)).
		AccessHidden(true).IgnoreInput(true)
	if k.overlay.IsSet() && k.overlay.A > 0 {
		overlaid(card, k)
	} else {
		card.Material(panelGlass{fallback: k.surface, tint: k.glassTint.Alpha(searchTint)}).
			Style(style.BorderWidth(1), style.BorderColor(k.capsuleBorder), style.Shadow(style.BoxShadow{Y: 8, Blur: 24, Color: style.RGBA(0, 0, 0, 0.20)}))
	}
	// The rows it shows, made again where the terminal is split, or too
	// short for them.
	type look struct {
		rowH  float32
		rows  int
		names string
	}
	hintFade(card).Children(func() {
		ui.DynamicOn(func() look {
			sz := size()
			l := look{rowH: sz.rowH, rows: len(sz.rows)}
			for _, r := range sz.rows {
				l.names += r.name + "\n"
			}
			return l
		}, func(look) {
			sz := ui.Untrack(size)
			for _, r := range sz.rows {
				ui.Row().Style(style.Height(sz.rowH), style.NoShrink(true), style.Padding(0, hintRowPad), style.Gap(hintNameGap), style.Align(style.Center)).Children(func() {
					ui.Text(r.name).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Grow(1), style.Shrink(1))
					ui.Row().Style(style.Gap(hintComboGap), style.NoShrink(true), style.Align(style.Center)).Children(func() {
						for _, caps := range r.combos {
							keycaps(k, caps, 12)
						}
					})
				})
			}
		})
	})
}
