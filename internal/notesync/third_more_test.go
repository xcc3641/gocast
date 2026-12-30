package notesync

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"gocast/internal/notes"
)

// More of the third review: what goes on where no pass does its work, and
// the steps no other test noticed the lack of.

// Rule 2, "anywhere, any way": the note is deleted in Gocast while the sync
// makes no whole pass. The text typed here that gave way to another before is
// to be in the Trash all the same: it is gone after 30 days.
func TestThirdDeletedWhileNoPassIsMade(t *testing.T) {
	for _, c := range []struct {
		what string
		do   func(c *askCloud, s *Sync)
	}{
		{"on", func(*askCloud, *Sync) {}},
		{"off", func(_ *askCloud, s *Sync) { s.SetOn(false) }},
		{"signed out", func(c *askCloud, s *Sync) { c.err = ErrNoDrive; s.Check() }},
		{"not allowed", func(c *askCloud, s *Sync) { c.err = ErrNoPermission; s.Check() }},
	} {
		t.Run(c.what, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				w, m, s, _ := running(t)
				m.write("2026-01-01-000001", "another note")
				m.write("2026-01-01-000002", "a third")
				m.write(keptNote, keptTyped)
				s.SetOn(true)
				for range 20 {
					after(s, 5*time.Second)
					m.carryAll()
				}
				w.now = w.now.Add(time.Hour)
				w.phone(keptNote+".md", "of the iPhone")
				for range 20 {
					m.carryAll()
					m.download()
					s.poke()
					after(s, 5*time.Second)
				}
				if m.read(keptNote) != "of the iPhone" || !m.keptFile(s, keptTyped) {
					t.Fatalf("not given way: %v", m.all())
				}
				c.do(m, s)
				after(s, time.Minute)
				m.throw(keptNote, m.read(keptNote))
				m.remove(keptNote)
				s.Deleted(keptNote)
				after(s, 31*24*time.Hour)
				if m.times(keptTyped) != 1 {
					t.Errorf("a month later %q is in the Trash %d times, kept %v", keptTyped, m.times(keptTyped), m.keptFile(s, keptTyped))
				}
			})
		})
	}
}

func (m *simMac) keptFile(s *Sync, text string) bool {
	_, err := os.Stat(s.keptPath(notes.Sum([]byte(text))))
	return err == nil
}

// The same with the folder gone from iCloud Drive and "Trash Too" clicked.
func TestThirdTrashTooAfterGivingWay(t *testing.T) {
	w, b := givesWay(t, "theirs")
	w.turns(1)
	for name := range w.files {
		w.phoneDeletes(name)
	}
	b.carryAll()
	w.turns(60)
	if len(b.s.missing) != 3 {
		t.Fatalf("missing %v", b.s.missing)
	}
	b.s.do(trashToo)
	w.turns(60)
	if len(b.ids()) != 0 || b.times(keptTyped) != 1 || b.times("theirs") != 1 {
		t.Errorf("notes %v, in the Trash %q", b.all(), b.thrown)
	}
}

// Several texts gave way, each with a line typed here. Wherever Gocast quits
// as the note is gone and they go to the Trash, each line is there in the end,
// once besides what a text cut short left.
func TestThirdQuitAsSeveralGo(t *testing.T) {
	defer func(was func(*os.File) error) { flush = was }(flush)
	for n := 1; ; n++ {
		w := newWorld(t, 1, 1)
		b := oddly(w.macs[0])
		b.write("2026-01-01-000001", "another note")
		b.write("2026-01-01-000002", "a third")
		w.phone(keptNote+".md", "of the iPhone")
		w.settleDown()
		for _, typed := range []string{"milk", "eggs", "bread"} {
			w.now = w.now.Add(time.Hour)
			b.write(keptNote, "of the iPhone\n"+typed)
			w.turns(30)
			w.elsewhere(b, "of the iPhone")
			w.turns(3)
		}
		w.phoneDeletes(keptNote + ".md")
		b.carryAll()
		b.s.run()
		w.now = w.now.Add(time.Minute)
		flush = func(*os.File) error { b.step(); return nil }
		crashed := b.crash(n)
		flush = func(*os.File) error { return nil }
		w.turns(60)
		for _, typed := range []string{"milk", "eggs", "bread"} {
			if n := strings.Count(strings.Join(b.thrown, "|"), typed); n != 1 {
				w.dump()
				t.Fatalf("quit at %d: %s is in the Trash %d times: %q", n, typed, n, b.thrown)
			}
		}
		if len(b.ids()) != 2 {
			t.Fatalf("quit at %d: %v", n, b.all())
		}
		if !crashed {
			if n < 6 {
				t.Errorf("only %d steps", n)
			}
			return
		}
	}
}

