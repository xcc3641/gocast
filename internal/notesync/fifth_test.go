package notesync

import (
	"encoding/json"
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

// Findings of the fifth review, of the change the fourth one led to; each test
// fails until its finding is fixed.

// Rule 2: the notes' folder was lost, and the note came back without a line it
// had from the iPhone. That line typed here since is one typed here.
func TestFifthTypedAfterItCameBackWithout(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.s.o.Replaced = headed
	w.phone(keptNote+".md", "Shopping\ncall Anna")
	w.phone("2026-01-01-000001.md", "another note")
	b.carryAll()
	b.download()
	w.settleDown()
	for _, id := range b.ids() {
		b.remove(id)
	}
	w.elsewhere(b, "Shopping")
	w.turns(40)
	if b.read(keptNote) != "Shopping" {
		t.Fatalf("not back: %v", b.all())
	}
	w.typed(b, "Shopping\ncall Anna")
	w.becomes(b, "Shopping")
	w.deletedElsewhere(b)
	w.turns(30)
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna, typed here, is not in the Trash: %q; kept: %v", b.thrown, b.hasKept("call Anna", false))
	}
}

// Rule 2: as TestFourthTypedHereAndBackWithMore, the note only just sent: what
// was typed here is known by Sent alone, Seen being empty.
func TestFifthJustSentAndBackWithMore(t *testing.T) {
	w, b := shopping(t)
	const id = "2026-01-01-000009"
	b.write(id, "Shopping\ncall Anna")
	w.turns(2)
	if r := b.s.st.Notes[id]; r == nil || r.Sent == "" || len(r.Seen) > 0 {
		t.Fatalf("the record is %+v", r)
	}
	b.remove(id) // in Finder
	w.phone(id+".md", "Shopping\ncall Anna\nof the iPhone")
	b.carryAll()
	b.download()
	w.turns(40)
	if b.read(id) != "Shopping\ncall Anna\nof the iPhone" {
		t.Fatalf("not back: %v", b.all())
	}
	w.now = w.now.Add(time.Hour)
	w.phone(id+".md", "Shopping")
	b.carryAll()
	b.download()
	w.turns(10)
	w.phoneDeletes(id + ".md")
	w.turns(60)
	if b.read(id) != "" {
		t.Fatal("not deleted here")
	}
	if !b.inTrash("call Anna") {
		t.Errorf("call Anna, typed here, is not in the Trash: %q; kept: %v", b.thrown, b.hasKept("call Anna", false))
	}
}

// Rule 1: as TestFourthFirstTextOfACopy, where the sync keeps the newer text of
// a note whose file here is an older one, brought back. The copy's first text,
// typed here again, is written over in iCloud Drive and kept nowhere.
func TestFifthFirstTextOfACopyAndAnOlderFile(t *testing.T) {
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
	old := w.now
	w.now = w.now.Add(time.Hour)
	b.write(id, first) // typed here
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.write(id, "Shopping") // the file of a backup, with its time
	do(t, os.Chtimes(b.path(id), old, old))
	w.turns(60)
	if got := string(w.files[id+".md"].data); got != "Shopping" {
		t.Fatalf("in iCloud %q", got)
	}
	found := b.hasKept("call Anna", false) || b.inTrash("call Anna")
	for _, text := range b.all() {
		found = found || text == first
	}
	if !found {
		t.Errorf("%q, typed here, is nowhere: notes %v, in the Trash %q", first, b.all(), b.thrown)
	}
}

// Rule 2: as TestFourthLostAgainWhileWaiting, the text forgotten in between, as
// the note had so many others (thin): kept anew, it is still said to be in what
// waits for the Trash.
func TestFifthLostAgainOnceForgotten(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna\nmilk")
	w.becomes(b, "Shopping\ncall Anna")
	w.typed(b, "Shopping\nrice\neggs")
	w.becomes(b, "Shopping")
	b.trashErr = errors.New("no Trash now")
	w.deletes(b)
	w.turns(30)
	text := "Shopping\ncall Anna\nmilk"
	w.typed(b, text) // the note is back, and written on elsewhere for hours
	for i := range keptOfEach + 20 {
		text += fmt.Sprintf("\nline %c%c", 'a'+i%26, 'a'+i/26)
		w.becomes(b, text)
	}
	if b.s.isKept(keptNote, notes.Sum([]byte("Shopping\ncall Anna\nmilk"))) {
		t.Fatal("not forgotten")
	}
	w.typed(b, "Shopping\ncall Anna\nmilk")
	w.elsewhere(b, "Shopping")
	b.trashErr = nil
	w.turns(5)
	w.deletes(b)
	w.turns(60)
	for _, line := range []string{"call Anna", "milk", "rice", "eggs"} {
		if !b.inTrash(line) {
			t.Errorf("%q is not in the Trash: %q; kept: %v", line, b.thrown, b.hasKept(line, false))
		}
	}
}

