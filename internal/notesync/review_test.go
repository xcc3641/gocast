//go:build darwin

package notesync

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
	"howett.net/plist"
)

// A review of the sync: each test is a way it goes wrong, of those the
// simulated iCloud of sim_test.go does not do by itself.

// odd is a Mac whose iCloud does what simMac's never does.
type odd struct {
	*simMac
	state    string // the state's file, not in the notes' folder: as in Gocast
	readErr  func(name string) error
	writeErr func(name string) error
	itemErr  func(name string) error
	hide     func(name string) bool // listed no more, or not yet
	fold     bool                   // the disk takes "A.md" and "a.md" for one
}

// oddly has the sync of m work through an odd.
func oddly(m *simMac) *odd {
	o := &odd{simMac: m, state: filepath.Join(m.w.t.TempDir(), "state.json")}
	o.begin()
	return o
}

// begin is Gocast started, again.
func (o *odd) begin() {
	o.s = New(Options{Local: o, Cloud: o, File: o.state, Now: func() time.Time { return o.w.now.Add(o.drift) }})
	o.s.load()
}

// crash is a pass that ends at its step n.
func (o *odd) crash(n int) (crashed bool) {
	defer func() {
		o.crashIn = 0
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			crashed = true
			o.begin()
		}
	}()
	o.crashIn = n
	o.s.run()
	return false
}

// real is the file's name as it is on the server.
func (o *odd) real(name string) string {
	if o.fold && o.files[name] == nil {
		for other := range o.files {
			if strings.EqualFold(other, name) {
				return other
			}
		}
	}
	return name
}

func (o *odd) List(sub string) ([]Item, error) {
	items, err := o.simMac.List(sub)
	prefix := ""
	if sub != "" {
		prefix = sub + "/"
	}
	items = slices.DeleteFunc(items, func(it Item) bool { return o.hide != nil && o.hide(prefix+it.Name) })
	for i := range items {
		if o.itemErr != nil {
			if items[i].Err = o.itemErr(prefix + items[i].Name); items[i].Err != nil {
				items[i].Sent = false
			}
		}
	}
	return items, err
}

func (o *odd) Read(name string) ([]byte, time.Time, error) {
	if o.hide != nil && o.hide(name) {
		return nil, time.Time{}, fs.ErrNotExist
	}
	if o.readErr != nil {
		if err := o.readErr(name); err != nil {
			return nil, time.Time{}, err
		}
	}
	return o.simMac.Read(o.real(name))
}

func (o *odd) Write(name string, data []byte, mod time.Time, was []byte) error {
	if o.writeErr != nil {
		if err := o.writeErr(name); err != nil {
			return err
		}
	}
	return o.simMac.Write(o.real(name), data, mod, was)
}

func (o *odd) Remove(name string, was []byte) error { return o.simMac.Remove(o.real(name), was) }

// phone is a file changed on the server, by a device without Gocast.
func (w *simWorld) phone(name, text string) {
	w.n++
	w.files[name] = simVersion{data: []byte(text), mod: w.now, n: w.n}
}

func (w *simWorld) phoneDeletes(name string) {
	w.n++
	w.files[name] = simVersion{gone: true, n: w.n}
}

func (m *simMac) carryAll() {
	for m.carry() {
	}
}

// download has all files of iCloud on the Mac.
func (m *simMac) download() {
	for _, f := range m.files {
		f.here = true
	}
}

// turns has the Macs work, second by second.
func (w *simWorld) turns(n int) {
	for range n {
		w.now = w.now.Add(time.Second)
		for _, m := range w.macs {
			m.sync()
			m.carryAll()
		}
	}
}

// doubled are the texts more than one note has.
func (m *simMac) doubled() (all []string) {
	by := map[string]string{}
	for id, text := range m.all() {
		if other, ok := by[text]; ok {
			all = append(all, fmt.Sprintf("%s = %s: %q", other, id, text))
		}
		by[text] = id
	}
	return all
}

// --- Lost, or in the Trash wrongly ---

// A deletes a note it has the old text of, as B's newer text is on its way
// to it, and iCloud lets the deletion win (the simulator never does). A's
// record says which text it deleted: not B's, which must stay (rule 5).
func TestReviewDeletionOfOlderText(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	b.edit(id)
	text := b.read(id)
	for range 15 { // sent, and known to be
		w.now = w.now.Add(time.Second)
		b.sync()
		b.carryAll()
	}
	a.remove(id)
	a.s.Deleted(id)
	a.sync()
	w.phoneDeletes(id + ".md") // A's deletion, as iCloud has it
	delete(a.files, id+".md")
	w.turns(60)
	if b.read(id) != text {
		w.dump()
		t.Errorf("B's newer text is gone from the notes; in its Trash: %v", b.trash[text])
	}
}

