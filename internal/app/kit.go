package app

// kit.go is Gocast's one set of components, drawn with the tokens of
// theme.go, which the search panel, the floating terminal and Settings
// share (design.md 8): the glass and its tint, the windows' outline and
// shadow, the search panel's list rows, sections and dividers, the
// capsules, the keycaps, the popup menus, the round buttons and Gocast's
// mark. Neither window draws its own kind of any of them.

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"time"

	"github.com/egoist/mygo/plugins/glass"
	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/icon"
)

// The glass windows' and their parts' measures (design.md 1.4, 2.4, 2.5,
// 3.2, 3.4), in DIPs.
const (
	panelRadius      = 26 // both glass windows
	panelBorderWidth = 0.5
	capsuleHeight    = 36
	menuWidth        = 320
	menuMaxHeight    = 300
	menuRowHeight    = 32
	menuPad          = 6  // around a popup menu's rows
	menuNameGap      = 12 // the least between a row's name and keys
	menuRowPad       = 8  // in a row, before its icon
	menuRowPadR      = 6  // in a row, after its keys
	// menuTextInset is where a popup menu's rows start their icon, from
	// its left edge, as its filter field and title do; menuTextInsetR
	// where they end their keys, from its right edge, as its filter field
	// does: 12, 20 from the search panel's, on its right line (design.md
	// 2.1a).
	menuTextInset   = menuPad + menuRowPad
	menuTextInsetR  = menuPad + menuRowPadR
	roundButtonSize = 32

	// rightLine is the line, from the search panel's right edge, the ends
	// of what is at its right are on (design.md 2.1a): a row's tag (list
	// 8, row 12), the actions capsule's last key (inset 8, border 1,
	// capsulePadR 3, segmentPadR 8), a popup menu's keys (inset 8,
	// menuPad 6, menuRowPadR 6), the search bar's spinner (its padding).
	rightLine = 20
)

// --- Glass ---

// panelGlass is the material of the search panel, the capsules and the
// popup menus: the system's Liquid Glass under the tint where it has it,
// else the tint opaque (older macOS, Reduce Transparency), design.md 2.1.
type panelGlass struct{ fallback, tint s.Color }

// glassOf is the glass under the tint at alpha (searchTint,
// terminalTint).
func glassOf(k tokens, alpha float32) panelGlass {
	return panelGlass{fallback: k.glassTint, tint: k.glassTint.Alpha(alpha)}
}

func (g panelGlass) NativeGlass() (ui.NativeGlassSpec, bool) {
	return glass.Glass{Native: true}.NativeGlass()
}

func (g panelGlass) PaintMaterial(p *ui.Painter, box ui.Rect, radii [4]float32) {
	if p.NativeGlassSupported() && !p.Preferences().ReduceTransparency {
		p.Hole(box, radii)
		if g.tint.A > 0 {
			p.FillRadii(box, radii, g.tint)
		}
		return
	}
	p.FillRadii(box, radii, g.fallback)
}

// glassFill is the tint at alpha over a window whose own material is the
// glass (the floating terminal), or the tint opaque where the window has
// no material (c.Vibrancy is false: older macOS, Reduce Transparency), as
// panelGlass does.
func glassFill(k tokens, alpha float32) s.Color {
	c := ui.Current()
	// TODO(mygo 1.0): c.Vibrancy() returns a ui.Reader[bool] in 1.0: read it with Get in a binding to follow it
	if c.Vibrancy() {
		return k.glassTint.Alpha(alpha)
	}
	return k.glassTint
}

// panelOutline outlines a glass window, as both have it (design.md 3.2).
func panelOutline(e ui.Element, k tokens) ui.Element {
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Radius is an attribute now: put s.Radius(…) in the element's Style, given a signal or a function of the state
	return e.Radius(panelRadius).Border(panelBorderWidth, k.panelBorder)
}

// panelShadow is the glass windows' shadow, for a panel drawn in a larger
// window (the search panel): 0 24 70.
func panelShadow(e ui.Element, k tokens) ui.Element {
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	return e.Shadow(0, 24, 70, 0, k.panelShadow)
}

