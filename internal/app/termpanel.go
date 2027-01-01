package app

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"log"
	"math"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gocast/internal/ghosttyconf"
	"gocast/internal/herdr"
	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/shortcut"
	"gocast/internal/sysact"
	"gocast/internal/termhost"
	"gocast/locales"
)

// The floating terminal's measures (design.md 3.2–3.6), in DIPs.
const (
	termMinWidth  = settings.MinTerminalPixels // as small as the panel gets, by any setting or drag
	termMinHeight = 300
	tabBarH       = 52
	tabH          = 32
	// The terminal's room in the panel: across, under it, and under it
	// while capsules float over its bottom (design.md 3.3).
	termPadX, termPadBottom, termPadCapsules = 20, 12, 60
	termInset                                = 12 // the capsules' inset
	termLineHeight                           = 1.25
	minFontSize                              = 11
	maxFontSize                              = 20
	// sizeSaveDelay is how long after the last step of a drag of the
	// panel's edges its size is saved: once the drag ended.
	sizeSaveDelay = 400 * time.Millisecond
	// keepPoll is how often the panel the user moved out of the work area
	// looks whether the drag ended, to come back in (keepInside).
	keepPoll = 50 * time.Millisecond
	// How long the panel moves and fades as it shows and hides, or only
	// fades, with Reduce Motion (design.md 1.5); how far, termplace.go.
	slideIn         = 180 * time.Millisecond
	slideOut        = 120 * time.Millisecond
	fadeIn, fadeOut = 120 * time.Millisecond, 100 * time.Millisecond
	animationFrame  = time.Second / 120
	// cmdWTwice is how soon after a ⌘W a second one hides the panel
	// rather than closing another tab (design.md 3.5).
	cmdWTwice = 500 * time.Millisecond
)

// session is a pane of a tab (termsplit.go), a tab's only one unless it
// is split: a terminal running a preset, or a plain one (no preset),
// which keeps running while the panel hides, and while Gocast quits, in
// the terminal host (termhost.go), until its program ends or the user
// closes the pane or its tab.
type session struct {
	tab *tab // the tab it is a pane of; nil before it has one

	presetID string         // "" for a plain terminal
	preset   presets.Preset // as when it last started
	term     *terminal.Terminal
	// host is where its terminal runs, its tab's backend for its whole
	// life (termBackend), the same for every pane of the tab; nil runs it
	// in Gocast. conn joins term to the host's terminal id; nil for a
	// terminal running in Gocast, as when no host could start.
	host     *termHost
	conn     *hostConn
	id       string
	restored bool   // the host's, from before Gocast started: joined as the panel first shows
	dir      string // the folder it started in
	gen      int    // a new view for each run, keyed by it
	key      int    // the pane's key, for its whole life
	focus    termFocus
	el       ui.Element // the pane in the panel (paneView)
	rect     ui.Rect    // the pane, as the last frame drew it
	grid     paneGrid   // the terminal's cells then

	pending   bool       // to start in the next frame, which sizes it
	waits     presetWait // for what its preset is to run with here, not run till then (termpreset.go)
	saidWait  presetWait // the last of them read out
	filling   bool       // the editor was opened from it (fillIn)
	without   bool       // run without the values of its variables, as the user said
	failure   string     // the terminal could not start
	fontSize  float32
	announced bool // the banner was read out
	done      bool // its command ended: a plain terminal now (design.md 3.6)

	// splitFrom is the pane it was split from, under it with splitDown:
	// where Rex places its block (newPlace).
	splitFrom *session
	splitDown bool
	// rexOff: its terminal in Rex could not start, or come back, Rex out
	// of reach; rexReq is what to start once it is back, for one that
	// never started (termrex.go).
	rexOff bool
	rexReq *termhost.CreateRequest
	// rexLostAt is when its stream last ended without its block, the
	// rexLosses-th time in a row, each soon after the one before: joined
	// again so often, it waits for Try Again (rexLost); without its pane
	// in herdr, the same (herdrLost).
	rexLostAt time.Time
	rexLosses int
	// herdrOff and herdrReq: as rexOff and rexReq, in herdr
	// (termherdrpanel.go); herdrTaken, off as another client took its
	// terminal (herdrTakenOver).
	herdrOff   bool
	herdrReq   *termhost.CreateRequest
	herdrTaken bool
}

func (s *session) plain() bool { return s.presetID == "" }

func (s *session) title() string {
	if s.plain() || s.done {
		return locales.TermTabDefault()
	}
	return presetTitle(s.preset)
}

// termPanel is the floating terminal: a borderless panel that drops from
// the top of the screen, or shows where Settings has it, over every app,
// with tabs.
type termPanel struct {
	model  // the view follows the fields below through it (changed)
	g      *gocast
	win    *mygo.Window
	tabs   []*tab
	active int // the tab showing, -1 for none
	keys   int

	shown  bool         // shown, or showing: hide is what the shortcut does next
	anim   atomic.Int64 // the generation of the slide in progress
	still  int64        // the generation of anim the panel is still at, where it showed
	reveal bool         // scroll the tab bar to the active tab
	menu   bool         // the new tab menu shows
	chosen int          // the row of the new tab menu chosen
	cmdW   time.Time    // the last ⌘W, which one within cmdWTwice makes twice; zero for none

	wa      mygo.Rectangle      // the work area the panel shows in
	scale   float64             // the scale of its display
	pos     string              // the position it shows at (settings.TerminalPositions)
	pointer mygo.Point          // the pointer, as it showed: where it shows at settings.PositionPointer
	pl      termPlace           // where it shows, and how it moves and resizes there
	bounds  mygo.Rectangle      // the panel's bounds as last placed or resized
	placing bool                // the panel's bounds are being set, not dragged
	moved   bool                // the user moved the panel this showing (design.md 3.4)
	keeping bool                // a check that the panel moved is in the work area waits for the button
	armed   bool                // a press on the tab bar's blank may move the panel (armMove)
	letGo   time.Time           // when that press let go; zero while it is down
	saveGen int                 // the size dragged to last, to save
	accents [2]style.Color      // the light and dark accents of the look's themes
	look    termLook            // what the panel and its terminals look like (termlook.go)
	lookFor string              // the look's name in Settings (settings.TerminalLooks)
	conf    *ghosttyconf.Result // the user's Ghostty config, as last read (readConf); nil before
	lookOf  *ghosttyconf.Result // the config the look was made with
	prefs   ui.Preferences      // the window's, as last followed (followLook), which applyLook takes
	sysDark bool                // the system's appearance, as last followed, which applyLook takes too
	themes  [2]*ui.Theme        // the window's themes in the system's light and dark appearance (followThemes)
	lookGen int                 // counts the looks, for the themes to follow
	themed  bool                // the appearance the terminals' themes are of (termLook.termThemes)
	hints   cmdHints            // the shortcut hints while Command is held (cmdhints.go)
	icons   *iconCache          // Rex's icon for the badge (rexBadgeIcon); nil till asked for
	// badgeFaded: the 「Rex」 or 「herdr」 badge faded away, or fading, in
	// the last frame, over text or near the pointer (termbadge.go).
	badgeFaded bool
	// nearBadge: the pointer is near the badge, over its pane's terminal,
	// or outside it (badgeHover).
	nearBadge [2]bool
	// ren is the tab being renamed, nil for none (termrename.go).
	ren *tabRename
	// tabScroll is where the tab bar is scrolled to.
	tabScroll *ui.ScrollState

	// Rex (termrex.go): out of reach since rexDownAt, which the tabs of
	// Rex's say after rexGrace; said so (rexSaid), and read out; the
	// pill that says it is back, till rexPill; Try Again in progress; the
	// blocks seen in the session's view; the blocks being made.
	rexDown      bool
	rexDownAt    time.Time
	rexSaid      bool
	rexAnnounced bool
	rexPill      time.Time
	rexTrying    bool
	rexSeen      map[string]bool
	rexPending   int
	// rexReady: the tabs Gocast had in Rex are back (restoreRex); till
	// then the session's windows make no tabs, its last view kept in
	// rexView.
	rexReady bool
	rexView  *rex.View
	// rexErr is the last failure to reach Rex, at rexErrAt, which the
	// panel says and Copy Diagnostics copies; Copied shows till
	// rexCopied, and is read out once (rexCopiedSay). rexAuto is when
	// the panel tries again by itself, rexTimer stops its timer.
	rexErr       *rex.ConnError
	rexErrAt     time.Time
	rexCopied    time.Time
	rexCopiedSay bool
	rexAuto      rexRetry
	rexTimer     func() bool

	// herdr (termherdrpanel.go), as Rex: out of reach since
	// herdrDownAt, which its tabs say after rexGrace; said so, and read
	// out; the pill that says it is back, till herdrPill; Try Again in
	// progress; the panes seen in its workspace's view; the panes being
	// made; the tabs Gocast had in herdr back (restoreHerdr), till which
	// its view makes no tabs, kept in herdrView; the last failure to
	// reach it, which the panel says; the connection followed last
	// (followHerdr), by count.
	herdrDown      bool
	herdrDownAt    time.Time
	herdrSaid      bool
	herdrAnnounced bool
	herdrPill      time.Time
	herdrTrying    bool
	herdrSeen      map[string]bool
	herdrPending   int
	herdrReady     bool
	herdrView      *herdrView
	herdrErr       error
	herdrGen       atomic.Uint64
}

func newTermPanel(g *gocast) *termPanel {
	p := &termPanel{g: g, active: -1}
	p.readConf()
	p.look = lookFor(g.settings.TermLook(), ui.Preferences{}, p.conf)
	p.lookOf = p.conf
	// The look's themes wait for the window's accent colors, which the
	// first frame follows (followLook): terminals joined before it take
	// them then.
	p.look.theme, p.look.darkTheme = nil, nil
	p.win = mygo.NewWindow(mygo.WindowOptions{
		Title:        locales.TrayTerminal(),
		Panel:        true, // over every app and full-screen ones, on every Space
		Hidden:       true,
		Frameless:    true,
		Transparent:  true,
		Vibrancy:     mygo.VibrancyGlass,
		CornerRadius: panelRadius,
		Width:        1200,
		Height:       600,
		MinWidth:     termMinWidth,
		MinHeight:    termMinHeight,
		Content:      ui.View(p.view),
	})
	// Hiding never ends the programs: Cmd-W closes a tab (closeKey, from
	// the application menu, which has the key before the panel), and going
	// elsewhere hides the panel, as Ghostty's quick terminal does, unless
	// the user keeps it on screen (Settings).
	p.win.OnClose(func(e *mygo.CloseEvent) {
		if !g.quitting {
			e.PreventDefault()
			p.hide()
		}
	})
	p.win.OnResize(p.resized)
	p.win.OnMove(p.userMove)
	p.win.OnBlur(func() {
		p.hints.cancel()
		if !g.settings.KeepTerminalOnBlur {
			p.hide()
		}
	})
	// The host's terminals go on as Gocast quits (copy.md 13); those
	// running in Gocast end with it.
	mygo.App.OnWillQuit(func(*mygo.QuitEvent) {
		for _, s := range p.sessions() {
			if s.term != nil && s.conn == nil {
				s.term.Close()
			}
		}
	})
	return p
}

// currentTab is the tab showing, nil for none.
func (p *termPanel) currentTab() *tab {
	if p.active < 0 || p.active >= len(p.tabs) {
		return nil
	}
	return p.tabs[p.active]
}

// current is the pane focused in the tab showing, which the keyboard
// goes to: the tab's terminal, unless it is split. nil for no tab.
func (p *termPanel) current() *session {
	if t := p.currentTab(); t != nil {
		return t.focus
	}
	return nil
}

// sessions are the panes of every tab.
func (p *termPanel) sessions() []*session {
	var out []*session
	for _, t := range p.tabs {
		out = append(out, t.panes()...)
	}
	return out
}

// tabIndex is the index of the tab of the pane s, -1 for none (closed).
func (p *termPanel) tabIndex(s *session) int {
	if s.tab == nil || s.tab.leaf(s) == nil {
		return -1
	}
	return slices.Index(p.tabs, s.tab)
}

// termFocus gives the keyboard to an element made again as what it shows
// changes, as a pane's terminal, which takes the keyboard as it is made
// where it should have it (AutoFocus): Focus before that does nothing.
type termFocus struct{ el ui.Element }

// Focus gives the element the keyboard.
func (f *termFocus) Focus() { f.el.Focus() }

// paneGrid is a terminal's cells: how many across and down, and their
// size in pixels (hostConn.grid).
type paneGrid struct{ cols, rows, cellW, cellH int }

// update runs fn on the main thread, from any goroutine, and has the view
// follow what it changed.
func (p *termPanel) update(fn func()) {
	p.win.Update(func() {
		fn()
		p.changed()
	})
}