// A note deleted on A is put back on B. The first write to iCloud fails,
// for a moment: B then moves the note to the Trash again.
func TestReviewPutBackFromTrashThenWriteFails(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], oddly(w.macs[1])
	ids := w.some(3)
	w.settleDown()
	a.remove(ids[0])
	a.s.Deleted(ids[0])
	w.turns(60)
	if b.read(ids[0]) != "" {
		t.Fatal("not deleted on B")
	}
	b.write(ids[0], "<1>")
	b.writeErr = func(name string) error {
		if name == ids[0]+".md" {
			return errors.New("another app is using the file")
		}
		return nil
	}
	b.sync()
	b.writeErr = nil
	w.turns(60)
	if b.read(ids[0]) != "<1>" {
		w.dump()
		t.Error("the note put back is in the Trash again")
	}
}

// A deletes notes and is not seen again (sold, or its state lost: its file
// in .gocast stays). They are put back on B, live on for months, and are
// gone from iCloud all at once: B takes A's old record for the reason, and
// neither waits nor asks.
func TestReviewOldRecordOfDeletion(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(6)
	w.settleDown()
	for _, id := range ids[:4] {
		a.remove(id)
		a.s.Deleted(id)
	}
	w.turns(60)
	if len(b.ids()) != 2 {
		t.Fatal(b.ids())
	}
	w.macs = w.macs[1:] // A is gone
	for i, id := range ids[:4] {
		b.write(id, fmt.Sprintf("<%d>, put back", i+1))
	}
	w.settleDown()
	w.now = w.now.Add(90 * 24 * time.Hour)
	b.edit(ids[0])
	w.settleDown()
	w.lose(ids[:4])
	b.carryAll()
	b.sync()
	if len(b.ids()) != 6 {
		w.dump()
		t.Errorf("%d notes moved to the Trash at once, unasked", 6-len(b.ids()))
	}
}

// iCloud gives back a file as it was before (a rollback, an old copy of
// another device sent late): its time says it is older, and it is a text
// this Mac knows the note was made from. The newer text is written over,
// and is nowhere any more.
func TestReviewOldTextAgain(t *testing.T) {
	w := newWorld(t, 1, 2)
	a := w.macs[0]
	id := w.some(1)[0]
	w.settleDown()
	old := w.files[id+".md"]
	w.now = w.now.Add(time.Hour)
	a.edit(id)
	w.settleDown()
	w.n++
	w.files[id+".md"] = simVersion{data: old.data, mod: old.mod, n: w.n}
	w.rest()
	w.check()
	if t.Failed() {
		w.dump()
	}
}

// The folder is gone, and Put Back is clicked on B, which was off since
// before A's last edit: iCloud gets B's older text. A, which has the newer
// one, takes the older for a change, and its text is nowhere any more.
func TestReviewPutBackOlderText(t *testing.T) {
	for _, clickOnAToo := range []bool{false, true} {
		w := newWorld(t, 1, 2)
		a, b := w.macs[0], w.macs[1]
		ids := w.some(5)
		w.settleDown()
		w.now = w.now.Add(time.Hour)
		a.edit(ids[0])
		text := a.read(ids[0])
		a.settleAlone() // B is off
		for name := range w.files {
			w.phoneDeletes(name)
		}
		for _, m := range w.macs {
			m.carryAll()
			m.folder = false
		}
		a.wantStatus(Status{State: Missing, Notes: 5})
		b.wantStatus(Status{State: Missing, Notes: 5})
		b.s.do(putBack)
		b.sync()
		b.carryAll()
		if clickOnAToo {
			a.carryAll()
			a.s.do(putBack)
		}
		w.turns(60)
		if !slices.Contains(slices.Collect(maps.Values(a.all())), text) {
			w.dump()
			t.Errorf("clicked on A too %v: A's newer text is lost: %v", clickOnAToo, a.all())
		}
	}
}

// Gocast writes a note to iCloud Drive and quits. Started again, iCloud
// still says of the file that it is sent, meaning the text before: the
// sync takes it at its word, having forgotten when it wrote. What was not
// sent is lost by iCloud (signed out and in): the old text is taken for a
// change, over the new one.
func TestReviewQuitThenSaidSent(t *testing.T) {
	w := newMore(t, 1, 1, may{lag: true})
	a := w.odds[0]
	id := w.some(1)[0]
	if !w.rest() {
		t.Fatal("no rest")
	}
	w.now = w.now.Add(time.Minute)
	a.edit(id)
	text := a.read(id)
	a.pass() // writes
	a.begin()
	w.now = w.now.Add(time.Second)
	a.pass() // "sent"
	a.files, a.drive = map[string]*simFile{}, false
	a.pass()
	a.drive = true
	if !w.rest() {
		t.Error("no rest")
	}
	if !slices.Contains(slices.Collect(maps.Values(a.all())), text) {
		w.dump()
		t.Errorf("the new text is lost: %v", a.all())
	}
}

// Two notes have one text. One is changed in two places, and its losing
// text is not kept, the other note having it; which, in the same pass,
// takes a new text from iCloud: the text is nowhere any more.
func TestReviewKeptInANoteThatChanges(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	x, y := "2026-01-01-000001", "2026-01-01-000002"
	a.write(x, "x")
	a.write(y, "a list to copy")
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	a.write(x, "a list to copy") // not sent yet
	w.now = w.now.Add(time.Minute)
	w.phone(x+".md", "x, on the iPhone")
	w.phone(y+".md", "y, on the iPhone")
	a.carryAll()
	a.download()
	w.settleDown()
	if !slices.Contains(slices.Collect(maps.Values(a.all())), "a list to copy") {
		w.dump()
		t.Errorf("the text is lost: %v", a.all())
	}
}

