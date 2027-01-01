package app

// presetsprefs.go is Settings › Floating Terminal (design.md 4.4, copy.md
// 17, 20, 21): the terminal, then its presets, and their editor.

import (
	"log"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/herdr"
	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/termfonts"
	"gocast/locales"
)

// terminalGroups are the floating terminal's own settings, over the
// presets on their page: where it shows, its size, its look, and the rest
// (settings-design.md 4.2).
func (p *prefsWindow) terminalGroups(k tokens) {
	p.positionTiles(k)
	p.sizeGroup(k)
	p.lookTiles(k)
	newGroup(k, func(g *group) {
		g.row(k, locales.GeneralFontSize(), "", func() {
			ui.Row().Style(style.Gap(12), style.Align(style.Center)).Children(func() {
				valueText(k, func() string { return strconv.FormatFloat(p.fontSize.Get(), 'f', -1, 32) })
				setStepper(k, p.fontSize, settings.MinFontSize, settings.MaxFontSize, func() {
					// Kept, 13 too: chosen here, it is Gocast's from now on,
					// whatever Ghostty's config says (settings.Settings.FontSize).
					size := math.Round(p.fontSize.Peek()) // a step from Ghostty's 16.5
					p.fontSize.Set(size)
					p.g.settings.FontSize = int(size)
					p.g.saveSettings()
					p.g.term.fontChanged()
				}).Label(locales.GeneralFontSize())
			})
		})
		p.backendRow(k)
		p.defaultFolderRow(k, g)
		g.row(k, locales.GeneralHideOnBlur(), locales.GeneralHideOnBlurHint(), func() {
			setSwitch(k, p.hideBlur, locales.GeneralHideOnBlur()).OnChange(func() {
				p.g.settings.KeepTerminalOnBlur = !p.hideBlur.Peek()
				p.g.saveSettings()
			})
		})
	})
}

// sizeGroup sets how wide and high the terminal is, with the note on
// resizing it under them.
func (p *prefsWindow) sizeGroup(k tokens) {
	// From the least the terminal is wide on its display: the width set
	// shown no less, though kept until changed, whichever of them changes.
	lo := p.of(func() int { return settings.MinTermWidth(p.g.term.workAreaWidth()) })
	ui.Watch(func() [2]float64 { return [2]float64{p.termWidth.Get(), float64(lo())} }, func(w, _ [2]float64) {
		if w[0] < w[1] {
			p.termWidth.Set(w[1])
		}
	})
	newGroupNoted(k, locales.GeneralSizeHint(), func(g *group) {
		g.row(k, locales.GeneralWidth(), "", func() {
			dyn(&p.model, lo, func(lo int) {
				p.percentSlider(k, locales.GeneralWidth(), p.termWidth, lo, settings.MaxTerminalWidth, func(v int) {
					p.g.settings.TerminalWidth = v
					p.g.saveSettings()
					p.g.term.sizeChanged()
				})
			})
		})
		g.row(k, locales.GeneralHeight(), "", func() {
			p.percentSlider(k, locales.GeneralHeight(), p.termHeight, settings.MinTerminalHeight, settings.MaxTerminalHeight, func(v int) {
				p.g.settings.TerminalHeight = v
				p.g.saveSettings()
				p.g.term.sizeChanged()
			})
		})
	})
}

// lookTiles choose what the floating terminal looks like (design.md 3.3b):
// Ghostty or Gocast, each a picture of it, the note under them saying what
// the one chosen is, Ghostty's whether the user's Ghostty config changed
// it (copy.md 20). Saved, and every tab of the terminal changed, at once;
// the font size shown the look's, till the user chose one.
func (p *prefsWindow) lookTiles(k tokens) {
	groupTitle(k, locales.GeneralTermLook(), "")
	hint := p.of(func() string {
		if i := p.termLook.Get(); i >= 0 && settings.TerminalLooks[i] == settings.LookGocast {
			return locales.GeneralTermLookGocastHint()
		}
		return p.g.term.confHint()
	})
	ui.RadioGroup(func() {
		for i, look := range settings.TerminalLooks {
			name := locales.GeneralTermLookGhostty()
			if look == settings.LookGocast {
				name = locales.GeneralTermLookGocast()
			}
			setTile(k, p.termLook, i, i, len(settings.TerminalLooks), name, lookTileHeight, func() {
				p.g.settings.SetTermLook(look)
				p.g.saveSettings()
				p.g.term.lookChanged()
				p.fontSize.Set(float64(p.g.term.fontSize()))
				p.changed()
			}, func(ui.Element) { lookPicture(k, look) })
		}
	}).Style(style.Direction(style.Horizontal), style.Gap(12)).Label(locales.GeneralTermLook()).Description(hint)
	setNote(k, hint).Style(style.Margin(noteTop, cardPadX, groupGap, cardPadX))
}

// The measures of a look's tile, and of the terminal it draws, which goes
// on past the tile's bottom.
const (
	lookTileHeight      = 118
	lookInset, lookTop  = 26, 20
	lookRadius          = 11
	lookFont, lookLineH = 10, 15
)