// The room the shadow takes around a panel: about its blur past its
// offset on each side.
const shadowLeft, shadowTop, shadowBottom = 72, 48, 96

// --- Gocast's mark ---

// logoPNG is Gocast's mark, icon/make-icon.py's template image:
// 20 DIP (40 px), black on transparent (design.md 1.6).
var logoPNG = icon.Logo

// logoBitmap is logoPNG in white, keeping its alpha, so that a tint
// (which multiplies) draws it in the tint's color; made once.
var logoBitmap *ui.Bitmap

func gocastLogo() *ui.Bitmap {
	if logoBitmap == nil {
		logoBitmap = templateBitmap(logoPNG)
	}
	return logoBitmap
}

// templateBitmap makes a bitmap of a template image's alpha, in white;
// nil if the PNG can't be read.
func templateBitmap(data []byte) *ui.Bitmap {
	src, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return nil
	}
	b := src.Bounds()
	img := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	for y := 0; y < b.Dy(); y++ {
		for x := 0; x < b.Dx(); x++ {
			_, _, _, a := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			img.SetNRGBA(x, y, color.NRGBA{255, 255, 255, uint8(a >> 8)})
		}
	}
	return ui.NewBitmap(img)
}

// gocastMark is Gocast's mark at the start of the search bar and the
// terminal's tab bar, the shape of the tray's (design.md 1.6): the
// template image drawn at 20×20 in textSecondaryOnGlass, so it follows
// light and dark.
func gocastMark(k tokens) ui.Element {
	logo := gocastLogo()
	return ui.Box().Style(s.Width(20), s.Height(20), s.NoShrink(true)).AccessHidden(true).Draw(func(p *ui.Painter, r ui.Rect) {
		p.ImageRegion(logo, ui.Rect{}, r, ui.ImageOptions{Tint: k.textOnGlass})
	})
}

// --- Keycaps ---

// keycap draws a key of a shortcut, as ⌘ or K, in menus and Settings;
// assistive technology skips it (the control says its shortcut).
func keycap(k tokens, label string, size float32) {
	keycapColored(k, label, size, k.keycapText)
}

// keycapColored is keycap, its label in color: faded in a dimmed row.
func keycapColored(k tokens, label string, size float32, color s.Color) {
	// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(20), s.MinWidth(20), s.Padding(0, 5), s.Radius(5), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center)).AccessHidden(true).Children(func() {
		capLabel(label, size, color)
	})
}

// capLabel is the label of a keycap, moved by capNudge to look centered.
func capLabel(label string, size float32, color s.Color) ui.Element {
	t := ui.Text(label).Style(s.FontSize(size), s.TextColor(color), s.SingleLine(true))
	// A margin on one side moves the centered text by half of it.
	if n := capNudge(label); n > 0 {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		t.Margin(2*n, 0, 0, 0)
	} else if n < 0 {
		// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
		t.Margin(0, 0, -2*n, 0)
	}
	return t
}

// capNudge is how far a keycap's label moves down (up if negative) for
// its ink to sit in the middle of the key. The text's line box is
// centered, which leaves glyphs standing on the baseline (letters, digits,
// ⌘⇧⌥) 0.5–0.75 DIP low, and arrows, on the math axis, 0.75 DIP high, as
// measured on 2× captures (12 and 13 pt). ⌃ and ` are drawn high by
// design, as in menus, and stay.
func capNudge(label string) float32 {
	switch label {
	case "↵", "↩", "↑", "↓", "←", "→", "⇥":
		return 0.75
	case "⌃", "`":
		return 0
	}
	return -0.5
}

// keycaps draws the keys of a shortcut, 4 apart.
func keycaps(k tokens, caps []string, size float32) {
	keycapsColored(k, caps, size, k.keycapText)
}

// keycapsColored is keycaps, their labels in color.
func keycapsColored(k tokens, caps []string, size float32, color s.Color) {
	ui.Row().Style(s.Gap(4), s.Align(s.Center), s.NoShrink(true)).AccessHidden(true).Children(func() {
		for _, cp := range caps {
			keycapColored(k, cp, size, color)
		}
	})
}

