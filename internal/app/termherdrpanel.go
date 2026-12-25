package app

// termherdrpanel.go is the panel's side of herdr (termherdr.go), as the
// end of termrex.go is Rex's (design.md 4.4, copy.md 23): herdr's
// workspace followed as it changes there (syncHerdr), and what a tab of
// herdr's says while herdr can't be reached, in its first step: why,
// with Try Again and Open Settings; neither trying again by itself nor
// Copy Diagnostics yet, which design.md 4.4 leaves to the second.

import (
	"log"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"gocast/internal/settings"
	"gocast/internal/termhost"
	"gocast/locales"
)

// isHerdr reports whether h is herdr.
func (p *termPanel) isHerdr(h *termHost) bool { return h != nil && h == p.g.herdrHost }

// isHerdrTab reports whether the tab's terminals run in herdr.
func (p *termPanel) isHerdrTab(t *tab) bool {
	return t != nil && t.focus != nil && p.isHerdr(t.focus.host)
}

// watchHerdr follows a new connection to herdr (followHerdr). On the
// host's goroutine, its lock held.
func (p *termPanel) watchHerdr(c termBackend) {
	b, ok := c.(*herdrBackend)
	if !ok || p.win == nil {
		return
	}
	p.followHerdr(b.watch, p.win.Update)
}

// followHerdr follows a new connection to herdr, which watch watches:
// its workspace's changes (syncHerdr), and why its events stopped
// coming, herdr gone, which its tabs say after rexGrace, as Rex's, the
// next request connecting anew. It subscribes on a goroutine of its own,
// herdr taking as long as it takes to answer while the host's requests
// go on; on the main thread (update), what a connection before the last
// one says is let be.
func (p *termPanel) followHerdr(watch func(changed func(herdrView), lost func(error)) error, update func(func())) {
	gen := p.herdrGen.Add(1)
	current := func(fn func()) {
		update(func() {
			if p.herdrGen.Load() == gen {
				fn()
			}
		})
	}
	go func() {
		err := watch(func(v herdrView) {
			current(func() { p.syncHerdr(v) })
		}, func(err error) {
			current(func() {
				log.Printf("herdr: its events stopped: %v", err)
				p.herdrErr = err
				p.herdrDropped(false)
			})
		})
		if err != nil {
			log.Printf("herdr: following its events: %v", err)
		}
		update(p.closeHerdrAgain) // what herdr out of reach left open
	}()
}

// herdrClosing notes the pane id of the host h closing, if h is herdr
// (blockStore.closing), at once: whether or not the close reaches herdr,
// a view read before it did makes no tab of it.
func (p *termPanel) herdrClosing(h *termHost, id string) {
	if p.isHerdr(h) && p.g.herdrStore != nil {
		p.g.herdrStore.closing(id)
	}
}

// closeHerdrAgain closes again the panes closing, as Gocast connects to
// herdr: the close may not have reached it.
func (p *termPanel) closeHerdrAgain() {
	h, store := p.g.herdrHost, p.g.herdrStore
	if h == nil || store == nil {
		return
	}
	for _, id := range store.closingIDs() {
		p.request(h, "close", "", func(c termBackend) error { return c.CloseTerminal(id) })
	}
}

// herdrReplay follows the workspace's last view again, the panes the
// panel was making made: tabs made in herdr meanwhile, which waited, are
// tabs now; a pane just made that the view has already, come before its
// id did, is seen, and its tab knows its tab in herdr.
func (p *termPanel) herdrReplay() {
	v := p.herdrView
	if v == nil || p.g.herdrHost == nil {
		return
	}
	for _, t := range v.Tabs {
		for _, id := range t.Panes {
			if p.g.herdrStore != nil && p.g.herdrStore.isClosing(id) {
				continue
			}
			if !p.herdrSeen[id] || !slices.ContainsFunc(p.sessions(), func(s *session) bool { return s.host == p.g.herdrHost && s.id == id }) {
				p.syncHerdr(*v)
				return
			}
		}
	}
}

