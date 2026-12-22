package main

import (
	"fmt"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

type interpreter struct {
	name   *regexp.Regexp
	inline *regexp.Regexp
	flags  *regexp.Regexp
	values []string
	module string
}

var (
	wrappers = []string{"sh", "bash", "zsh", "fish", "dash", "ksh", "csh", "tcsh", "env", "xargs", "sudo", "doas", "su"}

	interpreters = []interpreter{
		{name: regexp.MustCompile(`^python[0-9.]*$`), inline: regexp.MustCompile(`^-[bBdEhiIOPqsSuvVx?]*c`), flags: regexp.MustCompile(`^-[bBdEIOPqsSuvx]+$`), values: []string{"-W", "-X", "--check-hash-based-pycs"}, module: "-m"},
		{name: regexp.MustCompile(`^(node|nodejs|bun)$`), inline: regexp.MustCompile(`^(-e|-p|-pe|--eval|--print)(=|$)`), flags: regexp.MustCompile(`^--(inspect|inspect-brk|watch|enable-source-maps|no-warnings|no-deprecation|trace-warnings|trace-deprecation|trace-uncaught|expose-gc|preserve-symlinks|experimental-strip-types|[a-z-]+=.*)$`), values: []string{"-r", "--require", "--import", "--loader", "--env-file", "-C", "--conditions"}},
		{name: regexp.MustCompile(`^ruby[0-9.]*$`), inline: regexp.MustCompile(`^-[aclnpsSvwWyh0-9]*e`), flags: regexp.MustCompile(`^-([adlnpsSvw]+|W[0-9]|[Ir].+)$`), values: []string{"-I", "-r", "-C", "-E"}},
		{name: regexp.MustCompile(`^perl[0-9.]*$`), inline: regexp.MustCompile(`^-[acfhlnpsStTuUvwWX0-9]*[eE]`), flags: regexp.MustCompile(`^-([aclnpsStTuUwWX]+|[ImM].+)$`), values: []string{"-I"}},
		{name: regexp.MustCompile(`^osascript$`), inline: regexp.MustCompile(`^-e`), flags: regexp.MustCompile(`^-[ls].+$`), values: []string{"-l", "-s"}},
	}
)

func (s Secret) refuses(argv []string, path string) error {
	program := filepath.Base(argv[0])
	if len(s.Programs) > 0 {
		if slices.Contains(s.Programs, argv[0]) {
			return nil
		}
		if slices.Contains(s.Programs, program) {
			return fmt.Errorf("%s may go to %s from the PATH, not to another file with that name: run it as %s", s.Name, program, program)
		}
		return fmt.Errorf("%s may go only to %s, not to %s", s.Name, strings.Join(s.Programs, ", "), clipLine(program, maxNameShown))
	}
	for _, name := range realNames(program, path) {
		if slices.Contains(wrappers, name) {
			return fmt.Errorf("%s does not go to %s, which can run any command: name the program itself, or ask the user to allow %s for this secret", s.Name, program, program)
		}
		for _, in := range interpreters {
			if in.name.MatchString(name) && in.runsInline(argv[1:]) {
				return fmt.Errorf("%s does not go to code from the command line or stdin of %s: run a script file, with only common options before it, or ask the user to allow %s for this secret", s.Name, program, program)
			}
		}
	}
	return nil
}

func realNames(program, path string) []string {
	names := []string{strings.ToLower(program)}
	if file, err := filepath.EvalSymlinks(path); err == nil {
		names = append(names, strings.ToLower(filepath.Base(file)))
	}
	return names
}

func (in interpreter) runsInline(args []string) bool {
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case in.inline.MatchString(arg), arg == "-":
			return true
		case !strings.HasPrefix(arg, "-"), in.module != "" && strings.HasPrefix(arg, in.module):
			return false
		case slices.Contains(in.values, arg):
			i++
		case !in.flags.MatchString(arg):
			return true
		}
	}
	return true
}
