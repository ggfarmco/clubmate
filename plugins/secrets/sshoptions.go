package main

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
)

const sshBin = "/usr/bin/ssh"

type optionSet struct {
	flags      string
	values     string
	longFlags  []string
	longValues []string
}

type option struct {
	name  string
	value string
}

var (
	sshKeyword = regexp.MustCompile(`(?i)^\s*(AddressFamily|BatchMode|Compression|ConnectionAttempts|ConnectTimeout|IdentitiesOnly|IdentityFile|LogLevel|PasswordAuthentication|Port|PreferredAuthentications|PubkeyAuthentication|RequestTTY|ServerAliveCountMax|ServerAliveInterval|StrictHostKeyChecking|TCPKeepAlive|User|UserKnownHostsFile)(\s*=|\s)`)

	sshOptions = map[string]optionSet{
		"ssh": {flags: "46CGNTaknqstVvxy", values: "BDJLRWbceilmop"},
		"scp": {flags: "346BCOTpqrsv", values: "JPXcilo"},
	}

	rsyncOptions = optionSet{
		flags:  "046ACDEHIJKLOPRSWXabcdghiklmnopqrstuvxyz",
		values: "BTef",
		longFlags: []string{
			"acls", "append", "archive", "backup", "checksum", "compress", "copy-links", "delete", "delete-after", "delete-before", "delete-delay",
			"delete-during", "delete-excluded", "dirs", "dry-run", "executability", "existing", "force", "group", "hard-links", "human-readable",
			"ignore-existing", "inplace", "itemize-changes", "links", "mkpath", "no-group", "no-links", "no-owner", "no-perms", "no-times",
			"numeric-ids", "omit-dir-times", "one-file-system", "owner", "partial", "perms", "progress", "prune-empty-dirs", "quiet", "recursive",
			"relative", "remove-source-files", "safe-links", "size-only", "sparse", "stats", "times", "update", "verbose", "whole-file", "xattrs",
		},
		longValues: []string{
			"backup-dir", "bwlimit", "chmod", "chown", "compress-level", "contimeout", "exclude", "exclude-from", "filter", "include", "include-from",
			"info", "link-dest", "max-delete", "max-size", "min-size", "out-format", "partial-dir", "rsh", "rsync-path", "suffix", "timeout",
		},
	}

	gitCommon = []string{"ipv4", "ipv6", "no-progress", "progress", "quiet", "verbose"}
	gitFetch  = slices.Concat(gitCommon, []string{"append", "atomic", "dry-run", "force", "keep", "no-recurse-submodules", "no-tags", "prune", "prune-tags", "tags", "unshallow"})

	gitOptions = map[string]optionSet{
		"clone": {
			flags: "46nqv", values: "bjo",
			longFlags:  slices.Concat(gitCommon, []string{"bare", "mirror", "no-checkout", "no-recurse-submodules", "no-single-branch", "no-tags", "single-branch", "sparse"}),
			longValues: []string{"branch", "depth", "filter", "jobs", "origin", "shallow-since"},
		},
		"fetch": {
			flags: "46Pafknpqtv", values: "j",
			longFlags:  gitFetch,
			longValues: []string{"deepen", "depth", "filter", "jobs", "shallow-since"},
		},
		"pull": {
			flags: "46afknpqrtv", values: "j",
			longFlags:  slices.Concat(gitFetch, []string{"autostash", "commit", "ff", "ff-only", "no-autostash", "no-commit", "no-edit", "no-ff", "no-rebase", "no-squash", "no-stat", "rebase", "squash", "stat"}),
			longValues: []string{"deepen", "depth", "filter", "jobs", "shallow-since"},
		},
		"push": {
			flags: "46dfnquv", values: "o",
			longFlags:  slices.Concat(gitCommon, []string{"all", "atomic", "branches", "delete", "dry-run", "follow-tags", "force", "force-if-includes", "force-with-lease", "mirror", "no-force-with-lease", "no-verify", "porcelain", "prune", "set-upstream", "tags", "thin", "no-thin"}),
			longValues: []string{"push-option"},
		},
		"ls-remote": {
			flags:      "bhqt",
			longFlags:  []string{"branches", "exit-code", "heads", "quiet", "refs", "symref", "tags"},
			longValues: []string{"sort"},
		},
	}

	sshRunEnv = map[string]string{
		"GIT_SSH_COMMAND":    sshBin,
		"RSYNC_RSH":          sshBin,
		"GIT_CONFIG_COUNT":   "3",
		"GIT_CONFIG_KEY_0":   "submodule.recurse",
		"GIT_CONFIG_VALUE_0": "false",
		"GIT_CONFIG_KEY_1":   "fetch.recurseSubmodules",
		"GIT_CONFIG_VALUE_1": "false",
		"GIT_CONFIG_KEY_2":   "push.recurseSubmodules",
		"GIT_CONFIG_VALUE_2": "no",
	}

	errRemoteShell = errors.New("the remote shell of rsync must be ssh with plain options and no quotes")
	errLateOption  = errors.New("put the options before the names")
	errKeyword     = errors.New("only common -o settings (Port, User, ConnectTimeout, StrictHostKeyChecking and the like) work with an ssh key")
)

