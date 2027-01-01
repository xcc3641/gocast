package app

import (
	"testing"

	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

func TestPrefsSidebar(t *testing.T) {
	// The pages are one stop of Tab, where Down goes through them, About
	// at the bottom the last (settings-design.md 2).
	p, tt, _ := updatePrefs(t, "en", pageShortcuts)
	click(t, tt, locales.PageClipboard())
	if p.page != pageClipboard {
		t.Fatalf("clicked Clipboard: %q", p.page)
	}
	click(t, tt, locales.PageAbout())
	if p.page != pageAbout {
		t.Fatalf("clicked About: %q", p.page)
	}
	p.goTo(pageShortcuts)
	tt.Frame()
	for range 1 + len(ownShortcuts) { // from the search field, by the tiles over it
		tt.Key(ui.Shift, ui.KeyTab)
		tt.Frame()
	}
	if !tt.Focused(locales.SettingsTitle()) {
		t.Fatal("the pages are not the stop before the page's first")
	}
	for _, want := range []string{pagePresets, pageClipboard, pageSync, pageGeneral, pageAbout, pageAbout} {
		if tt.Key(0, ui.KeyDown); p.page != want {
			t.Errorf("Down: %q, want %q", p.page, want)
		}
		tt.Frame()
	}
}

// General in Chinese has room for all of it: it does not scroll, by 5 as it
// did, with a bar where they always show.
func TestPrefsGeneralFits(t *testing.T) {
	p, tt, _ := updatePrefs(t, "zh-Hans", pageGeneral)
	tt.Frame()
	if y := p.scrollOf(pageGeneral).MaxY(); y != 0 {
		t.Errorf("scrolls by %v", y)
	}
}

func TestPrefsFit(t *testing.T) {
	// As high as it is made for, or 16 short of a lower screen's room.
	for room, want := range map[int]int{0: prefsHeight, 1000: prefsHeight, 640: 624, 600: 584} {
		if got := prefsFit(room); got != want {
			t.Errorf("room %d: %d, want %d", room, got, want)
		}
	}
}
