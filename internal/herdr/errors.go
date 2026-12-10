package herdr

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"strings"
	"syscall"
)

// Error is an error herdr answered a request with: Code is its kind
// ("pane_not_found", "invalid_params"...), Message says it for people.
type Error struct {
	Method  string
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("herdr: %s: %s (%s)", e.Method, e.Message, e.Code)
}

// IsNotFound reports whether err is herdr's for a workspace, tab or pane
// that does not exist (any more).
func IsNotFound(err error) bool {
	var e *Error
	return errors.As(err, &e) && strings.HasSuffix(e.Code, "_not_found") || errors.Is(err, ErrNoPane)
}

// VersionError is herdr speaking another client protocol than this
// package's ProtocolVersion, or being older than MinVersion: herdr or
// Gocast needs updating (copy.md 23.2). Server is the server's protocol
// (0 unknown), Version its version ("" unknown), Message what it said.
type VersionError struct {
	Server  int
	Version string
	Message string
}

func (e *VersionError) Error() string {
	switch {
	case e.Message != "":
		return "herdr: " + e.Message
	case e.Server != 0:
		return fmt.Sprintf("herdr %s speaks client protocol %d, Gocast %d", e.Version, e.Server, ProtocolVersion)
	}
	return fmt.Sprintf("herdr %s is older than %d.%d.%d", e.Version, MinVersion[0], MinVersion[1], MinVersion[2])
}

// ErrBusy is attaching to a terminal another client controls (herdr's
// `terminal attach`, another Gocast), without taking it over.
var ErrBusy = errors.New("herdr: the terminal has another client")

// ErrNoPane is attaching to a pane that doesn't exist (any more).
var ErrNoPane = errors.New("herdr: no such pane")

// ErrLost is the error of a stream or a subscription whose connection
// dropped, herdr going away.
var ErrLost = errors.New("herdr: connection lost")

// StartError is herdr's server not starting: Err says why, Log is the
// end of what it wrote.
type StartError struct {
	Err error
	Log string
}

func (e *StartError) Error() string {
	if e.Log != "" {
		return fmt.Sprintf("herdr: the server didn't start: %v: %s", e.Err, e.Log)
	}
	return fmt.Sprintf("herdr: the server didn't start: %v", e.Err)
}

func (e *StartError) Unwrap() error { return e.Err }

// Kind is why talking to herdr failed, one reason sentence each
// (copy.md 23.2).
type Kind int

const (
	KindOther        Kind = iota
	KindNotInstalled      // no herdr binary
	KindStart             // its server didn't start
	KindVersion           // a protocol this package doesn't speak
	KindTimeout           // no answer in time
	KindLost              // the connection dropped, or no server
)

func (k Kind) String() string {
	switch k {
	case KindNotInstalled:
		return "notInstalled"
	case KindStart:
		return "start"
	case KindVersion:
		return "version"
	case KindTimeout:
		return "timeout"
	case KindLost:
		return "lost"
	}
	return "other"
}

// Classify is why err happened.
func Classify(err error) Kind {
	var ve *VersionError
	var se *StartError
	var ne net.Error
	switch {
	case err == nil:
		return KindOther
	case errors.As(err, &ve):
		return KindVersion
	case errors.Is(err, ErrNotInstalled):
		return KindNotInstalled
	case errors.As(err, &se):
		return KindStart
	case errors.Is(err, context.DeadlineExceeded), errors.Is(err, os.ErrDeadlineExceeded),
		errors.As(err, &ne) && ne.Timeout():
		return KindTimeout
	case errors.Is(err, ErrLost), errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, syscall.ENOENT), errors.Is(err, syscall.ECONNREFUSED),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE), errors.Is(err, net.ErrClosed):
		return KindLost
	}
	return KindOther
}
