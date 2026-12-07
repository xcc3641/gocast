package app

// termrex.go runs the floating terminal's tabs in Rex (package rex), as
// Settings › 悬浮终端 › 终端运行在 has it (design.md 4.4, copy.md 21): a
// tab is a window of the session "Gocast" (a dev build's another:
// rexSessionFor), each of its panes a terminal block, split as Rex
// splits them. Rex keeps no meta of Gocast's, so
// Gocast keeps it, by block, in a file of its own (rexStore): the panes'
// presets, folders and font sizes, and the tabs' places among the tabs of
// both backends (tabMeta.Seq), which a Gocast started again merges.
//
// Windows, splits and labels changed in Rex.app come to the panel as
// they change (syncRex): a window made there is a tab at the end, one
// closed there goes. Gocast never starts Rex: while it can't be reached
// the panel says so over Rex's tabs (rexEmpty).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo/plugins/sfsymbols"
	"github.com/egoist/mygo/plugins/terminal"
	"github.com/egoist/mygo/style"
	"github.com/egoist/mygo/transfer"
	"github.com/egoist/mygo/ui"

	"gocast/internal/presets"
	"gocast/internal/rex"
	"gocast/internal/settings"
	"gocast/internal/termhost"
	"gocast/locales"
)

const (
	// rexTimeout bounds a request to Rex.
	rexTimeout = 10 * time.Second
	// rexGrace is how long the panel keeps the last frame of Rex's tabs
	// while Rex is out of reach, before it says so (design.md 4.4): a
	// blip of the connection shows nothing.
	rexGrace = 3 * time.Second
	// rexPillFor is how long 「已重新连上 Rex」 shows (copy.md 21.3).
	rexPillFor = 4 * time.Second
	// rexUnknownSeq places the windows made in Rex.app, which Gocast
	// never placed, after its tabs.
	rexUnknownSeq = 1 << 30
	// rexStoreName is the file of the meta Gocast keeps of Rex's blocks,
	// in the terminal host's folder.
	rexStoreName = "rex-tabs.json"
)

// --- What Gocast keeps of Rex's blocks ---

// rexStore is the meta Gocast keeps of its blocks in Rex, by block, as
// the terminal host keeps its terminals' (tabMeta), in a file: safe for
// the host's goroutine and the main thread.
type rexStore struct {
	path string

	mu sync.Mutex
	st rexState
}

type rexState struct {
	Meta map[string]json.RawMessage `json:"meta,omitempty"`
	// Labels are the labels Gocast gave its windows, by window: one Rex
	// shows otherwise is the user's, which the tab shows.
	Labels map[string]string `json:"labels,omitempty"`
	// Active is the block the user last had, "" when the tab last shown
	// was one of the terminal host's.
	Active string `json:"active,omitempty"`
	// Closing are the blocks the user closed that the session's view
	// still had when last read: the close may not have reached Rex (out
	// of reach then), and is made again as Gocast connects; till a view
	// no longer has them, they make no tabs.
	Closing map[string]bool `json:"closing,omitempty"`
}

// loadRexStore reads the store of the file path, empty when there is
// none or it can't be read.
func loadRexStore(path string) *rexStore {
	s := &rexStore{path: path}
	if b, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(b, &s.st); err != nil {
			log.Printf("rex: %s: %v", path, err)
		}
	}
	return s
}

// save writes the store, its lock held.
func (s *rexStore) save() {
	if s.path == "" {
		return
	}
	b, err := json.Marshal(s.st)
	if err == nil {
		tmp := s.path + ".tmp"
		if err = os.WriteFile(tmp, b, 0o600); err == nil {
			err = os.Rename(tmp, s.path)
		}
	}
	if err != nil {
		log.Printf("rex: saving %s: %v", filepath.Base(s.path), err)
	}
}

// used reports whether the store keeps a block: Gocast had tabs in Rex.
func (s *rexStore) used() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.st.Meta) > 0
}

func (s *rexStore) meta(id string) json.RawMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Meta[id]
}

func (s *rexStore) setMeta(id string, meta json.RawMessage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Meta == nil {
		s.st.Meta = map[string]json.RawMessage{}
	}
	s.st.Meta[id] = meta
	s.save()
}

func (s *rexStore) active() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Active
}

// activeBlock is the block the user last had, if the store still keeps
// it: "" when the tab last shown was one of the terminal host's.
func (s *rexStore) activeBlock() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Meta[s.st.Active]; !ok {
		return ""
	}
	return s.st.Active
}

func (s *rexStore) setActive(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Active != id {
		s.st.Active = id
		s.save()
	}
}

func (s *rexStore) label(win string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Labels[win]
}

func (s *rexStore) setLabel(win, label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Labels == nil {
		s.st.Labels = map[string]string{}
	}
	s.st.Labels[win] = label
	s.save()
}

// drop forgets the block id.
func (s *rexStore) drop(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.st.Meta[id]; ok {
		delete(s.st.Meta, id)
		s.save()
	}
}

// closing forgets the block id, which the user closed, and notes it
// closing till a view no longer has it (settle).
func (s *rexStore) closing(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.st.Closing == nil {
		s.st.Closing = map[string]bool{}
	}
	delete(s.st.Meta, id)
	s.st.Closing[id] = true
	s.save()
}

// isClosing reports whether the block id is closing.
func (s *rexStore) isClosing(id string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.st.Closing[id]
}

// closingIDs are the blocks closing, to close again.
func (s *rexStore) closingIDs() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Sorted(maps.Keys(s.st.Closing))
}

// settle forgets the blocks closing that the view v no longer has: closed.
func (s *rexStore) settle(v rex.View) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.st.Closing) == 0 {
		return
	}
	n := len(s.st.Closing)
	maps.DeleteFunc(s.st.Closing, func(id string, _ bool) bool {
		_, ok := v.WindowOf(id)
		return !ok
	})
	if len(s.st.Closing) != n {
		s.save()
	}
}

