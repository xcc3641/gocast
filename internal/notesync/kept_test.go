package notesync

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"
)

const (
	keptNote  = "2026-01-01-000000"
	keptTyped = "Shopping\n- [ ] milk\ncall Anna"
)

// givesWay is a Mac where a line was typed in a note, iCloud then making the
// text now, of another device, the current one, and telling the Mac nothing
// of a conflict. The next pass sees it.
func givesWay(t *testing.T, now string) (*simWorld, *odd) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	w.phone(keptNote+".md", "Shopping\n- [ ] milk")
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, keptTyped)
	w.turns(30)
	if string(w.files[keptNote+".md"].data) != keptTyped {
		t.Fatal("not sent")
	}
	w.elsewhere(b, now)
	return w, b
}

// elsewhere has another device's text come to the Mac.
func (w *simWorld) elsewhere(b *odd, now string) {
	w.now = w.now.Add(time.Minute)
	w.phone(keptNote+".md", now)
	b.carryAll()
	b.download()
}

func (w *simWorld) deletedElsewhere(b *odd) {
	w.now = w.now.Add(time.Minute)
	w.phoneDeletes(keptNote + ".md")
	w.turns(60)
	if b.read(keptNote) != "" {
		w.t.Fatal("not deleted here")
	}
}

// times is how many times the Mac put text into the Trash.
func (m *simMac) times(text string) (n int) {
	for _, v := range m.thrown {
		if _, what, _ := strings.Cut(v, " "); what == text {
			n++
		}
	}
	return n
}

// What was typed here and gave way to a text from elsewhere is in the Trash
// once the note is deleted, unless it is to be found all the same.
func TestTypedThenReplacedThenDeleted(t *testing.T) {
	const theirs = "Shopping\n- [ ] milk\n- [ ] bread"
	for _, c := range []struct {
		what string
		now  string
		do   func(w *simWorld, b *odd)
		want int // times the text typed here is in the Trash
	}{
		{"unseen", theirs, func(w *simWorld, b *odd) { w.deletedElsewhere(b) }, 1},
		{"and written elsewhere for long", theirs, func(w *simWorld, b *odd) {
			for i := range 100 {
				w.elsewhere(b, fmt.Sprintf("%s\nbought %d of them", theirs, i))
				w.turns(1)
			}
			w.deletedElsewhere(b)
		}, 1},
		{"made from it", "Shopping\n- [x] milk\n- bread\n> call Anna, or Ben", func(w *simWorld, b *odd) { w.deletedElsewhere(b) }, 0},
		{"made from it, then lost", keptTyped + "\n- [ ] bread", func(w *simWorld, b *odd) {
			w.turns(1)
			w.elsewhere(b, theirs)
			w.turns(1)
			w.deletedElsewhere(b)
			if !b.trash[keptTyped+"\n- [ ] bread"] {
				t.Error("the text with the line typed here is not in the Trash")
			}
		}, 0},
		{"in another note", theirs, func(w *simWorld, b *odd) {
			w.turns(1)
			b.write("2026-01-01-000001", "another note\ncall Anna")
			w.deletedElsewhere(b)
		}, 0},
		{"told of late", theirs, func(w *simWorld, b *odd) {
			w.turns(1)
			w.aside[keptNote+".md"] = []Version{{[]byte(keptTyped), w.now.Add(-time.Hour)}}
			w.turns(5)
			i := slices.IndexFunc(b.ids(), func(id string) bool { return b.read(id) == keptTyped })
			if i < 0 {
				t.Fatal("not a note")
			}
			id := b.ids()[i] // which the user deletes
			b.throw(id, keptTyped)
			b.remove(id)
			b.s.Deleted(id)
			w.turns(30)
			w.deletedElsewhere(b)
		}, 1},
		{"deleted here, an hour later", theirs, func(w *simWorld, b *odd) {
			w.turns(1)
			w.now = w.now.Add(time.Hour)
			b.remove(keptNote)
			b.s.Deleted(keptNote)
		}, 1},
		{"deleted here, a moment later", theirs, func(w *simWorld, b *odd) {
			w.turns(1)
			b.remove(keptNote)
			b.s.Deleted(keptNote)
		}, 1},
		{"deleted with the sync off", theirs, func(w *simWorld, b *odd) {
			w.turns(1)
			w.phoneDeletes(keptNote + ".md")
			b.carryAll()
			w.now = w.now.Add(24 * time.Hour)
			b.begin()
		}, 1},
		{"back, and deleted again", theirs, func(w *simWorld, b *odd) {
			w.deletedElsewhere(b)
			w.now = w.now.Add(time.Hour) // else it is taken for the one changed as it was deleted
			w.elsewhere(b, theirs+"\nback")
			w.turns(30)
			w.deletedElsewhere(b)
		}, 1},
		{"emptied elsewhere", "", func(w *simWorld, b *odd) {
			w.turns(30)
			if b.read(keptNote) != keptTyped {
				t.Error("the text is gone from the note")
			}
			w.deletedElsewhere(b)
		}, 1},
	} {
		t.Run(c.what, func(t *testing.T) {
			w, b := givesWay(t, c.now)
			c.do(w, b)
			w.turns(60)
			if n := b.times(keptTyped); n != c.want {
				w.dump()
				t.Errorf("%d times in the Trash, want %d: %q", n, c.want, b.thrown)
			}
			if b.read(keptNote) != "" || len(b.ids()) != 2 {
				t.Errorf("the notes are %v", b.all())
			}
			for name, v := range w.files {
				if !v.gone && strings.HasPrefix(name, keptNote) {
					t.Errorf("%s is in iCloud", name)
				}
			}
		})
	}
}

