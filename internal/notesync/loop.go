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
	"strconv"
	"strings"
	"sync"
	"time"

	"gocast/internal/notes"
)

const (
	// lookEvery is how long until the next look at what is under way, more
	// as it lasts, up to lookLate.
	lookEvery = time.Second
	lookLate  = 15 * time.Second
	// failedAfter is how many passes in a row go wrong before it is said.
	failedAfter = 3
	// settle is how long changes are waited for to end before a pass, and
	// watchLatency how long the system gathers them.
	settle       = 200 * time.Millisecond
	watchLatency = 300 * time.Millisecond
	// goneWait is how long FolderGone waits.
	goneWait = 2 * time.Second
	// deletedExt ends the name of the file of the notes deleted in Gocast
	// and not taken yet, which stands by the state's.
	deletedExt = ".deleted"
)

// Options are what a Sync works with.
type Options struct {
	Local Local
	Cloud Cloud
	// File is where the state is kept between runs.
	File string
	// Watch calls changed when something changed in either folder, until
	// stop; called once iCloud Drive's may be read. nil in tests.
	Watch func(changed func()) (stop func(), err error)
	// Changed is told of a new status, on the sync's goroutine.
	Changed func(Status)
	// Replaced is the note put into the Trash beside the note deleted, name
	// and title being that one's: what is in it that gave way to texts from
	// elsewhere. The first of texts is whole, the others are some lines.
	Replaced func(name, title string, texts []Replaced) (id, text string)
	// Now is time.Now, but in tests.
	Now func() time.Time
}

// Sync keeps the notes the same here and in iCloud Drive while it is on.
// Its methods may be called on any goroutine, and never wait.
type Sync struct {
	o     Options
	local Local
	cloud Cloud
	now   func() time.Time

	mu      sync.Mutex
	on      bool
	status  Status
	deleted []string // in Gocast, not taken yet (takeDeleted)
	todo    todo     // about the notes missing
	soon    bool     // not to wait for changes to end
	started bool
	over    bool // quit, in tests
	wake    chan struct{}
	// gone is closed once it is noted that the folder is gone (FolderGone);
	// nil with nothing to note.
	gone chan struct{}

	// Of the goroutine that makes the passes alone.
	st       *state
	saved    []byte // the state as it is on the disk
	fresh    bool   // there was no state: this Mac begins to sync
	unsaved  int    // notes sent since
	create   bool   // the folder may be made anew
	missing  []string
	seen     map[string]known     // the notes' texts here, by their files
	fetched  map[string]time.Time // downloads asked for
	wrote    map[string]time.Time // when each was written to iCloud Drive, until it is known sent
	sentAt   map[string]time.Time
	absent   map[string]time.Time // since when each is gone from iCloud Drive
	goneHere map[string]time.Time // since when each is gone from the notes' folder, not deleted in Gocast
	written  map[string]time.Time // when each changed in two places was last written in the window
	refused  map[string]time.Time // since when iCloud does not take each file
	unheard  time.Time            // since when what another Mac says is to be downloaded
	// noFolder is since when there is no folder in iCloud Drive to begin
	// with.
	noFolder time.Time
	last     time.Time         // when the last pass was
	purged   time.Time         // when the texts kept too long were looked for
	said     []byte            // this Mac's own file in iCloud Drive
	meta     map[string]device // the other Macs' as last read
	allowed  bool              // the system let Gocast read iCloud Drive
	readOnce bool              // it did since Gocast opened
	unwatch  func()
}

type todo int

const (
	nothing todo = iota
	putBack
	trashToo
)

// New is a sync that is off.
func New(o Options) *Sync {
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Sync{
		o: o, local: o.Local, cloud: o.Cloud, now: o.Now,
		wake:    make(chan struct{}, 1),
		fetched: map[string]time.Time{}, wrote: map[string]time.Time{},
		sentAt: map[string]time.Time{}, absent: map[string]time.Time{},
		goneHere: map[string]time.Time{},
		written:  map[string]time.Time{}, meta: map[string]device{},
	}
}

