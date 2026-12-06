package settings

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestSnapPercent(t *testing.T) {
	for _, c := range []struct {
		pct    float64
		lo, hi int
		want   int
	}{
		{80, 50, 100, 80},
		{62.4, 50, 100, 62},
		{62.5, 50, 100, 63}, // halves round up
		{59.99, 50, 100, 60},
		{12, 50, 100, 50},   // below the range
		{140, 50, 100, 100}, // above it
		{90.4, 30, 90, 90},
		{91, 30, 90, 90},
		{29.6, 30, 90, 30},
		{33.3, 30, 90, 33},
	} {
		if got := SnapPercent(c.pct, c.lo, c.hi); got != c.want {
			t.Errorf("SnapPercent(%v, %d, %d) = %d, want %d", c.pct, c.lo, c.hi, got, c.want)
		}
	}
}

func TestTerminalSize(t *testing.T) {
	var s Settings
	if s.TermWidth() != 50 || s.TermHeight() != 60 { // design.md 3.2
		t.Fatalf("defaults: %d×%d", s.TermWidth(), s.TermHeight())
	}
	if MinTerminalWidth != 30 || MaxTerminalWidth != 100 || MinTerminalHeight != 30 || MaxTerminalHeight != 90 {
		t.Fatalf("ranges: width %d–%d, height %d–%d", MinTerminalWidth, MaxTerminalWidth, MinTerminalHeight, MaxTerminalHeight)
	}
	s.TerminalWidth, s.TerminalHeight = 20, 200 // edited by hand
	if s.TermWidth() != MinTerminalWidth || s.TermHeight() != MaxTerminalHeight {
		t.Fatalf("snapped: %d×%d", s.TermWidth(), s.TermHeight())
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	s = Settings{TerminalWidth: 60, TerminalHeight: 40}
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.TermWidth() != 60 || got.TermHeight() != 40 {
		t.Fatalf("Load = %+v, %v", got, err)
	}
}

func TestLauncherShortcut(t *testing.T) {
	for _, c := range []struct {
		name          string
		s             Settings
		want, wantDef string
	}{
		{"default", Settings{}, "Cmd+Space", "Cmd+Space"},
		{"chose ⌥⇧Space", Settings{LauncherFallback: true}, "Alt+Shift+Space", "Alt+Shift+Space"},
		{"recorded", Settings{LauncherShortcut: "Ctrl+Alt+K"}, "Ctrl+Alt+K", "Cmd+Space"},
		{"recorded after choosing", Settings{LauncherShortcut: "Ctrl+Alt+K", LauncherFallback: true}, "Ctrl+Alt+K", "Alt+Shift+Space"},
	} {
		if got := c.s.Launcher(); got != c.want {
			t.Errorf("%s: Launcher = %q, want %q", c.name, got, c.want)
		}
		if got := c.s.DefaultLauncher(); got != c.wantDef {
			t.Errorf("%s: DefaultLauncher = %q, want %q", c.name, got, c.wantDef)
		}
	}
}

func TestShortcutSettingsRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	in := Settings{LauncherFallback: true, SpotlightChecked: true}
	if err := in.Save(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"launcherDefaultAltShiftSpace": true`) || !strings.Contains(string(data), `"spotlightChecked": true`) {
		t.Errorf("settings.json = %s", data)
	}
	out, err := Load(path)
	if err != nil || !reflect.DeepEqual(out, in) {
		t.Errorf("Load = %+v, %v; want %+v", out, err, in)
	}
	// An empty file, as a first launch's, checks Spotlight.
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, _ := Load(path); out.SpotlightChecked || out.Launcher() != DefaultLauncherShortcut {
		t.Errorf("{} loads as %+v", out)
	}
}

func TestMinTermWidth(t *testing.T) {
	for _, c := range []struct{ workArea, want int }{
		{1512, 43}, // 42.3: up
		{2560, 30}, // 25: at least 30
		{2133, 31}, // 30.004
		{2134, 30}, // 29.99
		{1280, 50}, // exactly
		{1600, 40},
		{640, 100},
		{500, 100}, // never over 100
		{0, 30},    // none known
	} {
		if got := MinTermWidth(c.workArea); got != c.want {
			t.Errorf("MinTermWidth(%d) = %d, want %d", c.workArea, got, c.want)
		}
	}
}

func TestTermWidthOn(t *testing.T) {
	for _, c := range []struct {
		set, workArea, want int
	}{
		{30, 1512, 43}, // used no less than the least
		{30, 2560, 30},
		{0, 1512, 50}, // the default
		{60, 1512, 60},
	} {
		s := Settings{TerminalWidth: c.set}
		if got := s.TermWidthOn(c.workArea); got != c.want {
			t.Errorf("TermWidthOn(%d) with %d set = %d, want %d", c.workArea, c.set, got, c.want)
		}
		if s.TerminalWidth != c.set {
			t.Errorf("TerminalWidth became %d", s.TerminalWidth)
		}
	}
}

func TestClipboardSettings(t *testing.T) {
	var s Settings
	if s.Clipboard() != "Ctrl+Cmd+V" || !s.PasteOnReturn() {
		t.Errorf("defaults: %q, paste %v", s.Clipboard(), s.PasteOnReturn())
	}
	defaults := []string{"a", "b"}
	if got := s.IgnoredApps(defaults); !slices.Equal(got, defaults) {
		t.Errorf("unset ignored apps = %v", got)
	}
	s.SetIgnoredApps(nil, defaults) // all removed: empty, not the defaults
	if got := s.IgnoredApps(defaults); got == nil || len(got) != 0 {
		t.Errorf("emptied ignored apps = %#v", got)
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), `"clipboardIgnoredApps": []`) {
		t.Errorf("saved %s", data)
	}
	out, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := out.IgnoredApps(defaults); got == nil || len(got) != 0 {
		t.Errorf("emptied ignored apps load as %#v", got)
	}
	out.SetIgnoredApps([]string{"a", "b"}, defaults) // the defaults again: unset
	if out.ClipboardIgnoredApps != nil {
		t.Errorf("defaults kept as %v", *out.ClipboardIgnoredApps)
	}
	out.SetIgnoredApps([]string{"c"}, defaults)
	if got := out.IgnoredApps(defaults); !slices.Equal(got, []string{"c"}) {
		t.Errorf("ignored apps = %v", got)
	}
}

func TestCalculatorSetting(t *testing.T) {
	var s Settings
	if !s.Calculator() { // design.md 4.4: on by default
		t.Fatal("the calculator is off by default")
	}
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "calculator") {
		t.Errorf("the default is written: %s", data)
	}
	s.CalculatorOff = true
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.Calculator() {
		t.Errorf("off, read back on: %v", err)
	}
}

// MigrateUpdater takes 自动检查更新 from the updater plugin's
// updater.json once (design.md 4.5): its automaticChecks, on when the
// file or the field is missing or the file is damaged, and the last
// check; the file stays as it was, and is not read again.
func TestMigrateUpdater(t *testing.T) {
	checked := time.Date(2026, 11, 10, 8, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		name, file string // file "" for none
		want       bool
		last       time.Time
	}{
		{"no file", "", true, time.Time{}},
		{"off", `{"automaticChecks":false,"automaticDownloads":true,"lastCheck":"2026-11-10T08:30:00Z"}`, false, checked},
		{"on", `{"automaticChecks":true}`, true, time.Time{}},
		{"never chosen", `{"skippedVersion":"0.1.1","lastCheck":"2026-11-10T08:30:00Z"}`, true, checked},
		{"damaged", `{"automaticChecks":fal`, true, time.Time{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			old := filepath.Join(dir, "Gocast", "updater.json")
			if c.file != "" {
				if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(old, []byte(c.file), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			path := filepath.Join(dir, "settings.json")
			s, _ := Load(path)
			if !s.MigrateUpdater(old) {
				t.Fatal("first launch: not migrated")
			}
			if s.AutoUpdates() != c.want || !s.UpdatesChecked.Equal(c.last) {
				t.Errorf("migrated: auto %v, last check %v; want %v, %v", s.AutoUpdates(), s.UpdatesChecked, c.want, c.last)
			}
			if err := s.Save(path); err != nil {
				t.Fatal(err)
			}
			if c.file != "" {
				if data, err := os.ReadFile(old); err != nil || string(data) != c.file {
					t.Errorf("updater.json changed: %q, %v", data, err)
				}
			}

			// The next launch keeps the setting, whatever updater.json says
			// (the user switched it since).
			if err := os.MkdirAll(filepath.Dir(old), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(old, []byte(`{"automaticChecks":`+strconv.FormatBool(!c.want)+`}`), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := Load(path)
			if err != nil {
				t.Fatal(err)
			}
			if s.MigrateUpdater(old) || s.AutoUpdates() != c.want || !s.UpdatesChecked.Equal(c.last) {
				t.Errorf("next launch: auto %v, last check %v; want %v, %v", s.AutoUpdates(), s.UpdatesChecked, c.want, c.last)
			}
		})
	}
}

// The floating terminal's position survives a restart, and a value Gocast
// does not know (edited by hand, or written by a later version) reads as
// the default, the top.
func TestTerminalPosition(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, pos := range TerminalPositions {
		var s Settings
		s.SetTermPosition(pos)
		if err := s.Save(path); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if pos == PositionTop && strings.Contains(string(data), "terminalPosition") {
			t.Errorf("the default is saved: %s", data)
		}
		got, err := Load(path)
		if err != nil || got.TermPosition() != pos {
			t.Errorf("%s: Load = %q, %v", pos, got.TermPosition(), err)
		}
	}
	for _, raw := range []string{`{}`, `{"terminalPosition": "middle"}`, `{"terminalPosition": "Top"}`, `{"terminalPosition": ""}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.TermPosition() != PositionTop {
			t.Errorf("%s: Load = %q, %v", raw, got.TermPosition(), err)
		}
	}
}

// The floating terminal's look survives a restart; everyone has the
// Ghostty look until they choose Gocast's, and a value Gocast does not
// know reads as the default.
func TestTerminalLook(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, look := range TerminalLooks {
		var s Settings
		s.SetTermLook(look)
		if err := s.Save(path); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if look == LookGhostty && strings.Contains(string(data), "terminalLook") {
			t.Errorf("the default is saved: %s", data)
		}
		got, err := Load(path)
		if err != nil || got.TermLook() != look {
			t.Errorf("%s: Load = %q, %v", look, got.TermLook(), err)
		}
	}
	for _, raw := range []string{`{}`, `{"fontSize": 14}`, `{"terminalLook": "Gocast"}`, `{"terminalLook": "iterm"}`, `{"terminalLook": ""}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.TermLook() != LookGhostty {
			t.Errorf("%s: Load = %q, %v", raw, got.TermLook(), err)
		}
	}
}

// Where new tabs run survives a restart; it is Gocast until the user
// chooses Rex, and a value Gocast does not know reads as the default.
func TestTerminalBackend(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	for _, backend := range TerminalBackends {
		var s Settings
		s.SetTermBackend(backend)
		if err := s.Save(path); err != nil {
			t.Fatal(err)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if backend == BackendGocast && strings.Contains(string(data), "terminalBackend") {
			t.Errorf("the default is saved: %s", data)
		}
		got, err := Load(path)
		if err != nil || got.TermBackend() != backend {
			t.Errorf("%s: Load = %q, %v", backend, got.TermBackend(), err)
		}
	}
	for _, raw := range []string{`{}`, `{"terminalBackend": "Rex"}`, `{"terminalBackend": "herdr"}`, `{"terminalBackend": ""}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.TermBackend() != BackendGocast {
			t.Errorf("%s: Load = %q, %v", raw, got.TermBackend(), err)
		}
	}
}
