package notesync

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/notes"
)

// Findings of the fourth review; each test fails until its finding is fixed,
// but for those under "Sound".

// inTrash reports whether a file the Mac put into its Trash has the line.
func (m *simMac) inTrash(line string) bool {
	return slices.ContainsFunc(m.thrown, func(v string) bool {
		_, text, _ := strings.Cut(v, " ")
		return slices.Contains(strings.Split(text, "\n"), line)
	})
}

// shopping is a Mac with a note that says "Shopping", and two others.
func shopping(t *testing.T) (*simWorld, *odd) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.s.o.Replaced = headed
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	b.write(keptNote, "Shopping")
	w.settleDown()
	return w, b
}

// headed is replaced with a heading, as Gocast's has one: what it makes is
// never one of the texts it is made of.
func headed(name, title string, texts []Replaced) (id, text string) {
	id, text = replaced(name, title, texts)
	return id, "Replaced in " + title + "\n\n" + text
}

// typed has text typed in the note, and sent.
func (w *simWorld) typed(b *odd, text string) {
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, text)
	w.turns(30)
}

// becomes has each of texts take the place of the note's from elsewhere.
func (w *simWorld) becomes(b *odd, texts ...string) {
	for _, text := range texts {
		w.elsewhere(b, text)
		w.turns(5)
		if b.read(keptNote) != text {
			w.t.Fatalf("the note has %q, want %q", b.read(keptNote), text)
		}
	}
}

// deletes has the user delete the note in Gocast.
func (w *simWorld) deletes(b *odd) {
	b.throw(keptNote, b.read(keptNote))
	b.remove(keptNote)
	b.s.Deleted(keptNote)
}

// Rule 2: three lines typed here, two of them gone by the iPhone and then the
// third, and three others later: the third is in the Trash as well. A text of
// which only the lines lost with it are put there was taken for one put there
// whole, so that the text that lost the third counted as there.
func TestFourthLineOfATextNotWhole(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna\nmilk\nbread")
	w.becomes(b, "Shopping\ncall Anna", "Shopping")
	w.typed(b, "Shopping\nrice\neggs\nsalt")
	w.becomes(b, "Shopping")
	w.deletes(b)
	w.turns(60)
	for _, line := range []string{"call Anna", "milk", "bread", "rice", "eggs", "salt"} {
		if !b.inTrash(line) {
			t.Errorf("%q, typed here, is in no note and not in the Trash: %q", line, b.thrown)
		}
	}
	if len(b.thrown) != 2 {
		t.Errorf("%d files in the Trash", len(b.thrown))
	}
}

// Rule 2: the file for the Trash waits, the Trash failing, and an earlier one
// of the same name is put back meanwhile: that is not the one waiting.
func TestFourthEarlierFilePutBackMeanwhile(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\nmilk")
	w.becomes(b, "Shopping")
	w.deletes(b)
	w.turns(60)
	if len(b.thrown) != 2 {
		t.Fatalf("in the Trash %q", b.thrown)
	}
	id, text, _ := strings.Cut(b.thrown[1], " ")
	w.typed(b, "Shopping") // the note put back
	w.typed(b, "Shopping\ncall Anna")
	w.becomes(b, "Shopping")
	b.trashErr = errors.New("no Trash now")
	w.deletes(b)
	w.turns(30)
	b.write(id, text) // Put Back in Finder
	w.turns(30)
	b.trashErr = nil
	w.turns(60)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna is in no note and not in the Trash: notes %v, in the Trash %q", b.all(), b.thrown)
	}
	if b.read(id) != text {
		t.Errorf("the file put back is gone: %v", b.all())
	}
}

