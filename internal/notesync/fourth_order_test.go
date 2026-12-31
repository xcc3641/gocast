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

// Random runs that hold the sync to the rules as they are: a few notes,
// written here and rewritten on the iPhone over and over, deleted in every way
// and put back from the Trash, which fails for a while now and then; the sync
// off for a while, and Gocast quitting at any step.

// strict is a Mac that looks at each text the sync takes away as it does.
type strict struct {
	*moreMac
	had  map[string]bool // the texts its notes had
	went map[string]int  // how often a note went, by its first name
	made map[string]int  // how often a file with what it lost went to the Trash
}

// kept checks rule 1: was is kept on the disk, and known there.
func (h *strict) kept(what, id string, was []byte) {
	if len(was) == 0 {
		return
	}
	data, err := os.ReadFile(h.s.keptPath(notes.Sum(was)))
	if err != nil || string(data) != string(was) {
		h.w.t.Errorf("%s %s: %q is not kept: %v", what, id, was, err)
	}
	var st state
	if data, err := os.ReadFile(h.state); err != nil || json.Unmarshal(data, &st) != nil {
		h.w.t.Errorf("%s: no state: %v", what, err)
	}
	if !slices.ContainsFunc(st.Kept, func(k *keptText) bool { return k.Sum == notes.Sum(was) }) {
		h.w.t.Errorf("%s %s: %q is not in the state", what, id, was)
	}
}

func (h *strict) Put(id string, md []byte, mod time.Time, was []byte) error {
	h.kept("put over", id, was)
	h.had[string(md)] = true
	return h.moreMac.Put(id, md, mod, was)
}

func (h *strict) Trash(id string, was []byte) error {
	h.kept("trash", id, was)
	made := slices.ContainsFunc(h.s.st.Kept, func(k *keptText) bool { return k.As == id })
	n := len(h.thrown)
	defer func() { // a crash as well
		if len(h.thrown) == n {
			return
		}
		if made {
			of, _, _ := strings.Cut(id, "-replaced")
			h.made[of]++
		} else {
			h.went[notes.CopyOf(id)]++
		}
	}()
	return h.moreMac.Trash(id, was)
}

func (h *strict) Merge(id, to string, was []byte) error {
	h.kept("merge", id, was)
	h.went[notes.CopyOf(id)]++
	return h.moreMac.Merge(id, to, was)
}

// over checks that a text gone from iCloud Drive is kept, or was a note's
// here, which the user wrote over or deleted.
func (h *strict) over(what, name string, was []byte) {
	if !strings.HasPrefix(name, metaDir) && len(was) > 0 && !h.had[string(was)] {
		h.kept(what, name, was)
	}
}

func (h *strict) Write(name string, data []byte, mod time.Time, was []byte) error {
	h.over("iCloud write over", name, was)
	return h.moreMac.Write(name, data, mod, was)
}

func (h *strict) Remove(name string, was []byte) error {
	h.over("iCloud remove", name, was)
	return h.moreMac.Remove(name, was)
}

// thrownAs are the name and the text of what went to the Trash (simMac.throw).
func thrownAs(v string) (id, text string) {
	n := 0
	for _, name := range oddNames { // some have spaces
		if of := noteID(name); strings.HasPrefix(v, of) {
			n = max(n, len(of))
		}
	}
	i := n + strings.Index(v[n:], " ")
	return v[:i], v[i+1:]
}

// putsBack is Put Back on something in the Trash.
func (h *strict) putsBack() {
	if len(h.thrown) == 0 {
		return
	}
	i := h.w.rnd.Intn(len(h.thrown))
	id, text := thrownAs(h.thrown[i])
	if h.read(id) != "" || text == "" {
		return
	}
	h.w.log("%s puts back %s %q", h.name, id, text)
	h.write(id, text)
	h.thrown = slices.Delete(h.thrown, i, i+1)
	if of, _, made := strings.Cut(id, "-replaced"); made && h.made[of] > 0 {
		h.made[of]-- // no longer there: it may go once more
	}
	if h.times(text) == 0 {
		delete(h.trash, text)
	}
}

func (w *rewriter) strictly(all []*strict) {
	for _, h := range all { // each start of Gocast has a new sync
		h.s.local, h.s.cloud, h.s.o.Local, h.s.o.Cloud = h, h, h, h
		h.s.o.Replaced = headed
		for _, text := range h.all() {
			h.had[text] = true
		}
	}
}

