package app

import (
	"slices"
	"testing"
	"time"

	"github.com/egoist/mygo/i18n"

	"gocast/internal/clipboard"
)

// inLocale runs the test with the app's language set to locale.
func inLocale(t *testing.T, locale string) {
	t.Helper()
	i18n.SetLocaleFunc(func() string { return locale })
	old := sysLocale
	sysLocale = func() string { return locale }
	t.Cleanup(func() {
		i18n.SetLocaleFunc(nil)
		sysLocale = old
	})
}

var clipNow = time.Date(2026, 11, 12, 15, 0, 0, 0, time.Local)

// history is a history as the store lists it: pinned first, then newest
// first.
func history() []clipboard.Entry {
	return []clipboard.Entry{
		{ID: "p1", Kind: clipboard.KindText, Text: "ssh deploy@host", Pinned: true, Time: clipNow.AddDate(0, 0, -3)},
		{ID: "t1", Kind: clipboard.KindText, Text: "\n\n  周五发布清单 \t 1.\nmore", Time: clipNow.Add(-time.Hour)},
		{ID: "t2", Kind: clipboard.KindLink, Text: "https://www.github.com/xcc3641/gocast", Time: clipNow.Add(-2 * time.Hour)},
		{ID: "y1", Kind: clipboard.KindImage, Width: 756, Height: 133, Time: clipNow.AddDate(0, 0, -1)},
		{ID: "e1", Kind: clipboard.KindFiles, Files: []string{"/x/a.pdf", "/x/b.png", "/x/c"}, Time: clipNow.AddDate(0, 0, -5)},
	}
}

// spell spells the rows: "[section]" for a title, else the entry's ID.
func spell(rows []clipRow, es []clipboard.Entry) []string {
	var out []string
	for _, r := range rows {
		if r.title {
			out = append(out, "["+sectionTitle(r.section)+"]")
		} else {
			out = append(out, es[r.entry].ID)
		}
	}
	return out
}

func TestClipRows(t *testing.T) {
	inLocale(t, "en")
	es := history()
	rows := clipRows(es, clipNow)
	want := []string{"[Pinned]", "p1", "[Today]", "t1", "t2", "[Yesterday]", "y1", "[Earlier]", "e1"}
	if got := spell(rows, es); !slices.Equal(got, want) {
		t.Fatalf("rows %q, want %q", got, want)
	}
	// No title for a section without items.
	if got := spell(clipRows(es[1:3], clipNow), es[1:3]); !slices.Equal(got, []string{"[Today]", "t1", "t2"}) {
		t.Errorf("today only: %q", got)
	}
	if rows := clipRows(nil, clipNow); len(rows) != 0 {
		t.Errorf("no history: %v", rows)
	}

	// A fresh view chooses the newest unpinned item; all pinned, the first.
	if r := freshChoice(rows, es); r != 3 {
		t.Errorf("fresh choice: row %d, want 3 (t1)", r)
	}
	pinned := []clipboard.Entry{es[0]}
	if r := freshChoice(clipRows(pinned, clipNow), pinned); r != 1 {
		t.Errorf("all pinned: row %d, want 1", r)
	}
	if r := freshChoice(nil, nil); r != -1 {
		t.Errorf("empty: row %d", r)
	}

	// A query chooses its first item; cleared, the newest unpinned again
	// (design.md 2.8.1), not the first row, which is pinned.
	for _, c := range []struct {
		query string
		want  int
	}{{"ssh", 1}, {"", 3}, {"  ", 3}} {
		if got := queryChoice(rows, es, c.query); got != c.want {
			t.Errorf("queryChoice(%q) = %d, want %d", c.query, got, c.want)
		}
	}
	if r := queryChoice(nil, nil, ""); r != -1 {
		t.Errorf("queryChoice with none: %d", r)
	}

	// The first item of a section scrolls into view with its title.
	for _, c := range []struct{ chosen, first, last, want int }{
		{1, 1, 6, 0},  // the pinned title scrolled off above
		{1, 0, 6, 0},  // the title cut at the top
		{3, 3, 8, 2},  // Today's title off above
		{3, 0, 8, 3},  // in view: nothing to add
		{6, 0, 4, 6},  // below: the item, its title over it
		{4, 4, 8, 4},  // not the first of its section
		{3, 0, -1, 3}, // before the list was laid out
		{-1, 0, 8, -1},
	} {
		if got := revealRow(rows, c.chosen, c.first, c.last); got != c.want {
			t.Errorf("revealRow(%d) showing %d–%d = %d, want %d", c.chosen, c.first, c.last, got, c.want)
		}
	}

	// Moving skips the titles and stops at the ends.
	for _, c := range []struct{ from, step, want int }{
		{3, 1, 4}, {4, 1, 6}, {6, -1, 4}, {1, -1, 1}, {8, 1, 8}, {3, -1, 1}, {1, 3, 6}, {-1, 1, 1},
	} {
		if got := moveChoice(rows, c.from, c.step); got != c.want {
			t.Errorf("moveChoice(%d, %d) = %d, want %d", c.from, c.step, got, c.want)
		}
	}

	// Deleting chooses the next item, or the one before the last.
	for _, c := range []struct {
		row  int
		want string
	}{{3, "t2"}, {4, "y1"}, {8, "y1"}, {1, "t1"}} {
		if got := nextAfterDelete(rows, es, c.row); got != c.want {
			t.Errorf("deleting row %d chooses %q, want %q", c.row, got, c.want)
		}
	}
	one := es[1:2]
	if got := nextAfterDelete(clipRows(one, clipNow), one, 1); got != "" {
		t.Errorf("deleting the only item chooses %q", got)
	}
	if r := rowOfID(rows, es, "y1"); r != 6 {
		t.Errorf("rowOfID(y1) = %d", r)
	}
}

