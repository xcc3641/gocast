package herdr

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// fakeHerdr is a herdr server of a test's own, in a folder of its own
// (its ConfigHome): its API socket answers the methods in api (ping with
// protocol, the others with {}), keeps the requests, and keeps the
// subscriptions open for emit; its client socket welcomes clients at
// version, or refuses them (welcomeErr), lets them control a pane as
// attach says, and keeps what they send.
type fakeHerdr struct {
	home string // ConfigHome
	dir  string // the session's folder

	mu         sync.Mutex
	protocol   int
	version    int
	welcomeErr string
	// attach is the reason to refuse attaching to the pane, "" to accept.
	attach   func(pane string, takeover bool) string
	api      map[string]func(params json.RawMessage) (any, *Error)
	requests []fakeRequest
	subs     []net.Conn
	clients  []*fakeClient
	newConn  chan *fakeClient
	lns      []net.Listener
}

type fakeRequest struct {
	Method string
	Params map[string]any
}

// fakeClient is a client connection of the fake: msgs are what it sent
// after its hello and control.
type fakeClient struct {
	conn     net.Conn
	pane     string
	takeover bool
	hello    clientMsg
	msgs     chan clientMsg
}

// clientMsg is a client message, as the fake decodes it.
type clientMsg struct {
	kind                     uint64
	data                     []byte
	cols, rows, cellW, cellH uint64
	version                  uint64
	target                   string
	takeover                 bool
	up                       bool
	lines                    uint64
}

func newFakeHerdr(t *testing.T) *fakeHerdr {
	t.Helper()
	// A Unix socket's path is short: t.TempDir's are too long on macOS.
	home, err := os.MkdirTemp("/tmp", "hf")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(home) })
	f := &fakeHerdr{
		home:     home,
		dir:      filepath.Join(home, "herdr", "sessions", SessionName),
		protocol: ProtocolVersion,
		version:  ProtocolVersion,
		api:      map[string]func(json.RawMessage) (any, *Error){},
		newConn:  make(chan *fakeClient, 8),
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(f.stop)
	return f
}

// server is a Server of the fake's folder.
func (f *fakeHerdr) server() *Server {
	return &Server{Bin: "/bin/sleep", ConfigHome: f.home, Env: []string{"HOME=/nonexistent"}}
}

// listen starts listening on both sockets.
func (f *fakeHerdr) listen(t *testing.T) {
	t.Helper()
	api, err := net.Listen("unix", filepath.Join(f.dir, "herdr.sock"))
	if err != nil {
		t.Fatal(err)
	}
	cl, err := net.Listen("unix", filepath.Join(f.dir, "herdr-client.sock"))
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.lns = append(f.lns, api, cl)
	f.mu.Unlock()
	go accept(api, f.serveAPI)
	go accept(cl, f.serveClient)
}

func accept(ln net.Listener, serve func(net.Conn)) {
	for {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		go serve(c)
	}
}

func (f *fakeHerdr) stop() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, ln := range f.lns {
		ln.Close()
	}
	for _, c := range f.subs {
		c.Close()
	}
	for _, c := range f.clients {
		c.conn.Close()
	}
}

func (f *fakeHerdr) serveAPI(c net.Conn) {
	r := bufio.NewReader(c)
	line, err := r.ReadBytes('\n')
	if err != nil {
		c.Close()
		return
	}
	var req struct {
		ID     string          `json:"id"`
		Method string          `json:"method"`
		Params json.RawMessage `json:"params"`
	}
	json.Unmarshal(line, &req)
	var params map[string]any
	json.Unmarshal(req.Params, &params)
	f.mu.Lock()
	f.requests = append(f.requests, fakeRequest{req.Method, params})
	h := f.api[req.Method]
	protocol := f.protocol
	f.mu.Unlock()
	var result any = map[string]any{"type": "ok"}
	var e *Error
	switch {
	case h != nil:
		result, e = h(req.Params)
	case req.Method == "ping":
		result = map[string]any{"type": "pong", "version": "0.9.5", "protocol": protocol}
	case req.Method == "events.subscribe":
		result = map[string]any{"type": "subscription_started"}
	}
	var b []byte
	if e != nil {
		b, _ = json.Marshal(map[string]any{"id": req.ID, "error": e})
	} else {
		b, _ = json.Marshal(map[string]any{"id": req.ID, "result": result})
	}
	c.Write(append(b, '\n'))
	if req.Method == "events.subscribe" && e == nil {
		f.mu.Lock()
		f.subs = append(f.subs, c)
		f.mu.Unlock()
		return
	}
	c.Close()
}

