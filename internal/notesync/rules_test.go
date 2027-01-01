package notesync

import (
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	"gocast/internal/notes"
)

// settleDown has everything come to rest, and checks it.
func (w *simWorld) settleDown() {
	w.t.Helper()
	if !w.rest() {
		w.t.Error("it never came to rest")
	}
	w.check()
	if w.t.Failed() {
		w.dump()
		w.t.FailNow()
	}
}

func do(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (m *simMac) want(notes map[string]string) {
	m.w.t.Helper()
	if !maps.Equal(m.all(), notes) {
		m.w.dump()
		m.w.t.Fatalf("%s has\n%v\nwant\n%v", m.name, m.all(), notes)
	}
}

func (m *simMac) wantKept(n int) {
	m.w.t.Helper()
	if len(m.kept) != n {
		m.w.t.Fatalf("%s said %q", m.name, m.kept)
	}
}

func (m *simMac) wantStatus(st Status) {
	m.w.t.Helper()
	if got, err := m.sync(); got != st || err != nil {
		m.w.t.Fatalf("%s: %v, %v, want %v", m.name, got, err, st)
	}
}

// some is n notes, on the first Mac.
func (w *simWorld) some(n int) []string {
	var ids []string
	for i := range n {
		id := fmt.Sprintf("2026-01-01-%06d", i)
		w.macs[0].write(id, w.macs[0].token())
		ids = append(ids, id)
	}
	return ids
}

// One change at a time, seen everywhere before the next, never makes a
// note of its own.
func TestOneAtATime(t *testing.T) {
	t.Parallel()
	first, seeds := someSeeds(t, "GOCAST_SYNC_ONE", 20)
	for seed := int64(first); seed < int64(seeds); seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, seed, 2)
			for range 25 {
				m := w.macs[w.rnd.Intn(2)]
				w.now = w.now.Add(time.Minute)
				ids := m.ids()
				if n := w.rnd.Intn(6); n < 2 || len(ids) == 0 {
					m.newNote()
				} else if id := ids[w.rnd.Intn(len(ids))]; n < 4 {
					m.edit(id)
				} else if n < 5 {
					m.togglePin(id)
				} else {
					m.delete(id)
				}
				count := len(m.ids())
				w.settleDown()
				if len(m.ids()) != count {
					w.dump()
					t.Fatalf("%d notes, were %d", len(m.ids()), count)
				}
			}
			w.macs[0].wantKept(0)
			w.macs[1].wantKept(0)
		})
	}
}

func TestChangedOnBoth(t *testing.T) {
	for _, strays := range []bool{false, true} {
		w := newWorld(t, 1, 2)
		w.strays = strays
		a, b := w.macs[0], w.macs[1]
		id := w.some(1)[0]
		w.settleDown()
		a.online, b.online = false, false
		w.now = w.now.Add(time.Minute)
		a.edit(id)
		w.now = w.now.Add(time.Minute)
		b.edit(id)
		older, newer := a.read(id), b.read(id)
		for range 5 {
			w.now = w.now.Add(time.Minute)
			a.sync()
			b.sync()
		}
		w.settleDown()
		want := map[string]string{id: newer, notes.CopyID(id, []byte(older)): older}
		a.want(want)
		b.want(want)
		a.wantKept(1)
		b.wantKept(1)
	}
}

func TestDeletedHereChangedThere(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	a.online, b.online = false, false
	a.delete(id)
	b.edit(id)
	text := b.read(id)
	a.sync()
	b.sync()
	w.settleDown()
	a.want(map[string]string{id: text})
}