// outlineKeycaps draws the keys of a shortcut in an actions capsule
// (design.md 2.4): 22 high, outlined in the hairline, not filled.
func outlineKeycaps(k tokens, color s.Color, caps ...string) {
	ui.Row().Style(s.Gap(capGap), s.Align(s.Center), s.NoShrink(true)).AccessHidden(true).Children(func() {
		for _, cp := range caps {
			// TODO(mygo 1.0): .Border(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.BorderWidth(func() … {…}), s.BorderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(s.Height(outlineCap), s.MinWidth(outlineCap), s.Padding(0, outlineCapPad), s.Radius(6), s.BorderWidth(1), s.BorderColor(k.hairline), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
				capLabel(cp, 12, color)
			})
		}
	})
}

// --- Capsules ---

// capsule is a glass capsule floating at the bottom of a glass window,
// bottom from its bottom (8 in the search panel, 12 in the terminal; in
// the search bar alone, centred in it: capsuleBottom): place it with Left
// or Right, and fill it.
func capsule(k tokens, bottom float32) ui.Element {
	// The capsules are the system's glass, as the panel: MyGo's glass
	// over the window's would show what the window painted under it,
	// nothing, as gray.
	e := ui.Row().Style(s.Position(s.Absolute), s.Bottom(bottom), s.Height(capsuleHeight), s.Radius(capsuleHeight/2), s.Align(s.Center))
	if k.overlay.A > 0 {
		return overlaid(e, k)
	}
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	return e.Material(glassOf(k, searchTint)).Border(1, k.capsuleBorder).Shadow(0, 4, 12, 0, s.RGBA(0, 0, 0, 0.12))
}

// overlaid fills a capsule, card or popup menu with the tokens' overlay,
// where they have one, in place of the glass (design.md 3.3b): on the
// Ghostty look's opaque dark gray, glass would show the same gray, and
// blur; a shade lighter, outlined, with a deeper shadow, it floats.
func overlaid(e ui.Element, k tokens) ui.Element {
	// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
	// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
	return e.Background(k.overlay).Border(1, k.capsuleBorder).Shadow(0, 8, 24, 0, s.RGBA(0, 0, 0, 0.40))
}

// actionsCapsule is the capsule of actions at the bottom right, inset
// from the right and bottom from the bottom, as wide as its segments are,
// never shortened (design.md 2.4): the notice capsule beside it gives way.
func actionsCapsule(k tokens, inset, bottom float32, segs ...segment) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("actions")
	e := capsule(k, bottom)
	// TODO(mygo 1.0): .Gap is an attribute now: put s.Gap(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
	// TODO(mygo 1.0): .Right is an attribute now: put s.Right(…) in the element's Style, given a signal or a function of the state
	e.Right(inset).Shrink(0).Padding(0, capsulePadR, 0, capsulePadL).Gap(segmentGap).Children(func() {
		for _, sg := range segs {
			sg.draw(k)
		}
	})
}

// The measures of an actions capsule: its padding, left and right; the
// gap between its segments; a segment's padding, left and right, and the
// gap between its name and keys; a key's least width, padding and the gap
// between keys (outlineKeycaps).
const (
	capsulePadL, capsulePadR, segmentGap  = 6, 3, 4
	segmentPadL, segmentPadR, segmentKeys = 8, 8, 8
	outlineCap, outlineCapPad, capGap     = 22, 5, 4
)

// actionsCapsuleWidth is the width of the actions capsule of segs, its
// border included, as laid out.
func actionsCapsuleWidth(segs ...segment) float32 {
	c := ui.Current()
	return capsuleWidthOf(func(text string, size float32) float32 {
		// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
		w, _ := c.MeasureText(0, ui.Span{Text: text, Style: s.FontSize(size)})
		return w
	}, segs...)
}

// capsuleWidthOf is actionsCapsuleWidth, the texts' widths given by
// measure.
func capsuleWidthOf(measure func(text string, size float32) float32, segs ...segment) float32 {
	w := float32(capsulePadL + capsulePadR + 2) // and the 1 DIP border
	for i, sg := range segs {
		if i > 0 {
			w += segmentGap
		}
		w += segmentPadL + measure(sg.label, 13) + segmentKeys + segmentPadR
		for j, cp := range sg.caps {
			if j > 0 {
				w += capGap
			}
			w += max(outlineCap, measure(cp, 12)+2*outlineCapPad+2) // and its border
		}
	}
	return w
}

