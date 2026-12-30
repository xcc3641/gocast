// Package cli is the gocast command (copy.md 26): the same executable as
// the app, run through a link named gocast, Contents/Resources/bin/gocast
// in the bundle, itself linked from a folder on the PATH. It reads its
// arguments, asks the running Gocast over a Unix socket in the data
// folder, opening Gocast in the background when none runs, and prints the
// answer. It never touches the notes' files, and starts no UI.
//
// The other side is internal/app/remote.go, over this package's Server
// (docs/dev-notes.md, "The gocast command").
package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"gocast/locales"
)

// Name is the command's name.
const Name = "gocast"

// Invoked reports whether the executable was run as the gocast command,
// and the executable itself, its links resolved: run through a link named
// gocast, in any letter case, as the disk tells none apart, or one that
// leads to such a link. Not the name alone: go build names a development
// build gocast.
func Invoked() (exe string, ok bool) {
	p, err := os.Executable() // as it was run: macOS follows no link
	if err != nil {
		return "", false
	}
	return invokedAs(p)
}

func invokedAs(p string) (exe string, ok bool) {
	for link := p; ; {
		to, err := os.Readlink(link)
		if err != nil {
			return "", false // no link, nor any before it was named so
		}
		if strings.EqualFold(filepath.Base(link), Name) {
			break
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(link), to)
		}
		link = to
	}
	exe, err := filepath.EvalSymlinks(p)
	return exe, err == nil
}

// Command is a run of the gocast command.
type Command struct {
	Args   []string
	Stdin  *os.File
	Stdout io.Writer
	Stderr io.Writer
	// Version is this Gocast's; Locale the language it would show, for
	// what is said without one running.
	Version, Locale string
	// Gocast is the Gocast to ask.
	Gocast *Gocast
}

// Run runs the command, and returns its exit code: 0, 1 when what it asks
// for failed, 2 when its arguments make no sense.
func (c *Command) Run() int {
	out := &output{w: c.Stdout}
	c.Stdout = out
	m := locales.In(c.Locale)
	cmd, f := parse(c.Args)
	switch {
	case f != nil:
	case cmd.help:
		fmt.Fprintln(c.Stdout, m.CliHelp())
	case cmd.version:
		fmt.Fprintln(c.Stdout, Name, c.Version)
	default:
		if f = c.readText(&cmd); f != nil {
			break
		}
		var rep Reply
		if rep, f = c.ask(cmd); rep.Locale != "" {
			m = locales.In(rep.Locale)
		}
		if f == nil {
			f = c.print(m, cmd, rep)
		}
	}
	if f == nil && out.err != nil { // the disk is full, say
		f = failed(locales.Messages.CliOutputFailed)
	}
	if f == nil {
		return 0
	}
	fmt.Fprintf(c.Stderr, "%s: %s\n", Name, f.say(m))
	if f.lines != nil {
		for _, l := range f.lines(m) {
			fmt.Fprintln(c.Stderr, l)
		}
	}
	return f.status
}

// output is the standard output, and the first thing that went wrong
// writing there.
type output struct {
	w   io.Writer
	err error
}

func (o *output) Write(b []byte) (int, error) {
	n, err := o.w.Write(b)
	if o.err == nil {
		o.err = err
	}
	return n, err
}

// readText checks the text to write, reading it from the standard input
// when no argument gives it: from a pipe or a file, never waiting for
// someone to type.
func (c *Command) readText(cmd *command) *failure {
	if op := cmd.req.Op; op != OpAdd && op != OpAppend {
		return nil
	}
	if cmd.input {
		if fi, err := c.Stdin.Stat(); err != nil || fi.Mode()&os.ModeCharDevice != 0 {
			return usage(locales.Messages.CliNoText)
		}
		b, err := io.ReadAll(io.LimitReader(c.Stdin, MaxText+1))
		if err != nil {
			return failed(locales.Messages.CliNotText)
		}
		b = bytes.TrimSuffix(b, []byte("\n"))
		b = bytes.TrimSuffix(b, []byte("\r"))
		cmd.req.Text = string(b)
	}
	switch CheckText(cmd.req.Text) {
	case CodeEmpty:
		return usage(locales.Messages.CliNoText)
	case CodeNotText:
		return failed(locales.Messages.CliNotText)
	case CodeTooLong:
		return failed(locales.Messages.CliTooLong)
	}
	return nil
}

// CheckText says what keeps text from being written, "" for nothing: it
// is blank, isn't text (not UTF-8, or with a NUL), or is over MaxText.
func CheckText(text string) Code {
	switch {
	case len(text) > MaxText:
		return CodeTooLong
	case !utf8.ValidString(text) || strings.IndexByte(text, 0) >= 0:
		return CodeNotText
	case strings.TrimSpace(text) == "":
		return CodeEmpty
	}
	return ""
}

