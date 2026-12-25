package app

// The search panel's part of the hotkeys of apps and presets (design.md
// 2.3, 2.5, 2.5b): the Cmd-K items that set and remove one, the recorder
// card that takes the Cmd-K menu's place, and the keycaps of the row
// chosen.

import (
	"strings"

	"github.com/egoist/mygo/plugins/sfsymbols"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/locales"
)

// The recorder card's measures (design.md 2.5b).
const (
	recBoxWidth  = menuWidth - 2*14 // 292
	recBoxHeight = 56
	bigCap       = 32 // a big keycap's height and least width
)

// hotkeyRecorder is the state of the search panel's recorder card.
type hotkeyRecorder struct {
	on    bool
	item  settings.Hotkey
	name  string
	entry entry // what the row chosen opens, for the card's icon
	// mods are the modifiers held, shown before the key comes; pressed
	// the shortcut pressed last, refused with problem.
	mods    ui.Modifiers
	pressed string
	problem string
	// say is read out in the next frame: a problem.
	say string
}

// entryHotkey is the item of the hotkey of what a row opens: an app, a
// preset or an action; ok is false for the others.
func entryHotkey(e entry) (h settings.Hotkey, ok bool) {
	switch {
	case noteItem(e.own) != "":
		return settings.Hotkey{Note: noteItem(e.own)}, true
	case e.calc || e.own != "":
		return h, false
	case e.app != nil:
		return settings.Hotkey{App: e.app.ID}, true
	case e.preset != "":
		return settings.Hotkey{Preset: e.preset}, true
	case e.action != "":
		return actionHotkey(e.action), true
	}
	return h, false
}

// hotkeyActions are the Cmd-K items of the hotkey of h, the item named
// name (copy.md 11.1): set or change it, and remove it when it has one.
func (l *launcher) hotkeyActions(h settings.Hotkey, name string, e entry) []action {
	has := l.g.settings.Hotkey(h) != ""
	label := locales.ActionSetShortcut()
	if has {
		label = locales.ActionChangeShortcut()
	}
	as := []action{{"keyboard", label, nil, func() { l.startRecorder(h, name, e) }, false}}
	if has {
		as = append(as, action{"minus.circle", locales.ActionRemoveShortcut(), nil, func() {
			l.g.removeHotkey(h)
			l.say(locales.HotkeyRemoved(), false)
		}, false})
	}
	return as
}

// entryAccel is the hotkey of what a row opens, "" for none: for
// Gocast's own item, its shortcut as the list under an empty query shows
// it, Settings… ⌘, without one of its own (design.md 2.3, 2.5a).
func (l *launcher) entryAccel(e entry) string {
	if e.own != "" {
		if i := ownIndex(l.own, e.own); i >= 0 {
			return l.own[i].accel
		}
		return ""
	}
	if h, ok := entryHotkey(e); ok {
		return l.g.settings.Hotkey(h)
	}
	return ""
}

// startRecorder shows the recorder card in the Cmd-K menu's place, every
// global shortcut off meanwhile (design.md 2.5b).
func (l *launcher) startRecorder(h settings.Hotkey, name string, e entry) {
	l.menuOpen = false
	l.rec = hotkeyRecorder{on: true, item: h, name: name, entry: e}
	l.g.suspendShortcuts()
	l.recInput.Focus()
	l.redraw()
}

// stopRecorder closes the card, back to the list, the shortcuts on again.
func (l *launcher) stopRecorder() {
	if !l.rec.on {
		return
	}
	l.rec.on = false
	l.g.resumeShortcuts()
	l.input.Focus()
	l.redraw()
}

// recordKey takes every key while the card records: Escape alone cancels;
// a modifier shows as it is held; a shortcut is saved at once, or refused
// with why, the card recording on (design.md 2.5b).
func (l *launcher) recordKey(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputKeyDown, ui.InputKeyUp:
	case ui.InputText, ui.InputCompose, ui.InputCommand:
		return true // nothing typed
	default:
		return false
	}
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		l.stopRecorder()
		return true
	}
	r := &l.rec
	pressed := shortcut.Pressed(ev)
	if pressed == "" || ev.Kind == ui.InputKeyUp { // a modifier, or a key let go
		r.mods = ev.Mods
		if ev.Kind == ui.InputKeyDown && pressed == "" && ev.Mods != 0 {
			r.problem, r.pressed = "", "" // pressing again: recording afresh
		}
		return true
	}
	if ev.Repeat {
		return true
	}
	accel, ok := shortcut.FromEvent(ev)
	var err error
	if !ok {
		err = errHotkeyInvalid
	} else {
		err = l.g.setHotkey(r.item, accel)
	}
	if err != nil {
		l.g.suspendShortcuts() // setHotkey resumed them, refused by the system
		r.pressed, r.problem, r.mods = pressed, l.g.hotkeyProblem(err), ev.Mods
		r.say = r.problem
		return true
	}
	l.rec.on = false // setHotkey resumed the shortcuts
	l.input.Focus()
	n, _ := shortcut.Normalize(accel)
	l.say(locales.HotkeySetTo(shortcut.Glyphs(n)), false)
	return true
}