func TestFourthAnyOrder(t *testing.T) {
	first, seeds := 0, 60
	if v := os.Getenv("GOCAST_SYNC_FOURTH"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := first; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w := &rewriter{newMore(t, int64(seed), 1+seed%2, may{iPhone: seed%4 == 0, late: seed%3 == 0, errs: seed%5 == 0,
				off: seed%2 == 0, asideGone: seed%7 == 0}), rand.New(rand.NewSource(int64(seed))), map[string][]string{}}
			w.lines = true
			var all []*strict
			for _, o := range w.odds {
				all = append(all, &strict{moreMac: o, had: map[string]bool{}, went: map[string]int{}, made: map[string]int{}})
			}
			w.strictly(all)
			for range 3 {
				w.now = w.now.Add(time.Minute)
				w.macs[0].newNote()
			}
			for range 700 {
				w.strictly(all)
				h := all[w.r.Intn(len(all))]
				ids := h.ids()
				switch n := w.r.Intn(100); {
				case n < 12:
					w.phoneRewrites()
				case n < 20 && len(ids) > 0: // a line or two typed
					id := ids[w.r.Intn(len(ids))]
					if _, ok := h.typing[id]; !ok {
						text := h.read(id)
						for range 1 + w.r.Intn(3) {
							text += "\n" + h.token()
						}
						h.write(id, text)
					}
				case n < 23:
					h.putsBack()
				case n < 24:
					if h.trashErr = nil; w.r.Intn(2) == 0 {
						h.trashErr = errors.New("no Trash for now")
					}
				case n < 28 && h.off:
					func() {
						defer func() {
							if r := recover(); r != nil {
								if _, ok := r.(crash); !ok {
									panic(r)
								}
								h.begin()
							}
						}()
						h.s.trashDeleted()
					}()
				default:
					gone := map[*strict][]string{}
					for _, h := range all {
						gone[h] = slices.Clone(h.thrown)
					}
					before := map[*strict]int{}
					for _, h := range all {
						for _, n := range h.went {
							before[h] += n
						}
						for _, n := range h.made {
							before[h] += n
						}
					}
					w.act()
					for _, h := range all { // by the user, not through the sync
						now := 0
						for _, n := range h.went {
							now += n
						}
						for _, n := range h.made {
							now += n
						}
						if now == before[h] && len(h.thrown) > len(gone[h]) {
							id, _ := thrownAs(h.thrown[len(h.thrown)-1])
							of, _, _ := strings.Cut(id, "-replaced")
							h.went[notes.CopyOf(of)]++
						}
					}
				}
			}
			for _, h := range all {
				h.trashErr = nil
			}
			w.strictly(all)
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			for _, h := range all {
				for _, k := range h.s.st.Kept {
					if k.As != "" {
						t.Errorf("%s: %s never went to the Trash", h.name, k.As)
					}
				}
				for of, n := range h.made {
					// One deleted in Finder with the sync off has a second, with the
					// note itself, once it is on.
					if n > h.went[of] && !w.may.off {
						t.Errorf("%s: %d files for %s, which went %d times", h.name, n, of, h.went[of])
					}
				}
			}
			for i := range w.tokens {
				tok := fmt.Sprintf("<%d>", i+1)
				by := w.by[tok]
				if by == nil || w.deleted[tok] || by.hasKept(tok, true) {
					continue
				}
				found := slices.ContainsFunc(by.thrown, func(v string) bool { return strings.Contains(v, tok) })
				for _, text := range by.all() {
					found = found || strings.Contains(text, tok)
				}
				if !found {
					t.Errorf("%s, typed on %s, is in no note and not in its Trash", tok, by.name)
				}
			}
			if t.Failed() {
				w.dump()
			}
		})
	}
}

// One note, lines typed in it here and taken out on the iPhone, a few at a
// time, for days, with older texts coming again, the note deleted and put
// back: once it is deleted for good each line typed here is in the Trash, and
// each deletion puts one file there at most beside the note.
func TestFourthLinesTakenOut(t *testing.T) {
	first, seeds := 0, 200
	if v := os.Getenv("GOCAST_SYNC_LINES"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	for seed := first; seed < seeds; seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			w, b := shopping(t)
			r := rand.New(rand.NewSource(int64(seed)))
			var typed, had []string
			said := []string{fmt.Sprint(b.all())}
			gone := func() {
				w.settleDown()
				before := len(b.thrown)
				if b.trashErr = nil; r.Intn(4) == 0 {
					b.trashErr = errors.New("no Trash for now")
				}
				if how := r.Intn(3); how == 0 {
					w.now = w.now.Add(time.Minute)
					w.phoneDeletes(keptNote + ".md")
				} else {
					w.deletes(b)
				}
				if r.Intn(3) == 0 {
					b.crash(1 + r.Intn(12))
					b.s.o.Replaced = headed
				}
				w.turns(40)
				b.trashErr = nil
				w.turns(40)
				if n := len(b.thrown) - before; n > 2 {
					t.Errorf("%d files in the Trash for one deletion", n)
				}
			}
			for range 3 + r.Intn(12) {
				text := b.read(keptNote)
				if text == "" {
					text = "Shopping"
				}
				lines := strings.Split(text, "\n")
				switch n := r.Intn(10); {
				case n < 4:
					for range 1 + r.Intn(4) {
						line := fmt.Sprintf("thing <%d>", len(typed))
						typed = append(typed, line)
						lines = append(lines, line)
					}
					w.typed(b, strings.Join(lines, "\n"))
				case n < 8:
					for range 1 + r.Intn(3) {
						if len(lines) > 1 {
							i := 1 + r.Intn(len(lines)-1)
							lines = slices.Delete(lines, i, i+1)
						}
					}
					w.elsewhere(b, strings.Join(lines, "\n"))
					w.turns(5)
				case n < 9 && len(had) > 0: // an app with an older text of it
					w.elsewhere(b, had[r.Intn(len(had))]+fmt.Sprintf("\nelsewhere %d", len(said)))
					w.turns(5)
				case b.read(keptNote) != "":
					gone()
				}
				had = append(had, b.read(keptNote))
				said = append(said, fmt.Sprintf("%q", b.read(keptNote)))
			}
			if b.read(keptNote) != "" {
				gone()
			}
			for _, line := range typed {
				if !b.inTrash(line) && !slices.ContainsFunc(b.ids(), func(id string) bool { return strings.Contains(b.read(id), line) }) {
					t.Errorf("%q, typed here, is in no note and not in the Trash", line)
				}
			}
			if t.Failed() {
				t.Logf("the note:\n%s\nin the Trash:\n%q\nnotes: %v", strings.Join(said, "\n"), b.thrown, b.all())
			}
		})
	}
}