// The notes' folder is gone here, with the one note there was: the note is
// deleted in iCloud, past any Trash. (Two notes come back, as they should.)
func TestReviewLocalFolderGone(t *testing.T) {
	for n := 2; n > 0; n-- {
		w := newWorld(t, 1, 1)
		a := oddly(w.macs[0])
		w.some(n)
		w.settleDown()
		if err := os.RemoveAll(a.dir); err != nil {
			t.Fatal(err)
		}
		w.turns(60)
		have := 0
		for name, v := range w.files {
			if !v.gone && !strings.HasPrefix(name, metaDir) {
				have++
			}
		}
		if have != n {
			w.dump()
			t.Errorf("of %d notes, %d left in iCloud", n, have)
		}
	}
}

// A file is not in the list for a moment; then iCloud is off for hours.
// On again, its files come one by one: the first look takes the note for
// gone all those hours, and for deleted.
func TestReviewAbsentSinceBefore(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	ids := w.some(2)
	w.settleDown()
	a.hide = func(name string) bool { return name == ids[1]+".md" }
	a.sync()
	a.drive = false // signed out
	for range 5 {
		w.now = w.now.Add(time.Hour)
		a.sync()
	}
	a.drive = true
	a.sync()
	if len(a.ids()) != 2 {
		w.dump()
		t.Error("in the Trash at the first look")
	}
}

// The folder is deleted on an iPhone, and iCloud tells of it a file at a
// time: never many at once, so all go to the Trash, and nothing is asked.
func TestReviewGoneOneByOne(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(12)
	w.settleDown()
	for _, id := range ids {
		w.phoneDeletes(id + ".md")
		w.turns(25)
		if a.s.st.Paused {
			return
		}
	}
	w.dump()
	t.Errorf("%d of 12 notes in the Trash, never paused", len(a.trash))
}

// Notes missing from iCloud, one is edited here, then Trash Too: the text
// changed since is no longer the one that is gone (rule 5).
func TestReviewTrashTooEdited(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(5)
	w.settleDown()
	w.lose(ids[:4])
	w.turns(60)
	a.wantStatus(Status{State: Missing, Notes: 4})
	w.now = w.now.Add(time.Second)
	a.edit(ids[0])
	text := a.read(ids[0])
	a.s.do(trashToo)
	w.turns(30)
	if a.read(ids[0]) != text {
		t.Errorf("the note edited since is in the Trash: %v", a.trash[text])
	}
}

// --- Notes that come back ---

// Many notes deleted in Gocast, which quits before the next pass, or has
// the sync off: they all come back.
func TestReviewDeletedThenQuit(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	ids := w.some(20)
	w.settleDown()
	for _, id := range ids[:15] {
		a.remove(id)
		a.s.Deleted(id)
	}
	a.start()
	w.turns(60)
	if len(a.ids()) != 5 {
		t.Errorf("%d notes, want 5: deleted ones are back", len(a.ids()))
	}
}

// --- Stuck ---

// One file that can't be read, in iCloud or here, and no note is synced.
func TestReviewOneUnreadableFile(t *testing.T) {
	for _, where := range []string{"iCloud", "here", "another Mac's record", "a link to a folder here"} {
		t.Run(where, func(t *testing.T) {
			w := newWorld(t, 1, 1)
			a := oddly(w.macs[0])
			id := w.some(1)[0]
			w.settleDown()
			bad := ""
			switch where {
			case "iCloud":
				bad = "locked.md"
			case "another Mac's record":
				bad = metaDir + "/other.json"
			case "here":
				a.write("locked", "x")
				if err := os.Chmod(a.path("locked"), 0); err != nil {
					t.Fatal(err)
				}
				if _, err := os.ReadFile(a.path("locked")); err == nil {
					t.Skip("root reads everything")
				}
			default:
				if err := os.Symlink(t.TempDir(), a.path("link")); err != nil {
					t.Fatal(err)
				}
			}
			if bad != "" {
				w.phone(bad, "{}")
				a.carryAll()
				a.download()
				a.readErr = func(name string) error {
					if name == bad {
						return syscall.EPERM
					}
					return nil
				}
			}
			a.edit(id)
			w.turns(60)
			if got := string(w.files[id+".md"].data); got != a.read(id) {
				_, err := a.sync()
				t.Errorf("another note is not sent, for good: %v", err)
			}
		})
	}
}

// The iPhone renames note.md to Note.md. On the Mac's disk, which takes the
// two for one, the sync takes them for two: it never rests, and what is
// written in the note no longer goes to the other devices.
func TestReviewNameInOtherCase(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	a.fold = true
	a.write("note", w.token())
	if _, err := os.Stat(a.path("NOTE")); err != nil {
		t.Skip("a disk that tells them apart")
	}
	w.settleDown()
	w.phoneDeletes("note.md")
	w.phone("Note.md", "<1>")
	w.turns(60)
	a.write("note", "<1>"+w.token())
	w.turns(60)
	if got := string(w.files["Note.md"].data); got != "<1><2>" {
		st, err := a.sync()
		w.dump()
		t.Errorf("iCloud has %q an edit later; the sync: %v, %v", got, st, err)
	}
}

