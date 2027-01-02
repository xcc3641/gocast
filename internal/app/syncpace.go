package app

import (
	"time"

	"gocast/internal/notesync"
)

// syncPaceFor is how long syncing, or the wait for the system's question,
// goes on before it is said, and how long Syncing… then stays at least
// (design.md 4.4).
const syncPaceFor = time.Second

// syncPace turns how the sync stands into what is shown of it, for the
// status not to flicker as notes are saved while they are typed: Syncing
// shows once it was busy for syncPaceFor, and stays as long at least;
// Asking shows once the system took as long to answer, as it asks the user
// then. Until then what showed before stays. Right after the sync was
// turned on, or a button was clicked (begin), Syncing shows at once. The
// zero value is a sync that is off. It reads no clock: each call says the
// time.
type syncPace struct {
	raw notesync.Status
	// since is when raw became this state, busy when it became busy
	// (Asking or Syncing), as long as it is.
	since, busy time.Time
	// answered: the system took its time to let Gocast read iCloud Drive,
	// or to refuse: it asked the user, since Gocast opened.
	answered bool
	shown    notesync.Status
	shownAt  time.Time // when shown became this state
}

// busyState reports whether the sync is at work.
func busyState(s notesync.State) bool { return s == notesync.Asking || s == notesync.Syncing }

// feed takes how the sync stands now.
func (p *syncPace) feed(st notesync.Status, now time.Time) {
	if st.State != p.raw.State {
		p.answered = p.answered || p.raw.State == notesync.Asking && now.Sub(p.since) >= syncPaceFor
		p.since = now
		if busyState(st.State) && !busyState(p.raw.State) {
			p.busy = now
		}
	}
	p.raw = st
}

// begin shows Syncing at once: the user turned the sync on, or clicked a
// button that has it go on.
func (p *syncPace) begin(now time.Time) { p.show(notesync.Status{State: notesync.Syncing}, now) }

func (p *syncPace) show(st notesync.Status, now time.Time) {
	if st.State != p.shown.State {
		p.shownAt = now
	}
	p.shown = st
}

// at is what to show now, and when to ask again, zero for not before the
// next feed.
func (p *syncPace) at(now time.Time) (st notesync.Status, again time.Time) {
	held := p.shownAt.Add(syncPaceFor) // Syncing stays till then
	switch raw := p.raw.State; {
	case raw == notesync.Off:
		p.show(p.raw, now)
	case raw == notesync.Asking && now.Sub(p.since) >= syncPaceFor:
		p.show(p.raw, now)
	case busyState(raw):
		// Off before, or the question answered: nothing to keep.
		if p.shown.State == notesync.Off || p.shown.State == notesync.Asking || now.Sub(p.busy) >= syncPaceFor {
			p.show(notesync.Status{State: notesync.Syncing}, now)
		}
		if p.shown.State != notesync.Syncing {
			again = p.busy.Add(syncPaceFor)
		}
		if ask := p.since.Add(syncPaceFor); raw == notesync.Asking && (again.IsZero() || ask.Before(again)) {
			again = ask
		}
	case p.shown.State == notesync.Syncing && now.Before(held):
		again = held
	default:
		p.show(p.raw, now)
	}
	return p.shown, again
}