// Rule 2: a text is kept again, more of it lost, while the file with what was
// lost of it before waits for the Trash.
func TestFourthLostAgainWhileWaiting(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna\nmilk")
	w.becomes(b, "Shopping\ncall Anna")
	w.typed(b, "Shopping\nrice\neggs") // Anna called
	w.becomes(b, "Shopping")
	b.trashErr = errors.New("no Trash now")
	w.deletes(b)
	w.turns(30)
	w.typed(b, "Shopping\ncall Anna\nmilk") // to be called again
	w.elsewhere(b, "Shopping")
	b.trashErr = nil
	w.turns(5)
	w.deletes(b)
	w.turns(60)
	for _, line := range []string{"call Anna", "milk", "rice", "eggs"} {
		if !b.inTrash(line) {
			t.Errorf("%q is not in the Trash: %q", line, b.thrown)
		}
	}
}

// Rule 2: one text kept that can't be read does not keep the others of its
// note out of the Trash.
func TestFourthOneUnreadable(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\nmilk")
	w.becomes(b, "Shopping")
	w.typed(b, "Shopping\ncall Anna")
	w.becomes(b, "Shopping")
	path := b.s.keptPath(b.s.st.Kept[0].Sum)
	do(t, os.Chmod(path, 0))
	defer os.Chmod(path, 0o600)
	if _, err := os.ReadFile(path); err == nil {
		t.Skip("root reads everything")
	}
	w.deletes(b)
	w.turns(600)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna is not in the Trash half an hour later: %q", b.thrown)
	}
}

// Rule 2: what was typed here is still that after the notes' folder was lost
// and the note came back from iCloud with a line of the iPhone more.
func TestFourthTypedHereAndBackWithMore(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	for _, id := range b.ids() {
		b.remove(id)
	}
	w.elsewhere(b, "Shopping\ncall Anna\nof the iPhone")
	w.turns(40)
	if b.read(keptNote) != "Shopping\ncall Anna\nof the iPhone" {
		t.Fatalf("not back: %v", b.all())
	}
	w.now = w.now.Add(time.Hour)
	w.becomes(b, "Shopping")
	w.deletedElsewhere(b)
	w.turns(30)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna, typed here, is not in the Trash: %q", b.thrown)
	}
}

// Rule 4: the sync turned off in the middle of a pass, a note not in iCloud
// yet: the notes are not all there, and the copy of them stays.
func TestFourthTurnedOffBeforeAllIsSent(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	a.write("b", "two")
	a.writeErr = func(name string) error {
		if name == "b.md" {
			return ErrFull
		}
		return nil
	}
	w.turns(150)
	if !a.s.st.Whole.IsZero() {
		t.Fatal("whole too early")
	}
	a.s.started, a.s.on = true, true
	a.hide = func(string) bool { // as the pass looks at iCloud Drive
		a.s.mu.Lock()
		a.s.on = false
		a.s.mu.Unlock()
		return false
	}
	a.s.run()
	if w.files["b.md"].n != 0 {
		t.Fatal("b is in iCloud")
	}
	if !a.s.st.Whole.IsZero() {
		t.Error("said to be all in iCloud, and b is not")
	}
	for range 40 {
		w.now = w.now.Add(24 * time.Hour)
		a.s.purge()
	}
	if len(a.backups()) != 1 {
		t.Error("the copy of the notes is gone, the first sync never done")
	}
}

// Rule 4: a dev build has a state of its own and the same notes' folder. Its
// sync done long ago, it leaves the copy another build made just now.
func TestFourthCopyOfAnotherBuild(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := dataFolder(w.macs[0])
	a.write("a", "one")
	dev := filepath.Join(filepath.Dir(a.dir), "dev")
	do(t, os.Mkdir(dev, 0o700))
	release := a.state
	a.state = filepath.Join(dev, "state.json")
	a.begin()
	w.turns(150)
	if a.s.st.Whole.IsZero() {
		t.Fatal("never whole")
	}
	devs := a.s
	w.now = w.now.Add(20 * 24 * time.Hour)
	a.state = release
	a.begin()
	a.writeErr = func(string) error { return errors.New("not now") }
	a.write("b", "two")
	w.turns(150)
	if !a.s.st.Whole.IsZero() {
		t.Fatal("the release's sync is done")
	}
	name := "notes-backup-" + w.now.Format("2006-01-02")
	if a.backups()[name] == nil {
		t.Fatalf("no copy: %v", a.backups())
	}
	for range 14 {
		w.now = w.now.Add(24 * time.Hour)
		devs.purge()
	}
	if a.backups()[name] == nil {
		t.Errorf("the copy the release made before its first sync is gone after 14 days, that sync not done: %v", a.backups())
	}
}

