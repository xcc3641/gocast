package notesync

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"gocast/internal/notes"
)

// The eighth review: a text from elsewhere (theirText), in the note here by
// whichever way, and then a file the sync never saw, dated now, put in its place
// here: the text from elsewhere is somewhere. Each test fails until its finding
// is fixed, but for those under "Sound".

const theirText = "Shopping\nof the iPhone"

// outside puts a file the sync never saw in the place of the note id, which has
// theirText, and wants that to be somewhere.
func (w *simWorld) outside(b *odd, id string) {
	w.t.Helper()
	if got := b.read(id); got != theirText {
		w.t.Fatalf("%s has %q; notes %v", id, got, b.all())
	}
	w.now = w.now.Add(time.Minute)
	b.broughtBack(id, "from outside", w.now)
	w.turns(60)
	w.isSomewhere(b)
}

func (w *simWorld) isSomewhere(b *odd) {
	w.t.Helper()
	if !w.texts()[theirText] {
		w.t.Errorf("the text of the iPhone is nowhere: notes %v", b.all())
	}
}

// month lets the texts kept go: what is in a note is still there.
func (w *simWorld) month(b *odd) {
	for range 34 {
		w.now = w.now.Add(24 * time.Hour)
		b.s.purge()
		w.turns(2)
	}
	if b.hasKept("of the iPhone", false) {
		w.t.Fatal("still kept")
	}
}

// oldState has the state be as an earlier Gocast wrote it.
func (b *odd) oldState() {
	t := b.w.t.(*testing.T)
	data, err := os.ReadFile(b.state)
	do(t, err)
	var lines []string
	for part := range strings.SplitSeq(string(data), ",") {
		if !strings.Contains(part, `"theirs"`) && !strings.Contains(part, `"whose"`) {
			lines = append(lines, part)
		} else if strings.Contains(part, "{") || strings.Contains(part, "}") {
			t.Fatalf("%q can't be taken out", part)
		}
	}
	do(t, os.WriteFile(b.state, []byte(strings.Join(lines, ",")), 0o600))
	b.begin()
	if b.s.fresh {
		t.Fatal("no state any more")
	}
}

// Gocast updated: the notes that came from elsewhere before are not known to.
func TestEighthStateOfAnEarlierGocast(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, theirText)
	w.turns(30)
	b.oldState()
	w.turns(10)
	w.outside(b, keptNote)
}

// The state lost: both sides have the text as the sync begins anew. The copy
// made before the first pass (notes-backup-) has it for some 30 days.
func TestEighthStateLost(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, theirText)
	w.turns(30)
	do(t, os.Remove(b.state))
	b.begin()
	w.settleDown()
	w.month(b)
	w.outside(b, keptNote)
}

// Gocast quits at any step of the pass that brings the text here. As the test's
// quitting ends the pass in order (keepRead), what that kept is let go first.
func TestEighthQuitAsItComes(t *testing.T) {
	for n := 1; ; n++ {
		w, b := shopping(t)
		w.elsewhere(b, theirText)
		if !b.crash(n) {
			break
		}
		w.turns(30)
		w.month(b)
		w.outside(b, keptNote)
		if t.Failed() {
			t.Fatalf("quit at step %d", n)
		}
	}
}

// The text from elsewhere is the older of two, kept as another note.
func TestEighthTheOtherCopy(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, theirText)
	w.now = w.now.Add(time.Second)
	b.write(keptNote, "Shopping\ncall Anna")
	w.turns(60)
	w.month(b)
	w.outside(b, notes.CopyID(keptNote, []byte(theirText)))
}

// The same, from what iCloud put aside, or a file it named after the note.
func TestEighthPutAside(t *testing.T) {
	for _, older := range []bool{false, true} {
		t.Run(fmt.Sprintf("older %v", older), func(t *testing.T) {
			w, b := shopping(t)
			w.typed(b, "Shopping\ncall Anna")
			at, id := w.now, keptNote
			if older {
				at, id = at.Add(-2*time.Hour), notes.CopyID(keptNote, []byte(theirText))
			}
			w.aside[keptNote+".md"] = []Version{{[]byte(theirText), at}}
			w.turns(60)
			w.month(b)
			w.outside(b, id)
		})
	}
}

