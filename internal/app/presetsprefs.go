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
	"gocast/locales"
)

// terminalGroup is the floating terminal's own settings, over the
// presets on their page, with the note on resizing under it (design.md
// 4.4).
func (p *prefsWindow) terminalGroup(k tokens) {
	// From the least the terminal is wide on its display: the width set
	// shown no less, though kept until changed, whichever of them changes.
	lo := p.of(func() int { return settings.MinTermWidth(p.g.term.workAreaWidth()) })
	ui.Watch(func() [2]float64 { return [2]float64{p.termWidth.Get(), float64(lo())} }, func(w, _ [2]float64) {
		if w[0] < w[1] {
			p.termWidth.Set(w[1])
		}
	})
	newGroupNoted(k, locales.GeneralTerminalGroupHint(), func(g *group) {
		p.backendRow(k)
		p.defaultFolderRow(k, g)
		p.lookRow(k, g)
		g.row(k, locales.GeneralFontSize(), "", func() {
			ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
				ui.Text(func() string { return strconv.FormatFloat(p.fontSize.Get(), 'f', -1, 32) }).
					Style(style.FontSize(13), style.Font("monospace"), style.TextColor(k.text))
				ui.Stepper(p.fontSize, settings.MinFontSize, settings.MaxFontSize, 1).Label(locales.GeneralFontSize()).OnChange(func() {
					// Kept, 13 too: chosen here, it is Gocast's from now on,
					// whatever Ghostty's config says (settings.Settings.FontSize).
					size := math.Round(p.fontSize.Peek()) // a step from Ghostty's 16.5
					p.fontSize.Set(size)
					p.g.settings.FontSize = int(size)
					p.g.saveSettings()
					p.g.term.fontChanged()
				})
			})
		})
		p.positionRow(k, g)
		sizeHint := locales.GeneralSizeHint()
		g.row(k, locales.GeneralWidth(), sizeHint, func() {
			dyn(&p.model, lo, func(lo int) {
				p.percentSlider(k, locales.GeneralWidth(), p.termWidth, lo, settings.MaxTerminalWidth, func(v int) {
					p.g.settings.TerminalWidth = v
					p.g.saveSettings()
					p.g.term.sizeChanged()
				})
			})
		})
		g.row(k, locales.GeneralHeight(), sizeHint, func() {
			p.percentSlider(k, locales.GeneralHeight(), p.termHeight, settings.MinTerminalHeight, settings.MaxTerminalHeight, func(v int) {
				p.g.settings.TerminalHeight = v
				p.g.saveSettings()
				p.g.term.sizeChanged()
			})
		})
		g.row(k, locales.GeneralHideOnBlur(), locales.GeneralHideOnBlurHint(), func() {
			setSwitch(k, p.hideBlur, locales.GeneralHideOnBlur()).OnChange(func() {
				p.g.settings.KeepTerminalOnBlur = !p.hideBlur.Peek()
				p.g.saveSettings()
			})
		})
	})
}