// herdrDropped notes herdr out of reach: the panel says so over herdr's
// tabs after rexGrace, as Rex's, or at once with now (there is nothing
// to keep showing).
func (p *termPanel) herdrDropped(now bool) {
	at := time.Now()
	if now {
		at = at.Add(-rexGrace)
	}
	if !p.herdrDown || at.Before(p.herdrDownAt) {
		p.herdrDown, p.herdrDownAt = true, at
	}
	if p.win != nil {
		p.win.Invalidate()
	}
}

// herdrUp notes herdr in reach again: once the panel said it wasn't, the
// pill says it is, for rexPillFor.
func (p *termPanel) herdrUp() {
	if !p.herdrDown {
		return
	}
	p.herdrDown = false
	p.herdrErr = nil
	if p.herdrSaid {
		p.herdrSaid = false
		p.herdrPill = time.Now().Add(rexPillFor)
	}
	if p.win != nil {
		p.win.Invalidate()
	}
}

// herdrWake asks for the frame that changes what the tab t shows of
// herdr: the grace over, the pill gone.
func (p *termPanel) herdrWake(t *tab, now time.Time) {
	c := ui.Current()
	if !p.isHerdrTab(t) {
		return
	}
	if p.herdrDown {
		if left := p.herdrDownAt.Add(rexGrace).Sub(now); left > 0 {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(left)
		}
	}
	if left := p.herdrPill.Sub(now); left > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(left)
	}
}

// herdrCovers reports whether the tab t shows that herdr can't be
// reached in place of its terminals (design.md 4.4): a tab of herdr's
// with a pane that could not start or come back, or every one of them
// once herdr was out of reach for rexGrace.
func (p *termPanel) herdrCovers(t *tab, now time.Time) bool {
	if !p.isHerdrTab(t) {
		return false
	}
	if slices.ContainsFunc(t.panes(), func(s *session) bool { return s.herdrOff }) {
		return true
	}
	return p.herdrDown && now.Sub(p.herdrDownAt) >= rexGrace
}

// herdrFailed follows a pane whose terminal could not start in herdr, or
// come back (restored): herdr is out of reach. Its tab says so; Try Again
// starts it (req) or attaches to it once herdr is back.
func (p *termPanel) herdrFailed(s *session, term *terminal.Terminal, conn *hostConn, req termhost.CreateRequest, restored bool, err error) {
	log.Printf("herdr: %v", err)
	p.herdrErr = err
	conn.fail()
	s.term, s.conn = nil, nil
	term.Close()
	s.herdrOff = true
	if !restored {
		s.herdrReq = &req
	}
	p.herdrDropped(true)
}

// herdrLost follows a pane whose stream ended without its terminal
// ending: attached again where herdr still has the pane, taken away
// where it doesn't, and, herdr out of reach, its tab says so. A stream
// that ended too often in a row (rexGiveUp) waits for Try Again.
func (p *termPanel) herdrLost(s *session) {
	old := s.term
	h, id := s.host, s.id
	if s.conn != nil {
		if st, ok := s.conn.stream().(interface{ takenOver() bool }); ok && st.takenOver() {
			p.herdrTakenOver(s)
			return
		}
	}
	if s.rexGiveUp(time.Now()) {
		log.Printf("herdr: the stream of %s ended %d times in a row", id, s.rexLosses)
		old.Close()
		s.term, s.conn = nil, nil
		s.herdrOff = true
		p.herdrDropped(true)
		return
	}
	h.run("", func() {
		now, err := herdrFind(h, id)
		p.win.Update(func() {
			if s.term != old || p.tabIndex(s) < 0 { // closed meanwhile
				return
			}
			old.Close()
			s.term, s.conn = nil, nil
			switch {
			case err != nil:
				log.Printf("herdr: %v", err)
				p.herdrErr = err
				s.herdrOff = true
				p.herdrDropped(true)
			case now != "":
				if now != s.id {
					p.herdrRenew(s, now) // herdr started again
				}
				p.run(s, termhost.CreateRequest{}, now, true)
			default:
				p.dropPane(s) // its pane closed meanwhile
			}
			p.win.Invalidate()
		})
	})
}

