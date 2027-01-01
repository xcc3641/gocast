package app

// What this Mac alone has of a preset (setsync.Here): a folder of its own,
// where the preset's is not on it, and the variables whose values are still
// to be given; the presets deleted, kept for 30 days; and how Settings
// edits all that (settings-design.md 5 and 6, copy.md 28.4).

import (
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/setsync"
	"gocast/locales"
)

// presetHere is pr in the folder it has on this Mac.
func (g *gocast) presetHere(pr presets.Preset) presets.Preset {
	if dir := g.presetsHere[pr.ID].Dir; dir != "" && pr.HasDir() {
		pr.Dir = dir
	}
	return pr
}

// presetsShared reports whether the presets are other Macs' too, or were: a
// folder that is not on this Mac may be on those.
func (g *gocast) presetsShared() bool { return g.settings.SyncSettings || g.setSynced }

// missingValues are the variables of pr that have no value on this Mac, and
// came with the preset from another.
func (g *gocast) missingValues(pr presets.Preset) (names []string) {
	for _, n := range g.presetsHere[pr.ID].Missing {
		if strings.TrimSpace(pr.Env[n]) == "" {
			names = append(names, n)
		}
	}
	return names
}

// presetNote is what the row of pr in Settings' list says in place of its
// folder and command, "" for those: in the warning's color.
func (g *gocast) presetNote(pr presets.Preset) string {
	if len(g.missingValues(pr)) > 0 {
		return locales.PresetNeedsValues()
	}
	return ""
}

// sameDir reports whether a and b are the same folder, as written.
func sameDir(a, b string) bool {
	return strings.TrimRight(presets.ExpandHome(strings.TrimSpace(a)), "/") == strings.TrimRight(presets.ExpandHome(strings.TrimSpace(b)), "/")
}

// withFolder is what the preset pr, and this Mac of it, are with dir chosen
// for its folder: on this Mac alone, where the preset's own, which other Macs
// may have, is not on it, or another was chosen already; else the preset's.
func (g *gocast) withFolder(pr presets.Preset, h setsync.HerePreset, dir string) (presets.Preset, setsync.HerePreset) {
	switch {
	case pr.HasDir() && sameDir(pr.Dir, dir):
		h.Dir = ""
	case pr.HasDir() && (h.Dir != "" || g.presetsShared() && !isDir(pr.WorkDir())):
		h.Dir = dir
	default:
		pr.Dir, h.Dir = dir, ""
	}
	return pr, h
}

// savePresetsHere saves ps with h as what this Mac has of the one with the
// ID: h first, for a value or a name taken out not to be asked for again
// should Gocast end between the two.
func (g *gocast) savePresetsHere(ps []presets.Preset, id string, h setsync.HerePreset) error {
	was := g.presetsHere
	here := maps.Clone(was)
	if here == nil {
		here = setsync.Here{}
	}
	here[id] = h
	if err := g.writePresetsHere(here); err != nil {
		return err
	}
	g.presetsHere = here
	err := g.savePresets(ps)
	if err != nil {
		g.presetsHere = was
		if err := g.writePresetsHere(was); err != nil {
			log.Printf("presets: %v", err)
		}
	}
	return err
}

// --- The editor ---

// presetDraft is what the preset editor has beside the preset: the draft's
// folder is the one of this Mac there (here.Dir), synced the preset's own.
type presetDraft struct {
	here   setsync.HerePreset
	synced string
	caret  int // in the variables' text, after the first without its value; -1 for none
}

// beginDraft fills in what the editor shows of p.draft, just set: its
// folder on this Mac, and its variables, those without a value too, each on
// its line, NAME=.
func (p *prefsWindow) beginDraft() {
	h := p.g.presetsHere[p.editID]
	p.draftMore = presetDraft{here: h, synced: p.draft.Dir, caret: -1}
	env := maps.Clone(p.draft.Env)
	missing := p.g.missingValues(p.draft)
	p.draft = p.g.presetHere(p.draft)
	for _, n := range missing {
		if env == nil {
			env = map[string]string{}
		}
		env[n] = ""
	}
	text := presets.FormatEnv(env)
	at := 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		if n, v, ok := strings.Cut(strings.TrimRight(line, "\n"), "="); ok && v == "" && slices.Contains(missing, n) {
			p.draftMore.caret = at + utf8.RuneCountInString(n) + 1
			break
		}
		at += utf8.RuneCountInString(line)
	}
	p.envText.Set(text)
	p.envOpen.Set(text != "")
}