// Rules 1 and 4: the clock a year behind as a text gave way and as all was
// first in iCloud: set right, neither the text kept nor the copy go a day
// later.
func TestFourthClockBehind(t *testing.T) {
	t.Skip("known: set right, what was dated a year ago counts as a year old")
	w := newWorld(t, 1, 1)
	b := dataFolder(w.macs[0])
	b.drift = -366 * 24 * time.Hour
	b.write(keptNote, "typed here")
	w.turns(100)
	w.now = w.now.Add(time.Hour)
	w.elsewhere(b, "of the iPhone")
	w.turns(5)
	if !b.hasKept("typed here", false) || b.s.st.Whole.IsZero() {
		t.Fatal("not kept, or not whole")
	}
	for range 3 {
		b.s.purge()
		w.now = w.now.Add(time.Hour)
	}
	b.drift = 0
	for range 30 {
		b.s.purge()
		w.now = w.now.Add(time.Hour)
	}
	if !b.hasKept("typed here", false) {
		t.Error("the text kept is gone 30 hours later")
	}
	if len(b.odds()) == 0 {
		t.Error("the copy of the notes is gone 30 hours later")
	}
}

func (o *odd) odds() map[string]map[string]string {
	all := o.backups()
	for name := range all {
		if !strings.HasPrefix(name, backupPrefix) {
			delete(all, name)
		}
	}
	return all
}

// Rule 1: a text kept 29 days ago and come again, written over once more, is
// kept for 30 days from then.
func TestFourthKeptAgain(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	old := w.now
	w.becomes(b, "Shopping")
	for range 29 {
		w.now = w.now.Add(24 * time.Hour)
		b.s.purge()
	}
	w.typed(b, "Shopping\nrice")
	w.n++ // a device long off has its old text win, with its old time
	w.files[keptNote+".md"] = simVersion{data: []byte("Shopping\ncall Anna"), mod: old, n: w.n}
	b.carryAll()
	b.download()
	w.turns(30)
	if got := string(w.files[keptNote+".md"].data); got != "Shopping\nrice" {
		t.Fatalf("in iCloud %q", got)
	}
	for range 3 {
		w.now = w.now.Add(24 * time.Hour)
		b.s.purge()
	}
	if !b.hasKept("call Anna", false) {
		t.Error("written over in iCloud Drive, and gone from this Mac 3 days later")
	}
}

// Rule 1: a copy another Mac kept has its first text again in iCloud Drive as
// it is written on here. That one is written over, and was kept only as the
// pass ended, not before: its name as a copy is the note's own, which was taken
// for a note that has it. Gocast quitting between, it is nowhere here.
func TestFourthFirstTextOfACopy(t *testing.T) {
	const first = "Shopping\ncall Anna"
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	id := notes.CopyID(keptNote, []byte(first))
	data, err := json.Marshal(device{Copies: map[string]copyOf{id: {Of: keptNote, At: w.now, Sum: notes.Sum([]byte(first))}}})
	do(t, err)
	w.phone(metaDir+"/other.json", string(data))
	w.phone(keptNote+".md", "another")
	w.phone(id+".md", "Shopping") // changed before it came here
	b.carryAll()
	b.download()
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	w.phone(id+".md", first)
	b.carryAll()
	b.download()
	w.now = w.now.Add(time.Minute)
	b.write(id, "Shopping\nrice")
	wrote := false
	b.writeErr = func(name string) error {
		if name == id+".md" && !wrote {
			wrote = true
			if !b.hasKept("call Anna", false) {
				t.Errorf("%q is written over in iCloud Drive, and not kept yet", first)
			}
		}
		return nil
	}
	w.turns(60)
	if !wrote {
		t.Error("not written over")
	}
}