// noticeRoom is the most a notice capsule may take beside an actions
// capsule actions wide, in a window width wide (design.md 2.4): the
// window less both, the insets at both sides and 8 between.
func noticeRoom(width, actions float32) float32 {
	return width - actions - 24
}

// segment is a clickable part of an actions capsule, its action's name
// and keys, in the selection color while pressed. dim draws it for an
// action that can't be taken.
type segment struct {
	label string
	color s.Color
	mods  ui.Modifiers
	key   ui.Key
	caps  []string
	dim   bool
	act   func()
}

func (sg segment) draw(k tokens) {
	label, color, caps, dim, act := sg.label, sg.color, sg.caps, sg.dim, sg.act
	seg := ui.Row().Style(s.Height(capsuleHeight-6), s.Radius(14), s.Padding(0, segmentPadR, 0, segmentPadL), s.Gap(segmentKeys), s.Align(s.Center), s.NoShrink(true)).Label(label).KeyShortcuts(sg.mods, sg.key)
	if dim {
		// Dimmed by its colors, as opacity under glass draws the glass
		// dark.
		color = color.Alpha(0.4)
		seg.AccessDisabled(true)
	} else {
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if seg.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			seg.Background(k.selection)
		}
		seg.OnClick(act)
	}
	capColor := k.textOnGlass
	if dim {
		capColor = capColor.Alpha(0.4)
	}
	seg.Children(func() {
		// TODO(mygo 1.0): .TextColor(color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(13), s.TextColor(color), s.SingleLine(true), s.NoShrink(true))
		outlineKeycaps(k, capColor, caps...)
	})
}

// notice is what a notice capsule says, at the bottom left.
type notice struct {
	icon             string
	iconColor, color s.Color
	text             string
	size             float32 // of the text: 12 unless set
	// extra comes after the text: a button, the × that dismisses.
	extra func()
}

// noticeCapsule shows a notice at the bottom left, inset from the left
// and bottom from the bottom, at most maxWidth wide,
// its text cut at the end if it must, which its label and tooltip say
// whole; fading in and out (design.md 2.4, 3.6).
func noticeCapsule(k tokens, inset, bottom, maxWidth float32, n notice) {
	c := ui.Current()
	size := n.size
	if size == 0 {
		size = 12
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("notice")
	e := capsule(k, bottom).Style(s.Left(inset), s.MaxWidth(maxWidth), s.Padding(0, 14), s.Gap(6)).Label(n.text).Tooltip(n.text)
	if n.extra != nil {
		// TODO(mygo 1.0): .Padding is an attribute now: put s.Padding(…) in the element's Style, given a signal or a function of the state
		e.Padding(0, 8, 0, 14)
	}
	if !c.Preferences().ReduceMotion {
		// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
		fade := &ui.Motion{Opacity: 0}
		// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
		// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
		e.Transition(ui.ElementTransition{Enter: fade, Exit: fade, Duration: 150 * time.Millisecond})
	}
	e.Children(func() {
		sfsymbols.Symbol(n.icon).Size(14).Color(n.iconColor)
		// TODO(mygo 1.0): .FontSize(size) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.FontSize(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .TextColor(n.color) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(n.text).Style(s.FontSize(size), s.TextColor(n.color), s.SingleLine(true), s.Shrink(1)).AccessHidden(true)
		if n.extra != nil {
			n.extra()
		}
	})
}

// capsuleButton is a small button inside a capsule (design.md 3.6): 24
// high, round, in the selection gray.
func capsuleButton(k tokens, label string, act func()) {
	// TODO(mygo 1.0): .Background(k.selection) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	b := ui.Row().Style(s.Height(24), s.Radius(12), s.Padding(0, 10), s.Align(s.Center), s.NoShrink(true), s.Background(k.selection)).Role(ui.RoleButton).Label(label).OnClick(act)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(k.selection.Alpha(2))
	}
	// TODO(mygo 1.0): .Margin is an attribute now: put s.Margin(…) in the element's Style, given a signal or a function of the state
	b.Margin(0, 0, 0, 6).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(12), s.TextColor(k.text), s.SingleLine(true))
	})
}

