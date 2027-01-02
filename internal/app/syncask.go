package app

// Asking for iCloud Drive again (design.md 4.4). The system asks the user
// once whether Gocast may read it, and keeps the answer: after a no it only
// refuses. tccutil has it forget Gocast's answer, with no password. A
// process once refused stays so even then (tried on macOS 26, January 2027),
// so Gocast opens again, and is asked about as it first looks.

import (
	"context"
	"log"
	"os"
	"os/exec"
	"slices"
	"time"

	"github.com/egoist/mygo"
)

// reopenedToAskArg tells a Gocast that Allow Access… opened it: it shows
// Settings › Sync again.
const reopenedToAskArg = "--relaunched-to-ask"

var (
	sysReopenedToAsk = func() bool { return slices.Contains(os.Args[1:], reopenedToAskArg) }
	sysReopenToAsk   = func() { mygo.App.Relaunch(reopenedToAskArg) }
	// sysForgetICloud has the system forget what the user said of iCloud
	// Drive, off the main thread.
	sysForgetICloud = func(done func(error)) {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			out, err := exec.CommandContext(ctx, "/usr/bin/tccutil", "reset", "FileProviderDomain", identifier).CombinedOutput()
			if err != nil {
				log.Printf("icloud: asking again: %v: %s", err, out)
			}
			mygo.RunOnMain(func() { done(err) })
		}()
	}
)

// askICloud is Allow Access…: Gocast opens again, and the system asks. The
// user is asked first where that ends commands of the floating terminal.
func (g *gocast) askICloud() {
	if g.askingCloud || !g.mayReopen() {
		return
	}
	g.askingCloud = true
	sysForgetICloud(func(err error) {
		g.askingCloud = false
		if g.askFailed = err != nil; g.askFailed {
			g.prefsChanged()
			return
		}
		sysReopenToAsk()
	})
}

// askInVain reports whether the system asks no one, whatever Allow Access…
// does: System Settings is what is left.
func (g *gocast) askInVain() bool {
	return g.askFailed || sysReopenedToAsk() && !g.sync.pace.answered && !g.settingsShow.pace.answered
}
