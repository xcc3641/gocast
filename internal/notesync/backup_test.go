package notesync

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// dataFolder has the notes of m in a folder of the data folder, as Gocast
// has them, and the state beside it.
func dataFolder(m *simMac) *odd {
	data := m.w.t.TempDir()
	m.dir = filepath.Join(data, "Notes")
	o := &odd{simMac: m, state: filepath.Join(data, "state.json")}
	o.begin()
	return o
}

// backups are the copies of the notes beside their folder: of each, its
// files with their texts.
func (o *odd) backups() map[string]map[string]string {
	t := o.w.t
	data := filepath.Dir(o.dir)
	entries, err := os.ReadDir(data)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]map[string]string{}
	for _, e := range entries {
		if e.Name() == "Notes" || e.Name() == keptDir || !e.IsDir() {
			continue
		}
		files := map[string]string{}
		err := filepath.WalkDir(filepath.Join(data, e.Name()), func(path string, f fs.DirEntry, err error) error {
			if err != nil || f.IsDir() {
				return err
			}
			text, err := os.ReadFile(path)
			name, _ := filepath.Rel(filepath.Join(data, e.Name()), path)
			files[name] = string(text)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		all[e.Name()] = files
	}
	return all
}

func (o *odd) wantBackups(want map[string]map[string]string) {
	o.w.t.Helper()
	if got := o.backups(); !maps.EqualFunc(got, want, maps.Equal) {
		o.w.t.Fatalf("copies\n%v\nwant\n%v", got, want)
	}
}

// The first pass copies all of the notes' folder beside it, as it is, before
// anything changes here or in iCloud Drive, and later ones don't.
func TestBackup(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	index := filepath.Join(a.dir, ".gocast-notes.json")
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(os.WriteFile(index, []byte(`{"pinned":["a"]}`), 0o644))
	do(os.Mkdir(filepath.Join(a.dir, "more"), 0o755))
	do(os.WriteFile(filepath.Join(a.dir, "more", "b.md"), []byte("two"), 0o644))
	do(os.WriteFile(filepath.Join(a.dir, ".tmp-1"), []byte("half"), 0o600))
	at := time.Date(2025, 1, 2, 3, 4, 5, 6000, time.UTC)
	do(os.Chtimes(a.path("a"), at, at))
	w.phone("a.md", "one, on the iPhone")
	w.phone("c.md", "three")
	a.carryAll()
	a.download()
	a.folder = true

	name := "notes-backup-2026-12-30"
	want := map[string]string{"a.md": "one", ".gocast-notes.json": `{"pinned":["a"]}`, "more/b.md": "two"}
	a.writeErr = func(string) error { a.wantBackups(map[string]map[string]string{name: want}); return nil }
	a.w.turns(20)
	if a.read("c") != "three" || a.read("a") != "one, on the iPhone" {
		t.Error("not synced")
	}
	dir := filepath.Join(filepath.Dir(a.dir), name)
	for file, mode := range map[string]fs.FileMode{"": 0o700, "more": 0o700, "a.md": 0o600, "more/b.md": 0o600, ".gocast-notes.json": 0o600} {
		info, err := os.Stat(filepath.Join(dir, file))
		do(err)
		if info.Mode().Perm() != mode {
			t.Errorf("%s: %v", file, info.Mode())
		}
		if file == "a.md" && !info.ModTime().Equal(at) {
			t.Errorf("a.md of %v", info.ModTime())
		}
	}

	// Gocast started again: no other.
	a.begin()
	w.turns(5)
	a.wantBackups(map[string]map[string]string{name: want})
}

// Beginning from nothing again, the sync copies the notes again, beside the
// first copy.
func TestBackupAgain(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	w.turns(20)
	w.now = w.now.Add(time.Minute)
	a.write("a", "two")
	w.turns(20)
	for _, broken := range []string{"", "{"} {
		if err := os.WriteFile(a.state, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		a.begin()
		w.turns(5)
	}
	a.wantBackups(map[string]map[string]string{
		"notes-backup-2026-12-30":   {"a.md": "one"},
		"notes-backup-2026-12-30-2": {"a.md": "two"},
		"notes-backup-2026-12-30-3": {"a.md": "two"},
	})
}

// A Mac without notes has nothing to copy, whether the folder is there or
// not.
func TestBackupOfNothing(t *testing.T) {
	for _, there := range []bool{false, true} {
		w := newWorld(t, 1, 1)
		a := dataFolder(w.macs[0])
		if there {
			if err := os.Mkdir(a.dir, 0o700); err != nil {
				t.Fatal(err)
			}
		}
		w.phone("a.md", "one")
		a.carryAll()
		w.turns(20)
		a.wantBackups(map[string]map[string]string{})
		if a.read("a") != "one" {
			t.Error("not synced")
		}
	}
}

// Without a copy the sync does not begin, and says why; once there is room
// for one, it does.
func TestBackupFails(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	a.write("b", "two")
	if err := os.Chmod(a.path("b"), 0); err != nil {
		t.Fatal(err)
	}
	if _, err := os.ReadFile(a.path("b")); err == nil {
		t.Skip("root reads everything")
	}
	for range 5 {
		if _, err := a.s.run(); !errors.Is(err, fs.ErrPermission) {
			t.Fatal(err)
		}
		a.begin()
	}
	if len(a.files) != 0 {
		t.Errorf("in iCloud Drive: %v", slices.Collect(maps.Keys(a.files)))
	}
	a.wantBackups(map[string]map[string]string{})
	if err := os.Chmod(a.path("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.turns(20)
	a.wantBackups(map[string]map[string]string{"notes-backup-2026-12-30": {"a.md": "one", "b.md": "two"}})
	if len(a.files) != 2 {
		t.Error("not synced")
	}
}

// A copy cut short, Gocast having quit, is no copy: it goes, and a whole one
// is made.
func TestBackupCutShort(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	a.write("b", "two")
	half := filepath.Join(filepath.Dir(a.dir), halfBackup+"123")
	if err := os.Mkdir(half, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(half, "a.md"), []byte("o"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.turns(5)
	a.wantBackups(map[string]map[string]string{"notes-backup-2026-12-30": {"a.md": "one", "b.md": "two"}})
}

// The copy of the notes goes 30 days after they were all in iCloud, the sync
// off or on; until then it stays, however long that takes.
func TestBackupGoes(t *testing.T) {
	for _, off := range []bool{false, true} {
		w := newWorld(t, 1, 1)
		a := dataFolder(w.macs[0])
		a.write("a", "one")
		beside := filepath.Join(filepath.Dir(a.dir), "notes-backup-2026-12-30 of mine")
		do(t, os.Mkdir(beside, 0o700))
		day := func() {
			w.now = w.now.Add(24 * time.Hour)
			a.s.purge()
		}
		a.writeErr = func(string) error { return errors.New("not now") }
		for range 40 {
			w.turns(3)
			day()
		}
		if n := len(a.backups()); n != 2 {
			t.Fatalf("off %v: %d copies with the notes not in iCloud yet", off, n)
		}
		a.writeErr = nil
		w.settleDown()
		w.turns(60)
		whole := a.s.st.Whole
		if whole.IsZero() {
			t.Fatal("never whole")
		}
		if off {
			a.s = New(Options{Replaced: replaced, Local: a, Cloud: a, File: a.state, Now: func() time.Time { return w.now }})
		}
		for w.now.Add(24*time.Hour).Sub(whole) < keptFor {
			day()
		}
		if n := len(a.backups()); n != 2 {
			t.Errorf("off %v: %d copies after 29 days", off, n)
		}
		day()
		day()
		if n := len(a.backups()); n != 1 {
			t.Errorf("off %v: %d copies after 30 days", off, n)
		}
		if _, err := os.Stat(beside); err != nil {
			t.Error("a folder of the user's is gone")
		}
	}
}
