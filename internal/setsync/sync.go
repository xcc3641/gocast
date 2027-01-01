package setsync

import (
	"bytes"
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"gocast/internal/notes"
	"gocast/internal/notesync"
)

const (
	// Folder is where the Macs' files are in the folder Gocast in iCloud
	// Drive, one of each Mac. Gocast 0.5's notes sync reads files alone in
	// the folder above, and leaves this one.
	Folder = ".gocast/settings"
	ext    = ".json"

	// settleTime is how long changes are waited for to end before a pass.
	settleTime = 200 * time.Millisecond
	// sentAfter is how long after a write iCloud may still say it sent the
	// text before, and how long a folder not there yet may still come.
	sentAfter = 10 * time.Second
	// goneAfter is how long the folder is gone, once it was there, until it
	// is made again: every Mac has all that was in it.
	goneAfter  = 2 * time.Minute
	fetchAgain = 30 * time.Second
	// brokenFor is how long a file that can't be read is said to go wrong:
	// the Mac whose it is writes it anew, if it still syncs at all.
	brokenFor = day
	// joinPast is how long this Mac waits for such a one before it begins
	// to sync without: presets on both would be there twice.
	joinPast    = 10 * time.Minute
	failedAfter = 3
	lookEvery   = time.Second
	lookLate    = 15 * time.Second
	busyAgain   = 3 * time.Second
)

// Errors of a Local.
var (
	// ErrBusy is the user setting something just now: what is new waits.
	ErrBusy = errors.New("being set just now")
	// errChanged is something set since the pass looked.
	errChanged = errors.New("changed meanwhile")
	// errOff is the sync turned off as a pass was under way.
	errOff = errors.New("turned off")
	// ErrLost is, once, that what was set here is lost since the last Now,
	// and not removed by the user: all of it comes back from iCloud.
	ErrLost = errors.New("what was set is lost")
)

// Local is what is set here. Its methods are called on the sync's goroutine.
type Local interface {
	// Now is what is set; an error if that is not known (files that can't
	// be read): nothing is synced then. Or ErrLost.
	Now() (All, error)
	// Change puts what change makes of what is set in its place, at once: no
	// one sets anything meanwhile. Or nothing, with its error or ErrBusy.
	// renamed are the presets that have other IDs from now on.
	Change(renamed map[string]string, change func(All) (All, error)) error
}

// Options are what a Sync works with.
type Options struct {
	Local Local
	Cloud notesync.Cloud // of its own: it keeps to one goroutine
	// File is where the state is kept between runs, and Dir Gocast's folder,
	// with what is kept. Files are those copied before the first sync.
	File, Dir string
	Files     []string
	// Watch calls changed when something changed in the folder, until stop.
	// nil in tests.
	Watch func(changed func()) (stop func(), err error)
	// MayMake reports whether the folder, gone, may be made again: not while
	// the notes' sync waits for the user to say what became of it. nil is
	// yes.
	MayMake func() bool
	// Changed is called on a new status, or other News, on the sync's
	// goroutine.
	Changed func()
	// Now is time.Now, but in tests.
	Now func() time.Time
}

// News is what the sync did that the user is to know.
type News struct {
	// Replaced is how many of this Mac's settings gave way to iCloud's as it
	// began to sync, since Gocast opened, until ReplacedSeen; Backup is the folder with what
	// there was, "" for none.
	Replaced int
	Backup   string
	// Taken are the shortcuts another took, until Dismiss or another one is
	// set there.
	Taken []Taken
}

// Taken is a shortcut that Key had here, and By has now.
type Taken struct {
	Key   string `json:"key"`
	Accel string `json:"accel"`
	By    string `json:"by"`
	// Said is that the user was told (Said).
	Said bool `json:"said,omitempty"`
}

