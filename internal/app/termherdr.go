package app

// termherdr.go runs the floating terminal's tabs in herdr (package
// herdr), as Settings › 悬浮终端 › 终端运行在 has it (design.md 4.4,
// copy.md 23): a tab is a tab of the workspace "Gocast" in herdr's
// session "Gocast" (a dev build's another: herdrSessionFor), each of its
// panes a pane of herdr's, split as herdr splits them. herdr keeps no
// meta of Gocast's, so Gocast keeps it, by pane, in a file of its own
// (herdrStore), as it does Rex's.
//
// herdr has no app to open: Gocast starts the session's server in the
// background as a tab first needs it (herdr.Server.Ensure), and leaves
// it running as it quits, as it does its own terminal host. Tabs, splits
// and labels changed in herdr (its own client attached to the session)
// come to the panel as they change (syncHerdr, termherdrpanel.go).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/transfer"

	"gocast/internal/herdr"
	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/termhost"
	"gocast/locales"
)

const (
	// herdrTimeout bounds a request to herdr.
	herdrTimeout = 10 * time.Second
	// herdrStartTimeout bounds starting its server, which herdr gives
	// 10 seconds itself.
	herdrStartTimeout = 15 * time.Second
	// herdrUnknownSeq places the tabs made in herdr, which Gocast never
	// placed, after its tabs.
	herdrUnknownSeq = 1 << 30
	// herdrStoreName is the file of the meta Gocast keeps of herdr's
	// panes, in the terminal host's folder; herdrLogName the file of
	// what the server Gocast starts says.
	herdrStoreName = "herdr-tabs.json"
	herdrLogName   = "herdr-server.log"
	// herdrWorkspace is the label of the workspace of Gocast's tabs.
	herdrWorkspace = "Gocast"
	// herdrSyncDelay gathers herdr's events that come together into one
	// read of the workspace.
	herdrSyncDelay = 50 * time.Millisecond
)

// --- What Gocast keeps of herdr's panes ---

// herdrStore is the meta Gocast keeps of its panes in herdr (blockStore),
// which follows the workspace's view; its labels are its tabs'.
type herdrStore struct{ *blockStore }

// loadHerdrStore reads the store of the file path, empty when there is
// none or it can't be read.
func loadHerdrStore(path string) *herdrStore { return &herdrStore{loadBlockStore(path, "herdr")} }

// settle forgets the panes closing that the view v no longer has: closed;
// the meta of a pane that has another terminal now kept as its new
// terminal's (renew). A view of no workspace, not found, says nothing of
// the panes.
func (s *herdrStore) settle(v herdrView) {
	if v.Workspace == "" {
		return
	}
	s.renew(v)
	s.settleWhere(func(id string) bool {
		_, ok := v.tabOf(id)
		return !ok
	})
}

// renew keeps the meta of each pane of v that had another terminal as
// that of its new one: herdr's server started again (Gocast's tabs in
// herdr outlive Gocast, not a restart of the Mac) brings back its panes,
// the same, each with a new shell, a new terminal (herdrID). A preset's
// pane is a plain terminal now: its command is not run again.
func (s *herdrStore) renew(v herdrView) {
	ids := s.ids()
	if len(ids) == 0 {
		return
	}
	for _, t := range v.Tabs {
		for _, id := range t.Panes {
			if old := herdrRenewed(id, ids, v); old != "" {
				s.moveTerminal(old, id, herdrRenewMeta)
			}
		}
	}
}

// herdrRenewed is Gocast's id among ids of the pane of id, of another
// terminal that the view v no longer has: the terminal id took the place
// of; "" for none.
func herdrRenewed(id string, ids []string, v herdrView) string {
	for _, old := range ids {
		if old != id && herdrPane(old) == herdrPane(id) {
			if _, ok := v.tabOf(old); !ok {
				return old
			}
		}
	}
	return ""
}

// herdrRenewMeta is the meta of a pane renewed: a preset's is done.
func herdrRenewMeta(raw json.RawMessage) json.RawMessage {
	m := readMeta(raw)
	if m.Preset == nil || m.Done {
		return raw
	}
	m.Done = true
	b, err := json.Marshal(m)
	if err != nil {
		return raw
	}
	return b
}

