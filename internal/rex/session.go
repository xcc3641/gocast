package rex

import (
	"context"
	"encoding/json"
	"sync"
	"time"
)

// SessionLabel is the label of the session the floating terminal runs
// its tabs in.
const SessionLabel = "Gocast"

const (
	terminalCreator = "com.superlogical.terminal"
	// ShellFlavor is the flavor of a terminal block (Block.Flavor).
	ShellFlavor = "com.superlogical.terminal.shell"
)

// View is a session as session.view reports it: its windows in order,
// which Rex.app shows as tabs, and their blocks. Revision goes up with
// every change.
type View struct {
	Revision       int64    `json:"revision"`
	SessionID      string   `json:"session_id"`
	Label          string   `json:"label,omitempty"`
	ActiveWindowID string   `json:"active_window_id,omitempty"`
	Windows        []Window `json:"windows,omitempty"`
}

// Window is a window of a View.
type Window struct {
	ID             string  `json:"window_id"`
	Label          string  `json:"label,omitempty"`
	FocusedBlockID string  `json:"focused_block_id,omitempty"`
	ZoomedBlockID  string  `json:"zoomed_block_id,omitempty"`
	Layers         []Layer `json:"layers"`
}

// Layer is a layer of a Window: the first tiled, filling it; the others
// floating above.
type Layer struct {
	ID     string     `json:"layer_id"`
	Kind   string     `json:"kind"`
	Bounds [4]float64 `json:"bounds"`
	State  string     `json:"state,omitempty"`
	Layout *Node      `json:"layout"`
	Blocks []Block    `json:"blocks"`
}

// Node is a node of a Layer's layout: a block, or a split of two nodes.
type Node struct {
	Rect    [4]float64 `json:"rect"`
	BlockID string     `json:"block_id,omitempty"`
	Split   *Split     `json:"split,omitempty"`
}

// Split divides a Node: horizontal puts Before left of After, vertical
// above it; Before gets Ratio of the space.
type Split struct {
	ID        string  `json:"split_id"`
	Direction string  `json:"direction"`
	Ratio     float64 `json:"ratio"`
	Before    Node    `json:"before"`
	After     Node    `json:"after"`
}

// Block is a block of a Layer.
type Block struct {
	ID          string `json:"block_id"`
	Label       string `json:"label,omitempty"`
	CreatorName string `json:"creator_name,omitempty"`
	Flavor      string `json:"flavor,omitempty"`
	HostID      string `json:"host_id,omitempty"`
	Owner       string `json:"owner,omitempty"`
}

// Blocks returns the window's blocks in layout order, the tiled layer's
// then the floating ones'.
func (w Window) Blocks() []Block {
	var bs []Block
	for _, l := range w.Layers {
		bs = append(bs, l.Blocks...)
	}
	return bs
}

// Window returns the view's window id.
func (v View) Window(id string) (Window, bool) {
	for _, w := range v.Windows {
		if w.ID == id {
			return w, true
		}
	}
	return Window{}, false
}

// WindowOf returns the window of the view that holds the block id.
func (v View) WindowOf(id string) (Window, bool) {
	for _, w := range v.Windows {
		for _, b := range w.Blocks() {
			if b.ID == id {
				return w, true
			}
		}
	}
	return Window{}, false
}

// Theme is a terminal's default colors, RRGGBB or #RRGGBB, "" for the
// built-in one; Palette changes the 256 colors' as index=RRGGBB; Scheme is
// light or dark, "" to go by the background.
type Theme struct {
	Foreground string   `json:"foreground,omitempty"`
	Background string   `json:"background,omitempty"`
	Cursor     string   `json:"cursor,omitempty"`
	Palette    []string `json:"palette,omitempty"`
	Scheme     string   `json:"scheme,omitempty"`
}

// Size is a terminal's size, with its cell's in pixels (0 to leave it).
type Size struct {
	Cols, Rows            int
	CellWidth, CellHeight int
}

func (s Size) args() map[string]any {
	a := map[string]any{"columns": max(s.Cols, 1), "rows": max(s.Rows, 1)}
	if s.CellWidth > 0 && s.CellHeight > 0 {
		a["cell_width_px"], a["cell_height_px"] = s.CellWidth, s.CellHeight
	}
	return a
}

// Shell is a terminal block to start: the user's shell, or Command, in
// Dir (home when empty or gone), at Size (80×24 when zero), in Theme's
// colors. Rex passes no environment of the caller's: PathPrepend goes in
// front of PATH, and InitialInput is typed once the program starts.
//
// Command runs through the user's login shell, unless Direct: then as it
// is, its first word the program. The block closes once its program
// exits, unless it failed at once (Rex leaves it open to be read), or
// always with CloseOnExit.
type Shell struct {
	Command      []string
	Direct       bool
	Dir          string
	PathPrepend  []string
	Size         Size
	Theme        *Theme
	InitialInput string
	Label        string
	CloseOnExit  bool
}

