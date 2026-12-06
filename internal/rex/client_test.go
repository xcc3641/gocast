package rex

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"
)

func fakeClient(t *testing.T, f *fakeRex) *Client {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	c, err := Connect(ctx, f.sock, Options{Info: ClientInfo{Kind: "app", Name: "Gocast test"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

// events keeps the client's events of the types given.
func events(c *Client, types ...string) func() []string {
	var mu sync.Mutex
	var got []string
	c.Subscribe(func(ev Event) {
		for _, ty := range types {
			if ev.Type == ty {
				mu.Lock()
				got = append(got, ev.Type)
				mu.Unlock()
			}
		}
	})
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), got...)
	}
}

// Rejoin while the client continues itself after a drop makes no second
// connection: it waits for the rejoin loop's try, which connected it, and
// the client comes back once, on one connection.
func TestRejoinWhileRejoining(t *testing.T) {
	f := newFakeRex(t)
	c := fakeClient(t, f)
	got := events(c, EventDropped, EventRejoined)
	f.mu.Lock()
	f.helloDelay = 300 * time.Millisecond // the loop's try in progress as Rejoin comes
	f.mu.Unlock()
	f.drop()
	eventually(t, "the drop", func() bool { return len(got()) == 1 })
	time.Sleep(150 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := c.Rejoin(ctx); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the rejoin", func() bool { return len(got()) >= 2 })
	time.Sleep(400 * time.Millisecond) // a second dial would land by now
	if n := f.liveConns(); n != 1 {
		t.Errorf("%d connections open, want 1", n)
	}
	if g := got(); len(g) != 2 || g[1] != EventRejoined {
		t.Errorf("events %q, want one drop, one rejoin", g)
	}
	if err := c.Call(ctx, "session.list", nil, nil); err != nil {
		t.Errorf("a request after: %v", err)
	}
}

// Closing a client, or a stream, never waits for the server's side of
// the closing handshake: a server that no longer reads holds up nothing.
func TestCloseNeverWaits(t *testing.T) {
	f := newFakeRex(t)
	c := fakeClient(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	f.mu.Lock()
	f.deafData = true
	f.mu.Unlock()
	s, err := c.AttachSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Attach(ctx, "b1", StreamOptions{Decoder: nopDecoder{}})
	if err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	f.deaf = true
	f.mu.Unlock()
	f.drop() // back on a connection the server no longer reads
	eventually(t, "the deaf connection", func() bool { return f.welcomed() == 2 && f.liveConns() == 1 })
	time.Sleep(50 * time.Millisecond) // the client took it
	start := time.Now()
	st.Close()
	c.Close()
	if d := time.Since(start); d > time.Second {
		t.Errorf("closing took %v", d)
	}
}

// nopDecoder decodes nothing: the fake server sends no snapshot.
type nopDecoder struct{}

func (nopDecoder) Decode([]byte) (Snapshot, int, error) { return Snapshot{}, 0, ErrIncomplete }

// Typing while the client is out of reach waits, in order, and goes once
// it is back, rather than being lost.
func TestStreamKeepsTypingWhileLost(t *testing.T) {
	f := newFakeRex(t)
	c := fakeClient(t, f)
	got := events(c, EventDropped)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.AttachSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Attach(ctx, "b1", StreamOptions{Decoder: nopDecoder{}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	f.mu.Lock()
	f.helloDelay = 300 * time.Millisecond
	f.mu.Unlock()
	f.drop()
	eventually(t, "the drop", func() bool { return len(got()) == 1 })
	st.Write([]byte("ec"))
	st.Write([]byte("ho hi\r"))
	eventually(t, "the typing", func() bool {
		var typed strings.Builder
		for _, p := range f.called(terminalCreator + ".write") {
			var a struct {
				Args struct {
					Data string `json:"data"`
				} `json:"args"`
			}
			json.Unmarshal(p, &a)
			typed.WriteString(a.Args.Data)
		}
		return typed.String() == "echo hi\r"
	})
}

// A stream whose client closed ends: what it read, then io.EOF, its
// typing refused.
func TestStreamEndsWithClient(t *testing.T) {
	f := newFakeRex(t)
	c := fakeClient(t, f)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	s, err := c.AttachSession(ctx, "s1")
	if err != nil {
		t.Fatal(err)
	}
	st, err := s.Attach(ctx, "b1", StreamOptions{Decoder: nopDecoder{}})
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.Bind(func(int, int) {})
	c.Close()
	st.Write([]byte("x"))
	done := make(chan error, 1)
	go func() {
		_, err := st.Read(make([]byte, 16))
		done <- err
	}()
	select {
	case err := <-done:
		if err != io.EOF {
			t.Fatalf("read: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the stream goes on")
	}
	if _, _, _, _, err := st.Ended(); !errors.Is(err, ErrClosed) {
		t.Errorf("ended with %v", err)
	}
	if _, err := st.Write([]byte("y")); err == nil {
		t.Error("typing taken after the end")
	}
}
