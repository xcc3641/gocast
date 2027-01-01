package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
)

// TestLookShortcuts draws Settings › Search & Shortcuts as it stands in
// what it goes through, into the folder $GOCAST_LOOK, to look at.
func TestLookShortcuts(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	for _, locale := range []string{"zh-Hans", "en"} {
		shoot := func(name string, prepare func(p *prefsWindow, tt *ui.Tester, f *fakeShortcuts)) {
			p, tt, f := hotkeyPrefs(t, locale)
			useFakeUpdater(t, p.g)
			useFakeSync(t, p.g)
			p.g.term = &termPanel{g: p.g, shown: true, wa: mygo.Rectangle{Width: 1512, Height: 944}}
			p.g.settings.SetHotkey(actionHotkey("left-half"), "Ctrl+Alt+Left")
			p.g.settings.SetHotkey(settings.Hotkey{Note: settings.NoteItems[0]}, "Alt+Cmd+N")
			tt.SetScale(2)
			p.changed()
			tt.Frame()
			prepare(p, tt, f)
			for _, dark := range []bool{false, true} {
				if dark && locale == "en" && name != "rest" {
					continue
				}
				tt.SetDark(dark)
				tt.Advance(time.Second)
				end := "-" + locale
				if dark {
					end += "-dark"
				}
				savePicture(t, tt, filepath.Join(dir, name+end+".png"))
			}
		}
		press := func(tt *ui.Tester, mods ui.Modifiers, key ui.Key) { tt.Frame(); tt.Key(mods, key); tt.Frame() }
		tile := func(p *prefsWindow, row int) { p.record(p.hkRowByID(ownRowID(row)), true) }
		shoot("rest", func(*prefsWindow, *ui.Tester, *fakeShortcuts) {})
		shoot("recording", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) { tile(p, 2) })
		shoot("held", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			tile(p, 2)
			tt.Frame()
			tt.HoldModifiers(ui.Ctrl | ui.Alt | ui.Shift | ui.Cmd)
			p.hk.rec.mods = ui.Ctrl | ui.Alt | ui.Shift | ui.Cmd
			p.changed()
		})
		shoot("conflict", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			tile(p, 1)
			press(tt, ui.Alt|ui.Cmd, ui.KeyT)
		})
		shoot("refused", func(p *prefsWindow, tt *ui.Tester, f *fakeShortcuts) {
			f.refuse["Alt+Cmd+K"] = true
			tile(p, 3)
			press(tt, ui.Alt|ui.Cmd, ui.KeyK)
		})
		shoot("row-conflict", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.startRecording(rowIndex(t, p, "own:3"))
			press(tt, ui.Alt|ui.Cmd, ui.KeyT)
		})
		shoot("row-recording", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.startRecording(rowIndex(t, p, "app:com.apple.Notes"))
		})
		shoot("spotlight", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.g.spotlight, p.notice, p.g.launcherKey = true, noticeSpotlight, settings.FallbackLauncherShortcut
			p.changed()
		})
		shoot("solved", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.notice = noticeSolved
			p.changed()
		})
		shoot("scrolled", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.scrollOf(pageShortcuts).ScrollTo(0, 300)
		})
		shoot("end", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.scrollOf(pageShortcuts).ScrollTo(0, 1e6)
			tt.Advance(time.Second)
			p.scrollOf(pageShortcuts).ScrollTo(0, 1e6)
		})
		shoot("searching", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			tt.Type(map[bool]string{true: "搜索", false: "search"}[locale == "zh-Hans"])
		})
		shoot("empty", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) { tt.Type("zzzz") })
		shoot("hover", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.g.terminalKey = "Ctrl+Alt+Shift+Cmd+Space"
			p.changed()
			tt.Frame()
			_ = tt.Hover(shortcutLabel(2) + hotkeySpoken(p.g.terminalKey))
		})
		shoot("focus-tile", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.g.terminalKey = "Ctrl+Alt+T"
			p.changed()
			tt.Frame()
			for range 3 {
				tt.Key(ui.Shift, ui.KeyTab)
				tt.Frame()
			}
		})
		shoot("focus-list", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			tt.Key(0, ui.KeyDown)
			tt.Key(0, ui.KeyTab)
			tt.Key(0, ui.KeyTab)
			tt.Key(0, ui.KeyDown)
		})
		// What the sync says of them (copy.md 28.3), its words not among the
		// locales yet.
		shoot("sync", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			taken, given := "在这台 Mac 上被占用了，用不了。", "原来的 ⌥⌘C 已用于“日历”。"
			if locale == "en" {
				taken, given = "Taken on this Mac, so it won’t work here.", "⌥⌘C is now used for “Calendar”."
			}
			p.hk.notes = func(r *hkRow) hkNote {
				switch r.id {
				case "own:2", "action:left-half":
					return hkNote{text: taken, spoken: taken, warn: true}
				case "own:3", "preset:p":
					return hkNote{text: given, spoken: given, dismiss: true}
				}
				return hkNote{}
			}
			p.changed()
		})
		shoot("revealed", func(p *prefsWindow, tt *ui.Tester, _ *fakeShortcuts) {
			p.hk.notes = func(r *hkRow) hkNote {
				if r.id == "preset:p" {
					s := "原来的 ⌥⌘C 已用于“日历”。"
					return hkNote{text: s, spoken: s, dismiss: true}
				}
				return hkNote{}
			}
			p.revealRow("preset:p")
			tt.Advance(time.Second)
		})
	}
}