// iCloud can't take a file, for another reason than room: the sync says
// Syncing for as long as it runs.
func TestReviewNotSentForGood(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(1)[0]
	a.itemErr = func(name string) error {
		if name == id+".md" {
			return errors.New("the name is not allowed")
		}
		return nil
	}
	for range 200 {
		w.now = w.now.Add(time.Minute)
		if st, err := a.sync(); err != nil || st.State != Syncing {
			return
		}
	}
	t.Error("Syncing for three hours, and no word of the error iCloud gave")
}

// A long name an iPhone gave: its other copy's is longer than the disk
// takes, and each pass fails.
func TestReviewLongName(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := strings.Repeat("n", 250)
	w.phone(id+".md", "<1>")
	w.tokens = 1
	w.settleDown()
	w.now = w.now.Add(time.Minute)
	a.edit(id)
	w.now = w.now.Add(time.Minute)
	w.phone(id+".md", "<1>"+w.token())
	a.carryAll()
	w.turns(60)
	if st, err := a.sync(); err != nil {
		t.Errorf("%v, %v", st, len(err.Error()))
	}
}

// --- Doubled ---

// Gocast quits the first time, between putting iCloud's note here and
// doing away with its own of the same text: both stay (rule 9).
func TestReviewMergeCutShort(t *testing.T) {
	for n := 1; n < 40; n++ {
		w := newWorld(t, 1, 2)
		a, b := w.macs[0], oddly(w.macs[1])
		a.write("2026-01-01-100000", "same")
		a.settleAlone()
		b.write("2026-01-01-200000", "same")
		b.carryAll()
		b.download()
		if !b.crash(n) {
			return
		}
		w.settleDown()
		if d := b.doubled(); len(d) > 0 {
			w.dump()
			t.Fatalf("quit at step %d: %v", n, d)
		}
	}
}

func (m *simMac) settleAlone() {
	for range 20 {
		m.w.now = m.w.now.Add(2 * time.Second)
		m.sync()
		m.carryAll()
	}
}

// The sync turned on on both Macs within a moment, or on the second as
// iCloud has not listed the folder's files yet: the same text is there
// twice, on both (rule 9).
func TestReviewFirstTimeOnBothAtOnce(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	a.write("2026-01-01-100000", "same")
	b.write("2026-01-01-200000", "same")
	a.sync()
	b.sync()
	w.settleDown()
	if d := a.doubled(); len(d) > 0 {
		t.Error(d)
	}
}

// iCloud put two texts aside, both newer than the file's: the newest of
// all belongs in the note.
func TestReviewNewestOfThree(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := w.some(1)[0]
	w.settleDown()
	mod := w.files[id+".md"].mod
	w.aside[id+".md"] = []Version{{[]byte("<1> newer"), mod.Add(time.Minute)}, {[]byte("<1> newest"), mod.Add(2 * time.Minute)}}
	w.settleDown()
	if a.read(id) != "<1> newest" {
		t.Errorf("%v", a.all())
	}
}

// Two Macs make a note of one name; iCloud names one "… 2". The text of
// the Mac that wrote last is in the note and in a copy as well.
func TestReviewStrayDoubled(t *testing.T) {
	w := newWorld(t, 1, 2)
	w.strays = true
	a, b := w.macs[0], w.macs[1]
	id := "2026-01-01-000000"
	b.write(id, w.token())
	w.now = w.now.Add(time.Minute)
	a.write(id, w.token())
	b.sync()
	a.sync()
	b.carryAll()
	a.carryAll()
	w.settleDown()
	if d := a.doubled(); len(d) > 0 {
		w.dump()
		t.Error(d)
	}
}

// A note open on both Macs, typed in on both for a minute: how many notes
// that makes.
func TestReviewTypedOnBoth(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	for i := range 60 {
		w.now = w.now.Add(time.Second)
		for _, m := range []*simMac{a, b} {
			if i%2 == 0 { // the window saves as one types
				m.edit(id)
			}
			m.typing[id] = m.read(id)
			m.sync()
			m.carryAll()
			delete(m.typing, id)
		}
	}
	w.rest()
	if n := len(a.ids()); n > 4 {
		t.Errorf("one note became %d", n)
	}
}

// --- Times in whole seconds ---

// Two texts of one second, and each Mac knows the other's time by the
// second alone: each takes its own for the newer.
func TestReviewWholeSeconds(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	w.now = w.now.Truncate(time.Second).Add(time.Hour + 500*time.Millisecond)
	a.edit(id)
	w.now = w.now.Add(300 * time.Millisecond)
	b.edit(id)
	for range 300 {
		w.now = w.now.Add(time.Second)
		for _, m := range w.macs {
			m.sync()
			m.carryAll()
			for name, v := range w.files { // before the other fetches it
				v.mod = v.mod.Truncate(time.Second)
				w.files[name] = v
			}
		}
	}
	w.settleDown()
	if n := w.n; n > 40 {
		t.Errorf("%d writes", n)
	}
	if d := a.doubled(); len(d) > 0 || len(a.ids()) != 2 {
		w.dump()
		t.Errorf("%v", a.all())
	}
}