// wakeAt has the view follow the state again at the time when gives, once
// it comes, where what it shows changes by itself; zero for none.
func (p *termPanel) wakeAt(when func() time.Time) {
	c := ui.Current()
	cancel := func() {}
	ui.WatchFunc(p.of(when), func(at, _ time.Time) {
		cancel()
		cancel = func() {}
		if left := at.Sub(c.Now()); !at.IsZero() && left > 0 {
			cancel = c.After(left, p.changed)
		}
	}, nil)
	ui.OnCleanup(func() { cancel() })
}

// What the room under the tab bar shows (termPanel.areaOf).
type termArea int

const (
	areaNone   termArea = iota // no tab
	areaPanes                  // the tab's terminals
	areaRex                    // that Rex can't be reached
	areaHerdr                  // that herdr can't be reached
	areaPreset                 // what its preset waits for
)

// areaOf is what shows under the tab bar at now: Rex, or herdr, out of
// reach, its tab says so in place of its terminals (design.md 4.4).
func (p *termPanel) areaOf(now time.Time) termArea {
	switch t := p.currentTab(); {
	case t != nil && t.focus != nil && t.focus.waits != waitNone:
		return areaPreset
	case p.herdrCovers(t, now):
		return areaHerdr
	case p.rexCovers(t, now):
		return areaRex
	case t != nil:
		return areaPanes
	}
	return areaNone
}

func (p *termPanel) view() {
	c := ui.Current()
	p.followLook()
	c.Root().Style(style.Background(style.Transparent))
	hidden, size, vibrancy := c.WindowHidden(), c.Size(), c.Vibrancy()
	k := p.of(func() tokens { return p.look.tokens(p.sysDark, c.Preferences().HighContrast) })
	area := ui.NewMemo(p.of(func() termArea { return p.areaOf(c.Now()) }))
	covered := func() bool { a := area.Get(); return a == areaRex || a == areaHerdr || a == areaPreset }
	p.shortcuts()
	hints := p.followHints()
	p.followReach(area.Get)
	// One surface, the look's (the tinted glass, or Ghostty's dark gray),
	// under the tab bar and the terminal, with no line between them,
	// outlined as the search panel (design.md 3.2, 3.3, 3.3b). It sees
	// each key and click, which end the hints.
	root := ui.Column().Style(style.Width(style.Fill), style.Height(style.Fill),
		style.Background(func() style.Color { return p.look.fill(vibrancy.Get(), k()) }),
		style.Radius(panelRadius), style.BorderWidth(panelBorderWidth), style.BorderColor(func() style.Color { return k().panelBorder })).
		ObserveInput(func(ev ui.InputEvent) {
			was := p.hints
			if p.hints.input(ev); p.hints != was {
				p.changed()
			}
		})
	root.Children(func() {
		// What a color of the look's changes is made again, the terminals
		// going on as they are.
		ui.DynamicOn(k, func(k tokens) { p.tabBar(k, hints) })
		ui.DynamicOn(area.Get, func(a termArea) {
			switch a {
			case areaPanes:
				p.paneArea(k)
			case areaRex, areaHerdr, areaPreset:
				// What says so is centered in the whole room under the tab
				// bar: no capsules show, and the terminal's padding is
				// not its own.
				ui.Column().Style(style.Grow(1), style.Dynamic(func() style.Attr {
					p.tracked()
					return style.Padding(0, p.look.padRight, 0, p.look.padLeft)
				})).Children(func() {
					ui.DynamicOn(k, func(k tokens) {
						switch a {
						case areaHerdr:
							p.herdrEmpty(k)
						case areaPreset:
							p.presetEmpty(k)
						default:
							p.rexEmpty(k)
						}
					})
				})
			default:
				ui.Column().Style(style.Grow(1))
			}
		})
		// The 「Rex」 badge of a tab of Rex's, or 「herdr」 of herdr's,
		// where the hint card would be (design.md 4.4); a capsule leaves
		// it its room, as the card.
		badge := ui.NewMemo(p.of(func() badgeLook { return p.badgeOf(p.currentTab(), hints(), covered()) }))
		card := p.of(func() hintSize { return p.hintCardSize(size.Get().Height) })
		corner := func() float32 {
			if hints() {
				return card().w
			}
			return badge.Get().width()
		}
		// The capsules, in the room the badge or the card leaves.
		room := func() float32 {
			w := size.Get().Width - 2*termInset
			if card := corner(); card > 0 {
				w -= card + termInset
			}
			return max(w, 160)
		}
		note := p.of(func() notice {
			if covered() {
				return notice{}
			}
			n, _ := p.noticeNow(k(), c.Now())
			return n
		})
		ui.Show(func() bool { return note().text != "" }, func() {
			ui.DynamicOn(k, func(k tokens) { noticeCapsule(k, termInset, termInset, room, note) })
		})
		// A pane's is read out, once.
		ui.WatchFunc(p.of(func() string {
			if n, ofPane := p.noticeNow(k(), c.Now()); ofPane && !hidden.Get() && !covered() {
				return n.text
			}
			return ""
		}), func(text, _ string) {
			if s := p.current(); text != "" && s != nil && !s.announced {
				s.announced = true
				c.Announce(text)
			}
		}, nil)
		ui.DynamicOn(badge.Get, func(b badgeLook) {
			if b.text == "" {
				p.badgeFaded = false
				return
			}
			ui.DynamicOn(k, func(k tokens) { p.badge(k, b) })
		})
		ui.Show(hints, func() {
			ui.DynamicOn(k, func(k tokens) { p.hintCard(k, card) })
		})
		ui.Show(p.of(func() bool { return p.menu }), func() {
			ui.DynamicOn(k, p.newTabMenu)
		})
	})
}

// followReach follows Rex and herdr as the view shows them: what changes
// by itself as time passes, the grace over, a pill gone, is looked at
// again then; a tab that no longer says its backend is out of reach
// (area) says it out loud again the next time.
func (p *termPanel) followReach(area func() termArea) {
	p.wakeAt(p.rexWake)
	p.wakeAt(p.rexPillEnd)
	p.wakeAt(p.herdrWake)
	p.wakeAt(p.herdrPillEnd)
	ui.Watch(area, func(a, _ termArea) {
		if a != areaRex && a != areaHerdr {
			p.rexAnnounced, p.herdrAnnounced = false, false
		}
	})
}

// paneRoom lays the panes of the tab showing out in the terminal area
// (ui.Placer), by the tab's tree (paneRects), with each split's divider
// between its halves: each pane keeps its element, and its terminal its
// view, as the tab splits, a pane closes or a divider moves.
type paneRoom struct{ p *termPanel }

func (r paneRoom) ContentSize() (w, h float32) { return 0, 0 }

func (r paneRoom) Place(w, h float32) {
	t := r.p.currentTab()
	if t == nil {
		return
	}
	all := ui.Rect{W: w, H: h}
	for s, at := range paneRects(t.root, all, nil) {
		s.el.Place(at.X, at.Y, at.W, at.H)
	}
	for _, d := range paneDividers(t.root, all, nil) {
		d.n.total = d.total
		d.n.el.Place(d.r.X, d.r.Y, d.r.W, d.r.H)
	}
}

// paneArea shows the terminals of the tab showing: a pane, or a split's
// two halves side by side or one over the other, by its ratio, with a
// divider in the divider color between them, splitGap from each
// (design.md 3.5b).
func (p *termPanel) paneArea(k func() tokens) {
	pad := func() (top, right, bottom, left float32) {
		bottom = p.look.padBottom
		if s := p.current(); s != nil && p.hasCapsules(s) {
			bottom = p.look.padCapsules // the last line and the cursor above the capsules
		}
		return p.look.padTop, p.look.padRight, bottom, p.look.padLeft
	}
	area := ui.Column().Style(style.Grow(1), style.Dynamic(func() style.Attr {
		p.tracked()
		return style.Padding(pad())
	}))
	var room ui.Element
	area.Children(func() {
		// Under the terminals, where the pointer near the badge is off them.
		p.badgeHover(1, nil, func() (right, bottom float32) { return termInset - badgeNear, termInset - badgeNear })
		room = ui.Box().Style(style.Grow(1), style.MinWidth(0), style.MinHeight(0)).Placer(paneRoom{p}).Children(func() {
			ui.For(p.of(func() []*session {
				if t := p.currentTab(); t != nil {
					return t.panes()
				}
				return nil
			}), func(s *session) int { return s.key }, func(s *session) {
				p.paneView(s, func() (right, bottom float32) {
					_, r, b, _ := pad()
					return termInset - badgeNear - r, termInset - badgeNear - b
				})
			})
			ui.For(p.of(func() []*pane {
				if t := p.currentTab(); t != nil {
					return t.splits()
				}
				return nil
			}), func(n *pane) *pane { return n }, func(n *pane) { p.divider(n, k) })
		})
	})
	area.DrawOver(func(pt *ui.Painter, r ui.Rect) {
		t := p.currentTab()
		if t == nil || !t.isSplit() {
			return
		}
		// Over each pane not focused, its whole cell, full bleed: the
		// padding round the panes and its side of the gaps up to the
		// dividers' lines, round where it meets the window's bottom
		// corners (design.md 3.5b).
		_, overlay := p.look.splitColors(pt.Theme().Dark, k())
		top, right, bottom, left := pad()
		inner := ui.Rect{X: r.X + left, Y: r.Y + top, W: max(r.W-left-right, 0), H: max(r.H-top-bottom, 0)}
		for s, cell := range paneCells(t.root, r, inner, [4]bool{false, false, true, true}) {
			if s != t.focus {
				pt.FillRadii(cell.r, cell.radii(panelRadius), overlay)
			}
		}
	})
	// The tree, a ratio, the pane with the keyboard or the look changed.
	ui.WatchFunc(func() tokens { p.tracked(); return k() }, func(tokens, tokens) {
		room.Relayout()
		area.Repaint()
	}, nil)
	// Where the panes are, and their terminals' cells, as the frame has
	// them, which the badge looks under it by (badgeCovers).
	ui.AfterFrame(func() {
		t := p.currentTab()
		if t == nil {
			return
		}
		moved := false
		for _, s := range t.panes() {
			var g paneGrid
			if s.conn != nil {
				g.cols, g.rows, g.cellW, g.cellH = s.conn.grid()
			}
			if r := s.el.Bounds(); r != s.rect || g != s.grid {
				s.rect, s.grid = r, g
				moved = true
			}
		}
		if moved {
			p.changed()
		}
	})
}

// divider is the line between the halves of the split n, n.total long
// along it, splitLine thick, which the pointer grabs from splitGrab either
// side of it, the resize arrows showing, and drags as far as leaves each
// pane its least room (pane.fit); a double click shares the room half and
// half again. The line keeps its color, held or not. While it moves, the
// tab's terminals keep their size in the host (hostConn.hold), which hears
// the last as it lets go, with the tree.
func (p *termPanel) divider(n *pane, k func() tokens) {
	down := n.dir == splitDown
	cursor := style.CursorResizeEW
	if down {
		cursor = style.CursorResizeNS
	}
	t := p.currentTab()
	along := func(ev ui.PointerEvent) float32 {
		if down {
			return ev.Window.Y
		}
		return ev.Window.X
	}
	var from float32
	h := ui.Box().Style(style.Cursor(cursor)).AccessHidden(true)
	n.el = h
	h.Draw(func(pt *ui.Painter, r ui.Rect) {
		line := ui.Rect{X: r.X + splitGrab, Y: r.Y, W: splitLine, H: r.H}
		if down {
			line = ui.Rect{X: r.X, Y: r.Y + splitGrab, W: r.W, H: splitLine}
		}
		color, _ := p.look.splitColors(pt.Theme().Dark, k())
		pt.Fill(line, color, 0)
	})
	ui.WatchFunc(func() tokens { p.tracked(); return k() }, func(tokens, tokens) { h.Repaint() }, nil)
	h.OnPointer(func(ev ui.PointerEvent) {
		if ev.Button != 0 {
			return
		}
		switch ev.Kind {
		case ui.PointerPress:
			if ev.Clicks == 2 {
				p.endDrag(t, n)
				if r := n.fit(0.5, n.total); r != n.share() {
					n.ratio = r
					p.ratioChanged(t)
				}
				return
			}
			from = along(ev)
			n.dragging, n.dragFrom, n.dragBy = true, n.shown(n.total), 0
			p.holdSizes(t, true)
		case ui.PointerMove:
			if !n.dragging {
				return
			}
			if d := along(ev) - from; d != n.dragBy {
				// Past a pane's least room the divider stops, the pointer
				// going on: it moves again once the pointer comes back to it.
				if room := n.total - splitRoom; room > 0 {
					n.dragBy = d
					n.ratio = n.fit(n.dragFrom+n.dragBy/room, n.total)
					p.changed()
				}
			}
		case ui.PointerCancel:
			if n.dragging {
				n.ratio = n.dragFrom
				p.endDrag(t, n)
				p.changed()
			}
		case ui.PointerRelease:
			if n.dragging {
				moved := n.ratio != n.dragFrom
				p.endDrag(t, n)
				if moved {
					p.ratioChanged(t)
				}
			}
		}
	})
}

