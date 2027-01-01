package setsync

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"gocast/internal/notesync"
	"gocast/internal/presets"
	"gocast/internal/settings"
)

// drive is iCloud: what each Mac has of it comes and goes as sync says.
type drive struct {
	files map[string][]byte
}

// macDrive is one Mac's iCloud Drive.
type macDrive struct {
	d       *drive
	files   map[string][]byte
	unsent  map[string]bool
	away    map[string]bool // not downloaded
	folder  bool
	online  bool
	err     error // of Open
	who     string
	conflic map[string][]notesync.Version
	writes  int
	writeE  error
	opened  func() // as Open answers
}

func (m *macDrive) send() {
	for name := range m.unsent {
		m.d.files[name] = m.files[name]
		delete(m.unsent, name)
	}
}

func (m *macDrive) receive() {
	for name, data := range m.d.files {
		if !m.unsent[name] {
			m.files[name] = data
			m.folder = true
		}
	}
}

func (m *macDrive) Open(create bool) error {
	if m.opened != nil {
		m.opened()
	}
	if m.err != nil {
		return m.err
	}
	if !m.folder {
		if !create {
			return notesync.ErrNoFolder
		}
		m.folder = true
	}
	return nil
}

func (m *macDrive) List(sub string) (l []notesync.Item, err error) {
	if !m.folder {
		return nil, notesync.ErrNoFolder
	}
	for _, name := range slices.Sorted(maps.Keys(m.files)) {
		if in, base := filepath.Split(name); in == sub+"/" {
			l = append(l, notesync.Item{Name: base, Here: !m.away[name], Sent: !m.unsent[name], Conflicts: len(m.conflic[name]) > 0})
		}
	}
	return l, nil
}

func (m *macDrive) Read(name string) ([]byte, time.Time, error) {
	data, ok := m.files[name]
	if !ok {
		return nil, time.Time{}, fs.ErrNotExist
	}
	if m.away[name] {
		return nil, time.Time{}, notesync.ErrNotHere
	}
	return slices.Clone(data), time.Time{}, nil
}

func (m *macDrive) Write(name string, data []byte, _ time.Time, was []byte) error {
	if m.writeE != nil {
		return m.writeE
	}
	if old, ok := m.files[name]; ok != (was != nil) || !bytes.Equal(old, was) {
		return notesync.ErrChanged
	}
	m.files[name] = slices.Clone(data)
	m.unsent[name] = true
	m.writes++
	return nil
}

func (m *macDrive) Remove(string, []byte) error { return errors.New("never") }
func (m *macDrive) Fetch(name string) error     { return nil }
func (m *macDrive) Conflicts(name string) ([]notesync.Version, error) {
	return m.conflic[name], nil
}
func (m *macDrive) Settle(name string) error { delete(m.conflic, name); return nil }
func (m *macDrive) Account(was []byte) ([]byte, bool) {
	return []byte(m.who), was == nil || string(was) == m.who
}
func (m *macDrive) Online() bool { return m.online }

// mac is a Mac with Gocast.
type mac struct {
	t    *testing.T
	name string
	dir  string
	a    All
	busy bool
	bad  error // of Now
	// crash has Gocast quit once the change is made.
	crash bool
	// half has it quit before: with the files up to "here" or "presets"
	// written.
	half string
	// changing is called as a change begins.
	changing func()
	lost     bool // what was set, since the last Now
	c        *macDrive
	s        *Sync
	clock    *time.Time
	skew     time.Duration
	moved    map[string]string
}

func (m *mac) Now() (All, error) {
	if m.lost {
		m.lost = false
		return All{}, ErrLost
	}
	return clone(m.a), m.bad
}

type crashed struct{}

func (m *mac) Change(renamed map[string]string, change func(All) (All, error)) error {
	if m.busy {
		return ErrBusy
	}
	if m.changing != nil {
		m.changing()
	}
	b, err := change(clone(m.a))
	if err != nil {
		return err
	}
	if m.half != "" {
		if m.a.Here = clone(b).Here; m.half == "presets" {
			m.a.Presets = clone(b).Presets
		}
		m.half = ""
		panic(crashed{})
	}
	m.a = clone(b)
	for from, to := range renamed {
		m.moved[from] = to
	}
	if m.crash {
		m.crash = false
		panic(crashed{})
	}
	return nil
}

