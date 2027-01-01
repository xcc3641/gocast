package app

// aboutprefs.go is Settings › About (design.md 4.4, 4.5).

import (
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/icon"
	"gocast/locales"
)

// aboutPage is About: the app icon, name, tagline and version, then the
// button of updates and the status line under it, which says what the
// check found on the page (design.md 4.4, 4.5).
func (p *prefsWindow) aboutPage(k tokens) {
	st := p.of(p.g.updates.about)
	// In the middle of the window's height: as far from its bottom as from
	// its top, whatever the page's padding.
	size := ui.Current().Size()
	ui.Column().Style(style.MinHeight(func() float32 { return size.Get().Height - pageTop - pageBottom }), style.Padding(0, 0, pageTop-pageBottom, 0), style.Justify(style.Center), style.Align(style.Center)).Children(func() {
		ringedIcon(k, 112)
		ui.Text(appName).Style(style.FontSize(20), style.FixedLineHeight(24), style.FontWeight(700), style.TextColor(k.text), style.Margin(10, 0, 0, 0))
		ui.Text(locales.AboutTagline()).Style(style.FontSize(13), style.FixedLineHeight(18), style.TextColor(k.setText2), style.Margin(4, 0, 0, 0))
		ui.Text(locales.AboutVersion(appVersion())).Style(style.FontSize(12), style.FixedLineHeight(16), style.TextColor(k.setText2), style.Margin(4, 0, 18, 0))
		p.aboutButton(k, st)
		p.aboutStatusLine(k, st)
	})
}

// ringedIcon is the app's icon in a frame side wide, outlined in the dark,
// where its black goes into the ground.
func ringedIcon(k tokens, side float32) {
	edge, corner := side*100/1024, side*185/1024 // of the icon's drawing
	ui.Box().Style(style.Width(side), style.Height(side), style.NoShrink(true)).AccessHidden(true).Children(func() {
		ui.Box().Style(style.Position(style.Absolute), style.Left(edge), style.Top(edge), style.Right(edge), style.Bottom(edge), style.Radius(corner),
			style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setIconRing}))
		ui.Image(appIcon()).Style(style.Width(side), style.Height(side))
	})
}

// iconPNG is the app icon, 1024 px; icon/make-icon.py draws it.
var iconPNG = icon.App

var appIconBitmap *ui.Bitmap

// appIcon is iconPNG as a bitmap, made once; MyGo draws it smaller from
// a halved copy, smoothly.
func appIcon() *ui.Bitmap {
	if appIconBitmap == nil {
		appIconBitmap, _ = ui.DecodeBitmap(iconPNG)
	}
	return appIconBitmap
}

// appVersion is the packaged app's version, "dev" for a build not
// packaged (go run, go build).
func appVersion() string {
	if v := mygo.App.Version(); v != "" {
		return v
	}
	return "dev"
}

// The status line's measures: as high as two lines of it, which it
// keeps empty, so that nothing above it moves as it changes; at most as
// wide as aboutStatusWidth.
const (
	aboutStatusHeight = 32
	aboutStatusWidth  = 360
	aboutLine         = 16 // the line height of its 12 pt text
)

// aboutButton is About's button: 检查更新, dimmed while it can't check,
// or 重新打开 once a version is ready, in a slot as high.
func (p *prefsWindow) aboutButton(k tokens, st func() aboutStatus) {
	u := p.g.updates
	ui.Row().Style(style.Height(buttonHeight), style.NoShrink(true), style.Align(style.Center)).Children(func() {
		ui.Show(func() bool { return st().button == aboutRelaunch }, func() {
			setPrimaryButton(locales.UpdateRelaunch()).OnClick(u.relaunch)
		}, func() {
			setButton(k, locales.AboutCheck()).Disabled(func() bool { return st().button == aboutCheckOff }).OnClick(func() { u.check(true) })
		})
	})
}

// statusLook is what the status line shows, a line of its own: one
// showing other words fades as it goes.
type statusLook struct{ icon, text, version string }

// aboutStatusLine is the line under About's button, 32 high whatever it
// says (design.md 4.5); 已是最新版本 fades as it goes.
func (p *prefsWindow) aboutStatusLine(k tokens, st func() aboutStatus) {
	c := ui.Current()
	// Read as the window shows it: what changes while it is out of sight,
	// once it shows again.
	type seen struct {
		aboutStatus
		hidden bool
	}
	hidden := c.WindowHidden()
	ui.Watch(func() seen { return seen{st(), hidden.Get()} }, func(st, _ seen) {
		if st.hidden {
			return
		}
		if st.say && st.text != p.updateSaid {
			c.Announce(st.text)
		}
		p.updateSaid = ""
		if st.say {
			p.updateSaid = st.text
		}
	})
	look := func() statusLook { v := st(); return statusLook{v.icon, v.text, v.version} }
	link := style.LightDark(linkLight, linkDark)
	ui.Box().Style(style.Height(aboutStatusHeight), style.Width(aboutStatusWidth), style.NoShrink(true), style.Margin(10, 0, 0, 0)).Children(func() {
		ui.DynamicOn(look, func(st statusLook) {
			if st.text == "" {
				return
			}
			line := ui.Row().Style(style.Width(style.Fill), style.Height(style.Fill), style.Justify(style.Center), style.Align(style.Start), style.Gap(6)).Role(ui.RoleStatus)
			if !ui.Untrack(c.Preferences).ReduceMotion {
				line.Style(style.Exit(style.Opacity(0)), ui.Animate(&ui.Transition{Opacity: true, ExitDuration: 150 * time.Millisecond}))
			}
			line.Children(func() {
				// The icon on the middle of the first line.
				switch st.icon {
				case "":
				case spinnerIcon:
					ui.Spinner().Style(style.Width(12), style.Height(12), style.NoShrink(true), style.Margin((aboutLine-12)/2, 0, 0, 0))
				default:
					sfsymbols.Symbol(st.icon).Size(12).Color(k.textSecondary).Style(style.Margin((aboutLine-12)/2, 0, 0, 0))
				}
				ui.Text(st.text).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary), style.MaxLines(2), style.Shrink(1))
				if st.version != "" {
					// 「 · 」: the dot 4 from either side (the text trims the
					// spaces of " · ").
					ui.Row().Style(style.NoShrink(true), style.Gap(4), style.Margin(0, 0, 0, -2)).Children(func() {
						ui.Text("·").Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(k.textSecondary)).AccessHidden(true)
						ui.Link(locales.UpdateWhatsNew(), changelogURL(st.version)).Style(style.FontSize(12), style.LineHeight(aboutLine/12.0), style.TextColor(link))
					})
				}
			})
		})
	})
}
