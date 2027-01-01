package app

// generalprefs.go is Settings › General (design.md 4.4).

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/shortcut"
	"gocast/locales"
)

// searchOnlyHint is the note under "Show only the search field", with the
// search panel's shortcut as registered, else as set (copy.md 4.3).
func searchOnlyHint(registered, set string) string {
	if registered == "" {
		registered = set
	}
	return locales.GeneralSearchOnlyHint(shortcut.Glyphs(registered))
}

func (p *prefsWindow) generalPage(k tokens) {
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralLogin(), locales.GeneralLoginHint(), func() {
			setSwitch(k, p.login, locales.GeneralLogin()).OnChange(func() {
				if err := mygo.App.SetOpenAtLogin(p.login.Peek()); err != nil {
					log.Printf("open at login: %v", err)
					if p.g.loadPresets() { // edited by hand meanwhile
						p.g.presetsChanged()
					}
					p.login.Set(mygo.App.OpenAtLogin())
				}
			})
		})
		// Off: checks only as asked; a version downloaded stays ready
		// (design.md 4.4, 4.5).
		g.row(k, locales.GeneralAutoUpdate(), locales.GeneralAutoUpdateHint(), func() {
			setSwitch(k, p.autoUpdate, locales.GeneralAutoUpdate()).OnChange(func() {
				p.g.setAutoUpdates(p.autoUpdate.Peek())
			})
		})
		// Right under it, dimmed while it is off or this build can't
		// update itself: its value kept, and of no effect (design.md 4.4).
		off := p.of(func() bool { return !p.autoUpdate.Get() || !p.g.updates.canUpdate() })
		g.rowOff(k, off, locales.GeneralAutoRelaunch(), locales.GeneralAutoRelaunchHint(), func() {
			setSwitch(k, p.autoRelaunch, locales.GeneralAutoRelaunch()).OnChange(func() {
				p.g.setAutoRelaunch(p.autoRelaunch.Peek())
			})
		})
		// Taken as the panel next shows (design.md 4.4).
		hint := p.of(func() rowNote { return rowNote{text: searchOnlyHint(p.g.launcherKey, p.g.settings.Launcher())} })
		g.rowWith(k, locales.GeneralSearchOnly(), hint, nil, func() {
			setSwitch(k, p.searchOnly, locales.GeneralSearchOnly()).OnChange(func() {
				p.g.settings.SearchOnly = p.searchOnly.Peek()
				p.g.saveSettings()
			})
		})
		// Off: no card, no fetching; the rates kept stay (design.md 4.4).
		g.row(k, locales.GeneralCalculator(), locales.GeneralCalculatorHint(), func() {
			setSwitch(k, p.calculator, locales.GeneralCalculator()).OnChange(func() {
				p.g.calc.setOn(p.calculator.Peek())
			})
		})
	})
	// Keep Awake's one switch, a group of its own with no title: at once,
	// to a session running too, saying nothing (design.md 2.10).
	newGroup(k, func(g *group) {
		g.row(k, locales.AwakeScreenOff(), locales.AwakeScreenOffNote(), func() {
			setSwitch(k, p.screenOff, locales.AwakeScreenOff()).OnChange(func() {
				if !p.g.setAwakeScreenOff(p.screenOff.Peek()) {
					p.screenOff.Set(p.g.settings.AwakeScreenOff)
				}
			})
		})
	})
	p.cliGroup(k)
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralAppearance(), "", func() {
			ui.Text(locales.GeneralAppearanceHint()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		})
	})
}