// endDrag ends the drag of the divider of n, if one is in progress: the
// tab's terminals take their sizes in the host.
func (p *termPanel) endDrag(t *tab, n *pane) {
	if n.dragging {
		n.dragging = false
		p.holdSizes(t, false)
	}
}

// holdSizes keeps the sizes of the tab's terminals from the host while on
// (hostConn.hold), telling it each one's last once off.
func (p *termPanel) holdSizes(t *tab, on bool) {
	for _, s := range t.panes() {
		if s.conn != nil {
			s.conn.hold(on)
		}
	}
}

// ratioChanged keeps the tab's tree, a divider moved, in the host.
func (p *termPanel) ratioChanged(t *tab) {
	t.rev++
	p.saveTabMeta(t)
	p.changed()
}

// paneView shows a pane's terminal; one not focused, in a tab split, its
// cursor hollow (the terminal's, without the keyboard), under the overlay
// the terminal area draws over its cell (paneArea). A press in it focuses
// it. badge is how far from its terminal's right and bottom the badge's
// surroundings are, where it is the pane under it (badgeHover).
func (p *termPanel) paneView(s *session, badge func() (right, bottom float32)) {
	c := ui.Current()
	hidden := c.WindowHidden()
	// Started as it first shows, so that the program starts at the size of
	// the view, not at 80×24 (which agents' interfaces, as pi's, keep
	// drawing at until they redraw).
	ui.WatchFunc(p.of(func() bool { return s.pending && !hidden.Get() }), func(start, _ bool) {
		if start && s.pending {
			s.pending = false
			startPane(p, s)
			if s.term == nil && p.current() == s {
				c.Blur() // it could not start: what is typed is not the pane's it was split from
			}
			p.changed()
		}
	}, nil)
	s.el = ui.Column().ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && s.tab != nil && s.tab.focus != s {
			p.focusPane(s)
		}
	})
	type run struct {
		gen  int
		term *terminal.Terminal
	}
	s.el.Children(func() {
		// A new view for each run; none where it could not start: the
		// capsule says why.
		dyn(&p.model, func() run { return run{s.gen, s.term} }, func(r run) {
			if r.term == nil {
				return
			}
			v := terminal.View(r.term).Style(style.Grow(1))
			s.focus.el = v
			if s.tab != nil && s.tab.focus == s {
				v.AutoFocus()
			}
			v.Children(func() { p.badgeHover(0, s, badge) })
		})
	})
}

// followLook gives the panel the look Settings names, for the user's
// accent color, which colors the terminals' cursor and selection in
// Gocast's, and the user's Ghostty config as last read (readConf), as
// either changes; and every tab's terminal its colors, and its font and
// least contrast where the look changed them, its content and scrolling
// kept (design.md 3.3b); the tabs at the font size new tabs had, the one
// they have now. The cursor's shape changes with new tabs. The window's
// themes follow it (followThemes).
func (p *termPanel) followLook() {
	c := ui.Current()
	type system struct {
		prefs ui.Preferences
		dark  bool
	}
	now := func() system { return system{c.Preferences(), p.systemDark(c)} }
	follow := func(sys system) bool {
		p.prefs = sys.prefs
		turned := p.sysDark != sys.dark
		p.sysDark = sys.dark
		return p.relook(p.prefs) || turned
	}
	ui.Watch(now, func(sys, _ system) { // at once: the first frame shows it
		if follow(sys) {
			p.changed()
		}
	})
	p.followThemes()
}

// systemDark reports whether the system's appearance is dark, which the
// window's theme follows, whatever appearance the look gives the panel in
// it (followThemes).
func (p *termPanel) systemDark(c *ui.Context) bool {
	if t := c.Theme(); p.themes[0] == nil || t != p.themes[0] && t != p.themes[1] {
		return t.Dark
	} else {
		return t == p.themes[1]
	}
}

// followThemes gives the window the look's themes in the system's light
// and dark appearance (termLook.panelTheme), again as the look or the
// system's preferences change.
func (p *termPanel) followThemes() {
	c := ui.Current()
	type of struct {
		look  int
		prefs ui.Preferences
	}
	ui.Watch(func() of {
		p.tracked()
		return of{p.lookGen, c.Preferences()}
	}, func(o, _ of) {
		p.themes = [2]*ui.Theme{p.look.panelTheme(false, o.prefs), p.look.panelTheme(true, o.prefs)}
		c.SetThemes(p.themes[0], p.themes[1])
	})
}

// applyLook is followLook's work, for the preferences prefs: also run,
// with the last followed, where the look or the config may have changed
// (lookChanged, show), so that the panel is placed with the look Settings
// names.
func (p *termPanel) applyLook(prefs ui.Preferences) {
	if p.relook(prefs) {
		p.changed()
	}
}

// relook is applyLook, telling whether the look changed, for the view to
// follow (changed).
func (p *termPanel) relook(prefs ui.Preferences) bool {
	p.look.ground = b2i(p.sysDark)
	accents := [2]style.Color{ui.LightTheme().WithPreferences(prefs).Accent, ui.DarkTheme().WithPreferences(prefs).Accent}
	name := p.g.settings.TermLook()
	if p.look.theme != nil && accents == p.accents && name == p.lookFor && p.conf == p.lookOf {
		if p.themed != p.sysDark && p.look.ownThemes() {
			// The system's appearance changed: the terminals take its
			// theme.
			p.themed = p.sysDark
			theme, dark := p.look.termThemes(p.sysDark)
			for _, s := range p.sessions() {
				if s.term != nil {
					s.term.SetTheme(theme, dark)
				}
			}
		}
		return false
	}
	was, base := p.look, p.fontSize()
	p.accents, p.lookFor, p.lookOf = accents, name, p.conf
	p.look = lookFor(name, prefs, p.conf)
	p.look.ground = b2i(p.sysDark)
	p.lookGen++
	p.themed = p.sysDark
	theme, dark := p.look.termThemes(p.sysDark)
	size := p.fontSize()
	for _, s := range p.sessions() {
		resized := s.fontSize == base && size != base
		if resized {
			s.fontSize = size
		}
		if s.term == nil {
			continue
		}
		s.term.SetTheme(theme, dark)
		if resized || !p.look.sameFont(&was) {
			s.term.SetFont(p.look.font(s.fontSize))
		}
		if p.look.contrast != was.contrast {
			s.term.SetMinimumContrast(p.look.contrast)
		}
		if resized {
			p.saveMeta(s)
		}
	}
	return true
}

// readConf reads the user's Ghostty config again where the Ghostty look
// is Settings' and a file it was read from changed, or it was never read
// (design.md 3.3b): as the panel shows, and as Settings shows or chooses
// the look. The next applyLook makes the look with it.
func (p *termPanel) readConf() {
	if p.g.settings.TermLook() != settings.LookGhostty {
		return
	}
	if p.conf == nil || p.conf.Changed() {
		p.conf = ghosttyconf.Load(sysGhosttyEnv())
	}
}

// confHint is the note under the Ghostty look in Settings (copy.md 20):
// Ghostty's out of the box, or that the user's Ghostty config gives the
// font, colors and cursor, where it sets any; either saying some were not
// recognized, where a setting of the appearance could not be used.
func (p *termPanel) confHint() string {
	applied, partly := false, false
	if r := p.conf; r != nil {
		for _, c := range []*ghosttyconf.Config{r.Light, r.Dark} {
			applied = applied || c.Applied()
			partly = partly || lookUnrecognized(c)
		}
	}
	switch {
	case applied && partly:
		return locales.GeneralTermLookConfigPartlyHint()
	case applied:
		return locales.GeneralTermLookConfigHint()
	case partly:
		return locales.GeneralTermLookGhosttyPartlyHint()
	}
	return locales.GeneralTermLookGhosttyHint()
}

// lookChanged shows the look Settings now names, at once (followLook),
// with the user's Ghostty config as it is now.
func (p *termPanel) lookChanged() {
	p.readConf()
	p.applyLook(p.prefs)
	p.changed()
}

// fontSize is the font size of a new tab: Settings', once the user chose
// one there (any, 13 too: settings.Settings.FontSize), else the look's,
// the Ghostty config's font-size in Ghostty's, else Settings' default.
func (p *termPanel) fontSize() float32 {
	if p.g.settings.FontSize == 0 && p.look.fontSize > 0 {
		return p.look.fontSize
	}
	return float32(p.g.settings.Font())
}

// panelKeybinds leave the font size's keys to the panel (shortcuts): the
// terminal, having the keyboard, takes the keys it binds before the
// window's shortcuts.
var panelKeybinds = []terminal.Keybind{
	{Mods: ui.Cmd, Key: ui.KeyEqual, Action: terminal.ActionNone},
	{Mods: ui.Cmd | ui.Shift, Key: ui.KeyEqual, Action: terminal.ActionNone},
	{Mods: ui.Cmd, Key: ui.KeyMinus, Action: terminal.ActionNone},
	{Mods: ui.Cmd, Key: ui.Key0, Action: terminal.ActionNone},
}

// shortcuts are the panel's Command keys, which never reach the program:
// Cmd-T, Cmd-W, Cmd-Shift-[ and ], Cmd-1…9, the splits' (Cmd-D,
// Cmd-Shift-D, Cmd-[ and ], Cmd-Option and the arrows), the font size,
// and Cmd-, (Settings); the new tab menu's keys while it shows are its own
// (newTabMenu).
//
// They are the window's shortcuts, which MyGo offers the keys the focused
// terminal leaves: a Command key it has no keybind for (only Cmd-C, V, A,
// K and the scrolling keys have one: panelKeybinds leaves the font size's
// out), which it never sends the program. The application menu has its
// keys before either.
func (p *termPanel) shortcuts() {
	ui.Shortcut(ui.Cmd, ui.KeyT, func() { p.newTab(p.g.defaultPreset()) })
	// Settings, on the floating terminal's page, the panel hiding, as
	// the search panel's Cmd-, hides it: it floats over every window.
	ui.Shortcut(ui.Cmd, ui.KeyComma, func() {
		p.hide()
		p.g.openSettings(pagePresets)
	})
	// The application menu's Close takes Cmd-W first (closeKey); the
	// panel sees it only where the menu does not.
	c := ui.Current()
	ui.Shortcut(ui.Cmd, ui.KeyW, func() { p.closeKey(c.Now()) })
	ui.Shortcut(ui.Cmd, ui.KeyD, func() { p.split(splitRight) })
	ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyD, func() { p.split(splitDown) })
	ui.Show(p.of(func() bool { t := p.currentTab(); return t != nil && t.isSplit() }), func() {
		to := func(mods ui.Modifiers, key ui.Key, pane func(t *tab) *session) {
			ui.Shortcut(mods, key, func() {
				if t := p.currentTab(); t != nil && t.isSplit() {
					p.focusPane(pane(t))
				}
			})
		}
		to(ui.Cmd, ui.KeyBracketRight, func(t *tab) *session { return t.cycle(t.focus, false) })
		to(ui.Cmd, ui.KeyBracketLeft, func(t *tab) *session { return t.cycle(t.focus, true) })
		for key, d := range map[ui.Key]moveDir{ui.KeyLeft: moveLeft, ui.KeyRight: moveRight, ui.KeyUp: moveUp, ui.KeyDown: moveDown} {
			to(ui.Cmd|ui.Alt, key, func(t *tab) *session { return t.neighbor(t.focus, d) })
		}
	})
	digits := []ui.Key{ui.Key1, ui.Key2, ui.Key3, ui.Key4, ui.Key5, ui.Key6, ui.Key7, ui.Key8, ui.Key9}
	for i, key := range digits {
		ui.Shortcut(ui.Cmd, key, func() {
			if i < len(p.tabs) {
				p.activate(i)
			}
		})
	}
	ui.Show(p.of(func() bool { return len(p.tabs) > 0 }), func() {
		by := func(key ui.Key, d int) {
			ui.Shortcut(ui.Cmd|ui.Shift, key, func() {
				if n := len(p.tabs); n > 0 {
					p.activate((p.active + d + n) % n)
				}
			})
		}
		by(ui.KeyBracketRight, 1)
		by(ui.KeyBracketLeft, -1)
	})
	ui.Show(p.of(func() bool { return p.current() != nil }), func() {
		larger := func(size float32) float32 { return min(size+1, maxFontSize) }
		ui.Shortcut(ui.Cmd, ui.KeyEqual, func() { p.resizeFont(larger) })
		ui.Shortcut(ui.Cmd|ui.Shift, ui.KeyEqual, func() { p.resizeFont(larger) })
		ui.Shortcut(ui.Cmd, ui.KeyMinus, func() { p.resizeFont(func(size float32) float32 { return max(size-1, minFontSize) }) })
		ui.Shortcut(ui.Cmd, ui.Key0, func() { p.resizeFont(func(float32) float32 { return p.fontSize() }) })
	})
}