// state is what a Mac knows between runs.
type state struct {
	// Device names this Mac's file: made up, and nothing of the Mac.
	Device string `json:"device"`
	// Said is the sum of the file as this Mac wrote it last, and Saying of
	// the one being written.
	Said    string `json:"said,omitempty"`
	Saying  string `json:"saying,omitempty"`
	Account []byte `json:"account,omitempty"`
	// Joined is that this Mac synced before.
	Joined bool  `json:"joined"`
	Items  items `json:"items"`
	// Last is what was set here as the sync last looked: what is another now
	// was set by the user.
	Last Doc `json:"last"`
	// Want is what the sync last had put there, and Got what was set then:
	// should that not be the same, it is not tried again and again.
	Want Doc `json:"want"`
	Got  Doc `json:"got"`
	// Kinds are the kinds of keys known then.
	Kinds []string `json:"kinds"`
	Taken []Taken  `json:"taken,omitempty"`
	// Changing is that what the sync has put there is being written: should
	// Gocast quit then, some of it is there, and some not (note).
	Changing bool `json:"changing,omitempty"`
}

// Sync keeps what is set the same here and in iCloud Drive while it is on.
// Its methods may be called on any goroutine, and never wait.
type Sync struct {
	o     Options
	local Local
	cloud notesync.Cloud
	now   func() time.Time

	mu      sync.Mutex
	on      bool
	soon    bool
	started bool
	over    bool
	status  notesync.Status
	news    News
	dismiss []string
	said    []Taken
	wake    chan struct{}
	ended   chan struct{}

	// Of the goroutine that makes the passes alone.
	st       *state
	saved    []byte
	wrote    time.Time            // this Mac's file, until it is known sent
	fetched  map[string]time.Time // downloads asked for
	broken   map[string]brokenFile
	noFolder time.Time // since when there is none
	last     time.Time // when the last pass was
	purged   time.Time
	allowed  bool
	readOnce bool // iCloud Drive was read since Gocast opened
	held     bool // ErrBusy: to look again soon
	unwatch  func()
}

type brokenFile struct {
	sum   string
	since time.Time
}

// New is a sync that is off.
func New(o Options) *Sync {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.MayMake == nil {
		o.MayMake = func() bool { return true }
	}
	return &Sync{
		o: o, local: o.Local, cloud: o.Cloud, now: o.Now,
		wake:    make(chan struct{}, 1),
		ended:   make(chan struct{}),
		fetched: map[string]time.Time{}, broken: map[string]brokenFile{},
	}
}

// Status is how the sync stands. Missing is the folder gone, which the notes'
// sync asks the user about.
func (s *Sync) Status() notesync.Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Sync) News() News {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := s.news
	n.Taken = slices.Clone(n.Taken)
	return n
}

// SetOn turns the sync on or off. Off, all stays as it is on both sides.
func (s *Sync) SetOn(on bool) {
	s.mu.Lock()
	if !s.started {
		s.started = true
		go s.loop()
	}
	if s.on != on {
		s.on = on
		s.status = notesync.Status{}
		if on {
			s.status.State, s.soon = notesync.Syncing, true
		}
	}
	s.mu.Unlock()
	s.Look()
	s.tell()
}

// Look has the sync look, as something was set here.
func (s *Sync) Look() {
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

// Check looks again now, whatever went wrong last.
func (s *Sync) Check() {
	s.mu.Lock()
	s.soon = true
	s.mu.Unlock()
	s.Look()
}

// Dismiss forgets that the shortcut of key was taken.
func (s *Sync) Dismiss(key string) {
	s.mu.Lock()
	s.dismiss = append(s.dismiss, key)
	s.news.Taken = without(s.news.Taken, key)
	s.mu.Unlock()
	s.Look()
}

// Said notes that the user was told of the shortcuts taken, which stay in
// the News.
func (s *Sync) Said(taken []Taken) {
	s.mu.Lock()
	s.said = append(s.said, taken...)
	s.news.Taken = said(s.news.Taken, taken)
	s.mu.Unlock()
	s.Look()
}

// said is l, those of told said.
func said(l, told []Taken) []Taken {
	l = slices.Clone(l)
	for i := range l {
		l[i].Said = l[i].Said || slices.ContainsFunc(told, func(t Taken) bool {
			return t.Key == l[i].Key && t.Accel == l[i].Accel && t.By == l[i].By
		})
	}
	return l
}

// ReplacedSeen forgets how many settings gave way: the user saw it.
func (s *Sync) ReplacedSeen() {
	s.mu.Lock()
	s.news.Replaced, s.news.Backup = 0, ""
	s.mu.Unlock()
}

func without(l []Taken, key string) []Taken {
	return slices.DeleteFunc(slices.Clone(l), func(t Taken) bool { return t.Key == key })
}

// Quit ends the goroutine, for the tests: it writes nothing from then on.
func (s *Sync) Quit() {
	s.mu.Lock()
	s.on, s.over = false, true
	s.mu.Unlock()
	s.Look()
	<-s.ended
}

// stopped reports whether the sync was turned off meanwhile.
func (s *Sync) stopped() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.on
}