func appTarget(name string) pasteTarget { return pasteTarget{app: clipboard.App{Name: name}} }

// The floating terminal is pasted into without the Accessibility
// permission, and no banner asks for it there.
func TestFloatingTerminalWithoutAX(t *testing.T) {
	inLocale(t, "zh-Hans")
	floating, app := pasteTarget{floating: true}, appTarget("备忘录")
	if !floating.allowed(false) || !floating.allowed(true) {
		t.Error("the floating terminal needs the permission")
	}
	if app.allowed(false) || !app.allowed(true) {
		t.Error("an app pasted into without the permission")
	}
	if b := clipBanner(clipShowList, true, true, true, floating.allowed(false), false); b != bannerNone {
		t.Errorf("floating terminal, untrusted: banner %d", b)
	}
	if b := clipBanner(clipShowList, true, true, true, app.allowed(false), false); b != bannerAX {
		t.Errorf("an app, untrusted: banner %d", b)
	}
	// Return pastes there: the paste action first, its label.
	text := clipboard.Entry{Kind: clipboard.KindText, Text: "hi"}
	if as := clipActions(text, floating.allowed(false), floating); as[0].id != actPaste || as[0].label != "粘贴到悬浮终端" {
		t.Errorf("floating terminal, untrusted: %v %q", as[0].id, as[0].label)
	}
}

func TestPasteWay(t *testing.T) {
	app := func(id string) pasteTarget { return pasteTarget{app: clipboard.App{BundleID: id, Name: id}} }
	terminals := []pasteTarget{
		{floating: true},
		app("com.apple.Terminal"), app("com.googlecode.iterm2"), app("com.mitchellh.ghostty"),
		app("dev.warp.Warp-Stable"), app("net.kovidgoyal.kitty"), app("org.alacritty"),
		app("com.github.wez.wezterm"),
	}
	others := []pasteTarget{{}, app("com.apple.Notes"), app("com.apple.Safari"), app("com.microsoft.VSCode"), app("com.apple.terminal")}
	kinds := []clipboard.Kind{clipboard.KindText, clipboard.KindRichText, clipboard.KindLink, clipboard.KindImage, clipboard.KindFiles}
	for _, tg := range terminals {
		if !tg.terminal() {
			t.Errorf("%+v: not a terminal", tg)
		}
	}
	for _, tg := range others {
		if tg.terminal() {
			t.Errorf("%+v: a terminal", tg)
		}
	}
	for _, k := range kinds {
		for _, plain := range []bool{false, true} {
			for _, tg := range terminals {
				want := pasteAll
				switch {
				case k == clipboard.KindImage:
					want = pasteImagePath
				case plain:
					want = pastePlainText
				}
				if got := pasteWayFor(k, plain, tg); got != want {
					t.Errorf("%s, plain %v, into %+v: %d, want %d", k, plain, tg, got, want)
				}
			}
			for _, tg := range others {
				want := pasteAll
				if plain && k != clipboard.KindImage {
					want = pastePlainText
				}
				if got := pasteWayFor(k, plain, tg); got != want {
					t.Errorf("%s, plain %v, into %+v: %d, want %d", k, plain, tg, got, want)
				}
			}
		}
	}
	if len(terminalApps) != 7 {
		t.Errorf("%d terminals", len(terminalApps))
	}
}