// lookPicture draws a piece of the floating terminal in look, out of the
// box: Ghostty's always dark, Gocast's light or dark as the system is.
func lookPicture(k tokens, look string) {
	ground, text, chip, edge := termBg, termText, style.Hex("#42464D"), style.Transparent
	path, sign := style.Hex(ghosttyPalette[2]), style.Hex(ghosttyPalette[4])
	font := ghosttyFamily
	if look == settings.LookGocast {
		ground, text, chip, edge = k.glassTint, k.text, style.LightDark(style.RGBA(0, 0, 0, 0.08), style.RGBA(255, 255, 255, 0.12)), style.LightDark(k.setRing, style.Transparent)
		path, sign = style.LightDark(style.Hex(lightPalette[2]), style.Hex(darkPalette[2])), style.LightDark(style.Hex(lightPalette[4]), style.Hex(darkPalette[4]))
		font = "monospace"
	} else if err := termfonts.Register(); err != nil {
		log.Print(err)
	}
	// Clipped by the tile, whose shadow isn't.
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0), style.Radius(setRadius), style.Overflow(style.Clip)).
		AccessHidden(true).PassThrough(true).Children(func() {
		ui.Column().Style(style.Position(style.Absolute), style.Left(lookInset), style.Right(lookInset), style.Top(lookTop), style.Height(lookTileHeight), style.Radius(lookRadius), style.Background(ground),
			style.Shadow(style.BoxShadow{Spread: 0.5, Color: edge}, style.BoxShadow{Y: 4, Blur: 14, Color: style.RGBA(0, 0, 0, 0.16)})).Children(func() {
			ui.Box().Style(style.Height(15), style.Margin(4.5, 0, 0, 9), style.Padding(0, 7), style.Radius(5), style.Background(chip), style.AlignSelf(style.Start), style.Justify(style.Center)).Children(func() {
				ui.Text("my-app").Style(style.FontSize(9.5), style.FontWeight(500), style.TextColor(text), style.SingleLine(true))
			})
			type word struct {
				s string
				c style.Color
			}
			ui.Column().Style(style.Margin(8, 0, 0, 11)).Children(func() {
				for _, line := range [][]word{{{"~/my-app", path}, {"$", sign}, {"git status", text}}, {{"On branch", text}, {"main", path}}, {{"nothing to commit", text}}} {
					ui.Row().Style(style.Gap(lookFont * 0.6)).Children(func() { // a character apart
						for _, w := range line {
							ui.Text(w.s).Style(style.Font(font), style.FontSize(lookFont), style.FixedLineHeight(lookLineH), style.TextColor(w.c), style.SingleLine(true))
						}
					})
				}
			})
		})
	})
}

// positionLabel names the floating terminal's position pos, one of
// settings.TerminalPositions (copy.md 17).
func positionLabel(pos string) string {
	switch pos {
	case settings.PositionCenter:
		return locales.GeneralPositionCenter()
	case settings.PositionBottom:
		return locales.GeneralPositionBottom()
	case settings.PositionLeft:
		return locales.GeneralPositionLeft()
	case settings.PositionRight:
		return locales.GeneralPositionRight()
	case settings.PositionPointer:
		return locales.GeneralPositionPointer()
	}
	return locales.GeneralPositionTop()
}

// positionTiles choose where the floating terminal shows (design.md 3.7):
// a tile for each position, a picture of it, saved as it is chosen, and
// the terminal showing moved there at once. The one chosen plays, and one
// the pointer rests on. The note under them says how At Pointer places the
// terminal, while chosen.
func (p *prefsWindow) positionTiles(k tokens) {
	groupTitle(k, locales.GeneralPosition(), "")
	positions := settings.TerminalPositions
	hint := func() string { return positionHint(p.termPos.Get()) }
	p.pictures = p.pictures[:0]
	ui.RadioGroup(func() {
		for i, pos := range positions {
			setTile(k, p.termPos, pos, i, len(positions), positionLabel(pos), 68, func() {
				p.g.settings.SetTermPosition(pos)
				p.g.saveSettings()
				p.g.term.positionChanged()
				p.choosePicture(pos)
			}, func(tile ui.Element) { p.positionPicture(tile, pos) })
		}
	}).Style(style.Direction(style.Horizontal), style.Gap(8)).Label(locales.GeneralPosition()).Description(hint)
	// As high as the higher of the two notes, wrapped, for what is under it
	// not to move as it changes (design.md 3.7).
	lines := max(textLines(locales.GeneralPositionHint(), 12, pageWidth-2*cardPadX), textLines(locales.GeneralPositionPointerHint(), 12, pageWidth-2*cardPadX))
	setNote(k, hint).Style(style.Margin(noteTop, cardPadX, groupGap, cardPadX), style.MinHeight(float32(lines)*noteLine))
}

// positionHint is the note under 出现位置 while pos is chosen: how At
// Pointer places the terminal, else on which display (copy.md 17).
func positionHint(pos string) string {
	if pos == settings.PositionPointer {
		return locales.GeneralPositionPointerHint()
	}
	return locales.GeneralPositionHint()
}

