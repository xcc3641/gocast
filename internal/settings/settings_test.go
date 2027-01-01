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
		if got := c.s.DefaultShortcut(LauncherRow); got != c.wantDef {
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

func TestClipboardSettings(t *testing.T) {
	var s Settings
	if s.Shortcut(3) != "Ctrl+Cmd+V" || !s.PasteOnReturn() {
		t.Errorf("defaults: %q, paste %v", s.Shortcut(3), s.PasteOnReturn())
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

// 自动重新打开以更新 survives a restart off; on, the default, it is
// left out of settings.json, as is the version relaunched to once
// cleared (design.md 4.5).
func TestAutoRelaunchSetting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	var s Settings
	s.SetAutoRelaunches(false)
	s.UpdatedTo = "0.4.0"
	if err := s.Save(path); err != nil {
		t.Fatal(err)
	}
	got, err := Load(path)
	if err != nil || got.AutoRelaunches() || got.UpdatedTo != "0.4.0" {
		t.Fatalf("read back: %v, %q, %v", got.AutoRelaunches(), got.UpdatedTo, err)
	}
	got.SetAutoRelaunches(true)
	got.UpdatedTo = ""
	if err := got.Save(path); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(path); strings.Contains(string(data), "autoRelaunch") || strings.Contains(string(data), "updatedTo") {
		t.Errorf("on, cleared: %s", data)
	}
	if got, _ := Load(path); !got.AutoRelaunches() {
		t.Error("on, read back off")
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
	for _, raw := range []string{`{}`, `{"terminalBackend": "Rex"}`, `{"terminalBackend": "Herdr"}`, `{"terminalBackend": "tmux"}`, `{"terminalBackend": ""}`} {
		if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		got, err := Load(path)
		if err != nil || got.TermBackend() != BackendGocast {
			t.Errorf("%s: Load = %q, %v", raw, got.TermBackend(), err)
		}
	}
}