func (s *Sync) tell() {
	if s.o.Changed != nil {
		s.o.Changed()
	}
}

// set has the status be st, unless the sync was turned off.
func (s *Sync) set(st notesync.Status) {
	s.mu.Lock()
	same := !s.on || s.status == st
	if !same {
		s.status = st
	}
	s.mu.Unlock()
	if !same {
		s.tell()
	}
}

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
		on, soon, over := s.on, s.soon, s.over
		s.soon = false
		s.mu.Unlock()
		if over {
			close(s.ended)
			return
		}
		if now := s.now(); now.Sub(s.purged) >= day || now.Before(s.purged) {
			s.purged = now
			Purge(s.o.Dir, now)
		}
		if !soon {
			time.Sleep(settleTime)
			select { // what came meanwhile is seen too
			case <-s.wake:
			default:
			}
		}
		if !on {
			s.noteOff()
			timer.Reset(day)
			busy, fails = time.Time{}, 0
			s.stopWatch()
			continue
		}
		st, err := s.pass()
		if s.stopped() {
			s.Look()
			continue
		}
		next := 10 * time.Minute
		if said := notesync.StopText(err); said != stop {
			if stop = said; said != "" {
				log.Printf("settings sync: stopped: %s", said)
			}
		}
		switch {
		case errors.Is(err, notesync.ErrNoPermission):
			if st, next = (notesync.Status{State: notesync.NoPermission}), time.Minute; s.readOnce {
				st.State = notesync.Lost
			}
		case errors.Is(err, notesync.ErrNoDrive):
			st, next = notesync.Status{State: notesync.NoDrive}, time.Minute
		case errors.Is(err, notesync.ErrFull):
			st, next = notesync.Status{State: notesync.Full}, time.Minute
		case err != nil:
			if fails++; fails <= failedAfter {
				log.Printf("settings sync: %v", err)
			}
			if st.State, next = notesync.Failed, time.Minute; fails < failedAfter {
				st.State, next = notesync.Syncing, busyAgain
			}
		case st.State == notesync.Offline, st.State == notesync.Missing:
			next = 20 * time.Second
		}
		if err == nil {
			fails = 0
		}
		if st.State != notesync.Syncing {
			busy = time.Time{}
		} else if busy.IsZero() {
			busy = time.Now()
		}
		if st.State == notesync.Syncing && err == nil {
			next = min(max(time.Since(busy)/4, lookEvery), lookLate)
		}
		if s.held {
			next = min(next, busyAgain)
		}
		s.set(st)
		timer.Reset(next)
	}
}

func (s *Sync) stopWatch() {
	if s.unwatch != nil {
		s.unwatch()
		s.unwatch = nil
	}
}

// noteOff notes what is set here while the sync is off, and when: turned on
// again, it is later than what was set elsewhere before.
func (s *Sync) noteOff() {
	if s.st == nil {
		if _, err := os.Stat(s.o.File); err != nil {
			return // it never synced
		}
		s.load()
	}
	s.takeDismissed()
	if !s.st.Joined {
		return
	}
	a, err := s.local.Now()
	if errors.Is(err, ErrLost) {
		s.anew()
	}
	if err != nil {
		return
	}
	s.note(a.Doc(), s.now())
	s.save()
}

// anew has this Mac begin to sync as if it never had.
func (s *Sync) anew() {
	log.Print("settings sync: what was set is lost; beginning anew")
	s.st = &state{Device: newDevice(), Account: s.st.Account}
	if err := s.save(); err != nil {
		log.Printf("settings sync: %v", err)
	}
}