// keep forgets every block but those of view, and the labels of its
// windows gone; the blocks closing it no longer has (settle).
func (s *rexStore) keep(v rex.View) {
	s.settle(v)
	blocks, wins := map[string]bool{}, map[string]bool{}
	for _, w := range v.Windows {
		wins[w.ID] = true
		for _, b := range w.Blocks() {
			blocks[b.ID] = true
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	n := len(s.st.Meta) + len(s.st.Labels)
	maps.DeleteFunc(s.st.Meta, func(id string, _ json.RawMessage) bool { return !blocks[id] })
	maps.DeleteFunc(s.st.Labels, func(id string, _ string) bool { return !wins[id] })
	if len(s.st.Meta)+len(s.st.Labels) != n {
		s.save()
	}
}

// clear forgets every block, but those closing.
func (s *rexStore) clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.st = rexState{Closing: s.st.Closing}
	s.save()
}

// stored are the blocks the store keeps, as the host would list them, in
// their tabs' order: what Gocast shows of them while Rex is out of reach.
func (s *rexStore) stored() (list []termhost.Session, active string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	type entry struct {
		id  string
		seq int
		raw json.RawMessage
	}
	var es []entry
	for id, raw := range s.st.Meta {
		es = append(es, entry{id, readMeta(raw).Seq, raw})
	}
	slices.SortFunc(es, func(a, b entry) int {
		if a.seq != b.seq {
			return a.seq - b.seq
		}
		return strings.Compare(a.id, b.id)
	})
	for _, e := range es {
		list = append(list, termhost.Session{ID: e.id, Meta: e.raw})
	}
	return list, s.st.Active
}

// --- Rex as a backend ---

// sysRexConnect connects to the user's Rex server, never starting it
// (copy.md 21: Gocast does not open Rex); rex.EnvSocket points it at
// another. A fake in tests.
var sysRexConnect = func(ctx context.Context) (*rex.Client, error) {
	return rex.Connect(ctx, rex.SocketPath(), rex.Options{Info: rex.ClientInfo{
		Kind: "app", Platform: "macos", Name: "Gocast", Version: appVersion(), Label: "Gocast",
	}})
}

// rexTestTimeout bounds Settings' test connection to Rex.
const rexTestTimeout = 3 * time.Second

// sysRexTestConnect connects to Rex as the floating terminal does, and
// closes the connection, as Settings tries each time Rex is chosen or it
// comes to the front, off the main thread: nil, or why it failed (a
// rex.ConnError). A fake in tests.
var sysRexTestConnect = func() error {
	ctx, cancel := context.WithTimeout(context.Background(), rexTestTimeout)
	defer cancel()
	c, err := sysRexConnect(ctx)
	if err != nil {
		return rex.Wrap(rex.StepConnect, err)
	}
	if v := c.ServerVersion(); v != "" {
		rexKnownVersion.Store(v)
	}
	c.Close()
	return nil
}

// newRexHost is Rex as the floating terminal's backend, its tabs in the
// session labeled label (rexSessionFor), their meta in store. Connected
// to when first needed.
func newRexHost(store *rexStore, label string) *termHost {
	h := newTermHost("")
	h.backend = func(string, bool) (termBackend, error) { return connectRex(store, label) }
	return h
}

// rexSessionFor is the session of Rex's that the Gocast whose terminal
// host's folder is hostDir runs its tabs in: "Gocast" for the installed
// app, whose folder is Gocast's own, dir; another, named after its
// folder, for a dev or unbundled build (termHostDir), which must leave
// the installed app's tabs alone, as it does its terminal host's.
func rexSessionFor(hostDir, dir string) string {
	if filepath.Clean(hostDir) == filepath.Clean(dir) {
		return rex.SessionLabel
	}
	return rex.SessionLabel + " (" + filepath.Base(hostDir) + ")"
}

// rexBackend is the session "Gocast" of Rex's server as a termBackend:
// its terminals are its terminal blocks, made in windows of their own (a
// tab) or beside a block (a split).
type rexBackend struct {
	c     *rex.Client
	s     *rex.Session
	store *rexStore
	gone  atomic.Bool // the session was destroyed: a new connection makes it anew

	mu   sync.Mutex
	keys map[int]string // the panes' keys (newPlace.Key) and their blocks
}

// connectRex connects to Rex's server and its session labeled label,
// made if there is none.
func connectRex(store *rexStore, label string) (termBackend, error) {
	ctx, cancel := context.WithTimeout(context.Background(), rexTimeout)
	defer cancel()
	c, err := sysRexConnect(ctx)
	if err != nil {
		return nil, rex.Wrap(rex.StepConnect, err)
	}
	if v := c.ServerVersion(); v != "" {
		rexKnownVersion.Store(v)
	}
	s, err := c.EnsureSession(ctx, label)
	if err != nil {
		c.Close()
		return nil, rex.Wrap(rex.StepAttach, err)
	}
	return &rexBackend{c: c, s: s, store: store, keys: map[int]string{}}, nil
}

func rexCtx() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), rexTimeout)
}

func (b *rexBackend) List() ([]termhost.Session, string, error) {
	ctx, cancel := rexCtx()
	defer cancel()
	v, err := b.s.View(ctx)
	if err != nil {
		return nil, "", err
	}
	b.store.keep(v)
	list := rexSessions(v, b.store, func(id string) bool {
		title, err := b.s.Title(ctx, id)
		return err == nil && title == presets.AfterTitle
	})
	active := b.store.active()
	if !slices.ContainsFunc(list, func(s termhost.Session) bool { return s.ID == active }) {
		active = ""
	}
	return list, active, nil
}

