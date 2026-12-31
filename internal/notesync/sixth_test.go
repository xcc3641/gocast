package notesync

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"gocast/internal/notes"
)

// Findings of the sixth review; each test fails until its finding is fixed.

// broughtBack has the note's file here be the older text, with its time then,
// as Finder and Time Machine bring it back.
func (b *odd) broughtBack(id, text string, at time.Time) {
	_, err := notes.Write(b.dir, id, text, at)
	do(b.w.t.(*testing.T), err)
}

// Rule 1: as TestOlderTextsFromBackup, the note written on for some twenty
// minutes since: that many texts later the sync does not know the older one,
// and takes it for one typed after the newer, which is nowhere then.
func TestSixthOlderFileOfManyTextsAgo(t *testing.T) {
	w, b := shopping(t)
	at := w.now
	w.now = w.now.Add(24 * time.Hour)
	text := "Shopping"
	for i := range seen + 5 {
		text += fmt.Sprintf("\nline %d.", i)
		w.now = w.now.Add(6 * time.Second)
		b.write(keptNote, text)
		w.turns(2)
	}
	w.turns(60)
	if got := string(w.files[keptNote+".md"].data); got != text {
		t.Fatal("not sent")
	}
	b.broughtBack(keptNote, "Shopping", at)
	w.turns(60)
	if !w.texts()[text] {
		t.Errorf("the newer text is nowhere: notes %v, in iCloud %q", b.all(), w.files[keptNote+".md"].data)
	}
}

// Rule 1: the same with a file from before the sync ever saw the note.
func TestSixthOlderFileFromBeforeTheSync(t *testing.T) {
	w, b := shopping(t)
	at := w.now.Add(-24 * time.Hour)
	w.typed(b, "Shopping\ncall Anna")
	b.broughtBack(keptNote, "Shop", at)
	w.turns(60)
	if !w.texts()["Shopping\ncall Anna"] {
		t.Errorf("the newer text is nowhere: notes %v, in iCloud %q", b.all(), w.files[keptNote+".md"].data)
	}
}

// Rule 1: the same, the older text being the last one iCloud has, and the newer
// one not sent yet (no network): the file here is no change then, and the newer
// text in iCloud Drive is written over.
func TestSixthOlderFileBeforeItIsSent(t *testing.T) {
	w, b := shopping(t)
	info, err := os.Stat(b.path(keptNote))
	do(t, err)
	b.online = false
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, "Shopping\ncall Anna")
	w.turns(60)
	if r := b.s.st.Notes[keptNote]; r.Sent == "" || r.Base == r.Sent {
		t.Fatalf("the record is %+v", r)
	}
	b.broughtBack(keptNote, "Shopping", info.ModTime())
	w.turns(60)
	b.online = true
	w.turns(60)
	if !w.texts()["Shopping\ncall Anna"] {
		t.Errorf("the newer text is nowhere: notes %v, in iCloud %q", b.all(), w.files[keptNote+".md"].data)
	}
}

// Rule 2: as TestFifthTypedAfterItCameBackWithout, the line from the iPhone
// taken out here and typed here again later, the folder never lost.
func TestSixthTakenOutHereAndTypedAgain(t *testing.T) {
	w, b := shopping(t)
	w.elsewhere(b, "Shopping\nmilk")
	w.turns(30)
	w.typed(b, "Shopping")       // bought
	w.typed(b, "Shopping\nmilk") // next week
	w.becomes(b, "Shopping")
	w.deletedElsewhere(b)
	w.turns(30)
	if !b.inTrash("milk") {
		t.Errorf("milk, typed here, is not in the Trash: %q; kept: %v", b.thrown, b.hasKept("milk", false))
	}
}

// Rule 2: as TestThirdTypedHereAndBackFromICloud, the file not gone but empty,
// the power having gone as it was written.
func TestSixthEmptyAndBackFromICloud(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	do(t, os.WriteFile(b.path(keptNote), nil, 0o600))
	w.turns(30)
	if b.read(keptNote) != "Shopping\ncall Anna" {
		t.Fatalf("not back: %v", b.all())
	}
	w.becomes(b, "Shopping")
	w.deletedElsewhere(b)
	w.turns(30)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna, typed here, is not in the Trash: %q; kept: %v", b.thrown, b.hasKept("call Anna", false))
	}
}

// Rule 2: as TestFifthJustSentAndBackWithMore, what was typed here known by Base
// alone: both sides had the text when the sync began anew, its state lost.
func TestSixthStateLostAndBackWithMore(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	do(t, os.Remove(b.state))
	b.begin()
	b.s.o.Replaced = headed
	w.settleDown()
	if r := b.s.st.Notes[keptNote]; r == nil || r.Base == "" || len(r.Seen) > 0 || r.Sent != "" {
		t.Fatalf("the record is %+v", r)
	}
	b.remove(keptNote) // in Finder
	w.elsewhere(b, "Shopping\ncall Anna\nof the iPhone")
	w.turns(40)
	if !strings.HasSuffix(b.read(keptNote), "of the iPhone") {
		t.Fatalf("not back: %v", b.all())
	}
	w.becomes(b, "Shopping")
	w.deletedElsewhere(b)
	w.turns(30)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna, typed here, is not in the Trash: %q; kept: %v", b.thrown, b.hasKept("call Anna", false))
	}
}

// aside is an odd whose texts put aside are not downloaded yet.
type aside struct {
	*odd
	late bool
}

func (a *aside) Conflicts(name string) ([]Version, error) {
	if all, err := a.odd.Conflicts(name); err != nil || len(all) == 0 || !a.late {
		return all, err
	}
	return nil, ErrNotHere
}

// Not by the letter of the rules, as no Mac read it: a text of the iPhone that
// iCloud put aside, and that is still to be downloaded, goes with the file as
// the note is deleted here. It is the sync that removes it, knowing it is there.
func TestSixthPutAsideAndNotHereYet(t *testing.T) {
	w, b := shopping(t)
	a := &aside{b, true}
	b.s.cloud = a
	w.typed(b, "Shopping\ncall Anna")
	name := keptNote + ".md"
	w.aside[name] = append(w.aside[name], Version{[]byte("Shopping\nof the iPhone"), w.now})
	w.turns(3)
	w.deletes(b)
	w.turns(10)
	gone := w.files[name].gone
	a.late = false
	w.turns(60)
	if gone && !w.texts()["Shopping\nof the iPhone"] {
		t.Errorf("the file is removed though iCloud has another text of it, which no one read: notes %v", b.all())
	}
}

// Only untidy: a line lost and typed here once more is in the note as it is
// deleted in Gocast: nothing is lost, and there is a second file all the same.
func TestSixthNothingLostInTheEnd(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	w.becomes(b, "Shopping")
	w.typed(b, "Shopping\ncall Anna\nmilk")
	w.deletes(b)
	w.turns(60)
	if len(b.thrown) != 1 {
		t.Errorf("in the Trash %q", b.thrown)
	}
}