// The text goes to the Trash under a name that says whose it was, for Put
// Back to make a note of it.
func TestKeptNameInTrash(t *testing.T) {
	w, b := givesWay(t, "theirs")
	w.turns(1)
	w.deletedElsewhere(b)
	id, _, _ := strings.Cut(b.thrown[len(b.thrown)-1], " ")
	if !strings.HasPrefix(id, keptNote+"-") {
		t.Fatalf("%q", b.thrown)
	}
	b.write(id, keptTyped) // Put Back
	w.turns(60)
	if b.read(id) != keptTyped || string(w.files[id+".md"].data) != keptTyped {
		t.Errorf("not a note again: %v", b.all())
	}
}

// Wherever Gocast quits as the text gives way, or as the note goes, and again
// soon after, the text is in the Trash in the end, once.
func TestQuitAsKept(t *testing.T) {
	defer func(was func(*os.File) error) { flush = was }(flush)
	for _, deleted := range []bool{false, true} { // quits as the note goes
		for _, again := range []int{0, 1, 2, 3, 5} {
			quits := 0
			for n := 1; ; n++ {
				w, b := givesWay(t, "theirs")
				if deleted {
					b.s.run()
					w.phoneDeletes(keptNote + ".md")
					b.carryAll()
					b.s.run()
					w.now = w.now.Add(time.Minute)
				}
				flush = func(*os.File) error { b.step(); return nil }
				crashed := b.crash(n)
				if again > 0 {
					b.crash(again)
				}
				flush = func(*os.File) error { return nil }
				w.turns(3)
				if !deleted {
					w.deletedElsewhere(b)
				}
				w.turns(60)
				if b.times(keptTyped) != 1 || b.times("theirs") != 1 || len(b.ids()) != 2 {
					w.dump()
					t.Fatalf("deleted %v, quit at %d, then %d: in the Trash %q, notes %v", deleted, n, again, b.thrown, b.all())
				}
				if !crashed {
					break
				}
				quits++
			}
			if quits < 5 {
				t.Errorf("only %d steps", quits)
			}
		}
	}
}

