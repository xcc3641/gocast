package app

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/locales"
)

// newsPictures is the folder GOCAST_NEWS names, for pictures of what the
// sync says; skipped without.
func newsPictures(t *testing.T) string {
	t.Helper()
	dir := os.Getenv("GOCAST_NEWS")
	if dir == "" {
		t.Skip("GOCAST_NEWS is not set")
	}
	return dir
}

// hereNow holds what is the time for the presets kept.
func hereNow(t *testing.T) *time.Time {
	t.Helper()
	now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.Local)
	old := sysNow
	sysNow = func() time.Time { return now }
	t.Cleanup(func() { sysNow = old })
	return &now
}

// The editor's folder: this Mac's alone where the preset's is not here and
// other Macs may have it; the preset's own again once that is chosen; and
// any other preset's for all.
func TestDraftFolder(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Dir: "/other", Command: "pi"}, presets.Preset{ID: "q", Name: "Here", Dir: "/here"})
	m.settings.SyncSettings = true
	m.folders["/here"], m.folders["/new"] = true, true
	p := m.prefs
	p.edit("p")
	if p.draftFolderNote() != "" {
		t.Errorf("a note before any is chosen: %q", p.draftFolderNote())
	}
	p.setDraftFolder("/here")
	if p.draft.Dir != "/here" || p.draftFolderNote() != locales.PresetFolderHere("/other") {
		t.Errorf("shows %q, %q", p.draft.Dir, p.draftFolderNote())
	}
	p.save()
	if m.presets[0].Dir != "/other" || m.presetsHere["p"].Dir != "/here" {
		t.Fatalf("the preset's %q, here %q", m.presets[0].Dir, m.presetsHere["p"].Dir)
	}
	p.edit("p") // as it was left, and saved without a change
	if p.draft.Dir != "/here" || p.draftFolderNote() == "" {
		t.Errorf("opened again: %q, %q", p.draft.Dir, p.draftFolderNote())
	}
	p.save()
	if m.presets[0].Dir != "/other" || m.presetsHere["p"].Dir != "/here" {
		t.Error("saved without a change, its folder is another")
	}
	p.edit("p")
	p.setDraftFolder("/other/")
	p.save()
	if m.presets[0].Dir != "/other" || m.presetsHere["p"].Dir != "" {
		t.Errorf("its own again: %q, here %q", m.presets[0].Dir, m.presetsHere["p"].Dir)
	}
	p.edit("q")
	p.setDraftFolder("/new")
	if p.draftFolderNote() != "" {
		t.Error("a folder that is here gets a note")
	}
	p.save()
	if m.presets[1].Dir != "/new" || m.presetsHere["q"].Dir != "" {
		t.Errorf("one on this Mac: %q, here %q", m.presets[1].Dir, m.presetsHere["q"].Dir)
	}
	// Closed without saving.
	p.edit("q")
	p.setDraftFolder("/here")
	p.editing.Set(false)
	if m.presets[1].Dir != "/new" {
		t.Error("changed without saving")
	}
}

// A variable whose line the user removes is no more, here and elsewhere; one
// left blank is asked for still, and elsewhere stays.
func TestDraftValues(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent", Env: map[string]string{"SET": "1"}})
	m.settings.SyncSettings = true
	m.presetsHere = setsync.Here{"p": {Names: []string{"A", "B", "SET"}, Missing: []string{"A", "B"}, Keys: []string{"SET"}}}
	p := m.prefs
	p.edit("p")
	if got := p.envText.Peek(); got != "A=\nB=\nSET=1" {
		t.Fatalf("shows %q", got)
	}
	if m.presetNote(m.presets[0]) != locales.PresetNeedsValues() || p.envNote() != locales.PresetEnvSync() {
		t.Error("not said")
	}
	p.envText.Set("B=\nSET=1")
	p.save()
	if h := m.presetsHere["p"]; !reflect.DeepEqual(h.Names, []string{"B", "SET"}) || !reflect.DeepEqual(h.Missing, []string{"B"}) {
		t.Errorf("here %+v", h)
	}
	if !reflect.DeepEqual(m.presets[0].Env, map[string]string{"SET": "1"}) {
		t.Errorf("variables %v", m.presets[0].Env)
	}
	p.edit("p")
	p.envText.Set("B=2\nSET=1")
	p.save()
	if m.presetNote(m.presets[0]) != "" || p.editing.Peek() {
		t.Error("filled in, asked for still")
	}
	m.settings.SyncSettings = false
	if p.envNote() != "" || strings.Contains(p.deleteMessage(), locales.PresetDeleteSynced()) {
		t.Error("speaks of other Macs, not synced")
	}
}

