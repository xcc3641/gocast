package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/herdr"
	"gocast/internal/notesync"
	"gocast/internal/presets"
	"gocast/internal/settings"
)

// presetPrefs is Settings on its page of the floating terminal, which has
// its look and font size, and two presets.
func presetPrefs(t *testing.T, locale string) (*prefsWindow, *ui.Tester, *fakeUpdater) {
	t.Helper()
	p, tt, _ := hotkeyPrefs(t, locale)
	f := useFakeUpdater(t, p.g)
	useFakeSync(t, p.g)
	p.g.term = &termPanel{g: p.g, wa: mygo.Rectangle{Width: 1512, Height: 944}}
	p.g.presets = []presets.Preset{
		{ID: "a", Name: "Claude Code", Dir: "~/my-app", Command: "claude", Default: true},
		{ID: "b", Name: "开发服务器", Dir: "~/Developer/shop", Command: "npm run dev", Env: map[string]string{"API_KEY": "", "DATABASE_URL": ""}},
	}
	p.termWidth.Set(70)
	p.termHeight.Set(60)
	p.termPos.Set(p.g.settings.TermPosition())
	p.termLook.Set(0)
	p.fontSize.Set(13)
	p.page = pagePresets
	p.changed()
	tt.Frame()
	return p, tt, f
}

// TestLookPages draws the states of Settings' pages of the floating
// terminal, General and About, as TestLook.
func TestLookPages(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	t.Setenv(herdr.EnvAvailable, "1")
	for _, locale := range []string{"zh-Hans", "en"} {
		p, tt, f := presetPrefs(t, locale)
		p.termBackend.Set(backendLabel(settings.BackendGocast))
		p.checkHerdr()
		tt.SetScale(2)
		shot := func(name string) {
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(time.Second)
				file := name + "-" + locale
				if dark {
					file += "-dark"
				}
				savePicture(t, tt, filepath.Join(dir, file+".png"))
			}
		}
		to := func(y float32) {
			tt.Frame()
			p.scrollOf(pagePresets).ScrollTo(0, y)
			tt.Advance(time.Second)
		}
		shot("term")
		p.termLook.Set(1)
		p.termPos.Set(settings.PositionPointer)
		shot("term-gocast")
		to(9999)
		shot("term-more")
		p.g.settings.TerminalDir = "~/Projects/a-folder-of-quite-a-long-name/app"
		p.folderGone = true
		p.changed()
		shot("term-gone")
		was := p.g.presets
		p.g.presets = nil
		p.changed()
		to(9999)
		shot("term-none")
		p.g.presets = was
		p.changed()

		p.edit("a")
		shot("edit")
		p.confirmDelete = true
		p.changed()
		shot("edit-delete")
		p.endEdit()
		p.g.settings.SyncSettings = true
		p.edit("b")
		shot("edit-vars")
		p.draftName.Set("Claude Code")
		p.save()
		shot("edit-vars-taken")
		p.endEdit()
		p.edit("")
		shot("edit-new")
		p.draftCommand.Set("pi")
		p.save()
		shot("edit-new-empty")
		p.endEdit()

		p.page = pageGeneral
		p.login.Set(true)
		p.autoUpdate.Set(true)
		p.autoRelaunch.Set(true)
		p.changed()
		shot("general")
		p.page = pageAbout
		p.changed()
		shot("about")
		f.found = "0.6.1"
		f.u.check(true)
		shot("about-checking")
		f.settle()
		shot("about-ready")
	}
}

// TestLookSyncStops draws Settings › Sync where iCloud Drive can't be read,
// as TestLook.
func TestLookSyncStops(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	old := sysReopenedToRead
	t.Cleanup(func() { sysReopenedToRead = old })
	for _, locale := range []string{"zh-Hans", "en"} {
		p, tt, _ := presetPrefs(t, locale)
		f := useFakeSync(t, p.g)
		p.page = pageSync
		notesOn(p)
		tt.SetScale(2)
		for name, st := range map[string]notesync.State{"lost": notesync.Lost, "still-lost": notesync.NoPermission} {
			sysReopenedToRead = func() bool { return st == notesync.NoPermission }
			f.say(st, 0)
			f.advance(10 * time.Second)
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(time.Second)
				savePicture(t, tt, filepath.Join(dir, "sync-"+name+"-"+locale+map[bool]string{true: "-dark"}[dark]+".png"))
			}
		}
	}
}