// Notes deleted in Gocast go on every Mac, however many: into the Trash.
func TestManyDeleted(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(30)
	w.settleDown()
	for _, id := range ids[:25] {
		w.now = w.now.Add(time.Second)
		text := a.read(id)
		a.remove(id)
		a.s.Deleted(id)
		w.deleted[text] = true
	}
	for range 200 {
		w.now = w.now.Add(time.Second)
		a.sync()
		a.carry()
		b.carry()
		if st, _ := b.sync(); st.State == Missing {
			t.Fatal("taken for something gone wrong")
		}
	}
	w.settleDown()
	if len(b.ids()) != 5 || len(b.trash) != 25 {
		t.Errorf("%d notes, %d in the Trash", len(b.ids()), len(b.trash))
	}
	// Put back from the Trash on one, it is back on both, and stays.
	b.write(ids[0], "<1>")
	w.settleDown()
	if a.read(ids[0]) != "<1>" {
		t.Error("not back")
	}
}

// A note deleted in the Files app of an iPhone goes too, after a while.
func TestDeletedInFiles(t *testing.T) {
	w := newWorld(t, 1, 2)
	ids := w.some(5)
	w.settleDown()
	w.n++
	w.files[ids[0]+".md"] = simVersion{gone: true, n: w.n}
	w.deleted["<1>"] = true
	w.settleDown()
	for _, m := range w.macs {
		if len(m.ids()) != 4 || !m.trash["<1>"] {
			t.Errorf("%s has %v, in the Trash %v", m.name, m.ids(), m.trash)
		}
	}
}

func (w *simWorld) lose(ids []string) {
	for _, id := range ids {
		w.n++
		w.files[id+".md"] = simVersion{gone: true, n: w.n}
	}
}

func TestMissing(t *testing.T) {
	for _, back := range []bool{true, false} {
		w := newWorld(t, 1, 2)
		a, b := w.macs[0], w.macs[1]
		ids := w.some(10)
		w.settleDown()
		w.lose(ids[:4])
		a.wantStatus(Status{State: Synced})
		for a.carry() {
		}
		a.wantStatus(Status{State: Syncing}) // it may be a deletion on its way
		w.now = w.now.Add(time.Minute)
		a.wantStatus(Status{State: Missing, Notes: 4})
		// One back by itself, the others are asked about all the same;
		// and after Gocast was quit.
		w.n++
		w.files[ids[3]+".md"] = simVersion{data: []byte("<4>"), mod: w.now, n: w.n}
		a.carry()
		a.start()
		a.wantStatus(Status{State: Missing, Notes: 3})
		if len(a.ids()) != 10 {
			t.Fatal(a.ids())
		}
		if back {
			a.s.do(putBack)
			w.settleDown()
			if len(a.ids()) != 10 || len(b.ids()) != 10 {
				t.Errorf("put back: %d, %d", len(a.ids()), len(b.ids()))
			}
			continue
		}
		a.s.do(trashToo)
		w.deleted["<1>"], w.deleted["<2>"], w.deleted["<3>"] = true, true, true
		for b.carry() {
		}
		b.sync()
		w.now = w.now.Add(time.Minute)
		b.wantStatus(Status{State: Missing, Notes: 3}) // asked there as well
		b.s.do(trashToo)
		w.settleDown()
		if len(a.ids()) != 7 || len(a.trash) != 3 || len(b.trash) != 3 {
			t.Errorf("%d, in the Trash %v and %v", len(a.ids()), a.trash, b.trash)
		}
	}
}

func TestWholeFolderGone(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(2)
	w.settleDown()
	for name := range w.files {
		w.n++
		w.files[name] = simVersion{gone: true, n: w.n}
	}
	for _, m := range w.macs {
		for m.carry() {
		}
		m.folder = false
	}
	a.wantStatus(Status{State: Missing, Notes: 2})
	b.wantStatus(Status{State: Missing, Notes: 2})
	a.write("2026-02-01-000000", w.token())
	a.edit(ids[0])
	a.wantStatus(Status{State: Missing, Notes: 2})
	a.s.do(putBack)
	b.s.do(putBack)
	w.settleDown()
	if len(b.ids()) != 4 { // b's text of the one edited is another
		t.Errorf("%v", b.all())
	}
}

