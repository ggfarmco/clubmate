package turntimes

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"clubmate/plugins/internal/bashcmd"
)

const (
	nameOther     = "other"
	nameScript    = "script"
	nameLoop      = "shell loop"
	nameChrome    = "chrome"
	clubmateTools = "mcp__clubmate__"
	shellDepth    = 3
)

var (
	heavyCommands = []string{"xcodebuild", "go test", "make", "go build", "go vet", "go run", "swift", "npm", "npx", "simctl", "node", nameChrome, "python3", "git push", "git clone", "git fetch", "sleep", nameLoop, "curl", "gh", "sqlite3", "clubmate"}
	lightCommands = strings.Fields("git go grep rg find sed awk cat head tail ls cp mv rm mkdir ln touch chmod wc sort uniq tr cut diff cmp jq tar zip unzip date echo printf test ps kill pgrep pkill lsof open osascript sips file stat du df tee which tmux ssh rsync scp shasum base64 perl ruby pnpm yarn bun deno tsc eslint prettier gofmt gofumpt golangci-lint staticcheck cargo rustc docker kubectl plutil defaults codesign security log top uname sw_vers nvim lua magick ffmpeg true false cd export set source read")
	setupCommands = []string{"cd", "export", "set", "source", "echo"}
	blockWords    = []string{"then", "do", "else", "elif", "if", "{", "!"}
	loopWords     = []string{"for", "while", "until"}
	shellNames    = []string{"bash", "zsh", "sh"}
	wrappers      = []string{"timeout", "nice", "sudo", "nohup", "env", "time", "command", "exec", "xcrun", "caffeinate", "xargs", "stdbuf"}
	wrapperValues = map[string][]string{"sudo": {"-u", "-g"}, "xargs": {"-n", "-P", "-I", "-L"}, "nice": {"-n"}, "timeout": {"-s", "-k"}, "env": {"-u"}}
	wholeNames    = map[string]string{"Google Chrome": nameChrome, "gmake": "make", "python": "python3", "clubmate-cli": "clubmate"}
	shellTools    = []string{"Bash", "exec_command", "execute", "shell", "run_shell_command"}

	assignment = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*=`)
	duration   = regexp.MustCompile(`^[0-9.]+[smhd]?$`)
	toolForm   = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)

	knownCommands = commandSet()
)

func CommandNames() []string {
	return slices.Concat(heavyCommands, lightCommands, []string{nameScript, nameOther})
}

func ToolName(meta, name, kind string) string {
	for _, n := range []string{meta, name, kind} {
		switch {
		case n == "":
			continue
		case !toolForm.MatchString(n):
			return nameOther
		}
		return strings.TrimPrefix(n, clubmateTools)
	}
	return nameOther
}

func CommandName(line string) string {
	return commandName(line, shellDepth)
}

func commandName(line string, depth int) string {
	commands, _ := bashcmd.Parse(line)
	best, first, setup := len(heavyCommands), "", ""
	for _, c := range commands {
		name := programName(c.Words, depth)
		if i := slices.Index(heavyCommands, name); i >= 0 {
			best = min(best, i)
		}
		switch {
		case name == "":
		case slices.Contains(setupCommands, name):
			if setup == "" || name == "echo" {
				setup = name
			}
		case first == "":
			first = name
		}
	}
	switch {
	case best < len(heavyCommands):
		return heavyCommands[best]
	case first != "":
		return first
	case setup != "":
		return setup
	}
	return nameOther
}

func programName(words []string, depth int) string {
	words = unwrapped(words)
	if len(words) == 0 {
		return ""
	}
	base := filepath.Base(words[0])
	if whole, ok := wholeNames[base]; ok {
		base = whole
	}
	switch {
	case slices.Contains(loopWords, base):
		return nameLoop
	case slices.Contains(shellNames, base):
		return shellName(words[1:], depth)
	case base == "git" || base == "go":
		if whole := base + " " + subcommand(words[1:]); knownCommands[whole] {
			return whole
		}
	}
	if knownCommands[base] {
		return base
	}
	if strings.Contains(words[0], "/") || strings.HasSuffix(base, ".sh") {
		return nameScript
	}
	return nameOther
}

func unwrapped(words []string) []string {
	for len(words) > 0 {
		base := filepath.Base(words[0])
		switch {
		case assignment.MatchString(words[0]) || slices.Contains(blockWords, words[0]):
			words = words[1:]
		case slices.Contains(wrappers, base):
			words = words[1:]
			for len(words) > 0 && (strings.HasPrefix(words[0], "-") || duration.MatchString(words[0])) {
				skip := 1
				if slices.Contains(wrapperValues[base], words[0]) {
					skip = 2
				}
				words = words[min(skip, len(words)):]
			}
		default:
			return words
		}
	}
	return nil
}

func shellName(args []string, depth int) string {
	for i, a := range args {
		if !strings.HasPrefix(a, "-") {
			return nameScript
		}
		if strings.HasSuffix(a, "c") && !strings.HasPrefix(a, "--") && i+1 < len(args) && depth > 0 {
			return commandName(args[i+1], depth-1)
		}
	}
	return nameScript
}

func subcommand(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "-C" || args[i] == "-c":
			i++
		case !strings.HasPrefix(args[i], "-"):
			return args[i]
		}
	}
	return ""
}

func commandSet() map[string]bool {
	set := map[string]bool{}
	for _, n := range CommandNames() {
		set[n] = true
	}
	return set
}
