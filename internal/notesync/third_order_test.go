package notesync

import (
	"fmt"
	"math/rand"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// The random runs of sim_test.go and order_test.go only ever add to a note's
// end. Here the iPhone rewrites as well: it takes lines out, changes their
// order, saves over a note from an older text it had, and rewords a line. A
// Mac's user takes lines out too: those alone need not be found.
type rewriter struct {
	*more
	r   *rand.Rand
	old map[string][]string // texts each file had
}

func (w *rewriter) drop(tok string) { w.deleted[tok] = true }

func (w *rewriter) there() (names []string) {
	for name, v := range w.files {
		if !v.gone && !strings.HasPrefix(name, metaDir) && noteID(name) != "" && len(v.data) > 0 {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

func (w *rewriter) phoneRewrites() {
	names := w.there()
	if len(names) == 0 {
		return
	}
	w.now = w.now.Add(time.Microsecond)
	name := names[w.r.Intn(len(names))]
	text := string(w.files[name].data)
	w.old[name] = append(w.old[name], text)
	lines := strings.Split(text, "\n")
	switch w.r.Intn(4) {
	case 0: // a line out
		i := w.r.Intn(len(lines))
		lines = slices.Delete(lines, i, i+1)
	case 1:
		w.r.Shuffle(len(lines), func(i, j int) { lines[i], lines[j] = lines[j], lines[i] })
	case 2: // an app that had an older text of it saves that
		had := w.old[name]
		lines = strings.Split(had[w.r.Intn(len(had))], "\n")
		tok := w.token()
		w.unread[tok] = true
		lines = append(lines, tok)
	case 3: // reworded
		i := w.r.Intn(len(lines))
		tok := w.token()
		w.unread[tok] = true
		lines[i] = "reworded " + tok
	}
	now := strings.Join(lines, "\n")
	if strings.TrimSpace(now) == "" {
		return
	}
	for _, tok := range tokensOf(text) {
		if w.by[tok] == nil && !strings.Contains(now, tok) {
			w.drop(tok) // the iPhone's own
		}
	}
	w.phone(name, now)
	w.log("iPhone rewrote %s %q", name, now)
}

func (w *rewriter) macRewrites() {
	o := w.odds[w.r.Intn(len(w.odds))]
	ids := o.ids()
	if len(ids) == 0 {
		return
	}
	id := ids[w.r.Intn(len(ids))]
	if _, ok := o.typing[id]; ok {
		return
	}
	text := o.read(id)
	lines := strings.Split(text, "\n")
	if len(lines) < 2 {
		return
	}
	i := w.r.Intn(len(lines))
	for _, tok := range tokensOf(lines[i]) {
		w.drop(tok)
	}
	o.write(id, strings.Join(slices.Delete(lines, i, i+1), "\n"))
}

func TestThirdAnyOrderRewriting(t *testing.T) {
	first, seeds := 0, 60
	if v := os.Getenv("GOCAST_SYNC_THIRD"); v != "" {
		if n, _ := fmt.Sscanf(v, "%d-%d", &first, &seeds); n != 2 {
			t.Fatal(v)
		}
	}
	macToo := os.Getenv("GOCAST_SYNC_MACTOO") != ""
	var all tallies
	all.print(t)
	var mu sync.Mutex
	most := 0
	for seed := int64(first); seed < int64(seeds); seed++ {
		t.Run(fmt.Sprint(seed), func(t *testing.T) {
			t.Parallel()
			r := rand.New(rand.NewSource(seed))
			has := func() bool { return r.Intn(3) == 0 }
			y := may{iPhone: true, vanish: false, signOut: has(), buttons: has(), off: has(), late: has(),
				whole: has(), lag: has(), errs: has(), deleteWin: has(), asideGone: has()}
			w := &rewriter{newMore(t, seed, 1+int(seed%3), y), r, map[string][]string{}}
			w.strays = seed%3 == 0
			w.lines = true
			for range 500 {
				w.act()
				if r.Intn(20) == 0 {
					w.phoneRewrites()
				}
				if macToo && r.Intn(40) == 0 {
					w.macRewrites()
				}
			}
			if !w.rest() {
				t.Error("it never came to rest")
			}
			w.check()
			all.add(w.found)
			mu.Lock()
			for _, o := range w.odds {
				most = max(most, o.late)
			}
			mu.Unlock()
			if t.Failed() {
				t.Logf("%+v", y)
				w.dump()
			}
		})
	}
}
