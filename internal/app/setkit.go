package app

// setkit.go is what the pages of Settings are made of (settings-design.md
// 1, 3): the cards and their rows, the titles and notes around them, the
// keycaps, the switches, the buttons and the fields.

import (
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
	"gocast/locales"
)

// The measures of a card and its rows, in DIPs (settings-design.md 3).
const (
	setRadius          = 14
	cardPadX, cardPadY = 14, 10
	groupGap           = 26 // between groups
	noteTop            = 8  // from a card to the note under it
	noteGap            = 6  // between the paragraphs of a note

	// The least a row is high: a card's; the status's; in the shortcuts'
	// list, a group's title, a row, a row with a line under its name.
	rowMin, rowStatus                 = 48, 44
	rowListTitle, rowList, rowListTwo = 40, 38, 56
)

// --- What lies flat, and what is raised ---

// raised is the look of what is chosen, or can be pressed, on its ground:
// setRaise, the ring around it and the light shadow.
func raised(k tokens) style.Attr {
	return style.Of(style.Background(k.setRaise), style.Shadow(raisedShadows(k)))
}

func raisedShadows(k tokens) []style.BoxShadow {
	return []style.BoxShadow{{Spread: 0.5, Color: k.setRing}, {Y: 1, Blur: 2, Color: k.setShade1}}
}

// lifted is the look of a tile chosen: raised, over a deeper shadow.
func lifted(k tokens) style.Attr {
	return style.Of(style.Background(k.setRaise), style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing},
		style.BoxShadow{Y: 1, Blur: 2, Color: k.setShade2}, style.BoxShadow{Y: 5, Blur: 14, Color: k.setShade3}))
}

// flat is the look of a tile not chosen.
func flat(k tokens) style.Attr {
	return style.Of(style.Background(k.setCard), style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setTileRing}))
}

// tileFor is how long a tile takes to be chosen.
const tileFor = 160 * time.Millisecond

// tileLook is the look of a tile, a block to choose by what it shows,
// while chosen, and else: outlined under the pointer, pressed in. Give
// the tile its size; tileName goes under it.
func tileLook(k tokens, chosen func() bool) style.Attr {
	c := ui.Current()
	return style.Of(style.Radius(setRadius), style.Align(style.Center), style.Justify(style.Center),
		style.When(chosen, lifted(k)),
		style.When(func() bool { return !chosen() }, flat(k),
			style.Hover(style.Shadow(style.BoxShadow{Spread: 1, Color: k.setRing})),
			style.Pressed(style.Background(k.setCardPress))),
		style.When(func() bool { return !c.Preferences().ReduceMotion },
			style.Pressed(style.Scale(0.985)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: tileFor}, Colors: true, Shadow: true, Pose: true})))
}

// tileName is the name under a tile, out of assistive technology's way:
// the tile is labeled with it.
func tileName(k tokens, name string, chosen func() bool) ui.Element {
	return ui.Text(name).Style(style.FontSize(12), style.FixedLineHeight(17), style.TextColor(k.setText2), style.SingleLine(true), style.TextAlign(style.Center), style.Margin(8, 0, 0, 0),
		style.When(chosen, style.FontWeight(600), style.TextColor(k.text))).AccessHidden(true)
}

// --- Keycaps ---

// capSize is a size of keycaps: height and least width, corners, the thick
// edge at the bottom, the gap between two; the size of a symbol or letter,
// with the padding beside it, and of a word, Space, with its own.
type capSize struct {
	height, radius, edge, gap float32
	glyph, pad                float32
	word, wordPad             float32
}

var (
	capBig   = capSize{height: 40, radius: 10, edge: 2, gap: 6, glyph: 17, pad: 10, word: 13, wordPad: 12}
	capSmall = capSize{height: 22, radius: 6, edge: 1, gap: 4, glyph: 12, pad: 5, word: 11, wordPad: 6}
)

