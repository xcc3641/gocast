package app

// Asking for iCloud Drive again (design.md 4.4). The system asks the user
// once whether Gocast may read it, and keeps the answer: after a no it only
// refuses. Having Gocast's own answer forgotten (tccutil, which needs no
// password for that) has it ask once more.

import (
	"context"
	"errors"
	"log"
	"os/exec"
	"time"

	"github.com/egoist/mygo"

	"gocast/internal/notesync"
)

// cloudAsk is how the question of iCloud Drive stands. The zero value: not
// asked again.
type cloudAsk struct {
	asking bool // the system asks, as Gocast asked it to
	// failed: the system refused and asked no one: System Settings is what
	// is left.
	failed bool
	// turnedOn: a switch was just turned on. Refused without the user being
	// asked, Gocast asks by itself.
	turnedOn bool
}

// sysAskICloud has the system forget what the user said of iCloud Drive and
// reads it, for the system to ask, off the main thread. asked is whether it
// took as long as it takes the user to answer.
var sysAskICloud = func(done func(asked bool, err error)) {
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, "/usr/bin/tccutil", "reset", "FileProviderDomain", identifier).CombinedOutput()
		if err != nil {
			log.Printf("icloud: asking again: %v: %s", err, out)
		}
		start := time.Now()
		cloud, _ := iCloudFolder()
		if err = cloud.Open(false); !errors.Is(err, notesync.ErrNoPermission) {
			err = nil // what else is wrong, the syncs say
		}
		asked := time.Since(start) >= syncPaceFor
		mygo.RunOnMain(func() { done(asked, err) })
	}()
}

// askICloud is Allow Access…: the system asks again, and the syncs go on
// from the answer.
func (g *gocast) askICloud() {
	if g.cloudAsk.asking {
		return
	}
	g.cloudAsk = cloudAsk{asking: true}
	g.prefsChanged()
	sysAskICloud(func(asked bool, err error) {
		g.cloudAsk = cloudAsk{failed: err != nil && !asked}
		if err == nil {
			now := sysSyncNow()
			if g.settings.SyncNotes {
				g.sync.pace.begin(now)
			}
			if g.settings.SyncSettings {
				g.settingsShow.pace.begin(now)
			}
		}
		g.checkSync()
	})
}

// followAsk follows what the syncs say of iCloud Drive: with it refused as a
// switch is turned on, and no one asked, the no is an old one.
func (g *gocast) followAsk() {
	refused, waiting := false, false
	for _, s := range []*syncShow{&g.sync, &g.settingsShow} {
		refused = refused || s.pace.raw.State == notesync.NoPermission && !s.pace.answered
		waiting = waiting || s.pace.raw.State == notesync.Asking
	}
	a := &g.cloudAsk
	switch {
	case a.asking, waiting, !a.turnedOn:
	case refused:
		g.askICloud()
	default:
		// Off, a sync says nothing: the switch is on, its sync not begun.
		if g.sync.pace.raw.State != notesync.Off || g.settingsShow.pace.raw.State != notesync.Off {
			a.turnedOn = false
		}
	}
}