// The note coming back as Gocast quits with the text half way to the Trash,
// the text goes there all the same: its file is no note that is never synced.
func TestQuitAndBack(t *testing.T) {
	for n, quits := 1, 0; ; n++ {
		w, b := givesWay(t, "theirs")
		b.s.run()
		w.phoneDeletes(keptNote + ".md")
		b.carryAll()
		b.s.run()
		w.now = w.now.Add(time.Minute)
		crashed := b.crash(n)
		w.elsewhere(b, "theirs, back")
		w.turns(60)
		for _, id := range b.ids() {
			if b.read(id) != string(w.files[id+".md"].data) {
				w.dump()
				t.Fatalf("quit at %d: %s is not in iCloud: %q", n, id, b.read(id))
			}
		}
		if b.times(keptTyped) > 1 {
			t.Fatalf("quit at %d: %q", n, b.thrown)
		}
		if !crashed {
			if quits < 3 {
				t.Errorf("only %d steps", quits)
			}
			break
		}
		quits++
	}
}

// A text in iCloud that has to wait is kept as it was read, though it is
// another by the end of the pass.
func TestReadThenGone(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	w.phone(keptNote+".md", "one")
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, "typed here")
	b.typeIn(keptNote) // both texts wait
	w.phone(keptNote+".md", "of the iPhone")
	b.carryAll()
	b.download()
	p := &pass{s: b.s, now: w.now}
	do(t, p.readLocal())
	do(t, p.readCloud())
	w.phoneDeletes(keptNote + ".md")
	delete(b.files, keptNote+".md")
	p.keepRead()
	if !b.hasKept("of the iPhone", false) {
		t.Error("not kept")
	}
}

// A text that can't be kept does not give way, nor go; the other notes do,
// and it does once there is room again.
func TestCannotKeep(t *testing.T) {
	defer func(was func(*os.File) error) { flush = was }(flush)
	for _, why := range []string{"disk full", "folder not writable"} {
		for _, deleted := range []bool{false, true} {
			w, b := givesWay(t, "theirs")
			if deleted {
				w.phoneDeletes(keptNote + ".md")
				b.carryAll()
			}
			w.phone("2026-01-01-000003.md", "a new one")
			b.carryAll()
			b.download()
			dir := filepath.Dir(b.s.keptPath(""))
			if why == "disk full" {
				flush = func(*os.File) error { return syscall.ENOSPC }
			} else {
				do(t, os.MkdirAll(dir, 0o500))
				do(t, os.Chmod(dir, 0o500))
				if f, err := os.CreateTemp(dir, "x"); err == nil {
					f.Close()
					t.Skip("root writes everywhere")
				}
			}
			var err error
			for range 30 {
				w.now = w.now.Add(time.Second)
				_, err = b.s.run()
			}
			if b.read(keptNote) != keptTyped || err == nil || b.read("2026-01-01-000003") != "a new one" {
				t.Errorf("%s, deleted %v: %v, %v", why, deleted, err, b.all())
			}
			flush = func(*os.File) error { return nil }
			do(t, os.Chmod(dir, 0o700))
			w.turns(60)
			if b.read(keptNote) == keptTyped {
				t.Errorf("%s, deleted %v: for good", why, deleted)
			}
		}
	}
}

// The Trash not taking a text, it is no note in the meantime, and goes there
// later.
func TestTrashFails(t *testing.T) {
	w, b := givesWay(t, "theirs")
	b.s.run()
	b.trashErr = errors.New("no Trash on this disk")
	w.phoneDeletes(keptNote + ".md")
	b.carryAll()
	b.remove(keptNote) // in Finder, meanwhile
	w.turns(30)
	if len(b.ids()) != 2 {
		t.Errorf("%v", b.all())
	}
	b.trashErr = nil
	w.turns(30)
	if b.times(keptTyped) != 1 {
		t.Errorf("in the Trash %q", b.thrown)
	}
}

