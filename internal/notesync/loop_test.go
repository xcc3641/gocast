package notesync

import (
	"bytes"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// askCloud is the simulated iCloud of a Mac, with a system in front that
// may ask, or say no.
type askCloud struct {
	*simMac
	ask chan error // answers Open, as long as it is not nil
	err error
	// bad is why iCloud does not take the first of the notes.
	bad error
}

func (c *askCloud) List(sub string) ([]Item, error) {
	items, err := c.simMac.List(sub)
	if c.bad != nil && sub == "" && len(items) > 0 {
		items[0].Err, items[0].Sent = c.bad, false
	}
	return items, err
}

func (c *askCloud) Open(create bool) error {
	if c.ask != nil {
		c.err = <-c.ask
		c.ask = nil
	}
	if c.err != nil {
		return c.err
	}
	return c.simMac.Open(create)
}

// running is a sync of one Mac that runs by itself, and what it said.
func running(t *testing.T) (*simWorld, *askCloud, *Sync, *[]State) {
	w := newWorld(t, 1, 1)
	m := w.macs[0]
	m.folder = true
	c := &askCloud{simMac: m}
	var said []State
	s := New(Options{Replaced: replaced, Local: m, Cloud: c, File: filepath.Join(m.dir, ".state.json"),
		Changed: func(st Status) { said = append(said, st.State) }})
	t.Cleanup(func() { s.quit(); synctest.Wait() })
	return w, c, s, &said
}

// after waits for d. The sync's lock, taken before and after, is what the
// simulated iCloud, used by both goroutines in turn, has no other of.
func after(s *Sync, d time.Duration) {
	s.Status()
	time.Sleep(d)
	synctest.Wait()
	s.Status()
}

// On, the sync goes from asking to synced, sees a change when told of it, and
// does nothing while off.
func TestLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, c, s, said := running(t)
		id := w.some(1)[0]
		c.ask = make(chan error)
		s.SetOn(true)
		after(s, 5*time.Second)
		if s.Status().State != Asking {
			t.Fatal(s.Status())
		}
		c.ask <- nil
		after(s, 5*time.Second)
		if s.Status().State != Syncing || c.files[id+".md"] == nil {
			t.Fatal(s.Status(), c.files)
		}
		c.carry()
		after(s, 30*time.Second)
		if s.Status().State != Synced {
			t.Fatal(s.Status())
		}
		if want := []State{Syncing, Asking, Syncing, Synced}; !slices.Equal(*said, want) {
			t.Errorf("said %v, want %v", *said, want)
		}

		// A change is seen when told of; off, no more.
		c.edit(id)
		s.poke()
		after(s, time.Second)
		if string(c.files[id+".md"].data) != "<1><2>" {
			t.Error("not written")
		}
		s.SetOn(false)
		if s.Status().State != Off {
			t.Error(s.Status())
		}
		c.edit(id)
		s.poke()
		after(s, time.Hour)
		if string(c.files[id+".md"].data) != "<1><2>" || s.Status().State != Off {
			t.Error("written while off", s.Status())
		}
		s.SetOn(true)
		after(s, 5*time.Second)
		if string(c.files[id+".md"].data) != "<1><2><3>" {
			t.Error("not written once on again")
		}
	})
}

// Turned off as the system asks, the sync writes nothing once it is answered.
func TestLoopTurnedOffWhileAsking(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, c, s, _ := running(t)
		w.some(1)
		c.ask = make(chan error)
		s.SetOn(true)
		after(s, 5*time.Second)
		s.SetOn(false)
		c.ask <- nil
		after(s, time.Minute)
		if s.Status().State != Off || len(c.files) != 0 {
			t.Error(s.Status(), c.files)
		}
	})
}