// One note, written here and on the iPhone, whose folder goes and comes back
// with another text of it, whose file is an older one brought back, and which
// is deleted while the Trash fails, days between: a line typed here, new or one
// taken out elsewhere before, is in a note or in the Trash once the note is
// deleted for good. GOCAST_SYNC_FIFTH are the seeds.
func TestFifthComesBack(t *testing.T) {
	first, seeds := 0, 200
	if v := os.Getenv("GOCAST_SYNC_FIFTH"); v != "" {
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
			var out []string           // lines taken out elsewhere
			type old struct {
				text string
				at   time.Time
			}
			var olds []old
			var said []string
			n := 0
			line := func(what string) string { n++; return fmt.Sprintf("%s %d.", what, n) }
			lines := func() []string {
				if text := b.read(keptNote); text != "" {
					return strings.Split(text, "\n")
				}
				return []string{"Shopping"}
			}
			phone := func(all []string) string {
				for range r.Intn(4) {
					if i := r.Intn(len(all)); i > 0 {
						out = append(out, all[i])
						all = slices.Delete(all, i, i+1)
					}
				}
				for range r.Intn(3) {
					all = append(all, line("phone"))
				}
				return strings.Join(all, "\n")
			}
			for range 5 + r.Intn(15) {
				if text := b.read(keptNote); text != "" {
					info, err := os.Stat(b.path(keptNote))
					do(t, err)
					olds = append(olds, old{text, info.ModTime()})
				}
				w.now = w.now.Add(time.Minute)
				all, what := lines(), ""
				switch c := r.Intn(12); {
				case c < 4:
					what = "typed"
					for range 1 + r.Intn(3) {
						l := line("here")
						if len(out) > 0 && r.Intn(3) == 0 {
							l = out[r.Intn(len(out))]
						}
						if !slices.Contains(all, l) {
							all = append(all, l)
							typed[l] = true
						}
					}
					b.write(keptNote, strings.Join(all, "\n"))
					w.turns([]int{1, 2, 5, 30}[r.Intn(4)])
				case c < 7:
					what = "phone"
					w.elsewhere(b, phone(all))
					w.turns(1 + r.Intn(20))
				case c < 9:
					what = "folder lost"
					b.trashErr = nil
					w.settleDown()
					was := lines()
					for _, id := range b.ids() {
						b.remove(id)
					}
					w.elsewhere(b, phone(slices.Clone(was)))
					w.turns(60)
					for _, l := range was { // the text here went before the sync saw another
						if !slices.Contains(lines(), l) {
							delete(typed, l)
						}
					}
				case c < 10 && len(olds) > 0 && b.read(keptNote) != "":
					what = "older file"
					w.turns(30)
					o := olds[r.Intn(len(olds))]
					b.write(keptNote, o.text)
					do(t, os.Chtimes(b.path(keptNote), o.at, o.at))
					w.turns(60)
				case c < 11 && b.read(keptNote) != "":
					what = "deleted"
					b.trashErr = nil
					if r.Intn(2) == 0 {
						b.trashErr = errors.New("no Trash for now")
					}
					w.deletes(b)
					w.turns(30)
					olds = nil // the sync forgets the texts of a note deleted
				default:
					what = "days"
					b.trashErr = nil
					for range 1 + r.Intn(3) {
						w.now = w.now.Add(24 * time.Hour)
						b.s.purge()
					}
					w.turns(5)
				}
				said = append(said, fmt.Sprintf("%s: %q", what, b.all()))
			}
			b.trashErr = nil
			w.settleDown()
			if b.read(keptNote) != "" {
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