// recorderCard is the card recording a hotkey: the Cmd-K menu's place
// and glass, 320 wide, its bottom where the menu's is, growing up; over
// a clear layer that cancels on a click outside it (design.md 2.5b).
func (l *launcher) recorderCard(k tokens) {
	c := ui.Current()
	r := &l.rec
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("recorderOutside")
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).AccessHidden(true).OnClick(l.stopRecorder)
	title := locales.HotkeyRecordTitle(r.name)
	hint, hintColor := locales.ShortcutRecordingHint(), k.textOnGlass
	if r.problem != "" {
		hint, hintColor = r.problem, k.danger
	}
	c.Key("recorder")
	// TODO(mygo 1.0): HandleInput is gone: use OnPointer, OnPointerMove, OnKey, OnScroll and OnTouch
	// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
	card := popupMenu(k, 1, 1).Style(s.Right(capsuleInset), s.Bottom(capsuleInset+capsuleHeight+8), s.MaxHeight(400)).
		Role(ui.RoleGroup).Label(title + listSep() + locales.ShortcutRecording()).
		Focusable().FocusRing(false).Bind(&l.recInput).AutoFocus().HandleInput(l.recordKey)
	card.Children(func() {
		ui.Row().Style(s.Height(36), s.NoShrink(true), s.Padding(0, 12, 0, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
			l.recorderIcon(k)
			quotedTitle(k, title, r.name)
		})
		// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(1), s.Background(k.hairline), s.NoShrink(true))
		ui.Column().Style(s.Padding(12, 14, 14, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
			// TODO(mygo 1.0): .Background(k.cardFill) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			box := ui.Row().Style(s.Width(recBoxWidth), s.Height(recBoxHeight), s.Radius(8), s.Background(k.cardFill), s.Justify(s.Center), s.Align(s.Center), s.Gap(6)).AccessHidden(true)
			if r.problem != "" {
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				box.Border(1, k.danger)
			} else {
				// TODO(mygo 1.0): .Border is an attribute now: put s.BorderWidth(…), s.BorderColor(…) in the element's Style, given a signal or a function of the state
				box.Border(2, s.Palette.Accent)
			}
			box.Children(func() {
				old := l.g.settings.Hotkey(r.item)
				// TODO(mygo 1.0): this switch runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
				switch {
				case r.problem != "":
					bigKeycaps(k, shortcut.Caps(r.pressed), k.text)
				case r.mods != 0:
					bigKeycaps(k, shortcut.ModifierCaps(r.mods), k.text)
				case old != "":
					bigKeycaps(k, shortcut.Caps(old), k.textOnGlass)
				default:
					// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(locales.ShortcutRecording()).Style(s.FontSize(13), s.TextColor(k.textOnGlass), s.SingleLine(true))
				}
			})
			// TODO(mygo 1.0): .TextColor(hintColor) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(hint).Style(s.FontSize(12), s.TextColor(hintColor), s.TextAlign(s.Center), s.MaxLines(2), s.Width(recBoxWidth)).AccessHidden(true)
		})
	})
	if r.say != "" {
		c.Announce(r.say)
		r.say = ""
	}
}

// recorderIcon is the icon of the item recording, 16: the app's, a
// preset's square, or an action's.
func (l *launcher) recorderIcon(k tokens) {
	e := l.rec.entry
	if e.action != "" {
		actionSquare(k, e.action, 16, 4, 10, k.textOnGlass)
		return
	}
	// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
	if e.app != nil {
		if b := l.icon(*e.app); b != nil {
			ui.Image(b).Style(s.Width(16), s.Height(16), s.NoShrink(true))
			return
		}
	}
	symbol := "apple.terminal.fill"
	if noteItem(e.own) != "" {
		symbol = ownSymbolOf(e.own)
	}
	// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
		sfsymbols.Symbol(symbol).Size(10).Color(k.text)
	})
}

// quotedTitle is a title of 13 Medium with a name in it, the name alone
// cut at its end (design.md 2.5b: the quotes stay).
func quotedTitle(k tokens, title, name string) {
	before, after := around(title, name)
	if name == "" || !strings.Contains(title, name) {
		before, after, name = title, "", ""
	}
	ui.Row().Style(s.Grow(1), s.Shrink(1)).AccessHidden(true).Children(func() {
		// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		for i, part := range []string{before, name, after} {
			if part == "" {
				continue
			}
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			t := ui.Text(part).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(k.text), s.SingleLine(true), s.NoShrink(true))
			if i == 1 {
				// TODO(mygo 1.0): .Shrink is an attribute now: put s.Shrink(…) in the element's Style, given a signal or a function of the state
				t.Shrink(1)
			}
		}
	})
}

// bigKeycaps are the recorder's keycaps (design.md 2.5b): 32 high, 15
// Medium, 6 apart.
func bigKeycaps(k tokens, caps []string, color s.Color) {
	for _, cp := range caps {
		// TODO(mygo 1.0): .Background(k.keycap) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Box().Style(s.Height(bigCap), s.MinWidth(bigCap), s.Padding(0, 8), s.Radius(7), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			ui.Text(cp).Style(s.FontSize(15), s.FontWeight(500), s.TextColor(color), s.SingleLine(true))
		})
	}
}

// rowKeycaps are the keycaps of the hotkey of the row chosen, before its
// tag, 8 from it (design.md 2.3).
func rowKeycaps(k tokens, accel string) {
	if accel == "" {
		return
	}
	ui.Row().Style(s.NoShrink(true), s.Margin(0, -2, 0, 0)).Children(func() { keycaps(k, shortcut.Caps(accel), 12) })
}

// hotkeySpoken is what assistive technology reads after a row's label
// when it has a hotkey (copy.md 11.4): ", shortcut Option Command T".
func hotkeySpoken(accel string) string {
	if accel == "" {
		return ""
	}
	return listSep() + locales.HotkeySpoken(shortcut.Spoken(accel))
}

// presetName is the name of the preset with the ID, as its row shows it.
func (l *launcher) presetName(id string) string {
	if j := presets.Find(l.g.presets, id); j >= 0 {
		return presetTitle(l.g.presets[j])
	}
	return id
}
