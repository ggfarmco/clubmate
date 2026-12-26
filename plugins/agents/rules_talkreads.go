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
	maxBraces       = 512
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
	shellVars   = []string{"path", "fpath", "home", "ifs", "pager", "cdpath", "env", "shell", "zdotdir", "argv", "nullcmd", "readnullcmd", "keyboard_hack", "stty", "tmpprefix"}
	shellVarsOf = []string{"git_", "dyld_", "ld_", "bash", "zsh", "xdg_", "ripgrep_", "less", "hist", "module", "perl"}
	secretFiles = []string{".env", ".env.*", "*.pem", "*.key", "*.p12", "*.p8", ".npmrc", ".netrc", ".pgpass", ".git-credentials", "credentials", "credentials.json", "id_rsa*", "id_ed25519*", "id_ecdsa*", ".ssh", ".gnupg", ".aws", ".kube", "keychains"}

	secretNames = []string{".env", ".env.local", ".npmrc", ".netrc", ".pgpass", ".git-credentials", ".ssh", ".gnupg", ".aws", ".kube", "credentials", "credentials.json", "id_rsa", "id_ed25519", "id_ecdsa", "keychains"}

	assignment = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*)=(.*)$`)
	variableOf = regexp.MustCompile(`\$\{?([A-Za-z_][A-Za-z0-9_]*)\}?`)
	plainEnv   = regexp.MustCompile(`^(LC_[A-Z]+|LANG|TZ|COLUMNS|NO_COLOR)$`)
	zshOnly    = regexp.MustCompile(`\$\{?_|\$~|\(#`)
	sliced     = regexp.MustCompile(`\$([A-Za-z_][A-Za-z0-9_]*)(?:\[|:[A-Za-z&])`)
	sedEscape  = regexp.MustCompile(`\\\$[A-Za-z0-9_{@*]`)
	innerBrace = regexp.MustCompile(`\{([^{}]*)\}`)
	awkWrites  = regexp.MustCompile(`[>|@]|` + aroundVars("system") + `|` + aroundVars("getline"))
	secretName = regexp.MustCompile(`(?s)^(?:` + aroundVars(secretFiles...) + `)$`)
	leadingVar = regexp.MustCompile(`^\$\{?[A-Za-z0-9_]+\}?`)
	awkOption  = regexp.MustCompile(`^(\$[^A-Za-z0-9_{]|(\$\{?[A-Za-z0-9_]+\}?)+(-|$))`)
	plainParam = regexp.MustCompile(`\$\{[A-Za-z0-9_]+\}`)
	xargsCount = regexp.MustCompile(`^(-0|-r|-n ?\d+|-I ?\{\})$`)
	sedScript  = regexp.MustCompile(`^(?:\s*(?:` + sedAddress + `(?:,` + sedAddress + `)?)?\s*(?:!?[pdq=]|` + sedReplace("/") + `|` + sedReplace("|") + `|` + sedReplace("#") + `)\s*(?:;|$))+$`)
)

func aroundVars(names ...string) string {
	const gap = `(?:\$(?:\{?\w+?\}?|[@*])?)*`
	var out []string
	for _, name := range names {
		var b strings.Builder
		for _, c := range name {
			if c == '*' {
				b.WriteString(`.*`)
				continue
			}
			b.WriteString(gap + regexp.QuoteMeta(string(c)))
		}
		out = append(out, b.String()+gap)
	}
	return strings.Join(out, "|")
}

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
	joined := strings.ReplaceAll(line, "\\\n", "")
	commands, ok := bashcmd.Parse(line)
	if !ok || len(commands) == 0 || zshOnly.MatchString(joined) || strings.Contains(plainParam.ReplaceAllString(joined, ""), "${") {
		return false
	}
	writes, ok := bashcmd.Writes(line)
	if !ok || slices.ContainsFunc(writes, func(to string) bool { return to != "/dev/null" && to != "&1" && to != "&2" }) {
		return false
	}
	inputs, ansi, ok := bashcmd.Inputs(line)
	if !ok || ansi || slices.ContainsFunc(inputs, secretWord) || closesInside(commands) {
		return false
	}
	r := readCheck{set: map[string]bool{}}
	for _, c := range commands {
		if slices.ContainsFunc(c.Words, secretWord) || !r.assigns(c.Words) {
			return false
		}
	}
	for _, m := range sliced.FindAllStringSubmatch(joined, -1) {
		if r.set[m[1]] {
			return false
		}
	}
	return !slices.ContainsFunc(commands, func(c bashcmd.Command) bool { return !r.reads(c.Words) })
}