func clone(a All) All {
	b := a
	s := &b.Settings
	for _, k := range settings.HotkeyKinds {
		p := k.Map(s)
		*p = maps.Clone(*p)
	}
	s.AppHotkeyNames = maps.Clone(s.AppHotkeyNames)
	s.HiddenItems, s.HiddenGroups = slices.Clone(s.HiddenItems), slices.Clone(s.HiddenGroups)
	s.ShownItems = maps.Clone(s.ShownItems)
	for g := range s.ShownItems {
		s.ShownItems[g] = slices.Clone(s.ShownItems[g])
	}
	if s.ClipboardIgnoredApps != nil {
		l := slices.Clone(*s.ClipboardIgnoredApps)
		s.ClipboardIgnoredApps = &l
	}
	b.Presets = slices.Clone(a.Presets)
	for i := range b.Presets {
		b.Presets[i].Env = maps.Clone(b.Presets[i].Env)
	}
	b.Here = maps.Clone(a.Here)
	return b
}

type world struct {
	t     *testing.T
	d     *drive
	clock time.Time
	macs  []*mac
}

func newWorld(t *testing.T, n int) *world {
	w := &world{t: t, d: &drive{files: map[string][]byte{}}, clock: time.Date(2027, 1, 2, 9, 0, 0, 0, time.Local)}
	for i := range n {
		m := &mac{t: t, name: string(rune('A' + i)), dir: t.TempDir(), clock: &w.clock, moved: map[string]string{}}
		m.c = &macDrive{d: w.d, files: map[string][]byte{}, unsent: map[string]bool{}, away: map[string]bool{}, online: true, who: "hugo", conflic: map[string][]notesync.Version{}}
		if err := os.WriteFile(filepath.Join(m.dir, "settings.json"), []byte("{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		m.open()
		w.macs = append(w.macs, m)
	}
	return w
}

// open is Gocast opened again.
func (m *mac) open() {
	m.s = New(Options{
		Local: m, Cloud: m.c, File: filepath.Join(m.dir, "settings-sync.json"), Dir: m.dir,
		Files: []string{filepath.Join(m.dir, "settings.json"), filepath.Join(m.dir, "presets.json")},
		Now:   func() time.Time { return m.clock.Add(m.skew) },
	})
	m.s.on = true
}

// pass has the sync look once; quit, Gocast is opened again.
func (m *mac) pass() (st notesync.Status, err error) {
	m.t.Helper()
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crashed); !ok {
				panic(r)
			}
			m.open()
		}
	}()
	return m.s.pass()
}

func (m *mac) must(want notesync.State) {
	m.t.Helper()
	if st, err := m.pass(); err != nil || st.State != want {
		m.t.Fatalf("%s: %v, %v, want %v", m.name, st, err, want)
	}
}

// settle has all of them online and looking until nothing changes.
func (w *world) settle() {
	w.t.Helper()
	for i := 0; i < 12; i++ {
		for _, m := range w.macs {
			m.c.online, m.busy, m.bad = true, false, nil
			m.c.receive()
			clear(m.c.away)
			w.clock = w.clock.Add(15 * time.Second)
			if _, err := m.pass(); err != nil {
				w.t.Fatalf("%s: %v", m.name, err)
			}
			m.c.send()
		}
	}
	writes := 0
	for _, m := range w.macs {
		writes -= m.c.writes
		m.c.receive()
		w.clock = w.clock.Add(15 * time.Second)
		m.must(notesync.Synced)
		writes += m.c.writes
	}
	if writes != 0 {
		w.t.Fatalf("still writing: %d", writes)
	}
}

func (w *world) same() {
	w.t.Helper()
	a := w.macs[0].a.Doc()
	for _, m := range w.macs[1:] {
		if b := m.a.Doc(); !a.equal(b) {
			w.t.Fatalf("%s and %s differ:\n%s\n%s", w.macs[0].name, m.name, show(a), show(b))
		}
	}
}

func show(d Doc) string {
	var b strings.Builder
	for _, key := range keysOf(d) {
		fmt.Fprintf(&b, "  %s = %s\n", key, d[key])
	}
	return b.String()
}

func preset(id, name string) presets.Preset {
	return presets.Preset{ID: id, Name: name, Dir: "~/" + name, Command: "run " + name}
}

func (m *mac) preset(id string) *presets.Preset {
	if i := presets.Find(m.a.Presets, id); i >= 0 {
		return &m.a.Presets[i]
	}
	return nil
}

