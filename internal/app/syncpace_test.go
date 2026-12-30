package app

import (
	"testing"
	"time"

	"gocast/internal/notesync"
)

// paceStep is a moment of a sync: at, in milliseconds, how it stands
// is raw, the user clicking first if begin, and shown is what shows then.
type paceStep struct {
	at    int
	raw   notesync.State
	begin bool
	shown notesync.State
}

func TestSyncPace(t *testing.T) {
	// Syncing shows once it was busy for a second, for a second at least,
	// and at once after a click; the system's question once it took as
	// long (design.md 4.4).
	const (
		off, asking, syncing, synced = notesync.Off, notesync.Asking, notesync.Syncing, notesync.Synced
		missing, failed, denied      = notesync.Missing, notesync.Failed, notesync.NoPermission
	)
	for name, steps := range map[string][]paceStep{
		"short saves while typing do not show": {
			{0, synced, false, synced}, {100, syncing, false, synced}, {600, synced, false, synced},
			{700, syncing, false, synced}, {1600, syncing, false, synced}, {1650, synced, false, synced},
		},
		"a long one shows after a second, for a second": {
			{0, synced, false, synced}, {100, syncing, false, synced}, {1099, syncing, false, synced}, {1100, syncing, false, syncing},
			{1200, synced, false, syncing}, {2099, synced, false, syncing}, {2100, synced, false, synced},
		},
		"turned on, it shows at once": {
			{0, off, false, off}, {100, off, true, off}, {110, asking, false, syncing}, {200, syncing, false, syncing},
			{300, synced, false, syncing}, {1110, synced, false, synced},
		},
		"the question shows after a second, and goes as it is answered": {
			{0, off, false, off}, {0, asking, false, syncing}, {999, asking, false, syncing}, {1000, asking, false, asking},
			{9000, syncing, false, syncing}, {9100, synced, false, syncing}, {10000, synced, false, synced},
		},
		"answered no": {
			{0, off, false, off}, {0, asking, false, syncing}, {1000, asking, false, asking}, {3000, denied, false, denied},
		},
		"a look at a stop that is still there does not show": {
			{0, denied, false, denied}, {500, syncing, false, denied}, {600, denied, false, denied},
		},
		"Try Again answers the click, though it fails at once": {
			{0, failed, false, failed}, {5000, failed, true, syncing}, {5010, failed, false, syncing}, {6000, failed, false, failed},
		},
		"put back": {
			{0, missing, false, missing}, {5000, missing, true, syncing}, {5100, syncing, false, syncing}, {9000, synced, false, synced},
		},
		"turned off, nothing stays": {
			{0, off, false, off}, {0, syncing, false, syncing}, {100, off, false, off},
		},
	} {
		var p syncPace
		start := time.Unix(1000, 0)
		for i, s := range steps {
			now := start.Add(time.Duration(s.at) * time.Millisecond)
			p.feed(notesync.Status{State: s.raw}, now)
			if s.begin {
				p.begin(now)
			}
			got, again := p.at(now)
			if got.State != s.shown {
				t.Errorf("%s: at %d ms: %v, want %v", name, s.at, got.State, s.shown)
			}
			if !again.IsZero() && !again.After(now) {
				t.Errorf("%s: at %d ms: again at %v, not later", name, s.at, again)
			}
			// What changes with time alone changes when at said it would.
			if i+1 < len(steps) && steps[i+1].raw == s.raw && !steps[i+1].begin && steps[i+1].shown != s.shown {
				if next := start.Add(time.Duration(steps[i+1].at) * time.Millisecond); !again.Equal(next) {
					t.Errorf("%s: at %d ms: again at %v, want %v", name, s.at, again.Sub(start), next.Sub(start))
				}
			}
		}
	}
}