// resizeFont gives the terminal of the pane with the keyboard the font
// size to of its own: this tab's, not written to the settings.
func (p *termPanel) resizeFont(to func(size float32) float32) {
	s := p.current()
	if s == nil {
		return
	}
	size := to(s.fontSize)
	if size == s.fontSize {
		return
	}
	s.fontSize = size
	if s.term != nil {
		s.term.SetFont(p.look.font(size))
	}
	p.saveMeta(s)
	p.changed()
}

// tabBar shows Gocast's mark, the tabs, and the new tab and hide buttons,
// on the glass, as the search bar (design.md 3.4); the tabs' numbers with
// the hints.
func (p *termPanel) tabBar(k tokens, hints func() bool) {
	// The tabs' row is padded renameRing, for the ring of a tab being
	// renamed to show, its gap to Gocast's mark less by as much.
	bar := ui.Row().Style(style.Height(tabBarH), style.NoShrink(true), style.Padding(0, 12, 0, 20), style.Gap(12-renameRing), style.Align(style.Center))
	var scroll, buttons ui.Element
	if p.tabScroll == nil {
		p.tabScroll = ui.NewScrollState()
	}
	// A press on its blank arms the move that follows (movedTo), and
	// leaves the keyboard with the terminal.
	c := ui.Current()
	bar.ObserveInput(func(ev ui.InputEvent) {
		if ev.Kind == ui.InputPointerDown && ev.Button == 0 && p.blankAt(ev.X, ev.Y, bar, scroll, buttons) {
			p.armMove()
			p.refocus()
			if p.sliding() {
				c.Post(p.refocus) // the press, which moves nothing yet, takes the focus from it
			}
		}
	})
	bar.Children(func() {
		// Its blank, and Gocast's mark, move the panel, as a title bar,
		// once it is still where it showed: not as it moves in. A double
		// click there does nothing, not zooming it (design.md 3.4). It is
		// under the tabs and buttons, which take their presses.
		ui.Show(p.of(func() bool { return !p.sliding() }), func() {
			ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).
				AccessHidden(true).DragWindow().OnWindowDoubleClick(func() {})
		})
		gocastMark(k)
		scroll = ui.ScrollView().Style(style.Direction(style.Horizontal), style.Overflow(style.ScrollX), style.Grow(1), style.Shrink(1)).TrackScroll(p.tabScroll)
		scroll.Children(func() {
			ui.Row().Style(style.Gap(4), style.Padding(renameRing), style.Align(style.Center)).Children(func() {
				ui.For(p.of(func() []*tab { return slices.Clone(p.tabs) }), func(t *tab) int { return t.key }, func(t *tab) { p.tab(k, t, hints) })
			})
		})
		buttons = ui.Row().Style(style.Gap(4), style.NoShrink(true), style.Align(style.Center)).Children(func() {
			menu := p.of(func() bool { return p.menu })
			roundButton(k, "plus", locales.TermNewTab(), menu).HasPopup(ui.PopupMenu).Expanded(menu).
				OnClick(p.toggleMenu)
			hide := p.of(func() string { return locales.TermHide(shortcut.Glyphs(p.g.terminalKey)) })
			roundButton(k, "chevron.up", ui.Untrack(hide), false).Label(hide).Tooltip(hide).OnClick(p.hide)
		})
	})
	// The tab showing scrolls into view once it is made.
	ui.WatchFunc(p.of(func() bool { return p.reveal }), func(bool, bool) { p.revealTab() }, nil)
	ui.AfterFrame(p.revealTab)
}

// revealTab scrolls the tab bar to the tab showing, once after it came to
// show; not to one being renamed, till that ends.
func (p *termPanel) revealTab() {
	if t := p.currentTab(); p.reveal && t != nil && t.el.Valid() && !p.renaming(t) {
		p.reveal = false
		t.el.ScrollIntoView(ui.ScrollIntoViewOptions{})
	}
}

// tabLook is what a tab of the tab bar shows: its place, whether it is the
// tab showing, its title, its tooltip and what assistive technology calls
// it.
type tabLook struct {
	i                 int
	on                bool
	title, tip, label string
}

// tab is a tab of the tab bar: the field that renames it, or its capsule.
func (p *termPanel) tab(k tokens, t *tab, hints func() bool) {
	dyn(&p.model, func() *tabRename {
		if p.renaming(t) {
			return p.ren
		}
		return nil
	}, func(r *tabRename) {
		if r != nil {
			t.el = p.renameField(k, r)
		} else {
			t.el = p.tabCapsule(k, t, hints)
		}
	})
}

// tabCapsule is a tab of the tab bar, a capsule as a search result: its
// title, its pane focused's, and its close button, on the tab showing
// and the one under the pointer. With the hints, the first nine show
// their number in its place, and none its close button; the tab keeps its
// width (design.md 3.5a), which its title sets, and the title is cut
// where the number's key, wider than the button, needs the room.
func (p *termPanel) tabCapsule(k tokens, t *tab, hints func() bool) ui.Element {
	c := ui.Current()
	var last tabLook
	look := ui.NewMemo(p.of(func() tabLook {
		i := slices.Index(p.tabs, t)
		s := t.focus
		if i < 0 || s == nil { // closed: it goes as it was
			return last
		}
		// A plain tab's tooltip is its title, the name it was given if
		// any (design.md 3.4a); a preset's, where it runs.
		title := t.title()
		tip := title
		if !s.plain() {
			tip = p.g.presetSubtitle(s.preset)
		}
		if i < 9 {
			tip += "  ⌘" + strconv.Itoa(i+1)
		}
		last = tabLook{i: i, on: i == p.active, title: title, tip: tip, label: p.tabLabel(t, title)}
		return last
	}))
	on := func() bool { return look.Get().on }
	fg := func() style.Color {
		if on() {
			return k.text
		}
		return k.textOnGlass
	}
	hovered := ui.NewSignal(false)
	tab := ui.Row().Style(style.Height(tabH), style.Width(func() float32 { return tabWidth(look.Get().title) }), style.NoShrink(true),
		style.Padding(0, tabPadR, 0, tabPadL), style.Radius(tabH/2), style.When(on, style.Background(k.selection)),
		style.Gap(tabGap), style.Align(style.Center)).
		Tooltip(func() string { return look.Get().tip }).Label(func() string { return look.Get().label })
	tab.OnHover(hovered.Set)
	// A double click renames it, the first click showing it; its context
	// menu leaves the tab showing as it is (design.md 3.4a). The field
	// takes the keyboard after the press, which would take it back.
	tab.OnPointer(func(ev ui.PointerEvent) {
		if ev.Kind == ui.PointerPress && ev.Button == 0 && ev.Clicks == 2 {
			c.Post(func() { p.startRename(t) })
		}
	})
	tab.ContextMenu(p.tabMenu(t))
	tab.OnClick(func() {
		if i := slices.Index(p.tabs, t); i >= 0 && !p.renaming(t) {
			p.activate(i)
		}
	}).Children(func() {
		ui.Text(func() string { return look.Get().title }).Style(style.FontSize(13), style.TextColor(fg), style.SingleLine(true), style.Grow(1), style.Shrink(1))
		ui.Show(hints, func() {
			ui.DynamicOn(func() int { return look.Get().i }, func(i int) {
				if i < 9 {
					tabNumber(k, i+1)
				} else {
					ui.Box().Style(style.Width(tabClose), style.Height(tabClose), style.NoShrink(true))
				}
			})
		}, func() {
			ui.Box().Style(style.Width(tabClose), style.Height(tabClose), style.NoShrink(true)).Children(func() {
				ui.Show(func() bool { return on() || hovered.Get() }, func() {
					ui.Box().Style(style.Width(tabClose), style.Height(tabClose), style.Radius(8), style.Align(style.Center), style.Justify(style.Center)).
						Label(locales.TermCloseTabTip()).Tooltip(locales.TermCloseTabTip()).
						OnClick(func() { p.closeTab(t) }).Children(func() {
						liveSymbol("xmark", 10, func() style.Color { return closeColor(k, fg()) })
					})
				})
			})
		})
	})
	return tab
}

// blankAt reports whether x, y in the tab bar, bar, is its blank, or
// Gocast's mark: none of its tabs, as much of them as scroll shows, nor
// its buttons, as the last frame drew them.
func (p *termPanel) blankAt(x, y float32, bar, scroll, buttons ui.Element) bool {
	at := bar.Bounds()
	pt := ui.Point{X: at.X + x, Y: at.Y + y}
	if buttons.Bounds().Contains(pt) {
		return false
	}
	view := scroll.Bounds()
	for _, t := range p.tabs {
		if clipRect(t.el.Bounds(), view).Contains(pt) {
			return false
		}
	}
	return true
}

// clipRect is r, as much of it as is inside view.
func clipRect(r, view ui.Rect) ui.Rect {
	x0, y0 := max(r.X, view.X), max(r.Y, view.Y)
	x1, y1 := min(r.X+r.W, view.X+view.W), min(r.Y+r.H, view.Y+view.H)
	return ui.Rect{X: x0, Y: y0, W: max(x1-x0, 0), H: max(y1-y0, 0)}
}

// A tab's measures: its padding, left and right, the gap between its
// title and close button, the button, and its least and most width.
const (
	tabPadL, tabPadR, tabGap, tabClose = 14, 8, 6, 16
	tabMinW, tabMaxW                   = 96, 220
)

// tabWidth is the width of a tab of title: its title whole, with its close
// button, within tabMinW and tabMaxW, as its row would lay it out.
func tabWidth(title string) float32 {
	return min(max(textWidth(title, 13)+tabPadL+tabGap+tabClose+tabPadR, tabMinW), tabMaxW)
}

// --- The new tab menu ---

// menuEntries are the rows of the new tab menu: the presets, then a plain
// terminal (nil).
func (p *termPanel) menuEntries() []*presets.Preset {
	var rows []*presets.Preset
	for i := range p.g.presets {
		rows = append(rows, &p.g.presets[i])
	}
	return append(rows, nil)
}

func (p *termPanel) toggleMenu() {
	p.menu = !p.menu
	p.chosen = 0
	if !p.menu {
		p.refocus()
	}
	p.changed()
}

func (p *termPanel) closeMenu() {
	if p.menu {
		p.menu = false
		p.refocus()
		p.changed()
	}
}

// refocus gives the keyboard back to the terminal showing.
func (p *termPanel) refocus() {
	if s := p.current(); s != nil {
		s.focus.Focus()
	}
}

// runMenu opens the menu's row i in a new tab.
func (p *termPanel) runMenu(i int) {
	rows := p.menuEntries()
	if i < 0 || i >= len(rows) {
		return
	}
	p.menu = false
	p.changed()
	if pr := rows[i]; pr != nil {
		pr := *pr
		p.newTab(&pr)
	} else {
		p.newTab(nil)
	}
}

// menuKey takes the new tab menu's keys, before the terminal's: Up and
// Down (and Ctrl-P, Ctrl-N) choose, Enter opens, Escape closes it. It
// reports whether it took the key.
func (p *termPanel) menuKey(mods ui.Modifiers, key ui.Key) bool {
	n := len(p.menuEntries())
	switch {
	case mods == 0 && key == ui.KeyEscape:
		p.closeMenu()
	case mods == 0 && key == ui.KeyDown, mods == ui.Ctrl && key == ui.KeyN:
		p.chosen = min(p.chosen+1, n-1)
		p.changed()
	case mods == 0 && key == ui.KeyUp, mods == ui.Ctrl && key == ui.KeyP:
		p.chosen = max(p.chosen-1, 0)
		p.changed()
	case mods == 0 && key == ui.KeyEnter:
		p.runMenu(p.chosen)
	default:
		return false
	}
	return true
}

