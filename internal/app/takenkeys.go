package app

// The shortcuts that do not work as they are set (copy.md 28.3): one that
// went to another item as the Macs were synced, which the search panel says
// once and its row until it is dismissed; and one the system or another app
// has on this Mac, which stays set, here and on the other Macs.

import (
	"log"

	"github.com/egoist/mygo/style"

	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/locales"
)

// A shortcut is that of row, 1 to 3, of Gocast's own, as in ownShortcuts, or
// with row 0 the hotkey of h.

// keyNote is what the row of a shortcut says under its name, no text for
// nothing: in the warning's color when warn; with a × when dismiss, which
// dismissKeyNote does, and the recorder then empty. tip is the row's
// tooltip, spoken what assistive technology reads after the row's name and
// shortcut.
type keyNote struct {
	text, tip, spoken string
	warn, dismiss     bool
}

func (g *gocast) keyNote(row int, h settings.Hotkey) keyNote {
	if g.takenHere(row, h) {
		if row > 0 && g.prefs != nil && g.prefs.problem[row] != "" {
			return keyNote{} // its row says so (registerShortcuts)
		}
		n := keyNote{text: locales.HotkeyTakenHere(), spoken: locales.HotkeyTakenHereSpoken(), warn: true}
		if g.settings.SyncSettings {
			n.tip = locales.HotkeyTakenHereTip()
		}
		return n
	}
	for _, t := range g.givenKeys() {
		if t.row == row && t.item == h {
			text := locales.HotkeyGiven(shortcut.Glyphs(t.Accel), t.by)
			return keyNote{text: text, spoken: text, dismiss: true}
		}
	}
	return keyNote{}
}

// dismissKeyNote is the × of a keyNote.
func (g *gocast) dismissKeyNote(row int, h settings.Hotkey) {
	if g.settingsSync != nil {
		g.settingsSync.Dismiss(setsync.KeyOf(row, h))
		g.prefsChanged()
	}
}

// takenHere reports whether the shortcut is set, and does not work on this
// Mac: the system refused it, or Gocast has it for something else here.
// What is set stays so: it is not this Mac's to change for the others.
func (g *gocast) takenHere(row int, h settings.Hotkey) bool {
	if row > 0 {
		return *g.shortcutRows()[row].key == ""
	}
	st, ok := g.hotkeyStates[h]
	return ok && (st == hotkeyTaken || st == hotkeyConflict)
}

// retryOwnShortcuts tries again those of Gocast's own shortcuts that the
// system refused: the app that had one may be gone.
func (g *gocast) retryOwnShortcuts() {
	set := [4]string{"", g.settings.Launcher(), g.settings.Terminal(), g.settings.Clipboard()}
	for row, r := range g.shortcutRows() {
		if row == 0 || *r.key != "" || g.registeredOwner(set[row], settings.Hotkey{}) {
			continue
		}
		if err := globalShortcuts.Register(set[row], r.fn); err == nil {
			*r.key = set[row]
			if g.prefs != nil {
				g.prefs.problem[row] = ""
				g.prefsChanged()
			}
		} else {
			log.Printf("shortcut %s: %v", set[row], err)
		}
	}
}

// givenKey is a shortcut that went to another item, by its name.
type givenKey struct {
	setsync.Taken
	row  int
	item settings.Hotkey
	name string // of what had it
	by   string
}

// givenKeys are the shortcuts that went to others, but of what is gone.
func (g *gocast) givenKeys() []givenKey {
	name := func(key string) (row int, h settings.Hotkey, name string) {
		row, h, ok := setsync.ShortcutOf(key)
		switch {
		case !ok, h.Preset != "" && presets.Find(g.presets, h.Preset) < 0:
			return row, h, ""
		case row > 0:
			return row, h, shortcutLabel(row)
		}
		return row, h, g.hotkeyLabel(h)
	}
	var out []givenKey
	for _, t := range g.setNews().Taken {
		k := givenKey{Taken: t}
		k.row, k.item, k.name = name(t.Key)
		_, _, k.by = name(t.By)
		if k.name != "" && k.by != "" {
			out = append(out, k)
		}
	}
	return out
}

// sayGiven says in the notice capsule that shortcuts went to others, once,
// as the search panel shows its footer, until it is dismissed: with Set
// Shortcut, or Show for several, which opens the first one's row in
// Settings. A notice showing keeps it for later; filter calls it.
func (l *launcher) sayGiven() {
	if l.g.settingsSync == nil || !l.shown || l.clip == nil || l.clip.open || l.notice != "" || l.targetHeight() <= barHeight {
		return
	}
	var given []givenKey
	var said []setsync.Taken
	for _, k := range l.g.givenKeys() {
		if !k.Said {
			given, said = append(given, k), append(said, k.Taken)
		}
	}
	if len(given) == 0 {
		return
	}
	l.g.settingsSync.Said(said)
	first := given[0]
	n := actionNotice{icon: "keyboard", button: locales.HotkeyGivenShow(), text: locales.HotkeyGivenSeveral(len(given)),
		press: func() {
			l.hideForAction()
			l.g.showShortcut(first.row, first.item)
		}}
	if len(given) == 1 {
		n.button, n.text = locales.HotkeyGivenSet(), locales.HotkeyGivenSaid(shortcut.Glyphs(first.Accel), first.by, first.name)
	}
	l.sayAction(n)
}

// showShortcut opens Settings › Search & Shortcuts at the row of the
// shortcut.
func (g *gocast) showShortcut(row int, h settings.Hotkey) {
	g.openSettings(pageShortcuts)
	if g.prefs != nil {
		g.prefs.revealShortcut(row, h)
	}
}

// revealShortcut chooses the row of the shortcut in the list, in its middle:
// all of the list's rows, none filtered out, its group expanded. id is the
// row's in the list, "" for none.
func (p *prefsWindow) revealShortcut(row int, h settings.Hotkey) (id string) {
	p.stopRecording(false)
	hk := &p.hk
	p.syncHotkeyRows()
	for i := range hk.rows {
		if r := &hk.rows[i]; !r.noKeys && r.own == row && r.item == h {
			id = r.id
			hk.query.Set("")
			hk.filter.Set(0)
			if p.g.settings.Collapsed(r.group) {
				p.g.settings.SetCollapsed(r.group, false)
				p.g.saveSettings()
			}
			break
		}
	}
	if id == "" {
		return ""
	}
	p.filterHotkeys(false)
	if i := p.lineIndex(id); i >= 0 {
		p.chooseLine(i)
		if hk.list != nil && hk.list.Valid() {
			hk.list.ScrollTo(i, style.Center)
		}
	}
	return id
}