// lookRow chooses what the floating terminal looks like (design.md 3.3b,
// 4.4): Ghostty or Gocast, the note under it saying what the one chosen
// is, Ghostty's whether the user's Ghostty config changed it (copy.md
// 20). Saved, and every tab of the terminal changed, at once; the font
// size shown the look's, till the user chose one.
func (p *prefsWindow) lookRow(k tokens, g *group) {
	hint := p.of(func() rowNote {
		if i := p.termLook.Get(); i >= 0 && settings.TerminalLooks[i] == settings.LookGocast {
			return rowNote{text: locales.GeneralTermLookGocastHint()}
		}
		return rowNote{text: p.g.term.confHint()}
	})
	g.rowWith(k, locales.GeneralTermLook(), hint, nil, func() {
		setSegmented(k, p.termLook, locales.GeneralTermLookGhostty(), locales.GeneralTermLookGocast()).Label(locales.GeneralTermLook()).OnChange(func() {
			p.g.settings.SetTermLook(settings.TerminalLooks[p.termLook.Peek()])
			p.g.saveSettings()
			p.g.term.lookChanged()
			p.fontSize.Set(float64(p.g.term.fontSize()))
			p.changed()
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

// positionRow chooses where the floating terminal shows (design.md 3.7):
// its name and note over a row of the six positions' pictures, a radio
// group, each named under its picture. A picture clicked, or its name, or
// the arrows, choose it: saved at once, and the terminal showing moved
// there at once. The note says how At Pointer places it, while chosen.
func (p *prefsWindow) positionRow(k tokens, g *group) {
	if g.rows > 0 {
		groupDivider(k)
	}
	g.rows++
	// The note of the position chosen, as the pictures show it; as high
	// as the higher of the two, wrapped, for the pictures under it not to
	// move as it changes (design.md 3.7).
	hint := func() string { return positionHint(p.termPos.Get()) }
	lines := max(textLines(locales.GeneralPositionHint(), 12, positionRowWidth), textLines(locales.GeneralPositionPointerHint(), 12, positionRowWidth))
	hintHeight := float32(lines) * 12 * 1.4
	ui.Column().Style(style.Padding(cardPadY, cardPadX), style.Gap(12)).Children(func() {
		ui.Column().Style(style.Gap(3)).Children(func() {
			ui.Text(locales.GeneralPosition()).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text))
			ui.Text(hint).Style(style.FontSize(12), style.LineHeight(1.4), style.TextColor(k.textSecondary), style.MinHeight(hintHeight))
		})
		p.positionPictures(k, hint)
	})
}

// positionHint is the note under 出现位置 while pos is chosen: how At
// Pointer places the terminal, else on which display (copy.md 17).
func positionHint(pos string) string {
	if pos == settings.PositionPointer {
		return locales.GeneralPositionPointerHint()
	}
	return locales.GeneralPositionHint()
}

// positionRowWidth is the width of the row of pictures: the page's content's,
// less the row's padding; about 90 for each of six (design.md 4.3).
const positionRowWidth = pageWidth - 2*cardPadX

// positionsPerRow is how many pictures a row of them holds: all of them,
// or half where a cell would be under pictureCell wide, from the row's
// width, which is fixed.
func positionsPerRow(n int) int {
	if positionRowWidth/float32(n) < pictureCell {
		return (n + 1) / 2
	}
	return n
}

// positionPictures is the radio group of the positions' pictures, across
// the row in cells of equal width, in two rows of three where a cell
// would be under pictureCell wide. The arrows choose the next or the one
// before, stopping at the ends. The picture chosen plays, and one the
// pointer rests on (design.md 3.7).
func (p *prefsWindow) positionPictures(k tokens, hint func() string) {
	positions := settings.TerminalPositions
	perRow := positionsPerRow(len(positions))
	p.pictures = p.pictures[:0]
	cell := func(i int, pos string) {
		name := positionLabel(pos)
		chosen := func() bool { return p.termPos.Get() == pos }
		item := ui.RadioBase(p.termPos, pos).Style(style.Direction(style.Vertical), style.Grow(1), style.Basis(0), style.Align(style.Center), style.Gap(nameGap), style.Cursor(style.CursorDefault)).
			FocusRing(false).Label(name)
		item.OnChange(func() {
			p.g.settings.SetTermPosition(pos)
			p.g.saveSettings()
			p.g.term.positionChanged()
			p.choosePicture(pos)
		})
		// The group goes round from the last to the first: not here.
		item.OnKey(func(ev ui.KeyEvent) bool {
			if ev.Mods != 0 {
				return false
			}
			switch ev.Key {
			case ui.KeyLeft, ui.KeyUp:
				return i == 0
			case ui.KeyRight, ui.KeyDown:
				return i == len(positions)-1
			}
			return false
		})
		item.Children(func() {
			p.positionPicture(item, pos, chosen)
			ui.Text(name).Style(style.FontSize(12), style.FixedLineHeight(nameLine), style.SingleLine(true), style.TextColor(k.textSecondary),
				style.When(chosen, style.FontWeight(500), style.TextColor(k.text))).AccessHidden(true)
		})
	}
	ui.RadioGroup(func() {
		for start := 0; start < len(positions); start += perRow {
			ui.Row().Children(func() {
				for i := start; i < min(start+perRow, len(positions)); i++ {
					cell(i, positions[i])
				}
			})
		}
	}).Style(style.Gap(pictureRowGap)).Label(locales.GeneralPosition()).Description(hint)
}

func (p *prefsWindow) presetsPage(k tokens) {
	p.terminalGroup(k)
	groupTitle(k, locales.PresetsGroup(), locales.PresetsIntro())
	lines := p.of(func() []presetLine {
		out := make([]presetLine, len(p.g.presets))
		for i, pr := range p.g.presets {
			out[i] = presetLine{id: pr.ID, title: presetTitle(pr), subtitle: p.g.presetSubtitle(pr), def: pr.Default}
		}
		return out
	})
	ui.Show(func() bool { return len(lines()) == 0 }, func() {
		card(k).Style(style.Height(160), style.Justify(style.Center), style.Align(style.Center), style.Gap(6)).Children(func() {
			sfsymbols.Symbol("apple.terminal").Size(28).Color(k.textSecondary)
			ui.Text(locales.PresetsEmptyTitle()).Style(style.FontSize(15), style.FontWeight(600), style.TextColor(k.text))
			ui.Text(locales.PresetsEmptyExample()).Style(style.FontSize(13), style.TextColor(k.textSecondary))
			setPrimaryButton(locales.PresetsAdd()).Style(style.Margin(6, 0, 0, 0)).OnClick(func() { p.edit("") })
		})
	}, func() {
		card(k).Children(func() {
			ui.For(lines, func(l presetLine) string { return l.id }, func(l presetLine) {
				ui.Show(func() bool { return len(lines()) > 0 && lines()[0].id != l.id }, func() { groupDivider(k) })
				ui.Row().Style(style.Height(52), style.Padding(0, cardPadX), style.Gap(8), style.Align(style.Center)).Role(ui.RoleButton).
					Label(l.title + "，" + l.subtitle).OnClick(func() { p.edit(l.id) }).Children(func() {
					ui.Column().Style(style.Grow(1), style.Shrink(1), style.Gap(2)).Children(func() {
						ui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							ui.Text(l.title).Style(style.FontSize(13), style.FontWeight(500), style.TextColor(k.text), style.SingleLine(true), style.Shrink(1))
							if l.def {
								ui.Box().Style(style.Height(18), style.Padding(0, 6), style.Radius(9), style.Background(k.keycap), style.Align(style.Center), style.Justify(style.Center)).Children(func() {
									ui.Text(locales.PresetDefaultBadge()).Style(style.FontSize(11), style.TextColor(k.textSecondary))
								})
							}
						})
						ui.Text(l.subtitle).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
					})
					sfsymbols.Symbol("chevron.right").Size(12).Color(k.textSecondary)
				})
			})
		})
		ui.Row().Style(style.Margin(12, 0, 0, 0)).Children(func() {
			setButton(k, "+ "+locales.PresetsAdd()).OnClick(func() { p.edit("") })
		})
	})
}

// presetLine is a row of the presets' card.
type presetLine struct {
	id, title, subtitle string
	def                 bool
}

// edit opens the editor of the preset with the ID, or of a new one.
func (p *prefsWindow) edit(id string) {
	p.editID, p.draft = "", presets.Preset{}
	if i := presets.Find(p.g.presets, id); i >= 0 {
		p.editID, p.draft = id, p.g.presets[i]
	}
	p.draftName.Set(p.draft.Name)
	p.draftCommand.Set(p.draft.Command)
	p.envText.Set(presets.FormatEnv(p.draft.Env))
	p.envOpen.Set(p.envText.Peek() != "")
	p.makeDefault.Set(p.draft.Default)
	p.nameProblem = ""
	p.confirmDelete = false
	p.editing.Set(true)
	p.changed()
}

// editor is the dialog editing a preset, over Settings.
func (p *prefsWindow) editor(k tokens) {
	// Escape on the question: back to the editor.
	ui.Watch(p.editing.Get, func(on, _ bool) {
		if !on && p.confirmDelete {
			p.confirmDelete = false
			p.editing.Set(true)
			p.changed()
		}
	})
	ui.Dialog(p.editing, func(panel ui.Element) {
		modalLook(panel)
		dyn(&p.model, func() bool { return p.confirmDelete }, func(confirm bool) {
			if confirm {
				p.deleteConfirmation(k)
				return
			}
			p.editorForm(k)
		})
	})
}

// editorForm is the editor's fields, over its buttons.
func (p *prefsWindow) editorForm(k tokens) {
	ui.Column().Style(style.Width(460), style.Padding(20), style.Gap(16)).Children(func() {
		ui.Form(func() {
			ui.Field(locales.PresetName(), func() {
				// Enter in a single-line field saves.
				ui.TextInput(p.draftName).Placeholder(locales.PresetNamePlaceholder()).OnSubmit(p.save).Ref(&p.nameInput).AutoFocus().Style(style.CaretColor(style.Palette.Accent))
			}).Error(p.of(func() string { return p.nameProblem }))
			ui.Field(locales.PresetFolder(), func() {
				ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
					ui.Box().Style(style.Height(28), style.Grow(1), style.Shrink(1), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline),
						style.Justify(style.Center)).Children(func() {
						dyn(&p.model, func() string { return p.draft.Dir }, func(dir string) {
							if strings.TrimSpace(dir) != "" {
								ui.Text(presets.ShortPath(dir)).Style(style.FontSize(12), style.Font("monospace"), style.TextColor(k.text), style.SingleLine(true)).TruncateMiddle()
							} else { // the default folder, which it starts in
								ui.Text(locales.PresetFolderDefault(presets.ShortPath(p.g.settings.TerminalDir))).Style(style.FontSize(12), style.TextColor(k.textSecondary), style.SingleLine(true)).TruncateMiddle()
							}
						})
					})
					setButton(k, locales.PresetChoose()).OnClick(p.chooseFolder)
				})
			})
			ui.Field(locales.PresetCommand(), func() {
				ui.TextInput(p.draftCommand).Placeholder(locales.PresetCommandPlaceholder()).OnSubmit(p.save).Style(style.Font("monospace"), style.FontSize(13), style.CaretColor(style.Palette.Accent))
			})
			ui.Field("", func() {
				ui.Collapsible(locales.PresetEnv(), p.envOpen, func() {
					ui.TextArea(p.envText).Lines(4, 4).Placeholder(locales.PresetEnvHint()).Label(locales.PresetEnv()).Style(style.Font("monospace"), style.FontSize(12), style.CaretColor(style.Palette.Accent))
				})
			})
			ui.Field("", func() {
				ui.Checkbox(p.makeDefault, locales.PresetMakeDefault())
			}).Description(locales.PresetDefaultHint())
		})
		ui.Row().Style(style.Gap(8), style.Align(style.Center)).Children(func() {
			if p.editID != "" {
				ui.Text(locales.PresetDelete()).Style(style.FontSize(13), style.TextColor(k.danger)).Role(ui.RoleButton).
					Label(locales.PresetDelete()).OnClick(func() {
					p.confirmDelete = true
					p.changed()
				})
			}
			ui.Spacer()
			setButton(k, locales.Cancel()).OnClick(func() { p.editing.Set(false) })
			setPrimaryButton(locales.Save()).KeyShortcuts(0, ui.KeyEnter).OnClick(p.save)
		})
	})
}