func (m *mac) remove(id string) {
	m.a.Presets = slices.DeleteFunc(m.a.Presets, func(p presets.Preset) bool { return p.ID == id })
	delete(m.a.Settings.PresetHotkeys, id)
}

// Each item on its own: what each Mac changes stays, and of the same one the
// last.
func TestItemByItem(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.FontSize = 15
	w.settle()
	if b.a.Settings.FontSize != 15 {
		t.Fatal(b.a.Settings.FontSize)
	}
	a.a.Settings.TerminalLook = settings.TerminalLooks[1]
	b.a.Settings.NotesZoom = 120
	a.a.Settings.FontSize = 17
	for _, m := range w.macs { // neither knows of the other's
		_, _ = m.pass()
		w.clock = w.clock.Add(time.Minute)
	}
	b.a.Settings.FontSize = 19
	w.settle()
	w.same()
	s := a.a.Settings
	if s.FontSize != 19 || s.NotesZoom != 120 || s.TerminalLook != settings.TerminalLooks[1] {
		t.Fatal(s.FontSize, s.NotesZoom, s.TerminalLook)
	}
	// Back to the default, too.
	a.a.Settings.FontSize = 0
	w.settle()
	if w.same(); b.a.Settings.FontSize != 0 {
		t.Fatal(b.a.Settings.FontSize)
	}
}

// A change back to what was there before the other Mac's is one.
func TestThereAndBack(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.FontSize = 13
	w.settle()
	b.a.Settings.FontSize = 15
	_, _ = b.pass()
	w.clock = w.clock.Add(time.Minute)
	a.a.Settings.FontSize = 14
	_, _ = a.pass()
	w.clock = w.clock.Add(time.Minute)
	a.a.Settings.FontSize = 13
	w.settle()
	if w.same(); b.a.Settings.FontSize != 13 {
		t.Fatal(b.a.Settings.FontSize)
	}
}

func TestJoin(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings = settings.Settings{
		FontSize: 15, TerminalShortcut: "Ctrl+Alt+T",
		AppHotkeys: map[string]string{"com.apple.Safari": "Cmd+Alt+S"}, AppHotkeyNames: map[string]string{"com.apple.Safari": "Safari"},
		HiddenItems: []string{"app:x"},
	}
	a.a.Presets = []presets.Preset{preset("a1", "web"), preset("a2", "api")}
	a.a.Presets[1].Default = true
	a.a.Presets[1].Env = map[string]string{"TOKEN": "geheim-a"}
	b.a.Settings = settings.Settings{
		FontSize: 18, NotesZoom: 110,
		AppHotkeys: map[string]string{"com.apple.Mail": "Cmd+Alt+M"}, AppHotkeyNames: map[string]string{"com.apple.Mail": "Mail"},
		PresetHotkeys: map[string]string{"b1": "Cmd+Alt+1"}, HiddenItems: []string{"app:y", "preset:b1"},
	}
	b.a.Presets = []presets.Preset{preset("b1", "web"), preset("b2", "logs")}
	b.a.Presets[0].Env = map[string]string{"KEY": "geheim-b"}
	for range 3 {
		w.clock = w.clock.Add(time.Minute)
		_, _ = a.pass()
	}
	a.c.send()
	w.settle()
	w.same()
	s := b.a.Settings
	if s.FontSize != 15 || s.NotesZoom != 110 || s.TerminalShortcut == "" || len(s.AppHotkeys) != 2 || len(s.HiddenItems) != 3 {
		t.Fatalf("%+v", s)
	}
	// The same preset on both is one, with the values of this Mac.
	if len(b.a.Presets) != 3 || b.moved["b1"] != "a1" || b.preset("a1").Env["KEY"] != "geheim-b" || s.PresetHotkeys["a1"] == "" {
		t.Fatalf("%+v %v", b.a.Presets, b.moved)
	}
	if !slices.Contains(s.HiddenItems, "preset:a1") || !b.preset("a2").Default {
		t.Fatalf("%+v", s.HiddenItems)
	}
	if m := b.a.Here["a2"].Missing; !slices.Equal(m, []string{"TOKEN"}) {
		t.Fatal(m)
	}
	if n := b.s.News(); n.Replaced != 2 || n.Backup == "" { // the size, and the terminal's shortcut
		t.Fatalf("%+v", n)
	}
	if _, err := os.Stat(filepath.Join(b.s.News().Backup, "settings.json")); err != nil {
		t.Fatal(err)
	}
	if n := a.s.News(); n.Replaced != 0 {
		t.Fatalf("%+v", n)
	}
	w.noSecrets("geheim")
}