// A box is ticked within the second the note was written in: as many
// bytes, and the same time by the second. The other Mac never looks.
func TestReviewSameSizeSameSecond(t *testing.T) {
	w := newWorld(t, 1, 1)
	w.now = w.now.Truncate(time.Second)
	w.phone("list.md", "- [ ] milk")
	w.settleDown()
	at := w.files["list.md"].mod
	w.phone("list.md", "- [x] milk")
	v := w.files["list.md"]
	v.mod = at
	w.files["list.md"] = v
	w.settleDown() // checks that both are the same
}

// --- What Macs say ---

// A deletes 20 notes as its own file in .gocast is not downloaded: they go
// from iCloud with no word of who did it, and B asks.
func TestReviewRecordNotHere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(30)
	a.pinned = ids[29:] // for a to have a file there
	w.settleDown()
	for name, f := range a.files {
		if strings.HasPrefix(name, metaDir) {
			f.here = false
		}
	}
	for _, id := range ids[:20] {
		a.remove(id)
		a.s.Deleted(id)
	}
	a.sync()
	for name, f := range a.files { // the notes go first, then A sleeps
		if f.dirty {
			a.send(name, f)
		}
	}
	b.carryAll()
	b.sync()
	w.now = w.now.Add(time.Minute)
	if st, _ := b.sync(); st.State == Missing {
		t.Errorf("%v, for notes deleted in Gocast", st)
	}
}

// B was restarted, and A's record of 20 deletions is listed but not
// downloaded yet: B says they are missing, without waiting for it.
func TestReviewOthersRecordNotHere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(30)
	w.settleDown()
	for _, id := range ids[:20] {
		a.remove(id)
		a.s.Deleted(id)
	}
	for range 10 {
		w.now = w.now.Add(time.Second)
		a.sync()
		a.carryAll()
	}
	b.start()
	for name := range w.files {
		for b.files[name] == nil || b.files[name].base != w.files[name].n {
			if !b.carry() {
				break
			}
		}
	}
	for name, f := range b.files {
		if strings.HasPrefix(name, metaDir) {
			f.here = false // on its way
		}
	}
	b.sync()
	w.now = w.now.Add(25 * time.Second)
	if st, _ := b.sync(); st.State == Missing {
		t.Errorf("%v, for notes deleted in Gocast", st)
	}
}

// Gocast quits just after it kept the other text: it is never said.
func TestReviewKeptUnsaid(t *testing.T) {
	for n := 1; n < 40; n++ {
		w := newWorld(t, 1, 1)
		a := oddly(w.macs[0])
		id := w.some(1)[0]
		w.settleDown()
		w.now = w.now.Add(time.Minute)
		a.edit(id)
		w.now = w.now.Add(time.Minute)
		w.phone(id+".md", "<1>"+w.token())
		a.carryAll()
		if !a.crash(n) {
			return
		}
		w.settleDown()
		if len(a.ids()) == 2 && len(a.kept) == 0 {
			t.Fatalf("quit at step %d: two notes, nothing said", n)
		}
	}
}

// --- The real folder (icloud_darwin.go), in a temporary one ---

// onDisk is a Mac whose iCloud Drive is a folder on the disk.
func onDisk(t *testing.T) (*simMac, *icloud, *Sync) {
	m := newWorld(t, 1, 1).macs[0]
	c, _ := testCloud(t)
	s := New(Options{Local: m, Cloud: c, File: filepath.Join(t.TempDir(), "state.json"), Now: func() time.Time { return m.w.now }})
	s.load()
	return m, c, s
}

