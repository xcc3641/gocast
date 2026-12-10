package herdr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"gocast/internal/termhost"
)

// What Ensure starts herdr's server with, which tests replace.
var sysStart = termhost.StartDetached

const (
	// pingTimeout bounds a ping of a server that runs.
	pingTimeout = 2 * time.Second
	// startTimeout is how long a server started has to answer, when the
	// context doesn't say.
	startTimeout = 10 * time.Second
	startPoll    = 50 * time.Millisecond
)

// Server is the server of herdr's session "Gocast" (SessionName), or
// another of Gocast's: its folder, sockets, and how Ensure starts it.
type Server struct {
	// Bin is the herdr binary (Find).
	Bin string
	// Session is the session's name, SessionName when "": ASCII letters,
	// digits, '.', '_' and '-', as herdr takes.
	Session string
	// ConfigHome is the XDG_CONFIG_HOME the server is started with and
	// found in: the environment's when "".
	ConfigHome string
	// Env is the environment the server starts with, and its panes'
	// programs: os.Environ() when nil. What points herdr at another
	// session goes (serverEnv).
	Env []string
	// Log is the file the output of a server Ensure starts goes to,
	// appended to: nowhere when "". herdr logs in Dir itself.
	Log string

	mu      sync.Mutex
	started int // the process ID of the server Ensure last started
}

// starting holds, by session folder (Server.Dir), the turn to start its
// server: the Servers of a session, made each time Gocast connects, or
// for Settings, don't start two at once.
var starting sync.Map // string → chan struct{}

// lockSession waits for the turn to start the server of the session
// folder dir, till ctx is done; unlock gives it back.
func lockSession(ctx context.Context, dir string) (unlock func(), err error) {
	v, _ := starting.LoadOrStore(dir, make(chan struct{}, 1))
	turn := v.(chan struct{})
	select {
	case turn <- struct{}{}:
		return func() { <-turn }, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("herdr: waiting to start its server: %w", ctx.Err())
	}
}

// DefaultServer is the user's herdr's session "Gocast": with the herdr
// Find finds, and EnvConfigHome's configuration folder, when set.
func DefaultServer() (*Server, error) {
	bin, err := Find()
	if err != nil {
		return nil, err
	}
	return &Server{Bin: bin, ConfigHome: sysGetenv(EnvConfigHome)}, nil
}

func (s *Server) env() []string {
	env := s.Env
	if env == nil {
		env = os.Environ()
	}
	return serverEnv(env, s.ConfigHome)
}

// session is the session's name.
func (s *Server) session() string {
	if s.Session == "" {
		return SessionName
	}
	return s.Session
}

// Dir is the session's folder, where herdr keeps its sockets, log and
// state: sessions/Gocast in herdr's configuration folder.
func (s *Server) Dir() string {
	env := s.env()
	home, err := configHome(func(k string) string {
		for i := len(env) - 1; i >= 0; i-- {
			if v, ok := strings.CutPrefix(env[i], k+"="); ok {
				return v
			}
		}
		return ""
	})
	if err != nil {
		return ""
	}
	return filepath.Join(home, "sessions", s.session())
}

// APISocket is the socket of the server's API (Client).
func (s *Server) APISocket() string { return filepath.Join(s.Dir(), "herdr.sock") }

// ClientSocket is the socket its clients attach on (Stream).
func (s *Server) ClientSocket() string { return filepath.Join(s.Dir(), "herdr-client.sock") }

// Client is a client of the server's API.
func (s *Server) Client() *Client { return NewClient(s.APISocket()) }

// Ensure makes sure the server runs, starting it when none does, detached
// so that it outlives Gocast, and waiting till it answers. A server that
// runs another client protocol, or a herdr older than MinVersion, is a
// *VersionError; one that won't start a *StartError.
func (s *Server) Ensure(ctx context.Context) (Pong, error) {
	p, err := s.Ping(ctx)
	if err == nil || Classify(err) != KindLost {
		return p, err
	}
	// None answers: start it, one at a time, unless one started
	// meanwhile.
	unlock, err := lockSession(ctx, filepath.Clean(s.Dir()))
	if err != nil {
		return Pong{}, err
	}
	defer unlock()
	p, err = s.Ping(ctx)
	if err == nil || Classify(err) != KindLost {
		return p, err
	}
	// No one listens: start it.
	if !isExecutable(s.Bin) {
		return Pong{}, fmt.Errorf("%w: %s", ErrNotInstalled, s.Bin)
	}
	v, err := Version(ctx, s.Bin)
	if err != nil {
		return Pong{}, &StartError{Err: err}
	}
	if !Supported(v) {
		return Pong{}, &VersionError{Version: v}
	}
	exited, err := s.start()
	if err != nil {
		return Pong{}, &StartError{Err: err}
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, startTimeout)
		defer cancel()
	}
	t := time.NewTicker(startPoll)
	defer t.Stop()
	for {
		select {
		case <-exited:
			return Pong{}, &StartError{Err: errors.New("it exited"), Log: s.logTail()}
		case <-ctx.Done():
			return Pong{}, &StartError{Err: ctx.Err(), Log: s.logTail()}
		case <-t.C:
		}
		if p, err := s.Ping(ctx); err == nil || Classify(err) != KindLost {
			return p, err
		}
	}
}

// Ping pings the server without starting it, and turns down one of
// another protocol (a *VersionError); with none running, its error is
// KindLost.
func (s *Server) Ping(ctx context.Context) (Pong, error) {
	ctx, cancel := context.WithTimeout(ctx, pingTimeout)
	defer cancel()
	p, err := s.Client().Ping(ctx)
	if err != nil {
		return p, err
	}
	if p.Protocol != ProtocolVersion {
		return p, &VersionError{Server: p.Protocol, Version: p.Version}
	}
	return p, nil
}

// start starts the server, returning what closes when it exits.
func (s *Server) start() (<-chan struct{}, error) {
	out, err := s.openLog()
	if err != nil {
		return nil, err
	}
	defer out.Close()
	argv := []string{s.Bin, "--session", s.session(), "server"}
	p, err := sysStart(argv, s.env(), out)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.started = p.Pid
	s.mu.Unlock()
	exited := make(chan struct{})
	go func() {
		_, _ = p.Wait() // no zombie while Gocast runs
		close(exited)
	}()
	return exited, nil
}

func (s *Server) openLog() (*os.File, error) {
	if s.Log == "" {
		return os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	}
	// Cut short once it grew past a megabyte.
	if fi, err := os.Stat(s.Log); err == nil && fi.Size() > 1<<20 {
		_ = os.Truncate(s.Log, 0)
	}
	return os.OpenFile(s.Log, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
}

// logTail is the end of what a server started wrote, for a StartError.
func (s *Server) logTail() string {
	if s.Log == "" {
		return ""
	}
	f, err := os.Open(s.Log)
	if err != nil {
		return ""
	}
	defer f.Close()
	const n = 1 << 10
	if fi, err := f.Stat(); err == nil && fi.Size() > n {
		f.Seek(-n, io.SeekEnd)
	}
	b, _ := io.ReadAll(f)
	return strings.TrimSpace(string(b))
}