func (p *prefsWindow) presetsPage(k tokens) {
	p.terminalGroups(k)
	groupTitle(k, locales.PresetsGroup(), "")
	lines := p.of(func() []presetLine {
		out := make([]presetLine, len(p.g.presets))
		for i, pr := range p.g.presets {
			out[i] = presetLine{id: pr.ID, title: presetTitle(pr), subtitle: p.g.presetSubtitle(pr), def: pr.Default}
			if note := p.g.presetNote(pr); note != "" {
				out[i].subtitle, out[i].warn = note, true
			}
		}
		return out
	})
	none := func() bool { return len(lines()) == 0 }
	card(k).Children(func() {
		ui.Show(none, func() {
			ui.Column().Style(style.Height(160), style.Justify(style.Center), style.Align(style.Center), style.Gap(6)).Children(func() {
				sfsymbols.Symbol("apple.terminal").Size(28).Color(k.setText2)
				ui.Text(locales.PresetsEmptyTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.text))
				ui.Text(locales.PresetsEmptyExample()).Style(style.FontSize(13), style.TextColor(k.setText2))
				setPrimaryButton(locales.PresetsAdd()).Style(style.Margin(6, 0, 0, 0)).OnClick(func() { p.edit("") })
			})
		})
		ui.For(lines, func(l presetLine) string { return l.id }, func(l presetLine) {
			ui.Show(func() bool { return len(lines()) > 0 && lines()[0].id != l.id }, func() { groupDivider(k) })
			setRow(rowMin, cardPadY).Style(style.Radius(setRadius)).Role(ui.RoleButton).
				Label(l.title + "，" + l.subtitle).OnClick(func() { p.edit(l.id) }).Children(func() {
				ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
					ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
						ui.Text(l.title).Style(style.FontSize(13), style.FixedLineHeight(18), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
						if l.def {
							ui.Box().Style(style.Height(16), style.Padding(0, 6), style.Radius(5), style.Background(k.setFill2), style.Align(style.Center), style.Justify(style.Center), style.NoShrink(true)).Children(func() {
								ui.Text(locales.PresetDefaultBadge()).Style(style.FontSize(11), style.TextColor(k.setText2), style.SingleLine(true))
							})
						}
					})
					sub := noteText(k, l.subtitle).Style(style.SingleLine(true)).TruncateMiddle()
					if l.warn {
						sub.Style(style.TextColor(k.setWarn))
					}
				})
				sfsymbols.Symbol("chevron.right").Size(11).Color(k.setText2)
			})
		})
	})
	setNote(k, locales.PresetsIntro())
	ui.Show(func() bool { return !none() }, func() {
		ui.Row().Style(style.Margin(12, cardPadX, 0, cardPadX)).Children(func() {
			setButton(k, locales.PresetsAdd()).OnClick(func() { p.edit("") })
		})
	})
	p.deletedPresetsCard(k)
}

// presetLine is a row of the presets' card.
type presetLine struct {
	id, title, subtitle string
	def                 bool
	warn                bool // subtitle says what it needs here (presetNote)
}

// edit opens the editor of the preset with the ID, or of a new one.
// One being edited, and changed, stays: its changes are the user's to save
// or cancel first.
func (p *prefsWindow) edit(id string) {
	if p.draftChanged() {
		return
	}
	p.editID, p.draft = "", presets.Preset{}
	if i := presets.Find(p.g.presets, id); i >= 0 {
		p.editID, p.draft = id, p.g.presets[i]
	}
	p.draftName.Set(p.draft.Name)
	p.draftCommand.Set(p.draft.Command)
	p.beginDraft()
	_, blank := firstBlank(p.envText.Peek())
	p.envOpen.Set(blank) // else closed (settings-design.md 5)
	p.makeDefault.Set(p.draft.Default)
	p.nameProblem = ""
	p.confirmDelete = false
	p.draftWas, p.drafting = p.draftNow(), true
	p.opened++
	p.editing.Set(true)
	p.changed()
}

// draftFields are what the preset editor edits, as its fields have it.
type draftFields struct {
	name, dir, command, env string
	def                     bool
}

func (p *prefsWindow) draftNow() draftFields {
	return draftFields{p.draftName.Peek(), p.draft.Dir, p.draftCommand.Peek(), p.envText.Peek(), p.makeDefault.Peek()}
}

// draftChanged reports whether the preset editor has changes neither saved
// nor canceled.
func (p *prefsWindow) draftChanged() bool { return p.drafting && p.draftNow() != p.draftWas }

// endEdit closes the preset editor, what it changed saved, or canceled by
// the user.
func (p *prefsWindow) endEdit() {
	p.drafting = false
	p.editing.Set(false)
}

// firstBlank is where the value of the first variable without one goes in
// the environment's text, in runes, and whether there is one.
func firstBlank(env string) (at int, ok bool) {
	for line := range strings.SplitAfterSeq(env, "\n") {
		line, _ = strings.CutSuffix(line, "\n")
		n, v, eq := strings.Cut(line, "=")
		if n = strings.TrimSpace(n); eq && n != "" && !strings.HasPrefix(n, "#") && strings.TrimSpace(v) == "" {
			return at + len([]rune(line)), true
		}
		at += len([]rune(line)) + 1
	}
	return 0, false
}

// The measures of the preset editor (settings-design.md 5).
const (
	editorWidth, editorPad      = 480, 22
	editorLabel, editorLabelGap = 72, 12
	editorField                 = editorWidth - 2*editorPad - editorLabel - editorLabelGap
	editorClear                 = 24 // from the window's edges
)