// deleteConfirmation asks before deleting the preset, in place of the
// editor: an alert, but with Delete in danger red, and Cancel the default,
// as for any destructive choice on the Mac.
func (p *prefsWindow) deleteConfirmation(k tokens) {
	title := locales.PresetDeleteTitle(presetTitle(p.draft))
	ui.Column().Style(style.Width(300), style.Padding(20), style.Gap(8)).Role(ui.RoleAlertDialog).Label(title).Children(func() {
		ui.Text(title).Style(style.FontSize(13), style.FontWeight(600), style.TextColor(k.text)).Role(ui.RoleHeading)
		ui.Text(locales.PresetDeleteMessage()).Style(style.FontSize(12), style.TextColor(k.textSecondary))
		ui.Row().Style(style.Margin(12, 0, 0, 0), style.Gap(8)).Children(func() {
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
	if dir, ok := p.pickFolder(p.g.workDir(p.draft)); ok {
		p.draft.Dir = dir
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
	d.Env = presets.ParseEnv(p.envText.Peek())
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
	if err := p.g.savePresets(ps); err != nil {
		log.Printf("presets: %v", err)
		return
	}
	p.editing.Set(false)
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
	p.editing.Set(false)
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
func (p *prefsWindow) backendSelect() ui.Element {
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
	sel.Trigger.Style(style.Padding(6, 14), style.Gap(6), style.Radius(6), style.BorderWidth(1), style.BorderColor(style.Palette.Border),
		style.TextColor(style.Palette.Text), style.Background(style.Palette.Surface),
		style.When(func() bool { return hovered.Get() && !sel.Open() }, style.Background(style.Palette.SurfaceHover)),
		style.Pressed(style.Background(style.Palette.SurfacePressed)), style.Justify(style.SpaceBetween), style.Align(style.Center), style.Width(160)).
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
		ui.Box().Style(style.Width(10), style.Height(10), style.NoShrink(true)).Draw(func(pt *ui.Painter, r ui.Rect) {
			var path ui.Path
			path.MoveTo(r.X+r.W*0.1, r.Y+r.H*0.3).LineTo(r.X+r.W*0.5, r.Y+r.H*0.7).LineTo(r.X+r.W*0.9, r.Y+r.H*0.3)
			pt.StrokePath(&path, 1.5, style.Palette.TextMuted)
		})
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

// defaultFolderRow is the first row of the terminal's group (design.md
// 4.4): the folder new terminals start in, and Choose….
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
		ui.Row().Style(style.Gap(8), style.Align(style.Center), style.NoShrink(true)).Children(func() {
			// A small box on the card, not a card (design.md 4.3).
			ui.DynamicOn(look, func(f folderLook) {
				box := ui.Box().Style(style.Width(240), style.Height(28), style.Padding(0, 8), style.Radius(6), style.Background(k.cardFill), style.BorderWidth(1), style.BorderColor(k.hairline), style.Justify(style.Center)).
					OnClick(p.chooseDefaultFolder)
				if f.home {
					box.Children(func() {
						ui.Text(locales.GeneralDefaultFolderHome()).Style(style.FontSize(12), style.TextColor(k.text), style.SingleLine(true))
					})
					return
				}
				box.Tooltip(presets.ExpandHome(f.dir)).Children(func() {
					t := ui.Text(presets.ShortPath(f.dir)).Style(style.FontSize(12), style.Font("monospace"), style.SingleLine(true), style.TextColor(k.text)).TruncateMiddle()
					if f.gone {
						t.Style(style.TextColor(k.textSecondary), style.Strikethrough(true))
					}
				})
			})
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
		(&group{}).rowBelow(k, locales.GeneralTermBackend(), func() rowNote { return look().note }, testing, func() {
			p.backendSelect().OnChange(func() { p.backendChosen(c) })
		}, limits)
		groupDivider(k)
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