// keep forgets every pane but those of v, and the labels of its tabs
// gone; the panes closing it no longer has (settle). A view of no
// workspace, not found, forgets nothing: Gocast's panes are gone, or
// herdr's workspace out of sight; once Gocast makes another, they are
// forgotten (herdrBackend.newTab).
func (s *herdrStore) keep(v herdrView) {
	if v.Workspace == "" {
		return
	}
	s.settle(v)
	panes, tabs := map[string]bool{}, map[string]bool{}
	for _, t := range v.Tabs {
		tabs[t.ID] = true
		for _, id := range t.Panes {
			panes[id] = true
		}
	}
	s.keepOnly(panes, tabs)
}

// --- herdr's workspace ---

// herdrView is the workspace "Gocast" as herdr has it: its tabs, in
// their order; none before Gocast made it, or once its last tab closed,
// which closes it.
type herdrView struct {
	Workspace string
	Tabs      []herdrTab
}

// herdrTab is a tab of the workspace: its panes, by Gocast's id of each
// (herdrID), in its layout's order, split as Split has it (nil for one
// alone), Focused focused; Ended, those whose program set the title
// presets.AfterTitle, a preset's command ended (herdr's stream passes on
// no title: herdr.Pane.TerminalTitle); and its label, "" where herdr
// shows its number.
type herdrTab struct {
	ID      string
	Label   string
	Panes   []string
	Ended   map[string]bool
	Split   *splitMeta
	Focused string
}

// tabOf is the tab of the pane id.
func (v herdrView) tabOf(id string) (herdrTab, bool) {
	for _, t := range v.Tabs {
		if slices.Contains(t.Panes, id) {
			return t, true
		}
	}
	return herdrTab{}, false
}

// herdrID is Gocast's id of herdr's pane p: its ID and its terminal's,
// so that the pane herdr brings back in its place as its server starts
// again (a new shell, as herdr restores its sessions) is not taken for
// the terminal it was.
func herdrID(p herdr.Pane) string { return p.ID + "/" + p.TerminalID }

// herdrPane is herdr's ID of the pane of Gocast's id.
func herdrPane(id string) string {
	pane, _, _ := strings.Cut(id, "/")
	return pane
}

// workspace is the workspace of Gocast's tabs in the session, which the
// store keeps (herdrWorkspaceOf), "" for none.
func (b *herdrBackend) workspace(ctx context.Context) (string, error) {
	wss, err := b.c.Workspaces(ctx)
	if err != nil {
		return "", err
	}
	ws := herdrWorkspaceOf(wss, b.store.workspace())
	if ws != "" {
		b.store.setWorkspace(ws)
	}
	return ws, nil
}

// herdrWorkspaceOf is the workspace of Gocast's tabs among wss: the one
// Gocast made, known by its ID, kept, whatever the user labels it in
// herdr; else, a Gocast before it kept none, the one labeled "Gocast"; ""
// for none.
func herdrWorkspaceOf(wss []herdr.Workspace, kept string) string {
	if kept != "" {
		if i := slices.IndexFunc(wss, func(w herdr.Workspace) bool { return w.ID == kept }); i >= 0 {
			return wss[i].ID
		}
	}
	if i := slices.IndexFunc(wss, func(w herdr.Workspace) bool { return w.Label == herdrWorkspace }); i >= 0 {
		return wss[i].ID
	}
	return ""
}

