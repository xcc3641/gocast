package notesync

import (
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Findings of the seventh review; each test fails until its finding is fixed.

// Rule 1: as TestSixthOlderFileOfManyTextsAgo, the note written on elsewhere
// since it was last written here, Gocast running all the while. The older file
// is dated after the last text sent from here (sentAt), though long before the
// one in iCloud Drive that it is sent over, which is nowhere then.
func TestSeventhOlderFileOfANoteWrittenElsewhere(t *testing.T) {
	for _, again := range []bool{false, true} {
		t.Run(fmt.Sprintf("started again %v", again), func(t *testing.T) {
			w, b := shopping(t)
			w.typed(b, "Shopping\ncall Anna") // here, once
			w.elsewhere(b, "Shopping\ncall Anna\nfirst of the iPhone")
			w.turns(5)
			old := b.read(keptNote)
			info, err := os.Stat(b.path(keptNote))
			do(t, err)
			text := old
			for i := range seen + 5 {
				text += fmt.Sprintf("\nline %d.", i)
				w.elsewhere(b, text)
				w.turns(3)
			}
			w.turns(30)
			if b.read(keptNote) != text {
				t.Fatal("not here")
			}
			if again {
				b.begin()
			}
			b.broughtBack(keptNote, old, info.ModTime())
			w.turns(60)
			if !w.texts()[text] {
				t.Errorf("the newer text is nowhere: %d notes, in iCloud %q", len(b.ids()), short(w.files[keptNote+".md"].data))
			}
		})
	}
}

// Rule 1: the same with a file the sync never saw (another Mac's backup).
func TestSeventhOlderFileNeverSeenHere(t *testing.T) {
	w, b := shopping(t)
	w.typed(b, "Shopping\ncall Anna")
	w.now = w.now.Add(time.Hour)
	at := w.now
	w.now = w.now.Add(time.Hour)
	w.elsewhere(b, "Shopping\nof the iPhone")
	w.turns(30)
	b.broughtBack(keptNote, "Shopping\nof the other Mac", at)
	w.turns(60)
	if !w.texts()["Shopping\nof the iPhone"] {
		t.Errorf("the newer text is nowhere: notes %v", b.all())
	}
}

// Rule 1: a file the sync never saw, dated now, put there while Gocast runs
// (cp, git checkout, an editor with an old buffer), over a text from
// elsewhere, which may have been seen by no one here. Over one typed here it
// is as without the sync: whoever put it there did it.
func TestSeventhUnknownFileDatedNow(t *testing.T) {
	for _, how := range []string{"put there", "started again first", "gone and back"} {
		t.Run(how, func(t *testing.T) {
			w, b := shopping(t)
			text := "Shopping\ncall Anna"
			w.elsewhere(b, text)
			w.turns(30)
			w.now = w.now.Add(time.Hour)
			switch how {
			case "started again first":
				b.begin()
				w.turns(10)
			case "gone and back":
				b.broughtBack(keptNote, "Shop\nand more", w.now)
				w.turns(1)
			}
			b.broughtBack(keptNote, "Shop", w.now)
			w.turns(60)
			if !w.texts()[text] {
				t.Errorf("%q is nowhere: notes %v", text, b.all())
			}
		})
	}
}

// As TestSixthPutAsideAndNotHereYet, for a file iCloud named after a note: it
// is removed once it is merged, whatever iCloud put aside of it.
func TestSeventhStrayWithATextPutAside(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	a := &aside{b, true}
	b.s.cloud = a
	b.write(keptNote, "Shopping")
	w.turns(20) // in iCloud Drive
	stray := keptNote + " 2.md"
	w.phone(stray, "Shopping\ncall Anna")
	w.aside[stray] = append(w.aside[stray], Version{[]byte("Shopping\nof the iPhone"), w.now})
	b.carryAll()
	b.download()
	w.turns(20)
	gone := w.files[stray].gone
	a.late = false
	w.turns(60)
	t.Logf("removed %v, notes %v", gone, b.all())
	if gone && !w.texts()["Shopping\nof the iPhone"] {
		t.Errorf("the file is removed though iCloud has another text of it, which no one read")
	}
}

// How many texts an hour of ordinary writing keeps (question 4): none.
func TestSeventhAnHourOfWriting(t *testing.T) {
	for _, how := range []string{"on and on", "words taken back", "a task ticked and not", "clock 5 min behind the other's", "and the iPhone every 10 min", "started again every 10 min"} {
		t.Run(how, func(t *testing.T) {
			w, b := shopping(t)
			if strings.HasPrefix(how, "clock") {
				w.now = w.now.Add(5 * time.Minute)
				w.elsewhere(b, "Shopping\nfrom a Mac ahead")
				w.turns(10)
				w.now = w.now.Add(-5 * time.Minute)
			}
			before := len(b.s.st.Kept)
			texts := 0
			for i := range 720 {
				text := b.read(keptNote)
				switch {
				case how == "words taken back" && i%4 == 3:
					text = text[:strings.LastIndex(text, " ")]
				case how == "a task ticked and not" && i%2 == 1:
					if on := strings.Replace(text, "[ ]", "[x]", 1); on != text {
						text = on
					} else {
						text = strings.Replace(text, "[x]", "[ ]", 1)
					}
				case how == "a task ticked and not" && i == 0:
					text += "\n- [ ] milk"
				case i%10 == 9:
					text += fmt.Sprintf("\nword%d", i)
				default:
					text += fmt.Sprintf(" word%d", i)
				}
				b.write(keptNote, text)
				texts++
				w.turns(5)
				if strings.HasSuffix(how, "every 10 min") && i%120 == 119 {
					if strings.HasPrefix(how, "started") {
						b.begin()
					} else {
						w.turns(20)
						w.elsewhere(b, b.read(keptNote)+"\nof the iPhone")
						w.turns(20)
					}
				}
			}
			size := 0
			for _, k := range b.s.st.Kept {
				if info, err := os.Stat(b.s.keptPath(k.Sum)); err == nil {
					size += int(info.Size())
				}
			}
			t.Logf("%s: %d texts written, %d kept, %d bytes", how, texts, len(b.s.st.Kept)-before, size)
		})
	}
}

// The note written here and on an iPhone whose clock is minutes off, Gocast
// started again and quitting at any step, and now and then an older file put in
// its place that the sync never saw, or did: the text it takes the place of is
// somewhere. GOCAST_SYNC_SEVENTH are the seeds.
func TestSeventhUnknownOlderFiles(t *testing.T) {
	first, seeds := 0, 60
	if v := os.Getenv("GOCAST_SYNC_SEVENTH"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := first; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w, b := shopping(t)
			r := rand.New(rand.NewSource(int64(seed)))
			off := time.Duration(r.Intn(11)-5) * time.Minute // the iPhone's clock
			began := w.now.Add(-time.Hour)
			var said []string
			for i := range 8 + r.Intn(20) {
				w.now = w.now.Add(time.Duration(1+r.Intn(40)) * time.Minute)
				text := b.read(keptNote)
				what := ""
				switch c := r.Intn(10); {
				case c < 3:
					what = "typed"
					b.write(keptNote, text+fmt.Sprintf("\nhere %d.", i))
					w.turns([]int{0, 1, 3, 40}[r.Intn(4)])
				case c < 6:
					what = "phone"
					w.turns(40)
					w.now = w.now.Add(off)
					w.phone(keptNote+".md", b.read(keptNote)+fmt.Sprintf("\nphone %d.", i))
					w.now = w.now.Add(-off)
					w.turns(40)
				case c < 7:
					what = "started again"
					b.begin()
				case c < 8:
					what = "quits"
					b.write(keptNote, text+fmt.Sprintf("\nquit %d.", i))
					b.crash(1 + r.Intn(12))
				default:
					what = "older file"
					w.turns([]int{0, 1, 40}[r.Intn(3)])
					text = b.read(keptNote)
					info, err := os.Stat(b.path(keptNote))
					do(t, err)
					seen := string(w.files[keptNote+".md"].data) == text // else no pass need have seen it
					span := max(1, int64(info.ModTime().Add(-time.Second).Sub(began)))
					at := began.Add(time.Duration(r.Int63n(span)))
					b.broughtBack(keptNote, fmt.Sprintf("Shopping\nof old %d.", i), at)
					w.turns(60)
					if seen && !w.texts()[text] {
						t.Errorf("%q is nowhere", text)
					}
				}
				said = append(said, fmt.Sprintf("%s: %q", what, b.read(keptNote)))
			}
			if t.Failed() {
				t.Log(strings.Join(said, "\n"))
			}
		})
	}
}

