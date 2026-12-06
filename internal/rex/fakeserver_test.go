package rex

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/coder/websocket"
)

// fakeRex is a Rex server of a test's own, on a Unix socket in a folder
// of its own: it welcomes control connections (continuing the client,
// resumed), answers every request (session.attach and data.connect as
// the server would, the others with {}), and keeps the requests; it
// welcomes data connections and sends nothing on them.
type fakeRex struct {
	sock string

	mu sync.Mutex
	// helloDelay holds up the welcome of each control connection but the
	// first; deaf stops reading the control connections welcomed from
	// then, deafData the data connections, so that a close handshake is
	// never answered.
	helloDelay time.Duration
	// version is what server.version answers: nothing when "".
	version string
	// close, when set, closes each control connection after its hello
	// with this status and reason in place of a welcome.
	close       websocket.StatusCode
	closeReason string
	deaf        bool
	deafData    bool
	accepted    int
	live        map[*websocket.Conn]bool
	requests    []fakeRequest
}

type fakeRequest struct {
	Method  string
	Payload json.RawMessage
}

func newFakeRex(t *testing.T) *fakeRex {
	t.Helper()
	// A Unix socket's path is short: t.TempDir's are too long on macOS.
	dir, err := os.MkdirTemp("/tmp", "rexfake")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	f := &fakeRex{sock: filepath.Join(dir, "s.sock"), live: map[*websocket.Conn]bool{}}
	ln, err := net.Listen("unix", f.sock)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/control", f.control)
	mux.HandleFunc("/api/data", f.data)
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() {
		f.drop()
		srv.Close()
	})
	return f
}

func (f *fakeRex) control(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{controlProtocol}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := context.Background()
	if _, _, err := conn.Read(ctx); err != nil { // the hello
		return
	}
	f.mu.Lock()
	if f.close != 0 {
		st, reason := f.close, f.closeReason
		f.mu.Unlock()
		conn.Close(st, reason)
		return
	}
	f.accepted++
	delay := f.helloDelay
	if f.accepted == 1 {
		delay = 0
	}
	f.mu.Unlock()
	time.Sleep(delay)
	b, _ := json.Marshal(map[string]any{
		"type": "welcome", "protocol": controlProtocol, "api_revision": APIRevision,
		"client": map[string]any{"id": "c1", "reconnect_token": "token", "resumed": true},
	})
	if conn.Write(ctx, websocket.MessageText, b) != nil {
		return
	}
	f.mu.Lock()
	f.live[conn] = true
	deaf := f.deaf
	f.mu.Unlock()
	defer func() {
		f.mu.Lock()
		delete(f.live, conn)
		f.mu.Unlock()
	}()
	if deaf {
		<-r.Context().Done()
		return
	}
	for {
		_, b, err := conn.Read(ctx)
		if err != nil {
			return
		}
		var m struct {
			ID      string          `json:"id"`
			Method  string          `json:"method"`
			Payload json.RawMessage `json:"payload"`
		}
		if json.Unmarshal(b, &m) != nil {
			continue
		}
		f.mu.Lock()
		f.requests = append(f.requests, fakeRequest{m.Method, m.Payload})
		f.mu.Unlock()
		var out any = map[string]any{}
		switch m.Method {
		case "session.attach":
			out = map[string]any{"view": map[string]any{"session_id": "s1", "revision": 1}}
		case "server.version":
			f.mu.Lock()
			if f.version != "" {
				out = map[string]any{"rex_version": f.version, "platform": "darwin_arm64"}
			}
			f.mu.Unlock()
		case "data.connect":
			out = map[string]any{"ticket": base64.RawURLEncoding.EncodeToString(make([]byte, 16))}
		}
		p, _ := json.Marshal(out)
		resp, _ := json.Marshal(wireMsg{Type: "response", ID: m.ID, Payload: p})
		if conn.Write(ctx, websocket.MessageText, resp) != nil {
			return
		}
	}
}

func (f *fakeRex) data(w http.ResponseWriter, r *http.Request) {
	conn, err := websocket.Accept(w, r, &websocket.AcceptOptions{Subprotocols: []string{dataProtocol}})
	if err != nil {
		return
	}
	defer conn.CloseNow()
	ctx := context.Background()
	if _, _, err := conn.Read(ctx); err != nil { // HELLO or RESUME
		return
	}
	welcome := make([]byte, welcomeLen)
	welcome[0] = msgWelcome
	if conn.Write(ctx, websocket.MessageBinary, welcome) != nil {
		return
	}
	f.mu.Lock()
	deaf := f.deafData
	f.mu.Unlock()
	if deaf {
		<-r.Context().Done()
		return
	}
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
	}
}

// drop drops the control connections, as a server gone away would.
func (f *fakeRex) drop() {
	f.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(f.live))
	for c := range f.live {
		conns = append(conns, c)
	}
	f.mu.Unlock()
	for _, c := range conns {
		c.CloseNow()
	}
}

// welcomed is how many control connections the server welcomed.
func (f *fakeRex) welcomed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.accepted
}

// liveConns is how many control connections the server has open.
func (f *fakeRex) liveConns() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.live)
}

// called returns the payloads of the requests for method, in order.
func (f *fakeRex) called(method string) []json.RawMessage {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []json.RawMessage
	for _, r := range f.requests {
		if r.Method == method {
			out = append(out, r.Payload)
		}
	}
	return out
}

// eventually waits up to 3 s for cond.
func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if cond() {
			return
		}
	}
	t.Fatalf("waited in vain for %s", what)
}