func (s optionSet) leading(args []string) (opts []option, rest []string, err error) {
	opts, rest, _, err = s.next(args)
	return opts, rest, err
}

func (s optionSet) anywhere(args []string) (opts []option, operands []string, err error) {
	for len(args) > 0 {
		found, rest, ended, err := s.next(args)
		if err != nil {
			return nil, nil, err
		}
		opts = append(opts, found...)
		if ended {
			return opts, append(operands, rest...), noLateOption(rest)
		}
		if len(rest) == 0 {
			break
		}
		operands, args = append(operands, rest[0]), rest[1:]
	}
	return opts, operands, nil
}

func (s optionSet) next(args []string) (opts []option, rest []string, ended bool, err error) {
	for len(args) > 0 && strings.HasPrefix(args[0], "-") && args[0] != "-" {
		arg := args[0]
		args = args[1:]
		if arg == "--" {
			return opts, args, true, nil
		}
		read := s.short
		if strings.HasPrefix(arg, "--") {
			read = s.long
		}
		found, valueNext, err := read(arg)
		if err != nil {
			return nil, nil, false, err
		}
		if valueNext {
			if len(args) == 0 {
				return nil, nil, false, fmt.Errorf("%s needs a value", clipLine(arg, maxNameShown))
			}
			found[len(found)-1].value, args = args[0], args[1:]
		}
		opts = append(opts, found...)
	}
	return opts, args, false, nil
}

func (s optionSet) short(arg string) (opts []option, valueNext bool, err error) {
	for i := 1; i < len(arg); i++ {
		name := "-" + arg[i:i+1]
		switch {
		case strings.Contains(s.flags, arg[i:i+1]):
			opts = append(opts, option{name: name})
		case strings.Contains(s.values, arg[i:i+1]):
			return append(opts, option{name: name, value: arg[i+1:]}), i+1 == len(arg), nil
		default:
			return nil, false, errOption(name)
		}
	}
	return opts, false, nil
}

func (s optionSet) long(arg string) (opts []option, valueNext bool, err error) {
	name, value, given := strings.Cut(arg, "=")
	switch bare := strings.TrimPrefix(name, "--"); {
	case slices.Contains(s.longValues, bare):
		return []option{{name: name, value: value}}, !given, nil
	case slices.Contains(s.longFlags, bare):
		return []option{{name: name, value: value}}, false, nil
	}
	return nil, false, errOption(name)
}

func jumpHosts(opts []option) ([]string, error) {
	var hosts []string
	for _, o := range opts {
		switch o.name {
		case "-o":
			if !sshKeyword.MatchString(o.value) {
				return nil, errKeyword
			}
		case "-J":
			for jump := range strings.SplitSeq(o.value, ",") {
				host, isSSH := hostOf(jump)
				if !isSSH {
					host = bareHost(jump)
				}
				hosts = append(hosts, host)
			}
		}
	}
	return hosts, nil
}

func noLateOption(operands []string) error {
	if slices.ContainsFunc(operands, func(arg string) bool { return strings.HasPrefix(arg, "-") }) {
		return errLateOption
	}
	return nil
}

func errOption(name string) error {
	return fmt.Errorf("the option %s does not work with an ssh key: only common options do, since others can send the key to another host", clipLine(name, maxNameShown))
}