// herdrTakenOver follows a pane whose terminal another client took over:
// another Gocast's, herdr's own `terminal attach`. Taking it back by
// itself, it would take it from the other, which would take it back:
// its tab says the pane is off till Try Again takes it back (retryHerdr).
// herdr is in reach still: the other tabs go on.
func (p *termPanel) herdrTakenOver(s *session) {
	log.Printf("herdr: %s opened elsewhere", s.id)
	if s.term != nil {
		s.term.Close()
	}
	s.term, s.conn = nil, nil
	s.herdrOff, s.herdrTaken = true, true
	if p.win != nil {
		p.win.Invalidate()
	}
}

// herdrTakenTab reports whether a pane of the tab t is off as another
// client took its terminal (herdrTakenOver).
func (p *termPanel) herdrTakenTab(t *tab) bool {
	return t != nil && slices.ContainsFunc(t.panes(), func(s *session) bool { return s.herdrTaken })
}

// herdrFind is Gocast's id of the terminal of the pane of id in herdr
// (h): id, or the terminal that took its place in the pane, herdr
// started again (herdrStore.renew); "" for none, the pane closed.
func herdrFind(h *termHost, id string) (now string, err error) {
	err = h.do(false, func(c termBackend) error {
		list, _, err := c.List()
		for _, s := range list {
			switch {
			case s.ID == id:
				now = id
				return err
			case herdrPane(s.ID) == herdrPane(id):
				now = s.ID
			}
		}
		return err
	})
	return now, err
}

// herdrRenew has the pane s go on as the terminal id, which took the
// place of its own in its pane in herdr, herdr started again
// (herdrStore.renew): a plain terminal now, if it ran a preset's command,
// which herdr doesn't run again.
func (p *termPanel) herdrRenew(s *session, id string) {
	old := s.id
	log.Printf("herdr: %s goes on as %s", old, id)
	if p.herdrSeen[old] {
		delete(p.herdrSeen, old)
		p.herdrSeenID(id)
	}
	s.id = id
	if !s.plain() {
		s.done = true
	}
	if store := p.g.herdrStore; store != nil {
		s.host.run("meta "+old, func() { store.drop(old) })
	}
	p.saveMeta(s)
}

// herdrRenewAll has each pane of herdr's whose terminal the view v no
// longer has go on as the one that took its place in its pane, if any
// (herdrRenew).
func (p *termPanel) herdrRenewAll(v herdrView, h *termHost) {
	byPane := map[string]string{}
	for _, t := range v.Tabs {
		for _, id := range t.Panes {
			byPane[herdrPane(id)] = id
		}
	}
	had := map[string]bool{}
	for _, s := range p.sessions() {
		if s.host == h {
			had[s.id] = true
		}
	}
	for _, s := range p.sessions() {
		if s.host != h || s.id == "" {
			continue
		}
		if _, ok := v.tabOf(s.id); ok {
			continue
		}
		if id, ok := byPane[herdrPane(s.id)]; ok && !had[id] {
			had[id] = true
			p.herdrRenew(s, id)
		}
	}
}

// retryHerdr is Try Again (copy.md 23.2): herdr connected to again,
// started where it isn't running (it has no app the user could open),
// and the panes waiting for it started or attached again.
func (p *termPanel) retryHerdr() {
	h := p.g.herdrHost
	if h == nil || p.herdrTrying {
		return
	}
	p.herdrTrying = true
	h.run("retry", func() {
		err := h.do(true, func(c termBackend) error {
			b, ok := c.(*herdrBackend)
			if !ok {
				return nil
			}
			ctx, cancel := herdrCtx()
			defer cancel()
			// TODO(mygo 1.0): view reads ui.Current() itself in 1.0, where this call gave it a context taken elsewhere: call it while that window's view, handlers or effects run, or keep the context in a parameter of another type
			_, err := b.view()
			return err
		})
		p.onMain(func() {
			p.herdrTrying = false
			if err != nil {
				log.Printf("herdr: trying again: %v", err)
				p.herdrErr = err
				if p.win != nil {
					p.win.Invalidate()
				}
				return
			}
			p.herdrBack()
		})
	})
}

