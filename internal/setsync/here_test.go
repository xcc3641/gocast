package setsync

import (
	"reflect"
	"slices"
	"testing"
	"time"

	"gocast/internal/presets"
	"gocast/internal/settings"
)

// A value over several lines, as a private key's, is read as more names than
// one (presets.ParseEnv): none of it leaves this Mac.
func TestValueOverLines(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Presets[0].Env = presets.ParseEnv("KEY=-----BEGIN PRIVATE KEY-----\n" +
		"geheimMIIEvQIBADANBgkqhkiG9w0\ngeheim+AAbb/cc\ngeheimEnd==\ngeheimEnd2=\n-----END geheim KEY-----\nsk-geheim\nexport OTHER=x")
	w.settle()
	w.noSecrets("geheim")
	if h := b.a.Here["a1"]; !reflect.DeepEqual(h.Missing, []string{"KEY", "OTHER"}) {
		t.Errorf("missing %q", h.Missing)
	}
}

// A variable whose value was not filled in is missing still, however the
// preset is saved; given one, it is not.
func TestBlankIsMissing(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Presets[0].Env = map[string]string{"ONE": "1", "TWO": "2"}
	w.settle()
	b.preset("a1").Env = presets.ParseEnv("ONE=eins\nTWO=")
	b.a.Here = b.a.Settled()
	if h := b.a.Here["a1"]; !reflect.DeepEqual(h.Missing, []string{"TWO"}) {
		t.Errorf("missing %q", h.Missing)
	}
	w.settle()
	w.same()
	if got := a.a.Here.envNames(*a.preset("a1")); !reflect.DeepEqual(got, []string{"ONE", "TWO"}) {
		t.Errorf("the other Mac has the names %q", got)
	}
	b.preset("a1").Env = presets.ParseEnv("ONE=eins\nTWO=zwei")
	b.a.Here = b.a.Settled()
	if h := b.a.Here["a1"]; len(h.Missing) != 0 {
		t.Errorf("missing %q", h.Missing)
	}
}

// A preset deleted and put back on another Mac has here what it had: the
// values of its variables, and the folder chosen on this Mac.
func TestBackWithItsValues(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	p := preset("a1", "web")
	p.Env = map[string]string{"TOKEN": "geheim"}
	a.a.Presets = []presets.Preset{p}
	w.settle()
	b.preset("a1").Env = map[string]string{"TOKEN": "geheim-hier", "MINE": ""}
	h := b.a.Here["a1"]
	h.Dir = "/Volumes/hier"
	b.a.Here["a1"] = h
	b.a.Here = b.a.Settled()
	w.settle()
	a.remove("a1")
	w.settle()
	if b.preset("a1") != nil {
		t.Fatal("not deleted")
	}
	a.a.Presets = []presets.Preset{p}
	a.a.Here = a.a.Settled()
	w.settle()
	w.same()
	q := b.preset("a1")
	if q == nil || q.Env["TOKEN"] != "geheim-hier" || b.a.Here["a1"].Dir != "/Volumes/hier" || len(b.a.Here["a1"].Missing) != 0 {
		t.Fatalf("%+v %+v", q, b.a.Here)
	}
	w.noSecrets()
}

// That the user was told of a shortcut taken is remembered.
func TestTakenSaid(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	w.settle()
	a.a.Settings.LauncherShortcut = "Ctrl+Alt+L"
	_, _ = a.pass()
	w.clock = w.clock.Add(time.Minute)
	b.a.Settings.ClipboardShortcut = "Ctrl+Alt+L"
	w.settle()
	n := a.s.News().Taken
	if len(n) != 1 || n[0].Said {
		t.Fatalf("taken: %+v", n)
	}
	a.s.Said(n)
	w.settle()
	a.open()
	w.settle()
	if n := a.s.News().Taken; len(n) != 1 || !n[0].Said {
		t.Errorf("after: %+v", n)
	}
}

func TestKeys(t *testing.T) {
	for _, h := range []settings.Hotkey{{App: "com.x"}, {Preset: "p"}, {Action: "lock"}, {Note: "new"}, {Own: "settings"}, {Awake: "hour"}} {
		if row, g, ok := ShortcutOf(KeyOf(0, h)); !ok || row != 0 || g != h {
			t.Errorf("%+v: %d %+v %v", h, row, g, ok)
		}
	}
	for row := 1; row <= 3; row++ {
		if r, _, ok := ShortcutOf(KeyOf(row, settings.Hotkey{})); !ok || r != row {
			t.Errorf("row %d: %d %v", row, r, ok)
		}
	}
	if _, _, ok := ShortcutOf(keyFont); ok || slices.Contains(ownKeys, "") {
		t.Error("a font size is a shortcut")
	}
}
