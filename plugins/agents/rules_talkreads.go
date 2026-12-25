package main

import (
	"encoding/json"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"clubmate/plugins/internal/bashcmd"
)

const (
	talkReadsPolicy = "Reading needs no permission: Read, Grep, Glob and shell commands made only of plain reads (cat, ls, grep, rg, find, head, tail, sed -n, awk, sort, jq, git log, git diff, git show, also in pipes) run at once. Anything else in the shell, such as python or a redirect to a file, stops and asks the user, so read with the plain commands."
	sedAddress      = `(?:\d+|\$|/(?:[^/\[\\\n]|` + sedPart + `)*/)`
	sedPart         = `\\[^\n]|\[\^?[\w .,-]+\]`
	globChars       = "*?["
)

var (
	talkReadTools = []string{"Read", "Grep", "Glob"}
	// These only read whatever their arguments are, so xargs may run them too.
	plainReads = []string{
		"ls", "cat", "head", "tail", "wc", "cut", "tr", "grep", "egrep", "fgrep", "nl", "stat", "du", "df", "basename", "dirname",
		"realpath", "readlink", "diff", "cmp", "comm", "jq", "column", "date", "echo", "true", "false", "pwd", "cd", "which", "md5", "shasum", "strings",
	}
	shellWords  = []string{"do", "then", "else", "elif", "if", "while", "until", "!", "{", "time"}
	shellEnds   = []string{"done", "fi", "}"}
	gitReads    = []string{"log", "show", "diff", "status", "blame", "grep", "ls-files", "ls-tree", "rev-parse", "rev-list", "merge-base", "cat-file", "describe", "shortlog", "for-each-ref", "show-ref", "name-rev", "diff-tree"}
	branchReads = []string{"-a", "-r", "-v", "-vv", "--all", "--remotes", "--list", "--show-current"}
	findWrites  = []string{"-exec", "-ok", "-delete", "-fprint", "-fls"}
	sedFlags    = []string{"-n", "-E", "-r", "-nE", "-En", "-nr", "-rn"}
	awkWrites   = []string{">", "|", "system", "getline", "@"}
	shellVars   = []string{"path", "fpath", "home", "ifs", "pager", "cdpath", "env", "shell", "zdotdir"}
	shellVarsOf = []string{"git_", "dyld_", "ld_", "bash", "zsh", "xdg_", "ripgrep_", "less"}
	secretFiles = []string{".env", ".env.*", "*.pem", "*.key", "*.p12", "*.p8", ".npmrc", ".netrc", ".pgpass", ".git-credentials", "credentials", "credentials.json", "id_rsa*", "id_ed25519*", "id_ecdsa*", ".ssh", ".gnupg", ".aws", ".kube", "keychains"}

	secretNames = []string{".env", ".env.local", ".npmrc", ".netrc", ".pgpass", ".git-credentials", ".ssh", ".gnupg", ".aws", ".kube", "credentials", "credentials.json", "id_rsa", "id_ed25519", "id_ecdsa", "keychains"}

	assignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	variableOf = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)
	leadingVar = regexp.MustCompile(`^\$\{?[A-Za-z0-9_]+\}?`)
	awkOption  = regexp.MustCompile(`^(\$[^A-Za-z0-9_{]|(\$\{?[A-Za-z0-9_]+\}?)+-)`)
	plainParam = regexp.MustCompile(`\$\{[A-Za-z0-9_]+\}`)
	xargsCount = regexp.MustCompile(`^(-0|-r|-n ?\d+|-I ?\{\})$`)
	sedScript  = regexp.MustCompile(`^(?:\s*(?:` + sedAddress + `(?:,` + sedAddress + `)?)?\s*(?:!?[pdq=]|` + sedReplace("/") + `|` + sedReplace("|") + `|` + sedReplace("#") + `)\s*(?:;|$))+$`)
)

func sedReplace(mark string) string {
	part := `(?:[^\[\\\n` + regexp.QuoteMeta(mark) + `]|` + sedPart + `)*`
	m := regexp.QuoteMeta(mark)
	return `s` + m + part + m + part + m + `[gpI0-9]*`
}

func talkReads(tool string, input json.RawMessage) bool {
	var args struct {
		Command  string `json:"command"`
		FilePath string `json:"file_path"`
		Path     string `json:"path"`
		Pattern  string `json:"pattern"`
		Glob     string `json:"glob"`
	}
	if json.Unmarshal(input, &args) != nil {
		return false
	}
	switch {
	case tool == "Bash":
		return readsOnly(args.Command)
	case !slices.Contains(talkReadTools, tool):
		return false
	case tool == "Glob" && secretWord(args.Pattern):
		return false
	}
	return !secretWord(args.FilePath) && !secretWord(args.Path) && !secretWord(args.Glob)
}

