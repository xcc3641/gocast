package app

// Settings › General's row that installs the gocast command (design.md
// 4.4, copy.md 26.5): what it shows and does, over a cliInstaller, which
// does the work.

import (
	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// cliState is how the gocast command stands on this Mac.
type cliState int

const (
	cliNone     cliState = iota // not installed, or installed and broken
	cliOurs                     // installed by Gocast, and works
	cliHomebrew                 // installed with Homebrew, which removes it
	cliAnother                  // a gocast command that is not Gocast's
)

// cliStatus is the state, and where the other command is (cliAnother).
type cliStatus struct {
	state cliState
	path  string
}

// cliResult is how installing or removing the command ended.
type cliResult int

const (
	cliDone      cliResult = iota
	cliCancelled           // in the system's password dialog: nothing is said
	cliFailed
)

// cliInstaller installs the gocast command. All of it is called on the
// main thread.
type cliInstaller interface {
	// Status looks how the command stands now, without waiting: Settings
	// asks each time it shows the row.
	Status() cliStatus
	// Install and Remove return at once, and call done on the main thread
	// once it ended, however long the user takes for the password.
	Install(done func(cliResult))
	Remove(done func(cliResult))
}

// cliRow is what the row knows: the command as it stood last, whether it
// is being installed or removed, and which of the two failed last.
type cliRow struct {
	status                      cliStatus
	busy                        bool
	installFailed, removeFailed bool
}

// checkCLI looks again how the command stands; with no installer (tests),
// it is not installed.
func (p *prefsWindow) checkCLI() {
	p.cli.status = cliStatus{}
	if p.g.cliInstall != nil {
		p.cli.status = p.g.cliInstall.Status()
	}
	p.changed()
}

// enterGeneral looks again as the General page is opened: what failed
// before is no longer said (design.md 4.4).
func (p *prefsWindow) enterGeneral() {
	p.cli.installFailed, p.cli.removeFailed = false, false
	p.checkCLI()
}

// clickCLI is the row's button: Install, or Remove where it is installed.
// With another gocast command still in the way, it only looks again.
func (p *prefsWindow) clickCLI() {
	r := &p.cli
	if p.g.cliInstall == nil || r.busy {
		return
	}
	p.enterGeneral()
	run, failed := p.g.cliInstall.Install, &r.installFailed
	switch r.status.state {
	case cliOurs:
		run, failed = p.g.cliInstall.Remove, &r.removeFailed
	case cliHomebrew, cliAnother:
		return
	}
	r.busy = true
	p.changed()
	run(func(res cliResult) {
		r.busy = false
		*failed = res == cliFailed
		p.checkCLI()
		if p.win != nil && p.win.IsVisible() {
			// macOS's password dialog leaves another app in front.
			mygo.App.Focus()
			p.win.Focus()
		}
	})
}

// note is the text under the row's name: what failed, while it still
// stands so, else how the command stands.
func (r *cliRow) note() rowNote {
	switch r.status.state {
	case cliOurs:
		if r.removeFailed {
			return rowNote{text: locales.CliRemoveFailed(), warn: true}
		}
		return rowNote{text: locales.CliInstalled()}
	case cliHomebrew:
		return rowNote{text: locales.CliHomebrew()}
	case cliAnother:
		return rowNote{text: locales.CliOther(r.status.path), warn: true}
	}
	if r.installFailed {
		return rowNote{text: locales.CliInstallFailed(), warn: true}
	}
	return rowNote{text: locales.CliHint()}
}

// cliGroup is the row, in a group of its own.
func (p *prefsWindow) cliGroup(k tokens) {
	newGroup(k, func(g *group) {
		g.rowWith(k, locales.CliTitle(), p.of(p.cli.note), nil, func() {
			dyn(&p.model, func() cliState { return p.cli.status.state }, func(st cliState) {
				label := locales.CliInstall()
				switch st {
				case cliHomebrew:
					return
				case cliOurs:
					label = locales.CliRemove()
				}
				ui.Button(label).Style(style.Height(24), style.FontSize(12), style.NoShrink(true)).
					Disabled(p.of(func() bool { return p.cli.busy })).OnClick(p.clickCLI)
			})
		})
	})
}