// In iCloud Drive there is a folder by the name of a note here: it is not
// listed, writing the note fails, and each pass with it.
func TestReviewFolderNamedAsNote(t *testing.T) {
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

// One file there that may not be read stops all notes, with the real
// folder as with the simulated.
func TestReviewUnreadableOnDisk(t *testing.T) {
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

// note.md becomes Note.md there: what is written here is not sent any more.
func TestReviewNameInOtherCaseOnDisk(t *testing.T) {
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

// macOS 13 takes a file's content off the Mac to save room, and leaves
// ".a.md.icloud", with a time of its own: the sync takes that for a change,
// and has every such file downloaded again.
func TestReviewStubDownloadedAgain(t *testing.T) {
	m, c, s := onDisk(t)
	m.write("a", "a note")
	for range 5 {
		m.w.now = m.w.now.Add(20 * time.Second)
		s.run()
	}
	do(t, os.Remove(filepath.Join(c.root, "a.md")))
	stub, err := plist.Marshal(map[string]any{"NSURLFileSizeKey": len("a note")}, plist.BinaryFormat)
	do(t, err)
	put(t, c, ".a.md.icloud", string(stub))
	s.run()
	if _, ok := s.fetched["a.md"]; ok {
		t.Error("a file nobody changed is downloaded again")
	}
}

// --- Any order, and more of what may happen ---

// may is what a random run has besides what sim_test.go does.
type may struct {
	iPhone    bool // files edited, deleted and added on the server
	vanish    bool // the whole folder goes, and may come back
	signOut   bool // and in again, the files listed one by one
	buttons   bool // Put Back and Trash Too, at any time
	off       bool // the sync off for a while, changes going on
	late      bool // conflicts that show late, and not on every Mac
	whole     bool // times by the second on the other Macs
	lag       bool // iCloud says it sent a file, meaning the text before
	errs      bool // reading and writing fail now and then
	deleteWin bool // a deletion may win over a newer text
}

type more struct {
	*simWorld
	may
	odds []*moreMac
	// away is what the folder had when it went.
	away map[string]simVersion
	gone bool                 // it went, once
	late map[string]time.Time // until when no Mac sees a file's conflicts
	seer map[string]int       // the one Mac that sees them
}

type moreMac struct {
	*odd
	w     *more
	i     int
	off   bool
	wrote map[string]time.Time
}

func newMore(t testing.TB, seed int64, macs int, y may) *more {
	w := &more{simWorld: newWorld(t, seed, macs), may: y, late: map[string]time.Time{}, seer: map[string]int{}}
	w.rnd = rand.New(rand.NewSource(seed ^ 0x5eed))
	for i, m := range w.macs {
		o := &moreMac{odd: &odd{simMac: m, state: filepath.Join(t.TempDir(), "state.json")}, w: w, i: i, wrote: map[string]time.Time{}}
		o.begin()
		w.odds = append(w.odds, o)
	}
	return w
}

func (o *moreMac) begin() {
	o.s = New(Options{Local: o, Cloud: o, File: o.state, Now: func() time.Time { return o.w.now.Add(o.drift) }})
	o.s.load()
	if len(o.s.st.Notes) == 0 {
		o.s.st.Device = "mac-" + o.name // a seed is the same each time
	}
}

func (o *moreMac) List(sub string) ([]Item, error) {
	items, err := o.simMac.List(sub)
	for i := range items {
		it := &items[i]
		name := it.Name
		if sub != "" {
			name = sub + "/" + name
		}
		if o.w.may.late && it.Conflicts {
			if _, ok := o.w.late[name]; !ok {
				o.w.late[name] = o.w.now.Add(time.Duration(o.w.rnd.Intn(90)) * time.Second)
				o.w.seer[name] = o.w.rnd.Intn(len(o.w.odds) + 1) // the last, all
			}
			it.Conflicts = !o.w.now.Before(o.w.late[name]) && (o.w.seer[name] == o.i || o.w.seer[name] == len(o.w.odds))
		}
		if o.w.lag && !it.Sent && o.files[name].base != 0 && o.w.now.Sub(o.wrote[name]) < 8*time.Second {
			it.Sent = true
		}
	}
	return items, err
}

func (o *moreMac) fails() error {
	if o.w.errs && o.w.rnd.Intn(25) == 0 {
		return errors.New("fails now and then")
	}
	return nil
}

// spelled is the file's name as the Mac has it: composed or not is one.
func (o *moreMac) spelled(name string) string {
	if o.files[name] == nil {
		for other := range o.files {
			if norm.NFC.String(other) == norm.NFC.String(name) {
				return other
			}
		}
		for other := range o.w.files {
			if norm.NFC.String(other) == norm.NFC.String(name) {
				return other
			}
		}
	}
	return name
}

func (o *moreMac) Read(name string) ([]byte, time.Time, error) {
	if err := o.fails(); err != nil {
		return nil, time.Time{}, err
	}
	return o.simMac.Read(o.spelled(name))
}

func (o *moreMac) Write(name string, data []byte, mod time.Time, was []byte) error {
	if err := o.fails(); err != nil {
		return err
	}
	name = o.spelled(name)
	o.wrote[name] = o.w.now
	return o.simMac.Write(name, data, mod, was)
}

func (o *moreMac) Remove(name string, was []byte) error {
	return o.simMac.Remove(o.spelled(name), was)
}

// pass is a pass, looked at: a pause changes nothing.
func (o *moreMac) pass() (st Status, err error) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(crash); !ok {
				panic(r)
			}
			o.w.log("%s crashed", o.name)
			o.begin()
		}
	}()
	before := o.all()
	st, err = o.s.run()
	if st.State == Missing {
		if !maps.Equal(before, o.all()) {
			o.w.t.Errorf("%s changed notes, paused", o.name)
		}
		if st.Notes == 0 {
			o.w.t.Errorf("%s paused for no note", o.name)
		}
	}
	return st, err
}

func (o *moreMac) carry1() bool {
	w := o.w
	if w.deleteWin && o.online && o.drive {
		for _, name := range slices.Sorted(maps.Keys(o.files)) {
			f, v := o.files[name], w.files[name]
			if f.dirty && f.gone && f.base != 0 && f.base != v.n && !v.gone && w.rnd.Intn(2) == 0 {
				w.log("%s: delete of %s wins over %q", o.name, name, short(v.data))
				w.phoneDeletes(name)
				delete(o.files, name)
				return true
			}
		}
	}
	n := w.n
	did := o.carry()
	if w.whole && w.n != n {
		for name, v := range w.files {
			v.mod = v.mod.Truncate(time.Second)
			w.files[name] = v
		}
	}
	return did
}