// pass makes a pass; it may wait for the user to answer the system.
func (s *Sync) pass() (notesync.Status, error) {
	s.held = false
	if s.st == nil {
		s.load()
	}
	if !s.allowed {
		s.set(notesync.Status{State: notesync.Asking})
		if err := s.cloud.Open(false); err != nil && !errors.Is(err, notesync.ErrNoFolder) && !errors.Is(err, notesync.ErrNotHere) {
			return notesync.Status{}, err
		}
		s.allowed = true
		if s.stopped() { // as the system asked
			return notesync.Status{}, errOff
		}
		s.set(notesync.Status{State: notesync.Syncing})
	}
	st, err := s.run()
	s.readOnce = s.readOnce || err == nil
	switch {
	case errors.Is(err, notesync.ErrNoPermission):
		s.allowed = false
	case errors.Is(err, notesync.ErrNotHere), errors.Is(err, notesync.ErrNoFolder), errors.Is(err, errChanged), errors.Is(err, notesync.ErrChanged):
		st, err = notesync.Status{State: notesync.Syncing}, nil
	}
	if err == nil && st.State != notesync.Missing && s.unwatch == nil && s.o.Watch != nil && s.noFolder.IsZero() {
		if s.unwatch, err = s.o.Watch(s.Look); err != nil {
			return st, err
		}
	}
	if !s.noFolder.IsZero() {
		s.stopWatch() // the folder is another when it is back
	}
	return st, err
}

func status(st notesync.State) notesync.Status { return notesync.Status{State: st} }

func (s *Sync) run() (notesync.Status, error) {
	now := s.now()
	online := s.cloud.Online()
	if now.Before(s.last) { // the clock was set back: nothing waits for it
		s.noFolder = time.Time{}
		clear(s.fetched)
		clear(s.broken)
		if s.wrote.After(now) {
			s.wrote = now
		}
	}
	s.last = now
	waiting := func() notesync.Status {
		if !online {
			return status(notesync.Offline)
		}
		return status(notesync.Syncing)
	}
	s.takeDismissed()

	err := s.cloud.Open(false)
	if errors.Is(err, notesync.ErrNoFolder) {
		if s.noFolder.IsZero() || !online {
			s.noFolder = now
		}
		after := sentAfter
		if s.st.Joined {
			after = goneAfter
		}
		if now.Sub(s.noFolder) < after {
			return waiting(), nil
		}
		if !s.o.MayMake() {
			return status(notesync.Missing), nil
		}
		err = s.cloud.Open(true)
	}
	if err != nil {
		return notesync.Status{}, err
	}
	s.noFolder = time.Time{}

	if account, same := s.cloud.Account(s.st.Account); !same {
		// Another's iCloud Drive: this Mac begins to sync with it.
		s.st = &state{Device: newDevice(), Account: account}
		s.wrote = time.Time{}
	} else if account != nil {
		s.st.Account = account
	}

	r, err := s.read(now)
	if err != nil {
		return notesync.Status{}, err
	}
	a, err := s.local.Now()
	if errors.Is(err, ErrLost) {
		s.anew()
		return notesync.Status{}, errChanged // this Mac's file is to be read too
	}
	if err != nil {
		return notesync.Status{}, err
	}
	if !s.st.Joined {
		if r.away {
			return waiting(), nil // it is to have a say first
		}
		if r.broken != nil && r.mending {
			return notesync.Status{}, r.broken // likewise
		}
		err = s.join(a, r.items, now)
	} else {
		err = s.merge(a, r.items, now)
	}
	if errors.Is(err, ErrBusy) {
		s.held = true
		if err = nil; !s.st.Joined {
			return waiting(), nil
		}
	}
	if err != nil {
		return notesync.Status{}, err
	}
	for _, name := range r.conflicts { // their items are in the state
		if err := s.cloud.Settle(name); err != nil {
			return notesync.Status{}, err
		}
	}
	wrote, err := s.write(r, now)
	if err != nil {
		return notesync.Status{}, err
	}
	if errors.Is(r.mineErr, notesync.ErrFull) {
		return notesync.Status{}, r.mineErr
	}
	if r.broken != nil {
		return notesync.Status{}, r.broken
	}
	if r.mineErr != nil {
		return notesync.Status{}, r.mineErr
	}
	switch {
	case wrote || r.away || !r.mineSent, s.held, !s.wrote.IsZero() && now.Sub(s.wrote) < sentAfter:
		return waiting(), nil
	}
	s.wrote = time.Time{}
	return status(notesync.Synced), nil
}