// editor is the dialog editing a preset, over Settings. A press outside it
// doesn't close it while it has changes, and Escape goes to Cancel then,
// which the next one presses: no change is lost unasked.
func (p *prefsWindow) editor(k tokens) {
	ui.Watch(p.editing.Get, func(on, _ bool) {
		switch {
		case on:
		case p.confirmDelete: // Escape on the question: back to the editor
			p.confirmDelete = false
			p.editing.Set(true)
			p.changed()
		case p.draftChanged():
			p.editing.Set(true)
		}
	})
	size := ui.Current().Size()
	ui.DialogBase(p.editing, func(back, panel ui.Element) {
		back.Style(style.Background(style.RGBA(0, 0, 0, 0.18)))
		panel.Style(style.Background(k.setGround), style.Radius(18), style.MaxHeight(func() float32 { return size.Get().Height - 2*editorClear }),
			style.Shadow(style.BoxShadow{Spread: 0.5, Color: k.setRing}, style.BoxShadow{Y: 18, Blur: 50, Color: style.RGBA(0, 0, 0, 0.28)}))
		panel.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Key != ui.KeyEscape || ev.Mods != 0 || p.confirmDelete || !p.draftChanged() {
				return false
			}
			if p.cancelButton.Focused() {
				p.endEdit()
			} else {
				p.cancelButton.Focus(ui.FocusOptions{FocusVisible: true})
			}
			return true
		})
		type shown struct {
			opened  int
			confirm bool
		}
		dyn(&p.model, func() shown { return shown{p.opened, p.confirmDelete} }, func(s shown) {
			if s.confirm {
				p.deleteConfirmation(k)
				return
			}
			p.editorForm(k, panel)
		})
	})
}

// editorForm is the editor's title, over its fields, which scroll where
// the window has no room for them, over its buttons.
func (p *prefsWindow) editorForm(k tokens, panel ui.Element) {
	title := locales.PresetsAdd()
	if p.editID != "" {
		title = presetTitle(p.draft)
	}
	panel.Label(title)
	ui.Column().Style(style.Width(editorWidth), style.Shrink(1)).Children(func() {
		ui.Text(title).Style(style.FontSize(17), style.FixedLineHeight(22), style.FontWeight(700), style.TextColor(k.text), style.SingleLine(true), style.Margin(editorPad, editorPad, 14, editorPad), style.NoShrink(true)).Role(ui.RoleHeading)
		ui.ScrollView().Style(style.Shrink(1)).Children(func() {
			// 4 clear over and under them, for the ring of the focus.
			ui.Column().Style(style.Padding(4, editorPad), style.Gap(12)).Children(func() { p.editorFields(k) })
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.Padding(14, editorPad, editorPad, editorPad), style.NoShrink(true)).Children(func() {
			if p.editID != "" {
				setDangerButton(k, locales.PresetDelete()).OnClick(func() {
					p.confirmDelete = true
					p.changed()
				})
			}
			ui.Spacer()
			setButton(k, locales.Cancel()).Ref(&p.cancelButton).OnClick(p.endEdit)
			setPrimaryButton(locales.Save()).KeyShortcuts(0, ui.KeyEnter).OnClick(p.save)
		})
	})
}

// editorRow is a field of the editor: its label at the left, "" for none,
// level with its control, and what goes under that.
func editorRow(k tokens, label string, field func()) {
	ui.Row().Style(style.Gap(editorLabelGap), style.Align(style.Start), style.NoShrink(true)).Children(func() {
		// The control is labeled with it.
		ui.Text(label).Style(style.Width(editorLabel), style.FontSize(13), style.FixedLineHeight(30), style.TextAlign(style.End), style.TextColor(k.setText2), style.SingleLine(true), style.NoShrink(true)).AccessHidden(true)
		ui.Column().Style(style.Width(editorField), style.NoShrink(true)).Children(field)
	})
}

// editorNote is a text under a field of the editor.
func editorNote[V ui.StringValue](k tokens, text V) ui.Element {
	return noteText(k, text).Style(style.Margin(6, 0, 0, 0))
}

func (p *prefsWindow) editorFields(k tokens) {
	mono := style.Of(style.Font("monospace"), style.FontSize(12.5))
	at, blank := firstBlank(p.envText.Peek())
	editorRow(k, locales.PresetName(), func() {
		problem := p.of(func() string { return p.nameProblem })
		// Enter in a single-line field saves.
		f := setField(k, p.draftName)
		f.Placeholder(locales.PresetNamePlaceholder()).OnSubmit(p.save)
		f.Label(locales.PresetName()).Ref(&p.nameInput).Invalid(func() bool { return problem() != "" })
		if !blank {
			f.AutoFocus()
		}
		f.ErrorMessage(editorNote(k, problem).Style(style.TextColor(k.setDanger)).Hidden(func() bool { return problem() == "" }))
	})
	editorRow(k, locales.PresetFolder(), func() {
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			ui.Box().Style(fieldLook(k), style.Grow(1), style.Basis(0), style.Shrink(1), style.Justify(style.Center)).Children(func() {
				dyn(&p.model, func() string { return p.draft.Dir }, func(dir string) {
					if strings.TrimSpace(dir) != "" {
						ui.Text(presets.ShortPath(dir)).Style(mono, style.TextColor(k.text), style.SingleLine(true)).TruncateMiddle()
					} else { // the default folder, which it starts in
						ui.Text(locales.PresetFolderDefault(presets.ShortPath(p.g.settings.TerminalDir))).Style(style.FontSize(13), style.TextColor(k.setText2), style.SingleLine(true)).TruncateMiddle()
					}
				})
			})
			setButton(k, locales.PresetChoose()).Style(style.NoShrink(true)).OnClick(p.chooseFolder)
		})
		note := p.of(p.draftFolderNote)
		ui.Show(func() bool { return note() != "" }, func() { editorNote(k, note) })
	})
	editorRow(k, locales.PresetCommand(), func() {
		f := setField(k, p.draftCommand)
		f.Placeholder(locales.PresetCommandPlaceholder()).OnSubmit(p.save)
		f.Label(locales.PresetCommand()).Style(mono)
	})
	editorRow(k, "", func() {
		env := ui.CollapsibleBase(p.envOpen)
		env.Trigger.Style(style.Direction(style.Horizontal), style.AlignSelf(style.Start), style.Height(22), style.Gap(6), style.Align(style.Center), style.Radius(5), style.NoShrink(true)).
			Label(locales.PresetEnv()).Children(func() {
			ui.DynamicOn(p.envOpen.Get, func(open bool) {
				arrow := "chevron.right"
				if open {
					arrow = "chevron.down"
				}
				ui.Box().Style(style.Width(12), style.Align(style.Center)).Children(func() { sfsymbols.Symbol(arrow).Size(10).Color(k.setText2) })
			})
			ui.Text(locales.PresetEnv()).Style(style.FontSize(13), style.TextColor(k.setText2), style.SingleLine(true))
		})
		env.Panel(func(panel ui.Element) {
			area := ui.TextAreaBase(p.envText).Lines(3, 6)
			area.Style(fieldLook(k), mono, style.Height(style.Auto), style.Padding(6, 10), style.Margin(6, 0, 0, 0), style.FixedLineHeight(18), style.CaretColor(style.Palette.Accent)).
				Label(locales.PresetEnv())
			if blank { // the first value to fill in
				area.AutoFocus()
				area.SetTextSelection(at, at)
			}
			area.DescribedBy(editorNote(k, locales.PresetEnvHint()))
			if p.envNote() != "" {
				area.DescribedBy(editorNote(k, p.envNote()))
			}
		})
	})
	editorRow(k, "", func() {
		box := ui.Checkbox(p.makeDefault, locales.PresetMakeDefault()).Style(style.FontSize(13), style.TextColor(k.text), style.AlignSelf(style.Start))
		box.DescribedBy(noteText(k, locales.PresetDefaultHint()).Style(style.Margin(2, 0, 0, 24)))
	})
}