// Rule 1: a short line is not "in" the text now because some new line there
// begins with its letters.
func TestThirdShortLines(t *testing.T) {
	for _, c := range []struct{ typed, now string }{
		{"Sign it?\nno", "Sign it?\nnotary first"},
		{"Names\nAnn", "Names\nAnnabel"},
	} {
		_, b := replacedBy(t, c.typed, c.now)
		if !b.hasKept(c.typed, false) {
			t.Errorf("%q gave way to %q and is nowhere", c.typed, c.now)
		}
	}
	// Written on, it is no line lost, in a script without spaces either.
	for _, c := range []struct{ typed, now string }{
		{"买牛奶", "买牛奶和面包"},
		{"call Anna", "call Anna, or Ben"},
	} {
		if _, b := replacedBy(t, c.typed, c.now); b.hasKept(c.typed, false) {
			t.Errorf("%q, written on as %q, is kept: one file each time", c.typed, c.now)
		}
	}
}

// Notes given names in the Files app, of a few that there are: they are not
// "missing", and Put Back doesn't make two of each.
func TestThirdRenamedInFiles(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	ids := w.some(10)
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	for i, id := range ids[:3] {
		text := string(w.files[id+".md"].data)
		w.phoneDeletes(id + ".md")
		w.phone(fmt.Sprintf("Named %d.md", i), text)
	}
	b.carryAll()
	b.download()
	w.turns(60)
	if len(b.s.missing) > 0 {
		t.Errorf("said to be missing: %v", b.s.missing)
		b.s.do(putBack)
		w.turns(60)
	}
	if two := b.doubled(); len(two) > 0 {
		t.Errorf("twice: %v", two)
	}
}

// A note deleted in Gocast just as a pass has looked at the folder: the
// deletion is not forgotten.
func TestThirdDeletedAsThePassLooks(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	ids := w.some(4)
	w.settleDown()
	p := &pass{s: b.s, now: w.now}
	do(t, p.readLocal())
	for _, id := range ids[:3] {
		b.throw(id, b.read(id))
		b.remove(id)
		b.s.Deleted(id)
	}
	p.takeDeleted()
	w.turns(60)
	if len(b.ids()) != 1 {
		w.dump()
		t.Errorf("deleted 3 of 4 notes in Gocast; there are %v", b.ids())
	}
	if len(b.thrown) > 3 {
		t.Errorf("in the Trash %q", b.thrown)
	}
}

// A text of this Mac that comes back as the other copy another Mac kept is
// typed here still: the copy changed and deleted, the lines lost with it go to
// the Trash.
func TestThirdTypedHereInACopyKeptElsewhere(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	b.write("2026-01-01-000001", "another note")
	b.write("2026-01-01-000002", "a third")
	w.phone(keptNote+".md", "Shopping")
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.write(keptNote, "Shopping\nmilk\ncall Anna")
	w.turns(30)
	copied := notes.CopyID(keptNote, []byte("Shopping\nmilk\ncall Anna"))
	w.phone(copied+".md", "Shopping\nmilk\ncall Anna") // the other Mac's copy comes first
	b.carryAll()
	b.download()
	w.turns(5)
	w.elsewhere(b, "Shopping\nmilk\nbread")
	w.turns(5)
	w.now = w.now.Add(time.Hour)
	w.phone(copied+".md", "Shopping\nmilk") // the copy loses the line the note had lost
	b.carryAll()
	b.download()
	w.turns(5)
	w.phoneDeletes(copied + ".md")
	b.carryAll()
	w.turns(60)
	w.deletedElsewhere(b)
	w.turns(30)
	if !slices.ContainsFunc(b.thrown, func(v string) bool { return strings.Contains(v, "call Anna") }) {
		t.Errorf("call Anna, typed here, is not in the Trash: %q", b.thrown)
	}
}

