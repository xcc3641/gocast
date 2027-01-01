package app

import (
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// TestLook draws the pages of Settings into the folder GOCAST_LOOK names,
// for a look at them: each in Chinese, light and dark, and in English.
func TestLook(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	for _, locale := range []string{"zh-Hans", "en"} {
		p, tt, _ := hotkeyPrefs(t, locale)
		useFakeUpdater(t, p.g)
		useFakeSync(t, p.g)
		p.g.term = &termPanel{g: p.g, shown: true, wa: mygo.Rectangle{Width: 1512, Height: 944}}
		p.termWidth.Set(70)
		p.termHeight.Set(50)
		p.termPos.Set(p.g.settings.TermPosition())
		tt.SetScale(2)
		for _, page := range []string{pageShortcuts, pagePresets, pageClipboard, pageSync, pageGeneral, pageAbout} {
			p.page = page
			p.changed()
			for _, dark := range []bool{false, true} {
				name := page + "-" + locale
				if dark {
					name += "-dark"
				}
				tt.SetDark(dark)
				tt.Advance(time.Second)
				savePicture(t, tt, filepath.Join(dir, name+".png"))
			}
		}
		p.page = pagePresets
		p.changed()
		tt.Frame()
		p.scrollOf(pagePresets).ScrollTo(0, 120)
		tt.Advance(time.Second)
		savePicture(t, tt, filepath.Join(dir, "scrolled-"+locale+"-dark.png"))
		p.edit("p")
		tt.Advance(time.Second)
		savePicture(t, tt, filepath.Join(dir, "editor-"+locale+"-dark.png"))
	}
}

// TestLookKit draws what the pages are made of (setkit.go), side by side,
// the same way.
func TestLookKit(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	on, off, seg, text := ui.NewSignal(true), ui.NewSignal(false), ui.NewSignal(1), ui.NewSignal("~/Projects/gocast")
	tt := ui.NewTester(func() {
		c := ui.Current()
		c.Root().Style(style.Background(kitOf(false).setGround))
		kitView(setTheme, func(k tokens) {
			k = setTokens(k)
			ui.Column().Style(style.Padding(24), style.Gap(20)).Children(func() {
				ui.Row().Style(style.Gap(20), style.Align(style.Center)).Children(func() {
					setCaps(k, capBig, []string{"⌘", "Space"}, k.text)
					setCaps(k, capBig, []string{"⌃", "⌥", "⇧", "`", "V"}, k.text)
					setCaps(k, capSmall, []string{"⌃", "⌘", "V"}, k.text)
					setCaps(k, capSmall, []string{"⌥", "⇧", "Space", "←"}, k.setText2)
				})
				ui.Row().Style(style.Gap(20), style.Align(style.Center)).Children(func() {
					setSwitch(k, on, "a")
					setSwitch(k, off, "b")
					setSmallSwitch(k, on, "c")
					setSmallSwitch(k, off, "d")
					setSegmented(k, seg, "全部", "已设快捷键", "已隐藏")
				})
				ui.Row().Style(style.Gap(10), style.Align(style.Center)).Children(func() {
					setButton(k, "打开系统设置")
					setPrimaryButton("选择文件夹…")
					setDangerButton(k, "清空历史…")
					setButton(k, "不能点").Disabled(true)
					setField(k, text).Style(style.Width(220))
				})
				ui.Row().Style(style.Gap(12)).Children(func() {
					for i, name := range []string{"中央", "底部"} {
						chosen := func() bool { return i == 0 }
						ui.Column().Style(style.Width(160)).Children(func() {
							ui.Box().Style(style.Height(68), tileLook(k, chosen)).Label(name)
							tileName(k, name, chosen)
						})
					}
				})
				ui.Column().Children(func() {
					groupTitle(k, "用 iCloud 同步（试用）", "")
					card(k).Children(func() {
						setRow(rowStatus, 9).Children(func() { noteText(k, "已同步") })
						groupDivider(k)
						setRow(rowMin, cardPadY).Children(func() { noteText(k, "48") })
					})
					setNote(k, "占当前屏幕的百分之几。", "第二段。")
				})
			})
		})
	}, 720, 520)
	tt.SetScale(2)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		tt.Advance(time.Second)
		savePicture(t, tt, filepath.Join(dir, map[bool]string{false: "kit.png", true: "kit-dark.png"}[dark]))
	}
	tt.SetPreferences(ui.Preferences{HighContrast: true})
	tt.Advance(time.Second)
	savePicture(t, tt, filepath.Join(dir, "kit-dark-contrast.png"))
}

func savePicture(t *testing.T, tt *ui.Tester, path string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, tt.Image()); err != nil {
		t.Fatal(err)
	}
}