func (b *rexBackend) Create(req termhost.CreateRequest, at newPlace) (string, error) {
	ctx, cancel := rexCtx()
	defer cancel()
	sh := rexShell(req, at.Label)
	anchor := at.Anchor
	b.mu.Lock()
	if anchor == "" && at.AnchorKey != 0 {
		anchor = b.keys[at.AnchorKey]
	}
	b.mu.Unlock()
	var id string
	var err error
	if anchor != "" {
		id, err = b.s.Split(ctx, anchor, !at.Down, false, 0, sh, true)
	}
	if anchor == "" || rex.IsNotFound(err) { // a tab, or the pane it split went meanwhile
		var win string
		if win, id, err = b.s.NewWindow(ctx, at.Label, sh, true); err == nil && at.Label != "" {
			b.store.setLabel(win, at.Label)
		}
	}
	if err != nil {
		return "", err
	}
	if id == "" {
		return "", errors.New("rex: no block made")
	}
	b.mu.Lock()
	b.keys[at.Key] = id
	b.mu.Unlock()
	b.store.setMeta(id, req.Meta)
	return id, nil
}

// CloseTerminal closes the block id, closing till a view no longer has
// it (rexStore.closing): Rex out of reach, it closes once Gocast is back.
func (b *rexBackend) CloseTerminal(id string) error {
	ctx, cancel := rexCtx()
	defer cancel()
	b.store.closing(id)
	b.mu.Lock()
	maps.DeleteFunc(b.keys, func(_ int, block string) bool { return block == id })
	b.mu.Unlock()
	if err := b.s.CloseBlock(ctx, id); err != nil && !rex.IsNotFound(err) {
		return err
	}
	return nil
}