// envField is the field of the variables in the editor, area: the keyboard
// in it where a value is to be given.
func (p *prefsWindow) envField(area *ui.TextAreaElement) {
	if at := p.draftMore.caret; at >= 0 {
		area.AutoFocus()
		area.SetTextSelection(at, at)
	}
}

// asksValues reports whether the editor opens for values to be given: its
// name field leaves the keyboard to envField's.
func (p *prefsWindow) asksValues() bool { return p.draftMore.caret >= 0 }

// setDraftFolder is a folder chosen in the editor.
func (p *prefsWindow) setDraftFolder(dir string) {
	d := p.draft
	d.Dir = p.draftMore.synced
	d, p.draftMore.here = p.g.withFolder(d, p.draftMore.here, dir)
	p.draftMore.synced, p.draft.Dir = d.Dir, d.Dir
	if p.draftMore.here.Dir != "" {
		p.draft.Dir = p.draftMore.here.Dir
	}
}

// draftDir is the folder the draft starts in, for the panel to choose
// another from.
func (p *prefsWindow) draftDir() string {
	if p.draft.HasDir() {
		return p.draft.WorkDir()
	}
	return p.g.workDir(presets.Preset{})
}

// draftFolderNote is what stands under the editor's folder: that it is this
// Mac's alone; "" where it is not.
func (p *prefsWindow) draftFolderNote() string {
	if m := p.draftMore; m.here.Dir != "" && strings.TrimSpace(m.synced) != "" {
		return locales.PresetFolderHere(presets.ShortPath(m.synced))
	}
	return ""
}

// envNote is what stands under the variables in the editor: that their
// values are not synced, while the settings are; else "".
func (p *prefsWindow) envNote() string {
	if p.g.settings.SyncSettings {
		return locales.PresetEnvSync()
	}
	return ""
}

// deleteMessage is what the question before deleting a preset says.
func (p *prefsWindow) deleteMessage() string {
	if p.g.settings.SyncSettings {
		return locales.PresetDeleteMessage() + sentenceSep() + locales.PresetDeleteSynced()
	}
	return locales.PresetDeleteMessage()
}

// endDraft gives d, as the editor saves it, its variables and the folder of
// every Mac, and returns what this Mac alone has of it. A variable still
// without its value stays missing; one whose line is gone is no more.
func (p *prefsWindow) endDraft(d *presets.Preset) setsync.HerePreset {
	d.Dir = p.draftMore.synced
	d.Env = presets.ParseEnv(p.envText.Peek())
	h := p.draftMore.here
	gone := func(n string) bool {
		_, there := d.Env[n]
		return !there && slices.Contains(p.draftMore.here.Missing, n)
	}
	h.Names = slices.DeleteFunc(slices.Clone(h.Names), gone)
	h.Missing = slices.DeleteFunc(slices.Clone(h.Missing), gone)
	for _, n := range h.Missing {
		if d.Env[n] == "" {
			delete(d.Env, n)
		}
	}
	if len(d.Env) == 0 {
		d.Env = nil
	}
	return h
}

// draftSaved follows the preset with the ID, saved: a tab that waited for
// it runs it.
func (p *prefsWindow) draftSaved(id string) {
	if p.g.term != nil {
		p.g.term.presetSaved(id)
	}
}

// --- Recently Deleted ---

// keptPresets is the list of the presets deleted, and whether it is open in
// Settings.
type keptPresets struct {
	read bool
	list []setsync.Kept
	open *ui.Signal[bool]
}

// opened is whether the list shows.
func (k *keptPresets) opened() *ui.Signal[bool] {
	if k.open == nil {
		k.open = ui.NewSignal(false)
	}
	return k.open
}

// forgetKept has the list read again as it next shows.
func (g *gocast) forgetKept() { g.kept.read = false }

// keepDeleted keeps the presets that are not in ps any more, with their
// values, before they go.
func (g *gocast) keepDeleted(ps []presets.Preset) error {
	if g.presetsErr != nil {
		return nil
	}
	for _, pr := range g.presets {
		if presets.Find(ps, pr.ID) >= 0 {
			continue
		}
		if err := setsync.Keep(g.dir, setsync.Kept{Preset: pr, Here: g.presetsHere[pr.ID], At: sysNow(), Deleted: true}); err != nil {
			return err
		}
	}
	g.forgetKept()
	return nil
}