// Status is how the sync stands.
func (s *Sync) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// SetOn turns the sync on or off. Off, the notes stay as they are on both
// sides, and what they were is remembered for when it is on again.
func (s *Sync) SetOn(on bool) {
	s.mu.Lock()
	if !s.started {
		s.started = true
		go s.loop() // off, it removes the texts kept long enough
	}
	if s.on == on {
		s.mu.Unlock()
		s.poke()
		return
	}
	s.on = on
	s.status = Status{}
	if on {
		s.status.State = Syncing
		s.soon = true
	}
	st := s.status
	s.mu.Unlock()
	s.poke()
	s.tell(st)
}

// Check looks again now, whatever went wrong last.
func (s *Sync) Check() { s.ask(nothing) }

// PutBack writes the notes missing from iCloud Drive there again; TrashToo
// moves them to the Trash here.
func (s *Sync) PutBack()  { s.ask(putBack) }
func (s *Sync) TrashToo() { s.ask(trashToo) }

// FolderGone says that the folder in iCloud Drive is gone, and about to be
// made again by another than this sync: the notes that were in it are to be
// asked about all the same, when this sync next looks, and not taken for
// deleted. It waits a moment, not for the main thread; false is not noted
// yet: the folder is not to be made then.
func (s *Sync) FolderGone() bool {
	s.mu.Lock()
	if s.gone == nil {
		s.gone = make(chan struct{})
	}
	gone := s.gone
	s.mu.Unlock()
	s.poke()
	select {
	case <-gone:
		return true
	case <-time.After(goneWait):
		return false
	}
}

// noteGone does what FolderGone says.
func (s *Sync) noteGone() {
	s.mu.Lock()
	gone := s.gone
	s.mu.Unlock()
	if gone == nil {
		return
	}
	if s.known(); s.st != nil && !s.fresh && len(s.st.Notes) > 0 {
		if s.st.Paused = true; !s.save() {
			return
		}
	}
	s.mu.Lock()
	s.gone = nil
	s.mu.Unlock()
	close(gone)
}

func (s *Sync) ask(t todo) {
	s.mu.Lock()
	if t != nothing {
		s.todo = t
	}
	s.soon = true
	s.mu.Unlock()
	s.poke()
}

// Deleted says that the note id was deleted in Gocast, not on another Mac:
// the others follow, later if the sync is off or Gocast quits now.
func (s *Sync) Deleted(id string) {
	s.mu.Lock()
	s.deleted = append(s.deleted, id)
	if _, err := os.Stat(s.o.File); err == nil { // else it never synced
		s.noteDeleted(os.O_APPEND, []string{id})
	}
	s.mu.Unlock()
	s.poke()
}

// noteDeleted writes ids to the file of the notes deleted and not taken
// yet, a line each. s.mu is held.
func (s *Sync) noteDeleted(how int, ids []string) {
	f, err := os.OpenFile(s.o.File+deletedExt, os.O_WRONLY|os.O_CREATE|how, 0o600)
	if err == nil {
		for _, id := range ids {
			if err == nil {
				_, err = fmt.Fprintf(f, "%q\n", id)
			}
		}
		if cerr := f.Close(); err == nil {
			err = cerr
		}
	}
	if err != nil {
		log.Printf("notes sync: %v", err)
	}
}

// quit ends the goroutine, for the tests: Gocast quits as it is.
func (s *Sync) quit() {
	s.mu.Lock()
	s.on, s.over = false, true
	s.mu.Unlock()
	s.poke()
}

// poke has the goroutine look; many are one.
func (s *Sync) poke() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// stopped reports whether the sync was turned off meanwhile.
func (s *Sync) stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.started && !s.on
}

func (s *Sync) takeDeleted() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.deleted)
}

// tookDeleted says that the state has the first n of them, but for those left.
func (s *Sync) tookDeleted(n int, left []string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deleted = append(left, s.deleted[n:]...); len(s.deleted) > 0 {
		s.noteDeleted(os.O_TRUNC, s.deleted)
	} else if err := os.Remove(s.o.File + deletedExt); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("notes sync: %v", err)
	}
}