// What was typed here moved to another note on the iPhone, and lost there
// later: that note deleted, it goes to the Trash.
func TestThirdTypedHereAndMoved(t *testing.T) {
	w, b := givesWay(t, keptTyped) // as it was
	const to = "2026-01-01-000003"
	w.phone(to+".md", "People\ncall Anna")
	b.carryAll()
	b.download()
	w.turns(5)
	w.elsewhere(b, "Shopping\n- [ ] milk")
	w.turns(5)
	w.deletedElsewhere(b) // the line is in the other note: nothing to do
	w.turns(5)
	w.phone(to+".md", "People")
	b.carryAll()
	b.download()
	w.turns(5)
	w.phoneDeletes(to + ".md")
	b.carryAll()
	w.turns(60)
	if !slices.ContainsFunc(b.thrown, func(v string) bool { return strings.Contains(v, "call Anna") }) {
		t.Errorf("call Anna, typed here, is not in the Trash: %q", b.thrown)
	}
}

// --- Steps no test noticed the lack of ---

// Another Mac deleted a text older than the one here, and says so: the note
// never goes to the Trash here, not even for a while.
func TestThirdOverruledStays(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	ids := w.some(6)
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.edit(ids[0])
	text := b.read(ids[0])
	w.turns(60)
	w.phone(metaDir+"/other.json", string(says(t, map[string]deletion{ids[0]: {At: w.now, Sum: notes.Sum([]byte("<1>"))}})))
	w.phoneDeletes(ids[0] + ".md")
	b.carryAll()
	b.download()
	w.turns(60)
	if b.read(ids[0]) != text || len(b.thrown) != 0 || string(w.files[ids[0]+".md"].data) != text {
		t.Errorf("%q, in the Trash %q", b.read(ids[0]), b.thrown)
	}
}

// The same, but the other Mac's word comes only once the note went to the
// Trash: it is put back.
func TestThirdPutBackOnceSaid(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	ids := w.some(6)
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	b.edit(ids[0])
	text := b.read(ids[0])
	w.turns(60)
	at := w.now
	w.phoneDeletes(ids[0] + ".md")
	b.carryAll()
	w.turns(60)
	if b.read(ids[0]) != "" || !b.trash[text] {
		t.Fatalf("not in the Trash: %v", b.all())
	}
	w.phone(metaDir+"/other.json", string(says(t, map[string]deletion{ids[0]: {At: at, Sum: notes.Sum([]byte("<1>"))}})))
	b.carryAll()
	b.download()
	w.turns(60)
	if b.read(ids[0]) != text {
		t.Error("not put back")
	}
}

func says(t *testing.T, deleted map[string]deletion) []byte {
	data, err := json.Marshal(device{Deleted: deleted})
	do(t, err)
	return data
}

// --- Clocks, updates, privacy ---

// The clock set back a month as a file was waited for: the sync does not wait
// for that month to pass.
func TestThirdClockSetBack(t *testing.T) {
	w := newWorld(t, 1, 1)
	b := oddly(w.macs[0])
	ids := w.some(6)
	w.settleDown()
	w.now = w.now.Add(time.Hour)
	w.phoneDeletes(ids[0] + ".md")
	b.carryAll()
	w.turns(5)
	b.drift = -30 * 24 * time.Hour
	b.write(ids[1], "<2> edited")
	w.turns(300)
	if b.read(ids[0]) != "" {
		t.Error("the note deleted elsewhere is still here five minutes later")
	}
	if st, err := b.s.run(); st.State != Synced || err != nil {
		t.Errorf("%v, %v", st, err)
	}
}

// Back to a Gocast without the sync for a week, and forward again: what was
// written there goes to iCloud, what was deleted there goes or comes back, and
// no text is nowhere or twice.
func TestThirdOlderGocastForAWeek(t *testing.T) {
	for _, deleted := range []int{1, 8} {
		w := newWorld(t, 1, 1)
		b := oddly(w.macs[0])
		ids := w.some(20)
		w.settleDown()
		w.now = w.now.Add(7 * 24 * time.Hour)
		for _, id := range ids[:deleted] {
			b.throw(id, b.read(id))
			b.remove(id) // that Gocast tells no one
		}
		b.edit(ids[10])
		b.newNote()
		w.phone(ids[11]+".md", "<12> of the iPhone")
		w.phone(ids[12]+".md", "<13> of the iPhone")
		b.edit(ids[12]) // on both
		b.carryAll()
		b.begin()
		w.turns(120)
		w.settleDown()
		if two := b.doubled(); len(two) > 0 {
			t.Errorf("%d deleted: twice: %v", deleted, two)
		}
		t.Logf("%d deleted there: %d of them notes again, %d in the Trash", deleted,
			len(slices.DeleteFunc(slices.Clone(ids[:deleted]), func(id string) bool { return b.read(id) == "" })), len(b.thrown))
	}
}