// What goes wrong is said, once it lasts, and no more when it is over.
func TestLoopProblems(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, c, s, _ := running(t)
		c.err = ErrNoPermission
		s.SetOn(true)
		after(s, 5*time.Second)
		if s.Status().State != NoPermission {
			t.Error(s.Status())
		}
		c.err = ErrNoDrive
		s.Check()
		after(s, time.Second)
		if s.Status().State != NoDrive {
			t.Error(s.Status())
		}
		c.err = nil
		s.Check()
		after(s, time.Second)
		if s.Status().State != Synced {
			t.Error(s.Status())
		}
		// Anything else is said once it lasts, and tried again by itself.
		c.err = errors.New("odd")
		s.Check()
		after(s, time.Second)
		if s.Status().State != Syncing {
			t.Error(s.Status())
		}
		after(s, 10*time.Second)
		if s.Status().State != Failed {
			t.Error(s.Status())
		}
		c.err = nil
		after(s, 2*time.Minute)
		if s.Status().State != Synced {
			t.Error(s.Status())
		}
	})
}

// iCloud Drive that was read, and can't be any more, is lost: not the user's
// no, as where it never was read since Gocast opened.
func TestLoopLost(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		_, c, s, _ := running(t)
		for _, step := range []struct {
			err  error
			want State
		}{
			{ErrNoPermission, NoPermission}, {nil, Synced}, {ErrNoPermission, Lost}, {ErrNoDrive, NoDrive}, {ErrNoPermission, Lost}, {nil, Synced},
		} {
			c.err = step.err
			s.SetOn(true)
			s.Check()
			after(s, 5*time.Second)
			if got := s.Status().State; got != step.want {
				t.Errorf("%v: %v, want %v", step.err, got, step.want)
			}
		}
		// Turned off and on, it is no other.
		c.err = ErrNoPermission
		s.SetOn(false)
		after(s, time.Second)
		s.SetOn(true)
		after(s, 5*time.Second)
		if got := s.Status().State; got != Lost {
			t.Error(got)
		}
	})
}

// The log has what the system answered where only the user can make the sync
// go on: once, not each time it is tried again.
func TestLoopLogsWhyItStopped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var said bytes.Buffer
		log.SetOutput(&said)
		defer log.SetOutput(os.Stderr)
		_, c, s, _ := running(t)
		c.err = fmt.Errorf("%w: open x: not permitted", ErrNoPermission)
		s.SetOn(true)
		after(s, 10*time.Minute)
		c.err = nil
		after(s, 2*time.Minute)
		c.err = fmt.Errorf("%w: open x: not permitted", ErrNoPermission)
		s.Check()
		after(s, 10*time.Minute)
		if n := strings.Count(said.String(), "stopped: no permission to read iCloud Drive: open x: not permitted"); n != 2 {
			t.Errorf("said %d times:\n%s", n, &said)
		}
	})
}

// Notes gone from iCloud Drive are said to be missing, and Put Back writes
// them there again.
func TestLoopMissing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, c, s, _ := running(t)
		ids := w.some(5)
		s.SetOn(true)
		after(s, 5*time.Second)
		for c.carry() {
		}
		after(s, time.Minute)
		w.lose(ids)
		for c.carry() {
		}
		s.poke()
		after(s, 2*time.Minute)
		if want := (Status{State: Missing, Notes: 5}); s.Status() != want {
			t.Fatal(s.Status())
		}
		s.PutBack()
		after(s, time.Second)
		for c.carry() {
		}
		after(s, time.Minute)
		if s.Status().State != Synced || len(c.ids()) != 5 || len(w.files) < 5 || w.files[ids[0]+".md"].gone {
			t.Error(s.Status(), c.ids())
		}
	})
}

// A note iCloud does not take shows as Syncing, then Failed, as the others
// go on; and no more once it is taken.
func TestLoopOneNote(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, c, s, _ := running(t)
		ids := w.some(3)
		c.bad = errors.New("the name is not allowed")
		s.SetOn(true)
		after(s, 30*time.Second)
		if s.Status().State != Syncing {
			t.Fatal(s.Status())
		}
		c.carryAll()
		after(s, 3*time.Minute)
		if s.Status().State != Failed {
			t.Fatal(s.Status())
		}
		c.edit(ids[2])
		s.poke()
		after(s, 30*time.Second)
		if string(c.files[ids[2]+".md"].data) != c.read(ids[2]) || s.Status().State != Failed {
			t.Error("the others do not go on", s.Status())
		}
		c.carryAll()
		c.bad = nil
		after(s, 2*time.Minute)
		if s.Status().State != Synced {
			t.Error(s.Status())
		}
	})
}