func (w *world) noSecrets(words ...string) {
	w.t.Helper()
	for name, data := range w.d.files {
		for _, s := range append(words, "geheim") {
			if bytes.Contains(data, []byte(s)) {
				w.t.Fatalf("%s has %s:\n%s", name, s, data)
			}
		}
	}
}

// Two presets that are others are both kept, and a preset changed elsewhere
// keeps this Mac's values and folder.
func TestPresets(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Presets[0].Env = map[string]string{"TOKEN": "geheim"}
	w.settle()
	b.preset("a1").Env = map[string]string{"TOKEN": "geheim-hier"}
	h := b.a.Here["a1"]
	h.Dir = "/Volumes/hier"
	b.a.Here["a1"] = h
	b.a.Here = b.a.Settled()
	if len(b.a.Here["a1"].Missing) != 0 {
		t.Fatal(b.a.Here)
	}
	w.settle()
	a.preset("a1").Command = "run it"
	w.settle()
	w.same()
	if p := b.preset("a1"); p.Command != "run it" || p.Env["TOKEN"] != "geheim-hier" || b.a.Here["a1"].Dir != "/Volumes/hier" {
		t.Fatalf("%+v %+v", p, b.a.Here)
	}
	k := KeptIn(b.dir, w.clock)
	if len(k) != 1 || k[0].Deleted || k[0].Preset.Command != "run web" || k[0].Preset.Env["TOKEN"] != "geheim-hier" {
		t.Fatalf("%+v", k)
	}
	// Deleted there, it is kept here, with its values.
	a.remove("a1")
	w.settle()
	w.same()
	k = KeptIn(b.dir, w.clock)
	if len(b.a.Presets) != 0 || len(k) != 2 || !k[0].Deleted || k[0].Preset.Env["TOKEN"] != "geheim-hier" || k[0].DaysLeft(w.clock) != 30 {
		t.Fatalf("%+v %+v", b.a.Presets, k)
	}
	// Put back, it is back on both.
	b.a.Presets = append(b.a.Presets, k[0].Preset)
	b.a.Here["a1"] = k[0].Here
	if err := k[0].Forget(); err != nil {
		t.Fatal(err)
	}
	w.settle()
	w.same()
	if p := a.preset("a1"); p == nil || p.Command != "run it" {
		t.Fatalf("%+v", a.a.Presets)
	}
	w.clock = w.clock.Add(31 * day)
	Purge(b.dir, w.clock)
	if k := KeptIn(b.dir, w.clock); len(k) != 0 {
		t.Fatal(k)
	}
	if l, _ := filepath.Glob(filepath.Join(b.dir, "settings-*")); len(l) != 1 { // the state
		t.Fatal(l)
	}
	w.noSecrets()
}

// The same shortcut set for two things: the last keeps it, and the other Mac
// says so.
func TestSameShortcut(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	w.settle()
	a.a.Settings.AppHotkeys = map[string]string{"com.apple.Safari": "Cmd+Alt+S"}
	_, _ = a.pass()
	w.clock = w.clock.Add(time.Minute)
	b.a.Settings.NoteHotkeys = map[string]string{"new": "Alt+Cmd+S"}
	_, _ = b.pass()
	w.settle()
	w.same()
	if len(a.a.Settings.AppHotkeys) != 0 || a.a.Settings.NoteHotkeys["new"] == "" {
		t.Fatalf("%+v", a.a.Settings)
	}
	if n := a.s.News().Taken; len(n) != 1 || n[0].Key != underApp+"com.apple.Safari" || n[0].By != underNote+"new" {
		t.Fatalf("%+v", n)
	}
	if n := b.s.News().Taken; len(n) != 0 { // it never had it
		t.Fatalf("%+v", n)
	}
	a.open() // it is remembered
	w.settle()
	if len(a.s.News().Taken) != 1 {
		t.Fatal("forgotten")
	}
	a.a.Settings.AppHotkeys = map[string]string{"com.apple.Safari": "Cmd+Alt+A"}
	w.settle()
	if w.same(); len(a.s.News().Taken) != 0 || len(b.a.Settings.AppHotkeys) != 1 {
		t.Fatalf("%+v", a.s.News())
	}
	// Dismissed, it does not come back.
	a.a.Settings.LauncherShortcut = "Ctrl+Alt+L"
	_, _ = a.pass()
	w.clock = w.clock.Add(time.Minute)
	b.a.Settings.ClipboardShortcut = "Ctrl+Alt+L"
	w.settle()
	if len(a.s.News().Taken) != 1 || a.a.Settings.LauncherShortcut != "" {
		t.Fatalf("%+v", a.s.News())
	}
	a.s.Dismiss(keyLauncher)
	w.settle()
	a.open()
	w.settle()
	if len(a.s.News().Taken) != 0 {
		t.Fatal("back")
	}
}