// newTabMenu is the menu of the new tab button, as the search panel's
// actions menu (design.md 3.4), under the button, at its right: Open
// with Preset over the presets, then a plain terminal. A click elsewhere
// closes it.
func (p *termPanel) newTabMenu(k tokens) {
	// The window's too, for when no terminal has the keyboard.
	for _, key := range []ui.KeyShortcut{{Key: ui.KeyEscape}, {Key: ui.KeyDown}, {Key: ui.KeyUp}, {Key: ui.KeyEnter},
		{Mods: ui.Ctrl, Key: ui.KeyN}, {Mods: ui.Ctrl, Key: ui.KeyP}} {
		ui.Shortcut(key.Mods, key.Key, func() { p.menuKey(key.Mods, key.Key) })
	}
	ui.Box().Style(style.Position(style.Absolute), style.Left(0), style.Top(0), style.Right(0), style.Bottom(0)).AccessHidden(true).OnClick(p.closeMenu)
	right := float32(12 + roundButtonSize + 4)
	top := float32((tabBarH-roundButtonSize)/2 + roundButtonSize + 8)
	popupMenu(k, 1, 0).Style(style.Right(right), style.Top(top)).Role(ui.RoleMenu).Label(locales.TermNewTabMenu()).Children(func() {
		menuItems(func() {
			menuTitle(k, locales.TermNewTabMenu())
			// The rows, made again as the presets change.
			dyn(&p.model, func() string {
				var b strings.Builder
				for _, pr := range p.menuEntries() {
					if pr != nil {
						fmt.Fprintf(&b, "%s\x00%s\x00", presetTitle(*pr), p.g.shortDir(*pr))
					}
				}
				return b.String()
			}, func(string) {
				for i, pr := range p.menuEntries() {
					chosen := p.of(func() bool { return i == p.chosen })
					run := func() { p.runMenu(i) }
					if pr == nil {
						if i > 0 {
							menuSeparator(k)
						}
						menuRow(k, "", locales.TermPlain(), "", nil, chosen, run)
						continue
					}
					menuRow(k, "", presetTitle(*pr), lastDir(p.g.shortDir(*pr)), nil, chosen, run)
				}
			})
		})
	})
}

// lastDir is the last folder of a path, as ~/Projects/x → x.
func lastDir(path string) string {
	path = strings.TrimRight(path, "/")
	if i := strings.LastIndex(path, "/"); i >= 0 && i < len(path)-1 {
		return path[i+1:]
	}
	return path
}

// --- Capsules ---

// hasCapsules reports whether capsules float over the bottom of the
// session's terminal.
func (p *termPanel) hasCapsules(s *session) bool {
	return s.failure != "" || p.plainTip(s)
}

// plainTip reports whether the tip over a plain terminal shows: while
// there are no presets, until the user closes it.
func (p *termPanel) plainTip(s *session) bool {
	return s.plain() && len(p.g.presets) == 0 && !p.g.settings.PlainTipDismissed
}

// noticeNow is what the capsule over the bottom of the terminal says at
// now: that Rex, or herdr, is back, else what the pane with the keyboard
// has to say (paneNotice), ofPane then; no text for none.
func (p *termPanel) noticeNow(k tokens, now time.Time) (n notice, ofPane bool) {
	t, s := p.currentTab(), p.current()
	switch {
	case p.rexPillShown(t, now):
		return pillNotice(k, locales.TermRexReconnected()), false
	case p.herdrPillShown(t, now):
		return pillNotice(k, locales.TermHerdrReconnected()), false
	case s != nil:
		return p.paneNotice(k, s), true
	}
	return notice{}, false
}

// pillNotice is 「已重新连上 Rex」, or herdr, as the capsules float over
// the terminal.
func pillNotice(k tokens, text string) notice {
	return notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.text, text: text}
}

// paneNotice is the capsule over the bottom of the terminal of the pane
// s, the one with the keyboard, as the search panel's (design.md 3.6): why
// the terminal could not start, or the plain terminal's tip. A preset's command that ended says so in the
// terminal itself (presets.After). Beside the hint card, or the badge, the
// capsule takes the room it leaves (view).
func (p *termPanel) paneNotice(k tokens, s *session) notice {
	switch {
	case s.failure != "":
		return notice{icon: "exclamationmark.triangle", iconColor: k.danger, color: k.danger, text: s.failure}
	case p.plainTip(s):
		n := notice{icon: "info.circle", iconColor: k.textOnGlass, color: k.text, text: locales.TermPlainTip()}
		n.extra = func() {
			capsuleButton(k, locales.PresetsAdd(), func() {
				p.hide()
				p.g.addPreset()
			})
			dismissButton(k, locales.Dismiss(), func() {
				p.g.settings.PlainTipDismissed = true // never again
				p.g.saveSettings()
				p.changed()
			})
		}
		return n
	}
	return notice{}
}

// --- Tabs ---

// newTab opens a tab running the preset, or a plain terminal for nil, and
// shows it.
func (p *termPanel) newTab(pr *presets.Preset) {
	p.keys++
	s := &session{pending: true, key: p.keys, fontSize: p.fontSize(), host: p.newTabHost()}
	if pr != nil {
		s.presetID, s.preset = pr.ID, *pr
	}
	t := newTabOf(p.keys, s)
	t.seq = p.nextSeq()
	p.tabs = append(p.tabs, t)
	if len(p.tabs) == 1 {
		p.g.updateTray() // Close All Terminals shows
	}
	p.activate(len(p.tabs) - 1)
}

// newTabHost is where a new tab's terminals run, the backend Settings
// has; nil runs them in Gocast. A tab keeps its own for its whole life,
// whatever Settings has later: its splits run there too.
//
// Rex chosen but no longer offered (Rex.app removed, or macOS before 15:
// rex.Available), a new tab runs in Gocast; herdr's likewise (herdr
// uninstalled: herdr.Available).
func (p *termPanel) newTabHost() *termHost {
	switch p.g.settings.TermBackend() {
	case settings.BackendRex:
		if p.g.rexHost != nil && rex.Available() {
			return p.g.rexHost
		}
	case settings.BackendHerdr:
		if p.g.herdrHost != nil && herdr.Available() {
			return p.g.herdrHost
		}
	}
	return p.g.host
}

// nextSeq is the place of a tab opened after the others, as the host
// keeps it (tabMeta.Seq).
func (p *termPanel) nextSeq() int {
	if n := len(p.tabs); n > 0 {
		return p.tabs[n-1].seq + 1
	}
	return 1
}

func (p *termPanel) activate(i int) {
	p.commitRename(false) // the shortcut, or click, that shows a tab keeps the name first
	p.active = i
	p.reveal = true
	if s := p.current(); s != nil {
		s.focus.Focus()
		p.tellActive(s)
	}
	p.syncVisible()
	p.changed()
}

// tellActive tells the host the terminal the user last had: the pane
// focused of the tab showing, which comes back focused.
func (p *termPanel) tellActive(s *session) {
	if s.id == "" {
		return
	}
	id := s.id
	switch {
	case p.isRex(s.host):
		p.tellRexActive(id)
		p.tellHerdrActive("")
		return
	case p.isHerdr(s.host):
		p.tellHerdrActive(id)
		p.tellRexActive("")
		return
	}
	p.request(s.host, "set active", "active", func(c termBackend) error { return c.SetActive(id) })
	p.tellRexActive("")
	p.tellHerdrActive("")
}

// syncVisible tells the host which terminals show: the active tab's
// panes, while the panel shows. The others it looks at less often.
func (p *termPanel) syncVisible() {
	cur := p.currentTab()
	for _, s := range p.sessions() {
		if s.conn != nil {
			s.conn.setVisible(p.shown && cur != nil && s.tab == cur)
		}
	}
}

// split splits the pane focused in the tab showing in two along dir, half
// and half (design.md 3.5b): it keeps the first half, and a new pane, a
// plain terminal in the default folder, as the new tab menu's (a tab's
// folder comes from Settings, never from another tab), the second, which
// takes the keyboard. It starts in the frame that shows it, at its size.
func (p *termPanel) split(dir splitDir) {
	p.commitRename(false)
	t := p.currentTab()
	if t == nil || t.focus == nil || t.focus.waits != waitNone {
		return
	}
	p.keys++
	s := &session{pending: true, key: p.keys, fontSize: p.fontSize(), host: t.focus.host, splitFrom: t.focus, splitDown: dir == splitDown}
	t.splitAt(t.focus, s, dir)
	p.saveTabMeta(t)
	p.changed()
}

// focusPane gives the pane s the keyboard, in its tab, and the tab's
// pane focused, kept in the host, nil doing nothing.
func (p *termPanel) focusPane(s *session) {
	if s == nil || p.tabIndex(s) < 0 || s.tab.focus == s {
		return
	}
	p.commitRename(false)
	t := s.tab
	t.focus = s
	t.rev++
	if t == p.currentTab() {
		s.focus.Focus()
		p.tellActive(s)
	}
	p.saveTabMeta(t)
	p.changed()
}

// request sends the host h a request whose answer nothing waits for; one
// with a key replaces the one with that key not sent yet. No host, no
// request.
func (p *termPanel) request(h *termHost, what, key string, fn func(c termBackend) error) {
	if h != nil {
		h.request(what, key, fn)
	}
}

// hosts are the backends the tabs' terminals run in, and the terminal
// host, which runs none maybe: each once.
func (p *termPanel) hosts() []*termHost {
	var out []*termHost
	if p.g.host != nil {
		out = append(out, p.g.host)
	}
	for _, s := range p.sessions() {
		if s.host != nil && !slices.Contains(out, s.host) {
			out = append(out, s.host)
		}
	}
	return out
}

// saveMeta keeps what the pane shows with its terminal in the host, for a
// Gocast started again.
func (p *termPanel) saveMeta(s *session) {
	if s.id == "" {
		return
	}
	id, meta := s.id, s.meta()
	if store := p.storeOf(s.host); store != nil {
		// Gocast keeps it, not Rex, nor herdr: without connecting to it.
		s.host.run("meta "+id, func() { store.setMeta(id, meta) })
		p.labelTab(s.tab)
		return
	}
	p.request(s.host, "set meta", "meta "+id, func(c termBackend) error { return c.SetMeta(id, meta) })
}

// saveTabMeta keeps the meta of each of the tab's panes in the host: its
// split tree changed, which they all keep.
func (p *termPanel) saveTabMeta(t *tab) {
	for _, s := range t.panes() {
		p.saveMeta(s)
	}
}

// closeKey is ⌘W at now (design.md 3.5): it closes the focused pane of a
// tab split, else the current tab, the panel hiding with the last;
// pressed again within cmdWTwice, it hides the panel instead, the other
// panes and tabs staying open, their programs running.
func (p *termPanel) closeKey(now time.Time) {
	p.commitRename(false)
	last := p.cmdW
	p.cmdW = now
	p.g.termCloseAt = now // which hiding keeps (gocast.closeKey)
	if d := now.Sub(last); !last.IsZero() && d >= 0 && d < cmdWTwice {
		p.hide() // which forgets the press: a third starts afresh
		return
	}
	p.closeFocused()
}

// closeFocused closes what a single ⌘W closes: the focused pane of a tab
// split, the current tab once it has one pane; with none, the panel
// hides.
func (p *termPanel) closeFocused() {
	switch t := p.currentTab(); {
	case t == nil:
		p.hide()
	case t.isSplit():
		p.closePane(t.focus)
	default:
		p.closeTab(t)
	}
}

// closeTab ends the programs of a tab's panes and shows the tab after it,
// or the one before; the panel hides with the last.
func (p *termPanel) closeTab(t *tab) {
	for _, s := range t.panes() {
		p.endPane(s)
	}
	p.removeTab(t)
}

// closePane ends a pane's program and takes it away, its sibling taking
// its room; its tab goes with its last (closeTab).
func (p *termPanel) closePane(s *session) {
	p.endPane(s)
	p.dropPane(s)
}

// endPane ends a pane's program: its terminal, and the host's.
func (p *termPanel) endPane(s *session) {
	if s.term != nil {
		t := s.term
		s.term = nil
		t.Close()
		p.changed()
	}
	if s.id != "" {
		id := s.id
		p.rexClosing(s.host, id)
		p.herdrClosing(s.host, id)
		p.request(s.host, "close", "", func(c termBackend) error { return c.CloseTerminal(id) })
	}
}

// dropPane takes the pane away, its terminal ended: out of its tab's
// tree, the pane beside it focused where it was, or the tab with its last
// pane (removeTab).
func (p *termPanel) dropPane(s *session) {
	t := s.tab
	if p.tabIndex(s) < 0 {
		return
	}
	if !t.remove(s) {
		p.removeTab(t)
		return
	}
	if t == p.currentTab() {
		t.focus.focus.Focus()
		p.tellActive(t.focus)
	}
	p.saveTabMeta(t)
	p.changed()
}

// removeTab takes the tab away, its terminals ended.
func (p *termPanel) removeTab(t *tab) {
	i := slices.Index(p.tabs, t)
	if i < 0 {
		return
	}
	if p.renaming(t) {
		p.ren = nil // its program ended, or Rex closed its window, or herdr its tab
	}
	p.tabs = slices.Delete(p.tabs, i, i+1)
	switch {
	case len(p.tabs) == 0:
		p.active = -1
		p.g.updateTray() // Close All Terminals goes
		p.hide()         // the shortcut opens the default preset next
	case p.active > i:
		p.activate(p.active - 1)
	case p.active == i:
		p.activate(min(i, len(p.tabs)-1)) // the tab after it, else the one before
	}
	p.changed()
}

