package setsync

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/presets"
	"gocast/internal/settings"
)

// goOut has m sync alone, and what it wrote be in iCloud.
func (w *world) goOut(m *mac) {
	w.t.Helper()
	for range 4 {
		w.clock = w.clock.Add(time.Minute)
		if _, err := m.pass(); err != nil {
			w.t.Fatal(err)
		}
	}
	m.c.send()
}

// A Mac that joins does not take a shortcut from what has it in iCloud, as
// it still has it where it was before.
func TestJoinLeavesMovedShortcut(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	safari := map[string]string{"com.apple.Safari": "Cmd+Alt+S"}
	a.a.Settings.AppHotkeys = safari
	b.a.Settings.AppHotkeys = map[string]string{"com.apple.Safari": "Cmd+Alt+S"}
	w.goOut(a)
	a.a.Settings.AppHotkeys = nil // moved to the new note
	a.a.Settings.NoteHotkeys = map[string]string{"new": "Cmd+Alt+S"}
	w.goOut(a)
	w.settle()
	w.same()
	if a.a.Settings.NoteHotkeys["new"] == "" || len(a.a.Settings.AppHotkeys) != 0 {
		t.Fatalf("taken back: %v, %v", a.a.Settings.NoteHotkeys, a.a.Settings.AppHotkeys)
	}
	if n := b.s.News().Taken; len(n) != 1 || n[0].By != underNote+"new" {
		t.Fatalf("not said: %+v", n)
	}
}

// A Mac does not join while another's file can't be read: its presets would
// all be there twice.
func TestJoinWaitsForBroken(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	b.a.Presets = []presets.Preset{preset("b1", "web")}
	w.goOut(a)
	b.c.receive()
	name := Folder + "/" + a.s.st.Device + ext
	b.c.files[name] = b.c.files[name][:20]
	if _, err := b.pass(); err == nil || b.s.st.Joined {
		t.Errorf("joined without it: %v", err)
	}
	w.settle()
	if w.same(); len(a.a.Presets) != 1 {
		t.Fatalf("%+v", a.a.Presets)
	}
	// One that stays so is not waited for for ever.
	w = newWorld(t, 1)
	a = w.macs[0]
	a.c.folder, a.c.files[Folder+"/x"+ext] = true, []byte("{")
	_, _ = a.pass()
	w.clock = w.clock.Add(brokenFor)
	if _, err := a.pass(); err != nil || !a.s.st.Joined {
		t.Fatal(err)
	}
}

// Gocast quits as one of its files has what came, and the others not yet:
// that is no change of the user's, and what came is not reverted.
func TestQuitBetweenFiles(t *testing.T) {
	for _, stage := range []string{"here", "presets"} {
		for _, del := range []bool{false, true} {
			w := newWorld(t, 2)
			a, b := w.macs[0], w.macs[1]
			a.a.Presets = []presets.Preset{preset("a1", "web"), preset("a2", "api")}
			a.a.Presets[0].Env = map[string]string{"KEY": "geheim"}
			a.a.Here = a.a.Settled()
			w.settle() // b has a1 with KEY missing
			a.preset("a1").Command = "run it"
			a.preset("a1").Env = map[string]string{"KEY": "geheim", "MORE": "geheim"}
			a.a.Settings.FontSize = 17
			if del {
				a.remove("a1")
			}
			w.goOut(a)
			b.c.receive()
			b.half = stage
			_, _ = b.pass()
			if b.half != "" {
				t.Fatal("nothing came")
			}
			w.settle()
			w.same()
			p := a.preset("a1")
			if del != (p == nil) || p != nil && p.Command != "run it" || a.a.Settings.FontSize != 17 {
				t.Errorf("%s, deleted %v: reverted: %+v, %d", stage, del, p, a.a.Settings.FontSize)
			}
			if p := b.preset("a1"); p != nil && !slices.Equal(b.a.Here["a1"].Missing, []string{"KEY", "MORE"}) {
				t.Errorf("%s: missing %v", stage, b.a.Here["a1"])
			}
		}
	}
}

// Turned off while the system asks the user, or before what came is put
// here: nothing changes any more, on either side.
func TestTurnedOffMeanwhile(t *testing.T) {
	for _, at := range []string{"asking", "changing"} {
		w := newWorld(t, 2)
		a, b := w.macs[0], w.macs[1]
		a.a.Settings.FontSize = 15
		w.goOut(a)
		b.a.Settings.FontSize = 18
		b.c.receive()
		off := func() { b.s.mu.Lock(); b.s.on = false; b.s.mu.Unlock() }
		if at == "asking" {
			b.c.opened = off
		} else {
			b.changing = off
		}
		_, _ = b.pass()
		if b.a.Settings.FontSize != 18 || b.c.writes != 0 {
			t.Errorf("%s: %d, %d writes", at, b.a.Settings.FontSize, b.c.writes)
		}
		b.c.opened, b.changing = nil, nil
		b.s.on = true
		w.settle()
		w.same()
	}
}

