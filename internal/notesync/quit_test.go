package notesync

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// Wherever Gocast quits in a pass, and again in the next, what was under way
// ends as it would have.
func TestQuitAnywhere(t *testing.T) {
	t.Parallel()
	const id = "2026-01-01-000000"
	name := id + ".md"
	for _, c := range []struct {
		what string
		// do is what happens on B before the pass, all being the same.
		do func(w *simWorld, a, b *odd)
		// want are the notes' texts on both in the end.
		want []string
	}{
		{"written here", func(w *simWorld, a, b *odd) { b.write(id, "new") }, []string{"new", "two", "three"}},
		{"written there", func(w *simWorld, a, b *odd) { w.phone(name, "new") }, []string{"new", "two", "three"}},
		{"deleted here", func(w *simWorld, a, b *odd) {
			b.remove(id)
			b.s.Deleted(id)
		}, []string{"two", "three"}},
		{"deleted in Finder", func(w *simWorld, a, b *odd) { b.remove(id) }, []string{"two", "three"}},
		{"deleted there", func(w *simWorld, a, b *odd) {
			w.phoneDeletes(name)
			b.carryAll()
			b.s.run()
			w.now = w.now.Add(time.Minute)
		}, []string{"two", "three"}},
		{"deleted on A", func(w *simWorld, a, b *odd) {
			a.remove(id)
			a.s.Deleted(id)
			a.settleAlone()
		}, []string{"two", "three"}},
		{"deleted on A, changed here", func(w *simWorld, a, b *odd) {
			b.write(id, "new")
			a.remove(id)
			a.s.Deleted(id)
			a.settleAlone()
		}, []string{"new", "two", "three"}},
		{"changed on both, there last", func(w *simWorld, a, b *odd) {
			b.write(id, "here")
			w.now = w.now.Add(time.Minute)
			w.phone(name, "there")
		}, []string{"here", "there", "two", "three"}},
		{"changed on both, here last", func(w *simWorld, a, b *odd) {
			w.phone(name, "there")
			w.now = w.now.Add(time.Minute)
			b.write(id, "here")
		}, []string{"here", "there", "two", "three"}},
		{"put aside", func(w *simWorld, a, b *odd) {
			w.aside[name] = []Version{{[]byte("older"), w.now.Add(-time.Hour)}, {[]byte("newer"), w.now}}
		}, []string{"one", "older", "newer", "two", "three"}},
		{"named after a note", func(w *simWorld, a, b *odd) { w.phone(id+" 2.md", "other") },
			[]string{"one", "other", "two", "three"}},
		{"in capitals", func(w *simWorld, a, b *odd) { b.write("Shopping", "new") }, []string{"new", "one", "two", "three"}},
	} {
		t.Run(c.what, func(t *testing.T) {
			t.Parallel()
			for n := 1; n < 60; n++ {
				for _, again := range []int{0, 3} {
					w := newWorld(t, 1, 2)
					a, b := oddly(w.macs[0]), oddly(w.macs[1])
					for i, text := range []string{"one", "two", "three"} {
						a.write("2026-01-01-00000"+itoa(i), text)
					}
					w.settleDown()
					w.now = w.now.Add(time.Minute)
					c.do(w, a, b)
					b.carryAll()
					b.download()
					if !b.crash(n) {
						return
					}
					if again > 0 {
						b.crash(again)
					}
					w.settleDown()
					var texts []string
					for _, text := range b.all() {
						texts = append(texts, text)
					}
					slices.Sort(texts)
					want := slices.Sorted(slices.Values(c.want))
					if !slices.Equal(texts, want) {
						w.dump()
						t.Fatalf("quit at step %d, then %d: %q, want %q", n, again, texts, want)
					}
				}
			}
			t.Error("it never ends")
		})
	}
}

// Trash Too and Put Back, clicked as Gocast quits, are either done or asked
// again.
func TestQuitAsClicked(t *testing.T) {
	for _, what := range []todo{putBack, trashToo} {
		for n := 1; n < 30; n++ {
			w := newWorld(t, 1, 1)
			a := oddly(w.macs[0])
			ids := w.some(5)
			w.settleDown()
			w.lose(ids[:4])
			w.turns(60)
			a.wantStatus(Status{State: Missing, Notes: 4})
			quit := func() (quit bool) {
				defer func() {
					a.crashIn = 0
					if r := recover(); r != nil {
						if _, ok := r.(crash); !ok {
							panic(r)
						}
						quit = true
						a.begin()
					}
				}()
				a.crashIn = n
				a.s.do(what)
				a.s.run()
				return false
			}()
			w.turns(60)
			for a.s.st.Paused {
				a.s.do(what)
				w.turns(60)
			}
			left := 5
			if what == trashToo {
				left = 1
			}
			if have := len(a.ids()) + len(a.trash); have != 5 || what == putBack && len(a.ids()) != left {
				w.dump()
				t.Fatalf("quit at step %d: %d notes here, %d in the Trash", n, len(a.ids()), len(a.trash))
			}
			if !quit {
				if len(a.ids()) != left {
					t.Errorf("%d notes, want %d", len(a.ids()), left)
				}
				break
			}
		}
	}
}