// readHerdrView reads the workspace ws of the server of c, none for "".
func readHerdrView(ctx context.Context, c *herdr.Client, ws string) (herdrView, error) {
	if ws == "" {
		return herdrView{}, nil
	}
	tabs, err := c.Tabs(ctx, ws)
	var panes []herdr.Pane
	if err == nil {
		panes, err = c.Panes(ctx, ws)
	}
	if herdr.IsNotFound(err) {
		return herdrView{}, nil // closed meanwhile
	}
	if err != nil {
		return herdrView{}, err
	}
	byTab := map[string][]herdr.Pane{}
	for _, p := range panes {
		byTab[p.TabID] = append(byTab[p.TabID], p)
	}
	v := herdrView{Workspace: ws}
	for _, t := range tabs {
		ps := byTab[t.ID]
		if len(ps) == 0 {
			continue
		}
		ht := herdrTab{ID: t.ID, Label: herdrTabLabel(t), Ended: map[string]bool{}, Focused: herdrID(ps[0])}
		ids := map[string]string{} // herdr's IDs, Gocast's
		for _, p := range ps {
			ids[p.ID] = herdrID(p)
			if p.TerminalTitle == presets.AfterTitle {
				ht.Ended[herdrID(p)] = true
			}
			ht.Panes = append(ht.Panes, herdrID(p))
		}
		if len(ps) > 1 {
			l, err := c.TabLayout(ctx, t.ID)
			switch {
			case herdr.IsNotFound(err):
				continue // closed meanwhile
			case err != nil:
				return herdrView{}, err
			}
			ht.Split = herdrLayout(l, ids)
			if f, ok := ids[l.FocusedPaneID]; ok {
				ht.Focused = f
			}
			if ht.Split != nil {
				// In the layout's order; any it lacks after.
				order := splitLeaves(ht.Split.Root)
				ht.Panes = append(order, slices.DeleteFunc(ht.Panes, func(id string) bool { return slices.Contains(order, id) })...)
			}
		}
		v.Tabs = append(v.Tabs, ht)
	}
	return v, nil
}

// herdrTabLabel is the label of the tab t the user or Gocast gave it, ""
// for herdr's own, its number.
func herdrTabLabel(t herdr.Tab) string {
	if t.Label == strconv.Itoa(t.Number) {
		return ""
	}
	return t.Label
}

// herdrLayout is the layout l as a split tree, its panes by Gocast's id
// (ids, by herdr's); nil for a pane alone.
func herdrLayout(l herdr.Layout, ids map[string]string) *splitMeta {
	var node func(n *herdr.LayoutNode) *nodeMeta
	node = func(n *herdr.LayoutNode) *nodeMeta {
		switch {
		case n == nil:
			return nil
		case n.Type != "split":
			return &nodeMeta{ID: ids[n.PaneID]}
		}
		dir := "right"
		if n.Direction == "down" {
			dir = "down"
		}
		return &nodeMeta{Dir: dir, Ratio: float32(n.Ratio), A: node(n.First), B: node(n.Second)}
	}
	root := node(&l.Root)
	if root == nil || root.A == nil || root.B == nil {
		return nil
	}
	return &splitMeta{Rev: 1, Root: root, Focus: ids[l.FocusedPaneID]}
}

// splitLeaves are the terminals of the tree n, left to right and top to
// bottom.
func splitLeaves(n *nodeMeta) []string {
	switch {
	case n == nil:
		return nil
	case n.A == nil && n.B == nil:
		if n.ID == "" {
			return nil
		}
		return []string{n.ID}
	}
	return append(splitLeaves(n.A), splitLeaves(n.B)...)
}

// herdrSessions are the panes of the view v as the host lists its
// terminals, but those closing: each tab's in its layout's order, a tab
// of more than one split as herdr has it, its place among the tabs the
// one store keeps (the tabs made in herdr, which have none, after the
// others), the meta store keeps for each; done once the store says so,
// or the preset's command ended meanwhile (herdrTab.Ended).
func herdrSessions(v herdrView, store *herdrStore) []termhost.Session {
	var out []termhost.Session
	for i, t := range v.Tabs {
		ids := slices.DeleteFunc(slices.Clone(t.Panes), store.isClosing)
		if len(ids) == 0 {
			continue
		}
		seq := 0
		for _, id := range ids {
			seq = max(seq, readMeta(store.meta(id)).Seq)
		}
		if seq == 0 {
			seq = herdrUnknownSeq + i
		}
		for _, id := range ids {
			m := readMeta(store.meta(id))
			m.Seq, m.Tab, m.Split = seq, "", nil
			if len(ids) > 1 {
				m.Tab, m.Split = t.ID, t.Split
			}
			done := m.Done || m.Preset != nil && t.Ended[id]
			raw, _ := json.Marshal(m)
			out = append(out, termhost.Session{ID: id, Meta: raw, Done: done})
		}
	}
	return out
}

// --- herdr as a backend ---

