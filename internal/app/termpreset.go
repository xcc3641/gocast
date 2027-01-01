package app

// A tab whose preset can't run here as it is (settings-design.md 6, copy.md
// 28.4): its folder is not on this Mac, or the values of its variables are
// not. It says so in place of its terminal, its command not run, and runs in
// the same tab once that is given.

import (
	"log"
	"strings"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/locales"
)

// presetWait is what the preset of a tab waits for.
type presetWait int

const (
	waitNone   presetWait = iota
	waitFolder            // the folder is not there
	waitValues            // variables have no value
)

// presetWaits is what pr waits for on this Mac: its folder first; values not
// without, the user wanting it run without them.
func (g *gocast) presetWaits(pr presets.Preset, without bool) presetWait {
	switch {
	case pr.HasDir() && !isDir(g.workDir(pr)):
		return waitFolder
	case !without && len(g.missingValues(pr)) > 0:
		return waitValues
	}
	return waitNone
}

// sysPickFolder asks for a folder with the system's dialog, from start,
// Gocast in front; "" for none. A fake in tests.
var sysPickFolder = func(start string) string {
	if !isDir(start) {
		start = presets.ExpandHome("~")
	}
	mygo.App.Focus()
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Directory: true, DefaultPath: start, CreateDirectories: true, ButtonLabel: locales.DialogChoose()})
	if err != nil {
		log.Print(err)
	}
	if len(paths) == 0 {
		return ""
	}
	return presets.ShortPath(paths[0])
}

// sysShowTerm shows the floating terminal, again; a fake in tests.
var sysShowTerm = (*termPanel).show

// runAgain runs the preset of the pane s, which waited, as it is now, in the
// same tab; or says what it waits for still. It reports whether it runs.
func (p *termPanel) runAgain(s *session) bool {
	i := presets.Find(p.g.presets, s.presetID)
	if s.waits == waitNone || i < 0 {
		return false
	}
	s.preset = p.g.presets[i]
	s.waits = p.g.presetWaits(s.preset, s.without)
	runs := s.waits == waitNone
	s.pending = runs
	p.changed() // may start it at once
	return runs
}

// chooseFolder is Choose Folder…: what is chosen is the preset's folder on
// this Mac from now on. The panel is out of the dialog's way meanwhile.
func (p *termPanel) chooseFolder(s *session) {
	p.hide()
	dir := sysPickFolder(p.g.workDir(presets.Preset{}))
	g := p.g
	if i := presets.Find(g.presets, s.presetID); i >= 0 && dir != "" && g.presetsErr == nil {
		ps := append([]presets.Preset(nil), g.presets...)
		pr, h := g.withFolder(ps[i], g.presetsHere[s.presetID], dir)
		ps[i] = pr
		if err := g.savePresetsHere(ps, pr.ID, h); err != nil {
			log.Printf("presets: %v", err)
		}
		p.runAgain(s)
	}
	if p.tabIndex(s) >= 0 {
		sysShowTerm(p)
	}
}

// fillIn is Fill In: the editor of the preset, in Settings; what is filled in
// already runs.
func (p *termPanel) fillIn(s *session) {
	if p.runAgain(s) {
		return
	}
	p.hide()
	p.g.openSettings(pagePresets)
	p.g.prefs.edit(s.presetID)
	s.filling = p.g.prefs.editID == s.presetID // not with another's changes unsaved
}

// runWithout is Run Without Them: the shell may have them.
func (p *termPanel) runWithout(s *session) {
	s.without = true
	p.runAgain(s)
}

// presetSaved follows the user saving the preset with the ID in Settings:
// the tabs that waited for what it has now run it, and the panel shows
// again, where the editor was opened from it. What another Mac changes runs
// nothing.
func (p *termPanel) presetSaved(id string) {
	show := -1
	for _, s := range p.sessions() {
		if s.presetID != id || s.waits == waitNone {
			continue
		}
		filling := s.filling
		s.filling = false
		if p.runAgain(s) && filling {
			show = p.tabIndex(s)
		}
	}
	if show >= 0 {
		p.activate(show)
		sysShowTerm(p)
	}
}

// closeWaiting closes the tabs that wait for what their presets need, the
// presets deleted: there is nothing in them to keep.
func (p *termPanel) closeWaiting() {
	if p.g.presetsErr != nil {
		return
	}
	for _, s := range p.sessions() {
		if s.waits != waitNone && presets.Find(p.g.presets, s.presetID) < 0 {
			p.closePane(s)
		}
	}
}

