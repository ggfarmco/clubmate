package launch

import (
	"errors"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"clubmate/plugins/internal/bashcmd"
	"clubmate/plugins/internal/editorapi"
)

const (
	putFile  = "{file}"
	putLine  = "{line}"
	putCol   = "{col}"
	putRoot  = "{root}"
	putRange = "{range}"
	putBase  = "{base}"
	putHead  = "{head}"

	envTool   = "/usr/bin/env"
	codeSigns = " \t'\"`$()[];|&<>\\"
)

var (
	errEmptyCommand = errors.New("empty command")

	placeholder = regexp.MustCompile(`\{[A-Za-z_][A-Za-z0-9_-]*\}`)
	assignment  = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)

	filePuts   = []string{putFile, putLine, putCol, putRoot}
	reviewPuts = []string{putRange, putBase, putHead, putRoot}
	shells     = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh"}

	consoleEditors = []string{"vi", "vim", "nvim", "hx", "kak", "nano", "micro", "joe"}
	emacsConsole   = []string{"-nw", "--no-window-system", "-t", "--tty"}
)

type command struct {
	words   []string
	program int
}

func parseCommand(what, text string) (command, *Refusal) {
	if refused := badText(text); refused != nil {
		return command{}, refused
	}
	c, err := split(text)
	if err != nil {
		return command{}, shellRefusal(err)
	}
	if refused := badPlaceholder(what, c.words); refused != nil {
		return command{}, refused
	}
	if c.homeInArgument() {
		return command{}, &Refusal{"The command has ~ in an argument.", "It runs without a shell. Write the full path."}
	}
	if script := scriptAt(c.words); script > 0 && placeholder.MatchString(c.words[script]) || slices.ContainsFunc(c.words, pathInCode) {
		return command{}, scriptRefusal(what)
	}
	if what == ForFiles && !c.has(putFile) {
		return command{}, &Refusal{"Add {file}.", "Without it the editor doesn’t know what to open."}
	}
	return c, nil
}

func split(text string) (command, error) {
	words, err := bashcmd.Words(text)
	if err == nil && len(words) == 0 {
		err = errEmptyCommand
	}
	if err != nil {
		return command{}, err
	}
	return command{words: words, program: programAt(words)}, nil
}

func asStored(text string) command {
	c, err := split(text)
	if err != nil {
		return command{words: []string{text}}
	}
	return c
}

func badText(text string) *Refusal {
	for _, r := range text {
		switch {
		case r == '\n' || r == '\r' || unicode.In(r, unicode.Zl, unicode.Zp):
			return &Refusal{"The command has a line break.", "Write it on one line."}
		case unicode.IsControl(r) || unicode.Is(unicode.Cf, r):
			return &Refusal{"The command has an invisible character.", "Type it by hand instead of pasting it."}
		}
	}
	return nil
}

func shellRefusal(err error) *Refusal {
	switch {
	case errors.Is(err, errEmptyCommand):
		return &Refusal{"The command is empty.", "Write the program and what it gets."}
	case errors.Is(err, bashcmd.ErrOpenQuote):
		return &Refusal{"A quote or a bracket is not closed.", "Close it, or put \\ before it."}
	case errors.Is(err, bashcmd.ErrVariable):
		return &Refusal{"The command has a variable.", "It runs without a shell. Write its value."}
	case errors.Is(err, bashcmd.ErrTooLong):
		return &Refusal{"The command is too long.", "Put it in a script file."}
	}
	return &Refusal{"The command has " + err.Error() + ".", "It runs without a shell. Quote that part, or put it in a script file."}
}

func badPlaceholder(what string, words []string) *Refusal {
	puts, others, hint := filePuts, reviewPuts, "Use {file}, {line}, {col} or {root}."
	if what == ForReviews {
		puts, others, hint = reviewPuts, filePuts, "Use {range}, {base}, {head} or {root}."
	}
	for _, w := range words {
		for _, p := range placeholder.FindAllString(w, -1) {
			switch {
			case slices.Contains(puts, p):
			case slices.Contains(others, p) && what == ForReviews:
				return &Refusal{p + " is for files.", "A review command takes {range}."}
			case slices.Contains(others, p):
				return &Refusal{p + " is for reviews.", "A file command takes {file}."}
			default:
				return &Refusal{"Clubmate doesn’t know " + p + ".", hint}
			}
		}
	}
	return nil
}

