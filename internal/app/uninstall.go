package app

// Uninstall…, an app's item of the search panel's Cmd-K menu (design.md
// 2.5c, copy.md 2.2b): with Mole installed and listing the app, a new tab
// of the floating terminal runs mo uninstall for it, where the user sees
// what else Mole would remove and confirms there; else, once the user
// confirms, the app goes to the Trash, from which it can be put back.
// Not for the system's apps, Apple's, nor Gocast.

import (
	"log"
	"os"
	"slices"
	"sync"

	"github.com/egoist/mygo"

	"gocast/internal/presets"
	"gocast/internal/uninstall"
	"gocast/locales"
)

// uninstallPrefix starts the preset ID of the tab running Mole for an app
// (never a preset's, which are hex).
const uninstallPrefix = "uninstall:"

var (
	// sysMole finds Mole and the apps it lists, off the main thread: ""
	// without Mole. GOCAST_MOLE=off makes it not found, for trying the
	// Trash on a Mac that has it (docs/dev-notes.md).
	sysMole = func() (mo string, list []uninstall.Entry) {
		if os.Getenv("GOCAST_MOLE") == "off" {
			return "", nil
		}
		mo = findMole()
		if mo == "" {
			return "", nil
		}
		list, err := uninstall.List(mo)
		if err != nil {
			log.Printf("mo uninstall --list: %v", err)
		}
		return mo, list
	}
	// moleDryRun has the tab run mo uninstall --dry-run, which changes
	// nothing: GOCAST_MOLE=dry-run, for trying the tab.
	moleDryRun = func() bool { return os.Getenv("GOCAST_MOLE") == "dry-run" }
	// sysConfirmTrashApp asks before the app named name goes to the Trash
	// (copy.md 2.2b): the system's alert, as Close All Terminals'.
	sysConfirmTrashApp = confirmTrashApp
	// sysSelfBundle is the .app bundle Gocast runs from, "" for none.
	sysSelfBundle = sync.OnceValue(func() string {
		exe, err := os.Executable()
		if err != nil {
			return ""
		}
		return uninstall.BundleOf(exe)
	})
)

// moleFound is the Mole found last, kept while it is there: looking
// through the login shell takes a second or more; not finding it is not
// kept, for Mole installed since.
var moleFound struct {
	sync.Mutex
	path string
}