// setCaps are the keys of a shortcut (shortcut.Caps) as keycaps, their
// labels in color; assistive technology skips them (the control says its
// shortcut).
func setCaps(k tokens, size capSize, caps []string, color style.Color) ui.Element {
	return ui.Row().Style(style.Gap(size.gap), style.Align(style.Center), style.NoShrink(true)).AccessHidden(true).Children(func() {
		for _, cp := range caps {
			glyph, pad, weight, word := size.glyph, size.pad, 400, len([]rune(cp)) > 1
			if word {
				glyph, pad, weight = size.word, size.wordPad, 500
			}
			ui.Box().Style(style.Height(size.height), style.MinWidth(size.height), style.Padding(0, pad), style.Radius(size.radius), style.Background(k.setCap),
				style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing}, style.BoxShadow{Y: size.edge, Color: k.setKeyEdge}, style.BoxShadow{Y: 1, Blur: 2, Color: k.setShade1})).Children(func() {
				capLabel(cp, glyph, color).Style(style.FontWeight(weight))
			})
		}
	})
}

// --- Switches ---

// setSwitch is a switch, 38 by 22, labeled for assistive technology.
func setSwitch(k tokens, on *ui.Signal[bool], label string) ui.Element {
	return switchOf(k, on, label, 38, 22)
}

// setSmallSwitch is the switch of the rows of a list, 32 by 18.
func setSmallSwitch(k tokens, on *ui.Signal[bool], label string) ui.Element {
	return switchOf(k, on, label, 32, 18)
}

func switchOf(k tokens, on *ui.Signal[bool], label string, width, height float32) ui.Element {
	pos := glide{to: b2f(on.Peek())}
	sw := ui.SwitchBase(on).Style(style.Width(width), style.Height(height), style.Radius(height/2), style.NoShrink(true)).Label(label)
	sw.Draw(func(p *ui.Painter, r ui.Rect) {
		t := p.Theme()
		at := pos.at(p)
		p.Fill(r, t.Resolve(k.setOff).Mix(t.Resolve(t.Accent), at), r.H/2)
		d := r.H - 4
		knob := ui.Rect{X: r.X + 2 + at*(r.W-r.H), Y: r.Y + 2, W: d, H: d}
		p.Shadow(knob, d/2, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.25))
		p.Fill(knob, style.RGB(255, 255, 255), d/2)
	})
	ui.Watch(on.Get, func(v, _ bool) {
		pos.set(v)
		sw.Repaint()
	})
	return sw
}

// glide is where a switch's knob is, 0 off to 1 on, as it slides there
// in 140 ms.
type glide struct {
	from, to, shown float32
	start           time.Time
	turned          bool
}

func (g *glide) set(on bool) {
	to := float32(0)
	if on {
		to = 1
	}
	if to != g.to {
		g.from, g.to, g.turned = g.shown, to, true
	}
}

// at is where the knob is in the frame p paints, asking for the next
// while it slides.
func (g *glide) at(p *ui.Painter) float32 {
	if g.turned { // from the first frame painted since
		g.turned, g.start = false, p.Now()
	}
	f := float32(p.Now().Sub(g.start)) / float32(140*time.Millisecond)
	if g.start.IsZero() || f >= 1 || p.ReduceMotion() {
		g.shown = g.to
		return g.to
	}
	p.AnimationFrame()
	g.shown = g.from + (g.to-g.from)*(1-(1-f)*(1-f)*(1-f)) // ease out
	return g.shown
}

// --- Buttons ---

// The measures of a button.
const (
	buttonHeight, buttonPad = 28, 13
	buttonFont              = 12.5
	pressFor                = 120 * time.Millisecond
)

// pressedIn is a button pressed in, but with less motion.
func pressedIn() style.Attr {
	c := ui.Current()
	return style.When(func() bool { return !c.Preferences().ReduceMotion },
		style.Pressed(style.Scale(0.96)), ui.Animate(&ui.Transition{Animation: ui.Animation{Duration: pressFor}, Colors: true, Pose: true}))
}

// buttonLook is the look of a button that is not the primary one.
func buttonLook(k tokens) style.Attr {
	return style.Of(style.Height(buttonHeight), style.Padding(0, buttonPad), style.Radius(buttonHeight/2), style.TextColor(k.text), raised(k),
		style.Hover(style.Background(k.setRaiseHover)), style.Pressed(style.Background(k.setRaisePress)), style.Disabled(style.Opacity(0.5)), pressedIn())
}

