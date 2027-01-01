package app

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"gocast/internal/clipboard"
	"gocast/locales"
)

// TestLookClipboard draws Settings › Clipboard into the folder
// $GOCAST_LOOK, to look at, the apps with the icons in $GOCAST_LOOK_ICONS,
// by name.
func TestLookClipboard(t *testing.T) {
	dir := os.Getenv("GOCAST_LOOK")
	if dir == "" {
		t.Skip("GOCAST_LOOK is not set")
	}
	type app struct{ id, en, zh string }
	two := []app{{"com.apple.Passwords", "Passwords", "密码"}, {"com.apple.keychainaccess", "Keychain Access", "钥匙串访问"}}
	many := append(two[:2:2], app{"com.apple.Notes", "Notes", "备忘录"}, app{"x.cal", "Calendar", "日历"}, app{"x.mail", "Mail", "邮件"},
		app{"x.long", "Maps", "一个名字特别特别长的应用"}, app{"x.photos", "Photos", "照片"})
	for _, locale := range []string{"zh-Hans", "en"} {
		shoot := func(name string, apps []app, prepare func(p *prefsWindow, tt *ui.Tester)) {
			p, tt, _ := hotkeyPrefs(t, locale)
			useFakeUpdater(t, p.g)
			useFakeSync(t, p.g)
			l, ids := p.g.launcher, []string{}
			for _, a := range apps {
				shown, path := a.en, "/Applications/"+a.en+".app"
				if locale != "en" {
					shown = a.zh
				}
				if a.id != "com.apple.Notes" {
					l.apps = append(l.apps, mygo.InstalledApp{Name: shown, ID: a.id, Path: path})
					l.alts, l.places = append(l.alts, nil), append(l.places, "")
				} else {
					path = fakeAppPaths["com.apple.notes"]
				}
				ids = append(ids, a.id)
				if data, err := os.ReadFile(filepath.Join(os.Getenv("GOCAST_LOOK_ICONS"), a.en+".png")); err == nil {
					l.clip.icons.put(fileIconKey(path, clipTileIcon), path, iconBitmap(data))
				}
			}
			l.loaded = true
			store, err := clipboard.Open(t.TempDir(), clipboard.Options{Pasteboard: &memPasteboard{}})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = store.Close() })
			if _, err := store.Add(clipboard.Content{Text: "x"}, clipboard.App{}); err != nil {
				t.Fatal(err)
			}
			p.g.clip.store, p.g.clip.noAX, p.g.clip.seed = store, false, "1"
			p.g.clip.setIgnoredApps(ids)
			p.goTo(pageClipboard)
			tt.SetScale(2)
			tt.Frame()
			prepare(p, tt)
			for _, dark := range []bool{false, true} {
				tt.SetDark(dark)
				tt.Advance(time.Second)
				end := "-" + locale
				if dark {
					end += "-dark"
				}
				savePicture(t, tt, filepath.Join(dir, name+end+".png"))
			}
		}
		nameOf := func(a app) string {
			if locale == "en" {
				return a.en
			}
			return a.zh
		}
		shoot("rest", two, func(*prefsWindow, *ui.Tester) {})
		shoot("hover", two, func(_ *prefsWindow, tt *ui.Tester) { tt.MoveTo(clipTile(t, tt, nameOf(two[0])).Center()) })
		shoot("focus", two, func(_ *prefsWindow, tt *ui.Tester) {
			if err := tt.Focus(nameOf(two[1])); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyTab)
			tt.Key(ui.Shift, ui.KeyTab)
		})
		shoot("focus-x", two, func(_ *prefsWindow, tt *ui.Tester) {
			if err := tt.Focus(nameOf(two[0])); err != nil {
				t.Fatal(err)
			}
			tt.Key(0, ui.KeyTab)
		})
		shoot("many", many, func(_ *prefsWindow, tt *ui.Tester) {
			b, _ := tt.AccessByRole(ui.RoleButton, locales.ClipAddApp())
			tt.MoveTo(b.Bounds.Center())
		})
		shoot("none", nil, func(*prefsWindow, *ui.Tester) {})
		shoot("no-ax", two, func(p *prefsWindow, _ *ui.Tester) {
			p.g.clip.noAX, p.g.clip.store = true, nil
			p.changed()
		})
	}
}
