package app

import (
	"gocast/internal/settings"
	"gocast/locales"
)

// ownKeys are Gocast's own shortcuts as registered, "" for one that is not.
type ownKeys struct{ launcherKey, terminalKey, clipKey string }

// ownShortcut is what one of Gocast's own shortcuts is to the app; where it is
// kept, and its default, is in settings.Shortcuts.
type ownShortcut struct {
	key    func(*ownKeys) *string
	press  func(*gocast)
	label  func() string
	symbol string // its row's, on a square
	// item is the search item its row's switch hides; "" for the search
	// panel's, which has none, and a row only as it is searched for.
	item string
}

// ownShortcuts are Gocast's own shortcuts, by the rows of settings.Shortcuts.
// Set in init: what they do leads back to them, an initialization cycle.
var ownShortcuts []ownShortcut

func init() {
	ownShortcuts = []ownShortcut{
		{func(k *ownKeys) *string { return &k.launcherKey }, func(g *gocast) { g.launcher.toggle() },
			locales.ShortcutLauncher, "magnifyingglass", ""},
		{func(k *ownKeys) *string { return &k.terminalKey }, func(g *gocast) { g.term.toggle() },
			locales.ShortcutTerminal, "apple.terminal", termItemID},
		{func(k *ownKeys) *string { return &k.clipKey }, func(g *gocast) { g.launcher.toggleClip() },
			locales.ShortcutClipboard, "doc.on.clipboard", clipItemID},
	}
}

// ownRows are their rows, 1 the first.
func ownRows() []int {
	rows := make([]int, len(settings.Shortcuts))
	for i := range rows {
		rows[i] = i + 1
	}
	return rows
}

// shortcutLabel is the label of the row's shortcut.
func shortcutLabel(row int) string { return ownShortcuts[row-1].label() }

// ownKey is the row's shortcut as registered.
func (g *gocast) ownKey(row int) *string { return ownShortcuts[row-1].key(&g.ownKeys) }

// registerOwn registers accel as the shortcut of the row.
func (g *gocast) registerOwn(row int, accel string) error {
	return globalShortcuts.Register(accel, func() { ownShortcuts[row-1].press(g) })
}

// resumeOwn registers them again, but that of the row except.
func (g *gocast) resumeOwn(except int) {
	for _, row := range ownRows() {
		if k := *g.ownKey(row); k != "" && row != except {
			_ = g.registerOwn(row, k)
		}
	}
}
