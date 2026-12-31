package notesync

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// onDisk is a Mac whose iCloud Drive is a folder on the disk.
func onDisk(t *testing.T) (*simMac, *icloud, *Sync) {
	m := newWorld(t, 1, 1).macs[0]
	c, _ := testCloud(t)
	s := New(Options{Replaced: replaced, Local: m, Cloud: c, File: filepath.Join(t.TempDir(), "state.json"), Now: func() time.Time { return m.w.now }})
	s.load()
	return m, c, s
}

// A note with the name of a folder in iCloud Drive gets another name.
func TestFolderNamedAsNote(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("a", "a note")
	do(t, os.Mkdir(filepath.Join(c.root, "a.md"), 0o755))
	for range 5 {
		m.w.now = m.w.now.Add(time.Minute)
		if _, err := s.run(); err == nil {
			return
		}
	}
	_, err := s.run()
	t.Errorf("Failed for good: %v", err)
}

// A file in iCloud Drive that may not be read stops no other note.
func TestUnreadableOnDisk(t *testing.T) {
	m, c, s := onDisk(t)
	put(t, c, "locked.md", "x")
	do(t, os.Chmod(filepath.Join(c.root, "locked.md"), 0))
	if _, err := os.ReadFile(filepath.Join(c.root, "locked.md")); err == nil {
		t.Skip("root reads everything")
	}
	m.write("a", "a note")
	for range 5 {
		m.w.now = m.w.now.Add(time.Minute)
		s.run()
	}
	is(t, c, "a.md", "a note")
}

// A note whose file in iCloud Drive changes its name in capitals alone is
// still sent.
func TestNameInOtherCaseOnDisk(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("note", "one")
	run := func() {
		for range 10 {
			m.w.now = m.w.now.Add(20 * time.Second)
			s.run()
		}
	}
	run()
	do(t, os.Rename(filepath.Join(c.root, "note.md"), filepath.Join(c.root, "Note.md")))
	run()
	m.write("note", "one, two")
	run()
	is(t, c, "note.md", "one, two")
}

// A note deleted here as another device's text of it is on its way stays, with
// that text.
func TestDeletedAsNewerComes(t *testing.T) {
	m, c, s := onDisk(t)
	c.pretend = true
	m.write("a", "one")
	run := func() {
		for range 10 {
			m.w.now = m.w.now.Add(20 * time.Second)
			s.run()
		}
	}
	run()
	stale := true
	c.stale = func(path string) bool { return stale && filepath.Base(path) == "a.md" }
	m.remove("a")
	s.Deleted("a")
	run()
	is(t, c, "a.md", "one")
	if _, asked := s.fetched["a.md"]; !asked {
		t.Error("not asked for")
	}
	stale = false
	put(t, c, "a.md", "one, from the iPhone")
	run()
	if got := m.read("a"); got != "one, from the iPhone" {
		t.Errorf("the note has %q", got)
	}
}
