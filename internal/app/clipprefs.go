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
	p.clipKeep.Set(s.recording())
	p.pastes().Set(p.g.settings.PasteOnReturn())
	p.clipRetention.Set(retentionLabel(s.retention()))
	if !p.g.launcher.loaded {
		p.g.launcher.load() // the apps, to show the ignored ones
	}
}

// pastes is the signal of the switch "Press Return to paste".
func (p *prefsWindow) pastes() *ui.Signal[bool] {
	return p.on(&p.g.settings.ClipboardCopyOnly, false)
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
			setSwitch(k, p.clipKeep, locales.ClipKeep()).OnChange(func() { s.setRecording(p.clipKeep.Peek()) })
		})
		g.row(k, locales.ClipRetention(), locales.ClipRetentionHint(), func() {
			setDropdown(k, locales.ClipRetention(), p.clipRetention.Get, func(m *ui.Menu) {
				for _, r := range clipboard.Retentions {
					label := retentionLabel(r)
					m.Item(label).Radio(label == p.clipRetention.Peek()).OnClick(func() {
						p.clipRetention.Set(label)
						s.setRetention(r)
					})
				}
			})
		})
		// Pasting on Return: while Gocast may not press ⌘V, the
		// description says so, with a button to System Settings.
		paste := p.pastes()
		noAX := p.of(func() bool { return paste.Get() && !s.trusted() })
		desc := func() rowNote {
			if noAX() {
				return rowNote{text: locales.ClipNoAXHint(), warn: true}
			}
			return rowNote{text: locales.ClipPasteOnEnterHint()}
		}
		under := func() {
			ui.Show(noAX, func() {
				ui.Row().Style(style.Margin(5, 0, 0, 0)).Children(func() { // 8 under the text with the gap
					setButton(k, locales.ClipOpenSettings()).Style(style.Height(24), style.FontSize(12)).OnClick(s.openAccessibility)
				})
			})
		}
		g.rowWith(k, locales.ClipPasteOnEnter(), desc, under, func() {
			setSwitch(k, paste, locales.ClipPasteOnEnter()).OnChange(func() { s.setPasteOnReturn(paste.Peek()) })
		})
	})
	groupTitle(k, locales.ClipIgnoredTitle(), "")
	p.ignoredTiles(k)
	setNote(k, locales.ClipIgnoredHint())
	cannotClear := p.of(func() bool { return s.store == nil || !s.store.CanClear() })
	ui.Row().Style(style.Margin(groupGap, 0, 0, cardPadX)).Children(func() {
		setDangerButton(k, locales.ClipClear()).Disabled(cannotClear).OnClick(func() { p.clipConfirm.Set(true) })
	})
}

// The measures of the tiles of ignored apps, clipTilesRow in a row.
const (
	clipTilesRow   = 5
	clipTileGap    = 12
	clipTileHeight = 80
	clipTileIcon   = 46
	clipTileWidth  = (pageWidth - (clipTilesRow-1)*clipTileGap) / float32(clipTilesRow)
)

// ignoredTiles are the ignored apps installed here, a tile each, and a last
// one adding to them.
func (p *prefsWindow) ignoredTiles(k tokens) {
	ui.Row().Style(style.Wrap(true), style.Gap(clipTileGap), style.Align(style.Start)).Role(ui.RoleList).Label(locales.ClipIgnoredTitle()).Children(func() {
		ui.For(p.of(p.installedIgnored), func(a ignoredApp) string { return a.id }, func(a ignoredApp) { p.ignoredTile(k, a) })
		never := func() bool { return false }
		ui.Column().Style(style.Width(clipTileWidth), style.NoShrink(true)).Children(func() {
			p.clipTiles[""] = ui.ButtonBase().Style(style.Height(clipTileHeight), style.NoShrink(true), tileLook(k, never)).
				Label(locales.ClipAddApp()).OnClick(p.addIgnoredApp).Children(func() {
				ui.Box().Style(style.Width(clipTileIcon), style.Height(clipTileIcon), style.Align(style.Center), style.Justify(style.Center)).
					Draw(func(pt *ui.Painter, r ui.Rect) { pt.StrokeDashed(r, k.setText2, 12, 1.5) }).Children(func() {
					sfsymbols.Symbol("plus").Size(15).Color(k.setText2)
				})
			})
			tileName(k, locales.ClipAddApp(), never)
		})
	})
}

// ignoredTile is an ignored app: pointed at, or with the focus, it has an ×
// in its corner, which removes it, as ⌫ does. It is nothing to choose.
func (p *prefsWindow) ignoredTile(k tokens, a ignoredApp) {
	hovered := ui.NewSignal(false)
	ui.Column().Style(style.Width(clipTileWidth), style.NoShrink(true)).Children(func() {
		tile := ui.Box().Style(style.Height(clipTileHeight), style.NoShrink(true), style.Radius(setRadius), style.Align(style.Center), style.Justify(style.Center),
			flat(k), style.Hover(style.Shadow(style.BoxShadow{Spread: 1, Color: k.setRing}))).
			Focusable().Role(ui.RoleListItem).Label(a.name).OnHover(hovered.Set)
		p.clipTiles[a.id] = tile
		remove := func() { p.removeIgnored(a.id, tile.FocusWithin()) }
		tile.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 || ev.Key != ui.KeyBackspace && ev.Key != ui.KeyDelete {
				return false
			}
			remove()
			return true
		})
		tile.Children(func() {
			ui.DynamicOn(p.of(func() *ui.Bitmap { return p.g.launcher.clip.fileIcon(a.path, clipTileIcon) }), func(b *ui.Bitmap) {
				if b != nil {
					ui.Image(b).Style(style.Width(clipTileIcon), style.Height(clipTileIcon), style.NoShrink(true)).AccessHidden(true)
				}
			})
			p.iconButton(k, 18, "xmark", 8, locales.ClipRemoveApp(), false, remove).KeepFocus().
				Style(style.Position(style.Absolute), style.Top(6), style.Right(6), style.Background(k.setFill2),
					style.Opacity(func() float32 { return b2f(hovered.Get() || tile.FocusWithin()) }))
		})
		tileName(k, a.name, func() bool { return false })
	})
}

// removeIgnored has the history keep the copies of the app with the bundle
// ID again. With focus, its tile's goes to the next one's, else the one's
// before.
func (p *prefsWindow) removeIgnored(id string, focus bool) {
	shown := p.installedIgnored()
	if i := slices.IndexFunc(shown, func(a ignoredApp) bool { return a.id == id }); focus && i >= 0 {
		next := "" // the tile adding
		switch {
		case i+1 < len(shown):
			next = shown[i+1].id
		case i > 0:
			next = shown[i-1].id
		}
		p.clipTiles[next].Focus()
	}
	delete(p.clipTiles, id)
	p.g.clip.setIgnoredApps(slices.DeleteFunc(p.g.clip.ignoredApps(), func(x string) bool { return x == id }))
	p.changed()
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
				setButton(k, locales.Cancel()).AutoFocus().OnClick(func() { p.clipConfirm.Set(false) })
				setDangerButton(k, locales.ClipClearConfirm()).OnClick(func() {
					p.clipConfirm.Set(false)
					s.clear()
				})
			})
		})
	})
}