// reading is what a pass read in iCloud Drive.
type reading struct {
	items     items    // of the other Macs
	away      bool     // one is to be downloaded first
	broken    error    // one can't be read
	mending   bool     // it may soon be
	conflicts []string // files with versions of another device's

	mine     []byte // this Mac's file, nil for none
	mineAway bool
	mineSent bool
	mineErr  error
}

func (s *Sync) read(now time.Time) (*reading, error) {
	r := &reading{items: items{}}
	list, err := s.cloud.List(Folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	for _, it := range list {
		if it.Folder || !strings.HasSuffix(it.Name, ext) {
			continue
		}
		name, own := Folder+"/"+it.Name, it.Name == s.st.Device+ext
		data, _, err := s.cloud.Read(name)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			continue
		case errors.Is(err, notesync.ErrNotHere) || err == nil && it.Stale:
			r.away = true
			r.mineAway = r.mineAway || own
			if at, ok := s.fetched[name]; !ok || now.Sub(at) >= fetchAgain {
				s.fetched[name] = now
				if err := s.cloud.Fetch(name); err != nil {
					log.Printf("settings sync: download %s: %v", name, err)
				}
			}
			continue
		case errors.Is(err, notesync.ErrNoPermission), errors.Is(err, notesync.ErrNoDrive), errors.Is(err, notesync.ErrNoFolder):
			return nil, err
		case err != nil:
			if r.broken = err; own {
				return nil, err
			}
			r.mending = r.mending || now.Sub(s.brokenSince(name, "", now)) < joinPast
			continue
		}
		if it.Conflicts {
			// Two Macs wrote one file: one was made from a copy of the other.
			all, err := s.cloud.Conflicts(name)
			if errors.Is(err, notesync.ErrNotHere) {
				r.away = true
				continue
			}
			if err != nil {
				return nil, err
			}
			for _, v := range all {
				if m, _, err := parseFile(v.Data); err == nil {
					r.items.take(m)
				}
			}
			r.conflicts = append(r.conflicts, name)
		}
		sum := notes.Sum(data)
		m, _, perr := parseFile(data)
		if own {
			if sum == s.st.Said || sum == s.st.Saying || perr != nil {
				r.mine, r.mineSent, r.mineErr = data, it.Sent, it.Err
				if r.mine == nil {
					r.mine = []byte{}
				}
				continue
			}
			// Another Mac writes this file too, made from a copy of this one,
			// or this one is as it was before: from now on that one is
			// another's.
			s.st.Device = newDevice()
			s.st.Said, s.st.Saying = "", ""
		}
		if perr != nil {
			since := now.Sub(s.brokenSince(name, sum, now))
			if since < brokenFor {
				r.broken = fmt.Errorf("%s: %w", name, perr)
			}
			r.mending = r.mending || since < joinPast
			continue
		}
		delete(s.broken, name)
		r.items.take(m)
	}
	return r, nil
}

// brokenSince is since when the file name can't be read as it is.
func (s *Sync) brokenSince(name, sum string, now time.Time) time.Time {
	b, ok := s.broken[name]
	if !ok || b.sum != sum {
		b = brokenFile{sum, now}
		s.broken[name] = b
	}
	return b.since
}