// closeAll ends every terminal, once the user confirmed (design.md 5):
// the tabs close, the panel hides, and the host exits.
func (p *termPanel) closeAll() {
	if len(p.tabs) == 0 || !sysConfirmCloseAll() {
		return
	}
	hosts := p.hosts()
	for _, s := range p.sessions() {
		if s.id != "" {
			p.rexClosing(s.host, s.id)
			p.herdrClosing(s.host, s.id)
		}
		if s.term != nil {
			t := s.term
			s.term = nil
			t.Close()
		}
	}
	p.tabs, p.active = nil, -1
	p.menu = false
	p.g.updateTray()
	p.hide()
	for _, h := range hosts {
		p.request(h, "close all", "", func(c termBackend) error { return c.CloseAll() })
	}
	p.changed()
}

// startPane starts the pane's terminal (start), as it first shows; a fake
// in tests, which start no program.
var startPane = (*termPanel).start

// start runs the session's preset (or the user's shell) in a new
// terminal: a preset's command through the user's shell as a login and
// interactive shell ($SHELL -lic), in its folder; not at all where that is
// not there, or its variables have no value (presetWait). A plain one, and
// a preset without a folder, in the default folder, quietly the home
// folder when that is gone.
func (p *termPanel) start(s *session) {
	pr := s.preset
	if s.plain() {
		pr = presets.Preset{}
	}
	s.failure, s.announced = "", false
	if s.waits = p.g.presetWaits(pr, s.without); s.waits == waitNone {
		startPreset(p, s, pr)
	}
}

// startPreset runs pr in the pane s; a fake in tests.
var startPreset = (*termPanel).startPreset

func (p *termPanel) startPreset(s *session, pr presets.Preset) {
	dir := p.g.workDir(pr)
	if !isDir(dir) {
		dir = presets.ExpandHome("~")
	}
	s.done = false
	s.dir = dir
	after := afterCommand(pr)
	if p.isHerdr(s.host) {
		after = herdrAfterCommand(pr) // which tells no exit code
	}
	p.run(s, termhost.CreateRequest{
		Argv:      pr.Argv(presets.UserShell(), after),
		Dir:       dir,
		Env:       pr.Environ(),
		DoneTitle: presets.AfterTitle,
	}, "", s.host != nil)
}

// run shows the terminal req starts in a new terminal of the tab: in the
// host, as its terminal id when that runs there already, once the host
// started it; in Gocast without inHost.
func (p *termPanel) run(s *session, req termhost.CreateRequest, id string, inHost bool) {
	s.gen++
	if id == "" && (s.host == nil || s.host == p.g.host) {
		// Not in Rex or herdr, whose shells have the PATH they give them.
		req.Env = withCommand(req.Env)
	}
	var term *terminal.Terminal
	var conn *hostConn
	theme, dark := p.look.termThemes(p.themed)
	opts := terminal.Options{
		Font: p.look.font(s.fontSize),
		// The panel's surface shows through the terminal, in the look's
		// colors (design.md 3.3a); its room is the view's padding
		// (termLook.padX…), which changes as capsules come and go. The
		// Ghostty look's terminal is opaque, as 3.3b has it, by the
		// panel's surface in its background's color under it: a terminal
		// can't stop being Transparent, and one that drew its own would
		// cover the glass once the user went back to Gocast's look.
		Transparent:     true,
		Theme:           theme,
		DarkTheme:       dark,
		Cursor:          p.look.cursor,
		NoBlink:         p.look.noBlink,
		MinimumContrast: p.look.contrast,
		Padding:         p.look.gridPadding,
		// A tab whose shell exited closes, as in every terminal app, so
		// the terminal's dim [Process exited] line would never be seen.
		NoExitMessage: true,
		// The panel's font size keys and the new tab menu's (shortcuts,
		// menuKey), which the terminal, having the keyboard, would take
		// first.
		Keybinds: panelKeybinds,
		OnKey:    func(mods ui.Modifiers, key ui.Key) bool { return p.menu && p.menuKey(mods, key) },
		// Programs that read the clipboard themselves, as coding agents
		// taking pasted images, are offered every format of a paste (the
		// Kitty clipboard protocol, mode 5522); an image alone pastes an
		// empty bracketed paste, which Claude Code takes as its cue. Both
		// are the plugin's defaults: reads outside a paste stay refused.
		// In the host, its terminal pastes (OnPaste).

		// The preset's command ended and its shell goes on as a plain
		// terminal (presets.After, design.md 3.6 「命令结束」).
		OnTitle: func(title string) {
			if title != presets.AfterTitle {
				return
			}
			p.update(func() {
				if s.term == term && !s.done {
					s.done = true
					p.saveMeta(s)
				}
			})
		},
		OnExit: func(int) {
			p.update(func() { p.exited(s, term, conn) })
		},
	}
	if inHost {
		// The host's terminal shows here, at its size (ResizeByConn): it
		// pastes, with every format, and clears itself, for its frames to
		// show it.
		conn = newHostConn()
		opts.Conn, opts.ResizeByConn = conn, true
		opts.OnPaste = func(d transfer.Data) bool {
			st := conn.stream()
			return st != nil && st.Paste(d)
		}
		opts.OnClear = func(terminal.Clear) bool {
			st := conn.stream()
			return st != nil && st.Clear()
		}
		// The wheel scrolls the scrollback of a backend that keeps it
		// itself (herdr), whose frames show the screen alone.
		opts.OnScroll = func(rows int) bool {
			st, ok := conn.stream().(scrollStream)
			if !ok || rows == 0 {
				return false
			}
			st.Scroll(rows < 0, max(rows, -rows))
			return true
		}
	} else {
		opts.Command, opts.Dir, opts.Env = req.Argv, req.Dir, req.Env
	}
	t, err := terminal.New(opts)
	if err != nil {
		// No libghostty-vt (the first run downloads it), or no shell.
		log.Printf("terminal: %v", err)
		s.failure = err.Error()
		s.term, s.conn = nil, nil
		p.changed()
		return
	}
	term = t
	s.term, s.conn = t, conn
	p.changed()
	if !inHost {
		if len(req.Prefill) > 0 {
			t.Feed(req.Prefill)
		}
		return
	}
	p.syncVisible()
	p.connect(s, t, conn, req, id)
}

// exited follows the end of the program of the pane s's terminal term
// (conn, in the host): the shell exited, as in every terminal app, and
// its pane closes, the one beside it taking its room, its tab with the
// last; the host went away, it is lost. A terminal of the pane's before
// this one is let be.
func (p *termPanel) exited(s *session, term *terminal.Terminal, conn *hostConn) {
	if s.term != term {
		return
	}
	if conn != nil && conn.lost() {
		p.lost(s) // the host went away
		return
	}
	p.closePane(s)
}

// runsHere reports whether a terminal runs in Gocast itself, no host having
// it, and ends with it.
func (p *termPanel) runsHere() bool {
	return slices.ContainsFunc(p.sessions(), func(s *session) bool { return s.term != nil && s.conn == nil })
}

// connect has the host start the terminal req asks, or find its terminal
// id, and joins conn to it; with no host, the terminal runs in Gocast
// instead, and a terminal of the host's that ended meanwhile closes its
// tab.
func (p *termPanel) connect(s *session, term *terminal.Terminal, conn *hostConn, req termhost.CreateRequest, id string) {
	h := s.host
	restored := id != ""
	req.Meta = s.meta()
	at := p.placeOf(s)
	inRex, inHerdr := p.isRex(h), p.isHerdr(h)
	if inRex && !restored {
		p.rexPending++
	}
	if inHerdr && !restored {
		p.herdrPending++
	}
	h.run("", func() {
		st, created, err := h.open(req, at, id)
		p.update(func() {
			if inRex && !restored {
				p.rexPending--
			}
			if inHerdr && !restored {
				p.herdrPending--
			}
			switch {
			case s.term != term: // closed meanwhile
				if st != nil {
					st.Close()
				}
				if created != "" {
					p.rexClosing(h, created)
					p.herdrClosing(h, created)
					p.request(h, "close", "", func(c termBackend) error { return c.CloseTerminal(created) })
				}
			case err != nil && inRex && !(restored && rex.IsNotFound(err)):
				p.rexFailed(s, term, conn, req, restored, err)
			case err != nil && inHerdr && !restored && errors.Is(err, errHerdrSplitGone):
				// The panes it split went meanwhile, its tab with them:
				// it goes too.
				log.Printf("herdr: splitting: %v", err)
				conn.fail()
				s.term, s.conn = nil, nil
				term.Close()
				p.dropPane(s)
			case err != nil && inHerdr && restored && herdrRenewedID(err) != "":
				// Its pane has a new terminal, herdr started again: the
				// tab goes on with it.
				p.herdrRenew(s, herdrRenewedID(err))
				p.connect(s, term, conn, req, s.id)
			case err != nil && inHerdr && !(restored && herdr.IsNotFound(err)):
				p.herdrFailed(s, term, conn, req, restored, err)
			case err != nil && restored:
				log.Printf("terminal host: attach: %v", err)
				s.term, s.conn, s.id = nil, nil, ""
				conn.fail()
				term.Close()
				p.dropPane(s) // its program ended while no Gocast showed it
				if len(p.tabs) == 0 && p.shown {
					p.newTab(p.g.defaultPreset())
				}
			case err != nil:
				log.Printf("terminal host: %v; the terminal runs in Gocast", err)
				conn.fail()
				p.run(s, req, "", false)
				term.Close()
			default:
				s.id = created
				if restored {
					s.id = id
				}
				conn.bind(st, term.Resize)
				if s == p.current() {
					p.tellActive(s)
				}
				// Its id, now known, goes in the split tree its tab's panes
				// keep; and its tab's place, which may have moved meanwhile
				// (addRestored).
				if s.tab != nil && !bytes.Equal(s.meta(), req.Meta) {
					p.saveTabMeta(s.tab)
				}
				if inRex {
					if restored {
						// Seen in a view, or come back, for good. A block
						// just made is seen once a view has it: one read
						// before it was made has not.
						p.rexSeenID(s.id)
					}
					p.rexUp()
				}
				if inHerdr {
					if restored {
						p.herdrSeenID(s.id) // as Rex's
					}
					p.herdrUp()
				}
			}
			if inRex && !restored && p.rexPending == 0 {
				p.rexReplay() // the windows made in Rex.app meanwhile; this block, if a view had it before its id
			}
			if inHerdr && !restored && p.herdrPending == 0 {
				p.herdrReplay() // the tabs made in herdr meanwhile; this pane, if a view had it before its id
			}
		})
	})
}

// lost follows a tab whose stream ended without its program. The host
// still has its terminal (the stream alone broke): the tab shows it
// again. The host went away (design.md 3.6): what it showed stays, with a
// dim line under it, over a new shell in its folder, a plain terminal
// now, in a host started anew.
func (p *termPanel) lost(s *session) {
	if p.isRex(s.host) {
		p.rexLost(s)
		return
	}
	if p.isHerdr(s.host) {
		p.herdrLost(s)
		return
	}
	old := s.term
	cols, rows := old.Size()
	prefill := disconnected(old.History())
	h, id := s.host, s.id
	h.run("", func() {
		alive := id != "" && h.has(id)
		p.update(func() {
			if s.term != old || p.tabIndex(s) < 0 { // closed meanwhile
				return
			}
			old.Close()
			s.term, s.conn = nil, nil
			if alive {
				p.run(s, termhost.CreateRequest{}, id, true)
				p.changed()
				return
			}
			s.id = ""
			s.done = true
			dir := s.dir
			if !isDir(dir) {
				dir = presets.ExpandHome("~")
			}
			p.run(s, termhost.CreateRequest{Dir: dir, Prefill: prefill, Cols: cols, Rows: rows}, "", true)
			p.changed()
		})
	})
}

// restore brings back the tabs of the host's terminals, which a Gocast
// before this one showed, once the host said them: shown as the panel
// next shows. No host, no tabs.
func (p *termPanel) restore() {
	h := p.g.host
	if h == nil {
		return
	}
	h.run("", func() {
		var list []termhost.Session
		var active string
		err := h.do(false, func(c termBackend) error {
			var err error
			list, active, err = c.List()
			return err
		})
		if err != nil || len(list) == 0 {
			return
		}
		p.update(func() {
			p.addRestored(h, list, active)
			p.changed()
		})
	})
}

