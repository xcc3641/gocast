// Package rex is a client of a Rex server (https://rex.superlogical.com),
// which runs terminals that outlive the programs showing them, as
// Gocast's own terminal host (package termhost) does: its sessions hold
// windows, which hold blocks, a terminal each. The floating terminal can
// run its tabs there: a tab a window, a split a block, all in one session
// of Gocast's.
//
// A Client is one control connection, a WebSocket on the server's Unix
// socket that carries requests, their responses and the server's events
// (Client.Call, Client.Subscribe); it continues itself when it drops. A
// Session is a session the client attached to, with methods for its
// windows and blocks, and Session.Attach streams a terminal block: a
// snapshot of what it shows, decoded with libghostty-vt, then what its
// program writes. See the server's /llms.txt for the protocol.
package rex

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/coder/websocket"
)

const (
	// APIRevision is the revision of the control API this package speaks.
	APIRevision     = 13
	controlProtocol = "rex.control.v1"
	dataProtocol    = "rex.data.terminal.v1"

	// readLimit bounds a message of the server: it sends at most
	// max_message_bytes (1 MiB today, at least 64 KiB), a data
	// connection's messages 64 KiB.
	readLimit = 8 << 20

	helloTimeout   = 5 * time.Second
	pingEvery      = 60 * time.Second
	pingTimeout    = 30 * time.Second
	defaultRejoin  = 60 * time.Second // the server keeps a dropped client this long
	maxRejoinPause = 2 * time.Second
)

// ErrLost is the error of a request made while the client has no
// connection, or whose connection dropped before its response: the server
// may have run it.
var ErrLost = errors.New("rex: connection lost")

// errUnsent is the ErrLost of a request the client never sent, having
// no connection, or failing to write it: the server can't have run it,
// and it may be made again once the client is back.
var errUnsent = fmt.Errorf("%w (not sent)", ErrLost)

// ErrClosed is the error of a request to a closed client.
var ErrClosed = errors.New("rex: client closed")

// Error is an error the server answered a request with.
type Error struct {
	Method  string
	Code    string `json:"code"`
	Message string `json:"message"`
	Status  int    `json:"status"`
}

func (e *Error) Error() string { return fmt.Sprintf("rex: %s: %s (%s)", e.Method, e.Message, e.Code) }

// IsNotFound reports whether err is the server's for a session, window,
// block or method that does not exist.
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && (e.Status == 404 || e.Code == "not_found" || e.Code == "session_not_found")
}

// ClientInfo is what the client tells the server it is, for people.
type ClientInfo struct {
	Kind     string `json:"kind,omitempty"` // app, cli, agent or other
	Platform string `json:"platform,omitempty"`
	Name     string `json:"name,omitempty"`
	Version  string `json:"version,omitempty"`
	Label    string `json:"label,omitempty"`
}

// Options are a Client's.
type Options struct {
	Info ClientInfo
	// RejoinFor is how long the client tries to continue itself after its
	// connection drops: 60 s, the time the server keeps it, when zero;
	// not at all when negative.
	RejoinFor time.Duration
}

// Event is an event of the server. A session's event has its SessionID;
// a block's, its BlockID (block_closed, block_created, block_event...).
// Type is the event's name: a block's own events are block_event, with
// their Name (title_changed, pwd_changed, bell...). Payload is the event's
// fields, the block's own for a block_event.
//
// The client adds its own: EventDropped as its connection drops, and it
// tries to continue itself; EventRejoined once its connection came back,
// Payload {"resumed": bool}, after which what was read before may be
// stale (events were lost in between); EventLost once it gave up.
type Event struct {
	Seq       int64
	Type      string
	SessionID string
	BlockID   string
	Name      string
	Payload   json.RawMessage
}

// The client's own events.
const (
	EventDropped  = "gocast.dropped"
	EventRejoined = "gocast.rejoined"
	EventLost     = "gocast.lost"
)