// dismissButton is the × of a notice capsule.
func dismissButton(k tokens, label string, act func()) {
	ui.Box().Style(s.Width(20), s.Height(20), s.Radius(10), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Role(ui.RoleButton).Label(label).Tooltip(label).
		OnClick(act).Children(func() {
		sfsymbols.Symbol("xmark").Size(10).Color(k.textOnGlass)
	})
}

// --- Popup menus ---

// popupMenu is a menu drawn in its window, on glass (design.md 2.5): the
// actions menu (Cmd-K) and the terminal's new tab menu. Place it with
// Absolute's edges; origin is the corner it grows from, as TransformOrigin.
func popupMenu(k tokens, originX, originY float32) ui.Element {
	c := ui.Current()
	// TODO(mygo 1.0): ui.Motion is gone: an element enters and exits with the attributes s.Enter(…) and s.Exit(…), animated by ui.Animate(…) (see docs/ui/migration.md#animation)
	enter := &ui.Motion{Opacity: 0, Scale: 0.97}
	// TODO(mygo 1.0): an element's transition is the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…) in 1.0: as the old one, name Position, Size, Colors and Shadow where it named nothing, and give it Animation: ui.Animation{Duration: 200 * time.Millisecond, Ease: ui.EaseOut} where it had no Duration (see docs/ui/migration.md#animation)
	tr := ui.ElementTransition{Enter: enter, Exit: enter, Duration: 120 * time.Millisecond, ExitDuration: 80 * time.Millisecond}
	if c.Preferences().ReduceMotion {
		fade := &ui.Motion{Opacity: 0}
		tr = ui.ElementTransition{Enter: fade, Exit: fade, Duration: 80 * time.Millisecond}
	}
	e := ui.Column().Style(s.Position(s.Absolute), s.Width(menuWidth), s.MaxHeight(menuMaxHeight), s.Radius(12))
	if k.overlay.A > 0 {
		overlaid(e, k)
	} else {
		// TODO(mygo 1.0): .Shadow is an attribute now: put s.Shadow(s.BoxShadow{X, Y, Blur, Spread, Color}) in the element's Style, given a signal or a function of the state; an element's shadows, outer and inset, are one s.Shadow(first, more…), in their order
		// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
		e.Material(glassOf(k, searchTint)).Border(1, k.capsuleBorder).Shadow(0, 8, 24, 0, s.RGBA(0, 0, 0, 0.20))
	}
	// TODO(mygo 1.0): transitions are the attribute ui.Animate(&ui.Transition{…}), with s.Enter(…) and s.Exit(…), in 1.0
	// TODO(mygo 1.0): a transform's origin is an attribute in 1.0 (s.Origin(x, y), fractions of the box, its center when not set)
	// TODO(mygo 1.0): .Clip is an attribute now: put s.Overflow(s.Clip) in the element's Style, given a signal or a function of the state
	return e.Clip().TransformOrigin(originX, originY).Transition(tr)
}

// menuFieldH is the height of a popup menu's field with its hairline.
const menuFieldH = 37

// menuField is the top of a popup menu, 36 high, over a hairline, for its
// filter field, which starts where the rows' icons do and ends where their
// keys do (design.md 2.5).
func menuField(k tokens, field func()) {
	ui.Row().Style(s.Height(menuFieldH-1), s.NoShrink(true), s.Padding(0, menuTextInsetR, 0, menuTextInset), s.Align(s.Center)).Children(field)
	// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(1), s.Background(k.hairline), s.NoShrink(true))
}

// menuItems is the scrolling list of a popup menu's rows.
func menuItems(rows func()) {
	ui.ScrollView().Style(s.Shrink(1)).Children(func() {
		ui.Column().Style(s.Padding(menuPad)).Children(rows)
	})
}

// menuRow is a row of a popup menu: an icon, its name, then at the right
// a note (a folder) or keys, in the selection gray when chosen.
func menuRow(k tokens, icon, label, note string, caps []string, chosen bool, act func()) {
	menuRowDim(k, icon, label, note, caps, chosen, false, act)
}

// menuRowDim is menuRow, dimmed for an action that can't be taken (the
// calculator's with no answer, design.md 2.3a): its colors faded, as an
// actions capsule's segment, and not clickable.
func menuRowDim(k tokens, icon, label, note string, caps []string, chosen, dim bool, act func()) {
	c := ui.Current()
	bg := s.Transparent
	if chosen {
		bg = k.selection
	}
	text, secondary := k.text, k.textOnGlass
	if dim {
		text, secondary = text.Alpha(0.4), secondary.Alpha(0.4)
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(label)
	r := ui.Row().Style(s.Height(menuRowHeight), s.Padding(0, menuRowPadR, 0, menuRowPad), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Background(bg)).
		Role(ui.RoleMenuItem).Label(label)
	if dim {
		r.AccessDisabled(true)
	} else {
		r.OnClick(act)
	}
	r.Children(func() {
		if icon != "" {
			sfsymbols.Symbol(icon).Size(16).Color(text)
		}
		// The name cut at its end, the keys whole, 12 apart at least
		// (design.md 2.5): the row's 8 and 4.
		// TODO(mygo 1.0): .TextColor(text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(13), s.TextColor(text), s.SingleLine(true), s.Shrink(1), s.Grow(1), s.Margin(0, menuNameGap-8, 0, 0))
		if note != "" {
			// TODO(mygo 1.0): .TextColor(secondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(note).Style(s.FontSize(12), s.TextColor(secondary), s.SingleLine(true), s.Shrink(1))
		}
		if len(caps) > 0 {
			keycapsColored(k, caps, 12, secondary)
		}
	})
}

// menuRowDanger is menuRow for an action that can't be undone (the search
// panel's Uninstall…, design.md 2.5c): its icon and name in the system's
// red (destructive), its keys and chosen gray as any row's.
func menuRowDanger(k tokens, icon, label string, caps []string, chosen bool, act func()) {
	c := ui.Current()
	bg := s.Transparent
	if chosen {
		bg = k.selection
	}
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key(label)
	ui.Row().Style(s.Height(menuRowHeight), s.Padding(0, menuRowPadR, 0, menuRowPad), s.Radius(8), s.Gap(8), s.Align(s.Center), s.Background(bg)).
		Role(ui.RoleMenuItem).Label(label).OnClick(act).Children(func() {
		if icon != "" {
			sfsymbols.Symbol(icon).Size(16).Color(k.destructive)
		}
		// TODO(mygo 1.0): .TextColor(k.destructive) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(label).Style(s.FontSize(13), s.TextColor(k.destructive), s.SingleLine(true), s.Shrink(1), s.Grow(1), s.Margin(0, menuNameGap-8, 0, 0))
		if len(caps) > 0 {
			keycapsColored(k, caps, 12, k.textOnGlass)
		}
	})
}

// menuTitle is the small title over a popup menu's rows.
func menuTitle(k tokens, title string) {
	// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Text(title).Style(s.FontSize(12), s.TextColor(k.textOnGlass), s.Padding(6, menuRowPad, 4, menuRowPad), s.SingleLine(true))
}

// menuSeparator separates groups of a popup menu's rows.
func menuSeparator(k tokens) {
	// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(1), s.Background(k.hairline), s.Margin(4, 8), s.NoShrink(true))
}

// --- The search panel's list (design.md 2.3, 2.5a) ---

// The measures of the search panel's list: a row, its icon's cell (an app
// icon's frame: macOS app icons have about 10% clear around them), a
// preset's square and a letter avatar in it, a section's title, a divider
// with the room over and under it.
const (
	rowHeight             = 40
	iconCell              = 26
	iconSize              = 22
	sectionHeight         = 28
	dividerHeight         = 9
	listInset             = 8                     // the list's padding, left and right
	listRowPadR           = rightLine - listInset // a row's padding at its right
	listTextLeft  float32 = 54
)

// listRow is a row of the search panel's list: left 10, an icon in its
// cell, 10, the title starting 54 from the panel's edge (the list's 8
// included), then the rest, 12 from the right; in the selection gray when
// chosen (a ui.List draws its own).
func listRow(k tokens, chosen bool, children func()) ui.Element {
	r := ui.Row().Style(s.Height(rowHeight), s.NoShrink(true), s.Padding(0, listRowPadR, 0, 10), s.Gap(10), s.Align(s.Center), s.Radius(8))
	if chosen {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		r.Background(k.selection)
	}
	return r.Children(children)
}

// listIcon is a row's icon cell, its icon centered in it.
func listIcon(icon func()) ui.Element {
	return ui.Box().Style(s.Width(iconCell), s.Height(iconCell), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(icon)
}

// listSymbol is a row's icon cell with a symbol, 16, secondary.
func listSymbol(k tokens, symbol string) {
	listIcon(func() { sfsymbols.Symbol(symbol).Size(16).Color(k.textOnGlass) })
}

// presetSquare is a preset's icon: a terminal on a keycap-gray square.
func presetSquare(k tokens) { symbolSquare(k, "apple.terminal.fill") }

// symbolSquare is a symbol on a keycap-gray square, as a preset's icon:
// Gocast's own rows in the results, as the clipboard history's.
func symbolSquare(k tokens, symbol string) {
	listIcon(func() {
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Width(iconSize), s.Height(iconSize), s.Radius(6), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center)).Children(func() {
			sfsymbols.Symbol(symbol).Size(13).Color(k.text)
		})
	})
}

// listTitle is a row's name, 14.
func listTitle(k tokens, title string) ui.Element {
	// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(title).Style(s.FontSize(14), s.TextColor(k.text), s.SingleLine(true), s.Shrink(1))
}

// listNoteMax is the most a row's subtitle, or the folder at its right,
// takes: 40% of the row (design.md 2.3, 2.5a).
const listNoteMax = (panelWidth - 2*listInset) * 0.4

// listTitleLeast is the least a row's title keeps of its width as its
// subtitle takes room (design.md 2.3).
const listTitleLeast = 160

// listNote is the gray text at a row's right, 12. It reaches noteBearing
// past the row's padding: its glyphs end inside their advance (应用 1.5,
// a digit 1.5, App and ~ 0.5 in), and then end within 1 of the right line
// the keys at the right end on (design.md 2.1a).
func listNote(k tokens, note string) ui.Element {
	// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	return ui.Text(note).Style(s.FontSize(12), s.TextColor(k.textOnGlass), s.SingleLine(true), s.Margin(0, -noteBearing, 0, 0))
}

// noteBearing is how much of a 12 text's advance, at its right, is
// commonly blank.
const noteBearing = 1

// listSection is the title of a section of rows: 28 high, 12 Medium,
// secondary, aligned with the rows' titles, 6 over its bottom.
func listSection(k tokens, title, label string) {
	ui.Column().Style(s.Height(sectionHeight), s.NoShrink(true), s.Justify(s.End), s.Padding(0, 0, 6, listTextLeft-listInset)).
		Label(label).Children(func() {
		// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(title).Style(s.FontSize(12), s.FontWeight(500), s.TextColor(k.textOnGlass), s.SingleLine(true)).AccessHidden(true)
	})
}

// listDivider separates sections of rows: a hairline, 10 in from the
// rows' sides, 4 over and under.
func listDivider(k tokens) {
	// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Height(1), s.Margin(4, 10), s.Background(k.hairline), s.NoShrink(true)).AccessHidden(true)
}

// --- Buttons ---

// roundButton is a round button with a symbol on glass (design.md 3.4): no
// background, the selection gray while pressed or while on (its menu
// open).
func roundButton(k tokens, symbol, tip string, on bool) ui.Element {
	b := ui.Box().Style(s.Width(roundButtonSize), s.Height(roundButtonSize), s.Radius(roundButtonSize/2), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).
		Role(ui.RoleButton).Label(tip).Tooltip(tip)
	// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
	if on || b.Pressed() {
		// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
		b.Background(k.selection)
	}
	b.Children(func() { sfsymbols.Symbol(symbol).Size(14).Color(k.textOnGlass) })
	return b
}