// deleteConfirmation asks before deleting the preset, in place of the
// editor: an alert, but with Delete in danger red, and Cancel the default,
// as for any destructive choice on the Mac.
func (p *prefsWindow) deleteConfirmation(k tokens) {
	title := locales.PresetDeleteTitle(presetTitle(p.draft))
	ui.Column().Style(style.Width(340), style.Padding(editorPad), style.Gap(8)).Role(ui.RoleAlertDialog).Label(title).Children(func() {
		ui.Text(title).Style(style.FontSize(14), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		noteText(k, p.deleteMessage())
		ui.Row().Style(style.Margin(10, 0, 0, 0), style.Gap(8)).Children(func() {
			ui.Spacer()
			setButton(k, locales.Cancel()).AutoFocus().OnClick(func() {
				p.confirmDelete = false
				p.changed()
			})
			setDangerButton(k, locales.Delete()).OnClick(p.delete)
		})
	})
}

func (p *prefsWindow) chooseFolder() {
	if dir, ok := p.pickFolder(p.draftDir()); ok {
		p.setDraftFolder(dir)
		p.changed()
	}
}

// pickFolder asks for a folder with the system's dialog, from start: the
// one chosen, as the user reads it (~/Work), and whether there was one.
func (p *prefsWindow) pickFolder(start string) (string, bool) {
	if !isDir(start) {
		start = presets.ExpandHome("~")
	}
	paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{Parent: p.win, Directory: true, DefaultPath: start, CreateDirectories: true, ButtonLabel: locales.DialogChoose()})
	if err != nil {
		log.Print(err)
		return "", false
	}
	if len(paths) == 0 {
		return "", false
	}
	return presets.ShortPath(paths[0]), true
}

// save checks the draft and saves it, or says what to fix under its
// field, the focus in the first.
func (p *prefsWindow) save() {
	d := p.draft
	d.Name = strings.TrimSpace(p.draftName.Peek())
	d.Command = strings.TrimSpace(p.draftCommand.Peek())
	d.ID = p.editID
	name := presets.Validate(d, p.g.presets)
	p.nameProblem = ""
	switch name {
	case presets.NameEmpty:
		p.nameProblem = locales.PresetNameEmpty()
	case presets.NameTaken:
		p.nameProblem = locales.PresetNameTaken(d.Name)
	}
	p.changed()
	if p.nameProblem != "" {
		p.nameInput.Focus()
		return
	}
	if d.ID == "" {
		d.ID = presets.NewID()
	}
	here := p.endDraft(&d)
	d.Default = p.makeDefault.Peek()
	ps := slices.Clone(p.g.presets)
	if d.Default {
		for i := range ps {
			ps[i].Default = false
		}
	}
	if i := presets.Find(ps, d.ID); i >= 0 {
		ps[i] = d
	} else {
		ps = append(ps, d)
	}
	if err := p.g.savePresetsHere(ps, d.ID, here); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.endEdit()
	p.draftSaved(d.ID)
}

func (p *prefsWindow) delete() {
	p.confirmDelete = false
	p.changed()
	ps := slices.Clone(p.g.presets)
	if i := presets.Find(ps, p.editID); i >= 0 {
		ps = slices.Delete(ps, i, i+1)
	}
	if err := p.g.savePresets(ps); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.endEdit()
}

