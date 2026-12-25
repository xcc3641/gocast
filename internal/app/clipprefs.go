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
	p.clipKeep.Set(s.recording())
	p.clipPaste.Set(p.g.settings.PasteOnReturn())
	p.clipRetention.Set(retentionLabel(s.retention()))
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
		g.row(k, locales.ClipKeep(), locales.ClipKeepHint(), func() {
			ui.Switch(p.clipKeep, "").Label(locales.ClipKeep()).OnChange(func() { s.setRecording(p.clipKeep.Peek()) })
		})
		g.row(k, locales.ClipRetention(), locales.ClipRetentionHint(), func() {
			labels := make([]string, len(clipboard.Retentions))
			for i, r := range clipboard.Retentions {
				labels[i] = retentionLabel(r)
			}
			ui.Select(p.clipRetention, labels).Style(style.Width(120)).Label(locales.ClipRetention()).OnChange(func() {
				if i := slices.Index(labels, p.clipRetention.Peek()); i >= 0 {
					s.setRetention(clipboard.Retentions[i])
				}
			})
		})
		// Pasting on Return: while Gocast may not press ⌘V, the
		// description says so, with a button to System Settings.
		noAX := p.of(func() bool { return p.clipPaste.Get() && !s.trusted() })
		desc := func() rowNote {
			if noAX() {
				return rowNote{text: locales.ClipNoAXHint(), warn: true}
			}
			return rowNote{text: locales.ClipPasteOnEnterHint()}
		}
		under := func() {
			ui.Show(noAX, func() {
				ui.Row().Style(style.Margin(5, 0, 0, 0)).Children(func() { // 8 under the text with the gap
					ui.Button(locales.ClipOpenSettings()).Style(style.Height(24), style.FontSize(12)).OnClick(s.openAccessibility)
				})
			})
		}
		g.rowWith(k, locales.ClipPasteOnEnter(), desc, under, func() {
			ui.Switch(p.clipPaste, "").Label(locales.ClipPasteOnEnter()).OnChange(func() { s.setPasteOnReturn(p.clipPaste.Peek()) })
		})
	})
	groupTitle(k, locales.ClipIgnoredTitle(), locales.ClipIgnoredHint())
	p.ignoredGroup(k)
	cannotClear := p.of(func() bool { return s.store == nil || !s.store.CanClear() })
	ui.Row().Children(func() {
		ui.Button(locales.ClipClear()).Style(style.TextColor(k.danger)).Disabled(cannotClear).OnClick(func() { p.clipConfirm.Set(true) })
	})
}

// ignoredInset is the padding of the card of ignored apps, at either side,
// as it was on the gray block (design.md 4.3).
const ignoredInset = 14

// ignoredGroup lists the ignored apps installed here, one chosen at a
// time, over a bar adding and removing them.
func (p *prefsWindow) ignoredGroup(k tokens) {
	list := p.of(func() []ignoredApp {
		list := p.installedIgnored()
		if !slices.ContainsFunc(list, func(a ignoredApp) bool { return a.id == p.clipIgnoredSel }) {
			p.clipIgnoredSel = ""
		}
		return list
	})
	card(k).Style(style.Padding(6, ignoredInset, 0, ignoredInset), style.Margin(0, 0, 20, 0)).Children(func() {
		ui.Column().Role(ui.RoleList).Label(locales.ClipIgnoredTitle()).Children(func() {
			ui.For(list, func(a ignoredApp) string { return a.id }, func(a ignoredApp) {
				on := p.of(func() bool { return a.id == p.clipIgnoredSel })
				ui.Row().Style(style.Height(36), style.Padding(0, 8), style.Margin(0, -8), style.Radius(6), style.Gap(10), style.Align(style.Center),
					style.Background(func() style.Color { return chosenFill(k, on()) })).
					Role(ui.RoleListItem).AccessSelected(on).Label(a.name).OnClick(func() {
					p.clipIgnoredSel = a.id
					p.changed()
				}).Children(func() {
					ui.DynamicOn(p.of(func() *ui.Bitmap { return p.g.launcher.clip.fileIcon(a.path, 20) }), func(b *ui.Bitmap) {
						if b != nil {
							ui.Image(b).Style(style.Width(20), style.Height(20), style.NoShrink(true)).AccessHidden(true)
						}
					})
					ui.Text(a.name).Style(style.FontSize(13), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
				})
			})
		})
		ui.Show(func() bool { return len(list()) > 0 }, func() {
			ui.Box().Style(style.Height(1), style.Background(k.hairline), style.Margin(6, -ignoredInset, 0, -ignoredInset), style.NoShrink(true))
		})
		ui.Row().Style(style.Height(32), style.Gap(2), style.Align(style.Center)).Children(func() {
			p.barButton(k, "plus", locales.ClipAddApp(), func() bool { return false }, p.addIgnoredApp)
			p.barButton(k, "minus", locales.ClipRemoveApp(), p.of(func() bool { return p.clipIgnoredSel == "" }), func() {
				ids := slices.DeleteFunc(p.g.clip.ignoredApps(), func(id string) bool { return id == p.clipIgnoredSel })
				p.g.clip.setIgnoredApps(ids)
				p.clipIgnoredSel = ""
				p.changed()
			})
		})
	})
}

// barButton is a borderless button with a symbol, 24 by 24, of the bar
// under a list.
func (p *prefsWindow) barButton(k tokens, symbol, label string, disabled func() bool, act func()) {
	b := ui.Box().Style(style.Width(24), style.Height(24), style.Radius(5), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).
		Focusable().Role(ui.RoleButton).Label(label).Tooltip(label).AccessDisabled(disabled).OnClick(func() {
		if !disabled() {
			act()
		}
	})
	b.Style(style.When(func() bool { return !disabled() }, style.Pressed(style.Background(k.selection))))
	b.Children(func() {
		liveSymbol(symbol, 12, func() style.Color {
			if disabled() {
				return k.text.Alpha(0.3)
			}
			return k.text
		})
	})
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
	p.changed()
}

// clearConfirmation asks before clearing the history (design.md 2.8.8,
// copy.md 6.9): Cancel the default, Clear in danger red.
func (p *prefsWindow) clearConfirmation(k tokens) {
	s := p.g.clip
	ui.Dialog(p.clipConfirm, func(panel ui.Element) {
		modalLook(panel)
		body := locales.ClipClearBody()
		if s.store != nil && s.store.Unreadable() {
			body = locales.ClipClearBodyUnreadable()
		}
		ui.Column().Style(style.Width(340), style.Padding(20), style.Gap(6)).Role(ui.RoleAlertDialog).Label(locales.ClipClearTitle()).Children(func() {
			ui.Text(locales.ClipClearTitle()).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
			ui.Text(body).Style(style.FontSize(13), style.TextColor(k.textSecondary))
			ui.Row().Style(style.Margin(10, 0, 0, 0), style.Gap(8)).Children(func() {
				ui.Spacer()
				ui.Button(locales.Cancel()).AutoFocus().OnClick(func() { p.clipConfirm.Set(false) })
				ui.Button(locales.ClipClearConfirm()).Style(style.TextColor(k.danger)).OnClick(func() {
					p.clipConfirm.Set(false)
					s.clear()
				})
			})
		})
	})
}