// The state and the other Mac's file of an earlier Gocast, which knows less
// of the notes and has their names in capitals, are read as they are meant.
func TestEarlierState(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	a.write("Shopping", "one")
	a.write("Done", "two")
	a.write("Edited", "three")
	w.settleDown()
	r := func(id string) string {
		c := w.files[id+".md"]
		return `"` + id + `":{"base":"` + a.s.st.Notes[key(id)].Base + `","stamp":{"size":` + itoa(len(c.data)) + `}}`
	}
	state := `{"device":"abc","merged":true,"pinned":["Shopping"],
		"mine":{"pins":{"Shopping":{"on":true,"at":"2026-12-30T08:00:00Z"}}},"notes":{` + r("Shopping") + "," + r("Done") + "," + r("Edited") + `}}`
	if err := os.WriteFile(a.state, []byte(state), 0o600); err != nil {
		t.Fatal(err)
	}
	a.pinned = []string{"Shopping"}
	done := a.s.st.Notes["done"].Base
	a.begin()
	if a.s.fresh {
		t.Fatal("the state is not read")
	}
	a.write("Edited", "three, edited")
	w.phone(metaDir+"/other.json", `{"deleted":{"Done":{"at":"2026-12-30T09:00:00Z","sum":"`+done+`"},
		"Edited":{"at":"2026-12-30T09:00:00Z","sum":"`+a.s.st.Notes["edited"].Base+`"}}}`)
	w.phoneDeletes("Done.md")
	w.phoneDeletes("Edited.md")
	w.turns(30)
	a.want(map[string]string{"Shopping": "one", "Edited": "three, edited"})
	if !slices.Equal(a.pinned, []string{"Shopping"}) || !a.trash["two"] {
		t.Errorf("pinned %v, in the Trash %v", a.pinned, a.trash)
	}
	if string(w.files["Edited.md"].data) != "three, edited" {
		t.Error("not sent back")
	}
}

// A note deleted while the sync is off goes from iCloud once it is on, and
// one deleted before the sync ever was on is nothing to note.
func TestDeletedWhileOff(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	a.s.Deleted("before")
	if _, err := os.Stat(a.state + deletedExt); err == nil {
		t.Error("noted, never having synced")
	}
	a.begin()
	ids := w.some(20)
	w.settleDown()
	for _, id := range ids[:15] {
		a.remove(id)
		a.s.Deleted(id)
	}
	a.begin()
	w.turns(30)
	if len(a.ids()) != 5 || !w.files[ids[0]+".md"].gone {
		t.Errorf("%d notes", len(a.ids()))
	}
	if left, _ := filepath.Glob(a.state + ".*"); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}

// A note back here just as its deletion goes to iCloud Drive stays there.
func TestBackAsItGoes(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := oddly(w.macs[0])
	id := w.some(2)[0]
	w.settleDown()
	a.remove(id)
	a.s.Deleted(id)
	a.writeErr = func(string) error { // its record goes first
		a.writeErr = nil
		a.write(id, "<1>")
		return nil
	}
	a.s.run()
	if a.files[id+".md"].gone {
		t.Error("removed")
	}
	w.settleDown()
	if len(a.ids()) != 2 {
		t.Error(a.all())
	}
}

// The folder is not made in iCloud Drive at once, nor without a network:
// another Mac's may still be to come.
func TestFolderNotMadeAtOnce(t *testing.T) {
	w := newWorld(t, 1, 1)
	a := w.macs[0]
	w.some(1)
	a.online = false
	a.wantStatus(Status{State: Offline})
	w.now = w.now.Add(time.Hour)
	a.wantStatus(Status{State: Offline})
	a.online = true
	a.wantStatus(Status{State: Syncing})
	w.now = w.now.Add(settleFor / 2)
	a.wantStatus(Status{State: Syncing})
	if a.folder {
		t.Fatal("made at once")
	}
	w.settleDown()
	if len(w.files) != 1 {
		t.Error(w.files)
	}
}

// Names the disk takes for one are one to the sync, and others are not.
func TestKey(t *testing.T) {
	for _, c := range []struct {
		a, b string
		same bool
	}{
		{"Shopping", "SHOPPING", true},
		{"Caf\u00e9", "cafe\u0301", true},
		{"Σίσυφος", "ΣΊΣΥΦΟΣ", true},
		{"straße", "STRAẞE", true},
		{"Shopping", "Shopping 2", false},
		{"cafe", "café", false},
		{"笔记", "筆記", false},
	} {
		if (key(c.a) == key(c.b)) != c.same || key(key(c.a)) != key(c.a) {
			t.Errorf("%q and %q: %q and %q", c.a, c.b, key(c.a), key(c.b))
		}
	}
}