// set has the status be st, unless the sync was turned off.
func (s *Sync) set(st Status) {
	s.mu.Lock()
	if !s.on || s.status == st {
		s.mu.Unlock()
		return
	}
	s.status = st
	s.mu.Unlock()
	s.tell(st)
}

func (s *Sync) tell(st Status) {
	if s.o.Changed != nil {
		s.o.Changed(st)
	}
}

// loop makes the passes: when something changed, when asked, and while
// anything is under way.
func (s *Sync) loop() {
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	var busy time.Time // since when there is something under way, zero for not
	fails := 0
	stop := "" // what stops it, as the log has it
	for {
		select {
		case <-s.wake:
		case <-timer.C:
		}
		s.mu.Lock()
		on, soon := s.on, s.soon
		s.soon = false
		over := s.over
		s.mu.Unlock()
		if over {
			return
		}
		s.purge()
		s.noteGone()
		if !on {
			s.trashDeleted()
			timer.Reset(purgeEvery)
			busy, fails = time.Time{}, 0
			clear(s.absent) // not looked at from now on
			if s.unwatch != nil {
				s.unwatch()
				s.unwatch = nil
			}
			continue
		}
		if !soon {
			time.Sleep(settle)
			select { // what came meanwhile is seen too
			case <-s.wake:
			default:
			}
		}
		st, err := s.pass()
		if s.stopped() {
			s.poke()
			continue
		}
		next := 10 * time.Minute
		if said := StopText(err); said != stop {
			if stop = said; said != "" {
				log.Printf("notes sync: stopped: %s", said)
			}
		}
		switch {
		case errors.Is(err, ErrNoPermission):
			if st, next = (Status{State: NoPermission}), time.Minute; s.readOnce {
				st.State = Lost
			}
		case errors.Is(err, ErrNoDrive):
			st, next = Status{State: NoDrive}, time.Minute
		case errors.Is(err, ErrFull):
			st, next = Status{State: Full}, time.Minute
		case err != nil:
			if fails++; fails <= failedAfter {
				log.Printf("notes sync: %v", err)
			}
			next = time.Minute
			if st.State == Syncing {
				next = lookLate // it is about a note, and the others go on
			}
			if st.State = Failed; fails < failedAfter {
				st.State, next = Syncing, 3*time.Second
			}
		case st.State == Full, st.State == Missing, st.State == Offline:
			next = 20 * time.Second
		}
		if err == nil {
			fails = 0
		}
		if st.State != Syncing {
			busy = time.Time{}
		} else if busy.IsZero() {
			busy = time.Now()
		}
		if st.State == Syncing && err == nil {
			next = min(max(time.Since(busy)/4, lookEvery), lookLate)
		}
		if st.State.NeedsUser() || st.State == Failed {
			s.trashDeleted()
		}
		s.set(st)
		timer.Reset(next)
	}
}

// StopText is what the log says of err where only the user can make the sync
// go on, "" for another error: the status says what to do, not what the
// system answered.
func StopText(err error) string {
	if errors.Is(err, ErrNoPermission) || errors.Is(err, ErrNoDrive) || errors.Is(err, ErrFull) {
		return err.Error()
	}
	return ""
}

// pass makes a pass, after what was asked for; it may wait for the user to
// answer the system.
func (s *Sync) pass() (Status, error) {
	if s.st == nil {
		s.load()
	}
	if !s.allowed {
		// The system may ask the user, however long that takes: what shows
		// the status says so only once it does take long.
		s.set(Status{State: Asking})
		if err := s.cloud.Open(false); err != nil && !errors.Is(err, ErrNoFolder) && !errors.Is(err, ErrNotHere) {
			return Status{}, err
		}
		s.allowed = true
		s.set(Status{State: Syncing})
	}
	s.mu.Lock()
	t := s.todo
	s.todo = nothing
	s.mu.Unlock()
	s.do(t)
	st, err := s.run()
	s.readOnce = s.readOnce || err == nil
	switch {
	case errors.Is(err, ErrNoPermission):
		s.allowed = false
	case errors.Is(err, ErrNotHere), errors.Is(err, ErrNoFolder):
		// The folder itself is still to come, or went just now.
		st, err = Status{State: Syncing}, nil
	}
	if err == nil && st.State != Missing && s.unwatch == nil && s.o.Watch != nil {
		if s.unwatch, err = s.o.Watch(s.poke); err != nil {
			return st, err
		}
	}
	if st.State == Missing && s.unwatch != nil {
		// The folder may be another when it is back.
		s.unwatch()
		s.unwatch = nil
	}
	return st, err
}

