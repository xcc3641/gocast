package app

// clipprefs.go is Settings › Clipboard (design.md 4.4, copy.md 6.8):
// recording, how long items are kept, pasting on Return, the apps whose
// copies are not kept, and clearing the history.

import (
	"log"
	"path/filepath"
	"slices"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/apps"
	"gocast/internal/clipboard"
	"gocast/locales"
)

// retentionLabel names how long unpinned items are kept.
func retentionLabel(r clipboard.Retention) string {
	switch r {
	case clipboard.RetainDay:
		return locales.ClipRetentionDay()
	case clipboard.RetainWeek:
		return locales.ClipRetentionWeek()
	case clipboard.Retain3Months:
		return locales.ClipRetention3Months()
	case clipboard.RetainForever:
		return locales.ClipRetentionForever()
	}
	return locales.ClipRetentionMonth()
}

// loadClipboard reads the page's settings, as it shows.
func (p *prefsWindow) loadClipboard() {
	s := p.g.clip
	p.clipKeep = s.recording()
	p.clipPaste = p.g.settings.PasteOnReturn()
	p.clipRetention = retentionLabel(s.retention())
	if !p.g.launcher.loaded {
		p.g.launcher.load() // the apps, to show the ignored ones
	}
}

// ignoredApp is an app whose copies are not kept, installed on this Mac.
type ignoredApp struct{ id, name, path string }

// installedIgnored are the ignored apps installed here, in the list's
// order: those not installed stay in the list, unshown (design.md 4.4).
func (p *prefsWindow) installedIgnored() []ignoredApp {
	var out []ignoredApp
	for _, id := range p.g.clip.ignoredApps() {
		path := appPathOf(p.g.launcher, id)
		if path == "" {
			continue
		}
		name := strings.TrimSuffix(filepath.Base(path), ".app")
		for _, a := range p.g.launcher.apps {
			if a.ID == id {
				name = a.Name
			}
		}
		out = append(out, ignoredApp{id, name, path})
	}
	return out
}

func (p *prefsWindow) clipboardPage(k tokens) {
	s := p.g.clip
	newGroup(k, func(g *group) {
		g.row(k, locales.ClipKeep(), locales.ClipKeepHint(), k.textSecondary, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.clipKeep in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.clipKeep).Label(locales.ClipKeep()).Changed() {
				s.setRecording(p.clipKeep)
			}
		})
		g.row(k, locales.ClipRetention(), locales.ClipRetentionHint(), k.textSecondary, func() {
			labels := make([]string, len(clipboard.Retentions))
			for i, r := range clipboard.Retentions {
				labels[i] = retentionLabel(r)
			}
			// TODO(mygo 1.0): ui.Select takes a signal in 1.0, not a pointer: keep p.clipRetention in a *ui.Signal and pass it
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Select(&p.clipRetention, labels).Style(style.Width(120)).Label(locales.ClipRetention()).Changed() {
				if i := slices.Index(labels, p.clipRetention); i >= 0 {
					s.setRetention(clipboard.Retentions[i])
				}
			}
		})
		// Pasting on Return: while Gocast may not press ⌘V, the
		// description says so, with a button to System Settings.
		desc, descColor, under := locales.ClipPasteOnEnterHint(), k.textSecondary, func() {}
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if p.clipPaste && !s.trusted() {
			desc, descColor = locales.ClipNoAXHint(), k.warning
			under = func() {
				ui.Row().Style(style.Margin(5, 0, 0, 0)).Children(func() { // 8 under the text with the gap
					ui.Button(locales.ClipOpenSettings()).Style(style.Height(24), style.FontSize(12)).OnClick(s.openAccessibility)
				})
			}
		}
		g.rowWith(k, locales.ClipPasteOnEnter(), desc, descColor, under, func() {
			// TODO(mygo 1.0): ui.Switch takes a signal in 1.0, not a pointer: keep p.clipPaste in a *ui.Signal and pass it
			// TODO(mygo 1.0): ui.Switch takes a label in 1.0, as Checkbox does: ui.Switch(on, "Label")
			// TODO(mygo 1.0): Changed() is gone: .OnChange(fn) runs after the user changes the widget's value; ui.Watch or ui.Effect on its signal follow the app's writes too
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if ui.Switch(&p.clipPaste).Label(locales.ClipPasteOnEnter()).Changed() {
				s.setPasteOnReturn(p.clipPaste)
			}
		})
	})
	groupTitle(k, locales.ClipIgnoredTitle(), locales.ClipIgnoredHint())
	p.ignoredGroup(k)
	canClear := s.store != nil && s.store.CanClear()
	ui.Row().Children(func() {
		// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Button(locales.ClipClear()).Style(style.TextColor(k.danger)).Disabled(!canClear).OnClick(func() { p.clipConfirm = true })
	})
}

// ignoredInset is the padding of the card of ignored apps, at either side,
// as it was on the gray block (design.md 4.3).
const ignoredInset = 14