var oddNames = []string{"Groceries.md", "Cafe\u0301.md", "Ünï 🎉.md", "a b  c.md", "-.md", "50% off & more.md",
	"2026-12-30-090000 2.md", "2026-12-30-090020 3.md", ".hidden.md", "loud.MD", "plain.txt", "$(x).md", "dots...md", "empty.md"}

// onPhone does something in the Files app.
func (w *more) onPhone() {
	var there []string
	for _, name := range slices.Sorted(maps.Keys(w.files)) {
		if v := w.files[name]; !v.gone && !strings.HasPrefix(name, metaDir) {
			there = append(there, name)
		}
	}
	w.now = w.now.Add(time.Microsecond)
	switch n := w.rnd.Intn(10); {
	case n < 5 && len(there) > 0:
		name := there[w.rnd.Intn(len(there))]
		if noteID(name) == "" || len(w.files[name].data) == 0 {
			return
		}
		w.phone(name, string(w.files[name].data)+w.token())
		w.log("iPhone wrote %s %q", name, short(w.files[name].data))
	case n < 7 && len(there) > 0:
		name := there[w.rnd.Intn(len(there))]
		for _, tok := range tokensOf(string(w.files[name].data)) {
			w.deleted[tok] = true
		}
		for _, v := range w.aside[name] { // its versions go with it
			for _, tok := range tokensOf(string(v.Data)) {
				w.deleted[tok] = true
			}
		}
		w.phoneDeletes(name)
		w.log("iPhone deleted %s", name)
	case n >= 7:
		name := oddNames[w.rnd.Intn(len(oddNames))]
		for other, v := range w.files {
			if norm.NFC.String(other) == norm.NFC.String(name) && !v.gone {
				return
			}
		}
		text := ""
		if name != "empty.md" {
			text = w.token()
			if noteID(name) == "" {
				w.deleted[text] = true // no note
			}
		}
		w.phone(name, text)
		w.log("iPhone added %s %q", name, text)
	}
}

// goes has the whole folder go, on all Macs at once.
func (w *more) goes() {
	w.away = map[string]simVersion{}
	for name, v := range w.files {
		if !v.gone {
			w.away[name] = v
		}
	}
	for _, o := range w.odds {
		n := 0
		for id, r := range o.s.st.Notes {
			if r.Base != "" && o.read(id) != "" && w.away[id+".md"].n != 0 {
				n++
			}
		}
		if n < 8 { // so few may be taken for deleted
			w.away = nil
			return
		}
	}
	w.gone = true
	w.log("the folder goes")
	for _, name := range slices.Sorted(maps.Keys(w.away)) {
		w.phoneDeletes(name)
		for _, o := range w.odds {
			if f := o.files[name]; f != nil && !f.dirty {
				delete(o.files, name)
			}
		}
	}
	for _, o := range w.odds {
		o.folder = len(o.files) > 0
	}
}

func (w *more) comesBack() {
	w.log("the folder is back")
	for _, name := range slices.Sorted(maps.Keys(w.away)) {
		if w.files[name].gone {
			w.n++
			w.files[name] = simVersion{data: w.away[name].data, mod: w.away[name].mod, n: w.n}
		}
	}
	w.away = nil
}

func (o *moreMac) click() {
	if len(o.s.missing) == 0 {
		return
	}
	if o.w.rnd.Intn(3) > 0 {
		o.w.log("%s: Put Back, %d", o.name, len(o.s.missing))
		o.do(putBack)
		return
	}
	o.w.log("%s: Trash Too, %d", o.name, len(o.s.missing))
	for _, id := range o.s.missing {
		for _, tok := range tokensOf(o.read(id)) {
			o.w.deleted[tok] = true
		}
	}
	o.do(trashToo)
}

func (o *moreMac) do(t todo) {
	crashIn := o.crashIn
	o.crashIn = 0
	o.s.do(t)
	o.crashIn = crashIn
}

func (w *more) act() {
	o := w.odds[w.rnd.Intn(len(w.odds))]
	m := o.simMac
	ids := m.ids()
	pick := func() string { return ids[w.rnd.Intn(len(ids))] }
	w.now = w.now.Add(time.Duration(w.rnd.Intn(4000)) * time.Millisecond)
	switch n := w.rnd.Intn(1000); {
	case n < 50:
		m.newNote()
	case n < 130 && len(ids) > 0:
		m.edit(pick())
	case n < 170 && len(ids) > 0:
		m.typeIn(pick())
	case n < 220 && len(m.typing) > 0:
		m.saveTyped(slices.Sorted(maps.Keys(m.typing))[0])
	case n < 235 && len(ids) > 0:
		m.delete(pick())
	case n < 255 && len(ids) > 0:
		m.togglePin(pick())
	case n < 275:
		m.online = !m.online
		w.log("%s online %v", m.name, m.online)
	case n < 290:
		for _, f := range m.files {
			if !f.dirty && w.rnd.Intn(2) == 0 {
				f.here = false
			}
		}
	case n < 305:
		m.crashIn = 1 + w.rnd.Intn(30)
	case n < 345 && w.iPhone:
		w.onPhone()
	case n < 353 && w.vanish && !w.gone:
		w.goes()
	case n < 375 && w.away != nil:
		w.comesBack()
	case n < 385 && w.signOut:
		if m.drive = !m.drive; !m.drive {
			// The Mac's copy goes, with what it had not sent.
			m.files, m.settled = map[string]*simFile{}, map[string]int{}
		} else {
			m.folder = true
		}
		w.log("%s signed in %v", m.name, m.drive)
	case n < 400 && w.buttons:
		o.click()
	case n < 415 && w.may.off:
		o.off = !o.off
		w.log("%s off %v", m.name, o.off)
	case n < 680:
		if !o.off {
			o.pass()
		}
	default:
		o.carry1()
	}
}