// Not signed in, nothing is taken for deleted; signed in again, the files
// come one by one.
func TestSignedOut(t *testing.T) {
	w := newWorld(t, 1, 2)
	a := w.macs[0]
	w.some(8)
	w.settleDown()
	files := a.files
	a.drive, a.files, a.folder = false, map[string]*simFile{}, false
	if _, err := a.sync(); err != ErrNoDrive {
		t.Fatal(err)
	}
	a.drive, a.folder = true, true
	for _, name := range slices.Sorted(maps.Keys(files)) {
		w.now = w.now.Add(15 * time.Second)
		if st, _ := a.sync(); st.State == Synced {
			t.Fatal("synced, with files missing")
		}
		a.files[name] = files[name]
		a.files[name].here = false
	}
	if len(a.trash) != 0 {
		t.Errorf("in the Trash: %v", a.trash)
	}
	w.settleDown()
	if len(a.ids()) != 8 {
		t.Error(a.ids())
	}
}

// Both have notes the first time: put together, those of one text once.
func TestFirstTime(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	a.write("2026-01-01-100000", "same")
	a.write("2026-01-01-100001", "a's")
	a.write("2026-01-01-100002", "a's text")
	a.pinned = []string{"2026-01-01-100000"}
	b.write("2026-01-01-200000", "same")
	b.write("2026-01-01-200001", "b's")
	b.write("2026-01-01-100002", "b's text")
	b.pinned = []string{"2026-01-01-200001", "2026-01-01-200000"}
	for range 20 {
		w.now = w.now.Add(5 * time.Second)
		a.sync()
		a.carry()
	}
	// Fetched on b, but for the texts.
	for b.carry() {
	}
	for _, f := range b.files {
		f.here = false
	}
	w.settleDown()
	copyID := notes.CopyID("2026-01-01-100002", []byte("a's text"))
	b.want(map[string]string{"2026-01-01-100000": "same", "2026-01-01-100001": "a's", "2026-01-01-200001": "b's",
		"2026-01-01-100002": "b's text", copyID: "a's text"})
	if want := []string{"2026-01-01-100000", "2026-01-01-200001"}; !slices.Equal(b.pinned, want) {
		t.Errorf("pinned %v", b.pinned)
	}
	if len(b.trash) != 0 {
		t.Error(b.trash)
	}
}

// Off and on again, with changes on both sides meanwhile, makes no note
// twice.
func TestOffAndOn(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(6)
	a.pinned = slices.Clone(ids[:2])
	w.settleDown()
	a.edit(ids[0])
	b.edit(ids[1])
	b.delete(ids[2])
	for range 50 {
		w.now = w.now.Add(time.Second)
		b.sync()
		b.carry()
		a.carry() // iCloud goes on, Gocast does not look
	}
	a.start()
	w.settleDown()
	if len(a.ids()) != 5 || len(a.kept)+len(b.kept) != 0 || !slices.Equal(a.pinned, ids[:2]) {
		t.Errorf("%v, kept %v, pinned %v", a.all(), a.kept, a.pinned)
	}
	// Its state lost, neither.
	a.forgetState()
	w.settleDown()
	if len(a.ids()) != 5 || len(a.kept)+len(b.kept) != 0 || !slices.Equal(a.pinned, ids[:2]) {
		t.Errorf("state lost: %v, kept %v, pinned %v", a.all(), a.kept, a.pinned)
	}
}

// The folder of the notes gone here, the notes come back.
func TestLocalGone(t *testing.T) {
	w := newWorld(t, 1, 2)
	a := w.macs[0]
	ids := w.some(4)
	w.settleDown()
	for _, id := range ids {
		a.remove(id)
	}
	w.settleDown()
	if len(a.ids()) != 4 {
		t.Error(a.ids())
	}
}

