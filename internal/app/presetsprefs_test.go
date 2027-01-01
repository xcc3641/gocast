package app

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/settings"
	"gocast/locales"
)

// An edit of a preset is not lost unasked: a press outside the editor and
// another preset to edit leave it, and Escape goes to Cancel first.
func TestPresetEditKept(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	outside := ui.Point{X: 20, Y: prefsHeight / 2}
	p.edit("a")
	tt.Frame()
	tt.ClickAt(outside)
	tt.Frame()
	if p.editing.Peek() {
		t.Fatal("nothing changed, and a press outside left the editor open")
	}
	p.edit("a")
	tt.Frame()
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.editing.Peek() {
		t.Fatal("nothing changed, and Escape left the editor open")
	}

	p.edit("a")
	tt.Frame()
	if !tt.Focused(locales.PresetName()) {
		t.Fatal("the name has not the focus")
	}
	tt.Type("!")
	tt.Frame()
	tt.ClickAt(outside)
	tt.Frame()
	p.edit("b")
	p.edit("")
	tt.Frame()
	if name := p.draftName.Peek(); !p.editing.Peek() || p.editID != "a" || name == "Claude Code" {
		t.Fatalf("changed: editing %v, %q named %q", p.editing.Peek(), p.editID, name)
	}
	if !sysWindowShowingNow(p.g) {
		t.Error("an update would relaunch Gocast over the edit")
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if !p.editing.Peek() || !tt.Focused(locales.Cancel()) {
		t.Fatalf("Escape: editing %v, Cancel focused %v", p.editing.Peek(), tt.Focused(locales.Cancel()))
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if p.editing.Peek() || p.draftChanged() || p.g.presets[0].Name != "Claude Code" {
		t.Errorf("Escape on Cancel: editing %v, %q", p.editing.Peek(), p.g.presets[0].Name)
	}

	// Asking before deleting, Escape goes back to the edit.
	p.edit("a")
	tt.Frame()
	tt.Type("!")
	click(t, tt, locales.PresetDelete())
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	tt.Frame()
	if !p.editing.Peek() || p.confirmDelete || !p.draftChanged() {
		t.Errorf("Escape on the question: editing %v, asking %v, changed %v", p.editing.Peek(), p.confirmDelete, p.draftChanged())
	}
}

// sysWindowShowingNow is windowShowing, of a g with no windows.
func sysWindowShowingNow(g *gocast) bool {
	l, n, tm := g.launcher, g.notes, g.term
	g.launcher, g.notes, g.term = nil, nil, nil
	defer func() { g.launcher, g.notes, g.term = l, n, tm }()
	return g.windowShowing()
}

// The editor's fields are saved by Enter; what is wrong is said under the
// name, which has the focus.
func TestPresetEditor(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	tt.Frame()
	p.edit("")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, locales.PresetsAdd()); !ok {
		t.Error("the editor has not its title for a name")
	}
	if tt.HasText(locales.PresetDelete()) {
		t.Error("a new preset can be deleted")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Frame()
	name, _ := tt.AccessByRole(ui.RoleTextField, locales.PresetName())
	if !p.editing.Peek() || !tt.HasText(locales.PresetNameEmpty()) || !name.Invalid || !name.Focused {
		t.Fatalf("no name: editing %v, %+v", p.editing.Peek(), name)
	}
	tt.Type("Agent")
	click(t, tt, locales.PresetEnv())
	if err := tt.Focus(locales.PresetEnv()); err != nil {
		t.Fatal(err)
	}
	p.envText.Set("KEY=1")
	click(t, tt, locales.PresetMakeDefault())
	click(t, tt, locales.Save())
	if n := len(p.g.presets); n != 3 || p.editing.Peek() {
		t.Fatalf("saved: %d presets, editing %v", n, p.editing.Peek())
	}
	got := p.g.presets[2]
	if got.Name != "Agent" || got.Env["KEY"] != "1" || !got.Default || p.g.presets[0].Default {
		t.Errorf("saved %+v, over %+v", got, p.g.presets[0])
	}

	// Its variables are closed up, unless one has no value: the caret is
	// after the first such then (settings-design.md 5).
	p.edit(got.ID)
	tt.Frame()
	if p.envOpen.Peek() {
		t.Error("variables with their values show")
	}
	p.endEdit()
	p.edit("b")
	tt.Frame()
	tt.Frame()
	tt.Type("x")
	if env := p.envText.Peek(); env != "API_KEY=x\nDATABASE_URL=" {
		t.Errorf("typed into %q", env)
	}
	// Another one, this one unchanged: the form is that one's.
	p.endEdit()
	p.edit("b")
	tt.Frame()
	p.edit("a")
	tt.Frame()
	if _, ok := tt.AccessByRole(ui.RoleDialog, "Claude Code"); !ok {
		t.Error("the editor is not the other preset's")
	}
}

func TestFirstBlank(t *testing.T) {
	for env, want := range map[string]int{"": -1, "A=1": -1, "A": -1, "# A=": -1, "=": -1, "A=": 2, "A= \nB=": 3, "é=1\nB=\n": 6} {
		at, ok := firstBlank(env)
		if !ok {
			at = -1
		}
		if at != want {
			t.Errorf("%q: %d, want %d", env, at, want)
		}
	}
}

// The tiles are radio buttons: the arrows choose, stopping at the ends, and
// a tile's name does as the tile; saved at once.
func TestTerminalTiles(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	saved := func() string { return savedSettings(t, p.g).TermPosition() }
	tile := func(name string) ui.AccessInfo {
		t.Helper()
		a, ok := tt.AccessByRole(ui.RoleRadio, name)
		if !ok {
			t.Fatalf("no tile %q", name)
		}
		return a
	}
	bottom := tile(locales.GeneralPositionBottom()).Bounds
	tt.ClickAt(ui.Point{X: bottom.X + bottom.W/2, Y: bottom.Y + bottom.H + 16}) // its name
	tt.Frame()
	if saved() != settings.PositionBottom || !tile(locales.GeneralPositionBottom()).Checked {
		t.Fatalf("its name: %q", saved())
	}
	tt.ClickAt(tile(locales.GeneralPositionRight()).Bounds.Center())
	tt.Frame()
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if saved() != settings.PositionPointer {
		t.Errorf("Right, past the last: %q", saved())
	}
	if !tt.HasText(locales.GeneralPositionPointerHint()) {
		t.Error("no note on At Pointer")
	}
	if got := savedSettings(t, p.g).TermLook(); got != settings.LookGhostty {
		t.Fatalf("the look: %q", got)
	}
}

// The font size steps by a press, again while it is held, by the keys and
// by assistive technology, within its ends.
func TestFontStepper(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	p.scrollOf(pagePresets).ScrollTo(0, 400)
	tt.Frame()
	st, ok := tt.AccessByRole(ui.RoleStepper, locales.GeneralFontSize())
	if !ok || st.Now != 13 || st.Min != settings.MinFontSize || st.Max != settings.MaxFontSize {
		t.Fatalf("%+v, %v", st, ok)
	}
	minus, plus := ui.Point{X: st.Bounds.X + 10, Y: st.Bounds.Y + 14}, ui.Point{X: st.Bounds.X + 50, Y: st.Bounds.Y + 14}
	want := func(what string, size int) {
		t.Helper()
		tt.Frame()
		if int(p.fontSize.Peek()) != size || savedSettings(t, p.g).FontSize != size {
			t.Errorf("%s: %v, saved %d, want %d", what, p.fontSize.Peek(), savedSettings(t, p.g).FontSize, size)
		}
	}
	tt.ClickAt(plus)
	want("+", 14)
	tt.ClickAt(minus)
	tt.ClickAt(minus)
	want("− twice", 12)
	tt.Key(0, ui.KeyUp)
	want("Up", 13)
	tt.Press(plus, 0)
	tt.Advance(stepHold + 2*stepNext + 20*time.Millisecond)
	tt.Release(plus)
	tt.Advance(time.Second)
	want("+ held", 17)
	p.fontSize.Set(16.5) // the user's Ghostty config's
	tt.Frame()
	tt.ClickAt(plus)
	want("+ from 16.5", 18)
	p.fontSize.Set(settings.MinFontSize + 1)
	tt.ClickAt(minus)
	tt.ClickAt(minus)
	want("− at the least", settings.MinFontSize)
}

// The sliders take the pointer and the keys, whole percents, and the
// pictures follow them.
func TestSizeSlider(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	sl, ok := tt.AccessByRole(ui.RoleSlider, locales.GeneralHeight())
	if !ok || sl.Now != 60 || sl.Bounds.W != sliderWidth {
		t.Fatalf("%+v, %v", sl, ok)
	}
	tt.ClickAt(ui.Point{X: sl.Bounds.X + sl.Bounds.W*3/4, Y: sl.Bounds.Center().Y})
	tt.Frame()
	quarter := settings.MaxTerminalHeight - (settings.MaxTerminalHeight-settings.MinTerminalHeight)/4
	if got := savedSettings(t, p.g).TerminalHeight; got < quarter-2 || got > quarter+2 {
		t.Errorf("three quarters along: %d, want about %d", got, quarter)
	}
	was := savedSettings(t, p.g).TerminalHeight
	tt.Key(0, ui.KeyRight)
	tt.Frame()
	if got := savedSettings(t, p.g).TerminalHeight; got != was+settings.SizeStep {
		t.Errorf("Right: %d, from %d", got, was)
	}
	if !tt.HasText(locales.GeneralPercent(was + settings.SizeStep)) {
		t.Error("its value does not say so")
	}
	tt.Key(0, ui.KeyEnd)
	tt.Frame()
	if got := savedSettings(t, p.g).TerminalHeight; got != settings.MaxTerminalHeight {
		t.Errorf("End: %d", got)
	}
}

// With no presets, the card says so, and adds one.
func TestNoPresets(t *testing.T) {
	p, tt, _ := presetPrefs(t, "en")
	p.g.presets = []presets.Preset{}
	p.changed()
	tt.Frame()
	p.scrollOf(pagePresets).ScrollTo(0, 9999)
	tt.Frame()
	if !tt.HasText(locales.PresetsEmptyTitle()) {
		t.Fatal("nothing says there are none")
	}
	click(t, tt, locales.PresetsAdd())
	if !p.editing.Peek() || p.editID != "" {
		t.Error("the button adds none")
	}
}