// deletedPresets are the presets deleted in the last 30 days that are not
// back, each as it was last, the first to go first.
func (g *gocast) deletedPresets() []setsync.Kept {
	if !g.kept.read {
		g.kept.read, g.kept.list = true, nil
		seen := map[string]bool{}
		for _, k := range setsync.KeptIn(g.dir, sysNow()) { // the last first
			if !k.Deleted || seen[k.Preset.ID] {
				continue
			}
			seen[k.Preset.ID] = true
			g.kept.list = append(g.kept.list, k)
		}
		slices.Reverse(g.kept.list)
	}
	return slices.DeleteFunc(slices.Clone(g.kept.list), func(k setsync.Kept) bool { return presets.Find(g.presets, k.Preset.ID) >= 0 })
}

// putBackName is the name the preset pr gets as it is put back: its own, or,
// another having that, with the first number from 2 that none has.
func (g *gocast) putBackName(pr presets.Preset) string {
	name := strings.TrimSpace(pr.Name)
	for n, try := 2, pr; ; n++ {
		if presets.Validate(try, g.presets) != presets.NameTaken {
			return try.Name
		}
		try.Name = name + " " + strconv.Itoa(n)
	}
}

// putBackPreset puts a preset deleted back among the others, as it was: the
// values of its variables too, which were kept here.
func (g *gocast) putBackPreset(k setsync.Kept) {
	pr := k.Preset
	if g.presetsErr != nil || presets.Find(g.presets, pr.ID) >= 0 {
		return // back already, from another Mac
	}
	pr.Name = g.putBackName(pr)
	pr.Default = pr.Default && presets.DefaultPreset(g.presets) < 0
	if err := g.savePresetsHere(append(slices.Clone(g.presets), pr), pr.ID, k.Here); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	// Safe among the presets, what was kept of it can go.
	if err := k.Forget(); err != nil {
		log.Printf("presets: %v", err)
	}
	g.forgetKept()
	g.prefsChanged()
}

// deletedRow is a row of Recently Deleted.
type deletedRow struct {
	id, name string
	note     string
}

func (g *gocast) deletedRows() []deletedRow {
	var rows []deletedRow
	for _, k := range g.deletedPresets() {
		r := deletedRow{id: k.Preset.ID, name: k.Preset.Name, note: locales.PresetsDeletedDays(k.DaysLeft(sysNow()))}
		if name := g.putBackName(k.Preset); name != k.Preset.Name {
			r.note += " · " + locales.PresetPutBackAs(name)
		}
		rows = append(rows, r)
	}
	return rows
}

// deletedPresetsCard is the card of the presets deleted, groupGap under what
// is above it, closed till it is clicked (settings-design.md 6); nothing with
// none. The Floating Terminal page draws it last.
func (p *prefsWindow) deletedPresetsCard(k tokens) {
	g, open := p.g, p.g.kept.opened()
	rows := p.of(g.deletedRows)
	ui.Show(func() bool { return len(rows()) > 0 }, func() {
		card(k).Style(style.Margin(groupGap, 0, 0, 0)).Children(func() {
			parts := ui.CollapsibleBase(open)
			parts.Trigger.Style(style.Direction(style.Horizontal), style.MinHeight(rowMin), style.Padding(cardPadY, cardPadX), style.Gap(16), style.Align(style.Center), style.Radius(setRadius)).
				Label(locales.PresetsDeleted()).Children(func() {
				ui.Text(locales.PresetsDeleted()).Style(style.FontSize(13), style.TextColor(k.setText2), style.SingleLine(true), style.Grow(1))
				ui.DynamicOn(open.Get, func(on bool) {
					symbol := "chevron.right"
					if on {
						symbol = "chevron.down"
					}
					sfsymbols.Symbol(symbol).Size(11).Color(k.setText2)
				})
			})
			parts.Panel(func(ui.Element) {
				ui.For(rows, func(r deletedRow) deletedRow { return r }, func(r deletedRow) {
					groupDivider(k)
					setRow(rowMin, cardPadY).Children(func() {
						ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
							ui.Text(r.name).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true))
							noteText(k, r.note)
						})
						setButton(k, locales.PresetPutBack()).Label(locales.PresetPutBack() + " " + r.name).Style(style.NoShrink(true)).OnClick(func() {
							for _, kept := range g.deletedPresets() {
								if kept.Preset.ID == r.id {
									g.putBackPreset(kept)
								}
							}
						})
					})
				})
			})
		})
		ui.Show(open.Get, func() { setNote(k, locales.PresetsDeletedHint()) })
	})
}