// setButton is a button, a capsule 28 high. Its label takes the button's
// TextColor.
func setButton[V ui.StringValue](k tokens, label V) ui.Element {
	return ui.ButtonBase().Style(buttonLook(k)).Label(label).Children(func() {
		ui.Text(label).Style(style.FontSize(buttonFont), style.FontWeight(500), style.SingleLine(true))
	})
}

// setDropdown is a button showing the one chosen of several, value, whose
// click opens the system's menu of them, which build fills. Label names it.
func setDropdown(k tokens, label string, value func() string, build func(m *ui.Menu)) ui.Element {
	return ui.ButtonBase().Style(buttonLook(k), style.Padding(0, 8, 0, buttonPad), style.Gap(8)).Label(label).Value(value).Children(func() {
		ui.Text(value).Style(style.FontSize(buttonFont), style.FontWeight(500), style.SingleLine(true)).AccessHidden(true)
		sfsymbols.Symbol("chevron.up.chevron.down").Size(9).Color(k.setText2)
	}).Menu(build).Role(ui.RolePopUpButton)
}

// setDangerButton is a setButton whose words are in the danger color, for
// what can't be undone.
func setDangerButton[V ui.StringValue](k tokens, label V) ui.Element {
	return setButton(k, label).Style(style.TextColor(k.setDanger))
}

// setPrimaryButton is the button of what there is to do, in the accent.
func setPrimaryButton[V ui.StringValue](label V) ui.Element {
	return ui.PrimaryButton(label).Style(style.Height(buttonHeight), style.Padding(0, buttonPad), style.Radius(buttonHeight/2), style.BorderWidth(0),
		style.FontSize(buttonFont), style.FontWeight(500), pressedIn())
}

// --- Fields ---

// setSegmented is a segmented control of labels, 32 high: chosen has the
// index of the one chosen. Label names it.
func setSegmented(k tokens, chosen *ui.Signal[int], labels ...string) ui.Element {
	seg := ui.SegmentedBase(chosen)
	return seg.Group.Style(style.Direction(style.Horizontal), style.Height(32), style.Padding(2), style.Radius(16), style.Background(k.setFill), style.NoShrink(true)).Children(func() {
		for i, label := range labels {
			on := func() bool { return chosen.Get() == i }
			seg.Segment().Style(style.Height(28), style.Padding(0, 12), style.Radius(14), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true),
				style.When(on, raised(k))).Label(label).Children(func() {
				ui.Text(label).Style(style.FontSize(12.5), style.TextColor(k.setText2), style.SingleLine(true),
					style.When(on, style.FontWeight(500), style.TextColor(k.text))).AccessHidden(true)
			})
		}
	})
}

// fieldLook is the look of a field to type in, or a box as one: 30 high.
func fieldLook(k tokens) style.Attr {
	return style.Of(style.Height(30), style.Padding(0, 10), style.Radius(9), style.Background(k.setRaise),
		style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing}), style.FontSize(13), style.TextColor(k.text))
}

// setField is a field of one line, editing value.
func setField(k tokens, value *ui.Signal[string]) *ui.TextInputElement {
	f := ui.TextInputBase(value)
	f.Style(fieldLook(k), style.CaretColor(style.Palette.Accent))
	return f
}

// --- Titles, notes, cards and rows ---

// setNote are paragraphs under a card or tiles.
func setNote[V ui.StringValue](k tokens, paras ...V) ui.Element {
	return ui.Column().Style(style.Margin(noteTop, cardPadX, 0, cardPadX), style.Gap(noteGap)).Children(func() {
		for _, para := range paras {
			noteText(k, para)
		}
	})
}

// noteText is a description: 12, 17 a line, setText2.
func noteText[V ui.StringValue](k tokens, text V) ui.Element {
	return ui.Text(text).Style(style.FontSize(12), style.FixedLineHeight(noteLine), style.TextColor(k.setText2))
}

// noteLine is the height of a line of a description.
const noteLine = 17

// setRow is a row of a card, at least height high (rowMin and those with
// it), padY clear over and under what is higher, its children side by side.
func setRow(height, padY float32) ui.Element {
	return ui.Row().Style(style.MinHeight(height), style.Padding(padY, cardPadX), style.Gap(16), style.Align(style.Center))
}