// addRestored adds the tabs of the terminals list of the host h before those
// opened meanwhile, in the order they were opened, split as they were
// (restoredTabs), showing active's (the pane focused of the tab last
// shown), and in Settings' font size unless a pane had its own. A
// terminal of before splits is a tab of its own, as it was.
func (p *termPanel) addRestored(h *termHost, list []termhost.Session, active string) {
	if !p.isRex(h) && p.g.rexStore != nil && p.g.rexStore.activeBlock() != "" ||
		!p.isHerdr(h) && p.g.herdrStore != nil && p.g.herdrStore.activeBlock() != "" {
		// The tab last shown was one of Rex's, or herdr's (tellRexActive,
		// tellHerdrActive): the host's active is of before, whichever
		// backend answers first.
		active = ""
	}
	have := p.sessions()
	var panes []restoredPane
	for _, ts := range list {
		if slices.ContainsFunc(have, func(s *session) bool { return s.host == h && s.id == ts.ID }) {
			continue
		}
		m := readMeta(ts.Meta)
		p.keys++
		s := &session{host: h, id: ts.ID, key: p.keys, restored: true, dir: m.Dir, done: ts.Done || m.Done, fontSize: m.FontSize}
		if s.fontSize <= 0 {
			s.fontSize = p.fontSize()
		}
		if m.Preset != nil {
			s.presetID, s.preset = m.PresetID, *m.Preset
		}
		panes = append(panes, restoredPane{s, m})
	}
	if len(panes) == 0 {
		return
	}
	tabs := restoredTabs(panes, active, func() int { p.keys++; return p.keys })
	for _, t := range tabs {
		t.back = true
	}
	sel := -1
	if active != "" {
		sel = slices.IndexFunc(tabs, func(t *tab) bool { return t.focus.id == active })
	}
	cur := p.currentTab()
	was := len(p.tabs)
	// Among the tabs restored before, of the other backend, in their
	// places (tabMeta.Seq), before those opened meanwhile.
	var back, rest []*tab
	for _, t := range p.tabs {
		if t.back {
			back = append(back, t)
		} else {
			rest = append(rest, t)
		}
	}
	back = append(back, tabs...)
	slices.SortStableFunc(back, func(a, b *tab) int { return cmp.Compare(a.seq, b.seq) })
	p.tabs = append(back, rest...)
	switch {
	case cur != nil && (!cur.back || sel < 0):
		p.active = slices.Index(p.tabs, cur)
	case sel >= 0:
		p.active = slices.Index(p.tabs, tabs[sel])
	default:
		p.active = slices.Index(p.tabs, tabs[len(tabs)-1])
	}
	// The tabs' places in order, as the host keeps them: those opened
	// meanwhile after the restored, and tabs of a Gocast before splits,
	// which kept none, as they come.
	prev := 0
	for _, t := range p.tabs {
		if t.seq <= prev {
			t.seq = prev + 1
			p.saveTabMeta(t)
		}
		prev = t.seq
	}
	for _, s := range p.sessions() {
		if i := presets.Find(p.g.presets, s.presetID); i >= 0 {
			s.preset.Name = p.g.presets[i].Name
		}
	}
	if was == 0 {
		p.g.updateTray() // Close All Terminals shows
	}
}

// attachRestored joins the restored tabs to the host's terminals, as the
// panel shows: their output and programs, as they are.
func (p *termPanel) attachRestored() {
	for _, s := range p.sessions() {
		if s.restored {
			s.restored = false
			p.run(s, termhost.CreateRequest{}, s.id, true)
		}
	}
}

// openPreset shows the panel on the tab of the preset with the ID, opening
// one the first time, or always with newTab.
func (p *termPanel) openPreset(id string, newTab bool) {
	i := presets.Find(p.g.presets, id)
	if i < 0 {
		return
	}
	j := slices.IndexFunc(p.sessions(), func(s *session) bool { return s.presetID == id && !s.done })
	if newTab || j < 0 {
		pr := p.g.presets[i]
		p.newTab(&pr)
	} else {
		s := p.sessions()[j]
		p.activate(slices.Index(p.tabs, s.tab))
		p.focusPane(s)
	}
	p.show()
}

// presetsChanged follows renamed presets in the tab titles. Tabs of
// presets deleted keep running (copy.md 4.2).
func (p *termPanel) presetsChanged() {
	for _, s := range p.sessions() {
		if i := presets.Find(p.g.presets, s.presetID); i >= 0 && s.preset.Name != p.g.presets[i].Name {
			s.preset.Name = p.g.presets[i].Name
			p.saveMeta(s)
		}
	}
	p.closeWaiting()
	p.changed()
}

// closeColor is the color of a tab's close button, its title's fg: in
// Ghostty's look, which has overlays, the secondary text's on every tab
// (design.md 3.3b).
func closeColor(k tokens, fg style.Color) style.Color {
	if k.overlay.IsSet() && k.overlay.A > 0 {
		return k.textOnGlass
	}
	return fg
}

// fontChanged sets the font size of Settings in every tab.
func (p *termPanel) fontChanged() {
	size := p.fontSize()
	for _, s := range p.sessions() {
		s.fontSize = size
		if s.term != nil {
			s.term.SetFont(p.look.font(size))
		}
		p.saveMeta(s)
	}
	p.changed()
}

// --- Showing and hiding ---

// toggle shows the panel on the tab it last showed, or hides it. With no
// tab it opens one with the default preset, or a plain terminal.
func (p *termPanel) toggle() {
	if p.shown {
		p.hide()
		return
	}
	if p.g.loadPresets() {
		p.g.presetsChanged()
	}
	if len(p.tabs) == 0 {
		p.newTab(p.g.defaultPreset())
	}
	p.show()
	p.attachRestored()
}

// focused reports whether the panel shows and is the key window: where
// the clipboard history pastes.
func (p *termPanel) focused() bool { return p.shown && p.win.IsFocused() }

// paste focuses the panel and pastes text into its tab, as the paste keys
// paste the clipboard (pasteInto): false when it has no tab running.
func (p *termPanel) paste(text string) bool {
	s := p.current()
	if s == nil || s.term == nil {
		return false
	}
	p.show()
	return p.pasteInto(s, text)
}

// pasteInto pastes text into the pane s as the paste keys do: in herdr,
// through its stream (OnPaste), which herdr pastes bracketed, without the
// text's controls, as the program asked; Gocast's terminal, which
// doesn't know what the program asked of herdr's, would paste it as
// typed, a line at a time. A pane of herdr's not attached yet takes none.
func (p *termPanel) pasteInto(s *session, text string) bool {
	if p.isHerdr(s.host) {
		var st termStream
		if s.conn != nil {
			st = s.conn.stream()
		}
		return st != nil && st.Paste(transfer.TextData(text))
	}
	s.term.Paste(text)
	return true
}

// open shows the panel as toggle does, or focuses it where it shows.
func (p *termPanel) open() {
	if p.shown {
		p.win.Focus()
		return
	}
	p.toggle()
}

// show shows the panel in the work area of the display with the pointer,
// where Settings has it, at its size there, moving in from its side
// (design.md 3.2, 3.7, 1.5).
func (p *termPanel) show() {
	if p.shown {
		p.win.Focus()
		if s := p.current(); s != nil {
			s.focus.Focus()
		}
		return
	}
	p.shown = true
	p.hints.reset()
	if p.icons != nil {
		p.icons.shown() // an icon not had asked for again
	}
	p.readConf() // the config edited since it last showed
	p.applyLook(p.prefs)
	p.syncVisible()
	p.placeFor(sysPointer())
	x, y, w, h := p.pl.rect.X, p.pl.rect.Y, p.pl.rect.Width, p.pl.rect.Height
	gen := p.anim.Add(1)
	reduce := mygo.Theme.Preferences().ReduceMotion
	// AppKit keeps a window's top under the menu bar (a frameless window
	// is a titled one underneath), so the panel cannot slide from above
	// the screen: at the top it fades in as it drops the last dropIn
	// (design.md 1.5), held at the menu bar for the first frames where
	// termGap is less; elsewhere it moves in the last travelIn.
	from := entryFrom(p.pl)
	if reduce {
		from = mygo.Point{X: x, Y: y}
	}
	p.place(mygo.Rectangle{X: from.X, Y: from.Y, Width: w, Height: h})
	p.win.SetOpacity(0)
	if s := p.current(); s != nil {
		s.focus.Focus()
	}
	p.win.Show()
	p.changed()
	drawNow(p.win)
	// Still where it showed, the user may move it (sliding).
	still := func() {
		if p.anim.Load() == gen {
			p.still = gen
			p.bounds = p.win.Bounds()
			p.changed()
		}
	}
	if reduce {
		p.animate(gen, fadeIn, easeOut, func(t float64) { p.win.SetOpacity(t) }, still)
		return
	}
	p.animate(gen, slideIn, easeOut, func(t float64) {
		p.win.SetOpacity(t)
		p.win.SetPosition(from.X+int(math.Round(float64(x-from.X)*t)), from.Y+int(math.Round(float64(y-from.Y)*t)))
	}, still)
}

// placeFor places the panel about to show, with the pointer at pt, in
// the work area wa of its display of scale, where Settings has it, at its
// size there (design.md 3.2, 3.7): wherever the user moved it the last
// time it showed, which it does not keep (3.4).
func (p *termPanel) placeFor(pt mygo.Point, wa mygo.Rectangle, scale float64) {
	w, h := termSize(wa.Width, wa.Height, p.g.settings)
	p.wa, p.scale, p.pos, p.pointer = wa, scale, p.g.settings.TermPosition(), pt
	p.moved, p.armed = false, false
	p.pl = termPlacement(p.pos, wa, w, h, pt, p.typedAnchor(h))
}

// sliding reports whether the panel is moving in, or out, or hidden: not
// still where it showed, which the user moves it from.
func (p *termPanel) sliding() bool { return !p.shown || p.anim.Load() != p.still }

// userMove follows the user's move of the panel by its tab bar (design.md
// 3.4): it stays where it is dropped while it shows, kept in the work
// area, and resizes as a window from there (freeDragRect). The keys go
// on to the terminal.
func (p *termPanel) userMove() {
	if !p.movedTo(p.win.Bounds()) {
		return
	}
	p.refocus()
	p.keepInside()
}

// movedTo notes the panel's bounds b after a move, and reports whether
// the user moved it: by a press on the tab bar's blank (armedNow), still
// where it showed, not placed by Gocast, nor resized (resized's).
func (p *termPanel) movedTo(b mygo.Rectangle) bool {
	prev := p.bounds
	if p.placing || p.sliding() || !p.armedNow() || b == prev || b.Width != prev.Width || b.Height != prev.Height {
		return false
	}
	p.moved, p.bounds = true, b
	return true
}

// keepInside keeps the panel the user moved in the work area of the
// display it is mostly on, which it then shows in, once the drag ends:
// not while the window server moves it, which would take it back.
func (p *termPanel) keepInside() {
	if !p.moved || p.sliding() {
		return
	}
	b := p.win.Bounds()
	r, wait := p.keepRect(b)
	if wait {
		if !p.keeping {
			p.keeping = true
			time.AfterFunc(keepPoll, func() {
				p.update(func() {
					p.keeping = false
					p.keepInside()
				})
			})
		}
		return
	}
	if r != b {
		p.place(r)
	} else {
		p.bounds = b
	}
}

// keepRect is where the panel the user moved to b goes, kept in the work
// area of the display it is mostly on, which it then shows in; or, out of
// it with the button still down, wait: the drag goes on.
func (p *termPanel) keepRect(b mygo.Rectangle) (r mygo.Rectangle, wait bool) {
	d := displayOf(b)
	if d.WorkArea.Width <= 0 || d.WorkArea.Height <= 0 {
		return b, false
	}
	r = keepIn(b, d.WorkArea)
	if r != b && mouseHeld() {
		return b, true
	}
	p.wa, p.scale = d.WorkArea, d.ScaleFactor
	return r, false
}

// displayOf is the display the bounds b are mostly on; a fake in tests.
var displayOf = func(b mygo.Rectangle) mygo.Display { return mygo.Screen.DisplayMatching(b) }

// mouseHeld reports whether a mouse button is down; a fake in tests.
var mouseHeld = sysact.MouseHeld

// armGrace is how long after the press on the tab bar's blank lets go a
// move of the panel is still its: AppKit tells where the window server
// moved a window about a tenth of a second late.
const armGrace = 500 * time.Millisecond

// armMove notes a press on the tab bar's blank, whose move of the panel
// is the user's (movedTo), and watches for its release, which AppKit's
// window drag keeps from the panel.
func (p *termPanel) armMove() {
	p.armed, p.letGo = true, time.Time{}
	if p.win != nil { // nil: drawn in a test
		p.watchRelease()
	}
}

// watchRelease notes when the press that armed a move lets go.
func (p *termPanel) watchRelease() {
	time.AfterFunc(keepPoll, func() {
		p.update(func() {
			if !p.armed || !p.letGo.IsZero() {
				return
			}
			if mouseHeld() {
				p.watchRelease()
				return
			}
			p.letGo = time.Now()
		})
	})
}

// armedNow reports whether a move of the panel now is the user's: a press
// on the tab bar's blank, this showing, is down, or let go armGrace ago
// at most.
func (p *termPanel) armedNow() bool {
	return p.armed && (p.letGo.IsZero() || time.Since(p.letGo) < armGrace)
}

// place sets the panel's bounds, which resized then knows the user did not
// drag.
func (p *termPanel) place(r mygo.Rectangle) {
	p.placing = true
	p.win.SetBounds(r)
	p.placing = false
	p.bounds = p.win.Bounds() // as AppKit constrained it
}