func (sh Shell) node() map[string]any {
	opts := map[string]any{}
	if len(sh.Command) > 0 {
		opts["command"] = sh.Command
		if sh.Direct {
			opts["shell"] = "none"
		}
	}
	if sh.CloseOnExit {
		opts["exit"] = map[string]any{"on_completion": true, "quick_exit_threshold_ms": 0}
	}
	if sh.Dir != "" {
		opts["cwd"] = sh.Dir
	}
	if len(sh.PathPrepend) > 0 {
		opts["path_prepend"] = sh.PathPrepend
	}
	if sh.Size.Cols > 0 && sh.Size.Rows > 0 {
		opts["size"] = sh.Size.args()
	}
	if sh.Theme != nil {
		opts["theme"] = sh.Theme
	}
	if sh.InitialInput != "" {
		opts["initial_input"] = sh.InitialInput
	}
	b := map[string]any{"flavor": ShellFlavor, "options": opts}
	if sh.Label != "" {
		b["label"] = sh.Label
	}
	return map[string]any{"block": b}
}

// SessionInfo is a session as session.list lists it.
type SessionInfo struct {
	ID    string `json:"session_id"`
	Label string `json:"label"`
}

// Sessions lists the server's sessions, in its order.
func (c *Client) Sessions(ctx context.Context) ([]SessionInfo, error) {
	var r struct {
		Sessions []SessionInfo `json:"sessions"`
	}
	err := c.Call(ctx, "session.list", nil, &r)
	return r.Sessions, err
}

// FindSession attaches to the first session labeled label, if any.
func (c *Client) FindSession(ctx context.Context, label string) (*Session, bool, error) {
	ss, err := c.Sessions(ctx)
	if err != nil {
		return nil, false, err
	}
	for _, s := range ss {
		if s.Label == label {
			sess, err := c.AttachSession(ctx, s.ID)
			if IsNotFound(err) {
				continue // destroyed meanwhile
			}
			return sess, err == nil, err
		}
	}
	return nil, false, nil
}

// EnsureSession attaches to the first session labeled label, creating it,
// with no windows, when there is none. Its errors are ConnErrors (step
// StepAttach).
func (c *Client) EnsureSession(ctx context.Context, label string) (*Session, error) {
	s, err := c.ensureSession(ctx, label)
	return s, Wrap(StepAttach, err)
}

func (c *Client) ensureSession(ctx context.Context, label string) (*Session, error) {
	s, ok, err := c.FindSession(ctx, label)
	if err != nil || ok {
		return s, err
	}
	var r struct {
		SessionID string `json:"session_id"`
	}
	if err := c.Call(ctx, "session.create", map[string]any{"label": label}, &r); err != nil {
		return nil, err
	}
	return c.AttachSession(ctx, r.SessionID)
}

// AttachSession attaches to the session id: the client receives its
// events, and may stream its blocks. As a new client, after its
// connection dropped, it attaches again.
func (c *Client) AttachSession(ctx context.Context, id string) (*Session, error) {
	var r struct {
		View View `json:"view"`
	}
	if err := c.Call(ctx, "session.attach", map[string]any{"session_id": id}, &r); err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.attached[id] = true
	c.mu.Unlock()
	return &Session{c: c, ID: id, view: r.View}, nil
}

// Session is a session the client attached to.
type Session struct {
	c  *Client
	ID string

	mu   sync.Mutex
	view View
}

// Client is the session's client.
func (s *Session) Client() *Client { return s.c }

// LastView is the newest view of the session read (View, Watch).
func (s *Session) LastView() View {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.view
}

// View reads the session's view.
func (s *Session) View(ctx context.Context) (View, error) {
	var v View
	if err := s.c.Call(ctx, "session.view", s.args(nil), &v); err != nil {
		return View{}, err
	}
	s.mu.Lock()
	if v.Revision >= s.view.Revision {
		s.view = v
	}
	v = s.view
	s.mu.Unlock()
	return v, nil
}

// Change is what Watch reports: the session's event, and its view when
// the event changed it (View is nil otherwise). Destroyed tells the
// session is gone, for good: Rex's user may have destroyed it.
type Change struct {
	Event     Event
	View      *View
	Destroyed bool
}

// viewTimeout bounds the view Watch reads for a change.
const viewTimeout = 10 * time.Second