// ignoredGroup lists the ignored apps installed here, one chosen at a
// time, over a bar adding and removing them.
func (p *prefsWindow) ignoredGroup(k tokens) {
	c := ui.Current()
	list := p.installedIgnored()
	if !slices.ContainsFunc(list, func(a ignoredApp) bool { return a.id == p.clipIgnoredSel }) {
		p.clipIgnoredSel = ""
	}
	card(k).Style(style.Padding(6, ignoredInset, 0, ignoredInset), style.Margin(0, 0, 20, 0)).Children(func() {
		ui.Column().Role(ui.RoleList).Label(locales.ClipIgnoredTitle()).Children(func() {
			// TODO(mygo 1.0): this loop runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			for _, a := range list {
				id := a.id
				on := id == p.clipIgnoredSel
				// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
				c.Key(id)
				r := ui.Row().Style(style.Height(36), style.Padding(0, 8), style.Margin(0, -8), style.Radius(6), style.Gap(10), style.Align(style.Center)).
					Role(ui.RoleListItem).AccessSelected(on).Label(a.name).OnClick(func() { p.clipIgnoredSel = id })
				if on {
					// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
					r.Background(k.selection)
				}
				r.Children(func() {
					if b := p.g.launcher.clip.fileIcon(a.path, 20); b != nil {
						ui.Image(b).Style(style.Width(20), style.Height(20), style.NoShrink(true)).AccessHidden(true)
					}
					// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
					ui.Text(a.name).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				})
			}
		})
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if len(list) > 0 {
			// TODO(mygo 1.0): .Background(k.hairline) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Box().Style(style.Height(1), style.Background(k.hairline), style.Margin(6, -ignoredInset, 0, -ignoredInset), style.NoShrink(true))
		}
		ui.Row().Style(style.Height(32), style.Gap(2), style.Align(style.Center)).Children(func() {
			p.barButton(k, "plus", locales.ClipAddApp(), false, p.addIgnoredApp)
			p.barButton(k, "minus", locales.ClipRemoveApp(), p.clipIgnoredSel == "", func() {
				ids := slices.DeleteFunc(p.g.clip.ignoredApps(), func(id string) bool { return id == p.clipIgnoredSel })
				p.g.clip.setIgnoredApps(ids)
				p.clipIgnoredSel = ""
			})
		})
	})
}

// barButton is a borderless button with a symbol, 24 by 24, of the bar
// under a list.
func (p *prefsWindow) barButton(k tokens, symbol, label string, disabled bool, act func()) {
	b := ui.Box().Style(style.Width(24), style.Height(24), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Focusable().Role(ui.RoleButton).Label(label).Tooltip(label)
	color := k.text
	if disabled {
		color = k.text.Alpha(0.3)
		b.AccessDisabled(true)
	} else {
		// TODO(mygo 1.0): Pressed() is gone: style the press with s.Pressed(…), or use .OnPointer
		if b.Pressed() {
			// TODO(mygo 1.0): .Background is an attribute now: put s.Background(…) in the element's Style, given a signal or a function of the state
			b.Background(k.selection)
		}
		b.OnClick(act)
	}
	b.Children(func() { sfsymbols.Symbol(symbol).Size(12).Color(color) })
}

// addIgnoredApp asks for an app, in the Applications folder, whose copies
// the history is not to keep.
func (p *prefsWindow) addIgnoredApp() {
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
		Parent: p.win, DefaultPath: "/Applications", ButtonLabel: locales.ClipAddButton(),
		Filters: []mygo.FileFilter{{Name: locales.ClipAddApp(), Extensions: []string{"app"}}},
	})
	if err != nil {
		log.Print(err)
		return
	}
	if len(paths) == 0 {
		return
	}
	id := apps.BundleID(paths[0])
	if id == "" {
		return
	}
	ids := p.g.clip.ignoredApps()
	if !slices.Contains(ids, id) {
		p.g.clip.setIgnoredApps(append(ids, id))
	}
	p.clipIgnoredSel = id
	// TODO(mygo 1.0): w.Invalidate() only repaints in 1.0, and runs no view again: keep what the view shows in signals, and set them (from a goroutine, in c.Post or w.Update)
	p.win.Invalidate()
}

// clearConfirmation asks before clearing the history (design.md 2.8.8,
// copy.md 6.9): Cancel the default, Clear in danger red.
func (p *prefsWindow) clearConfirmation(k tokens) {
	if !p.clipConfirm {
		return
	}
	s := p.g.clip
	body := locales.ClipClearBody()
	if s.store != nil && s.store.Unreadable() {
		body = locales.ClipClearBodyUnreadable()
	}
	// TODO(mygo 1.0): ui.Modal takes a signal in 1.0, not a pointer: keep p.clipConfirm in a *ui.Signal and pass it
	// TODO(mygo 1.0): ui.Modal is gone: use ui.Dialog(open, func(panel ui.Element) { … })
	ui.Modal(&p.clipConfirm, func() {
		ui.Column().Style(style.Width(340), style.Padding(20), style.Gap(6)).Role(ui.RoleAlertDialog).Label(locales.ClipClearTitle()).Children(func() {
			// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(locales.ClipClearTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			// TODO(mygo 1.0): .TextColor(k.textSecondary) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(body).Style(style.FontSize(13), style.TextColor(k.textSecondary))
			ui.Row().Style(style.Margin(10, 0, 0, 0), style.Gap(8)).Children(func() {
				ui.Spacer()
				ui.Button(locales.Cancel()).AutoFocus().OnClick(func() { p.clipConfirm = false })
				// TODO(mygo 1.0): .TextColor(k.danger) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Button(locales.ClipClearConfirm()).Style(style.TextColor(k.danger)).OnClick(func() {
					p.clipConfirm = false
					s.clear()
				})
			})
		})
	})
}
