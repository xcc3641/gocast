package notesync

import (
	"cmp"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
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

// Rule 1: as TestOlderTextsFromBackup, the note written on since, a pause
// now and then: 200 texts later the sync does not know the older one,
// and takes it for one typed after the newer, which is nowhere then.
func TestSixthOlderFileOfManyTextsAgo(t *testing.T) {
	w, b := shopping(t)
	at := w.now
	w.now = w.now.Add(24 * time.Hour)
	text := "Shopping"
	for i := range seen + 5 {
		text += fmt.Sprintf("\nline %d.", i)
		b.write(keptNote, text)
		w.turns(12)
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
	t.Skip("only untidy: what the note has as Gocast deletes it is not known to the sync")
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

// TestFifthComesBack with more that happens to the one note: its user takes
// lines out here and types them again, its file loses its text, the state is
// lost, and what is brought back is a file from before the sync or of a text not
// sent yet. A line typed here that he did not take out himself is in a note or
// in the Trash in the end (rule 2), and the text an older file takes the place
// of is somewhere (rule 1). GOCAST_SYNC_SIXTH are the seeds.
func TestSixthTypedAgainAndBroughtBack(t *testing.T) {
	first, seeds := 0, 60
	if v := os.Getenv("GOCAST_SYNC_SIXTH"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := first; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w, b := shopping(t)
			r := rand.New(rand.NewSource(int64(seed)))
			typed := map[string]bool{} // here, and the user has not taken it out
			var out []string           // lines taken out, here or elsewhere
			type old struct {
				text string
				at   time.Time
			}
			olds := []old{{"Shop", w.now.Add(-24 * time.Hour)}} // before the sync
			var said []string
			n := 0
			line := func(what string) string { n++; return fmt.Sprintf("%s %d.", what, n) }
			take := func(all []string, most int, mine bool) []string {
				for range r.Intn(most) {
					if i := r.Intn(len(all)); i > 0 {
						out = append(out, all[i])
						if mine {
							delete(typed, all[i])
						}
						all = slices.Delete(all, i, i+1)
					}
				}
				return all
			}
			for range 6 + r.Intn(15) {
				w.now = w.now.Add(time.Minute)
				text, what := b.read(keptNote), ""
				all := []string{"Shopping"}
				if text != "" {
					all = strings.Split(text, "\n")
					info, err := os.Stat(b.path(keptNote))
					do(t, err)
					olds = append(olds, old{text, info.ModTime()})
				}
				switch c := r.Intn(14); {
				case c < 5:
					what = "typed"
					again := slices.Clone(out) // not one taken out just now: no pass sees that
					all = take(all, 3, true)
					for range r.Intn(3) {
						l := line("here")
						if len(again) > 0 && r.Intn(2) == 0 {
							l = again[r.Intn(len(again))]
						}
						if !slices.Contains(all, l) && !slices.Contains(strings.Split(text, "\n"), l) {
							all = append(all, l)
							typed[l] = true
						}
					}
					b.write(keptNote, strings.Join(all, "\n"))
					w.turns([]int{1, 2, 5, 30}[r.Intn(4)])
				case c < 8:
					what = "phone"
					w.turns(30) // no two changes at once: those are for the other runs
					all = take(strings.Split(cmp.Or(b.read(keptNote), "Shopping"), "\n"), 4, false)
					for range r.Intn(3) {
						all = append(all, line("phone"))
					}
					w.elsewhere(b, strings.Join(all, "\n"))
					w.turns(1 + r.Intn(20))
				case c < 9 && text != "":
					what = "emptied by the power"
					w.turns(30)
					do(t, os.WriteFile(b.path(keptNote), nil, 0o600))
					w.turns(30)
				case c < 10:
					what = "state lost"
					b.trashErr = nil
					w.settleDown()
					do(t, os.Remove(b.state))
					b.begin()
					b.s.o.Replaced = headed
					w.settleDown()
					clear(typed) // nothing goes to the Trash of before: a known limit
				case c < 12 && text != "":
					what = "older file"
					if r.Intn(2) == 0 {
						w.turns(30)
					}
					text = b.read(keptNote)
					o := olds[r.Intn(len(olds))]
					b.broughtBack(keptNote, o.text, o.at)
					w.turns(60)
					if !w.texts()[text] {
						t.Errorf("%q, whose place %q took, is nowhere", text, o.text)
					}
					for _, l := range strings.Split(text, "\n") {
						if !slices.Contains(strings.Split(o.text, "\n"), l) {
							delete(typed, l) // the user's doing: rule 1 alone
						}
					}
				case c < 13 && text != "":
					what = "deleted"
					b.trashErr = nil
					if r.Intn(2) == 0 {
						b.trashErr = errors.New("no Trash for now")
					}
					w.deletes(b)
					w.turns(30)
				default:
					what = "a day"
					b.trashErr = nil
					w.now = w.now.Add(24 * time.Hour)
					b.s.purge()
					w.turns(5)
				}
				said = append(said, fmt.Sprintf("%s: %q", what, b.all()))
			}
			b.trashErr = nil
			w.settleDown()
			w.now = w.now.Add(time.Minute)
			w.phoneDeletes(keptNote + ".md")
			w.turns(60)
			if b.read(keptNote) != "" { // what this Mac said before its state was lost keeps it
				w.deletes(b)
			}
			w.turns(80)
			for l := range typed {
				if !b.inTrash(l) && !slices.ContainsFunc(b.ids(), func(id string) bool { return slices.Contains(strings.Split(b.read(id), "\n"), l) }) {
					t.Errorf("%q, typed here, is in no note and not in the Trash; kept: %v", l, b.hasKept(l, false))
				}
			}
			if t.Failed() {
				t.Logf("the note:\n%s\nin the Trash:\n%q\nnotes: %q", strings.Join(said, "\n"), b.thrown, b.all())
			}
		})
	}
}