// groupTitle is the title over a card, 12 Semibold in setText2, in by the
// card's padding, and what it has to say under it, "" for nothing.
func groupTitle(k tokens, title, desc string) {
	ui.Column().Style(style.Gap(2), style.Margin(0, cardPadX, 8, cardPadX)).Children(func() {
		ui.Text(title).Style(style.FontSize(12), style.FontWeight(600), style.TextColor(k.setText2)).Role(ui.RoleHeading)
		if desc != "" {
			noteText(k, desc)
		}
	})
}

// card is a block of Settings on the ground: a card of rows, or what else
// stands in a block.
func card(k tokens) ui.Element {
	return ui.Column().Style(style.Background(k.setCard), style.Radius(setRadius))
}

// group is a card of rows, rows separated by lines.
type group struct{ rows int }

// newGroup is a card of rows, groupGap over what follows.
func newGroup(k tokens, rows func(g *group)) {
	g := &group{}
	card(k).Style(style.Margin(0, 0, groupGap, 0)).Children(func() { rows(g) })
}

// newGroupNoted is a group with a note under it.
func newGroupNoted(k tokens, note string, rows func(g *group)) {
	g := &group{}
	card(k).Children(func() { rows(g) })
	setNote(k, note).Style(style.Margin(noteTop, cardPadX, groupGap, cardPadX))
}

// groupDivider is the line between a card's rows, in by their padding.
func groupDivider(k tokens) {
	ui.Box().Style(style.Height(1), style.Margin(0, cardPadX), style.Background(k.setLine), style.NoShrink(true))
}

// rowNote is the description under a row's label: in the warning color,
// after a warning sign, it says a problem.
type rowNote struct {
	text string
	warn bool
}

// row is a row of a group: label and a description under it at the left,
// the control at the right.
func (g *group) row(k tokens, label, desc string, control func()) {
	g.rowWith(k, label, func() rowNote { return rowNote{text: desc} }, nil, control)
}

// rowOff is a row that is dimmed while off, its label, description and
// control, which takes no clicks then (MyGo's disabled state).
func (g *group) rowOff(k tokens, off func() bool, label, desc string, control func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Row().Style(style.MinHeight(rowMin), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Disabled(off).Children(func() {
		rowLine(k, label, func() rowNote { return rowNote{text: desc} }, nil, control)
	})
}

// rowWith is a row whose description follows desc, and whose label has
// under, as a button, under its description.
func (g *group) rowWith(k tokens, label string, desc func() rowNote, under, control func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Row().Style(style.MinHeight(rowMin), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center)).Children(func() {
		rowLine(k, label, desc, under, control)
	})
}

// rowBelow is rowWith's row with what below shows, while it shows
// anything, under its label and control, rowBelowGap under them, across
// the row's width, as a paragraph too long for the label's side
// (design.md 4.4: herdr's limits).
func (g *group) rowBelow(k tokens, label string, desc func() rowNote, under, control, below func()) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	ui.Column().Style(style.MinHeight(rowMin), style.Padding(cardPadY, cardPadX), style.Gap(rowBelowGap)).Children(func() {
		ui.Row().Style(style.MinHeight(rowMin-2*cardPadY), style.Gap(16), style.Align(style.Center)).Children(func() {
			rowLine(k, label, desc, under, control)
		})
		below()
	})
}

// rowBelowGap is the gap over the paragraph across a row (rowBelow).
const rowBelowGap = 6

// rowLine is what a row shows side by side: its label, with its
// description and under under it, and its control.
func rowLine(k tokens, label string, desc func() rowNote, under, control func()) {
	ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
		ui.Text(label).Style(style.FontSize(13), style.FixedLineHeight(18), style.FontWeight(500), style.TextColor(k.text))
		ui.DynamicOn(desc, func(n rowNote) {
			switch {
			case n.text == "":
			case n.warn:
				ui.Row().Style(style.Gap(4), style.Align(style.Start)).Children(func() {
					// In the middle of the first line, where the text wraps.
					ui.Box().Style(style.Height(noteLine), style.NoShrink(true), style.Justify(style.Center)).Children(func() {
						sfsymbols.Symbol("exclamationmark.triangle").Size(12).Color(k.setWarn)
					})
					ui.Text(n.text).Style(style.FontSize(12), style.FixedLineHeight(noteLine), style.TextColor(k.setWarn), style.Shrink(1))
				})
			default:
				// Of two paragraphs, the second one stands apart.
				ui.Column().Style(style.Gap(noteGap)).Children(func() {
					for para := range strings.SplitSeq(n.text, "\n") {
						noteText(k, para)
					}
				})
			}
		})
		if under != nil {
			under()
		}
	})
	if control != nil {
		control()
	}
}