// write writes this Mac's file, if it is another than the one there.
func (s *Sync) write(r *reading, now time.Time) (bool, error) {
	if r.mineAway {
		return false, nil
	}
	data, err := file{Format: format, Items: s.st.Items}.encode()
	if err != nil || bytes.Equal(data, r.mine) {
		return false, err
	}
	if s.stopped() {
		return false, errOff
	}
	s.st.Saying = notes.Sum(data)
	if err := s.save(); err != nil {
		return false, err
	}
	if err := s.cloud.Write(Folder+"/"+s.st.Device+ext, data, now, r.mine); err != nil {
		return false, err
	}
	s.st.Said, s.st.Saying = s.st.Saying, ""
	s.wrote = now
	return true, s.save()
}

// note takes what the user set here since the sync last looked.
func (s *Sync) note(cur Doc, now time.Time) {
	st := s.st
	if st.Items == nil {
		st.Items = items{}
	}
	if st.Last == nil {
		st.Last = Doc{}
	}
	at := max(now.UnixMilli(), st.Items.last()+1)
	for _, key := range keysOf(cur, st.Last) {
		if !slices.Contains(st.Kinds, kindOf(key)) {
			// Gocast learned of it since: what is set began to be synced now.
			if _, ok := st.Items[key]; !ok && cur.has(key) {
				st.Items[key] = Item{Value: cur[key], At: at, By: st.Device, First: true}
			}
			continue
		}
		if bytes.Equal(cur[key], st.Last[key]) {
			continue
		}
		old, ok := st.Items[key]
		if st.Changing && sameButEnv(key, cur[key], st.Last[key], old.Value) {
			continue // Gocast quit as the sync was putting it there
		}
		if ok && bytes.Equal(clean(key, old.Value), cur[key]) {
			continue // put there by the sync, which did not get to say so
		}
		st.Items[key] = Item{Value: carry(key, old.Value, cur[key]), At: at, By: st.Device}
	}
	st.Last, st.Kinds, st.Changing = cur, kinds(), false
	s.taken(slices.DeleteFunc(slices.Clone(st.Taken), func(t Taken) bool { return accelOf(t.Key, cur[t.Key]) != "" }))
}

func keysOf(docs ...Doc) []string {
	all := map[string]bool{}
	for _, d := range docs {
		for key := range d {
			all[key] = true
		}
	}
	return slices.Sorted(maps.Keys(all))
}

// merge puts what was set here and elsewhere together, here too.
func (s *Sync) merge(a All, theirs items, now time.Time) error {
	cur := a.Doc()
	s.note(cur, now)
	st := s.st
	st.Items.take(theirs)
	st.Items.settle()
	if err := s.save(); err != nil {
		return err
	}
	want := cleaned(st.Items.doc())
	if want.equal(cur) || want.equal(st.Want) && cur.equal(st.Got) {
		return nil
	}
	got, err := s.change(cur, want, nil, now)
	if err != nil {
		return err
	}
	s.took(cur, got)
	st.Last, st.Want, st.Got = got, want, got
	return s.save()
}

// join is the first merge: what iCloud has and this Mac too is iCloud's.
func (s *Sync) join(a All, theirs items, now time.Time) error {
	cur := a.Doc()
	mine, renamed, sure := join(cur, theirs)
	at := max(now.UnixMilli(), theirs.last()+1)
	all := items{}
	for key, v := range mine {
		all[key] = Item{Value: v, At: at, By: s.st.Device, First: !slices.Contains(sure, key)}
	}
	all.take(theirs)
	for _, key := range sure {
		// Removed there, and its shortcut something else's since: that one
		// keeps it, as if it had been taken (settle).
		if by := theirs.owner(accelOf(key, mine[key])); by != "" && by != key {
			w := theirs[by]
			all[key] = Item{At: w.At, By: w.By, First: w.First, Took: by}
		}
	}
	all.settle()
	want := cleaned(all.doc())
	got, n, backup := cur, 0, ""
	backup, err := backUp(s.o.Dir, s.o.Files, now)
	if err != nil {
		return err
	}
	if !want.equal(cur) || len(renamed) > 0 {
		if got, err = s.change(cur, want, renamed, now); err != nil {
			if backup != "" {
				_ = os.RemoveAll(backup) // all is as it was, and it is tried again
			}
			return err
		}
		n = replaced(cur, mine, got)
	}
	st := s.st
	st.Joined, st.Items, st.Kinds, st.Changing = true, all, kinds(), false
	s.took(mine, got)
	st.Last, st.Want, st.Got = got, want, got
	if err := s.save(); err != nil {
		return err
	}
	s.mu.Lock()
	s.news.Replaced, s.news.Backup = n, backup
	s.mu.Unlock()
	s.tell()
	return nil
}