// A secret of several lines, or without a name, is taken for names by
// presets.ParseEnv: none of it is synced. A name given its value later is.
func TestNoSecretsAsNames(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Presets[0].Env = presets.ParseEnv("TOKEN=x\nLATER=\nPEM=-----BEGIN KEY-----\ngeheimABCDEF0123\ngeheim+/line\ngeheimPadded==\ngeheimOne=\nhttps://geheim.example?k=v")
	a.a.Here = a.a.Settled()
	w.settle()
	w.noSecrets()
	w.same()
	if m := b.a.Here["a1"].Missing; !slices.Equal(m, []string{"PEM", "TOKEN"}) {
		t.Fatal(m)
	}
	a.preset("a1").Env["LATER"] = "y"
	a.a.Here = a.a.Settled()
	w.settle()
	w.same()
	if m := b.a.Here["a1"].Missing; !slices.Equal(m, []string{"LATER", "PEM", "TOKEN"}) {
		t.Fatal(m)
	}
	if len(a.preset("a1").Env) != 8 {
		t.Fatal(a.preset("a1").Env)
	}
}

// What was set here is lost, and not removed by the user: nothing is removed
// elsewhere, and it all comes back.
func TestLostHere(t *testing.T) {
	for _, off := range []bool{false, true} {
		w := newWorld(t, 2)
		a, b := w.macs[0], w.macs[1]
		a.a.Presets = []presets.Preset{preset("a1", "web"), preset("a2", "api")}
		w.settle()
		a.a.Presets = []presets.Preset{preset("a3", "new")}
		a.lost = true
		if off {
			a.s.noteOff()
		}
		w.settle()
		if w.same(); len(b.a.Presets) != 3 {
			t.Errorf("off %v: %+v", off, b.a.Presets)
		}
	}
}

// Of all the settings, only those on the list go out: one added later stays
// here until it is added there too.
func TestOnlyTheListed(t *testing.T) {
	synced := []string{
		"LauncherShortcut", "TerminalShortcut", "ClipboardShortcut", "FontSize", "KeepTerminalOnBlur", "TerminalPosition",
		"TerminalLook", "SearchOnly", "CalculatorOff", "AwakeScreenOff", "ClipboardCopyOnly", "ClipboardIgnoredApps",
		"AppHotkeys", "PresetHotkeys", "ActionHotkeys", "AppHotkeyNames", "NoteHotkeys", "GocastHotkeys", "AwakeHotkeys",
		"HiddenItems", "HiddenGroups", "ShownItems", "NotesZoom",
	}
	typ := reflect.TypeFor[settings.Settings]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		if slices.Contains(synced, f.Name) {
			continue
		}
		var s settings.Settings
		v := reflect.ValueOf(&s).Elem().Field(i)
		fill(v)
		if v.IsZero() {
			t.Fatalf("%s: not filled", f.Name)
		}
		if d := (All{Settings: s}).Doc(); len(d) != 0 {
			t.Errorf("%s goes out: %s", f.Name, show(d))
		}
		if b, _ := (All{Settings: s}).With(Doc{keyFont: value(15)}, nil); !reflect.DeepEqual(reflect.ValueOf(b.Settings).Field(i).Interface(), v.Interface()) {
			t.Errorf("%s is changed by what comes", f.Name)
		}
	}
}

func fill(v reflect.Value) {
	switch {
	case v.Type() == reflect.TypeFor[time.Time]():
		v.Set(reflect.ValueOf(time.Unix(1e9, 0)))
	case v.Kind() == reflect.Bool:
		v.SetBool(true)
	case v.Kind() == reflect.Int:
		v.SetInt(42)
	case v.Kind() == reflect.String:
		v.SetString("Ctrl+Alt+Q")
	case v.Kind() == reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fill(v.Elem())
	case v.Kind() == reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fill(v.Index(0))
	case v.Kind() == reflect.Struct:
		for i := range v.NumField() {
			fill(v.Field(i))
		}
	}
}

// A file iCloud gave another name is read as another Mac's, and this Mac
// writes its own again; the state lost, all comes back.
func TestRenamedAndStateLost(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Settings.FontSize = 15
	w.settle()
	own := Folder + "/" + a.s.st.Device + ext
	for _, files := range []map[string][]byte{w.d.files, a.c.files, b.c.files} {
		files[strings.TrimSuffix(own, ext)+" 2"+ext] = files[own]
		delete(files, own)
	}
	b.a.Settings.FontSize = 18
	w.settle()
	if w.same(); a.a.Settings.FontSize != 18 || len(a.a.Presets) != 1 {
		t.Fatal(a.a)
	}
	if _, ok := w.d.files[own]; !ok {
		t.Fatal("not written again")
	}
	for _, state := range []string{"", "{", "null"} {
		if err := os.WriteFile(b.s.o.File, []byte(state), 0o600); err != nil {
			t.Fatal(err)
		}
		b.open()
		w.settle()
		if w.same(); b.a.Settings.FontSize != 18 || len(b.a.Presets) != 1 {
			t.Fatal(b.a)
		}
	}
	if l, _ := filepath.Glob(filepath.Join(b.dir, backupPrefix+"*")); len(l) != 4 {
		t.Fatal(l)
	}
}