// textLines is how many lines s takes at size, wrapped at width.
func textLines(s string, size, width float32) int {
	return max(len(ui.ShapeText(s, style.FontSize(size), width).Lines), 1)
}

// modalLook is the look of Settings' dialogs, as its alerts': 10 round,
// borderless, over a deeper shadow.
func modalLook(panel ui.Element) {
	panel.Style(style.Radius(10), style.BorderWidth(0), style.MinWidth(0), style.Padding(20), style.Gap(12),
		style.Shadow(style.BoxShadow{Y: 10, Blur: 30, Color: style.RGBA(0, 0, 0, 0.3)}))
}

// percentSlider is a slider of the floating terminal's size, in steps of
// settings.SizeStep, with its value at its left; changed gets a new value,
// which the slider shows snapped.
func (p *prefsWindow) percentSlider(k tokens, label string, value *ui.Signal[float64], lo, hi int, changed func(int)) {
	at := ui.NewSignal(value.Peek()) // the knob, while dragged between steps
	ui.Watch(value.Get, func(v, _ float64) { at.Set(v) })
	set := func(to float64) {
		v := settings.SnapPercent(to, lo, hi)
		at.Set(float64(v))
		if float64(v) != value.Peek() {
			value.Set(float64(v))
			changed(v)
		}
	}
	ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
		valueText(k, func() string { return locales.GeneralPercent(int(value.Get())) })
		setSlider(k, at, lo, hi).Label(label).Step(settings.SizeStep).
			OnChange(func() { set(at.Peek()) }).
			OnKey(func(ev ui.KeyEvent) bool { // by a step, or a tenth of them all
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft, ui.KeyDown:
					set(value.Peek() - settings.SizeStep)
				case ui.KeyRight, ui.KeyUp:
					set(value.Peek() + settings.SizeStep)
				case ui.KeyPageDown:
					set(value.Peek() - max(settings.SizeStep, float64(hi-lo)/10))
				case ui.KeyPageUp:
					set(value.Peek() + max(settings.SizeStep, float64(hi-lo)/10))
				default:
					return false
				}
				return true
			})
	})
}

// valueText is the number a slider or a stepper at its right sets, in
// digits of one width.
func valueText(k tokens, text func() string) ui.Element {
	return ui.Text(text).Style(style.FontSize(13), style.FontFeatures("tnum"), style.TextColor(k.setText2), style.SingleLine(true), style.NoShrink(true))
}

// The measures of a slider.
const sliderWidth, sliderTrack, sliderKnob = 200, 4, 20

// setSlider is a slider of value from lo to hi: a track, in the accent up
// to its white knob. Label names it.
func setSlider(k tokens, value *ui.Signal[float64], lo, hi int) ui.Element {
	// The knob stays within the track's ends: the padding holds its halves.
	sl := ui.SliderBase(value, lo, hi).Style(style.Width(sliderWidth), style.Height(sliderKnob), style.Padding(0, sliderKnob/2), style.Radius(sliderKnob/2), style.NoShrink(true))
	sl.Draw(func(p *ui.Painter, r ui.Rect) {
		at := float32(0)
		if hi > lo {
			at = float32(min(max((value.Peek()-float64(lo))/float64(hi-lo), 0), 1))
		}
		x := r.X + at*(r.W-sliderKnob)
		track := ui.Rect{X: r.X, Y: r.Y + (r.H-sliderTrack)/2, W: r.W, H: sliderTrack}
		p.Fill(track, k.setOff, sliderTrack/2)
		p.Fill(ui.Rect{X: track.X, Y: track.Y, W: x + sliderKnob/2 - r.X, H: track.H}, p.Theme().Accent, sliderTrack/2)
		knob := ui.Rect{X: x, Y: r.Y + (r.H-sliderKnob)/2, W: sliderKnob, H: sliderKnob}
		p.Shadow(knob, sliderKnob/2, 0, 0, 0, 0.5, style.RGBA(0, 0, 0, 0.15))
		p.Shadow(knob, sliderKnob/2, 0, 1, 3, 0, style.RGBA(0, 0, 0, 0.25))
		p.Fill(knob, style.RGB(255, 255, 255), sliderKnob/2)
	})
	ui.Watch(value.Get, func(_, _ float64) { sl.Repaint() })
	return sl
}