// do does what the user said about the notes missing from iCloud Drive.
func (s *Sync) do(t todo) {
	if t == nothing || len(s.missing) == 0 {
		return
	}
	for _, name := range s.missing {
		id := key(name)
		r := s.st.Notes[id]
		if t == trashToo && r != nil {
			data, err := os.ReadFile(filepath.Join(s.local.Dir(), name+notes.Ext))
			if err == nil && notes.Sum(data) != r.Base {
				err = ErrChanged // written since: it is not what went
			}
			if err == nil {
				k := keptText{Of: id, Name: name, InTrash: true}
				if info, err := os.Stat(filepath.Join(s.local.Dir(), name+notes.Ext)); err == nil {
					k.Mod = info.ModTime().UnixNano()
				}
				err = s.guard(k, data)
			}
			if err == nil {
				err = s.local.Trash(name, data)
			}
			if err == nil {
				delete(s.st.Notes, id)
				continue
			}
			if !errors.Is(err, fs.ErrNotExist) {
				log.Printf("notes sync: %s: %v", name, err) // it stays, and goes back
			}
		}
		if r != nil {
			s.st.Notes[id] = r.unsure()
		}
		delete(s.absent, id)
	}
	s.st.Asked = s.now()
	s.st.Account = nil // whosever it is now
	s.missing = nil
	s.create = true
	s.st.Paused = false
	s.save()
}

// readLocal and readCloud read the file v as the pass found it, else
// ErrChanged.
func (s *Sync) readLocal(v *side) ([]byte, error) {
	data, err := os.ReadFile(filepath.Join(s.local.Dir(), v.name))
	if err == nil && notes.Sum(data) != v.sum {
		err = ErrChanged
		delete(s.seen, v.name) // to be read again
	}
	return data, err
}

func (s *Sync) readCloud(v *side) ([]byte, error) {
	data, _, err := s.cloud.Read(v.name)
	if data == nil {
		data = []byte{} // there, though empty
	}
	if errors.Is(err, ErrNotHere) {
		if at, ok := s.fetched[v.name]; !ok || s.now().Sub(at) >= fetchAgain {
			s.fetched[v.name] = s.now()
			if err := s.cloud.Fetch(v.name); err != nil {
				log.Printf("notes sync: download %s: %v", v.name, err)
			}
		}
	}
	if err == nil && notes.Sum(data) != v.sum {
		err = ErrChanged
		if r := s.st.Notes[key(noteID(v.name))]; r != nil {
			r.Stamp = stamp{} // to be read again
		}
	}
	return data, err
}

func (s *Sync) load() {
	s.st, s.fresh = loadState(s.o.File)
	for id, r := range s.st.Notes {
		if r.Sent != "" {
			s.wrote[id] = s.now() // it may have been just now
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.fresh {
		_ = os.Remove(s.o.File + deletedExt) // of the state there was
		return
	}
	data, err := os.ReadFile(s.o.File + deletedExt)
	if err != nil {
		return
	}
	s.deleted = nil // they are in the file too
	for line := range strings.Lines(string(data)) {
		if id, err := strconv.Unquote(strings.TrimSpace(line)); err == nil {
			s.deleted = append(s.deleted, id)
		}
	}
}

// save writes the state, if it is another, and reports whether the disk has
// it.
func (s *Sync) save() bool {
	s.unsaved = 0
	data, err := json.Marshal(s.st)
	if err == nil && !bytes.Equal(data, s.saved) {
		if err = writeFile(s.o.File, data); err == nil {
			s.saved = slices.Clone(data)
		}
	}
	if err != nil {
		log.Printf("notes sync: %v", err)
	}
	return err == nil
}