// terminalSizeChanged shows the size the floating terminal was dragged to.
func (p *prefsWindow) terminalSizeChanged() {
	p.termWidth.Set(float64(p.g.settings.TermWidth()))
	p.termHeight.Set(float64(p.g.settings.TermHeight()))
}

// backendSelect is the drop-down of Settings › Terminal's row 终端运行在,
// choosing among backendOptions, by their labels, into p.termBackend.
// ui.Select's look, as it can't show icons: each option has its app's
// (backendIcon), 16 DIPs, 6 from its name, or, if one can't be had, none
// has (design.md 4.4).
func (p *prefsWindow) backendSelect(k tokens) ui.Element {
	// option shows an option: its icon and its name.
	option := func(label string, icon func()) {
		ui.Row().Style(style.Gap(backendIconGap), style.Align(style.Center), style.Shrink(1)).Children(func() {
			if icon != nil {
				icon()
			}
			ui.Text(label).Style(style.SingleLine(true), style.Shrink(1))
		})
	}
	// iconOf is the icon of the option i of backends, nil for none.
	iconOf := func(backends []string, i int) func() {
		if icons := p.backendIcons(backends); icons != nil {
			return icons[i]
		}
		return nil
	}
	sel := ui.SelectBase(p.termBackend)
	hovered := ui.NewSignal(false) // the options open, it is as at rest
	sel.Trigger.Style(style.Height(buttonHeight), style.Padding(0, 8, 0, buttonPad), style.Gap(8), style.Radius(buttonHeight/2), style.TextColor(k.text), raised(k),
		style.When(func() bool { return hovered.Get() && !sel.Open() }, style.Background(k.setRaiseHover)),
		style.Pressed(style.Background(k.setRaisePress)), pressedIn(), style.Justify(style.SpaceBetween), style.Align(style.Center), style.NoShrink(true), style.FontSize(buttonFont), style.FontWeight(500)).
		OnHover(hovered.Set).Label(locales.GeneralTermBackend()).Value(p.termBackend).Children(func() {
		type shown struct {
			backend string
			icon    bool
		}
		dyn(&p.model, func() shown {
			backends := p.backendOptions()
			i := max(slices.Index(backendLabels(backends), p.termBackend.Get()), 0)
			return shown{backends[i], iconOf(backends, i) != nil}
		}, func(s shown) {
			var icon func()
			if s.icon {
				icon = p.backendIcon(s.backend)
			}
			option(backendLabel(s.backend), icon)
		})
		sfsymbols.Symbol("chevron.up.chevron.down").Size(9).Color(k.setText2)
	})
	sel.Popup(func(panel ui.Element) { // 4 under the button, as MyGo places it
		panel.Style(style.Padding(4), style.Radius(8), style.Background(style.Palette.Background), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
			style.Shadow(style.BoxShadow{Y: 6, Blur: 20, Color: style.RGBA(0, 0, 0, 0.18)}))
		backends := ui.Untrack(p.backendOptions)
		for i, label := range backendLabels(backends) {
			sel.Item(label).Label(label).FocusRing(false).Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Padding(6, 10), style.Radius(6),
				style.When(func() bool { return p.termBackend.Get() == label }, style.Background(style.Palette.Surface)), // under the highlight
				style.Focused(style.Background(style.Palette.Accent), style.TextColor(style.Palette.AccentText))).
				Children(func() { option(label, iconOf(backends, i)) })
		}
	})
	return sel.Trigger
}

// backendIcons draws the icons of backendSelect's options, those of
// backends (backendIcon): all of them, or, if one can't be had (Rex's,
// which the system gives), none, nil (design.md 4.4).
func (p *prefsWindow) backendIcons(backends []string) []func() {
	icons := make([]func(), len(backends))
	for i, b := range backends {
		if icons[i] = p.backendIcon(b); icons[i] == nil {
			return nil
		}
	}
	return icons
}

// The icons of backendSelect's options, in DIPs: their frame, the gap
// to their names, and herdr's square in the frame, its corners (design.md
// 4.4).
const (
	backendIcon, backendIconGap          = 16, 6
	backendHerdrMark, backendHerdrRadius = 13, 3
)

// backendIcon draws the icon of the option of backend in Settings ›
// Terminal's drop-down: Gocast's own, Rex's from its app, while the system
// has it, herdr's mark, which Gocast carries, outlined; nil for none.
func (p *prefsWindow) backendIcon(backend string) func() {
	var b *ui.Bitmap
	switch backend {
	case settings.BackendGocast:
		b = appIcon()
	case settings.BackendRex:
		if path := sysAppPath(rex.BundleID); path != "" {
			b = p.g.launcher.clip.fileIcon(path, backendIcon)
		}
	case settings.BackendHerdr:
		return func() { herdrMark(backendIcon, backendHerdrMark, backendHerdrRadius, true) }
	}
	if b == nil {
		return nil
	}
	return func() {
		ui.Image(b).Style(style.Width(backendIcon), style.Height(backendIcon), style.NoShrink(true)).AccessHidden(true)
	}
}

// editPreset shows Settings with the editor of the preset with the ID.
func (g *gocast) editPreset(id string) {
	g.prefs.show(pagePresets)
	g.prefs.edit(id)
}

// addPreset shows Settings with the editor of a new preset.
func (g *gocast) addPreset() {
	g.prefs.show(pagePresets)
	g.prefs.edit("")
}

