package setsync

import (
	"fmt"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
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
	w.clock = w.clock.Add(joinPast)
	if _, _ = a.pass(); !a.s.st.Joined {
		t.Fatal("waits still")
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

// The keys of some settings, as the tests have them.
const (
	keyLauncher  = "shortcut/launcher"
	keyFont      = "terminal/fontSize"
	keyLook      = "terminal/look"
	keyNotesZoom = "notes/zoom"
	underNote    = "hotkey/note/"
)

// Every setting is in settings.Table, and goes out and comes in by its key
// there; or in settings.OnlyHere, and does neither; or is one of those of many
// items. A new one is in none of them until someone says where it belongs.
func TestEverySettingHasItsPlace(t *testing.T) {
	ofMany := []string{
		"ClipboardIgnoredApps", "AppHotkeys", "PresetHotkeys", "ActionHotkeys", "AppHotkeyNames", "NoteHotkeys",
		"GocastHotkeys", "AwakeHotkeys", "HiddenItems", "HiddenGroups", "ShownItems",
	}
	typ := reflect.TypeFor[settings.Settings]()
	for i := range typ.NumField() {
		f := typ.Field(i)
		var s settings.Settings
		v := reflect.ValueOf(&s).Elem().Field(i)
		row := slices.IndexFunc(settings.Table, func(r settings.Setting) bool { return r.At(&s) == v.Addr().Interface() })
		here := slices.Contains(settings.OnlyHere, f.Name)
		switch {
		case slices.Contains(ofMany, f.Name) && row < 0 && !here:
			continue
		case row < 0 && !here:
			t.Errorf("%s: say in settings.go whether it is synced: a row in Table, or its name in OnlyHere", f.Name)
			continue
		case row >= 0 && here:
			t.Errorf("%s is both in Table and in OnlyHere", f.Name)
			continue
		}
		fill(v)
		if row >= 0 && len(settings.Table[row].OneOf) > 0 {
			v.SetString(settings.Table[row].OneOf[1])
		}
		if v.IsZero() {
			t.Fatalf("%s: not filled", f.Name)
		}
		d := (All{Settings: s}).Doc()
		if here && len(d) != 0 {
			t.Errorf("%s goes out: %s", f.Name, show(d))
		}
		if b, _ := (All{Settings: s}).With(Doc{"hidden/item/x": yes}, nil); here && !reflect.DeepEqual(reflect.ValueOf(b.Settings).Field(i).Interface(), v.Interface()) {
			t.Errorf("%s is changed by what comes", f.Name)
		}
		if here {
			continue
		}
		if key := settings.Table[row].Sync; len(d) != 1 || !d.has(key) || settingAt(settings.Table, key) != row {
			t.Errorf("%s goes out as %s, not by its key %s", f.Name, show(d), key)
		}
		if b, _ := (All{}).With(d, nil); !reflect.DeepEqual(reflect.ValueOf(b.Settings).Field(i).Interface(), v.Interface()) {
			t.Errorf("%s does not come in: %+v", f.Name, b.Settings)
		}
	}
	for _, name := range settings.OnlyHere {
		if _, ok := typ.FieldByName(name); !ok {
			t.Errorf("no setting %s", name)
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

// Many Macs as in TestManyMacs, and all that may go wrong with files: what
// came cut short or under another name, files and the whole folder gone, the
// state lost, Gocast quitting between two of its files, the sync off for a
// while, clocks that jump by years. In the end all have the same, it comes
// to rest, and no preset is lost that is not kept.
func TestRoughMacs(t *testing.T) {
	rounds := 60
	if n, err := strconv.Atoi(os.Getenv("GOCAST_ROUNDS")); err == nil {
		rounds = n
	}
	for seed := range rounds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(seed) + 1e6))
			w := newWorld(t, 2+r.Intn(3))
			off := map[*mac]bool{}
			for i, m := range w.macs {
				m.skew = time.Duration(r.Intn(20)-10) * time.Minute
				for range r.Intn(6) {
					m.any(r, i)
				}
			}
			all := map[*mac][]presets.Preset{} // each as it ever was between two steps of the user's
			pass := func(m *mac) {
				if off[m] {
					m.s.noteOff()
					return
				}
				_, _ = m.pass()
			}
			for range 80 {
				i := r.Intn(len(w.macs))
				m := w.macs[i]
				w.clock = w.clock.Add(time.Duration(r.Intn(90)) * time.Second)
				names := slices.Sorted(maps.Keys(m.c.files))
				switch r.Intn(16) {
				case 0, 1, 2:
					m.any(r, i)
				case 3, 4:
					m.c.send()
				case 5, 6:
					m.c.receive()
					for _, name := range names {
						m.c.away[name] = r.Intn(6) == 0
					}
				case 7:
					m.half = []string{"here", "presets"}[r.Intn(2)]
					_, _ = m.pass()
					m.half = ""
				case 8:
					if len(names) > 0 { // cut short here, till it comes again
						name := names[r.Intn(len(names))]
						m.c.files[name] = m.c.files[name][:r.Intn(len(m.c.files[name])+1)]
					}
				case 9:
					if names := slices.Sorted(maps.Keys(w.d.files)); len(names) > 0 {
						name := names[r.Intn(len(names))]
						w.d.files[strings.TrimSuffix(name, ext)+" 2"+ext] = w.d.files[name]
						delete(w.d.files, name)
						for _, o := range w.macs {
							if !o.c.unsent[name] {
								delete(o.c.files, name)
							}
						}
					}
				case 10:
					if r.Intn(4) == 0 {
						_ = os.Remove(m.s.o.File)
						m.open()
					}
				case 11:
					if r.Intn(4) == 0 {
						clear(w.d.files)
						for _, o := range w.macs {
							clear(o.c.files)
							clear(o.c.unsent)
							o.c.folder = false
						}
					}
				case 12:
					off[m] = !off[m]
				case 13:
					if r.Intn(5) == 0 {
						m.skew += time.Duration(r.Intn(6)-3) * 365 * day
					}
				default:
					pass(m)
				}
			}
			for _, m := range w.macs {
				all[m] = clone(m.a).Presets
				m.skew = time.Duration(r.Intn(20)-10) * time.Minute
			}
			w.clock = w.clock.Add(time.Minute)
			for i := range 4 { // what was cut short comes again, and a folder gone is made
				if i == 3 {
					w.clock = w.clock.Add(brokenFor) // a file no Mac has any more
				}
				for _, m := range w.macs {
					m.c.online, m.busy = true, false
					for name := range m.c.files {
						if _, ok := w.d.files[name]; !ok && !m.c.unsent[name] {
							delete(m.c.files, name) // gone from iCloud
						}
					}
					m.c.receive()
					clear(m.c.away)
					_, _ = m.pass()
					m.c.send()
				}
				w.clock = w.clock.Add(goneAfter)
			}
			w.settle()
			w.same()
			w.noSecrets()
			for _, m := range w.macs {
				kept := KeptIn(m.dir, w.clock.Add(m.skew))
				for _, p := range all[m] {
					same := func(q presets.Preset) bool {
						return q.Name == p.Name && q.Dir == p.Dir && q.Command == p.Command && maps.Equal(q.Env, p.Env)
					}
					if !slices.ContainsFunc(m.a.Presets, same) && !slices.ContainsFunc(kept, func(k Kept) bool { return same(k.Preset) }) {
						t.Fatalf("%s lost %+v", m.name, p)
					}
				}
			}
		})
	}
}