// A preset deleted here is kept with its values and comes back as it was,
// in the files too; kept no more then.
func TestPresetPutBack(t *testing.T) {
	now := hereNow(t)
	first := presets.Preset{ID: "p", Name: "Agent", Dir: "/app", Command: "pi", Env: map[string]string{"KEY": "secret"}, Default: true}
	m := newWaitMac(t, first, presets.Preset{ID: "q", Name: "Other"})
	m.settings.SyncSettings = true
	m.presetsHere = setsync.Here{"p": {Dir: "/here", Names: []string{"KEY", "MORE"}, Missing: []string{"MORE"}, Keys: []string{"KEY"}}}
	if len(m.deletedRows()) != 0 {
		t.Fatal("rows with none deleted")
	}
	m.prefs.edit("p")
	m.prefs.delete()
	if len(m.presets) != 1 {
		t.Fatal("not deleted")
	}
	*now = now.Add(4*24*time.Hour + time.Minute)
	if rows := m.deletedRows(); len(rows) != 1 || rows[0].name != "Agent" || rows[0].note != "26 days left" {
		// The list is read again as Settings shows; the days follow the clock.
		t.Fatalf("rows %+v", rows)
	}
	m.prefs.edit("q") // another is the default meanwhile
	m.prefs.makeDefault.Set(true)
	m.prefs.save()
	m.putBackPreset(m.deletedPresets()[0])
	i := presets.Find(m.presets, "p")
	if i < 0 {
		t.Fatal("not back")
	}
	want := first
	want.Default = false
	if !reflect.DeepEqual(m.presets[i], want) {
		t.Errorf("back as %+v", m.presets[i])
	}
	if h := m.presetsHere["p"]; h.Dir != "/here" || !reflect.DeepEqual(h.Missing, []string{"MORE"}) || !reflect.DeepEqual(h.Names, []string{"KEY", "MORE"}) {
		t.Errorf("here %+v", h)
	}
	if ps, err := presets.Load(m.presetsPath()); err != nil || len(ps) != 2 {
		t.Errorf("saved %v, %v", ps, err)
	}
	if len(m.deletedRows()) != 0 || len(setsync.KeptIn(m.dir, *now)) != 0 {
		t.Error("kept still")
	}
	m.putBackPreset(setsync.Kept{Preset: first}) // twice, as from two clicks
	if len(m.presets) != 2 {
		t.Error("back twice")
	}
}