// sysHerdrServer is the server of herdr's session, which writes what it
// says to logPath as Gocast starts it: the user's herdr's
// (herdr.DefaultServer). A fake in tests.
var sysHerdrServer = func(session, logPath string) (*herdr.Server, error) {
	srv, err := herdr.DefaultServer()
	if err != nil {
		return nil, err
	}
	srv.Session, srv.Log = session, logPath
	return srv, nil
}

// sysHerdrTestConnect connects to herdr as the floating terminal of g
// does, starting its server where none runs, and closes the connection,
// as Settings tries each time herdr is chosen or it comes to the front,
// off the main thread: nil, or why it failed. A fake in tests.
var sysHerdrTestConnect = func(g *gocast) error {
	if g.herdrHost == nil || g.herdrHost.backend == nil {
		return herdr.ErrNotInstalled
	}
	c, err := g.herdrHost.backend("", true)
	if err != nil {
		return err
	}
	return c.Close()
}

// herdrSessionFor is the session of herdr's that the Gocast whose
// terminal host's folder is hostDir runs its tabs in: "Gocast" for the
// installed app, whose folder is Gocast's own, dir; another, named after
// its folder, for a dev or unbundled build (termHostDir), which must
// leave the installed app's tabs alone. herdr takes ASCII letters,
// digits, '.', '_' and '-' in a session's name.
func herdrSessionFor(hostDir, dir string) string {
	if filepath.Clean(hostDir) == filepath.Clean(dir) {
		return herdr.SessionName
	}
	return herdr.SessionName + "-" + strings.Map(func(r rune) rune {
		if r == '.' || r == '_' || r == '-' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, filepath.Base(hostDir))
}

// newHerdrHost is herdr as the floating terminal's backend, its tabs in
// the session session, their meta in store; its server started as a tab
// first needs it, what it says going to logPath.
func newHerdrHost(store *herdrStore, session, logPath string) *termHost {
	h := newTermHost("")
	h.backend = func(_ string, spawn bool) (termBackend, error) {
		return connectHerdr(store, session, logPath, spawn)
	}
	return h
}

// herdrBackend is the workspace "Gocast" of herdr's session as a
// termBackend: its terminals are its panes, each in a tab of its own (a
// tab) or beside another (a split).
type herdrBackend struct {
	srv   *herdr.Server
	c     *herdr.Client
	store *herdrStore
	gone  atomic.Bool // herdr went away: the next request connects anew

	mu     sync.Mutex
	keys   map[int]string  // the panes' keys (newPlace.Key) and their terminals
	ended  map[string]bool // the panes an event said ended (herdrTab.Ended)
	sub    *herdr.Subscription
	closed bool // Close: a subscription made since ends at once
}

// connectHerdr connects to herdr's session session, its server started
// with spawn when none runs; without, none running is an error that
// herdrNotRunning tells.
func connectHerdr(store *herdrStore, session, logPath string, spawn bool) (termBackend, error) {
	srv, err := sysHerdrServer(session, logPath)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), herdrStartTimeout)
	defer cancel()
	if spawn {
		_, err = srv.Ensure(ctx)
	} else {
		_, err = srv.Ping(ctx)
	}
	if err != nil {
		return nil, err
	}
	return &herdrBackend{srv: srv, c: srv.Client(), store: store, keys: map[int]string{}, ended: map[string]bool{}}, nil
}

// herdrNotRunning reports whether err is herdr's server not running: no
// one listens on its socket.
func herdrNotRunning(err error) bool {
	return errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.ENOENT)
}

func herdrCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), herdrTimeout)
}

// check notes herdr gone where err says so (herdr.KindLost): the next
// request connects anew. A request that never reached it, no server
// listening, is errTermLost too, which the host makes again with the new
// connection, which starts herdr if it may.
func (b *herdrBackend) check(err error) error {
	if err == nil || herdr.Classify(err) != herdr.KindLost {
		return err
	}
	b.gone.Store(true)
	if herdrNotRunning(err) {
		return fmt.Errorf("%w: %w", errTermLost, err)
	}
	return err
}

