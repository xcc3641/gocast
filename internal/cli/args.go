package cli

import (
	"regexp"
	"strings"
	"time"

	"gocast/internal/keepawake"
	"gocast/locales"
)

// command is what the arguments ask for.
type command struct {
	help, version bool
	json          bool
	req           Request
	// name is what the user typed it as, without gocast: "note append".
	name string
	// input: the text comes from the standard input.
	input bool
}

// failure is an error the command says, in the language given: its
// sentence, and the lines under it.
type failure struct {
	status int
	say    func(m locales.Messages) string
	lines  func(m locales.Messages) []string
}

func (f *failure) Error() string { return f.say(locales.In("en")) }

// The exit codes: the arguments make no sense, or what they ask for
// failed.
const (
	statusFailed = 1
	statusUsage  = 2
)

func usage(say func(m locales.Messages) string) *failure {
	return &failure{status: statusUsage, say: say}
}

func failed(say func(m locales.Messages) string) *failure {
	return &failure{status: statusFailed, say: say}
}

// optionLike is an argument taken for an option. Others that start with a
// dash are text: "- milk", "-5°", "---".
var optionLike = regexp.MustCompile(`^--?[A-Za-z][A-Za-z0-9-]*(=\S*)?$`)

// word is an argument that is no option. One after "--" is never the name
// of a command.
type word struct {
	s       string
	literal bool
}

// is reports whether w is the command name.
func (w word) is(name string) bool { return !w.literal && w.s == name }

// parse reads the arguments (copy.md 26.0).
func parse(args []string) (command, *failure) {
	var c command
	var words []word
	unknown := ""
	literal := false
	for _, a := range args {
		switch {
		case literal:
			words = append(words, word{a, true})
		case a == "--":
			literal = true
		case a == "--json":
			c.json = true
		case a == "--help", a == "-h":
			c.help = true
		case a == "--version":
			c.version = true
		case optionLike.MatchString(a):
			if unknown == "" {
				unknown = a
			}
		default:
			words = append(words, word{s: a})
		}
	}
	switch {
	case unknown != "":
		return c, usage(func(m locales.Messages) string { return m.CliUnknownOption(unknown) })
	case c.help, c.version:
		return c, nil
	case len(words) == 0, words[0].is("help"):
		c.help = true
		return c, nil
	}
	var f *failure
	switch rest := words[1:]; {
	case words[0].is("note"), words[0].is("notes"):
		f = c.note(rest)
	case words[0].is("awake"):
		f = c.awake(rest)
	default:
		return c, usage(func(m locales.Messages) string { return m.CliUnknownCommand(words[0].s) })
	}
	if f == nil && c.json && !c.help && !c.req.Op.reads() {
		f = c.extra("--json")
	}
	return c, f
}

// extra is the failure of an argument too many.
func (c *command) extra(what string) *failure {
	name := c.name
	return usage(func(m locales.Messages) string { return m.CliExtra(name, what) })
}

// note reads what follows "note".
func (c *command) note(words []word) *failure {
	c.name, c.req.Op = "note", OpAdd
	if len(words) == 0 {
		c.input = true
		return nil
	}
	for name, op := range map[string]Op{"new": OpAdd, "append": OpAppend, "list": OpList, "search": OpSearch, "show": OpShow, "open": OpOpen} {
		if words[0].is(name) {
			c.name, c.req.Op, words = "note "+name, op, words[1:]
			break
		}
	}
	if c.name == "note" && len(words) == 1 && words[0].is("help") {
		c.help = true
		return nil
	}
	switch c.req.Op {
	case OpList:
		if len(words) > 0 {
			return usage(locales.Messages.CliListExtra)
		}
		return nil
	case OpSearch:
		// The words of a search need no quotes.
		if c.req.Query = join(words); c.req.Query == "" {
			return usage(locales.Messages.CliNoQuery)
		}
		return nil
	case OpAppend, OpShow, OpOpen:
		if len(words) > 0 {
			c.req.Note, words = strings.TrimSpace(words[0].s), words[1:]
		}
		if c.req.Note == "" {
			return usage(locales.Messages.CliNoNote)
		}
	}
	if c.req.Op == OpAdd || c.req.Op == OpAppend {
		c.input = len(words) == 0
		if !c.input {
			c.req.Text, words = words[0].s, words[1:]
		}
	}
	// Words too many are never joined to the text: a command misspelled
	// would be saved as a note.
	if len(words) > 0 {
		return c.extra(words[0].s)
	}
	return nil
}

// awake reads what follows "awake".
func (c *command) awake(words []word) *failure {
	c.name, c.req.Op = "awake", OpAwake
	if len(words) == 0 {
		return nil
	}
	for name, op := range map[string]Op{"stop": OpAwakeStop, "status": OpAwakeStatus} {
		if words[0].is(name) {
			c.name, c.req.Op = "awake "+name, op
			if len(words) > 1 {
				return c.extra(words[1].s)
			}
			return nil
		}
	}
	if len(words) == 1 && words[0].is("help") {
		c.help = true
		return nil
	}
	length := join(words) // "2 hours"
	d, err := keepawake.ParseDuration(length)
	if err != nil {
		return usage(func(m locales.Messages) string { return m.CliBadDuration(length) })
	}
	c.req.Minutes = int(d / time.Minute)
	return nil
}

func join(words []word) string {
	var s []string
	for _, w := range words {
		s = append(s, w.s)
	}
	return strings.TrimSpace(strings.Join(s, " "))
}