// Watch calls fn with the session's changes, as the server's events tell
// them, in order, on the client's goroutine for events: windows and
// blocks made, closed, moved or relabeled, in Gocast or in Rex.app, come
// with the new view. After the client's connection came back, a Change
// with the view read anew follows its EventRejoined; EventDropped and
// EventLost come too, without a view. cancel stops it.
func (s *Session) Watch(fn func(Change)) (cancel func()) {
	return s.c.Subscribe(func(ev Event) {
		switch {
		case ev.Type == EventRejoined:
			ch := Change{Event: ev}
			ctx, cancel := context.WithTimeout(context.Background(), viewTimeout)
			v, err := s.View(ctx)
			cancel()
			if err == nil {
				ch.View = &v
			} else if IsNotFound(err) {
				ch.Destroyed = true
			}
			fn(ch)
		case ev.Type == EventLost || ev.Type == EventDropped:
			fn(Change{Event: ev})
		case ev.SessionID != s.ID:
		case ev.Type == "session_destroyed":
			fn(Change{Event: ev, Destroyed: true})
		case ev.Type == "session_view_changed":
			var p struct {
				Revision int64 `json:"revision"`
			}
			_ = json.Unmarshal(ev.Payload, &p)
			s.mu.Lock()
			stale := p.Revision <= s.view.Revision
			s.mu.Unlock()
			if stale {
				return
			}
			ch := Change{Event: ev}
			ctx, cancel := context.WithTimeout(context.Background(), viewTimeout)
			if v, err := s.View(ctx); err == nil {
				ch.View = &v
			}
			cancel()
			fn(ch)
		default:
			fn(Change{Event: ev})
		}
	})
}

func (s *Session) args(m map[string]any) map[string]any {
	if m == nil {
		m = map[string]any{}
	}
	m["session_id"] = s.ID
	return m
}

// NewWindow makes a window with the terminal sh, at the end, and returns
// its ID and its block's. focus makes it the session's active window.
func (s *Session) NewWindow(ctx context.Context, label string, sh Shell, focus bool) (windowID, blockID string, err error) {
	a := s.args(map[string]any{"layout": sh.node(), "focus": focus})
	if label != "" {
		a["window_label"] = label
	}
	var r struct {
		WindowID string   `json:"window_id"`
		BlockIDs []string `json:"block_ids"`
	}
	if err := s.c.Call(ctx, "session.new_window", a, &r); err != nil {
		return "", "", err
	}
	if len(r.BlockIDs) > 0 {
		blockID = r.BlockIDs[0]
	}
	return r.WindowID, blockID, nil
}

// Split splits the block anchor (or a split's ID, for all under it): the
// terminal sh goes beside it, right of it when horizontal, else below it,
// or left or above when before. ratio is the share of the left or top
// part, 0 for half. focus focuses the new block.
func (s *Session) Split(ctx context.Context, anchor string, horizontal, before bool, ratio float64, sh Shell, focus bool) (blockID string, err error) {
	dir, side := "vertical", "after"
	if horizontal {
		dir = "horizontal"
	}
	if before {
		side = "before"
	}
	a := s.args(map[string]any{"anchor_id": anchor, "direction": dir, "side": side, "layout": sh.node(), "focus": focus})
	if ratio > 0 && ratio < 1 {
		a["ratio"] = ratio
	}
	var r struct {
		BlockIDs []string `json:"block_ids"`
	}
	if err := s.c.Call(ctx, "session.new_split", a, &r); err != nil {
		return "", err
	}
	if len(r.BlockIDs) > 0 {
		blockID = r.BlockIDs[0]
	}
	return blockID, nil
}

// CloseBlock closes the block: its program is hung up. Its window closes
// with its last block.
func (s *Session) CloseBlock(ctx context.Context, blockID string) error {
	return s.c.Call(ctx, "block.close", s.args(map[string]any{"block_id": blockID}), nil)
}

// CloseWindow closes the window and its blocks.
func (s *Session) CloseWindow(ctx context.Context, windowID string) error {
	return s.c.Call(ctx, "session.close_window", s.args(map[string]any{"window_id": windowID}), nil)
}

// FocusBlock focuses the block, and makes its window the active one.
func (s *Session) FocusBlock(ctx context.Context, blockID string) error {
	return s.c.Call(ctx, "session.focus_block", s.args(map[string]any{"block_id": blockID}), nil)
}

// MoveWindow moves the window just before the window before, or to the
// end when before is "".
func (s *Session) MoveWindow(ctx context.Context, windowID, before string) error {
	a := s.args(map[string]any{"window_id": windowID})
	if before != "" {
		a["before_window_id"] = before
	}
	return s.c.Call(ctx, "session.move_window", a, nil)
}