// herdrBack starts or attaches again the panes that waited for herdr,
// now in reach.
func (p *termPanel) herdrBack() {
	p.herdrUp()
	for _, s := range p.sessions() {
		if !p.isHerdr(s.host) || !s.herdrOff {
			continue
		}
		s.herdrOff, s.herdrTaken = false, false
		s.rexLosses = 0
		switch {
		case s.herdrReq != nil:
			req := *s.herdrReq
			s.herdrReq = nil
			p.run(s, req, "", true)
		case s.id != "":
			p.run(s, termhost.CreateRequest{}, s.id, true)
		default:
			s.pending = true
		}
	}
	if p.win != nil {
		p.win.Invalidate()
	}
}

// herdrEmpty says, in place of a tab's terminals, that herdr can't be
// reached, and why, with Try Again (↵) and Open Settings (design.md 4.4,
// copy.md 23.2): as Rex's, but that Gocast doesn't try again by itself,
// nor copies diagnostics, yet. A tab whose pane another client took
// over, herdr in reach, says so as its reason: Try Again takes it back.
func (p *termPanel) herdrEmpty(k tokens) {
	c := ui.Current()
	p.herdrSaid = true
	text := locales.TermHerdrUnreachable()
	reason := herdrReason(p.herdrErr)
	if !p.herdrDown && p.herdrTakenTab(p.currentTab()) {
		reason = locales.TermHerdrReasonTakenOver()
	}
	if !p.herdrAnnounced {
		p.herdrAnnounced = true
		c.Announce(strings.TrimSpace(text + " " + reason))
	}
	ui.Shortcut(0, ui.KeyEnter, func() {
		p.retryHerdr()
	})
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("herdr-unreachable")
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 24)).Children(func() {
		ui.Box().Style(style.Width(28), style.Height(28), style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, 12, 0)).Children(func() {
			sfsymbols.Symbol("exclamationmark.triangle").Size(28).Color(k.textOnGlass)
		})
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(13), style.TextColor(k.text), style.TextAlign(style.Center))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if reason != "" {
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(reason).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.TextAlign(style.Center), style.MaxLines(2), style.Margin(4, 0, 0, 0))
		}
		ui.Row().Style(style.Gap(8), style.Margin(16, 0, 0, 0)).Children(func() {
			clipButton(k, locales.TermRexRetry(), true, p.retryHerdr)
			clipButton(k, locales.TermRexOpenSettings(), false, p.openRexSettings)
		})
	})
}

// herdrPillShown reports whether 「已重新连上 herdr」 shows over the tab
// t.
func (p *termPanel) herdrPillShown(t *tab, now time.Time) bool {
	return p.isHerdrTab(t) && now.Before(p.herdrPill)
}

// herdrPillCapsule is 「已重新连上 herdr」, as rexPillCapsule.
func (p *termPanel) herdrPillCapsule(k tokens, card float32) {
	c := ui.Current()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, _ := c.Size()
	room := w - 2*termInset
	if card > 0 {
		room -= card + termInset
	}
	noticeCapsule(k, termInset, termInset, max(room, 160), notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.text, text: locales.TermHerdrReconnected()})
}

// tellHerdrActive keeps in the store which tab the user last had: one of
// herdr's, by its pane id, or "" for another backend's. Without
// connecting to herdr.
func (p *termPanel) tellHerdrActive(id string) {
	h, store := p.g.herdrHost, p.g.herdrStore
	if h == nil || store == nil || id == "" && !store.used() {
		return
	}
	h.run("herdr active", func() { store.setActive(id) })
}

// restoreHerdr brings back the tabs Gocast had in herdr, and those made
// in its workspace there, as restore the host's: when it had some, or
// herdr is chosen, starting herdr where it isn't running (it outlives
// Gocast, but not a restart of the Mac). With herdr out of reach, the
// tabs the store keeps, which say so once shown.
func (p *termPanel) restoreHerdr() {
	h, store := p.g.herdrHost, p.g.herdrStore
	if h == nil || store == nil || !store.used() && p.g.settings.TermBackend() != settings.BackendHerdr {
		p.herdrReady = true
		return
	}
	h.run("", func() {
		var list []termhost.Session
		var active string
		err := h.do(true, func(c termBackend) error {
			var err error
			list, active, err = c.List()
			return err
		})
		if err != nil {
			list, active = store.stored()
		}
		p.win.Update(func() {
			p.herdrReady = true
			if err != nil {
				log.Printf("herdr: restoring: %v", err)
				p.herdrErr = err
				if len(list) > 0 {
					p.herdrDropped(true)
				}
			}
			if len(list) > 0 {
				p.addRestored(h, list, active)
			}
			if err == nil {
				for _, s := range p.sessions() {
					if s.host == h && s.id != "" {
						p.herdrSeenID(s.id)
					}
				}
			}
			if v := p.herdrView; v != nil {
				p.syncHerdr(*v) // what changed meanwhile
			}
			p.win.Invalidate()
		})
	})
}