// CloseAll closes the session's windows; the session stays, empty.
func (b *rexBackend) CloseAll() error {
	ctx, cancel := rexCtx()
	defer cancel()
	v, err := b.s.View(ctx)
	if err != nil {
		return err
	}
	b.store.clear()
	b.mu.Lock()
	clear(b.keys)
	b.mu.Unlock()
	for _, w := range v.Windows {
		if err := b.s.CloseWindow(ctx, w.ID); err != nil && !rex.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func (b *rexBackend) SetMeta(id string, meta json.RawMessage) error {
	b.store.setMeta(id, meta)
	return nil
}

func (b *rexBackend) SetActive(id string) error {
	b.store.setActive(id)
	return nil
}

func (b *rexBackend) Attach(id string) (termStream, error) {
	ctx, cancel := rexCtx()
	defer cancel()
	st, err := b.s.Attach(ctx, id, rex.StreamOptions{})
	if err != nil {
		return nil, rex.Wrap(rex.StepData, err)
	}
	return newRexStream(b.s, st), nil
}

func (b *rexBackend) Lost() bool { return b.gone.Load() || b.c.Lost() }

func (b *rexBackend) Close() error { return b.c.Close() }

// labelWindow labels the window as Gocast names its tab.
func (b *rexBackend) labelWindow(win, label string) error {
	ctx, cancel := rexCtx()
	defer cancel()
	b.store.setLabel(win, label)
	return b.s.SetWindowLabel(ctx, win, label)
}

// rexShell is the terminal block that starts what req asks, labeled
// label: a preset's command, as the terminal host runs it (Argv, through
// the user's shell, with presets.After: its exit code said in the dim
// line, then a plain shell in its folder), with its environment through
// env(1), as Rex passes none; a plain terminal, Rex's login shell. The
// block closes as its program ends, as a tab does.
func rexShell(req termhost.CreateRequest, label string) rex.Shell {
	sh := rex.Shell{Dir: req.Dir, Label: label, CloseOnExit: true}
	argv := req.Argv
	if len(argv) == 0 && len(req.Env) > 0 {
		argv = []string{presets.UserShell(), "-l"}
	}
	if len(req.Env) > 0 {
		argv = append(append([]string{"/usr/bin/env"}, req.Env...), argv...)
	}
	if len(argv) > 0 {
		sh.Command, sh.Direct = argv, true
	}
	if req.Cols > 0 && req.Rows > 0 {
		sh.Size = rex.Size{Cols: req.Cols, Rows: req.Rows, CellWidth: req.CellW, CellHeight: req.CellH}
	}
	return sh
}

// rexSessions are the terminal blocks of the view v as the host lists
// its terminals, but those closing: each window's in its layout's order, a window of more
// than one a tab split as Rex has it, its place among the tabs the one
// store keeps (Rex.app's windows, which have none, after the others), the
// meta store keeps for each; done once the store says so, or ended, the
// preset's command ended meanwhile (its title presets.AfterTitle).
func rexSessions(v rex.View, store *rexStore, ended func(id string) bool) []termhost.Session {
	var out []termhost.Session
	for i, w := range v.Windows {
		blocks := slices.DeleteFunc(rexTerminals(w), func(b rex.Block) bool { return store.isClosing(b.ID) })
		if len(blocks) == 0 {
			continue
		}
		seq := 0
		for _, b := range blocks {
			seq = max(seq, readMeta(store.meta(b.ID)).Seq)
		}
		if seq == 0 {
			seq = rexUnknownSeq + i
		}
		split := rexLayout(w)
		for _, b := range blocks {
			m := readMeta(store.meta(b.ID))
			m.Seq, m.Tab, m.Split = seq, "", nil
			if len(blocks) > 1 {
				m.Tab, m.Split = w.ID, split
			}
			done := m.Done
			if !done && m.Preset != nil && ended != nil && ended(b.ID) {
				done = true
			}
			raw, _ := json.Marshal(m)
			out = append(out, termhost.Session{ID: b.ID, Meta: raw, Title: b.Label, Done: done})
		}
	}
	return out
}

// rexTerminals are the window's terminal blocks, in its layout's order.
func rexTerminals(w rex.Window) []rex.Block {
	var out []rex.Block
	for _, b := range w.Blocks() {
		if b.Flavor == rex.ShellFlavor {
			out = append(out, b)
		}
	}
	return out
}

// rexLayout is the window's layout as a split tree: the tiled layer's,
// then each floating block to the right; nil for a block alone.
func rexLayout(w rex.Window) *splitMeta {
	var node func(n *rex.Node) *nodeMeta
	node = func(n *rex.Node) *nodeMeta {
		if n.Split == nil {
			return &nodeMeta{ID: n.BlockID}
		}
		dir := "down"
		if n.Split.Direction == "horizontal" {
			dir = "right"
		}
		return &nodeMeta{Dir: dir, Ratio: float32(n.Split.Ratio), A: node(&n.Split.Before), B: node(&n.Split.After)}
	}
	var root *nodeMeta
	for _, l := range w.Layers {
		if l.Kind == "tiled" && l.Layout != nil {
			root = node(l.Layout)
		}
	}
	for _, l := range w.Layers {
		if l.Kind == "tiled" {
			continue
		}
		for _, b := range l.Blocks {
			leaf := &nodeMeta{ID: b.ID}
			if root == nil {
				root = leaf
				continue
			}
			root = &nodeMeta{Dir: "right", A: root, B: leaf}
		}
	}
	if root == nil || root.A == nil && root.B == nil {
		return nil
	}
	return &splitMeta{Rev: 1, Root: root, Focus: w.FocusedBlockID}
}

// rexWindowLabel is the label of the window the user gave it in Rex.app,
// or Gocast, "" for Rex's own ("Window" and the end of its ID).
func rexWindowLabel(w rex.Window) string {
	if len(w.ID) >= 8 && w.Label == "Window "+w.ID[len(w.ID)-8:] {
		return ""
	}
	return w.Label
}

// --- A block's stream ---

// rexStream is a block's stream as a termStream. What it asks of Rex
// besides typing (the size, the colors, the block's ownership, clearing)
// goes on a goroutine of its own, off the main thread, the last of each
// kind.
type rexStream struct {
	st   *rex.Stream
	sess *rex.Session
	wake chan struct{}
	done chan struct{}

	mu    sync.Mutex
	size  *rex.Size
	theme *rex.Theme
	own   bool
	clear bool
	once  sync.Once

	// scr is a copy of the screen of the terminal it feeds, nil without
	// libghostty-vt; which tells whether the 「Rex」 badge covers text
	// (corner).
	scr *rex.Screen
	cornerTracker
}

func newRexStream(sess *rex.Session, st *rex.Stream) *rexStream {
	r := &rexStream{st: st, sess: sess, wake: make(chan struct{}, 1), done: make(chan struct{})}
	if scr, err := rex.NewScreen(); err == nil {
		r.scr = scr
		r.cornerTracker.of = scr
	} else {
		log.Printf("rex: no copy of the screen: %v", err)
	}
	go r.loop()
	return r
}

func (r *rexStream) kick() {
	select {
	case r.wake <- struct{}{}:
	default:
	}
}

func (r *rexStream) loop() {
	for {
		select {
		case <-r.done:
			return
		case <-r.wake:
		}
		r.mu.Lock()
		size, theme, own, clear := r.size, r.theme, r.own, r.clear
		r.size, r.theme, r.own, r.clear = nil, nil, false, false
		r.mu.Unlock()
		ctx, cancel := rexCtx()
		block := r.st.BlockID()
		if own {
			// Its size and colors are the panel's, which shows it now.
			if err := r.sess.Own(ctx, true, block); err != nil {
				log.Printf("rex: owning %s: %v", block, err)
			}
		}
		if theme != nil {
			_ = r.sess.SetTheme(ctx, block, *theme)
		}
		if size != nil {
			_ = r.st.Resize(*size)
		}
		if clear {
			_ = r.sess.Clear(ctx, block)
		}
		cancel()
	}
}

// Read reads what the terminal shows, which its copy of the screen takes
// too.
func (r *rexStream) Read(p []byte) (int, error) {
	n, err := r.st.Read(p)
	if n > 0 && r.scr != nil {
		r.scr.Write(p[:n])
		r.recheck()
	}
	return n, err
}

// Bind binds resize, which resizes the copy of the screen too.
func (r *rexStream) Bind(resize func(cols, rows int)) {
	if r.scr == nil {
		r.st.Bind(resize)
		return
	}
	r.st.Bind(func(cols, rows int) {
		resize(cols, rows)
		r.scr.Resize(cols, rows)
		r.recheck()
	})
}

func (r *rexStream) Close() error {
	r.once.Do(func() {
		close(r.done)
		if r.scr != nil {
			r.scr.Close()
		}
	})
	return r.st.Close()
}

func (r *rexStream) Write(p []byte) (int, error)          { return r.st.Write(p) }
func (r *rexStream) set(f func())                         { r.mu.Lock(); f(); r.mu.Unlock(); r.kick() }
func (r *rexStream) SetVisible(visible bool)              { r.set(func() { r.own = r.own || visible }) }
func (r *rexStream) Clear() bool                          { r.set(func() { r.clear = true }); return true }
func (r *rexStream) UseTheme(theme *terminal.Theme) error { return r.useTheme(theme) }

func (r *rexStream) ResizePixels(cols, rows, cellWidth, cellHeight int) error {
	r.set(func() { r.size = &rex.Size{Cols: cols, Rows: rows, CellWidth: cellWidth, CellHeight: cellHeight} })
	return nil
}

func (r *rexStream) useTheme(theme *terminal.Theme) error {
	if theme != nil {
		t := rexTheme(theme)
		r.set(func() { r.theme = &t })
	}
	return nil
}

// Paste pastes d's text, bracketed if the program asks: Rex takes text
// alone.
func (r *rexStream) Paste(d transfer.Data) bool {
	b, err := d.Read(transfer.Text)
	if err != nil || len(b) == 0 {
		return false
	}
	return r.st.Paste(string(b)) == nil
}

// Ended: the block closed, as its program ended or the user closed it
// anywhere, ends the pane; the stream ended otherwise, Rex went away.
func (r *rexStream) Ended() (exited bool, code int, lost bool) {
	ex, code, blockClosed, _, _ := r.st.Ended()
	if blockClosed {
		return true, code, false
	}
	return ex, code, !ex
}

// rexTheme is the view's colors as Rex takes them.
func rexTheme(t *terminal.Theme) rex.Theme {
	hex := func(c style.Color) string { return fmt.Sprintf("#%02x%02x%02x", c.R, c.G, c.B) }
	th := rex.Theme{Foreground: hex(t.Foreground)}
	if t.Background.A > 0 {
		th.Background = hex(t.Background)
		lum := 0.2126*float64(t.Background.R) + 0.7152*float64(t.Background.G) + 0.0722*float64(t.Background.B)
		th.Scheme = "light"
		if lum < 128 {
			th.Scheme = "dark"
		}
	}
	if t.Cursor.A > 0 {
		th.Cursor = hex(t.Cursor)
	}
	for i, c := range t.Palette {
		if c.A > 0 {
			th.Palette = append(th.Palette, fmt.Sprintf("%d=%s", i, hex(c)))
		}
	}
	return th
}

// --- The panel's side ---

// isRex reports whether h is Rex.
func (p *termPanel) isRex(h *termHost) bool { return h != nil && h == p.g.rexHost }

// isRexTab reports whether the tab's terminals run in Rex.
func (p *termPanel) isRexTab(t *tab) bool { return t != nil && t.focus != nil && p.isRex(t.focus.host) }

// placeOf is where the pane s's terminal goes in Rex (newPlace): beside
// the pane it was split from (else another of its tab's), or a window of
// its own.
func (p *termPanel) placeOf(s *session) newPlace {
	at := newPlace{Key: s.key, Label: s.title()}
	t := s.tab
	if t == nil || !t.isSplit() {
		return at
	}
	from := s.splitFrom
	if from == nil || from == s || t.leaf(from) == nil {
		from = nil
		for _, o := range t.panes() {
			if o != s && (from == nil || from.id == "" && o.id != "") {
				from = o
			}
		}
	}
	if from != nil {
		at.Anchor, at.AnchorKey, at.Down = from.id, from.key, s.splitDown
	}
	return at
}

// watchRex follows the session of a new connection to Rex: its changes
// (syncRex), and whether Rex can be reached. On the host's goroutine.
func (p *termPanel) watchRex(c termBackend) {
	b, ok := c.(*rexBackend)
	if !ok || p.win == nil {
		return
	}
	b.s.Watch(func(ch rex.Change) {
		if ch.Destroyed {
			b.gone.Store(true)
		}
		p.win.Update(func() { p.rexChanged(ch) })
	})
	p.win.Update(p.closeRexAgain) // what Rex out of reach left open
	go func() {
		ctx, cancel := rexCtx()
		defer cancel()
		if v, err := b.s.View(ctx); err == nil {
			p.win.Update(func() { p.rexChanged(rex.Change{View: &v}) })
		}
	}()
}

// rexChanged follows a change of Rex's: the connection dropped, back, or
// given up; the session's view changed.
func (p *termPanel) rexChanged(ch rex.Change) {
	switch ch.Event.Type {
	case rex.EventDropped, rex.EventLost:
		if ch.Event.Type == rex.EventLost || !p.rexDown {
			p.noteRexErr(rex.StepConnect, &rex.ConnError{Step: rex.StepConnect, Kind: rex.KindLost, Err: rex.ErrLost})
		}
		p.rexDropped(false)
	case rex.EventRejoined:
		p.rexUp()
		p.closeRexAgain()
	}
	switch {
	case ch.Destroyed:
		p.syncRex(rex.View{})
	case ch.View != nil:
		p.syncRex(*ch.View)
	}
}

// rexClosing notes the block id of the host h closing, if h is Rex's
// (rexStore.closing), at once: whether or not the close reaches Rex, a
// view read before it did makes no tab of it.
func (p *termPanel) rexClosing(h *termHost, id string) {
	if p.isRex(h) && p.g.rexStore != nil {
		p.g.rexStore.closing(id)
	}
}

// closeRexAgain closes again the blocks closing, as Gocast connects to
// Rex, or Rex is back: the close may not have reached it.
func (p *termPanel) closeRexAgain() {
	h, store := p.g.rexHost, p.g.rexStore
	if h == nil || store == nil {
		return
	}
	for _, id := range store.closingIDs() {
		p.request(h, "close", "", func(c termBackend) error { return c.CloseTerminal(id) })
	}
}

// rexReplay follows the session's last view again, the blocks the panel
// was making made: windows made in Rex.app meanwhile, which waited, are
// tabs now; a block just made that the view has already, come before its
// id did, is seen, and its tab knows its window (which a rename labels)
// and is laid out as it is, without another change of Rex's.
func (p *termPanel) rexReplay() {
	v := p.rexView
	if v == nil || p.g.rexHost == nil {
		return
	}
	for _, w := range v.Windows {
		for _, b := range rexTerminals(w) {
			if p.g.rexStore != nil && p.g.rexStore.isClosing(b.ID) {
				continue
			}
			if !p.rexSeen[b.ID] || !slices.ContainsFunc(p.sessions(), func(s *session) bool { return s.host == p.g.rexHost && s.id == b.ID }) {
				p.syncRex(*v)
				return
			}
		}
	}
}

// rexDropped notes Rex out of reach: the panel says so over Rex's tabs
// after rexGrace, or at once with now (there is nothing to keep showing).
func (p *termPanel) rexDropped(now bool) {
	at := time.Now()
	if now {
		at = at.Add(-rexGrace)
	}
	if !p.rexDown || at.Before(p.rexDownAt) {
		p.rexDown, p.rexDownAt = true, at
	}
	p.rexSchedule()
	if p.win != nil {
		p.win.Invalidate()
	}
}

// rexUp notes Rex in reach again: once the panel said it wasn't, the pill
// says it is, for rexPillFor.
func (p *termPanel) rexUp() {
	if !p.rexDown {
		return
	}
	p.rexDown = false
	p.rexSchedule() // stops, unless a pane still waits
	if p.rexSaid {
		p.rexSaid = false
		p.rexPill = time.Now().Add(rexPillFor)
	}
	if p.win != nil {
		p.win.Invalidate()
	}
}

// rexWake asks for the frame that changes what the tab t shows of Rex:
// the grace over, the pill gone.
func (p *termPanel) rexWake(t *tab, now time.Time) {
	c := ui.Current()
	if !p.isRexTab(t) {
		return
	}
	if p.rexDown {
		if left := p.rexDownAt.Add(rexGrace).Sub(now); left > 0 {
			// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
			c.After(left)
		}
	}
	if left := p.rexPill.Sub(now); left > 0 {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(left)
	}
}

// rexCovers reports whether the tab t shows that Rex can't be reached in
// place of its terminals (design.md 4.4): a tab of Rex's with a pane that
// could not start or come back, or every one of them once Rex was out of
// reach for rexGrace.
func (p *termPanel) rexCovers(t *tab, now time.Time) bool {
	if !p.isRexTab(t) {
		return false
	}
	if slices.ContainsFunc(t.panes(), func(s *session) bool { return s.rexOff }) {
		return true
	}
	return p.rexDown && now.Sub(p.rexDownAt) >= rexGrace
}

// rexFailed follows a pane whose terminal could not start in Rex, or
// come back (restored): Rex is out of reach. Its tab says so; Try Again
// starts it (req) or joins it once Rex is back.
func (p *termPanel) rexFailed(s *session, term *terminal.Terminal, conn *hostConn, req termhost.CreateRequest, restored bool, err error) {
	p.noteRexErr(rex.StepAttach, err)
	conn.fail()
	s.term, s.conn = nil, nil
	term.Close()
	s.rexOff = true
	if !restored {
		s.rexReq = &req
	}
	p.rexDropped(true)
}

// A stream that ended without its block rexMaxLosses times in a row,
// each within rexRejoinGap of the one before, can't be read (its snapshot
// doesn't decode, say): the pane waits for Try Again rather than join
// again and again.
const (
	rexRejoinGap = 30 * time.Second
	rexMaxLosses = 3
)

// rexGiveUp notes the stream of the pane s ended without its block at
// now, and reports whether it ended too often to join again.
func (s *session) rexGiveUp(now time.Time) bool {
	if !s.rexLostAt.IsZero() && now.Sub(s.rexLostAt) < rexRejoinGap {
		s.rexLosses++
	} else {
		s.rexLosses = 1
	}
	s.rexLostAt = now
	return s.rexLosses >= rexMaxLosses
}

// rexLost follows a pane whose stream ended without its block closing:
// joined again where Rex still has the block, taken away where it
// doesn't, and, Rex out of reach, its tab says so.
func (p *termPanel) rexLost(s *session) {
	old := s.term
	h, id := s.host, s.id
	if s.rexGiveUp(time.Now()) {
		p.noteRexErr(rex.StepData, &rex.ConnError{Step: rex.StepData, Kind: rex.KindLost,
			Err: fmt.Errorf("rex: the stream of a block ended %d times in a row", s.rexLosses)})
		old.Close()
		s.term, s.conn = nil, nil
		s.rexOff = true
		p.rexDropped(true)
		return
	}
	h.run("", func() {
		found, err := h.find(id)
		p.win.Update(func() {
			if s.term != old || p.tabIndex(s) < 0 { // closed meanwhile
				return
			}
			old.Close()
			s.term, s.conn = nil, nil
			switch {
			case err != nil:
				p.noteRexErr(rex.StepConnect, err)
				s.rexOff = true
				p.rexDropped(true)
			case found:
				p.run(s, termhost.CreateRequest{}, id, true)
			default:
				p.dropPane(s) // its block closed meanwhile
			}
			p.win.Invalidate()
		})
	})
}

// retryRex is Try Again (copy.md 21.3): Rex connected to again, never
// started, and the panes waiting for it started or joined again.
func (p *termPanel) retryRex() {
	h := p.g.rexHost
	if h == nil || p.rexTrying {
		return
	}
	p.rexTrying = true
	h.run("retry", func() {
		err := h.do(false, func(c termBackend) error {
			b, ok := c.(*rexBackend)
			if !ok {
				return nil
			}
			ctx, cancel := rexCtx()
			defer cancel()
			if err := b.c.Rejoin(ctx); err != nil {
				return rex.Wrap(rex.StepConnect, err)
			}
			_, err := b.s.View(ctx)
			return rex.Wrap(rex.StepAttach, err)
		})
		p.onMain(func() {
			p.rexTrying = false
			if err != nil {
				p.noteRexErr(rex.StepConnect, err)
				p.rexSchedule()
				if p.win != nil {
					p.win.Invalidate()
				}
				return
			}
			p.rexBack()
		})
	})
}

// rexBack starts or joins again the panes that waited for Rex, now in
// reach.
func (p *termPanel) rexBack() {
	p.rexUp()
	for _, s := range p.sessions() {
		if !p.isRex(s.host) || !s.rexOff {
			continue
		}
		s.rexOff = false
		s.rexLosses = 0
		switch {
		case s.rexReq != nil:
			req := *s.rexReq
			s.rexReq = nil
			p.run(s, req, "", true)
		case s.id != "":
			p.run(s, termhost.CreateRequest{}, s.id, true)
		default:
			s.pending = true
		}
	}
	p.rexSchedule() // stops: none waits now
	if p.win != nil {
		p.win.Invalidate()
	}
}

// openRexSettings is Open Settings: Settings › 悬浮终端, at its first row,
// 终端运行在.
func (p *termPanel) openRexSettings() {
	p.hide()
	if p.g.prefs != nil {
		p.g.prefs.scrollOf(pagePresets).Y = 0
	}
	p.g.openSettings(pagePresets)
}

// rexEmpty says, in place of a tab's terminals, that Rex can't be
// reached, and why, with Try Again (↵), Open Settings and Copy
// Diagnostics (design.md 4.4); trying again by itself, that it is
// reconnecting, with Retry Now. The two differ in icon and words alone.
func (p *termPanel) rexEmpty(k tokens) {
	c := ui.Current()
	p.rexSaid = true
	auto := p.rexAuto.retrying()
	text, retry := locales.TermRexUnreachable(), locales.TermRexRetry()
	if auto {
		text, retry = locales.TermRexReconnecting(), locales.TermRexRetryNow()
	}
	reason := rexReason(p.rexErr)
	if !p.rexAnnounced {
		p.rexAnnounced = true
		c.Announce(strings.TrimSpace(text + " " + reason))
	}
	if p.rexCopiedSay {
		p.rexCopiedSay = false
		c.Announce(locales.TermRexCopied())
	}
	now := c.Now()
	copied := now.Before(p.rexCopied)
	if copied {
		// TODO(mygo 1.0): c.After(d) asked for a frame later; c.After(d, fn) runs fn then (returning a cancel func): change state in fn
		c.After(p.rexCopied.Sub(now))
	}
	ui.Shortcut(0, ui.KeyEnter, func() {
		p.retryRex()
	})
	// TODO(mygo 1.0): c.Key is gone: give an element its key with .Key(k), and keyed rows with ui.For
	c.Key("rex-unreachable")
	ui.Column().Style(style.Grow(1), style.Justify(style.Center), style.Align(style.Center), style.Padding(0, 24)).Children(func() {
		ui.Box().Size(28, 28).Style(style.Align(style.Center), style.Justify(style.Center), style.Margin(0, 0, 12, 0)).Children(func() {
			// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
			if auto {
				// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
				ui.Spinner().Size(20, 20).Style(style.TextColor(k.textOnGlass)).AccessHidden(true)
			} else {
				sfsymbols.Symbol("exclamationmark.triangle").Size(28).Color(k.textOnGlass)
			}
		})
		// TODO(mygo 1.0): .TextColor(k.text) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
		ui.Text(text).Style(style.FontSize(13), style.TextColor(k.text), style.TextAlign(style.Center))
		// TODO(mygo 1.0): this if runs once, as the view is made: if it depends on state, use ui.Show, ui.For or ui.Dynamic
		if reason != "" {
			// TODO(mygo 1.0): .TextColor(k.textOnGlass) became an attribute of a style made once, as the view runs once: if it changes, give the attribute a signal or a function reading signals, s.TextColor(func() … {…}), or the style s.Dynamic(func() s.Attr {…})
			ui.Text(reason).Style(style.FontSize(12), style.TextColor(k.textOnGlass), style.TextAlign(style.Center), style.MaxLines(2), style.Margin(4, 0, 0, 0))
		}
		ui.Row().Style(style.Gap(8), style.Margin(16, 0, 0, 0)).Children(func() {
			clipButton(k, retry, true, p.retryRex)
			clipButton(k, locales.TermRexOpenSettings(), false, p.openRexSettings)
		})
		p.rexCopyButton(k, now, copied)
	})
}

// rexPillShown reports whether 「已重新连上 Rex」 shows over the tab t.
func (p *termPanel) rexPillShown(t *tab, now time.Time) bool {
	return p.isRexTab(t) && now.Before(p.rexPill)
}

// rexPillCapsule is 「已重新连上 Rex」, as the capsules float over the
// terminal (capsules), beside the hint card card wide.
func (p *termPanel) rexPillCapsule(k tokens, card float32) {
	c := ui.Current()
	text := locales.TermRexReconnected()
	// TODO(mygo 1.0): c.Size() returns a ui.Reader[ui.Size] (.Get().Width, .Get().Height) in 1.0: read it with Get in a binding to follow it
	w, _ := c.Size()
	room := w - 2*termInset
	if card > 0 {
		room -= card + termInset
	}
	noticeCapsule(k, termInset, termInset, max(room, 160), notice{icon: "checkmark.circle", iconColor: k.textOnGlass, color: k.text, text: text})
}

// tellRexActive keeps in the store which tab the user last had: one of
// Rex's, by its block id, or "" for one of the terminal host's. Without
// connecting to Rex.
func (p *termPanel) tellRexActive(id string) {
	h, store := p.g.rexHost, p.g.rexStore
	if h == nil || store == nil || id == "" && !store.used() {
		return
	}
	h.run("rex active", func() { store.setActive(id) })
}

// restoreRex brings back the tabs Gocast had in Rex, and those of
// Rex.app's windows of its session, as restore the host's: when it had
// some, or Rex is chosen. With Rex out of reach, the tabs the store
// keeps, which say so once shown.
func (p *termPanel) restoreRex() {
	h, store := p.g.rexHost, p.g.rexStore
	if h == nil || store == nil || !store.used() && p.g.settings.TermBackend() != settings.BackendRex {
		p.rexReady = true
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
		if err != nil {
			list, active = store.stored()
		}
		p.win.Update(func() {
			p.rexReady = true
			p.noteRexErr(rex.StepConnect, err)
			if len(list) > 0 {
				p.addRestored(h, list, active)
			}
			if err == nil {
				for _, s := range p.sessions() {
					if s.host == h && s.id != "" {
						p.rexSeenID(s.id)
					}
				}
			}
			if v := p.rexView; v != nil {
				p.syncRex(*v) // what changed meanwhile
			}
			p.win.Invalidate()
		})
	})
}

func (p *termPanel) rexSeenID(id string) {
	if p.rexSeen == nil {
		p.rexSeen = map[string]bool{}
	}
	p.rexSeen[id] = true
}

// syncRex follows the session's view v in the panel (Rex.app's changes
// too): a block closed goes from its tab; a block of a window the panel
// shows is a pane of its tab, a window it doesn't a tab at the end; each
// tab of Rex's split as its window is, and called by its window's label.
// A block seen once and gone is gone; a block not yet seen may be one the
// panel is making (rexPending), or restoring (rexReady), and waits; a
// block the user closed (rexStore.closing) is gone, whatever the view.
func (p *termPanel) syncRex(v rex.View) {
	h := p.g.rexHost
	if h == nil {
		return
	}
	p.rexView = &v
	store := p.g.rexStore
	if store != nil {
		store.settle(v)
	}
	win := map[string]rex.Window{}
	for _, w := range v.Windows {
		for _, b := range rexTerminals(w) {
			win[b.ID] = w
		}
	}
	changed := false
	for _, s := range p.sessions() {
		if s.host != h || s.id == "" {
			continue
		}
		if _, ok := win[s.id]; ok {
			p.rexSeenID(s.id)
		} else if p.rexSeen[s.id] {
			delete(p.rexSeen, s.id)
			p.rexGone(s)
			changed = true
		}
	}
	extra := map[*tab][]*session{}
	if p.rexPending == 0 && p.rexReady {
		have := map[string]*session{}
		for _, s := range p.sessions() {
			if s.host == h && s.id != "" {
				have[s.id] = s
			}
		}
		for _, w := range v.Windows {
			var t *tab
			for _, b := range rexTerminals(w) {
				if s := have[b.ID]; s != nil {
					t = s.tab
				}
			}
			for _, b := range rexTerminals(w) {
				if have[b.ID] != nil || store != nil && store.isClosing(b.ID) {
					continue
				}
				p.keys++
				s := &session{host: h, id: b.ID, key: p.keys, restored: true, fontSize: p.fontSize()}
				p.rexSeenID(b.ID)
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
				have[b.ID] = s
				if p.shown {
					s.restored = false
					p.run(s, termhost.CreateRequest{}, s.id, true)
				}
				p.saveMeta(s)
			}
		}
	}
	for _, t := range p.tabs {
		if !p.isRexTab(t) {
			continue
		}
		var w rex.Window
		found := false
		for _, s := range t.panes() {
			if ww, ok := win[s.id]; ok {
				w, found = ww, true
			}
		}
		if !found {
			continue
		}
		t.rexWindow, t.rexLabel = w.ID, rexWindowLabel(w)
		if t.rexLabelSet == "" && p.g.rexStore != nil {
			t.rexLabelSet = p.g.rexStore.label(w.ID)
		}
		if p.relayRex(t, w, extra[t]) {
			changed = true
		}
	}
	if changed && p.win != nil {
		p.win.Invalidate()
	}
}

// rexGone takes away the pane whose block closed in Rex: its stream, if
// any, ends too.
func (p *termPanel) rexGone(s *session) {
	if s.term != nil {
		t := s.term
		s.term = nil
		t.Close()
	}
	p.dropPane(s)
}

// relayRex lays the tab t out as its window w is, with the panes extra
// new to it, where that differs from how it is laid out: the panes Rex
// doesn't place (one the panel is making) to the right. It reports
// whether it changed.
func (p *termPanel) relayRex(t *tab, w rex.Window, extra []*session) bool {
	all := append(t.panes(), extra...)
	byID := map[string]*session{}
	for _, s := range all {
		if s.id != "" {
			byID[s.id] = s
		}
	}
	var root *pane
	if m := rexLayout(w); m != nil {
		root = buildTree(m.Root, byID)
	} else if bs := rexTerminals(w); len(bs) == 1 {
		if s, ok := byID[bs[0].ID]; ok {
			root = &pane{s: s}
			delete(byID, bs[0].ID)
		}
	}
	for _, s := range all {
		if _, left := byID[s.id]; s.id != "" && !left {
			continue
		}
		leaf := &pane{s: s}
		if root == nil {
			root = leaf
			continue
		}
		root = &pane{dir: splitRight, a: root, b: leaf, ratio: 0.5}
		root.a.parent, leaf.parent = root, root
	}
	if root == nil || paneSig(root) == paneSig(t.root) {
		return false
	}
	t.root = root
	ps := t.panes()
	for _, s := range ps {
		s.tab = t
	}
	if t.leaf(t.focus) == nil {
		t.focus = ps[0]
		for _, s := range ps {
			if s.id == w.FocusedBlockID {
				t.focus = s
			}
		}
	}
	if t.isSplit() && t.group == "" {
		t.group = newGroupKey()
	}
	if !t.isSplit() {
		t.group = ""
	}
	t.rev++
	p.saveTabMeta(t)
	return true
}

// paneSig is the tree n's shape, its panes by key, not its ratios.
func paneSig(n *pane) string {
	switch {
	case n == nil:
		return ""
	case n.s != nil:
		return fmt.Sprint(n.s.key)
	}
	return fmt.Sprintf("(%d %s %s)", n.dir, paneSig(n.a), paneSig(n.b))
}

// labelRex names the window of the tab t in Rex as the tab bar names it,
// as that changes (a preset's command ended), unless the user named it
// otherwise there.
func (p *termPanel) labelRex(t *tab) {
	if t == nil || t.rexWindow == "" || !p.isRexTab(t) {
		return
	}
	want := t.focus.title()
	if want == t.rexLabelSet || t.rexLabel != "" && t.rexLabel != t.rexLabelSet {
		return
	}
	t.rexLabelSet, t.rexLabel = want, want
	win := t.rexWindow
	p.request(p.g.rexHost, "label", "label "+win, func(c termBackend) error {
		if b, ok := c.(*rexBackend); ok {
			return b.labelWindow(win, want)
		}
		return nil
	})
}

// rexTitle is what the tab bar calls a tab of Rex's: its window's label,
// where the user gave it another in Rex.app; "" otherwise.
func (t *tab) rexTitle() string {
	if t.rexLabel != "" && t.rexLabel != t.rexLabelSet {
		return t.rexLabel
	}
	return ""
}