// defaultPreset returns the default preset, or nil for a plain terminal.
func (g *gocast) defaultPreset() *presets.Preset {
	if i := presets.DefaultPreset(g.presets); i >= 0 {
		p := g.presets[i]
		return &p
	}
	return nil
}

// folderLook is what the default folder's row shows.
type folderLook struct {
	dir        string
	home, gone bool
}

// defaultFolderRow is a row of the terminal's group (design.md 4.4): the
// folder new terminals start in, and Choose….
func (p *prefsWindow) defaultFolderRow(k tokens, g *group) {
	look := p.of(func() folderLook {
		dir := p.g.settings.TerminalDir
		home := strings.TrimSpace(dir) == "" || presets.ExpandHome(dir) == presets.ExpandHome("~")
		return folderLook{dir, home, p.folderGone}
	})
	hint := func() rowNote {
		if look().gone {
			return rowNote{text: locales.GeneralDefaultFolderMissing(), warn: true}
		}
		return rowNote{text: locales.GeneralDefaultFolderHint()}
	}
	g.rowWith(k, locales.GeneralDefaultFolder(), hint, nil, func() {
		ui.DynamicOn(look, func(f folderLook) {
			value := func(s string) ui.Element {
				return ui.Text(s).Style(style.FontSize(13), style.TextColor(k.setText2), style.SingleLine(true), style.MaxWidth(200))
			}
			if f.home {
				value(locales.GeneralDefaultFolderHome())
				return
			}
			value(presets.ShortPath(f.dir)).Style(style.Strikethrough(f.gone)).TruncateMiddle().Tooltip(presets.ExpandHome(f.dir))
		})
		setButton(k, locales.PresetChoose()).Label(locales.GeneralDefaultFolder()).OnClick(p.chooseDefaultFolder)
	})
}

// chooseDefaultFolder asks for the default folder, from the one it is;
// choosing the home folder sets it back.
func (p *prefsWindow) chooseDefaultFolder() {
	dir, ok := p.pickFolder(p.g.workDir(presets.Preset{}))
	if !ok {
		return
	}
	if dir == "~" {
		dir = ""
	}
	p.g.settings.TerminalDir = dir
	p.g.saveSettings()
	p.checkDefaultFolder()
	p.changed()
}

// checkDefaultFolder looks whether the default folder is there: as
// Settings shows, and each time it comes to the front.
func (p *prefsWindow) checkDefaultFolder() {
	dir := p.g.settings.TerminalDir
	p.folderGone = strings.TrimSpace(dir) != "" && !isDir(presets.ExpandHome(dir))
}

// backendNoteFor is how long the note after a switch shows.
const backendNoteFor = 6 * time.Second

// backendLabel is the option of the backend b (settings.TerminalBackends)
// in 终端运行在.
func backendLabel(b string) string {
	switch b {
	case settings.BackendRex:
		return locales.GeneralTermBackendRex()
	case settings.BackendHerdr:
		return locales.GeneralTermBackendHerdr()
	}
	return locales.GeneralTermBackendGocast()
}

// backendLabels are the options of backends.
func backendLabels(backends []string) []string {
	labels := make([]string, len(backends))
	for i, b := range backends {
		labels[i] = backendLabel(b)
	}
	return labels
}

// backendOptions are the backends 终端运行在 offers: Gocast, and Rex and
// herdr where they are installed, or chosen.
func (p *prefsWindow) backendOptions() []string {
	chosen := p.g.settings.TermBackend()
	backends := []string{settings.BackendGocast}
	if p.rexAvailable || chosen == settings.BackendRex {
		backends = append(backends, settings.BackendRex)
	}
	if p.herdrAvailable || chosen == settings.BackendHerdr {
		backends = append(backends, settings.BackendHerdr)
	}
	return backends
}

// checkRex looks whether Rex is installed, and, chosen, whether it can be
// reached: as Settings shows, Rex is chosen, and each time Settings comes
// to the front. It connects to Rex for real (sysRexTestConnect), off the
// main thread, for up to rexTestTimeout, the row saying so meanwhile; an
// answer after the user chose again, or Settings asked again, is let be.
func (p *prefsWindow) checkRex() {
	p.rexAvailable = rex.Available()
	p.rexCheck++
	defer p.changed()
	if p.g.settings.TermBackend() != settings.BackendRex {
		p.rexTesting, p.rexFail = false, nil
		return
	}
	p.rexTesting = true
	gen := p.rexCheck
	rexTestGo(p, sysRexTestConnect, func(err error) {
		if gen != p.rexCheck {
			return
		}
		p.rexTesting, p.rexFail = false, nil
		if err != nil {
			p.rexFail = rex.AsConnError(rex.StepConnect, err)
			log.Printf("rex: Settings: %s failed (%s): %s", p.rexFail.Step, p.rexFail.Kind, firstLines(rex.Scrub(err.Error()), 2))
		}
		p.changed()
	})
}