// resized follows the user's drag of the panel's edges (design.md 3.2,
// 3.7): the edge it shows against stays, and the center line across it,
// or both center lines at the center (dragRect). The size, in percent of
// the work area, shows in Settings at once, and is saved once the drag
// ends, for the next show.
func (p *termPanel) resized() {
	if p.placing || !p.shown || p.wa.Width <= 0 || p.wa.Height <= 0 {
		return
	}
	b, prev := p.win.Bounds(), p.bounds
	if b == prev {
		return
	}
	if r, ok := p.systemRect(prev, b); ok {
		p.place(r)
		return
	}
	r := p.dragTo(prev, b)
	w, h := r.Width, r.Height
	if r != b {
		p.place(r)
	} else {
		p.bounds = b
	}
	st := &p.g.settings
	was := *st
	if w != prev.Width {
		st.TerminalWidth = termPercent(w, p.wa.Width, settings.MinTerminalWidth, settings.MaxTerminalWidth)
	}
	if h != prev.Height {
		st.TerminalHeight = termPercent(h, p.wa.Height, settings.MinTerminalHeight, settings.MaxTerminalHeight)
	}
	if st.TerminalWidth == was.TerminalWidth && st.TerminalHeight == was.TerminalHeight {
		return
	}
	p.g.prefs.terminalSizeChanged()
	p.saveGen++
	gen := p.saveGen
	time.AfterFunc(sizeSaveDelay, func() {
		p.update(func() {
			if gen == p.saveGen {
				p.g.saveSettings()
			}
		})
	})
}

// systemRect is where the panel the user moved goes, which the system
// resized from prev to b as the user drags it (as macOS tiles a window
// dragged to a display's edge): at that size, which is not saved, kept in
// the work area of the display it is on, which it then shows in. No drag
// of an edge moves both edges along an axis. ok reports such a resize.
func (p *termPanel) systemRect(prev, b mygo.Rectangle) (r mygo.Rectangle, ok bool) {
	if !p.moved || !bothEdges(prev, b) || !mouseHeld() {
		return b, false
	}
	d := displayOf(b)
	if d.WorkArea.Width <= 0 || d.WorkArea.Height <= 0 {
		return b, true
	}
	p.wa, p.scale = d.WorkArea, d.ScaleFactor
	return keepIn(b, d.WorkArea), true
}

// bothEdges reports whether both edges of the panel moved, from prev to
// b, along an axis.
func bothEdges(prev, b mygo.Rectangle) bool {
	return b.X != prev.X && b.X+b.Width != prev.X+prev.Width || b.Y != prev.Y && b.Y+b.Height != prev.Y+prev.Height
}

// dragTo is the panel's bounds as the user drags its edges from prev to
// b: as a window's once the user moved it this showing (freeDragRect),
// else with the edge it shows against staying (dragRect).
func (p *termPanel) dragTo(prev, b mygo.Rectangle) mygo.Rectangle {
	if p.moved {
		return freeDragRect(prev, b, p.wa)
	}
	return dragRect(prev, b, p.wa, p.pl)
}

// clampSize keeps px within lo% and hi% of wa, at least least, and never
// over wa.
func clampSize(px, wa, lo, hi, least int) int {
	return min(max(px, percentOf(wa, lo), least), percentOf(wa, hi), wa)
}

// sizeChanged gives the panel showing the size of Settings, where it
// shows, as it would show at that size: by the pointer where it was;
// where the user moved it, from its top left corner, kept in the work
// area.
func (p *termPanel) sizeChanged() {
	if !p.shown || p.wa.Width <= 0 {
		return
	}
	if p.moved && !p.sliding() {
		w, h := termSize(p.wa.Width, p.wa.Height, p.g.settings)
		p.place(keepIn(mygo.Rectangle{X: p.bounds.X, Y: p.bounds.Y, Width: w, Height: h}, p.wa))
		return
	}
	p.replace()
}

// positionChanged moves the panel showing to the position of Settings at
// once, with no motion, in the work area it shows in; At Pointer, its line
// typed on at the pointer where it is now (design.md 3.7). Hidden, it
// shows there next.
func (p *termPanel) positionChanged() {
	if !p.shown || p.wa.Width <= 0 {
		return
	}
	p.pos = p.g.settings.TermPosition()
	p.pointer, _, _ = sysPointer()
	p.replace()
}

// replace places the panel showing at p.pos, with the size of Settings,
// ending a move in progress where it would end.
func (p *termPanel) replace() {
	p.still = p.anim.Add(1)
	p.win.SetOpacity(1)
	w, h := termSize(p.wa.Width, p.wa.Height, p.g.settings)
	p.moved = false
	p.pl = termPlacement(p.pos, p.wa, w, h, p.pointer, p.typedAnchor(h))
	p.place(p.pl.rect)
	p.changed()
}

// typedAnchor is how far under the top of the panel, h high, the middle
// of the line typed on in the tab showing is (cursorAnchor), at
// settings.PositionPointer, where it shows at the pointer: the row of its
// cursor, else estimated.
func (p *termPanel) typedAnchor(h int) int {
	if p.pos != settings.PositionPointer {
		return 0
	}
	size := p.fontSize()
	s := p.current()
	capsules := false
	if s != nil {
		capsules = p.hasCapsules(s)
		if s.fontSize > 0 {
			size = s.fontSize
		}
	}
	bottom := p.look.padBottom
	if capsules {
		bottom = p.look.padCapsules
	}
	return cursorAnchor(h, p.look.font(size), max(p.scale, 1), p.look.padTop, bottom, sessionCursor(s))
}

// sessionCursor is the row of the cursor of the tab's terminal, 0 at the
// top of its screen, as the host's frames last said, the panel hidden as
// showing: where its program takes what is typed. -1 for a tab that tells
// none: not started yet, as a new tab or one of the host's not yet joined,
// running in Gocast, of which MyGo tells no cursor, or with the cursor
// hidden, as a program drawing its own. A test's says what it is told.
var sessionCursor = func(s *session) int {
	if s == nil || s.term == nil || s.conn == nil {
		return -1
	}
	if cur := s.conn.cursor(); cur.Known && cur.Visible {
		return cur.Row
	}
	return -1
}

// workAreaWidth is the width of the work area of the display the panel
// is on, else of the one under the mouse, where it would show.
func (p *termPanel) workAreaWidth() int {
	if p.shown && p.wa.Width > 0 {
		return p.wa.Width
	}
	_, wa, _ := sysPointer()
	return wa.Width
}

// sysPointer is where the pointer is, and the work area and scale of the
// display with it, which the floating terminal shows in; a fake in tests.
// GOCAST_POINTER=x,y puts the pointer there for it, for screenshots of
// the position at the pointer with the real one left alone.
var sysPointer = func() (mygo.Point, mygo.Rectangle, float64) {
	pt := mygo.Screen.CursorScreenPoint()
	if x, y, ok := strings.Cut(os.Getenv("GOCAST_POINTER"), ","); ok {
		if px, err := strconv.Atoi(x); err == nil {
			if py, err := strconv.Atoi(y); err == nil {
				pt = mygo.Point{X: px, Y: py}
			}
		}
	}
	d := mygo.Screen.DisplayNearestPoint(pt)
	return pt, d.WorkArea, d.ScaleFactor
}

// termSize is the panel's size in a work area of waW×waH for the
// percentages of the settings (design.md 3.2): no smaller than
// termMinWidth×termMinHeight, no larger than the work area.
func termSize(waW, waH int, st settings.Settings) (w, h int) {
	w, h = percentOf(waW, st.TermWidthOn(waW)), percentOf(waH, st.TermHeight())
	return min(max(w, termMinWidth), waW), min(max(h, termMinHeight), waH)
}

// percentOf is pct percent of n, rounded.
func percentOf(n, pct int) int { return int(math.Round(float64(n) * float64(pct) / 100)) }

// termPercent is px in percent of the work area's wa, rounded to the
// settings' step, within lo and hi.
func termPercent(px, wa, lo, hi int) int {
	return settings.SnapPercent(float64(px)*100/float64(wa), lo, hi)
}

// hide moves the panel back out to the side it came from as it fades out
// (fades it only, with Reduce Motion), its tabs and programs kept.
func (p *termPanel) hide() {
	p.commitRename(false)
	if !p.shown {
		return
	}
	p.shown = false
	p.menu = false
	p.armed = false
	p.cmdW = time.Time{}
	p.hints.cancel()
	p.syncVisible()
	p.changed()       // the tab bar moves the panel no more (sliding)
	if p.win == nil { // drawn in a test
		return
	}
	gen := p.anim.Add(1)
	done := func() {
		if p.anim.Load() == gen {
			p.win.Hide()
			p.win.SetOpacity(1)
		}
	}
	if mygo.Theme.Preferences().ReduceMotion {
		p.animate(gen, fadeOut, easeIn, func(t float64) { p.win.SetOpacity(1 - t) }, done)
		return
	}
	b := p.win.Bounds()
	to := exitTo(p.pl, b, p.wa) // no higher than AppKit lets it (see show)
	p.animate(gen, slideOut, easeIn, func(t float64) {
		p.win.SetOpacity(1 - t)
		p.win.SetPosition(b.X+int(math.Round(float64(to.X-b.X)*t)), b.Y+int(math.Round(float64(to.Y-b.Y)*t)))
	}, done)
}

// animate calls step with the eased progress, from 0 to 1, at each frame
// of a 120 Hz display for d, then done on the main thread, unless another
// animation started meanwhile.
func (p *termPanel) animate(gen int64, d time.Duration, ease func(float64) float64, step func(float64), done func()) {
	start := time.Now()
	go func() {
		tick := time.NewTicker(animationFrame)
		defer tick.Stop()
		for range tick.C {
			if p.anim.Load() != gen {
				return
			}
			t := min(1, float64(time.Since(start))/float64(d))
			p.stepIf(gen, func() { step(ease(t)) })
			if t >= 1 {
				break
			}
		}
		if done != nil {
			p.update(done)
		}
	}()
}

// stepIf runs step, a step of the slide gen, on the main thread, unless
// another slide or a placing started meanwhile (replace): a step that
// came late would move the panel from where that put it, as a user might.
func (p *termPanel) stepIf(gen int64, step func()) {
	runOnMain(func() {
		if p.anim.Load() == gen {
			step()
		}
	})
}

// runOnMain runs fn on the main thread and waits for it; a fake in tests.
var runOnMain = mygo.RunOnMain

// easeOut is design.md's cubic-bezier(0.2, 0.8, 0.2, 1); easeIn the
// standard ease-in, cubic-bezier(0.42, 0, 1, 1).
func easeOut(t float64) float64 { return cubicBezier(0.2, 0.8, 0.2, 1, t) }
func easeIn(t float64) float64  { return cubicBezier(0.42, 0, 1, 1, t) }

// cubicBezier is the CSS timing function through (x1, y1) and (x2, y2) at
// the time x.
func cubicBezier(x1, y1, x2, y2, x float64) float64 {
	if x <= 0 || x >= 1 {
		return min(max(x, 0), 1)
	}
	b := func(a, b, t float64) float64 { return 3*a*t*(1-t)*(1-t) + 3*b*t*t*(1-t) + t*t*t }
	lo, hi := 0.0, 1.0
	for range 40 { // bisect the parameter of x
		mid := (lo + hi) / 2
		if b(x1, x2, mid) < x {
			lo = mid
		} else {
			hi = mid
		}
	}
	return b(y1, y2, (lo+hi)/2)
}

// afterCommand is what the shell of the preset pr says and does once its
// command ends (design.md 3.6, copy.md 3).
func afterCommand(pr presets.Preset) presets.After {
	before, after, _ := strings.Cut(locales.TermEndedCode(presetTitle(pr), "\x00"), "\x00")
	return presets.After{
		Failed:  [2]string{before, after},
		Missing: locales.TermCommandMissing(commandName(pr.Command)),
		Ended:   presets.AfterTitle,
	}
}

// commandName is the first word of command, the one the shell did not
// find, as it says it: "pi" of "pi --continue".
func commandName(command string) string {
	if f := strings.Fields(command); len(f) > 0 {
		return f[0]
	}
	return ""
}

// workDir is the folder the preset pr starts in: its own, or the one
// chosen for it on this Mac, else the default folder of Settings (the home
// folder unset).
func (g *gocast) workDir(pr presets.Preset) string {
	if pr.HasDir() {
		return g.presetHere(pr).WorkDir()
	}
	return presets.Preset{Dir: g.settings.TerminalDir}.WorkDir()
}

// shortDir is workDir as the user reads it (~/Work).
func (g *gocast) shortDir(pr presets.Preset) string {
	if pr.HasDir() {
		return g.presetHere(pr).ShortDir()
	}
	return presets.ShortPath(g.settings.TerminalDir)
}

// isDir reports whether dir is a folder that is there; a fake in tests.
var isDir = func(dir string) bool {
	fi, err := os.Stat(dir)
	return err == nil && fi.IsDir()
}