// A file damaged, not downloaded, or unreadable: what is here stays.
func TestBrokenFiles(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.FontSize = 15
	w.settle()
	name := Folder + "/" + a.s.st.Device + ext
	good := b.c.files[name]
	for _, bad := range []string{"", "{", `{"format":1,"items":{"terminal/fontSize":`, "[]", "null"} {
		b.c.files[name] = []byte(bad)
		was := clone(b.a)
		st, err := b.pass()
		if bad != "null" && err == nil {
			t.Fatalf("%q: %v", bad, st)
		}
		if !b.a.Doc().equal(was.Doc()) {
			t.Fatalf("%q changed it", bad)
		}
	}
	// What can be read goes on, and this Mac's own file too.
	b.a.Settings.NotesZoom = 130
	_, _ = b.pass()
	if !bytes.Contains(b.c.files[Folder+"/"+b.s.st.Device+ext], []byte("130")) {
		t.Fatal("not written")
	}
	b.c.files[name] = good
	b.c.away[name] = true
	b.must(notesync.Syncing)
	b.c.online = false
	b.must(notesync.Offline)
	w.settle()
	w.same()
	// This Mac's own one damaged is written anew.
	own := Folder + "/" + b.s.st.Device + ext
	b.c.files[own] = []byte("{")
	w.settle()
	if !bytes.Contains(b.c.files[own], []byte("130")) {
		t.Fatalf("%s", b.c.files[own])
	}
}

// A Mac does not join before it knows what there is.
func TestJoinWaits(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.FontSize = 15
	for range 3 {
		w.clock = w.clock.Add(time.Minute)
		_, _ = a.pass()
	}
	a.c.send()
	b.a.Settings.FontSize = 18
	b.must(notesync.Syncing) // no folder yet
	b.c.receive()
	b.c.away[Folder+"/"+a.s.st.Device+ext] = true
	b.must(notesync.Syncing)
	if b.a.Settings.FontSize != 18 || b.c.writes != 0 {
		t.Fatal(b.a.Settings.FontSize, b.c.writes)
	}
	w.settle()
	if w.same(); b.a.Settings.FontSize != 15 {
		t.Fatal(b.a.Settings.FontSize)
	}
}

// What a later Gocast writes is left as it is, and carried along.
func TestLaterGocast(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	w.settle()
	at := w.clock.UnixMilli()
	newer := fmt.Sprintf(`{"format":1,"later":true,"items":{
		"windows/gap":{"v":{"px":8},"at":%d,"by":"zz"},
		"terminal/look":{"v":"glass","at":%[1]d,"by":"zz"},
		"preset/a1":{"v":{"name":"web","dir":"~/web","command":"run web","icon":"star"},"at":%[1]d,"by":"zz"}}}`, at)
	w.d.files[Folder+"/zz.json"] = []byte(newer)
	w.d.files[Folder+"/yy.json"] = []byte(`{"format":2,"whatever":[1]}`)
	look := a.a.Settings.TerminalLook
	w.settle()
	a.preset("a1").Command = "run it"
	w.settle()
	w.same()
	if a.a.Settings.TerminalLook != look {
		t.Fatal(a.a.Settings.TerminalLook)
	}
	for _, m := range []*mac{a, b} {
		items := m.s.st.Items
		if string(items["windows/gap"].Value) != `{"px":8}` || string(items[keyLook].Value) != `"glass"` || !strings.Contains(string(items["preset/a1"].Value), `"icon":"star"`) || !strings.Contains(string(items["preset/a1"].Value), "run it") {
			t.Fatalf("%s: %v", m.name, items)
		}
	}
	if string(w.d.files[Folder+"/yy.json"]) != `{"format":2,"whatever":[1]}` || string(w.d.files[Folder+"/zz.json"]) != newer {
		t.Fatal("touched")
	}
}