// An empty file in iCloud is nothing, and gets the text again.
func TestEmptied(t *testing.T) {
	w := newWorld(t, 1, 2)
	id := w.some(1)[0]
	w.settleDown()
	w.n++
	w.files[id+".md"] = simVersion{mod: w.now, n: w.n}
	w.settleDown()
	w.macs[1].want(map[string]string{id: "<1>"})
	w.macs[0].wantKept(0)
}

// What is typed keeps its place in the note.
func TestWriting(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	id := w.some(1)[0]
	w.settleDown()
	a.edit(id)
	a.typeIn(id)
	w.now = w.now.Add(time.Minute)
	b.edit(id)
	theirs := b.read(id)
	for range 40 {
		w.now = w.now.Add(time.Second)
		b.sync()
		b.carry()
		a.sync()
		a.carry()
	}
	if got := a.read(id); got == theirs {
		t.Error("replaced while it was written")
	}
	w.settleDown()
}

// Five hundred notes the same on both sides are looked at in a moment.
func BenchmarkQuiet(b *testing.B) {
	w := newWorld(b, 1, 1)
	w.some(500)
	if !w.rest() {
		b.Fatal("no rest")
	}
	for b.Loop() {
		if st, err := w.macs[0].sync(); st.State != Synced || err != nil {
			b.Fatal(st, err)
		}
	}
}

// iCloud put aside the text of this Mac for one from an iPhone, which has
// no Gocast to keep either: this Mac does, though its text had been sent.
func TestPutAside(t *testing.T) {
	for _, theirsNewer := range []bool{true, false} {
		w := newWorld(t, 1, 1)
		a := w.macs[0]
		id := w.some(1)[0]
		w.settleDown()
		mine, mod := a.read(id), w.files[id+".md"].mod
		theirs, at := w.token(), mod.Add(time.Minute)
		if !theirsNewer {
			at = mod.Add(-time.Minute)
		}
		w.n++
		w.files[id+".md"] = simVersion{data: []byte(theirs), mod: at, n: w.n}
		w.aside[id+".md"] = []Version{{[]byte(mine), mod}}
		w.settleDown()
		a.wantKept(1)
		if theirsNewer && a.read(id) != theirs || !theirsNewer && a.read(id) != mine {
			t.Errorf("%v: %v", theirsNewer, a.all())
		}
	}
}

// Gocast quit just after it wrote a note to iCloud Drive: it knows its own
// text again.
func TestQuitAfterWriting(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	id := w.some(1)[0]
	w.settleDown()
	a.edit(id)
	for n := 1; a.files[id+".md"].dirty == false; n++ {
		a.crashIn = n
		a.sync()
	}
	a.crashIn = 0
	a.edit(id)
	w.settleDown()
	a.wantKept(0)
}

// A note back from the Trash is one like any other: gone from iCloud with
// many, it is not taken for deleted.
func TestBackThenMissing(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	ids := w.some(4)
	w.settleDown()
	for _, id := range ids {
		text := a.read(id)
		a.remove(id)
		a.s.Deleted(id)
		if !w.rest() {
			t.Fatal("no rest")
		}
		b.write(id, text)
		w.settleDown()
	}
	w.lose(ids)
	for a.carry() || b.carry() {
	}
	a.sync()
	b.sync()
	w.now = w.now.Add(time.Minute)
	a.wantStatus(Status{State: Missing, Notes: 4})
	b.wantStatus(Status{State: Missing, Notes: 4})
}

// What was pinned or unpinned last counts, with a clock that is behind.
func TestPinsWithClockBehind(t *testing.T) {
	w := newWorld(t, 1, 2)
	a, b := w.macs[0], w.macs[1]
	b.drift = -time.Hour
	ids := w.some(3)
	a.pinned = slices.Clone(ids)
	w.settleDown()
	b.pinned = []string{ids[2], ids[0]}
	w.settleDown()
	if want := []string{ids[2], ids[0]}; !slices.Equal(a.pinned, want) {
		t.Errorf("%v, want %v", a.pinned, want)
	}
}