// readsOnly says that each command of a shell line only reads. It says no to
// all that it does not know: the user is then asked, as before.
func readsOnly(line string) bool {
	if strings.ContainsFunc(line, func(c rune) bool { return unicode.IsControl(c) && c != '\n' && c != '\t' }) {
		return false
	}
	commands, ok := bashcmd.Parse(line)
	if !ok || len(commands) == 0 || strings.Contains(line, `$'\`) || strings.Contains(plainParam.ReplaceAllString(line, ""), "${") {
		return false
	}
	writes, ok := bashcmd.Writes(line)
	if !ok || slices.ContainsFunc(writes, func(to string) bool { return to != "/dev/null" && to != "&1" && to != "&2" }) {
		return false
	}
	r := readCheck{set: map[string]bool{}}
	for _, c := range commands {
		if slices.ContainsFunc(c.Words, secretWord) || !r.assigns(c.Words) {
			return false
		}
	}
	return !slices.ContainsFunc(commands, func(c bashcmd.Command) bool { return !r.reads(c.Words) })
}

type readCheck struct {
	set map[string]bool
}

func bare(words []string) []string {
	for len(words) > 0 && slices.Contains(shellWords, words[0]) {
		words = words[1:]
	}
	return words
}

// assigns notes the variables that a command sets, and says no to one that
// changes how other commands run or that could hide an option.
func (r readCheck) assigns(words []string) bool {
	words = bare(words)
	if len(words) > 1 && words[0] == "for" {
		values := words[2:]
		if len(values) > 0 && values[0] == "in" {
			values = values[1:]
		}
		return r.assign(words[1], values...)
	}
	for _, w := range words {
		m := assignment.FindStringSubmatch(w)
		if m == nil {
			return true
		}
		if !r.assign(m[1], m[2]) {
			return false
		}
	}
	return true
}

func (r readCheck) assign(name string, values ...string) bool {
	low := strings.ToLower(name)
	if slices.Contains(shellVars, low) || slices.ContainsFunc(shellVarsOf, func(p string) bool { return strings.HasPrefix(low, p) }) {
		return false
	}
	r.set[name] = true
	return !slices.ContainsFunc(values, func(v string) bool {
		return v == "" || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "{") || strings.ContainsAny(v, " \t\n`\\") || strings.Contains(v, "$(")
	})
}

func (r readCheck) reads(words []string) bool {
	words = bare(words)
	for len(words) > 0 && assignment.MatchString(words[0]) {
		words = words[1:]
	}
	if len(words) == 0 || words[0] == "for" {
		return true
	}
	name, args := words[0], words[1:]
	switch {
	case slices.Contains(shellEnds, name):
		return len(args) == 0
	case slices.Contains(plainReads, name):
		return true
	case name == "[" || name == "test" || name == "printf":
		return !slices.ContainsFunc(args, func(a string) bool { return a == "-v" || expands(a) })
	case name == "awk":
		return r.awk(args)
	case name == "sed":
		return r.sed(args)
	case name == "xargs":
		return xargs(args)
	case slices.ContainsFunc(args, r.unclear):
		return false
	}
	switch name {
	case "find":
		return !slices.ContainsFunc(args, func(a string) bool {
			return slices.ContainsFunc(findWrites, func(w string) bool { return strings.HasPrefix(a, w) })
		})
	case "rg":
		return !slices.ContainsFunc(args, func(a string) bool {
			return strings.HasPrefix(a, "--pre") && a != "--pretty" || strings.HasPrefix(a, "--hostname-bin")
		})
	case "sort":
		return !slices.ContainsFunc(args, func(a string) bool {
			return short(a, "o") || strings.HasPrefix(a, "--o") || strings.HasPrefix(a, "--c")
		})
	case "file":
		return !slices.ContainsFunc(args, func(a string) bool { return short(a, "C") || strings.HasPrefix(a, "--c") })
	case "uniq":
		files := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-") && a != "-" })
		return len(files) == 0 || len(files) == 1 && !strings.ContainsAny(files[0], globChars+"{$~")
	case "git":
		return gitOnlyReads(args)
	}
	return false
}

func expands(word string) bool {
	return strings.Contains(word, "$(") || strings.Contains(word, "`")
}