// Gocast learns of a new kind of setting: what this Mac has joins in.
func TestNewKind(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.NotesZoom = 120
	w.settle()
	for _, m := range w.macs { // as if 0.6.0 had not known of it
		m.s.st.Kinds = slices.DeleteFunc(m.s.st.Kinds, func(k string) bool { return k == keyNotesZoom })
		delete(m.s.st.Last, keyNotesZoom)
		for name := range w.d.files {
			delete(w.d.files, name)
		}
		m.c.files = map[string][]byte{}
		delete(m.s.st.Items, keyNotesZoom)
	}
	b.a.Settings.NotesZoom = 140
	w.settle()
	if w.same(); b.a.Settings.NotesZoom != 120 {
		t.Fatal(b.a.Settings.NotesZoom)
	}
}

// Off, what is set here is noted with its time, and nothing goes out.
func TestOffAndOn(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	w.settle()
	a.a.Settings.FontSize = 15
	writes := a.c.writes
	a.s.noteOff()
	w.clock = w.clock.Add(time.Hour)
	b.a.Settings.FontSize = 18
	_, _ = b.pass()
	w.clock = w.clock.Add(time.Hour)
	a.a.Settings.NotesZoom = 120
	a.open()
	a.s.noteOff()
	if a.c.writes != writes {
		t.Fatal("written while off")
	}
	w.settle()
	if w.same(); a.a.Settings.FontSize != 18 || b.a.Settings.NotesZoom != 120 {
		t.Fatal(a.a.Settings.FontSize, b.a.Settings.NotesZoom)
	}
	if l, _ := filepath.Glob(filepath.Join(a.dir, backupPrefix+"*")); len(l) != 1 {
		t.Fatal(l) // once alone
	}
}

// Being set just now: what is new waits, and what is set goes out.
func TestBusy(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	w.settle()
	b.a.Settings.FontSize = 15
	_, _ = b.pass()
	b.c.send()
	a.c.receive()
	a.busy = true
	a.a.Settings.NotesZoom = 120
	a.must(notesync.Syncing)
	if a.a.Settings.FontSize != 0 || !a.s.held {
		t.Fatal(a.a.Settings.FontSize)
	}
	a.busy = false
	a.must(notesync.Syncing)
	if a.a.Settings.FontSize != 15 {
		t.Fatal(a.a.Settings.FontSize)
	}
	w.settle()
	w.same()
}

// Files of this Mac's that can't be read are not all deleted.
func TestUnreadableHere(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	w.settle()
	was := a.a
	a.a, a.bad = All{}, errors.New("damaged")
	if _, err := a.pass(); err == nil {
		t.Fatal("went on")
	}
	a.s.noteOff()
	a.a, a.bad = was, nil
	w.settle()
	if len(b.a.Presets) != 1 {
		t.Fatal("deleted")
	}
}

// The folder deleted: every Mac has all of it still, and it is made again,
// unless the notes' sync asks about it.
func TestFolderGone(t *testing.T) {
	w := newWorld(t, 1)
	a := w.macs[0]
	a.a.Settings.FontSize = 15
	w.settle()
	gone := func() { a.c.files, a.c.folder, w.d.files = map[string][]byte{}, false, map[string][]byte{} }
	gone()
	may := false
	a.s.o.MayMake = func() bool { return may }
	a.must(notesync.Syncing)
	w.clock = w.clock.Add(goneAfter)
	a.must(notesync.Missing)
	if a.c.folder {
		t.Fatal("made")
	}
	may = true
	a.must(notesync.Syncing)
	if len(a.c.files) != 1 || a.a.Settings.FontSize != 15 {
		t.Fatal(a.c.files)
	}
	w.settle()
}

// Another's iCloud Drive: nothing of this one's is taken for deleted there.
func TestAnotherAccount(t *testing.T) {
	w := newWorld(t, 1)
	a := w.macs[0]
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	a.a.Settings.FontSize = 15
	w.settle()
	a.c.who, a.c.files, w.d.files = "other", map[string][]byte{}, map[string][]byte{}
	w.settle()
	if len(a.a.Presets) != 1 || a.a.Settings.FontSize != 15 || len(w.d.files) != 1 {
		t.Fatal(a.a, w.d.files)
	}
}

