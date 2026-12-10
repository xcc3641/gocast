// Package herdr is a client of herdr (https://herdr.dev), a terminal
// workspace manager whose server runs terminals that outlive the programs
// showing them, as Gocast's own terminal host (package termhost) does: its
// sessions hold workspaces, which hold tabs, which hold panes split from
// one another, a terminal each. The floating terminal can run its tabs
// there: a tab a tab, a split a pane, all in herdr's session "Gocast"
// (SessionName), never the user's default one.
//
// A Server is that session's server, which Ensure starts when none runs,
// detached so that it outlives Gocast. A Client makes requests of its
// socket API, newline-delimited JSON, one request a connection
// (Client.Call), and follows its events (Client.Subscribe). A Stream is a
// pane's terminal on herdr's client socket, in its "direct terminal"
// mode: herdr renders the terminal itself and sends the screen as escape
// sequences, at the size Gocast asks for, which go into a terminal view
// as they come; what is typed goes to the program as it is (wire.go).
package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

// maxLine bounds a line of the socket API: a pane.read or a session
// snapshot runs long.
const maxLine = 16 << 20

// Client makes requests of a herdr server's socket API. Its methods are
// safe for concurrent use.
type Client struct {
	sock string
	n    atomic.Uint64
}

// NewClient is a client of the server whose API socket is sock.
func NewClient(sock string) *Client { return &Client{sock: sock} }

// Socket is the API socket the client connects to.
func (c *Client) Socket() string { return c.sock }

func (c *Client) dial(ctx context.Context) (net.Conn, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.sock)
	if err != nil {
		return nil, fmt.Errorf("herdr: %w", err)
	}
	return conn, nil
}

func (c *Client) request(method string, params any) ([]byte, error) {
	if params == nil {
		params = struct{}{}
	}
	id := "gocast:" + strconv.FormatUint(c.n.Add(1), 10)
	b, err := json.Marshal(struct {
		ID     string `json:"id"`
		Method string `json:"method"`
		Params any    `json:"params"`
	}{id, method, params})
	return append(b, '\n'), err
}

type response struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

// Call makes the request method with params, a value for json.Marshal
// (nil for none), and decodes the result into out (unless nil). An error
// herdr answers is an *Error.
func (c *Client) Call(ctx context.Context, method string, params, out any) error {
	req, err := c.request(method, params)
	if err != nil {
		return err
	}
	conn, err := c.dial(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	defer stop()
	if _, err := conn.Write(req); err != nil {
		return c.ctxErr(ctx, method, err)
	}
	r := bufio.NewReaderSize(conn, 64<<10)
	line, err := readLine(r)
	if err != nil {
		return c.ctxErr(ctx, method, err)
	}
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		return fmt.Errorf("herdr: %s: %w", method, err)
	}
	if resp.Error != nil {
		resp.Error.Method = method
		return resp.Error
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(resp.Result, out); err != nil {
		return fmt.Errorf("herdr: %s: %w", method, err)
	}
	return nil
}

func (c *Client) ctxErr(ctx context.Context, method string, err error) error {
	if ctx.Err() != nil {
		err = ctx.Err()
	}
	return fmt.Errorf("herdr: %s: %w", method, err)
}

func readLine(r *bufio.Reader) ([]byte, error) {
	var line []byte
	for {
		b, err := r.ReadSlice('\n')
		line = append(line, b...)
		if err == nil {
			return line, nil
		}
		if err != bufio.ErrBufferFull {
			return nil, err
		}
		if len(line) > maxLine {
			return nil, fmt.Errorf("herdr: a line longer than %d bytes", maxLine)
		}
	}
}

// Event is an event of herdr's: Type is its name ("tab_created",
// "pane_exited", "layout_updated"...), Data its fields, which name the
// workspace, tab or pane ({"tab": {...}}, {"pane_id": ...}).
type Event struct {
	Type string
	Data json.RawMessage
}

// SyncEvents are the subscriptions Gocast keeps the terminal in step
// with: workspaces made and closed, tabs and panes made, closed, renamed
// and moved, programs exiting, titles changing (pane.updated), and splits
// (layout.updated).
var SyncEvents = []string{
	"workspace.created", "workspace.closed",
	"tab.created", "tab.closed", "tab.renamed", "tab.moved",
	"pane.created", "pane.closed", "pane.updated", "pane.moved", "pane.exited",
	"layout.updated",
}

// Subscription is a subscription to herdr's events.
type Subscription struct {
	conn net.Conn
	done chan struct{}

	mu     sync.Mutex
	err    error
	closed bool
}

// Subscribe subscribes to the events of the types (as SyncEvents names
// them), which go to fn, one at a time, on the subscription's goroutine,
// until it is closed or its connection drops: then Done closes.
func (c *Client) Subscribe(ctx context.Context, types []string, fn func(Event)) (*Subscription, error) {
	type sub struct {
		Type string `json:"type"`
	}
	subs := make([]sub, len(types))
	for i, t := range types {
		subs[i] = sub{t}
	}
	req, err := c.request("events.subscribe", map[string]any{"subscriptions": subs})
	if err != nil {
		return nil, err
	}
	conn, err := c.dial(ctx)
	if err != nil {
		return nil, err
	}
	stop := context.AfterFunc(ctx, func() { conn.SetDeadline(time.Now()) })
	r := bufio.NewReaderSize(conn, 64<<10)
	_, err = conn.Write(req)
	var line []byte
	if err == nil {
		line, err = readLine(r)
	}
	if !stop() || err != nil {
		conn.Close()
		return nil, c.ctxErr(ctx, "events.subscribe", err)
	}
	conn.SetDeadline(time.Time{})
	var resp response
	if err := json.Unmarshal(line, &resp); err != nil {
		conn.Close()
		return nil, fmt.Errorf("herdr: events.subscribe: %w", err)
	}
	if resp.Error != nil {
		conn.Close()
		resp.Error.Method = "events.subscribe"
		return nil, resp.Error
	}
	s := &Subscription{conn: conn, done: make(chan struct{})}
	go s.run(r, fn)
	return s, nil
}

func (s *Subscription) run(r *bufio.Reader, fn func(Event)) {
	defer close(s.done)
	for {
		line, err := readLine(r)
		if err != nil {
			s.mu.Lock()
			if !s.closed {
				s.err = fmt.Errorf("%w: %v", ErrLost, err)
			}
			s.mu.Unlock()
			s.conn.Close()
			return
		}
		var ev struct {
			Event string          `json:"event"`
			Data  json.RawMessage `json:"data"`
		}
		if json.Unmarshal(line, &ev) != nil || ev.Event == "" {
			continue
		}
		fn(Event{Type: ev.Event, Data: ev.Data})
	}
}

// Done closes once the subscription ended.
func (s *Subscription) Done() <-chan struct{} { return s.done }

// Err is why the subscription ended: nil when Close ended it, else
// wrapping ErrLost.
func (s *Subscription) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Close ends the subscription.
func (s *Subscription) Close() error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return s.conn.Close()
}