// unclear is a word that the shell can turn into an option the check does not
// see. A variable that the line does not set can be empty or hold anything, and
// one at the start of a word leaves the rest of it as the option when empty.
func (r readCheck) unclear(word string) bool {
	if expands(word) || strings.HasPrefix(word, "{") || strings.HasPrefix(word, "-") && strings.ContainsAny(word, `$\{`) {
		return true
	}
	if lead := leadingVar.FindString(word); lead != "" {
		if rest := word[len(lead):]; rest != "" && rest[0] != '/' && rest[0] != '.' {
			return true
		}
	}
	for i := strings.IndexByte(word, '$'); i >= 0; {
		rest := word[i:]
		if m := variableOf.FindStringSubmatchIndex(rest); m != nil && m[0] == 0 {
			if !r.set[rest[m[2]:m[3]]] {
				return true
			}
		} else if len(rest) > 1 && !strings.ContainsRune("|)/ ", rune(rest[1])) {
			return true
		}
		next := strings.IndexByte(rest[1:], '$')
		if next < 0 {
			break
		}
		i += 1 + next
	}
	return false
}

func short(word, letter string) bool {
	return strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--") && strings.Contains(word, letter)
}

func (r readCheck) usesSet(script string) bool {
	return slices.ContainsFunc(variableOf.FindAllStringSubmatch(script, -1), func(m []string) bool { return r.set[m[1]] })
}

func (r readCheck) awk(args []string) bool {
	program := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case program:
			continue
		case a == "-F" || a == "-v":
			i++
			if i >= len(args) || strings.Contains(args[i], "$") {
				return false
			}
		case strings.HasPrefix(a, "-F"):
		case strings.HasPrefix(a, "-") || awkOption.MatchString(a) || expands(a) || r.usesSet(a) || slices.ContainsFunc(awkWrites, func(w string) bool { return strings.Contains(a, w) }):
			return false
		default:
			program = true
		}
	}
	return program
}

func (r readCheck) sed(args []string) bool {
	reads := func(script string) bool { return !r.usesSet(script) && sedScript.MatchString(script) }
	script := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-e" || a == "-ne":
			i++
			if i >= len(args) || !reads(args[i]) {
				return false
			}
			script = true
		case slices.Contains(sedFlags, a):
		case strings.HasPrefix(a, "-"):
			return false
		case !script:
			if !reads(a) {
				return false
			}
			script = true
		case r.unclear(a):
			return false
		}
	}
	return script
}

func xargs(args []string) bool {
	for len(args) > 0 {
		switch {
		case xargsCount.MatchString(args[0]):
			args = args[1:]
		case len(args) > 1 && xargsCount.MatchString(args[0]+" "+args[1]):
			args = args[2:]
		default:
			return slices.Contains(plainReads, args[0])
		}
	}
	return true
}

func gitOnlyReads(args []string) bool {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") {
		switch {
		case args[0] == "-C" && len(args) > 1 && !strings.Contains(args[1], "$"):
			args = args[2:]
		case args[0] == "--no-pager" || args[0] == "-P":
			args = args[1:]
		default:
			return false
		}
	}
	if len(args) == 0 {
		return false
	}
	name, rest := args[0], args[1:]
	first := ""
	if len(rest) > 0 {
		first = rest[0]
	}
	switch name {
	case "branch":
		return !slices.ContainsFunc(rest, func(a string) bool { return !slices.Contains(branchReads, a) })
	case "worktree", "stash":
		return len(rest) == 1 && first == "list"
	case "remote":
		return len(rest) == 0 || len(rest) == 1 && first == "-v"
	case "config":
		return len(rest) == 2 && first == "--get" || len(rest) == 1 && (first == "--list" || first == "-l")
	}
	return slices.Contains(gitReads, name) && !slices.ContainsFunc(rest, func(a string) bool {
		return strings.HasPrefix(a, "--ou") || strings.HasPrefix(a, "--ext") || strings.HasPrefix(a, "--op") || name == "grep" && short(a, "O")
	})
}

func secretWord(word string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(strings.ToLower(word), func(r rune) bool { return strings.ContainsRune("/=: \n'\"", r) }), func(part string) bool {
		if strings.HasPrefix(part, ".") && strings.ContainsAny(part[1:], "{$") {
			return true
		}
		// The shell expands a pattern later, so it is held against the names too.
		glob := strings.ContainsAny(part, globChars) && strings.Trim(part, "*") != ""
		return slices.ContainsFunc(secretFiles, func(name string) bool {
			ok, _ := path.Match(name, part)
			return ok
		}) || glob && slices.ContainsFunc(secretNames, func(name string) bool {
			ok, _ := path.Match(part, name)
			return ok && (name[0] != '.' || part[0] == '.')
		})
	})
}