// Two Macs with one state, one made from the other's copy: they get a file
// each.
func TestCopiedMac(t *testing.T) {
	w := newWorld(t, 2)
	a, b := w.macs[0], w.macs[1]
	a.a.Settings.FontSize = 15
	a.a.Presets = []presets.Preset{preset("a1", "web")}
	for range 3 {
		w.clock = w.clock.Add(time.Minute)
		_, _ = a.pass()
	}
	a.c.send()
	data, err := os.ReadFile(a.s.o.File)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(b.s.o.File, data, 0o600); err != nil {
		t.Fatal(err)
	}
	b.a = clone(a.a)
	b.open()
	b.c.receive()
	a.a.Settings.FontSize, b.a.Settings.NotesZoom = 17, 120
	_, _ = a.pass()
	_, _ = b.pass()
	// iCloud keeps one, and the other as a conflict.
	name := Folder + "/" + a.s.st.Device + ext
	b.c.conflic[name] = []notesync.Version{{Data: b.c.files[name]}}
	a.c.send()
	delete(b.c.unsent, name)
	b.c.files[name] = w.d.files[name]
	w.settle()
	w.same()
	if s := a.a.Settings; s.FontSize != 17 || s.NotesZoom != 120 || a.s.st.Device == b.s.st.Device {
		t.Fatal(s.FontSize, s.NotesZoom, a.s.st.Device, b.s.st.Device)
	}
}

func TestFullAndNotAllowed(t *testing.T) {
	w := newWorld(t, 1)
	a := w.macs[0]
	w.settle()
	a.a.Settings.FontSize = 15
	a.c.writeE = notesync.ErrFull
	if _, err := a.pass(); !errors.Is(err, notesync.ErrFull) {
		t.Fatal(err)
	}
	a.c.writeE = nil
	a.c.err = notesync.ErrNoPermission
	if _, err := a.pass(); !errors.Is(err, notesync.ErrNoPermission) || a.s.allowed {
		t.Fatal(err)
	}
	a.c.err = nil
	w.settle()
}

// The loop: on, it syncs by itself; off, it does no more.
func TestLoop(t *testing.T) {
	w := newWorld(t, 1)
	a := w.macs[0]
	a.c.folder = true
	a.s.on = false
	changed := make(chan struct{}, 100)
	a.s.o.Changed = func() { changed <- struct{}{} }
	a.a.Settings.FontSize = 15
	a.s.SetOn(true)
	defer a.s.Quit()
	end := time.After(5 * time.Second)
	for a.s.Status().State != notesync.Syncing || len(a.s.News().Backup) == 0 {
		select {
		case <-changed:
		case <-end:
			t.Fatal(a.s.Status(), a.s.News())
		}
	}
	a.s.SetOn(false)
	if a.s.Status().State != notesync.Off {
		t.Fatal(a.s.Status())
	}
}

// Many Macs, each setting this and that, with clocks that are wrong, files
// that come late, Gocast quitting in between: in the end all have the same,
// and no value of an environment variable left its Mac.
func TestManyMacs(t *testing.T) {
	rounds := 60
	if testing.Short() {
		rounds = 10
	}
	if n, err := strconv.Atoi(os.Getenv("GOCAST_ROUNDS")); err == nil {
		rounds = n
	}
	for seed := range rounds {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			r := rand.New(rand.NewSource(int64(seed)))
			w := newWorld(t, 2+r.Intn(3))
			for i, m := range w.macs {
				m.skew = time.Duration(r.Intn(20)-10) * time.Minute
				for range r.Intn(6) {
					m.any(r, i)
				}
			}
			for range 60 {
				i := r.Intn(len(w.macs))
				m := w.macs[i]
				w.clock = w.clock.Add(time.Duration(r.Intn(90)) * time.Second)
				switch r.Intn(9) {
				case 0, 1, 2:
					m.any(r, i)
				case 3:
					m.c.send()
				case 4:
					m.c.receive()
					for name := range m.c.files {
						m.c.away[name] = r.Intn(6) == 0
					}
				case 5:
					m.open()
				case 6:
					m.crash = true
					_, _ = m.pass()
					m.crash = false
				case 7:
					m.busy = !m.busy
				default:
					_, _ = m.pass()
				}
			}
			had := map[*mac][]presets.Preset{}
			for _, m := range w.macs {
				had[m] = clone(m.a).Presets
			}
			w.settle()
			w.same()
			w.noSecrets()
			for _, m := range w.macs {
				// A preset is as it was, or kept as it was.
				kept := KeptIn(m.dir, w.clock)
				for _, p := range had[m] {
					same := func(q presets.Preset) bool {
						return q.Name == p.Name && q.Dir == p.Dir && q.Command == p.Command && maps.Equal(q.Env, p.Env)
					}
					if !slices.ContainsFunc(m.a.Presets, same) && !slices.ContainsFunc(kept, func(k Kept) bool { return same(k.Preset) }) {
						t.Fatalf("%s lost %+v", m.name, p)
					}
				}
				used := map[string]string{}
				for key, v := range m.a.Doc() {
					if a := accelOf(key, v); a != "" {
						if used[a] != "" {
							t.Fatalf("%s is for both %s and %s", a, key, used[a])
						}
						used[a] = key
					}
				}
				for _, p := range m.a.Presets {
					for name, v := range p.Env {
						if !strings.HasPrefix(v, "geheim-"+m.name) {
							t.Fatalf("%s: %s=%s", m.name, name, v)
						}
					}
				}
			}
		})
	}
}