// The measures of a stepper, and how long a half of it is held before it
// steps again, and then between steps, as AppKit's.
const (
	stepHalf           = 32
	stepHold, stepNext = 400 * time.Millisecond, 80 * time.Millisecond
)

// setStepper is a stepper of value, by 1 from lo to hi: a capsule of two
// halves, − and +, one stop of Tab, which the arrows step. changed runs as
// the user stepped it. Label names it.
func setStepper(k tokens, value *ui.Signal[float64], lo, hi int, changed func()) ui.Element {
	c := ui.Current()
	// SliderBase's keys, and its value to assistive technology, which steps
	// it; the halves take the pointer.
	st := ui.SliderBase(value, lo, hi, ui.SliderOptions{Step: 1}).Role(ui.RoleStepper).OnChange(changed)
	half := func(symbol string, by float64) {
		can := func() bool { v := value.Get() + by; return v > float64(lo)-1 && v < float64(hi)+1 }
		step := func() {
			if v := min(max(math.Round(value.Peek()+by), float64(lo)), float64(hi)); v != value.Peek() {
				value.Set(v)
				changed()
			}
		}
		var stop func()
		end := func() {
			if stop != nil {
				stop()
				stop = nil
			}
		}
		var again func()
		again = func() {
			step()
			stop = c.After(stepNext, again)
		}
		ui.OnCleanup(end)
		ui.Box().Style(style.Width(stepHalf), style.Height(style.Fill), style.Align(style.Center), style.Justify(style.Center),
			style.When(can, style.Hover(style.Background(k.setFill)), style.Pressed(style.Background(k.setFill2)))).
			AccessHidden(true).
			OnPointer(func(ev ui.PointerEvent) {
				switch ev.Kind {
				case ui.PointerPress:
					if ev.Button == 0 {
						end()
						st.Focus(ui.FocusOptions{NoRing: true})
						step()
						stop = c.After(stepHold, again)
					}
				case ui.PointerRelease, ui.PointerCancel:
					end()
				}
			}).Children(func() {
			liveSymbol(symbol, 11, func() style.Color {
				if can() {
					return k.setText2
				}
				return k.setText2.Alpha(0.4)
			})
		})
	}
	return st.Style(style.Direction(style.Horizontal), style.Width(2*stepHalf), style.Height(buttonHeight), style.Radius(buttonHeight/2), style.NoShrink(true), raised(k)).Children(func() {
		ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Radius(buttonHeight/2), style.Overflow(style.Clip)).Children(func() {
			half("minus", -1)
			half("plus", 1)
		})
		ui.Box().Style(style.Position(style.Absolute), style.Left(stepHalf-0.5), style.Top(0), style.Bottom(0), style.Width(1), style.Background(k.setLine)).PassThrough(true)
	})
}

// setTile is a tile, tile drawing what it shows, over its name, which
// chooses it too: the one of chosen that value is, i of the n of a
// RadioGroup, in a row of them of equal width. picked runs as the user
// chose it. The arrows stop at the first and the last, where the group's
// go round.
func setTile[T comparable](k tokens, chosen *ui.Signal[T], value T, i, n int, name string, height float32, picked func(), tile func(tile ui.Element)) {
	on := func() bool { return chosen.Get() == value }
	ui.Column().Style(style.Grow(1), style.Basis(0)).Children(func() {
		r := ui.RadioBase(chosen, value).Style(style.Width(style.Fill), style.Height(height), tileLook(k, on)).Label(name).OnChange(picked).
			OnKey(func(ev ui.KeyEvent) bool {
				if ev.Mods != 0 {
					return false
				}
				switch ev.Key {
				case ui.KeyLeft, ui.KeyUp:
					return i == 0
				case ui.KeyRight, ui.KeyDown:
					return i == n-1
				}
				return false
			})
		r.Children(func() { tile(r) })
		tileName(k, name, on).OnClick(func() {
			if chosen.Peek() != value {
				chosen.Set(value)
				picked()
			}
		})
	})
}
