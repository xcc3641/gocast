package app

import (
	"slices"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/locales"
)

// Renaming a tab in place (design.md 3.4a, copy.md 22): a double click on
// its title, or Rename Tab in its context menu, turns the tab into a
// field. Enter, or the focus going elsewhere, keeps the name; Escape
// leaves it as it was. A name the user gave wins over the automatic
// title (the preset's, or 「终端」), which an empty name goes back to.
//
// A tab running in the terminal host keeps its name in its panes' meta
// (tabMeta.Name), for a Gocast started again; a tab of Rex's is named by
// its window's label in Rex, which Rex keeps and Rex.app renames too
// (syncRex follows it).

// TODO(mygo 1.0): ui.Handle is gone: an ui.Element lasts as long as the element; keep it with .Ref(&el)
// tabRename is the rename in progress: of the tab t, the field's text,
// bound to it, and the title it had, and its width, as it began.
type tabRename struct {
	t         *tab
	text      string
	from      string
	width     float32
	input     ui.Handle
	composing bool // an input method composes in the field: Enter and Escape are its own
}

// The rename's measures: the field's room after its text, for the caret,
// and the ring round the tab, outside its edge (design.md 3.4a); the most
// runes of a name, as Rex takes for a window's label.
const (
	renameCaret = 2
	renameRing  = 2
	maxTabName  = 128
)

// renaming reports whether the tab t is being renamed.
func (p *termPanel) renaming(t *tab) bool { return p.ren != nil && p.ren.t == t }

// startRename turns the tab t into a field holding its title, all of it
// selected, with the keyboard; a rename of another tab in progress is
// kept first. The hints go, and come back only once the rename ends
// (hintsShown).
func (p *termPanel) startRename(t *tab) {
	if p.renaming(t) || !slices.Contains(p.tabs, t) {
		return
	}
	p.commitRename(false)
	p.menu = false
	p.hints.cancel()
	title := t.title()
	p.ren = &tabRename{t: t, text: title, from: title}
	p.ren.input.SelectAll() // as the field is first built
	p.invalidate()
}

// commitRename ends the rename in progress, if any, keeping the name in
// the field (applyName); refocus gives the keyboard back to the terminal
// showing, where the focus did not go elsewhere already.
func (p *termPanel) commitRename(refocus bool) {
	r := p.ren
	if r == nil {
		return
	}
	p.ren = nil
	p.applyName(r.t, normName(r.text))
	if refocus {
		p.refocus()
	}
	p.invalidate()
}

// cancelRename ends the rename in progress, the tab keeping its name, the
// keyboard back with the terminal showing.
func (p *termPanel) cancelRename() {
	if p.ren == nil {
		return
	}
	p.ren = nil
	p.refocus()
	p.invalidate()
}

// renameKey takes the field's Enter, which keeps the name, and Escape,
// which leaves it, as they come: not while an input method composes,
// whose keys they are.
func (p *termPanel) renameKey(key ui.TextKey) bool {
	r := p.ren
	if r == nil || r.composing || key.Mods != 0 {
		return false
	}
	switch key.Key {
	case ui.KeyEnter:
		r.text = key.Text() // what was typed before Enter, ahead of the bound value
		p.commitRename(true)
		return true
	case ui.KeyEscape:
		p.cancelRename()
		return true
	}
	return false
}

// normName is the name typed, as a tab takes it: without the spaces
// around it and the control characters in it (Rex refuses a label with
// them), and maxTabName runes at most.
func normName(s string) string {
	s = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > maxTabName {
		s = strings.TrimSpace(string(r[:maxTabName]))
	}
	return s
}

// autoTitle is what the tab bar calls the tab without a name of the
// user's: its pane focused's title.
func (t *tab) autoTitle() string { return t.focus.title() }

// applyName names the tab t name, "" or its automatic title for none: in
// the host's meta of its panes, or, for a tab of Rex's, as its window's
// label in Rex; of herdr's, as its tab's label there.
func (p *termPanel) applyName(t *tab, name string) {
	if t.focus == nil || !slices.Contains(p.tabs, t) {
		return
	}
	if name == t.autoTitle() {
		name = ""
	}
	if p.isRexTab(t) || p.isHerdrTab(t) {
		p.nameRex(t, name)
		return
	}
	if name == t.name {
		return
	}
	t.name = name
	if t.isSplit() {
		t.rev++ // the panes' latest tree carries the name (restoredTabs)
	}
	p.saveTabMeta(t)
}

// nameRex labels the window of the tab t of Rex's name, shown at once,
// which Rex then keeps; Gocast's own label, the automatic title, for ""
// (labelTab). Here wins over a label Rex.app gave meanwhile. A window
// Rex has not shown yet keeps its label. A tab of herdr's the same, its
// tab there in place of a window.
func (p *termPanel) nameRex(t *tab, name string) {
	win := t.rexWindow
	if win == "" {
		return
	}
	if name == "" {
		if t.rexTitle() == "" {
			return
		}
		t.rexLabel, t.rexLabelSet = "", ""
		p.labelTab(t)
		return
	}
	if name == t.rexTitle() {
		return
	}
	t.rexLabel = name // not Gocast's label: the user's (rexTitle)
	p.request(t.focus.host, "label", "label "+win, func(c termBackend) error {
		if b, ok := c.(windowNamer); ok {
			return b.setWindowName(win, name)
		}
		return nil
	})
}

