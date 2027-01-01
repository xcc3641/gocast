package notesync_test

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/internal/settings"
)

// realFolder is the folder in iCloud Drive of TestRealICloud, never Gocast's.
const realFolder = "Gocast 测试 0.6.0"

// realMac is what one Gocast has set.
type realMac struct {
	mu sync.Mutex
	a  setsync.All
	s  *setsync.Sync
	o  setsync.Options
}

func (m *realMac) copied() (a setsync.All) {
	data, err := json.Marshal(m.a)
	if err == nil {
		err = json.Unmarshal(data, &a)
	}
	if err != nil {
		panic(err)
	}
	return a
}

func (m *realMac) Now() (setsync.All, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.copied(), nil
}

func (m *realMac) Change(_ map[string]string, change func(setsync.All) (setsync.All, error)) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	b, err := change(m.copied())
	if err == nil {
		m.a = b
	}
	return err
}

// set is the user setting something.
func (m *realMac) set(f func(a *setsync.All)) {
	m.mu.Lock()
	f(&m.a)
	m.mu.Unlock()
	m.s.Look()
}

func (m *realMac) get(f func(a *setsync.All) string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return f(&m.a)
}

// TestRealICloud syncs the settings of two Gocasts, of test data, through a
// folder of its own in this Mac's iCloud Drive, each file sent to iCloud, and
// taken from there again after it was removed from this Mac. Only when asked:
// GOCAST_REAL_ICLOUD=1. It is one Mac still, so what two would see at
// different times is not in it.
func TestRealICloud(t *testing.T) {
	if os.Getenv("GOCAST_REAL_ICLOUD") == "" {
		t.Skip("GOCAST_REAL_ICLOUD is not set")
	}
	home, _ := os.UserHomeDir()
	drive := filepath.Join(home, "Library/Mobile Documents/com~apple~CloudDocs")
	root := filepath.Join(drive, realFolder)
	if _, err := os.Lstat(root); err == nil {
		t.Fatal(root, "is there already")
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(root); err != nil {
			t.Error(err)
		}
	})
	open := func(m *realMac) { m.s = setsync.New(m.o); m.s.SetOn(true) }
	mac := func(name string, a setsync.All) *realMac {
		dir := t.TempDir()
		for _, f := range []string{"settings.json", "presets.json"} {
			if err := os.WriteFile(filepath.Join(dir, f), []byte(`{"of":"`+name+`"}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		m := &realMac{a: a}
		m.o = setsync.Options{
			Local: m, Cloud: notesync.NewICloud(drive, realFolder, filepath.Join(dir, "caches")),
			File: filepath.Join(dir, "settings-sync.json"), Dir: dir,
			Files: []string{filepath.Join(dir, "settings.json"), filepath.Join(dir, "presets.json")},
		}
		return m
	}
	begun := time.Now()
	step := func(what string, macs []*realMac, ok func() bool) {
		t.Helper()
		t0 := time.Now()
		for time.Since(t0) < 4*time.Minute {
			synced := true
			for _, m := range macs {
				m.s.Check()
			}
			time.Sleep(time.Second)
			for _, m := range macs {
				synced = synced && m.s.Status().State == notesync.Synced
			}
			if synced && ok() {
				t.Logf("%5.0f s  ok  %s, after %.0f s", time.Since(begun).Seconds(), what, time.Since(t0).Seconds())
				return
			}
		}
		var l []string
		for _, m := range macs {
			l = append(l, fmt.Sprintf("%+v %+v", m.s.Status(), m.a))
		}
		t.Fatalf("%s: not so: %s", what, strings.Join(l, "\n"))
	}
	preset := func(a *setsync.All, id string) *presets.Preset {
		for i := range a.Presets {
			if a.Presets[i].ID == id {
				return &a.Presets[i]
			}
		}
		return nil
	}
	// What a has of it all, in words.
	show := func(a *setsync.All) string {
		var l []string
		for _, p := range a.Presets {
			l = append(l, p.Name+" "+p.Command)
		}
		return fmt.Sprintf("%v %s %s %v", l, a.Settings.TerminalShortcut, a.Settings.ClipboardShortcut, a.Settings.FontSize)
	}

	a := mac("a", setsync.All{
		Settings: settings.Settings{TerminalShortcut: "Ctrl+Alt+T", FontSize: 15},
		Presets:  []presets.Preset{{ID: "one", Name: "One", Dir: home, Command: "echo one", Env: map[string]string{"TOKEN": "SECRET-A"}}},
	})
	b := mac("b", setsync.All{
		Settings: settings.Settings{ClipboardShortcut: "Ctrl+Alt+V", FontSize: 12},
		Presets:  []presets.Preset{{ID: "two", Name: "Two", Dir: home, Command: "echo two", Env: map[string]string{"KEY": "SECRET-B"}}},
	})
	both := []*realMac{a, b}
	open(a)
	step("the first Mac's settings are in iCloud", both[:1], func() bool { return true })
	open(b)
	step("the second joins: what only one has stays, and iCloud's where both have it", both, func() bool {
		x, y := a.get(show), b.get(show)
		return x == y && strings.Contains(x, "echo one") && strings.Contains(x, "echo two") && strings.Contains(x, "Ctrl+Alt+T Ctrl+Alt+V 15")
	})
	a.set(func(x *setsync.All) { x.Settings.TerminalShortcut = "Ctrl+Alt+Y" })
	b.set(func(x *setsync.All) { preset(x, "one").Command = "echo changed" })
	step("a shortcut set on one, a preset on the other", both, func() bool {
		x, y := a.get(show), b.get(show)
		return x == y && strings.Contains(x, "echo changed") && strings.Contains(x, "Ctrl+Alt+Y")
	})
	a.set(func(x *setsync.All) { x.Settings.FontSize = 17 })
	b.set(func(x *setsync.All) { x.Settings.FontSize = 19 })
	// Which is the later is what the syncs saw last: either, at once.
	step("the same set on both at once: one of the two, the same on both", both, func() bool {
		x := a.get(show)
		return x == b.get(show) && (strings.HasSuffix(x, " 17") || strings.HasSuffix(x, " 19"))
	})
	// Apart: each Gocast closed, set on both, then opened again.
	for _, m := range both {
		m.s.SetOn(false)
	}
	time.Sleep(3 * time.Second)
	a.mu.Lock()
	a.a.Settings.ClipboardShortcut = "Ctrl+Alt+B"
	a.mu.Unlock()
	b.mu.Lock()
	preset(&b.a, "two").Name = "Two again"
	b.mu.Unlock()
	for _, m := range both {
		m.s.SetOn(true)
	}
	step("set on both while apart", both, func() bool {
		x := a.get(show)
		return x == b.get(show) && strings.Contains(x, "Ctrl+Alt+B") && strings.Contains(x, "Two again")
	})
	a.set(func(x *setsync.All) {
		for i := range x.Presets {
			if x.Presets[i].ID == "two" {
				x.Presets = append(x.Presets[:i:i], x.Presets[i+1:]...)
				return
			}
		}
	})
	step("a preset deleted on one is on the other too", both, func() bool {
		return preset(&a.a, "two") == nil && b.get(func(x *setsync.All) string { return fmt.Sprint(preset(x, "two") == nil) }) == "true"
	})
	kept := setsync.KeptIn(b.o.Dir, time.Now())
	if len(kept) == 0 {
		t.Error("the preset deleted is not kept where it was deleted from afar")
	}
	t.Logf("kept there: %+v", kept)
	// The files leave this Mac, and come back from iCloud.
	var sent int
	err := filepath.WalkDir(root, func(f string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		sent++
		data, err := os.ReadFile(f)
		t.Logf("%s: %d bytes, %v", f[len(root):], len(data), err)
		if s := string(data); strings.Contains(s, "SECRET") {
			t.Errorf("%s has a variable's value", f)
		}
		out, err := exec.Command("/usr/bin/brctl", "evict", f).CombinedOutput()
		t.Logf("evict: %s %v", strings.TrimSpace(string(out)), err)
		if info, serr := os.Stat(f); err != nil || serr != nil || info.Sys().(*syscall.Stat_t).Flags&0x40000000 == 0 { // SF_DATALESS
			t.Errorf("%s is still on this Mac", f)
		}
		return nil
	})
	if err != nil || sent != 2 {
		t.Errorf("%d files of two Macs: %v", sent, err)
	}
	a.set(func(x *setsync.All) { x.Settings.FontSize = 18 })
	step("after the files were only in iCloud", both, func() bool { return a.get(show) == b.get(show) && strings.HasSuffix(a.get(show), " 18") })
	if got := preset(&a.a, "one"); got == nil || got.Env["TOKEN"] != "SECRET-A" {
		t.Errorf("the value on the Mac that gave it: %+v", got)
	}
	if got := preset(&b.a, "one"); got == nil || got.Env["TOKEN"] != "" {
		t.Errorf("the value came to the other: %+v", got)
	}
	for _, m := range both {
		m.s.SetOn(false)
	}
	time.Sleep(3 * time.Second)
}