// Rule 1: a text is taken for kept for a day by the state alone. The user having
// emptied notes-kept/ meanwhile (its texts are not encrypted), the note's text
// is written over all the same when an older file is brought back.
func TestSeventhKeptFolderEmptied(t *testing.T) {
	w, b := shopping(t)
	info, err := os.Stat(b.path(keptNote))
	do(t, err)
	text := "Shopping\ncall Anna"
	w.typed(b, text)
	w.typed(b, "Shopping") // taken back: the text is kept
	w.typed(b, text)
	if !b.hasKept("call Anna", false) {
		t.Fatal("not kept")
	}
	do(t, os.RemoveAll(filepath.Dir(b.s.keptPath(""))))
	b.broughtBack(keptNote, "Shop", info.ModTime())
	w.turns(60)
	if !w.texts()[text] {
		t.Errorf("the newer text is nowhere: notes %v", b.all())
	}
}

// Two texts in turn, as a task ticked and not: each is kept once a day.
func TestSeventhToAndFro(t *testing.T) {
	w, b := shopping(t)
	for i := range 720 {
		b.write(keptNote, []string{"Shopping\n- [ ] milk", "Shopping\n- [x] milk"}[i%2])
		w.turns(5)
	}
	if n := len(b.s.st.Kept); n > 2 {
		t.Errorf("%d texts kept", n)
	}
}

// Sound: a note deleted here stays in iCloud Drive for as long as a text put
// aside of it can't be read, Gocast started again or not; once it can, that text
// is a note, and the deletion goes on.
func TestSeventhDeletedAndPutAsideForLong(t *testing.T) {
	for _, finder := range []bool{false, true} {
		t.Run(fmt.Sprintf("in Finder %v", finder), func(t *testing.T) {
			w, b := shopping(t)
			a := &aside{b, true}
			b.s.cloud = a
			w.typed(b, "Shopping\ncall Anna")
			name := keptNote + ".md"
			w.aside[name] = append(w.aside[name], Version{[]byte("Shopping\nof the iPhone"), w.now})
			w.turns(3)
			if finder {
				b.remove(keptNote)
			} else {
				w.deletes(b)
			}
			for range 3 {
				w.turns(300)
				b.begin()
				b.s.cloud = a
			}
			if w.files[name].gone {
				t.Fatal("removed with a text no one read")
			}
			st, err := b.s.run()
			t.Logf("meanwhile the sync says %v, %v", st, err)
			a.late = false
			w.turns(90)
			if !w.files[name].gone {
				t.Error("still in iCloud Drive")
			}
			found := false
			for _, text := range b.all() {
				found = found || text == "Shopping\nof the iPhone"
			}
			if !found {
				t.Errorf("the text put aside is in no note: %v", b.all())
			}
		})
	}
}