// checkHerdr looks whether herdr is installed, and, chosen, whether it
// can be reached, as checkRex looks at Rex: connecting for real
// (sysHerdrTestConnect), which starts herdr where it isn't running, as a
// tab of herdr's would (it has no app the user could open).
func (p *prefsWindow) checkHerdr() {
	p.herdrAvailable = herdr.Available()
	p.herdrCheck++
	defer p.changed()
	if p.g.settings.TermBackend() != settings.BackendHerdr {
		p.herdrTesting, p.herdrFail = false, nil
		return
	}
	p.herdrTesting = true
	gen := p.herdrCheck
	rexTestGo(p, func() error { return sysHerdrTestConnect(p.g) }, func(err error) {
		if gen != p.herdrCheck {
			return
		}
		p.herdrTesting, p.herdrFail = false, err
		if err != nil {
			log.Printf("herdr: Settings: %s", firstLines(err.Error(), 2))
		}
		p.changed()
	})
}

// rexTestGo runs Settings' test connection test off the main thread,
// then done with its answer on it; at once in a test, drawn with no
// window, unless the test holds it.
var rexTestGo = func(p *prefsWindow, test func() error, done func(error)) {
	if p.win == nil {
		done(test())
		return
	}
	go func() {
		err := test()
		p.win.Update(func() { done(err) })
	}()
}

// endBackendNote puts the usual note back under 终端运行在: the user left
// the page.
func (p *prefsWindow) endBackendNote() {
	p.backendNote = ""
	p.backendGen++
	p.changed()
}

// backendLook is what 终端运行在 shows: whether it shows, its note, or,
// connecting, what it says in the note's place, and whether herdr's
// limits stand under it.
type backendLook struct {
	shown   bool
	testing string
	note    rowNote
	limits  bool
}

// backendOf is what 终端运行在 shows as Settings stands.
func (p *prefsWindow) backendOf() backendLook {
	chosen := p.g.settings.TermBackend()
	if !p.rexAvailable && !p.herdrAvailable && chosen == settings.BackendGocast && p.backendNote == "" {
		return backendLook{}
	}
	look := backendLook{shown: true, note: rowNote{text: locales.GeneralTermBackendGocastHint()}, limits: chosen == settings.BackendHerdr}
	switch {
	case chosen == settings.BackendRex && p.rexTesting:
		// Connecting, in the note's place (copy.md 21.5).
		look.note, look.testing = rowNote{}, locales.GeneralTermBackendConnecting()
	case chosen == settings.BackendRex && p.rexFail != nil:
		// Can't reach Rex: and why, whatever the reason (copy.md 21.5).
		look.note = rowNote{text: locales.GeneralTermBackendUnreachableReason(rexReason(p.rexFail)), warn: true}
	case chosen == settings.BackendHerdr && p.herdrTesting:
		look.note, look.testing = rowNote{}, locales.GeneralTermBackendHerdrConnecting()
	case chosen == settings.BackendHerdr && p.herdrFail != nil:
		look.note = rowNote{text: locales.GeneralTermBackendHerdrUnreachable(herdrReason(p.herdrFail)), warn: true}
	case p.backendNote != "":
		look.note.text = p.backendNote
	case chosen == settings.BackendRex:
		look.note.text = locales.GeneralTermBackendRexHint()
	case chosen == settings.BackendHerdr:
		look.note.text = locales.GeneralTermBackendHerdrHint()
	}
	return look
}

// backendRow chooses where the floating terminal's new tabs run, first
// in the terminal's group, a divider under it: only where Rex or herdr is
// installed, or one still chosen (removed since: the user must be able to
// switch back), or switched from just now; each an option where it is, or
// is chosen. The note under it says what the option chosen does; after a
// switch, for backendNoteFor, that open tabs stay where they are (way A
// of copy.md 21.2); the one chosen out of reach, a warning. herdr chosen,
// what it can't do yet goes under the row, across it (design.md 4.4,
// copy.md 23.1).
func (p *prefsWindow) backendRow(k tokens) {
	c := ui.Current()
	look := p.of(p.backendOf)
	ui.Show(func() bool { return look().shown }, func() {
		testing := func() {
			ui.DynamicOn(func() string { return look().testing }, func(text string) {
				if text == "" {
					return
				}
				ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
					ui.Spinner().Style(style.Width(12), style.Height(12), style.TextColor(k.textSecondary)).AccessHidden(true)
					ui.Text(text).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
				})
			})
		}
		limits := func() {
			ui.Show(func() bool { return look().limits }, func() {
				ui.Text(locales.GeneralTermBackendHerdrLimits()).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary))
			})
		}
		groupDivider(k)
		(&group{}).rowBelow(k, locales.GeneralTermBackend(), func() rowNote { return look().note }, testing, func() {
			p.backendSelect(k).OnChange(func() { p.backendChosen(c) })
		}, limits)
	})
}

// backendChosen is the user choosing an option of 终端运行在: saved, the
// note after a switch shown for backendNoteFor.
func (p *prefsWindow) backendChosen(c *ui.Context) {
	chosen := p.g.settings.TermBackend()
	backends := p.backendOptions()
	b := backends[max(slices.Index(backendLabels(backends), p.termBackend.Peek()), 0)]
	p.endBackendNote()
	if b == chosen {
		return
	}
	switch b {
	case settings.BackendRex:
		p.backendNote = locales.GeneralTermBackendToRex()
	case settings.BackendHerdr:
		p.backendNote = locales.GeneralTermBackendToHerdr()
	default:
		p.backendNote = locales.GeneralTermBackendToGocast()
	}
	gen := p.backendGen
	c.After(backendNoteFor, func() {
		if gen == p.backendGen {
			p.endBackendNote()
		}
	})
	p.g.settings.SetTermBackend(b)
	p.g.saveSettings()
	p.checkRex()
	p.checkHerdr()
}
