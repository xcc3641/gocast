package notesync

import (
	"os"
	"path/filepath"
	"testing"
	"testing/synctest"
	"time"
)

// The settings' sync makes the folder again after it was deleted, the notes'
// sync off or not looking yet: the notes are asked about all the same, and
// not taken for deleted one by one.
func TestFolderRemade(t *testing.T) {
	for _, off := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			w, c, s, _ := running(t)
			w.some(1)
			s.SetOn(true)
			after(s, 5*time.Second)
			c.carry()
			after(s, 30*time.Second)
			if s.Status().State != Synced {
				t.Fatal(s.Status())
			}
			if off {
				s.SetOn(false)
				after(s, time.Second)
			}
			c.files, c.folder = map[string]*simFile{}, false
			if !s.FolderGone() {
				t.Error("not noted")
			}
			c.folder = true // made by the settings' sync
			s.SetOn(true)
			after(s, 5*time.Minute)
			if want := (Status{State: Missing, Notes: 1}); s.Status() != want || len(c.trash) != 0 {
				t.Errorf("off %v: %v, in the Trash %v", off, s.Status(), c.trash)
			}
			s.PutBack()
			after(s, 30*time.Second)
			c.carry()
			after(s, time.Minute)
			if s.Status().State != Synced || len(c.files) == 0 {
				t.Errorf("put back: %v, %v", s.Status(), c.files)
			}
		})
	}
}

// With no note synced yet there is nothing to ask about.
func TestFolderGoneBefore(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, c, s, _ := running(t)
		s.SetOn(false)
		after(s, time.Second)
		if !s.FolderGone() {
			t.Error("not said")
		}
		if _, err := os.Stat(s.o.File); err == nil {
			t.Error("a state of nothing")
		}
		c.folder = true
		s.SetOn(true)
		after(s, time.Minute)
		if s.Status().State != Synced {
			t.Error(s.Status())
		}
	})
}

// The settings' files below the notes' own folder are no notes, and none of
// the other Macs' either.
func TestSettingsBeside(t *testing.T) {
	dir := filepath.Join(t.TempDir(), FolderName)
	sub := filepath.Join(dir, metaDir, "settings")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sub, "ab.json"), []byte(`{"format":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Pretend(dir)
	if l, err := c.List(""); err != nil || len(l) != 0 {
		t.Errorf("%v, %v", l, err)
	}
	s := &Sync{cloud: c, st: &state{}, meta: map[string]device{}}
	p := &pass{s: s, now: time.Now()}
	if err := p.readOthers(); err != nil || len(p.others) != 0 || p.busy || p.unheard || p.err != nil {
		t.Errorf("%v %+v", err, p)
	}
}