// Of a note written elsewhere for hours a few texts are kept, those besides
// that have something the next has not, and always the one with what was typed
// here.
func TestKeptOfEach(t *testing.T) {
	w, b := givesWay(t, "theirs")
	for i := range 4 * keptOfEach { // written on
		w.elsewhere(b, "theirs"+strings.Repeat("\none more", i+1))
		b.s.run()
	}
	for i := range 10 {
		w.elsewhere(b, fmt.Sprintf("another %c", 'a'+i))
		b.s.run()
	}
	files, err := os.ReadDir(filepath.Dir(b.s.keptPath("")))
	do(t, err)
	if n := len(files); n < keptOfEach || n > keptOfEach+2 || len(b.s.st.Kept) != n {
		t.Errorf("%d files, %d known", n, len(b.s.st.Kept))
	}
	for i := range 9 {
		if !b.hasKept(fmt.Sprintf("another %c", 'a'+i), false) {
			t.Errorf("another %c is not kept", 'a'+i)
		}
	}
	if data, err := os.ReadFile(b.s.keptPath(b.s.st.Kept[0].Sum)); string(data) != keptTyped {
		t.Errorf("what was typed here is not kept: %q, %v", data, err)
	}
	for _, f := range files {
		if info, err := f.Info(); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%v, %v", info.Mode(), err)
		}
	}
	if info, err := os.Stat(filepath.Dir(b.s.keptPath(""))); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("%v, %v", info.Mode(), err)
	}
}

// A text is kept for 30 days and no longer, though the sync is off, or
// nothing else happens.
func TestPurge(t *testing.T) {
	for _, on := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			_, _, s, _ := running(t)
			path := s.keptPath("abc")
			do(t, os.MkdirAll(filepath.Dir(path), 0o700))
			do(t, os.WriteFile(path, []byte("x"), 0o600))
			do(t, os.Chtimes(path, time.Now(), time.Now()))
			s.SetOn(on)
			after(s, 29*24*time.Hour)
			if _, err := os.Stat(path); err != nil {
				t.Errorf("on %v: gone too early: %v", on, err)
			}
			after(s, 25*time.Hour)
			if _, err := os.Stat(path); err == nil {
				t.Errorf("on %v: still there", on)
			}
		})
	}
}

// replaced is Options.Replaced for the tests.
func replaced(name, title string, texts []Replaced) (id, text string) {
	for i, t := range texts {
		if i > 0 {
			text += "\n\n---\n\n"
		}
		text += t.Text
	}
	return name + "-replaced", text
}

// Of a note that gave way many times one text goes to the Trash beside it:
// the one with most, and what else was lost below it, the last first; what
// was kept each time stays.
func TestGathered(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	b.write(keptNote, "Shopping")
	w.settleDown()
	var parts []Replaced
	b.s.o.Replaced = func(name, title string, texts []Replaced) (string, string) {
		if name != keptNote || title != "Shopping" {
			t.Errorf("of %q, %q", name, title)
		}
		parts = texts
		return replaced(name, title, texts)
	}
	var wrote []time.Time
	for _, text := range []string{"Shopping\none", "Shopping\ntwo\n    - three", "Shopping\nfour"} {
		w.now = w.now.Add(time.Hour)
		b.write(keptNote, text)
		wrote = append(wrote, w.now)
		w.turns(30)
		w.elsewhere(b, "Shopping")
		w.turns(5)
	}
	before := len(b.s.st.Kept)
	b.remove(keptNote)
	b.s.Deleted(keptNote)
	w.turns(30)
	want := []Replaced{{wrote[1], "Shopping\ntwo\n    - three"}, {wrote[2], "four"}, {wrote[0], "one"}}
	if !slices.EqualFunc(parts, want, func(a, b Replaced) bool { return a.Text == b.Text && a.At.Sub(b.At).Abs() < time.Minute }) {
		t.Errorf("%q, want %q", parts, want)
	}
	if len(b.thrown) != 1 || len(b.s.st.Kept) != before {
		t.Errorf("in the Trash %q; %d texts kept, %d before", b.thrown, len(b.s.st.Kept), before)
	}
	w.turns(60)
	if len(b.thrown) != 1 {
		t.Errorf("again: %q", b.thrown)
	}
}

// A note that lost nothing has nothing beside it in the Trash.
func TestNothingGathered(t *testing.T) {
	w, b := givesWay(t, keptTyped+"\nmore")
	w.turns(5)
	w.deletedElsewhere(b)
	if len(b.thrown) != 1 {
		t.Errorf("%q", b.thrown)
	}
}