type wireMsg struct {
	Type    string          `json:"type"`
	ID      string          `json:"id,omitempty"`
	Seq     int64           `json:"seq,omitempty"`
	Payload json.RawMessage `json:"payload,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

type welcome struct {
	Type     string `json:"type"`
	Protocol string `json:"protocol"`
	Limits   struct {
		MaxMessageBytes int `json:"max_message_bytes"`
	} `json:"limits"`
	Client *struct {
		ID             string `json:"id"`
		ReconnectToken string `json:"reconnect_token"`
		Resumed        bool   `json:"resumed"`
	} `json:"client"`
	APIRevision int `json:"api_revision"`
}

type reply struct {
	payload json.RawMessage
	err     error
}

// Client is a control connection to a Rex server. Its methods are safe
// for concurrent use.
type Client struct {
	sock string
	opts Options
	http *http.Client

	// dialMu makes one connection at a time: the rejoin loop's, Rejoin's.
	dialMu sync.Mutex

	mu       sync.Mutex
	conn     *websocket.Conn // nil while it has none
	gen      int             // counts connections
	token    string          // to continue the client
	id       string
	n        uint64
	wait     map[string]chan reply
	attached map[string]bool // sessions to attach again as a new client
	lost     bool            // gave up continuing
	rejoin   bool            // continuing
	looping  bool            // rejoinLoop runs
	closed   bool
	version  string // the server's, as server.version said; "" unknown

	subMu sync.Mutex
	subs  map[int]func(Event)
	subN  int

	evMu   sync.Mutex
	evCond *sync.Cond
	evQ    []Event
}

// unixHTTP is an HTTP client of the server's Unix socket: any host name
// works in its URLs.
func unixHTTP(sock string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var d net.Dialer
			return d.DialContext(ctx, "unix", sock)
		},
	}}
}

// Connect connects to the server listening on the Unix socket sock, and
// asks its version: one known not to work (deniedVersions) it turns
// down. Its errors are ConnErrors.
func Connect(ctx context.Context, sock string, opts Options) (*Client, error) {
	if sock == "" {
		return nil, &ConnError{Step: StepFindSocket, Kind: KindNotFound, Err: errors.New("rex: no socket to connect to")}
	}
	if _, err := sysStat(sock); err != nil {
		return nil, Wrap(StepFindSocket, fmt.Errorf("rex: %w", err))
	}
	if opts.RejoinFor == 0 {
		opts.RejoinFor = defaultRejoin
	}
	c := &Client{
		sock:     sock,
		opts:     opts,
		http:     unixHTTP(sock),
		wait:     map[string]chan reply{},
		attached: map[string]bool{},
		subs:     map[int]func(Event){},
	}
	c.evCond = sync.NewCond(&c.evMu)
	if _, err := c.dial(ctx); err != nil {
		return nil, err
	}
	go c.dispatch()
	if err := c.checkVersion(ctx); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

// ServerVersion is the version of Rex the server runs, as it said when
// the client connected; "" when it didn't.
func (c *Client) ServerVersion() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.version
}

// checkVersion asks the server's version, and turns down one known not
// to work. A server that can't tell is tried.
func (c *Client) checkVersion(ctx context.Context) error {
	vctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	var r struct {
		Version string `json:"rex_version"`
	}
	if err := c.Call(vctx, "server.version", nil, &r); err != nil || r.Version == "" {
		return nil
	}
	c.mu.Lock()
	c.version = r.Version
	c.mu.Unlock()
	if versionDenied(r.Version) {
		return &ConnError{Step: StepConnect, Kind: KindServerOld, Err: fmt.Errorf("rex: Rex Server %s is known not to work with this client", r.Version)}
	}
	return nil
}

// ID is the client's ID, which stays while it continues itself.
func (c *Client) ID() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.id
}

// dial opens a connection, continuing the client when it has a token,
// and reports whether the server did.
func (c *Client) dial(ctx context.Context) (resumed bool, err error) {
	dctx, cancel := context.WithTimeout(ctx, helloTimeout)
	defer cancel()
	conn, resp, err := websocket.Dial(dctx, "ws://localhost/api/control", &websocket.DialOptions{
		HTTPClient:      c.http,
		Subprotocols:    []string{controlProtocol},
		CompressionMode: websocket.CompressionDisabled, // the hello's token is a secret
	})
	if err != nil {
		if resp != nil && (resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden) {
			return false, &ConnError{Step: StepAuth, Kind: KindRefused, Err: fmt.Errorf("rex: connecting to %s: %w", c.sock, err)}
		}
		return false, Wrap(StepConnect, fmt.Errorf("rex: connecting to %s: %w", c.sock, err))
	}
	conn.SetReadLimit(readLimit)
	c.mu.Lock()
	token := c.token
	c.mu.Unlock()
	hello := map[string]any{"type": "hello", "api_revision": APIRevision, "api_min_revision": APIRevision, "client": c.opts.Info}
	if token != "" {
		hello["reconnect_token"] = token
	}
	b, _ := json.Marshal(hello)
	if err := conn.Write(dctx, websocket.MessageText, b); err != nil {
		conn.CloseNow()
		return false, Wrap(StepAuth, fmt.Errorf("rex: hello: %w", err))
	}
	_, b, err = conn.Read(dctx)
	if err != nil {
		conn.CloseNow()
		return false, Wrap(StepAuth, fmt.Errorf("rex: welcome: %w", err))
	}
	var w welcome
	if err := json.Unmarshal(b, &w); err != nil || w.Type != "welcome" || w.Protocol != controlProtocol {
		conn.CloseNow()
		return false, &ConnError{Step: StepAuth, Kind: KindRefused, Err: errors.New("rex: the server did not welcome the client")}
	}
	if w.APIRevision != APIRevision {
		conn.CloseNow()
		return false, &ConnError{Step: StepAuth, Kind: KindVersion, Err: fmt.Errorf("rex: the server speaks API revision %d, not %d", w.APIRevision, APIRevision)}
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		conn.CloseNow()
		return false, ErrClosed
	}
	if w.Client != nil {
		c.token, c.id, resumed = w.Client.ReconnectToken, w.Client.ID, w.Client.Resumed
	}
	old := c.conn
	c.conn, c.lost = conn, false
	c.gen++
	gen := c.gen
	c.mu.Unlock()
	if old != nil {
		old.CloseNow() // its read ends, a connection before this one's
	}
	go c.read(conn, gen)
	go c.ping(conn)
	return resumed, nil
}

// read reads a connection's messages until it fails.
func (c *Client) read(conn *websocket.Conn, gen int) {
	for {
		_, b, err := conn.Read(context.Background())
		if err != nil {
			c.dropped(conn, gen)
			return
		}
		var m wireMsg
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		switch m.Type {
		case "response":
			c.mu.Lock()
			ch := c.wait[m.ID]
			delete(c.wait, m.ID)
			c.mu.Unlock()
			if ch == nil {
				continue
			}
			if m.Error != nil {
				ch <- reply{err: m.Error}
			} else {
				ch <- reply{payload: m.Payload}
			}
		case "event":
			if ev, ok := parseEvent(m.Seq, m.Payload); ok {
				c.post(ev)
			}
		}
	}
}

func parseEvent(seq int64, b []byte) (Event, bool) {
	var outer struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if json.Unmarshal(b, &outer) != nil || outer.Type == "" {
		return Event{}, false
	}
	ev := Event{Seq: seq, Type: outer.Type, Payload: outer.Payload}
	if outer.Type == "session_event" {
		var se struct {
			SessionID string `json:"session_id"`
			Event     struct {
				Type    string          `json:"type"`
				Payload json.RawMessage `json:"payload"`
			} `json:"event"`
		}
		if json.Unmarshal(outer.Payload, &se) != nil {
			return Event{}, false
		}
		ev.SessionID, ev.Type, ev.Payload = se.SessionID, se.Event.Type, se.Event.Payload
	}
	var ids struct {
		SessionID string          `json:"session_id"`
		BlockID   string          `json:"block_id"`
		Name      string          `json:"name"`
		Payload   json.RawMessage `json:"payload"`
	}
	_ = json.Unmarshal(ev.Payload, &ids)
	if ev.SessionID == "" {
		ev.SessionID = ids.SessionID
	}
	ev.BlockID = ids.BlockID
	if ev.Type == "block_event" {
		ev.Name, ev.Payload = ids.Name, ids.Payload
	}
	return ev, true
}

// ping pings the server, as it pings the client, to notice it gone.
func (c *Client) ping(conn *websocket.Conn) {
	t := time.NewTicker(pingEvery)
	defer t.Stop()
	for range t.C {
		ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
		err := conn.Ping(ctx)
		cancel()
		if err != nil {
			conn.CloseNow()
			return
		}
	}
}

// dropped ends the connection: its requests fail, and the client tries
// to continue itself.
func (c *Client) dropped(conn *websocket.Conn, gen int) {
	conn.CloseNow()
	c.mu.Lock()
	if gen != c.gen || c.conn != conn {
		c.mu.Unlock()
		return
	}
	c.conn = nil
	for id, ch := range c.wait {
		ch <- reply{err: ErrLost}
		delete(c.wait, id)
	}
	if c.closed {
		c.mu.Unlock()
		return
	}
	if c.opts.RejoinFor < 0 {
		c.lost = true
		c.mu.Unlock()
		c.post(Event{Type: EventLost})
		return
	}
	c.rejoin = true
	loop := !c.looping
	c.looping = true
	c.mu.Unlock()
	c.post(Event{Type: EventDropped})
	if loop {
		go c.rejoinLoop()
	}
}

// rejoinLoop connects again until the client has a connection, for as
// long as Options.RejoinFor: one at a time, the client's only one.
func (c *Client) rejoinLoop() {
	deadline := time.Now().Add(c.opts.RejoinFor)
	pause := 100 * time.Millisecond
	for {
		err := c.redial(context.Background())
		c.mu.Lock()
		if c.closed || err == nil && c.conn != nil {
			c.looping = false
			c.mu.Unlock()
			return
		}
		c.mu.Unlock()
		if err == nil { // back, and dropped again meanwhile
			deadline = time.Now().Add(c.opts.RejoinFor)
			continue
		}
		if time.Now().Add(pause).After(deadline) {
			break
		}
		time.Sleep(pause)
		pause = min(pause*2, maxRejoinPause)
	}
	c.mu.Lock()
	c.looping = false
	c.rejoin = false
	c.lost = c.conn == nil && !c.closed
	lost := c.lost
	c.mu.Unlock()
	if lost {
		c.post(Event{Type: EventLost})
	}
}

// redial connects again, unless the client has a connection already
// (Rejoin and the rejoin loop each try); as a new client, it attaches the
// sessions the old one had.
func (c *Client) redial(ctx context.Context) error {
	c.dialMu.Lock()
	defer c.dialMu.Unlock()
	c.mu.Lock()
	switch {
	case c.closed:
		c.mu.Unlock()
		return ErrClosed
	case c.conn != nil:
		c.mu.Unlock()
		return nil
	}
	c.mu.Unlock()
	resumed, err := c.dial(ctx)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.rejoin = false
	var sessions []string
	if !resumed {
		for id := range c.attached {
			sessions = append(sessions, id)
		}
	}
	c.mu.Unlock()
	for _, id := range sessions {
		if err := c.Call(ctx, "session.attach", map[string]any{"session_id": id}, nil); IsNotFound(err) {
			c.mu.Lock()
			delete(c.attached, id)
			c.mu.Unlock()
		}
	}
	b, _ := json.Marshal(map[string]bool{"resumed": resumed})
	c.post(Event{Type: EventRejoined, Payload: b})
	return nil
}

// Lost reports whether the client gave up continuing itself: Rejoin
// tries again.
func (c *Client) Lost() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.lost
}

// Rejoin connects again, now, a client that has lost its connection:
// after the rejoin loop's try in progress, if any, which may have
// connected it.
func (c *Client) Rejoin(ctx context.Context) error {
	return c.redial(ctx)
}

// Call calls method with args, which are marshaled as JSON (nil for none),
// and unmarshals its result into out, unless nil.
func (c *Client) Call(ctx context.Context, method string, args, out any) error {
	msg := map[string]any{"type": "request", "method": method}
	if args != nil {
		msg["payload"] = args
	}
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return ErrClosed
	}
	conn := c.conn
	if conn == nil {
		c.mu.Unlock()
		return errUnsent
	}
	c.n++
	id := strconv.FormatUint(c.n, 10)
	ch := make(chan reply, 1)
	c.wait[id] = ch
	c.mu.Unlock()
	msg["id"] = id
	b, err := json.Marshal(msg)
	if err != nil {
		c.forget(id)
		return err
	}
	if err := conn.Write(ctx, websocket.MessageText, b); err != nil {
		c.forget(id)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return errUnsent
	}
	var r reply
	select {
	case r = <-ch:
	case <-ctx.Done():
		c.forget(id)
		return ctx.Err()
	}
	if r.err != nil {
		var e *Error
		if errors.As(r.err, &e) {
			e.Method = method
		}
		return r.err
	}
	if out != nil && len(r.payload) > 0 {
		return json.Unmarshal(r.payload, out)
	}
	return nil
}

func (c *Client) forget(id string) {
	c.mu.Lock()
	delete(c.wait, id)
	c.mu.Unlock()
}

// Subscribe calls fn with each event, in order, on a goroutine of the
// client's own, which fn may make requests on; cancel stops it.
func (c *Client) Subscribe(fn func(Event)) (cancel func()) {
	c.subMu.Lock()
	c.subN++
	n := c.subN
	c.subs[n] = fn
	c.subMu.Unlock()
	return func() {
		c.subMu.Lock()
		delete(c.subs, n)
		c.subMu.Unlock()
	}
}

func (c *Client) post(ev Event) {
	c.evMu.Lock()
	c.evQ = append(c.evQ, ev)
	c.evMu.Unlock()
	c.evCond.Signal()
}

// dispatch hands the events to the subscribers, off the connection's
// goroutine, which reads the responses their requests wait for.
func (c *Client) dispatch() {
	for {
		c.evMu.Lock()
		for len(c.evQ) == 0 {
			c.mu.Lock()
			closed := c.closed
			c.mu.Unlock()
			if closed {
				c.evMu.Unlock()
				return
			}
			c.evCond.Wait()
		}
		evs := c.evQ
		c.evQ = nil
		c.evMu.Unlock()
		for _, ev := range evs {
			c.subMu.Lock()
			fns := make([]func(Event), 0, len(c.subs))
			for n := 1; n <= c.subN; n++ {
				if fn := c.subs[n]; fn != nil {
					fns = append(fns, fn)
				}
			}
			c.subMu.Unlock()
			for _, fn := range fns {
				fn(ev)
			}
		}
	}
}

// Close closes the connection: the server's sessions and their programs
// go on. Streams of it go on too, until closed. It never waits for the
// server: the closing handshake goes on in the background (closeConn).
func (c *Client) Close() error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return nil
	}
	c.closed = true
	conn := c.conn
	c.conn = nil
	for id, ch := range c.wait {
		ch <- reply{err: ErrClosed}
		delete(c.wait, id)
	}
	c.mu.Unlock()
	c.evMu.Lock()
	c.evCond.Broadcast()
	c.evMu.Unlock()
	if conn != nil {
		closeConn(conn)
	}
	return nil
}

// closeConn closes conn as the protocol has it, telling the server, on a
// goroutine: a server that answers no more holds it up for as long as
// the library waits (5 s for each way), never the caller, which may be
// the main thread.
func closeConn(conn *websocket.Conn) {
	go conn.Close(websocket.StatusNormalClosure, "")
}