// view reads the workspace, its panes ended as their titles say now, or
// said as an event told (watch): herdr may tell a title that came and
// went only then.
func (b *herdrBackend) view(ctx context.Context) (herdrView, error) {
	ws, err := b.workspace(ctx)
	if err != nil {
		return herdrView{}, b.check(err)
	}
	v, err := readHerdrView(ctx, b.c, ws)
	if err != nil {
		return v, b.check(err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	have := map[string]bool{}
	for _, t := range v.Tabs {
		for _, id := range t.Panes {
			have[id] = true
			if b.ended[id] {
				t.Ended[id] = true
			}
		}
	}
	maps.DeleteFunc(b.ended, func(id string, _ bool) bool { return !have[id] })
	return v, nil
}

// noteEnded notes the pane of the event ev ended, as its title says.
func (b *herdrBackend) noteEnded(ev herdr.Event) {
	p, ok := herdr.PaneOf(ev)
	if !ok || p.TerminalID == "" || p.TerminalTitle != presets.AfterTitle {
		return
	}
	b.mu.Lock()
	b.ended[herdrID(p)] = true
	b.mu.Unlock()
}

func (b *herdrBackend) List() ([]termhost.Session, string, error) {
	ctx, cancel := herdrCtx()
	defer cancel()
	v, err := b.view(ctx)
	if err != nil {
		return nil, "", err
	}
	b.store.keep(v)
	list := herdrSessions(v, b.store)
	active := b.store.active()
	if !slices.ContainsFunc(list, func(s termhost.Session) bool { return s.ID == active }) {
		active = ""
	}
	return list, active, nil
}

func (b *herdrBackend) Create(req termhost.CreateRequest, at newPlace) (string, error) {
	ctx, cancel := herdrCtx()
	defer cancel()
	anchor := at.Anchor
	b.mu.Lock()
	if anchor == "" && at.AnchorKey != 0 {
		anchor = b.keys[at.AnchorKey]
	}
	b.mu.Unlock()
	var p herdr.Pane
	var err error
	if from := append([]string{anchor}, at.Others...); slices.ContainsFunc(from, func(id string) bool { return id != "" }) {
		p, err = b.split(ctx, req, from, at.Down)
	} else {
		// A tab, or the first of its panes made: the one it splits, not
		// made yet, splits it in turn.
		p, err = b.newTab(ctx, req, at.Label)
	}
	if err != nil {
		return "", b.check(err)
	}
	id := herdrID(p)
	b.mu.Lock()
	b.keys[at.Key] = id
	b.mu.Unlock()
	b.store.setMeta(id, req.Meta)
	return id, nil
}

// errHerdrSplitGone is a split whose tab herdr closed meanwhile, its
// panes with it: the split is not a tab.
var errHerdrSplitGone = fmt.Errorf("%w: the panes split went meanwhile", herdr.ErrNoPane)

// split makes the pane req asks for beside the first of the panes from
// (Gocast's ids) herdr still has, under it with down: the pane the user
// split, or, gone meanwhile, another of its tab. None left, it fails
// (errHerdrSplitGone).
func (b *herdrBackend) split(ctx context.Context, req termhost.CreateRequest, from []string, down bool) (herdr.Pane, error) {
	for _, id := range from {
		if id == "" {
			continue
		}
		p, err := b.c.Split(ctx, herdrPane(id), down, herdrNewPane(req, ""))
		if !herdr.IsNotFound(err) {
			return p, err
		}
	}
	return herdr.Pane{}, errHerdrSplitGone
}

// newTab makes a tab labeled label at the end of the workspace, which it
// makes first where there is none (herdr closes it with its last tab),
// with the pane req asks for, which it returns: a preset's command as
// the terminal host runs it, in a layout of that one pane, as herdr runs
// a command nowhere else; else herdr's shell. In req's folder, with its
// environment.
func (b *herdrBackend) newTab(ctx context.Context, req termhost.CreateRequest, label string) (herdr.Pane, error) {
	ws, err := b.workspace(ctx)
	if err != nil {
		return herdr.Pane{}, err
	}
	np := herdrNewPane(req, label)
	var tab herdr.Tab
	var p herdr.Pane
	switch {
	case ws == "":
		// The tab a workspace comes with is the new one, or makes way
		// for the preset's.
		var w herdr.Workspace
		w, tab, p, err = b.c.CreateWorkspace(ctx, herdrWorkspace, np)
		ws = w.ID
		if err == nil {
			// The panes of the workspace gone are forgotten.
			b.store.keep(herdrView{Workspace: ws})
			b.store.setWorkspace(ws)
		}
	case len(req.Argv) == 0:
		tab, p, err = b.c.CreateTab(ctx, ws, np)
	}
	if err != nil {
		return herdr.Pane{}, err
	}
	if len(req.Argv) > 0 {
		node := herdr.LayoutNode{Type: "pane", Cwd: req.Dir, Command: req.Argv, Env: np.Env}
		var l herdr.Layout
		if tab.ID != "" {
			l, err = b.c.ReplaceLayout(ctx, tab.ID, label, node)
		} else {
			l, err = b.c.ApplyLayout(ctx, ws, label, node)
		}
		if err != nil {
			return herdr.Pane{}, err
		}
		tab.ID, tab.Label = l.TabID, label
		if p, err = b.c.Pane(ctx, l.Root.FirstPane()); err != nil {
			return herdr.Pane{}, err
		}
	}
	if label != "" {
		b.store.setLabel(tab.ID, label)
		if tab.Label != label { // a workspace's tab comes with herdr's
			if err := b.c.RenameTab(ctx, tab.ID, label); err != nil {
				log.Printf("herdr: labeling a tab: %v", err)
			}
		}
	}
	return p, nil
}

// herdrNewPane is the pane req asks for, labeled label: in its folder,
// with its environment.
func herdrNewPane(req termhost.CreateRequest, label string) herdr.NewPane {
	np := herdr.NewPane{Cwd: req.Dir, Label: label}
	for _, kv := range req.Env {
		if k, v, ok := strings.Cut(kv, "="); ok && k != "" {
			if np.Env == nil {
				np.Env = map[string]string{}
			}
			np.Env[k] = v
		}
	}
	return np
}

// pane is herdr's pane of Gocast's id, which must still be the terminal
// it was (herdrID): otherwise ErrNoPane, a *herdrMoved.
func (b *herdrBackend) pane(ctx context.Context, id string) (herdr.Pane, error) {
	p, err := b.c.Pane(ctx, herdrPane(id))
	if err == nil && herdrID(p) != id {
		err = &herdrMoved{id: herdrID(p)}
	}
	return p, err
}

// herdrMoved is the error of a pane that has another terminal now, id
// (herdrStore.renew): it is ErrNoPane, the terminal asked for gone, but
// the tab may go on with the pane's new one.
type herdrMoved struct{ id string }

func (e *herdrMoved) Error() string {
	return fmt.Sprintf("herdr: %s is another terminal now", herdrPane(e.id))
}

func (e *herdrMoved) Unwrap() error { return herdr.ErrNoPane }

// herdrRenewedID is the id of the terminal that took the place of id's,
// of the same pane, from err (herdrMoved); "" for none.
func herdrRenewedID(err error) string {
	var m *herdrMoved
	if errors.As(err, &m) {
		return m.id
	}
	return ""
}

// CloseTerminal closes the pane id, closing till a view no longer has it
// (blockStore.closing): herdr out of reach, it closes once Gocast is
// back.
func (b *herdrBackend) CloseTerminal(id string) error {
	ctx, cancel := herdrCtx()
	defer cancel()
	b.store.closing(id)
	b.mu.Lock()
	maps.DeleteFunc(b.keys, func(_ int, pane string) bool { return pane == id })
	b.mu.Unlock()
	_, err := b.pane(ctx, id)
	if err == nil {
		err = b.c.ClosePane(ctx, herdrPane(id))
	}
	if err != nil && !herdr.IsNotFound(err) {
		return b.check(err)
	}
	return nil
}

// CloseAll closes the workspace "Gocast", with its tabs; herdr's server
// goes on, with the session's other workspaces, if any.
func (b *herdrBackend) CloseAll() error {
	ctx, cancel := herdrCtx()
	defer cancel()
	ws, err := b.workspace(ctx)
	if err != nil {
		return b.check(err)
	}
	b.store.clear()
	b.mu.Lock()
	clear(b.keys)
	b.mu.Unlock()
	if ws == "" {
		return nil
	}
	if err := b.c.CloseWorkspace(ctx, ws); err != nil && !herdr.IsNotFound(err) {
		return b.check(err)
	}
	return nil
}

func (b *herdrBackend) SetMeta(id string, meta json.RawMessage) error {
	b.store.setMeta(id, meta)
	return nil
}

func (b *herdrBackend) SetActive(id string) error {
	b.store.setActive(id)
	return nil
}

// Attach attaches to the pane's terminal, taking it from a client that
// has it (another Gocast's, herdr's own `terminal attach`).
func (b *herdrBackend) Attach(id string) (termStream, error) {
	ctx, cancel := herdrCtx()
	defer cancel()
	if _, err := b.pane(ctx, id); err != nil {
		return nil, b.check(err)
	}
	st, err := b.srv.Attach(ctx, herdrPane(id), herdr.StreamOptions{Takeover: true})
	if err != nil {
		return nil, b.check(err)
	}
	return newHerdrStream(b.c, st), nil
}

func (b *herdrBackend) Lost() bool { return b.gone.Load() }

// Close ends the subscription to herdr's events: its panes go on.
func (b *herdrBackend) Close() error {
	b.mu.Lock()
	sub := b.sub
	b.sub, b.closed = nil, true
	b.mu.Unlock()
	if sub != nil {
		return sub.Close()
	}
	return nil
}

// labelWindow labels the tab as Gocast names its tab (labelTab).
func (b *herdrBackend) labelWindow(tab, label string) error {
	ctx, cancel := herdrCtx()
	defer cancel()
	b.store.setLabel(tab, label)
	return b.check(b.c.RenameTab(ctx, tab, label))
}

// setWindowName labels the tab name, the user's name of its tab: not
// kept as Gocast's label, so that Gocast never labels it over.
func (b *herdrBackend) setWindowName(tab, name string) error {
	ctx, cancel := herdrCtx()
	defer cancel()
	return b.check(b.c.RenameTab(ctx, tab, name))
}

// watch follows herdr's events: changed gets the workspace's view, read
// once at once and again as events come, herdrSyncDelay after the first
// of those that come together; lost, why the events stopped coming,
// herdr gone. Both on a goroutine of their own. The backend closed
// meanwhile, it follows none.
func (b *herdrBackend) watch(changed func(herdrView), lost func(error)) error {
	ctx, cancel := herdrCtx()
	defer cancel()
	kick := make(chan struct{}, 1)
	sub, err := b.c.Subscribe(ctx, herdr.SyncEvents, func(ev herdr.Event) {
		b.noteEnded(ev)
		select {
		case kick <- struct{}{}:
		default:
		}
	})
	if err != nil {
		return b.check(err)
	}
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return sub.Close()
	}
	b.sub = sub
	b.mu.Unlock()
	read := func() {
		ctx, cancel := herdrCtx()
		defer cancel()
		if v, err := b.view(ctx); err == nil {
			changed(v)
		}
	}
	go func() {
		read() // what changed before the subscription
		for {
			select {
			case <-sub.Done():
				if err := sub.Err(); err != nil {
					b.gone.Store(true)
					lost(err)
				}
				return
			case <-kick:
				time.Sleep(herdrSyncDelay)
				select {
				case <-kick:
				default:
				}
				read()
			}
		}
	}()
	return nil
}

// --- A pane's stream ---

// herdrStream is a pane's terminal (herdr.Stream) as a termStream, which
// keeps a copy of the screen it feeds for the 「herdr」 badge, as Rex's
// (cornerTracker). herdr takes no colors (it answers programs' color
// queries itself) and keeps no hidden panes apart: UseTheme and
// SetVisible do nothing.
type herdrStream struct {
	st   *herdr.Stream
	c    *herdr.Client
	once sync.Once

	scr *rex.Screen
	cornerTracker
}

func newHerdrStream(c *herdr.Client, st *herdr.Stream) *herdrStream {
	h := &herdrStream{st: st, c: c}
	if scr, err := rex.NewScreen(); err == nil {
		h.scr = scr
		h.cornerTracker.of = scr
	} else {
		log.Printf("herdr: no copy of the screen: %v", err)
	}
	return h
}

// Read reads what the terminal shows, which its copy of the screen takes
// too.
func (h *herdrStream) Read(p []byte) (int, error) {
	n, err := h.st.Read(p)
	if n > 0 && h.scr != nil {
		h.scr.Write(p[:n])
		h.recheck()
	}
	return n, err
}

// Bind binds resize, which resizes the copy of the screen too.
func (h *herdrStream) Bind(resize func(cols, rows int)) {
	if h.scr == nil {
		h.st.Bind(resize)
		return
	}
	h.st.Bind(func(cols, rows int) {
		resize(cols, rows)
		h.scr.Resize(cols, rows)
		h.recheck()
	})
}

func (h *herdrStream) Close() error {
	err := h.st.Close()
	h.once.Do(func() {
		if h.scr != nil {
			h.scr.Close()
		}
	})
	return err
}

func (h *herdrStream) Write(p []byte) (int, error)    { return h.st.Write(p) }
func (h *herdrStream) UseTheme(*terminal.Theme) error { return nil }
func (h *herdrStream) SetVisible(bool)                {}
func (h *herdrStream) Scroll(up bool, rows int)       { _ = h.st.Scroll(up, rows) }
func (h *herdrStream) ResizePixels(cols, rows, cw, ch int) error {
	return h.st.Resize(cols, rows, cw, ch)
}

// Paste pastes d's text, bracketed if the program asks: herdr takes text
// alone, and no more than a MiB of it at once (the view types a larger
// paste).
func (h *herdrStream) Paste(d transfer.Data) bool {
	b, err := d.Read(transfer.Text)
	if err != nil || len(b) == 0 {
		return false
	}
	return h.st.Paste(string(b)) == nil
}

// Clear has herdr clear the pane's screen and scrollback, off the main
// thread.
func (h *herdrStream) Clear() bool {
	pane := h.st.Pane()
	go func() {
		ctx, cancel := herdrCtx()
		defer cancel()
		if err := h.c.ClearPane(ctx, pane); err != nil {
			log.Printf("herdr: clearing %s: %v", pane, err)
		}
	}()
	return true
}

// takenOver reports whether the stream ended as another client took the
// terminal over (herdrTakenOver).
func (h *herdrStream) takenOver() bool {
	end, _ := h.st.Ended()
	return end == herdr.EndTakenOver
}

// Ended: the pane's terminal ended, as its program ended or the user
// closed it anywhere, ends the pane (herdr tells no exit code); the
// stream lost, or taken by another client, herdr went away from it.
func (h *herdrStream) Ended() (exited bool, code int, lost bool) {
	switch end, _ := h.st.Ended(); end {
	case herdr.EndExited:
		return true, 0, false
	case herdr.EndLost, herdr.EndTakenOver:
		return false, 0, true
	}
	return false, 0, false
}

// scrollStream is a termStream whose scrollback is at the other end,
// which the wheel scrolls (herdrStream).
type scrollStream interface {
	Scroll(up bool, rows int)
}

// herdrReason is the sentence that says why herdr can't be reached
// (copy.md 23.2), "" with no failure known.
func herdrReason(err error) string {
	if err == nil {
		return ""
	}
	switch herdr.Classify(err) {
	case herdr.KindNotInstalled:
		return locales.TermHerdrReasonNotFound()
	case herdr.KindStart:
		return locales.TermHerdrReasonStart()
	case herdr.KindVersion:
		return locales.TermHerdrReasonVersion()
	case herdr.KindTimeout:
		return locales.TermHerdrReasonTimeout()
	case herdr.KindLost:
		return locales.TermHerdrReasonLost()
	}
	return locales.TermRexReasonOther(firstLines(err.Error(), 1))
}

// herdrAfterCommand is what the shell of the preset pr says and does
// once its command ends in herdr: as in Gocast, but that it failed
// without its exit code, which herdr's tabs show none of (copy.md 23.4).
func herdrAfterCommand(pr presets.Preset) presets.After {
	a := afterCommand(pr)
	a.Failed, a.NoCode = [2]string{locales.TermEnded(presetTitle(pr)), ""}, true
	return a
}
