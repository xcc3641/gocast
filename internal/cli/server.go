package cli

import (
	"errors"
	"log"
	"net"
	"os"
	"sync"
	"time"
)

// How long Gocast waits for a command's request and to send its reply,
// and how long after a relaunch began the command waits for it rather
// than opening Gocast itself.
const (
	messageWait  = 10 * time.Second
	relaunchWait = 10 * time.Second
)

// Handler carries out a request and answers it. It calls begin first, just
// before it does anything of it, and does nothing when that is false: the
// command is gone, and its user may run it again.
type Handler func(req Request, begin func() bool) Reply

// Server answers the commands in Gocast.
type Server struct {
	path    string
	version string
	handle  Handler

	mu     sync.Mutex
	l      net.Listener
	closed bool
}

// Serve listens at path (SocketPath) for the commands, and has handle
// answer each, on a goroutine of its own. Version is Gocast's, for its
// replies.
func Serve(path, version string, handle Handler) (*Server, error) {
	l, err := Listen(path)
	if err != nil {
		return nil, err
	}
	s := &Server{path: path, version: version, handle: handle, l: l}
	go s.accept()
	return s, nil
}

// Close takes no more commands. Relaunching, Gocast comes back by itself:
// the socket stays, as of now, for a command run meanwhile to wait for it
// rather than open Gocast in the middle of its update (relaunching).
func (s *Server) Close(relaunching bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return
	}
	s.closed = true
	s.l.Close()
	if relaunching {
		now := time.Now()
		_ = os.Chtimes(s.path, now, now)
		return
	}
	_ = os.Remove(s.path)
}

// relaunching reports whether the Gocast that listened at path began to
// relaunch a moment ago (Server.Close).
func relaunching(path string, now time.Time) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	age := now.Sub(fi.ModTime())
	return age > -relaunchWait && age < relaunchWait
}

func (s *Server) accept() {
	var wait time.Duration
	for {
		c, err := s.l.Accept()
		if errors.Is(err, net.ErrClosed) {
			return
		}
		if err != nil { // too many files open: waited out
			wait = min(max(2*wait, 5*time.Millisecond), time.Second)
			time.Sleep(wait)
			continue
		}
		wait = 0
		go s.serve(c)
	}
}

// serve answers the one request of c.
func (s *Server) serve(c net.Conn) {
	defer c.Close()
	if err := checkPeer(c); err != nil {
		log.Printf("command: refused: %v", err)
		return
	}
	_ = c.SetReadDeadline(time.Now().Add(messageWait))
	var req Request
	var rep Reply
	switch err := readMessage(c, &req); {
	case errors.Is(err, errProtocol):
		rep.Error = CodeProtocol
	case err != nil: // gone, or no command
		return
	default:
		rep = s.handle(req, func() bool {
			_ = c.SetWriteDeadline(time.Now().Add(time.Second))
			return writeMessage(c, Reply{Protocol: Protocol, Begun: true}) == nil
		})
	}
	rep.Protocol, rep.Version = Protocol, s.version
	_ = c.SetWriteDeadline(time.Now().Add(messageWait))
	if err := writeMessage(c, rep); err != nil {
		log.Printf("command: %s: %v", req.Op, err)
	}
}