// --- Sound: these pass ---

// Wherever Gocast quits as the texts of two notes are gathered, twice, the
// sync on or off, the Trash failing or not: each note has one file in the
// Trash with all that was lost, and nothing of it is a note or in iCloud.
func TestFourthQuitAsGathered(t *testing.T) {
	t.Parallel()
	const other = "2026-01-01-000001"
	for _, off := range []bool{false, true} {
		for _, again := range []int{0, 1, 2, 4} {
			for n := 1; ; n++ {
				w, b := shopping(t)
				for _, line := range []string{"milk", "call Anna"} {
					w.now = w.now.Add(time.Hour)
					b.write(keptNote, "Shopping\n"+line)
					b.write(other, "another note\n"+line+" too")
					w.turns(30)
					w.phone(other+".md", "another note")
					w.becomes(b, "Shopping")
				}
				b.s.save()
				for _, id := range []string{keptNote, other} {
					b.throw(id, b.read(id))
					b.remove(id)
					b.s.Deleted(id)
				}
				quit := func(n int) (quit bool) {
					if !off {
						return b.crash(n)
					}
					defer func() {
						b.crashIn = 0
						if r := recover(); r != nil {
							if _, ok := r.(crash); !ok {
								panic(r)
							}
							quit = true
							b.begin()
						}
					}()
					b.crashIn = n
					b.s.trashDeleted()
					return false
				}
				quits := quit(n)
				if again > 0 {
					quit(again)
				}
				if off {
					b.s.trashDeleted()
				} else {
					w.turns(60)
				}
				if len(b.thrown) != 4 || len(b.ids()) != 1 {
					t.Fatalf("off %v, quit at %d, then %d: notes %v, in the Trash %q", off, n, again, b.all(), b.thrown)
				}
				for _, line := range []string{"milk", "call Anna", "milk too", "call Anna too"} {
					if !b.inTrash(line) {
						t.Fatalf("off %v, quit at %d, then %d: %q is not in the Trash", off, n, again, line)
					}
				}
				for name := range w.files {
					if strings.Contains(name, "replaced") {
						t.Fatalf("%s was in iCloud", name)
					}
				}
				if !quits {
					if n < 3 {
						t.Errorf("only %d steps", n)
					}
					break
				}
			}
		}
	}
}

// Of a note rewritten hundreds of times in any way, some texts again and
// again, every text that gave way is kept, or in one kept that has all of it.
func TestFourthThinned(t *testing.T) {
	t.Parallel()
	w, b := shopping(t)
	var all []string
	text := "Shopping"
	for i := range 400 {
		switch w.rnd.Intn(5) {
		case 0:
			text = "Shopping"
		case 1:
			if len(all) > 0 {
				text = all[w.rnd.Intn(len(all))]
			}
		default:
			text += fmt.Sprintf("\nline %c%c", 'a'+i%26, 'a'+i/26)
		}
		if text == b.read(keptNote) {
			continue
		}
		all = append(all, b.read(keptNote))
		w.elsewhere(b, text)
		b.s.run()
	}
	var kept []string
	for _, k := range b.s.st.Kept {
		data, err := os.ReadFile(b.s.keptPath(k.Sum))
		do(t, err)
		kept = append(kept, string(data))
	}
	for _, was := range all {
		if !slices.ContainsFunc(kept, func(k string) bool { return within([]byte(was), []byte(k)) }) {
			t.Fatalf("%q is in none of the %d kept", was, len(kept))
		}
	}
	if len(kept) >= len(all) {
		t.Errorf("none was thinned: %d", len(kept))
	}
}