// windowNamer is a backend that labels a window as the user names its
// tab: Rex's, herdr's.
type windowNamer interface {
	setWindowName(win, name string) error
}

// setWindowName labels the window name, the user's name of its tab: not
// kept as Gocast's label (labelWindow), so that Gocast never labels it
// over.
func (b *rexBackend) setWindowName(win, name string) error {
	ctx, cancel := rexCtx()
	defer cancel()
	return b.s.SetWindowLabel(ctx, win, name)
}

// renameField is the tab t being renamed (design.md 3.4a): the capsule in
// the selection gray, ringed in the focus color just outside its edge,
// with the field in place of its title, where its text starts as the
// title did, and no close button. It is no narrower than the tab was,
// and grows to the right with the text up to tabMaxW, where the field
// scrolls. Empty, the field shows the automatic title in gray.
func (p *termPanel) renameField(k tokens, t *tab) ui.Element {
	c := ui.Current()
	r := p.ren
	auto := t.autoTitle()
	if r.width == 0 {
		r.width = tabWidth(r.from)
	}
	shown := r.text
	if shown == "" {
		shown = auto
	}
	// TODO(mygo 1.0): c.MeasureText is gone: lay the text out with ui.ShapeText, or its spans with ui.ShapeRichText, and read its Width and Height
	tw, _ := c.MeasureText(0, ui.Span{Text: shown, Style: style.FontSize(13)})
	width := max(r.width, min(tw+2*tabPadL+renameCaret, tabMaxW))
	ring := style.Palette.Focus
	// TODO(mygo 1.0): .Width(width) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Width(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	// TODO(mygo 1.0): .Background(k.selection) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.Background(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
	box := ui.Row().Style(style.Height(tabH), style.Width(width), style.NoShrink(true), style.Padding(0, tabPadL, 0, tabPadL), style.Radius(tabH/2), style.Background(k.selection), style.Align(style.Center))
	box.DrawOver(func(pt *ui.Painter, b ui.Rect) {
		const d = renameRing
		pt.Border(ui.Rect{X: b.X - d, Y: b.Y - d, W: b.W + 2*d, H: b.H + 2*d}, ring, d, tabH/2+d)
	})
	left := false
	box.Children(func() {
		// TODO(mygo 1.0): ui.TextInputBase takes a signal in 1.0, not a pointer: keep r.text in a *ui.Signal and pass it
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .PlaceholderColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.PlaceholderColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): .CaretColor(p.accents[b2i(c.Theme().Dark)]) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.CaretColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		// TODO(mygo 1.0): Bind is gone: keep the element with .Ref(&el)
		field := ui.TextInputBase(&r.text).
			Placeholder(auto).
			OnTextKey(p.renameKey).Bind(&r.input).Style(style.FontSize(13), style.TextColor(k.text), style.PlaceholderColor(k.textOnGlass), style.CaretColor(p.accents[b2i(c.Theme().Dark)]), style.Grow(1), style.Shrink(1), style.MinWidth(0)).FocusRing(false).Label(locales.TermRenameField(r.from))

		r.composing = field.Composing()
		// TODO(mygo 1.0): FocusLeft() is gone: run the code in .OnFocusLeave(func() { … })
		left = field.FocusLeft()
	})
	if left && p.ren == r {
		// A click elsewhere (the terminal, another tab, outside the
		// window): the name is kept, the focus where it went.
		p.commitRename(false)
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
	return box
}

// tabMenu is the tab t's context menu (design.md 3.4a): Rename Tab, and
// Close Tab, acting on t, the tab showing staying. What it does waits
// for the tabs to be built (afterTabs).
func (p *termPanel) tabMenu(t *tab) func(m *ui.Menu) {
	return func(m *ui.Menu) {
		// TODO(mygo 1.0): this handler changes p.tabAct, which the view now reads once: keep it in a signal (ui.NewSignal) and give the elements showing it the signal or a function
		m.Item(locales.TermRenameTab()).OnClick(func() {
			p.tabAct = func() { p.startRename(t) }
		})
		m.Separator()
		m.Item(locales.TermHintCloseTab()).Shortcut(ui.Cmd, ui.KeyW).OnClick(func() {
			p.tabAct = func() { p.closeTab(t) }
		})
	}
}

// afterTabs runs what a tab's menu chose, once the tab bar's tabs are
// built: closing one while they are would change the tabs in its loop.
func (p *termPanel) afterTabs() {
	c := ui.Current()
	if f := p.tabAct; f != nil {
		p.tabAct = nil
		f()
		// TODO(mygo 1.0): c.Invalidate is gone: change a signal, and what reads it updates (from a goroutine, in c.Post)
		c.Invalidate()
	}
}

// invalidate asks for a frame; none for a panel drawn in a test, which
// has no window.
func (p *termPanel) invalidate() {
	if p.win != nil {
		p.win.Invalidate()
	}
}