// replaced is how many of a Mac's settings are iCloud's now: cur as they
// were, mine the same with the presets' new IDs. Those that only came, as
// another preset or the shortcut of an app, are none.
func replaced(cur, mine, got Doc) (n int) {
	for _, key := range keysOf(mine, got) {
		switch {
		case bytes.Equal(mine[key], got[key]), key == keyOrder:
		case key == keyDefault && !cur.has(key):
		case mine.has(key) || !many(key):
			n++
		}
	}
	return n
}

// change has want here, and keeps the presets that gives way to it. It
// returns what is set then.
func (s *Sync) change(cur, want Doc, renamed map[string]string, now time.Time) (got Doc, err error) {
	err = s.local.Change(renamed, func(a All) (All, error) {
		if !a.Doc().equal(cur) {
			return a, errChanged
		}
		if s.stopped() {
			return a, errOff
		}
		b, gone := a.With(want, renamed)
		b.giveBack(KeptIn(s.o.Dir, now), a, renamed)
		for _, p := range gone {
			k := Kept{Preset: p, Here: a.Here[p.ID], At: now, Deleted: !want.has(underOne + p.ID)}
			if err := Keep(s.o.Dir, k); err != nil {
				return a, err
			}
		}
		s.st.Changing = true
		if err := s.save(); err != nil {
			return a, err
		}
		got = b.Doc()
		return b, nil
	})
	s.st.Changing = false
	return got, err
}

// took notes the shortcuts that were, and that others took.
func (s *Sync) took(was, got Doc) {
	l := slices.Clone(s.st.Taken)
	for _, key := range slices.Sorted(maps.Keys(was)) {
		a, by := accelOf(key, was[key]), s.st.Items[key].Took
		if a != "" && by != "" && accelOf(key, got[key]) == "" && accelOf(by, got[by]) == a {
			l = append(without(l, key), Taken{Key: key, Accel: a, By: by})
		}
	}
	s.taken(l)
}

func (s *Sync) taken(l []Taken) {
	s.st.Taken = l
	s.mu.Lock()
	same := slices.Equal(s.news.Taken, l)
	s.news.Taken = l
	s.mu.Unlock()
	if !same {
		s.tell()
	}
}

func (s *Sync) takeDismissed() {
	s.mu.Lock()
	keys, told := s.dismiss, s.said
	s.dismiss, s.said = nil, nil
	s.mu.Unlock()
	if len(told) > 0 {
		s.taken(said(s.st.Taken, told))
	}
	for _, key := range keys {
		s.taken(without(s.st.Taken, key))
	}
	if len(told)+len(keys) > 0 {
		if err := s.save(); err != nil {
			log.Printf("settings sync: %v", err)
		}
	}
}

// --- State ---

func newDevice() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func (s *Sync) load() {
	s.st = &state{}
	data, err := os.ReadFile(s.o.File)
	if err != nil || json.Unmarshal(data, s.st) != nil {
		s.st = &state{} // this Mac begins anew
	}
	for key, i := range s.st.Items {
		i.Value = compact(i.Value)
		s.st.Items[key] = i
	}
	for _, d := range []Doc{s.st.Last, s.st.Want, s.st.Got} {
		for key, v := range d {
			d[key] = compact(v)
		}
	}
	s.st.Device = cmp.Or(s.st.Device, newDevice())
	s.taken(s.st.Taken)
}

// save writes the state, if it is another.
func (s *Sync) save() error {
	data, err := json.Marshal(s.st)
	if err != nil || bytes.Equal(data, s.saved) {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(s.o.File), ".tmp-*") // 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // once renamed, nothing
	_, err = f.Write(data)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Rename(f.Name(), s.o.File)
	}
	if err == nil {
		s.saved = data
	}
	return err
}