// Moved to the Trash here, no Mac saying who deleted it, and put back.
func TestEighthPutBackOnceSaid(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, theirText)
	w.turns(30)
	sum := notes.Sum([]byte("another"))
	w.phoneDeletes(keptNote + ".md")
	w.turns(60)
	if b.read(keptNote) != "" {
		t.Fatal("still here")
	}
	w.phone(metaDir+"/other.json", string(says(t, map[string]deletion{keptNote: {At: w.now, Sum: sum}})))
	b.carryAll()
	b.download()
	w.turns(60)
	clear(b.trash) // emptied
	w.month(b)
	w.outside(b, keptNote)
}

// The file from outside is put there with the sync off, and the note then
// deleted in Gocast: the Trash has the file from outside, and iCloud's text goes.
func TestEighthDeletedInGocastAfter(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, theirText)
	w.turns(30)
	w.now = w.now.Add(time.Hour)
	b.broughtBack(keptNote, "from outside", w.now)
	w.deletes(b)
	w.turns(60)
	w.isSomewhere(b)
}

// Gocast quits at any step as the text from elsewhere becomes another note, or
// comes back from the Trash.
func TestEighthQuitAsItIsPutHere(t *testing.T) {
	t.Parallel()
	for _, how := range []string{"copy", "put back"} {
		for n := 1; ; n++ {
			w, b := shopping(t)
			w.elsewhere(b, theirText)
			id := keptNote
			if how == "copy" {
				w.now = w.now.Add(time.Second)
				b.write(keptNote, "Shopping\ncall Anna")
				id = notes.CopyID(keptNote, []byte(theirText))
			} else {
				w.turns(30)
				w.phoneDeletes(keptNote + ".md")
				w.turns(60)
				w.phone(metaDir+"/other.json", string(says(t, map[string]deletion{keptNote: {At: w.now, Sum: notes.Sum([]byte("another"))}})))
				b.carryAll()
				b.download()
				clear(b.trash)
			}
			if !b.crash(n) {
				break
			}
			w.turns(60)
			clear(b.trash)
			w.month(b)
			w.outside(b, id)
			if t.Failed() {
				t.Fatalf("%s: quit at step %d", how, n)
			}
		}
	}
}

// --- Sound ---

// A month later, the text come twice, what iCloud has not known to be sent,
// started again, a write failed.
func TestEighthTheirsLasts(t *testing.T) {
	for _, how := range []string{"a month", "twice", "twice, a month between", "offline", "started again", "failed", "typed over and back"} {
		t.Run(how, func(t *testing.T) {
			w, b := shopping(t)
			w.elsewhere(b, theirText)
			w.turns(30)
			switch how {
			case "a month":
				w.month(b)
			case "twice, a month between", "twice":
				w.typed(b, "Shopping\ncall Anna")
				if how != "twice" {
					w.month(b)
				}
				w.elsewhere(b, theirText)
				w.turns(30)
			case "offline":
				b.online = false
			case "started again":
				b.begin()
				w.turns(5)
				b.begin()
			case "failed":
				no := errors.New("no")
				b.writeErr = func(string) error { return no }
				w.now = w.now.Add(time.Minute)
				b.write(keptNote, "typed and not sent")
				w.turns(20)
				b.write(keptNote, theirText)
				b.begin()
				b.writeErr = nil
				w.month(b)
			case "typed over and back":
				w.typed(b, "Shopping\ncall Anna")
				w.month(b)
				w.typed(b, theirText) // typed here now: known as theirs all the same
			}
			w.outside(b, keptNote)
			if how == "offline" {
				b.online = true
				w.turns(60)
				w.isSomewhere(b)
			}
		})
	}
}

// Two names for one text the first time, iCloud's from elsewhere.
func TestEighthFirstMerge(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000009", theirText)
	w.phone(keptNote+".md", theirText)
	b.carryAll()
	b.download()
	w.turns(200)
	if !slices.Contains(b.ids(), keptNote) || len(b.ids()) != 2 {
		t.Fatalf("not merged: %v", b.all())
	}
	w.month(b)
	w.outside(b, keptNote)
}

// "… 2.md" merged into the note.
func TestEighthStray(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write(keptNote, "Shopping")
	w.turns(20)
	w.now = w.now.Add(time.Second)
	w.phone(keptNote+" 2.md", theirText)
	b.carryAll()
	b.download()
	w.turns(60)
	w.month(b)
	w.outside(b, keptNote)
}
