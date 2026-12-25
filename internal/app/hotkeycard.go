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
	// say is read out, a problem, as sayN counts it said.
	say  string
	sayN int
}

// recLook is what the recorder card's box and hint show.
type recLook struct {
	problem, pressed, old string
	mods                  ui.Modifiers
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
	// The card takes the focus as it shows (recorderCard).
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
	defer l.redraw()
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
		r.sayN++
		return true
	}
	l.rec.on = false // setHotkey resumed the shortcuts
	l.input.Focus()
	n, _ := shortcut.Normalize(accel)
	l.say(locales.HotkeySetTo(shortcut.Glyphs(n)), false)
	return true
}

// keyInput is a key event as an InputEvent of kind, as the shortcut
// package reads keys.
func keyInput(kind ui.InputKind, ev ui.KeyEvent) ui.InputEvent {
	return ui.InputEvent{Kind: kind, Key: ev.Key, Physical: ev.Physical, Code: ev.Code, Mods: ev.Mods, Repeat: ev.Repeat}
}

// recorderCard is the card recording a hotkey: the Cmd-K menu's place
// and glass, 320 wide, its bottom where the menu's is, growing up; over
// a clear layer that cancels on a click outside it (design.md 2.5b).
func (l *launcher) recorderCard(k tokens) {
	c := ui.Current()
	r := &l.rec
	ui.Box().Style(s.Position(s.Absolute), s.Left(0), s.Top(0), s.Right(0), s.Bottom(0)).AccessHidden(true).OnClick(l.stopRecorder)
	title := locales.HotkeyRecordTitle(r.name)
	look := l.of(func() recLook {
		return recLook{problem: r.problem, pressed: r.pressed, old: l.g.settings.Hotkey(r.item), mods: r.mods}
	})
	problem := func() bool { return look().problem != "" }
	card := popupMenu(k, 1, 1).Style(s.Right(capsuleInset), s.Bottom(capsuleInset+capsuleHeight+8), s.MaxHeight(400)).
		Role(ui.RoleGroup).Label(title + listSep() + locales.ShortcutRecording()).
		Focusable().FocusRing(false).Ref(&l.recInput).AutoFocus().
		OnKey(func(ev ui.KeyEvent) bool { return l.recordKey(keyInput(ui.InputKeyDown, ev)) }).
		OnKeyUp(func(ev ui.KeyEvent) bool { return l.recordKey(keyInput(ui.InputKeyUp, ev)) })
	card.Children(func() {
		ui.Row().Style(s.Height(36), s.NoShrink(true), s.Padding(0, 12, 0, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
			l.recorderIcon(k)
			quotedTitle(k, title, r.name)
		})
		ui.Box().Style(s.Height(1), s.Background(k.hairline), s.NoShrink(true))
		ui.Column().Style(s.Padding(12, 14, 14, 14), s.Gap(8), s.Align(s.Center)).Children(func() {
			ui.Row().Style(s.Width(recBoxWidth), s.Height(recBoxHeight), s.Radius(8), s.Background(k.cardFill), s.Justify(s.Center), s.Align(s.Center), s.Gap(6),
				s.BorderWidth(2), s.BorderColor(s.Palette.Accent), s.When(problem, s.BorderWidth(1), s.BorderColor(k.danger))).AccessHidden(true).Children(func() {
				ui.DynamicOn(look, func(v recLook) {
					switch {
					case v.problem != "":
						bigKeycaps(k, shortcut.Caps(v.pressed), k.text)
					case v.mods != 0:
						bigKeycaps(k, shortcut.ModifierCaps(v.mods), k.text)
					case v.old != "":
						bigKeycaps(k, shortcut.Caps(v.old), k.textOnGlass)
					default:
						ui.Text(locales.ShortcutRecording()).Style(s.FontSize(13), s.TextColor(k.textOnGlass), s.SingleLine(true))
					}
				})
			})
			ui.Text(func() string {
				if p := look().problem; p != "" {
					return p
				}
				return locales.ShortcutRecordingHint()
			}).Style(s.FontSize(12), s.TextColor(k.textOnGlass), s.When(problem, s.TextColor(k.danger)), s.TextAlign(s.Center), s.MaxLines(2), s.Width(recBoxWidth)).AccessHidden(true)
		})
	})
	// What it says, a problem, assistive technology reads.
	ui.Watch(l.of(func() int { return r.sayN }), func(int, int) {
		if r.say != "" {
			c.Announce(r.say)
			r.say = ""
		}
	})
}

// recorderIcon is the icon of the item recording, 16: the app's, a
// preset's square, or an action's.
func (l *launcher) recorderIcon(k tokens) {
	e := l.rec.entry
	if e.action != "" {
		actionSquare(k, e.action, 16, 4, 10, k.textOnGlass)
		return
	}
	symbol := "apple.terminal.fill"
	if noteItem(e.own) != "" {
		symbol = ownSymbolOf(e.own)
	}
	dyn(&l.model, func() *ui.Bitmap {
		if e.app == nil {
			return nil
		}
		return l.icon(*e.app)
	}, func(b *ui.Bitmap) {
		if b != nil {
			ui.Image(b).Style(s.Width(16), s.Height(16), s.NoShrink(true))
			return
		}
		ui.Box().Style(s.Width(16), s.Height(16), s.Radius(4), s.Background(k.keycap), s.Align(s.Center), s.Justify(s.Center), s.NoShrink(true)).Children(func() {
			sfsymbols.Symbol(symbol).Size(10).Color(k.text)
		})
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
		for i, part := range []string{before, name, after} {
			if part == "" {
				continue
			}
			ui.Text(part).Style(s.FontSize(13), s.FontWeight(500), s.TextColor(k.text), s.SingleLine(true), s.Shrink(b2f(i == 1)))
		}
	})
}

// bigKeycaps are the recorder's keycaps (design.md 2.5b): 32 high, 15
// Medium, 6 apart.
func bigKeycaps(k tokens, caps []string, color s.Color) {
	for _, cp := range caps {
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