// findMole finds Mole, as the one found last while it is there.
func findMole() string {
	moleFound.Lock()
	defer moleFound.Unlock()
	if p := moleFound.path; p != "" {
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	moleFound.path = uninstall.Find(presets.UserShell())
	return moleFound.path
}

// moleCache is what sysMole found, once for each time the panel shows
// (launcher.gen); then are what waits for it.
type moleCache struct {
	gen  int
	done bool
	mo   string
	list []uninstall.Entry
	then []func(mo string, list []uninstall.Entry)
}

// uninstallable reports whether the menu offers Uninstall… for app.
func uninstallable(app mygo.InstalledApp) bool {
	return !uninstall.Protected(app.ID, app.Path, identifier, sysSelfBundle())
}

// uninstallAction is the Cmd-K menu's Uninstall… for the app chosen, but
// the system's, Apple's and Gocast: the menu's last, after a separator, in
// the system's red (danger; design.md 2.5c).
func (l *launcher) uninstallAction() (action, bool) {
	e, ok := l.current()
	if !ok || e.app == nil || e.calc || !uninstallable(*e.app) {
		return action{}, false
	}
	app := *e.app
	return action{"trash", locales.ActionUninstall(), nil, func() { l.uninstall(app) }, true}, true
}

// prefetchMole starts looking for Mole as the menu opens with Uninstall…
// in it, for the user not to wait once they choose it.
func (l *launcher) prefetchMole() {
	if _, ok := l.uninstallAction(); ok {
		l.withMole(nil)
	}
}

// withMole runs fn with Mole and the apps it lists, at once when found
// since the panel showed, else once found (off the main thread).
func (l *launcher) withMole(fn func(mo string, list []uninstall.Entry)) {
	c := l.mole
	if c != nil && c.gen == l.shows {
		switch {
		case fn == nil:
		case c.done:
			fn(c.mo, c.list)
		default:
			c.then = append(c.then, fn)
		}
		return
	}
	c = &moleCache{gen: l.shows}
	if fn != nil {
		c.then = append(c.then, fn)
	}
	l.mole = c
	sysBackground(l.g, func() func() {
		mo, list := sysMole()
		return func() {
			c.done, c.mo, c.list = true, mo, list
			then := c.then
			c.then = nil
			for _, f := range then {
				f(mo, list)
			}
		}
	})
}

// uninstall uninstalls app, the panel hidden: with Mole in a new tab of
// the floating terminal, where Mole lists the app; else in the Trash,
// once the user confirms.
func (l *launcher) uninstall(app mygo.InstalledApp) {
	l.hideForAction()
	l.withMole(func(mo string, list []uninstall.Entry) {
		if mo != "" {
			if arg, ok := uninstall.Arg(list, app.Path); ok {
				l.g.term.openCommand(uninstallPreset(app, mo, arg))
				return
			}
		}
		l.trashApp(app)
	})
}

// uninstallPreset is the tab that has Mole (at mo) uninstall app, which
// it names arg: 「卸载 {应用名}」, in the default folder. Once Mole ends,
// the tab stays, a plain terminal, for its last words to be read
// (presets.After).
func uninstallPreset(app mygo.InstalledApp, mo, arg string) presets.Preset {
	return presets.Preset{
		ID:      uninstallPrefix + app.ID,
		Name:    locales.UninstallTabTitle(app.Name),
		Command: uninstall.Command(mo, arg, moleDryRun()),
	}
}

// openCommand opens a tab running pr, which no preset of Settings is,
// and shows the panel on it.
func (p *termPanel) openCommand(pr presets.Preset) {
	p.newTab(&pr)
	if p.win != nil { // nil: in a test
		p.show()
	}
}

// trashApp moves app to the Trash once the user confirmed, where Finder
// can put it back; it leaves the search at once. When it can't (an app
// of another user, or root's), the panel says so (copy.md 2.2b).
func (l *launcher) trashApp(app mygo.InstalledApp) {
	if !sysConfirmTrashApp(app.Name) {
		return
	}
	sysBackground(l.g, func() func() {
		err := sysTrash(app.Path)
		return func() {
			if err != nil {
				log.Printf("trash %s: %v", app.Path, err)
				l.showForAction()
				l.sayAction(actionNotice{icon: "exclamationmark.triangle", warning: true,
					text: locales.UninstallTrashFailed(app.Name), long: true})
				return
			}
			l.appGone(app.Path)
		}
	})
}

// appGone takes the app at path out of the search, until the apps are
// listed again as the panel shows.
func (l *launcher) appGone(path string) {
	i := slices.IndexFunc(l.apps, func(a mygo.InstalledApp) bool { return a.Path == path })
	if i < 0 {
		return
	}
	l.apps = slices.Delete(l.apps, i, i+1)
	if i < len(l.alts) {
		l.alts = slices.Delete(l.alts, i, i+1)
	}
	if i < len(l.places) {
		l.places = slices.Delete(l.places, i, i+1)
	}
	l.rebuild()
}

// confirmTrashApp is sysConfirmTrashApp: the system's alert, Gocast in
// front, Move to Trash red, Cancel the default for Return and Escape.
func confirmTrashApp(name string) bool {
	mygo.App.Focus()
	r, err := mygo.Dialog.Message(mygo.MessageOptions{
		Message:            locales.UninstallTrashTitle(name),
		Detail:             locales.UninstallTrashDetail(),
		Buttons:            []string{locales.UninstallTrashConfirm(), locales.Cancel()},
		DefaultButton:      1,
		CancelButton:       1,
		DestructiveButtons: []int{0},
	})
	return err == nil && r.Button == 0
}