// any sets something, as the user may.
func (m *mac) any(r *rand.Rand, i int) {
	s := &m.a.Settings
	accel := []string{"Ctrl+Alt+A", "Ctrl+Alt+B", "Ctrl+Alt+C", "Cmd+Alt+D", ""}[r.Intn(5)]
	if accel != "" { // the app takes it from what has it
		for _, p := range []*string{&s.LauncherShortcut, &s.TerminalShortcut, &s.ClipboardShortcut} {
			if *p == accel {
				*p = ""
			}
		}
		for _, k := range settings.HotkeyKinds {
			p := k.Map(s)
			maps.DeleteFunc(*p, func(_, a string) bool { return a == accel })
		}
	}
	in := func(p *map[string]string, id string) {
		if *p == nil {
			*p = map[string]string{}
		}
		if (*p)[id] = accel; accel == "" {
			delete(*p, id)
		}
	}
	switch r.Intn(13) {
	case 0:
		s.FontSize = []int{0, 12, 15, 18}[r.Intn(4)]
	case 1:
		s.LauncherShortcut = accel
	case 2:
		s.TerminalShortcut = accel
	case 3:
		id := []string{"app.x", "app.y"}[r.Intn(2)]
		if in(&s.AppHotkeys, id); s.AppHotkeyNames == nil {
			s.AppHotkeyNames = map[string]string{}
		}
		if s.AppHotkeyNames[id] = id; accel == "" {
			delete(s.AppHotkeyNames, id)
		}
	case 4:
		in(&s.ActionHotkeys, []string{"lock", "sleep"}[r.Intn(2)])
	case 5:
		id := fmt.Sprintf("app:%d", r.Intn(3))
		if j := slices.Index(s.HiddenItems, id); j >= 0 {
			s.HiddenItems = slices.Delete(slices.Clone(s.HiddenItems), j, j+1)
		} else {
			s.HiddenItems = append(slices.Clone(s.HiddenItems), id)
		}
	case 6, 7:
		id := fmt.Sprintf("%s%d", m.name, r.Intn(1000))
		p := preset(id, []string{"web", "api", "logs", "db"}[r.Intn(4)])
		if r.Intn(2) == 0 {
			p.Env = map[string]string{"K" + fmt.Sprint(r.Intn(3)): "geheim-" + m.name}
		}
		if m.preset(id) == nil {
			m.a.Presets = append(m.a.Presets, p)
		}
	case 8:
		if n := len(m.a.Presets); n > 0 {
			m.remove(m.a.Presets[r.Intn(n)].ID)
		}
	case 9:
		if n := len(m.a.Presets); n > 0 {
			m.a.Presets[r.Intn(n)].Command = fmt.Sprintf("run %d", r.Intn(100))
		}
	case 10:
		if n := len(m.a.Presets); n > 1 {
			j := r.Intn(n)
			m.a.Presets[0], m.a.Presets[j] = m.a.Presets[j], m.a.Presets[0]
		}
	case 11:
		if n := len(m.a.Presets); n > 0 {
			j := r.Intn(n)
			for k := range m.a.Presets {
				m.a.Presets[k].Default = k == j
			}
			in(&s.PresetHotkeys, m.a.Presets[j].ID)
		}
	case 12:
		if n := len(m.a.Presets); n > 0 {
			p := &m.a.Presets[r.Intn(n)]
			if p.Env = maps.Clone(p.Env); p.Env == nil {
				p.Env = map[string]string{}
			}
			if k := "K" + fmt.Sprint(r.Intn(3)); p.Env[k] == "" {
				p.Env[k] = "geheim-" + m.name
			} else {
				delete(p.Env, k)
			}
		}
	}
	m.a.Here = m.a.Settled()
}