// emit sends an event to the subscriptions.
func (f *fakeHerdr) emit(event string, data any) {
	b, _ := json.Marshal(map[string]any{"event": event, "data": data})
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.subs {
		c.Write(append(b, '\n'))
	}
}

func (f *fakeHerdr) serveClient(c net.Conn) {
	fc := &fakeClient{conn: c, msgs: make(chan clientMsg, 64)}
	f.mu.Lock()
	f.clients = append(f.clients, fc)
	version, welcomeErr, attach := f.version, f.welcomeErr, f.attach
	f.mu.Unlock()
	hello, err := readClientMsg(c)
	if err != nil || hello.kind != cmTerminalHello {
		c.Close()
		return
	}
	fc.hello = hello
	var e encoder
	e.uint(smWelcome)
	e.uint(uint64(version))
	e.uint(encodingTerminalAnsi)
	if welcomeErr != "" {
		e.bool(true)
		e.bytes([]byte(welcomeErr))
	} else {
		e.bool(false)
	}
	c.Write(e.frame())
	if welcomeErr != "" {
		c.Close()
		return
	}
	ctl, err := readClientMsg(c)
	if err != nil || ctl.kind != cmControlTerminal {
		c.Close()
		return
	}
	fc.pane, fc.takeover = ctl.target, ctl.takeover
	if attach != nil {
		if reason := attach(ctl.target, ctl.takeover); reason != "" {
			c.Write(shutdownMsg(reason))
			c.Close()
			return
		}
	}
	// As herdr does: the modes, then the screen in full.
	c.Write(mouseCaptureMsg(false))
	c.Write(keyboardMsg(1, 0))
	c.Write(frameMsg(1, int(hello.cols), int(hello.rows), true, []byte("\x1b[2J$ ")))
	f.newConn <- fc
	for {
		m, err := readClientMsg(c)
		if err != nil {
			close(fc.msgs)
			return
		}
		if m.kind == cmDetach {
			c.Write(shutdownMsg("detached"))
		}
		fc.msgs <- m
	}
}

// next is the next client that attached.
func (f *fakeHerdr) next(t *testing.T) *fakeClient {
	t.Helper()
	select {
	case c := <-f.newConn:
		return c
	case <-time.After(5 * time.Second):
		t.Fatal("no client attached")
	}
	return nil
}

// recv is the next message the client sent.
func (c *fakeClient) recv(t *testing.T) clientMsg {
	t.Helper()
	select {
	case m, ok := <-c.msgs:
		if !ok {
			t.Fatal("client gone")
		}
		return m
	case <-time.After(5 * time.Second):
		t.Fatal("no message")
	}
	return clientMsg{}
}

func readClientMsg(r io.Reader) (clientMsg, error) {
	var hdr [4]byte
	if _, err := io.ReadFull(r, hdr[:]); err != nil {
		return clientMsg{}, err
	}
	b := make([]byte, int(hdr[0])|int(hdr[1])<<8|int(hdr[2])<<16|int(hdr[3])<<24)
	if _, err := io.ReadFull(r, b); err != nil {
		return clientMsg{}, err
	}
	d := &decoder{b: b}
	m := clientMsg{kind: d.uint()}
	switch m.kind {
	case cmTerminalHello:
		m.version = d.uint()
		m.cols, m.rows, m.cellW, m.cellH = d.uint(), d.uint(), d.uint(), d.uint()
		d.bool()
	case cmInput:
		m.data = d.bytes()
	case cmResize:
		m.cols, m.rows, m.cellW, m.cellH = d.uint(), d.uint(), d.uint(), d.uint()
		d.bool()
	case cmControlTerminal:
		m.target = string(d.bytes())
		m.takeover = d.bool()
	case cmAttachScroll:
		d.uint()
		m.up = d.uint() == 0
		m.lines = d.uint()
		d.bool()
		d.bool()
		d.u8()
	}
	return m, d.err
}

func frameMsg(seq uint64, w, h int, full bool, data []byte) []byte {
	var e encoder
	e.uint(smTerminal)
	e.uint(seq)
	e.uint(uint64(w))
	e.uint(uint64(h))
	e.bool(full)
	e.bytes(data)
	return e.frame()
}

func shutdownMsg(reason string) []byte {
	var e encoder
	e.uint(smServerShutdown)
	e.bool(true)
	e.bytes([]byte(reason))
	return e.frame()
}

func mouseCaptureMsg(on bool) []byte {
	var e encoder
	e.uint(smMouseCapture)
	e.bool(on)
	e.bool(false)
	return e.frame()
}

func keyboardMsg(flags uint64, level byte) []byte {
	var e encoder
	e.uint(smDirectTerminalKeyboardProtocol)
	e.uint(flags)
	e.b = append(e.b, level)
	return e.frame()
}

func ctxT(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	return ctx
}