func closesInside(commands []bashcmd.Command) bool {
	opens, closes := false, false
	for _, c := range commands {
		rest := bare(c.Words)
		opens = opens || slices.Contains(c.Words[:len(c.Words)-len(rest)], "{")
		closes = closes || len(rest) > 1 && slices.ContainsFunc(rest[1:], func(w string) bool { return strings.Count(w, "}") > strings.Count(w, "{") })
	}
	return opens && closes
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
	if len(words) > 0 && words[0] == "for" {
		return len(words) > 2 && words[2] == "in" && r.assign(words[1], words[3:]...)
	}
	command := slices.ContainsFunc(words, func(w string) bool { return !assignment.MatchString(w) })
	for _, w := range words {
		m := assignment.FindStringSubmatch(w)
		if m == nil {
			return true
		}
		if command && !plainEnv.MatchString(m[1]) || !r.assign(m[1], m[2]) {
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
	hides := slices.ContainsFunc(values, func(v string) bool {
		return v == "" || r.unclear(v) || strings.HasSuffix(v, "$") || strings.HasPrefix(v, "-") || strings.HasPrefix(v, "{") || strings.ContainsAny(v, " \t\n`\\") || strings.Contains(v, "$(")
	})
	r.set[name] = true
	return !hides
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
	case name == "printf" && len(args) > 0 && strings.ContainsAny(args[0][:min(1, len(args[0]))], "-${"):
		return false
	case name == "[" || name == "test" || name == "printf":
		return !slices.ContainsFunc(args, func(a string) bool { return a == "-v" || expands(a) || strings.Contains(a, "$$") })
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
		file := slices.IndexFunc(args, func(a string) bool { return !strings.HasPrefix(a, "-") || a == "-" || a == "--" })
		return file < 0 || file == len(args)-1 && !strings.ContainsAny(args[file], globChars+"{$~")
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
	return slices.ContainsFunc(variableOf.FindAllStringSubmatch(script, -1), func(m []string) bool {
		for name := range r.set {
			if strings.HasPrefix(m[1], name) {
				return true
			}
		}
		return false
	})
}

func (r readCheck) awkProgram(word string) bool {
	programs := spread(word)
	if len(programs) == 0 || programs[0] == "" || strings.HasPrefix(programs[0], "-") || awkOption.MatchString(programs[0]) {
		return false
	}
	return !expands(word) && !r.usesSet(word) && !slices.ContainsFunc(programs, awkWrites.MatchString)
}

func (r readCheck) awk(args []string) bool {
	moves := func(a string) bool { return strings.ContainsAny(a, "$`*?") || len(spread(a)) != 1 }
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-F" || a == "-v":
			i++
			if i >= len(args) || moves(args[i]) {
				return false
			}
		case strings.HasPrefix(a, "-F"):
			if moves(a) {
				return false
			}
		default:
			return !strings.HasPrefix(a, "-") && r.awkProgram(a)
		}
	}
	return false
}

func (r readCheck) sed(args []string) bool {
	reads := func(script string) bool {
		return !expands(script) && slices.Equal(spread(script), []string{script}) && !r.usesSet(script) && !sedEscape.MatchString(script) && sedScript.MatchString(script)
	}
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
		case args[0] == "-C" && len(args) > 1 && !strings.ContainsAny(args[1], "${"+globChars):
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

func spread(word string) []string {
	var out []string
	todo := []string{word}
	for range maxBraces {
		if len(todo) == 0 {
			return out
		}
		w := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		m := innerBrace.FindStringSubmatchIndex(w)
		if m == nil {
			out = append(out, w)
			continue
		}
		list := strings.Split(w[m[2]:m[3]], ",")
		if len(list) == 1 && strings.Contains(list[0], "..") {
			list[0] = "*"
		}
		for _, one := range slices.Backward(list) {
			todo = append(todo, w[:m[0]]+one+w[m[1]:])
		}
	}
	return nil
}

func secretWord(word string) bool {
	word = strings.ToLower(word)
	words := spread(word)
	return len(words) == 0 || slices.ContainsFunc(append(words, word), secretPath)
}

func secretPath(word string) bool {
	return slices.ContainsFunc(strings.FieldsFunc(word, func(r rune) bool { return strings.ContainsRune("/=: \n'\"", r) }), func(part string) bool {
		if strings.HasPrefix(part, ".") && strings.ContainsAny(part[1:], "{$") {
			return true
		}
		if secretName.MatchString(part) || len(part) > 2 && part[0] == '-' && secretName.MatchString(part[2:]) {
			return true
		}
		// The shell expands a pattern later, so it is held against the names too.
		part = variableOf.ReplaceAllString(part, "")
		return strings.ContainsAny(part, globChars) && strings.Trim(part, "*") != "" && slices.ContainsFunc(secretNames, func(name string) bool {
			ok, _ := path.Match(part, name)
			return ok && (name[0] != '.' || part[0] == '.')
		})
	})
}