func (w *more) rest() bool {
	if w.away != nil && w.rnd.Intn(2) == 0 {
		w.comesBack()
	}
	w.errs = false
	for _, o := range w.odds {
		o.online, o.drive, o.folder, o.crashIn, o.off = true, true, true, 0, false
		for _, id := range slices.Sorted(maps.Keys(o.typing)) {
			o.saveTyped(id)
		}
	}
	for quiet, n := 0, 0; n < 600; n++ {
		w.now = w.now.Add(3 * time.Second)
		all := true
		for _, o := range w.odds {
			for o.carry1() {
				all = false
			}
			st, err := o.pass()
			if err != nil || st.State != Synced {
				all = false
			}
			if st.State == Missing && n%10 == 9 {
				o.w.log("%s: Put Back, at last", o.name)
				o.do(putBack)
			}
		}
		for _, at := range w.late {
			all = all && w.now.After(at)
		}
		if quiet++; !all {
			quiet = 0
		}
		if quiet >= 3 {
			return true
		}
	}
	for _, o := range w.odds {
		st, err := o.pass()
		w.t.Logf("%s ends with %v, %v", o.name, st, err)
	}
	return false
}

func composed(all map[string]string) map[string]string {
	out := map[string]string{}
	for id, text := range all {
		if text != "" {
			out[norm.NFC.String(id)] = text
		}
	}
	return out
}

func (w *more) check() {
	t := w.t
	t.Helper()
	cloud := map[string]string{}
	for name, v := range w.files {
		if id := noteID(name); !v.gone && id != "" && !strings.HasPrefix(name, metaDir) {
			cloud[id] = string(v.data)
		}
	}
	there := map[string]bool{}
	for _, o := range w.odds {
		if all := composed(o.all()); !maps.Equal(all, composed(cloud)) {
			t.Errorf("%s has\n%v\niCloud has\n%v", o.name, all, cloud)
		}
		if !slices.Equal(o.pinned, w.odds[0].pinned) {
			t.Errorf("%s pinned %v, A %v", o.name, o.pinned, w.odds[0].pinned)
		}
		for _, text := range o.all() {
			for _, tok := range tokensOf(text) {
				there[tok] = true
			}
		}
	}
	// A version put aside goes with a file deleted before any Mac saw it.
	unseen := map[string]bool{}
	for name, all := range w.aside {
		for _, v := range all {
			for _, tok := range tokensOf(string(v.Data)) {
				unseen[tok] = unseen[tok] || w.files[name].gone
			}
		}
	}
	for i := range w.tokens {
		tok := fmt.Sprintf("<%d>", i+1)
		if there[tok] || w.deleted[tok] {
			continue
		}
		if unseen[tok] && w.may.late {
			t.Logf("%s went with a file deleted", tok)
			continue
		}
		where := "nowhere"
		for _, o := range w.odds {
			for text := range o.trash {
				if strings.Contains(text, tok) {
					where = "in the Trash of " + o.name
				}
			}
		}
		t.Errorf("%s is lost: %s", tok, where)
	}
}

// Whatever else happens, no text is lost, all Macs end with the same
// notes, and a pause changes nothing. GOCAST_SYNC_MORE is the seeds
// ("1000-5000"), GOCAST_SYNC_MAY what may happen ("iPhone,late"; else each
// seed has its own).
func TestReviewAnyOrder(t *testing.T) {
	first, seeds := 0, 200
	if v := os.Getenv("GOCAST_SYNC_MORE"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := int64(first); seed < int64(seeds); seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(seed))
			has := func(name string) bool {
				if v := os.Getenv("GOCAST_SYNC_MAY"); v != "" {
					return slices.Contains(strings.Split(v, ","), name)
				}
				return name != "deleteWin" && r.Intn(3) == 0 // that one is known to lose
			}
			y := may{has("iPhone"), has("vanish"), has("signOut"), has("buttons"), has("off"), has("late"),
				has("whole"), has("lag"), has("errs"), has("deleteWin")}
			w := newMore(t, seed, 2+int(seed%2), y)
			w.strays = seed%3 == 0
			for range 500 {
				w.act()
			}
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			if t.Failed() {
				t.Logf("%+v", y)
				w.dump()
			}
		})
	}
}