// The name taken meanwhile, it gets the next number, the other staying; one
// that could not be saved is kept.
func TestPutBackName(t *testing.T) {
	hereNow(t)
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent"}, presets.Preset{ID: "q", Name: "agent 2"})
	m.prefs.edit("p")
	m.prefs.delete()
	if err := m.savePresets(append(slices.Clone(m.presets), presets.Preset{ID: "r", Name: "Agent"})); err != nil {
		t.Fatal(err)
	}
	if rows := m.deletedRows(); rows[0].note != "30 days left · "+locales.PresetPutBackAs("Agent 3") {
		t.Errorf("says %q", rows[0].note)
	}
	if err := os.Chmod(m.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	m.putBackPreset(m.deletedPresets()[0])
	_ = os.Chmod(m.dir, 0o700)
	if len(m.presets) != 2 || len(m.deletedPresets()) != 1 {
		t.Fatalf("not saved: %d presets, %d deleted", len(m.presets), len(m.deletedPresets()))
	}
	m.putBackPreset(m.deletedPresets()[0])
	if i := presets.Find(m.presets, "p"); i < 0 || m.presets[i].Name != "Agent 3" {
		t.Errorf("back as %+v", m.presets)
	}
}

// Deleted on another Mac, a preset is there to put back too, the first to go
// first; one that was replaced is not.
func TestDeletedElsewhere(t *testing.T) {
	now := hereNow(t)
	m := newWaitMac(t)
	for i, k := range []setsync.Kept{
		{Preset: presets.Preset{ID: "a", Name: "Old"}, Deleted: true},
		{Preset: presets.Preset{ID: "b", Name: "Replaced"}},
		{Preset: presets.Preset{ID: "c", Name: "Was"}, Deleted: true},
		{Preset: presets.Preset{ID: "c", Name: "New"}, Deleted: true},
	} {
		k.At = now.Add(time.Duration(i) * 24 * time.Hour)
		if err := setsync.Keep(m.dir, k); err != nil {
			t.Fatal(err)
		}
	}
	*now = now.Add(29*24*time.Hour + time.Hour)
	m.forgetKept()
	var names []string
	for _, r := range m.deletedRows() {
		names = append(names, r.name+" "+r.note)
	}
	if !slices.Equal(names, []string{"Old 1 day left", "New 3 days left"}) && !slices.Equal(names, []string{"Old 1 day left", "New 4 days left"}) {
		t.Errorf("%q", names)
	}
}

// Not one preset goes that could not be kept.
func TestDeleteNotKept(t *testing.T) {
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent"})
	if err := os.WriteFile(m.dir+"/settings-kept", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	m.prefs.edit("p")
	m.prefs.delete()
	if len(m.presets) != 1 {
		t.Error("deleted, and kept nowhere")
	}
}

// deletedView draws the card alone, as the page does.
func deletedView(p *prefsWindow) func() {
	return func() {
		c := ui.Current()
		c.Root().Style(style.Background(kitOf(false).setGround))
		kitView(setTheme, func(k tokens) {
			ui.Column().Style(style.Padding(20), style.Width(600)).Children(func() { p.deletedPresetsCard(setTokens(k)) })
		})
	}
}

// The card: nothing with none deleted, closed at first, worked by the
// keyboard, gone with the last one back.
func TestDeletedCard(t *testing.T) {
	hereNow(t)
	m := newWaitMac(t, presets.Preset{ID: "p", Name: "Agent"}, presets.Preset{ID: "q", Name: "Other"})
	tt := ui.NewTester(deletedView(m.prefs), 640, 300)
	tt.Frame()
	if tt.HasText(locales.PresetsDeleted()) {
		t.Error("shows with none deleted")
	}
	m.prefs.edit("p")
	m.prefs.delete()
	tt.Frame()
	tt.Frame()
	if !tt.HasText(locales.PresetsDeleted()) || tt.HasText("Agent") || tt.HasText(locales.PresetsDeletedHint()) {
		t.Fatalf("closed: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	if !tt.HasText("Agent") || !tt.HasText("30 days left") || !tt.HasText(locales.PresetsDeletedHint()) {
		t.Fatalf("open: %q", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	tt.Key(0, ui.KeySpace)
	tt.Frame()
	tt.Frame()
	if presets.Find(m.presets, "p") < 0 || tt.HasText(locales.PresetsDeleted()) {
		t.Errorf("put back by the keyboard: %v, %q", m.presets, tt.Texts())
	}
}

// TestDeletedPicture draws the card into the folder GOCAST_NEWS names.
func TestDeletedPicture(t *testing.T) {
	dir := newsPictures(t)
	now := hereNow(t)
	m := newWaitMac(t, presets.Preset{ID: "q", Name: "dotfiles"})
	inLocale(t, "zh-Hans")
	for i, name := range []string{"api · 日志", "dotfiles"} {
		if err := setsync.Keep(m.dir, setsync.Kept{Preset: presets.Preset{ID: name, Name: name}, At: now.Add(-time.Duration(18-9*i) * 24 * time.Hour), Deleted: true}); err != nil {
			t.Fatal(err)
		}
	}
	tt := ui.NewTester(deletedView(m.prefs), 640, 300)
	tt.SetScale(2)
	for _, dark := range []bool{false, true} {
		tt.SetDark(dark)
		for _, open := range []bool{false, true} {
			m.kept.opened().Set(open)
			tt.Advance(time.Second)
			savePicture(t, tt, dir+"/deleted"+map[bool]string{true: "-open"}[open]+map[bool]string{true: "-dark"}[dark]+".png")
		}
	}
}
