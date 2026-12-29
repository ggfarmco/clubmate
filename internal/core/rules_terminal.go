package core

import (
	"path/filepath"
	"slices"
	"strings"

	"clubmate/internal/proc"
)

const (
	loginProgram  = "/usr/bin/login"
	itermServer   = "iTermServer"
	itermFolder   = "Library/Application Support/iTerm2"
	frameworkPart = ".framework/"
)

// sshPrograms are the names of the ssh server that runs as root: the one that listens and, in a newer OpenSSH, the one of each connection.
var sshPrograms = []string{"sshd", "sshd-session"}

// inTerminal reports whether the owner sits at a terminal above this process: a session of Clubmate, ssh, or the window of a terminal app.
// Login alone proves nothing, since any process can run "login -f": what counts is the program that started it.
func inTerminal(line []proc.Ancestor, home string, session func(proc.Ancestor) bool, mainProgram func(string) bool) bool {
	for i, a := range line {
		switch {
		case session(a):
			return true
		case a.UID != 0:
		case slices.Contains(sshPrograms, filepath.Base(a.Program)):
			return true
		case a.Program == loginProgram && i+1 < len(line) && opensTerminals(line[i+1].Program, home, mainProgram):
			return true
		}
	}
	return false
}

// opensTerminals knows the main program of an app and the server of iTerm2, which lives outside its app.
// The other programs of an app start any command, as nvim and make do. An interpreter that ships as an app inside a framework, such as Python, is no terminal.
func opensTerminals(program, home string, mainProgram func(string) bool) bool {
	if home != "" && filepath.Dir(program) == filepath.Join(home, itermFolder) {
		return strings.HasPrefix(filepath.Base(program), itermServer)
	}
	return !strings.Contains(program, frameworkPart) && mainProgram(program)
}