// SetWindowLabel labels the window, "" for the default.
func (s *Session) SetWindowLabel(ctx context.Context, windowID, label string) error {
	return s.c.Call(ctx, "session.set_window_label", s.args(map[string]any{"window_id": windowID, "label": label}), nil)
}

// SetBlockLabel labels the block, "" for the default.
func (s *Session) SetBlockLabel(ctx context.Context, blockID, label string) error {
	return s.c.Call(ctx, "session.set_block_label", s.args(map[string]any{"block_id": blockID, "label": label}), nil)
}

// Own claims the blocks (all of the session's when none): their
// terminals take the client's size and colors. take takes them now;
// otherwise the client gets those that have no owner, and the others
// once their owners leave them.
func (s *Session) Own(ctx context.Context, take bool, blockIDs ...string) error {
	mode := "request"
	if take {
		mode = "take"
	}
	return s.c.Call(ctx, "session.own_block", s.args(map[string]any{"block_ids": blockIDs, "mode": mode}), nil)
}

// Disown gives up the client's claim on the blocks.
func (s *Session) Disown(ctx context.Context, blockIDs ...string) error {
	return s.c.Call(ctx, "session.disown_block", s.args(map[string]any{"block_ids": blockIDs}), nil)
}

// Destroy destroys the session and its blocks.
func (s *Session) Destroy(ctx context.Context) error {
	return s.c.Call(ctx, "session.destroy", s.args(nil), nil)
}

// terminal calls the terminal block's method with args.
func (s *Session) terminal(ctx context.Context, blockID, method string, args, out any) error {
	a := s.args(map[string]any{"block_id": blockID})
	if args != nil {
		a["args"] = args
	}
	return s.c.Call(ctx, terminalCreator+"."+method, a, out)
}

// Write types data in the terminal, keys as escape sequences. Writes
// made at once may be typed in any order: wait for one before the next
// (Stream.Write does).
func (s *Session) Write(ctx context.Context, blockID string, data []byte) error {
	return s.terminal(ctx, blockID, "write", map[string]any{"data": string(data)}, nil)
}

// Paste pastes text in the terminal, bracketed if its program asks.
func (s *Session) Paste(ctx context.Context, blockID, text string) error {
	ev := map[string]any{"type": "paste", "payload": map[string]any{"text": text}}
	return s.c.Call(ctx, "block.event", s.args(map[string]any{"block_id": blockID, "event": ev}), nil)
}

// Resize asks for the terminal's size: it takes it if the client owns
// the block or no client does, else once the client owns it.
func (s *Session) Resize(ctx context.Context, blockID string, size Size) error {
	return s.terminal(ctx, blockID, "resize", size.args(), nil)
}

// SetTheme sets the terminal's default colors, as Resize its size.
func (s *Session) SetTheme(ctx context.Context, blockID string, t Theme) error {
	return s.terminal(ctx, blockID, "set_theme", t, nil)
}

// Clear clears the terminal's screen and scrollback but the line of the
// cursor, unless a full-screen program runs.
func (s *Session) Clear(ctx context.Context, blockID string) error {
	return s.terminal(ctx, blockID, "clear", nil, nil)
}

// Pwd is the working directory a program in the terminal last reported:
// a file:// URL (OSC 7) or a path; "" when none did.
func (s *Session) Pwd(ctx context.Context, blockID string) (string, error) {
	var r struct {
		Pwd string `json:"pwd"`
	}
	err := s.terminal(ctx, blockID, "pwd", nil, &r)
	return r.Pwd, err
}

// Cwd is the working directory of the terminal's foreground process, as
// the system tells it, or its shell's; "" when it cannot be read.
func (s *Session) Cwd(ctx context.Context, blockID string) (string, error) {
	var r struct {
		Child *struct {
			Cwd string `json:"cwd"`
		} `json:"child"`
		Foreground *struct {
			Cwd string `json:"cwd"`
		} `json:"foreground"`
	}
	if err := s.terminal(ctx, blockID, "process", nil, &r); err != nil {
		return "", err
	}
	switch {
	case r.Foreground != nil && r.Foreground.Cwd != "":
		return r.Foreground.Cwd, nil
	case r.Child != nil:
		return r.Child.Cwd, nil
	}
	return "", nil
}

// Title is the terminal's title, as a program last set it.
func (s *Session) Title(ctx context.Context, blockID string) (string, error) {
	var r struct {
		Title string `json:"title"`
	}
	err := s.terminal(ctx, blockID, "title", nil, &r)
	return r.Title, err
}