func (p *termPanel) herdrSeenID(id string) {
	if p.herdrSeen == nil {
		p.herdrSeen = map[string]bool{}
	}
	p.herdrSeen[id] = true
}

// syncHerdr follows the workspace's view v in the panel (herdr's own
// client's changes too), as syncRex Rex's: a pane closed goes from its
// tab; a pane of a tab the panel shows is a pane of that tab, one of a
// tab it doesn't a tab at the end; each tab of herdr's split as herdr
// splits it, and called by its label there. A pane seen once and gone is
// gone; one not yet seen may be one the panel is making (herdrPending),
// or restoring (herdrReady), and waits; one the user closed
// (blockStore.closing) is gone, whatever the view. A preset's pane whose
// command ended (herdrTab.Ended) is a plain terminal now.
func (p *termPanel) syncHerdr(v herdrView) {
	h := p.g.herdrHost
	if h == nil {
		return
	}
	p.herdrView = &v
	store := p.g.herdrStore
	if store != nil {
		store.settle(v)
	}
	p.herdrRenewAll(v, h)
	tabOf := map[string]herdrTab{}
	for _, t := range v.Tabs {
		for _, id := range t.Panes {
			tabOf[id] = t
		}
	}
	changed := false
	for _, s := range p.sessions() {
		if s.host != h || s.id == "" {
			continue
		}
		if _, ok := tabOf[s.id]; ok {
			p.herdrSeenID(s.id)
		} else if p.herdrSeen[s.id] {
			delete(p.herdrSeen, s.id)
			p.rexGone(s)
			changed = true
		}
	}
	extra := map[*tab][]*session{}
	if p.herdrPending == 0 && p.herdrReady {
		have := map[string]*session{}
		for _, s := range p.sessions() {
			if s.host == h && s.id != "" {
				have[s.id] = s
			}
		}
		for _, ht := range v.Tabs {
			var t *tab
			for _, id := range ht.Panes {
				if s := have[id]; s != nil {
					t = s.tab
				}
			}
			for _, id := range ht.Panes {
				if have[id] != nil || store != nil && store.isClosing(id) {
					continue
				}
				p.keys++
				s := &session{host: h, id: id, key: p.keys, restored: true, fontSize: p.fontSize()}
				p.herdrSeenID(id)
				changed = true
				if t == nil {
					t = newTabOf(p.keys, s)
					t.seq = p.nextSeq()
					p.tabs = append(p.tabs, t)
					if len(p.tabs) == 1 {
						p.active = 0
						p.g.updateTray()
					}
				} else {
					extra[t] = append(extra[t], s)
				}
				have[id] = s
				if p.shown {
					s.restored = false
					p.run(s, termhost.CreateRequest{}, s.id, true)
				}
				p.saveMeta(s)
			}
		}
	}
	for _, t := range p.tabs {
		if !p.isHerdrTab(t) {
			continue
		}
		var ht herdrTab
		found := false
		for _, s := range t.panes() {
			if x, ok := tabOf[s.id]; ok {
				ht, found = x, true
			}
		}
		if !found {
			continue
		}
		t.rexWindow, t.rexLabel = ht.ID, ht.Label
		if t.rexLabelSet == "" && store != nil {
			t.rexLabelSet = store.label(ht.ID)
		}
		alone := ""
		if len(ht.Panes) == 1 {
			alone = ht.Panes[0]
		}
		if p.relayTab(t, ht.Split, alone, ht.Focused, extra[t]) {
			changed = true
		}
		for _, s := range t.panes() {
			if ht.Ended[s.id] && !s.plain() && !s.done {
				s.done = true
				p.saveMeta(s)
				changed = true
			}
		}
	}
	if changed && p.win != nil {
		p.win.Invalidate()
	}
}
