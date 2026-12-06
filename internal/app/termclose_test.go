package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
)

// closePanel is a floating terminal showing with n tabs, which run no
// program, the first showing, drawn by a tester.
func closePanel(t *testing.T, n int) (*termPanel, *ui.Tester) {
	t.Helper()
	inLocale(t, "en")
	g := &gocast{presets: []presets.Preset{{ID: "p", Name: "pi"}}}
	p := &termPanel{g: g, shown: true}
	g.term = p
	for range n {
		p.keys++
		p.tabs = append(p.tabs, &session{key: p.keys, fontSize: 13})
	}
	p.activate(0)
	tt := ui.NewTester(p.view, 1000, 600)
	tt.Frame()
	return p, tt
}

// ⌘W closes the current tab, the panel staying; pressed again within
// cmdWTwice it hides the panel instead, the other tabs open; shown
// again, the next ⌘W closes a tab, the press before forgotten.
func TestCmdWTwiceHides(t *testing.T) {
	p, tt := closePanel(t, 4)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 3 || !p.shown {
		t.Fatalf("⌘W: %d tabs, shown %v; want 3, shown", len(p.tabs), p.shown)
	}
	tt.Advance(cmdWTwice) // not within it: another tab closes
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W %v later: %d tabs, shown %v; want 2, shown", cmdWTwice, len(p.tabs), p.shown)
	}
	tt.Advance(cmdWTwice - time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 2 || p.shown {
		t.Fatalf("⌘W twice: %d tabs, shown %v; want 2, hidden", len(p.tabs), p.shown)
	}
	p.shown = true // shown again at once
	tt.Advance(time.Millisecond)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 1 || !p.shown {
		t.Fatalf("⌘W after showing again: %d tabs, shown %v; want 1, shown", len(p.tabs), p.shown)
	}
}

// ⌘W on the last tab closes it, and the panel hides with it.
func TestCmdWLastTabHides(t *testing.T) {
	p, tt := closePanel(t, 1)
	tt.Key(ui.Cmd, ui.KeyW)
	if len(p.tabs) != 0 || p.shown {
		t.Fatalf("⌘W on the last tab: %d tabs, shown %v", len(p.tabs), p.shown)
	}
}

// The application menu's Close (⌘W), which has the key before the
// panel, closes the floating terminal's tab while it has the keyboard,
// and twice quickly hides it. MyGo's Close Window took ⌘W from the
// panel and hid it with all its tabs.
func TestAppMenuCloseInTerminal(t *testing.T) {
	p, _ := closePanel(t, 3)
	g := p.g
	termKey := true
	now := clipNow
	oldKey, oldNow := sysTermKey, sysNow
	sysTermKey = func(*termPanel) bool { return termKey }
	sysNow = func() time.Time { return now }
	t.Cleanup(func() { sysTermKey, sysNow = oldKey, oldNow })

	item := g.appMenu().ItemByID("close")
	if item == nil || item.Accelerator != "Cmd+W" {
		t.Fatalf("no ⌘W in the application menu: %+v", item)
	}
	item.Click(item, nil)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W: %d tabs, shown %v; want 2, shown", len(p.tabs), p.shown)
	}
	now = now.Add(200 * time.Millisecond)
	item.Click(item, nil)
	if len(p.tabs) != 2 || p.shown {
		t.Fatalf("⌘W twice: %d tabs, shown %v; want 2, hidden", len(p.tabs), p.shown)
	}
	// Another window having the keyboard, the terminal is left alone.
	p.shown, termKey = true, false
	now = now.Add(time.Second)
	item.Click(item, nil)
	if len(p.tabs) != 2 || !p.shown {
		t.Fatalf("⌘W elsewhere: %d tabs, shown %v; want 2, shown", len(p.tabs), p.shown)
	}
}