// ask sends the request to Gocast.
func (c *Command) ask(cmd command) (Reply, *failure) {
	rep, err := c.Gocast.Ask(cmd.req)
	switch {
	case errors.Is(err, errUpdated):
		return rep, failed(locales.Messages.CliUpdated)
	case errors.Is(err, errNoAnswer):
		return rep, failed(func(m locales.Messages) string { return m.CliNoAnswer(Name + " " + cmd.name) })
	case err != nil:
		return rep, failed(locales.Messages.CliCantOpen)
	}
	input := cmd.req.Note
	switch rep.Error {
	case "":
		return rep, nil
	case CodeProtocol:
		return rep, failed(locales.Messages.CliUpdated)
	case CodeNotFound:
		return rep, failed(func(m locales.Messages) string { return m.CliNotFound(input) })
	case CodeAmbiguous:
		return rep, &failure{
			status: statusFailed,
			say:    func(m locales.Messages) string { return m.CliAmbiguous(strconv.Itoa(len(rep.Notes)), input) },
			lines: func(m locales.Messages) []string {
				var out []string
				for _, n := range rep.Notes {
					out = append(out, noteLine(m, n))
				}
				return out
			},
		}
	case CodeEmpty:
		return rep, failed(locales.Messages.CliNoText)
	case CodeNotText:
		return rep, failed(locales.Messages.CliNotText)
	case CodeTooLong:
		return rep, failed(locales.Messages.CliTooLong)
	case CodeSave:
		return rep, failed(locales.Messages.CliSaveFailed)
	case CodeAwake:
		return rep, failed(locales.Messages.CliAwakeFailed)
	}
	// It took too long, or an error this version doesn't know.
	return rep, failed(func(m locales.Messages) string { return m.CliNoAnswer(Name + " " + cmd.name) })
}

// print prints the answer (copy.md 26.2, 26.4).
func (c *Command) print(m locales.Messages, cmd command, rep Reply) *failure {
	note := rep.Note
	if note == nil {
		note = &Note{}
	}
	switch cmd.req.Op {
	case OpAdd:
		fmt.Fprintln(c.Stdout, m.CliCreated(title(m, *note), note.ID))
	case OpAppend:
		fmt.Fprintln(c.Stdout, m.CliAdded(title(m, *note)))
	case OpShow:
		if cmd.json {
			return c.printJSON(noteWithText{jsonOf(*note), note.Text})
		}
		if note.Raw != nil {
			_, _ = c.Stdout.Write(note.Raw)
			break
		}
		_, _ = io.WriteString(c.Stdout, note.Text) // as it is, nothing added
	case OpList, OpSearch:
		if cmd.json {
			return c.printJSON(notesJSON(cmd.req.Op, rep.Notes))
		}
		for _, n := range rep.Notes {
			fmt.Fprintln(c.Stdout, noteLine(m, n))
		}
		if len(rep.Notes) == 0 { // no error, and nothing for a pipe
			none := m.CliNoNotes()
			if cmd.req.Op == OpSearch {
				none = m.CliNoMatches()
			}
			fmt.Fprintln(c.Stderr, none)
		}
	case OpAwake, OpAwakeStop, OpAwakeStatus:
		a := rep.Awake
		if a == nil {
			a = &Awake{}
		}
		if cmd.json {
			return c.printJSON(awakeJSON{a.Active, jsonTime(a.Ends)})
		}
		says := a.Says
		if says == "" {
			says = m.CliAwakeOff()
		}
		fmt.Fprintln(c.Stdout, says)
	}
	return nil
}

// noteTime is how a line writes when a note changed: as wide for every
// note, and in the order of time when sorted.
const noteTime = "2006-01-02 15:04"

// noteLine is the line of a note in a list.
func noteLine(m locales.Messages, n Note) string {
	line := m.CliNoteLine
	if n.Pinned {
		line = m.CliNoteLinePinned
	}
	return line(clean(n.ID), n.Modified.Local().Format(noteTime), title(m, n))
}

// title is the title of a note as a line says it: Untitled for none, and
// no control characters, which a terminal would act on.
func title(m locales.Messages, n Note) string {
	t := strings.TrimSpace(clean(n.Title))
	if t == "" {
		return m.NotesUntitled()
	}
	return t
}

// clean is s with spaces for its control characters.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}

// The JSON the command prints (copy.md 26.4): its keys are fixed, for
// scripts. Each value of a kind has all of its keys.
type (
	noteJSON struct {
		ID       string `json:"id"`
		Title    string `json:"title"`
		Modified string `json:"modified"`
		Pinned   bool   `json:"pinned"`
	}
	noteWithSnippet struct {
		noteJSON
		Snippet string `json:"snippet"`
	}
	noteWithText struct {
		noteJSON
		Text string `json:"text"`
	}
	awakeJSON struct {
		Active bool    `json:"active"`
		Ends   *string `json:"ends"`
	}
)

func jsonOf(n Note) noteJSON {
	return noteJSON{ID: n.ID, Title: n.Title, Modified: *jsonTime(&n.Modified), Pinned: n.Pinned}
}

// jsonTime is t in ISO 8601 with its time zone; nil for none.
func jsonTime(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := t.Local().Format(time.RFC3339)
	return &s
}

// notesJSON are the notes listed, or found with a snippet; [] for none.
func notesJSON(op Op, notes []Note) any {
	if op == OpSearch {
		out := []noteWithSnippet{}
		for _, n := range notes {
			out = append(out, noteWithSnippet{jsonOf(n), n.Snippet})
		}
		return out
	}
	out := []noteJSON{}
	for _, n := range notes {
		out = append(out, jsonOf(n))
	}
	return out
}

func (c *Command) printJSON(v any) *failure {
	e := json.NewEncoder(c.Stdout)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(v) // a pipe closed: nobody reads
	return nil
}