func pathInCode(word string) bool {
	return (strings.Contains(word, putFile) || strings.Contains(word, putRoot)) && strings.ContainsAny(word, codeSigns)
}

func scriptRefusal(what string) *Refusal {
	if what == ForReviews {
		return &Refusal{"A placeholder can’t go inside a script.", `Pass it after the script: sh -c 'git diff "$1"' sh {range}`}
	}
	return &Refusal{"A file name can’t go inside a script.", `Pass it after the script: sh -c 'vi "$1"' sh {file}`}
}

func notFoundRefusal(name string) *Refusal {
	return &Refusal{editorapi.NotFound(name), "Write its full path, or check the name."}
}

func programAt(words []string) int {
	at := 0
	if filepath.Base(words[0]) == "env" {
		at = 1
	}
	for at < len(words) && assignment.MatchString(words[at]) {
		at++
	}
	if at >= len(words) || strings.HasPrefix(words[at], "-") {
		return 0
	}
	return at
}

func scriptAt(words []string) int {
	for i, w := range words {
		if !slices.Contains(shells, filepath.Base(w)) {
			continue
		}
		script := false
		for j := i + 1; j < len(words); j++ {
			flag := strings.HasPrefix(words[j], "-") || strings.HasPrefix(words[j], "+")
			if !flag && script {
				return j
			}
			if !flag {
				continue
			}
			script = script || strings.HasPrefix(words[j], "--command") || !strings.HasPrefix(words[j], "--") && strings.Contains(words[j], "c")
			if script && placeholder.MatchString(words[j]) {
				return j
			}
		}
	}
	return 0
}

func (c command) prog() string {
	return c.words[c.program]
}

func (c command) has(puts ...string) bool {
	return slices.ContainsFunc(c.words, func(w string) bool {
		return slices.ContainsFunc(puts, func(p string) bool { return strings.Contains(w, p) })
	})
}

func (c command) homeInArgument() bool {
	for i, w := range c.words {
		if i != c.program && (w == "~" || strings.HasPrefix(w, homeMark)) {
			return true
		}
	}
	return false
}

func (c command) at(path string) []string {
	argv := slices.Clone(c.words)
	argv[c.program] = path
	if c.program == 0 {
		return argv
	}
	if assignment.MatchString(argv[0]) {
		return append([]string{envTool}, argv...)
	}
	argv[0] = envTool
	return argv
}

func fileArgv(argv []string, p spot) []string {
	if p.Root == "" {
		argv = slices.DeleteFunc(slices.Clone(argv), func(w string) bool { return w == putRoot })
	}
	root := p.Root
	if root == "" {
		root = filepath.Dir(p.File)
	}
	return fill(argv, putFile, p.File, putLine, strconv.Itoa(max(p.Line, 1)), putCol, strconv.Itoa(max(p.Col, 1)), putRoot, root)
}

func reviewArgv(argv []string, root string, c changes) []string {
	return fill(argv, putRange, c.base+".."+c.head, putBase, c.base, putHead, c.head, putRoot, root)
}

func fill(argv []string, values ...string) []string {
	put := strings.NewReplacer(values...)
	out := make([]string, len(argv))
	for i, w := range argv {
		out[i] = put.Replace(w)
	}
	return out
}

func (c command) consoleEditor() string {
	if script := scriptAt(c.words); script > 0 {
		inner, _ := bashcmd.Parse(c.words[script])
		for _, one := range inner {
			if name := consoleName(one.Words); name != "" {
				return name
			}
		}
		return ""
	}
	return consoleName(c.words[c.program:])
}

func consoleName(words []string) string {
	name, args := filepath.Base(words[0]), words[1:]
	switch {
	case name == "nvim" && slices.ContainsFunc(args, func(a string) bool { return a == "--server" || strings.HasPrefix(a, "--remote") }):
		return ""
	case slices.Contains(consoleEditors, name), name == "emacs" && slices.ContainsFunc(args, func(a string) bool { return slices.Contains(emacsConsole, a) }):
		return name
	}
	return ""
}