// presetSay is what a tab that waits says.
type presetSay struct {
	wait        presetWait
	s           *session
	title, text string
	runs        bool // the preset has a command
}

func (p *termPanel) presetSays() presetSay {
	s := p.current()
	if s == nil || s.waits == waitNone {
		return presetSay{}
	}
	pr := s.preset
	if i := presets.Find(p.g.presets, s.presetID); i >= 0 {
		pr = p.g.presets[i] // as it is now
	}
	name, runs := presetTitle(pr), strings.TrimSpace(pr.Command) != ""
	say := presetSay{wait: s.waits, s: s, runs: runs}
	if s.waits == waitFolder {
		say.title, say.text = locales.PresetNoFolderTitle(), locales.PresetNoFolder(name, p.g.shortDir(pr))
		if runs {
			say.text = locales.PresetNoFolderCommand(name, p.g.shortDir(pr))
		}
		return say
	}
	names := p.g.missingValues(pr)
	say.title, say.text = locales.PresetNoValuesTitle(), locales.PresetNoValuesShell(len(names), name, nameList(names))
	if runs {
		say.text = locales.PresetNoValues(len(names), name, nameList(names))
	}
	return say
}

// nameList are the variables' names as a sentence has them: up to three, or
// the first and how many more.
func nameList(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	case 2:
		return locales.PresetNamesTwo(names[0], names[1])
	case 3:
		return locales.PresetNamesThree(names[0], names[1], names[2])
	}
	return locales.PresetNamesMore(len(names), names[0])
}

// The measures of what a waiting tab says (settings-design.md 6).
const (
	waitIcon      = 28
	waitFolderAt  = 34 // the size that draws the folder, and its badge, as large
	waitTextWidth = 400
)

// presetEmpty says, in place of a tab's terminal, what its preset waits for,
// with what gives it: the first button ↵'s.
func (p *termPanel) presetEmpty(k tokens) {
	c := ui.Current()
	hidden := c.WindowHidden()
	say := p.of(p.presetSays)
	// Read out as the tab shows it, once.
	ui.WatchFunc(p.of(func() presetSay {
		if hidden.Get() {
			return presetSay{}
		}
		return p.presetSays()
	}), func(now, _ presetSay) {
		if s := now.s; s != nil && s.saidWait != now.wait {
			s.saidWait = now.wait
			c.Announce(now.title + "\n" + now.text)
		}
	}, nil)
	act := func(s *session, first bool) {
		switch {
		case s == nil:
		case s.waits == waitFolder && first:
			p.chooseFolder(s)
		case s.waits == waitFolder:
			if was := p.presetSays(); !p.runAgain(s) && p.presetSays() == was {
				c.Announce(was.title) // still
			}
		case first:
			p.fillIn(s)
		default:
			p.runWithout(s)
		}
	}
	ui.Shortcut(0, ui.KeyEnter, func() { act(p.current(), true) })
	icon, text := k.textOnGlass, k.textOnGlass
	if p.look.grounds != nil { // Ghostty's: the terminal's foreground
		icon, text = alpha(k.text, 0.62), alpha(k.text, 0.72)
	}
	emptyState(func() {
		ui.DynamicOn(say, func(now presetSay) {
			symbol, size := "folder.badge.questionmark", float32(waitFolderAt)
			first, second := locales.PresetChooseFolder(), locales.NotesTryAgain()
			switch now.wait {
			case waitNone:
				return
			case waitValues:
				symbol, size = "curlybraces", waitIcon
				first, second = locales.PresetFillIn(), locales.PresetOpenWithout()
				if now.runs {
					second = locales.PresetRunWithout()
				}
			}
			ui.Box().Style(style.Height(waitIcon), style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, 14, 0)).AccessHidden(true).Children(func() {
				sfsymbols.Symbol(symbol).Size(size).Color(icon)
			})
			ui.Text(now.title).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.text), style.TextAlign(style.Center)).Role(ui.RoleHeading)
			ui.Text(now.text).Style(style.FontSize(13), style.FixedLineHeight(19), style.TextColor(text), style.TextAlign(style.Center), style.MaxWidth(waitTextWidth), style.Margin(8, 0, 0, 0))
			ui.Row().Style(style.Gap(8), style.Margin(18, 0, 0, 0)).Children(func() {
				clipButton(k, first, true, func() { act(now.s, true) })
				clipButton(k, second, false, func() { act(now.s, false) })
			})
		})
	})
}