// No text of a note is in the log, nor in what the Macs tell each other, and
// what is on this Mac is the user's alone to read.
func TestThirdPrivate(t *testing.T) {
	var logged bytes.Buffer
	log.SetOutput(&logged)
	defer log.SetOutput(os.Stderr)
	for seed := range int64(30) {
		w := newMore(t, seed, 2, may{iPhone: true, errs: true, off: true, late: true, buttons: true, asideGone: true})
		w.lines = true
		for range 400 {
			w.act()
		}
		w.rest()
		for name, v := range w.files {
			if strings.HasPrefix(name, metaDir) && len(tokensOf(string(v.data))) > 0 {
				t.Errorf("%s has a note's text", name)
			}
		}
		for _, o := range w.odds {
			dir := filepath.Dir(o.state)
			do(t, filepath.WalkDir(dir, func(path string, e fs.DirEntry, err error) error {
				if err != nil || path == dir {
					return err
				}
				info, err := e.Info()
				if err == nil && info.Mode().Perm()&0o077 != 0 {
					t.Errorf("%s is %v", path, info.Mode())
				}
				return err
			}))
		}
	}
	if logged.Len() == 0 {
		t.Error("nothing logged: nothing tried")
	}
	if toks := tokensOf(logged.String()); len(toks) > 0 {
		t.Errorf("in the log: %v", toks[:min(5, len(toks))])
	}
}

// --- Random runs, looked at more strictly ---

// harsh is a Mac whose own disk and Trash fail now and then, and where what
// iCloud put aside may not be there yet.
type harsh struct{ *moreMac }

func (h harsh) sometimes() error {
	if h.w.errs && h.w.rnd.Intn(15) == 0 {
		return errors.New("fails now and then")
	}
	return nil
}

func (h harsh) Put(id string, md []byte, mod time.Time, was []byte) error {
	if err := h.sometimes(); err != nil {
		return err
	}
	return h.moreMac.Put(id, md, mod, was)
}

func (h harsh) Trash(id string, was []byte) error {
	if err := h.sometimes(); err != nil {
		return err
	}
	return h.moreMac.Trash(id, was)
}

func (h harsh) Conflicts(name string) ([]Version, error) {
	if h.w.errs && h.w.rnd.Intn(3) == 0 {
		return nil, ErrNotHere
	}
	return h.moreMac.Conflicts(name)
}

// The other runs take a text for found when any Mac's Trash has it. Rule 2 is
// about this one: what was typed on a Mac and is in no note is in that Mac's
// own Trash, or kept there and its note still there.
func TestThirdAnyOrderOwnTrash(t *testing.T) {
	first, seeds := 0, 60
	if v := os.Getenv("GOCAST_SYNC_OWN"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := first; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := &rewriter{newMore(t, int64(seed), 2+seed%2, may{iPhone: true, late: seed%2 == 0, errs: seed%3 > 0, off: seed%5 == 0,
				deleteWin: seed%4 == 0, asideGone: seed%3 == 0}), nil, map[string][]string{}}
			w.r = w.rnd
			w.lines = true
			for _, o := range w.odds {
				o.s.local, o.s.cloud, o.s.o.Local, o.s.o.Cloud = harsh{o}, harsh{o}, harsh{o}, harsh{o}
			}
			for range 500 {
				w.act()
				if w.rnd.Intn(20) == 0 {
					w.phoneRewrites()
				}
			}
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			for i := range w.tokens {
				tok := fmt.Sprintf("<%d>", i+1)
				by := w.by[tok]
				if by == nil || w.deleted[tok] || by.hasKept(tok, true) {
					continue
				}
				in := func(texts map[string]string) bool {
					for _, text := range texts {
						if strings.Contains(text, tok) {
							return true
						}
					}
					return false
				}
				own := false
				for text := range by.trash {
					own = own || strings.Contains(text, tok)
				}
				if !in(by.all()) && !own {
					t.Errorf("%s, typed on %s, is in no note and not in its Trash", tok, by.name)
				}
			}
			if t.Failed() {
				w.dump()
			}
		})
	}
}
