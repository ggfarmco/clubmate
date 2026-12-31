package core

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/proc"
)

func TestOnlyAWindowOfTheOwnerIsATerminal(t *testing.T) {
	const home, session = "/Users/me", 77
	shell := proc.Ancestor{PID: 9, UID: 501, Program: "/bin/zsh"}
	login := proc.Ancestor{PID: 8, UID: 0, Program: "/usr/bin/login"}
	user := func(program string) proc.Ancestor { return proc.Ancestor{PID: 7, UID: 501, Program: program} }
	root := func(program string) proc.Ancestor { return proc.Ancestor{PID: 7, Program: program} }
	main := func(program string) bool { return filepath.Base(filepath.Dir(program)) == "MacOS" }
	launchd := root("/sbin/launchd")
	for name, tc := range map[string]struct {
		line []proc.Ancestor
		want bool
	}{
		"a terminal app":                      {[]proc.Ancestor{shell, login, user("/Applications/Ghostty.app/Contents/MacOS/ghostty")}, true},
		"iTerm2":                              {[]proc.Ancestor{shell, login, user(home + "/Library/Application Support/iTerm2/iTermServer-3.6.11")}, true},
		"a terminal of Clubmate":              {[]proc.Ancestor{shell, {PID: session, UID: 501, Program: "/bin/zsh"}, user("/x/clubmate-session")}, true},
		"ssh":                                 {[]proc.Ancestor{shell, user("/usr/libexec/sshd-session"), root("/usr/libexec/sshd-session"), launchd}, true},
		"an sshd of the user":                 {[]proc.Ancestor{shell, user("/usr/sbin/sshd"), launchd}, false},
		"login -f of a shell":                 {[]proc.Ancestor{shell, login, shell, launchd}, false},
		"login -f of a detached process":      {[]proc.Ancestor{shell, login, launchd}, false},
		"login -f of the Python of Homebrew":  {[]proc.Ancestor{shell, login, user("/opt/homebrew/Frameworks/Python.framework/Versions/3.14/Resources/Python.app/Contents/MacOS/Python")}, false},
		"login of the user":                   {[]proc.Ancestor{shell, user("/usr/bin/login"), user("/Applications/Ghostty.app/Contents/MacOS/ghostty")}, false},
		"login -f of a tool inside an app":    {[]proc.Ancestor{shell, login, user("/Applications/Ghostty.app/Contents/Resources/nvim/bin/nvim")}, false},
		"iTermServer in another folder":       {[]proc.Ancestor{shell, login, user("/tmp/iTerm2/iTermServer-3.6.11")}, false},
		"a terminal inside an editor":         {[]proc.Ancestor{shell, user("/Applications/Editor.app/Contents/MacOS/Editor"), launchd}, false},
		"tmux":                                {[]proc.Ancestor{shell, user("/opt/homebrew/bin/tmux"), launchd}, false},
		"cron":                                {[]proc.Ancestor{shell, user("/bin/sh"), root("/usr/sbin/cron"), launchd}, false},
		"nobody knows, the process has ended": {nil, false},
	} {
		assert.Equal(t, tc.want, inTerminal(tc.line, home, func(a proc.Ancestor) bool { return a.PID == session }, main), name)
	}
}
