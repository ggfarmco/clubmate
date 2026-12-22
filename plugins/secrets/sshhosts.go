package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"
)

const (
	gitWait     = 5 * time.Second
	gitWaitTail = time.Second
)

var (
	sshPrograms = []string{"ssh", "scp", "rsync", "git"}
	sshSchemes  = []string{"ssh", "scp", "sftp", "git+ssh", "ssh+git"}

	hostPattern = regexp.MustCompile(`^[a-z0-9:]([a-z0-9._:-]*[a-z0-9])?$`)

	errSSHTarget   = errors.New("the command names no ssh host")
	errNotSSH      = errors.New("this remote does not use ssh")
	errRemoteGroup = errors.New("this name is also a group of remotes")
	errPushRemote  = errors.New("push to a remote of the repository by its name")
	errGitRemote   = errors.New("name the remote, and use git clone, fetch, ls-remote, pull or push")
)

func (s Secret) refusesHost(ctx context.Context, argv []string, cwd string) error {
	program := filepath.Base(argv[0])
	if !slices.Contains(sshPrograms, program) || argv[0] != program && argv[0] != "/usr/bin/"+program {
		return fmt.Errorf("%s is an ssh key: it works only with %s", s.Name, strings.Join(sshPrograms, ", "))
	}
	hosts, err := sshTargets(ctx, program, argv[1:], cwd)
	if err != nil {
		return fmt.Errorf("%s: %w", s.Name, err)
	}
	for _, h := range hosts {
		if !slices.Contains(s.Hosts, h) {
			return fmt.Errorf("%s may go only to %s, not to %s", s.Name, strings.Join(s.Hosts, ", "), clipLine(h, maxNameShown))
		}
	}
	return nil
}

func sshTargets(ctx context.Context, program string, args []string, cwd string) ([]string, error) {
	find := map[string]func([]string) ([]string, error){
		"ssh": sshTarget, "scp": scpTargets, "rsync": rsyncTargets,
		"git": func(args []string) ([]string, error) { return gitTargets(ctx, args, cwd) },
	}[program]
	hosts, err := find(args)
	if err == nil && len(hosts) == 0 {
		err = errSSHTarget
	}
	return hosts, err
}

func sshTarget(args []string) ([]string, error) {
	opts, rest, err := sshOptions["ssh"].leading(args)
	if err != nil || len(rest) == 0 {
		return nil, err
	}
	host, isSSH := hostOf(rest[0])
	if !isSSH {
		host = bareHost(rest[0])
	}
	more, _, err := sshOptions["ssh"].leading(rest[1:])
	if err != nil {
		return nil, err
	}
	jumps, err := jumpHosts(append(opts, more...))
	return append(jumps, host), err
}

func scpTargets(args []string) ([]string, error) {
	opts, files, err := sshOptions["scp"].leading(args)
	if err != nil {
		return nil, err
	}
	if err := noLateOption(files); err != nil {
		return nil, err
	}
	hosts, err := jumpHosts(opts)
	if err != nil {
		return nil, err
	}
	for _, file := range files {
		if host, ok := hostOf(file); ok {
			hosts = append(hosts, host)
		} else if strings.Contains(file, "://") {
			return nil, errSSHTarget
		}
	}
	return hosts, nil
}

func rsyncTargets(args []string) ([]string, error) {
	opts, files, err := rsyncOptions.anywhere(args)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, o := range opts {
		if o.name != "-e" && o.name != "--rsh" {
			continue
		}
		jumps, err := remoteShell(o.value)
		if err != nil {
			return nil, err
		}
		hosts = append(hosts, jumps...)
	}
	for _, file := range files {
		host, ok := hostOf(file)
		if strings.Contains(file, "://") || ok && strings.Contains(file, "::") {
			return nil, errSSHTarget
		}
		if ok {
			hosts = append(hosts, host)
		}
	}
	return hosts, nil
}

func remoteShell(value string) ([]string, error) {
	words := strings.Fields(value)
	if len(words) == 0 || words[0] != "ssh" && words[0] != sshBin || strings.ContainsAny(value, "'\"\\") {
		return nil, errRemoteShell
	}
	opts, rest, err := sshOptions["ssh"].leading(words[1:])
	if err != nil {
		return nil, err
	}
	if len(rest) > 0 {
		return nil, errRemoteShell
	}
	return jumpHosts(opts)
}

func gitTargets(ctx context.Context, args []string, cwd string) ([]string, error) {
	for len(args) > 1 && args[0] == "-C" {
		if cwd = filepath.Join(cwd, args[1]); filepath.IsAbs(args[1]) {
			cwd = args[1]
		}
		args = args[2:]
	}
	if len(args) == 0 {
		return nil, errGitRemote
	}
	sub := args[0]
	allowed, ok := gitOptions[sub]
	if !ok {
		return nil, errGitRemote
	}
	_, rest, err := allowed.anywhere(args[1:])
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, errGitRemote
	}
	urls, err := gitURLs(ctx, sub, rest[0], cwd)
	if err != nil {
		return nil, err
	}
	var hosts []string
	for _, u := range urls {
		host, ok := hostOf(u)
		if !ok {
			return nil, errNotSSH
		}
		hosts = append(hosts, host)
	}
	return hosts, nil
}

func gitURLs(ctx context.Context, sub, remote, cwd string) ([]string, error) {
	byAddress := []string{"ls-remote", "--get-url", remote}
	if sub == "clone" {
		inside, err := git(ctx, cwd, byAddress...)
		if err != nil {
			return nil, err
		}
		outside, err := git(ctx, "/", byAddress...)
		return strings.Fields(inside + outside), err
	}
	names, err := git(ctx, cwd, "config", "--list", "--name-only", "-z")
	if err != nil {
		return nil, err
	}
	if slices.ContainsFunc(strings.Split(names, "\x00"), func(name string) bool { return strings.EqualFold(name, "remotes."+remote) }) {
		return nil, errRemoteGroup
	}
	list, err := git(ctx, cwd, "remote")
	if err != nil {
		return nil, err
	}
	known := slices.Contains(strings.Fields(list), remote)
	switch {
	case known && sub == "push":
		list, err = git(ctx, cwd, "remote", "get-url", "--all", "--push", remote)
	case known:
		list, err = git(ctx, cwd, "remote", "get-url", "--all", remote)
	case sub == "push":
		return nil, errPushRemote
	default:
		list, err = git(ctx, cwd, byAddress...)
	}
	return strings.Fields(list), err
}

func git(ctx context.Context, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitWait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = gitWaitTail
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("git did not name the remotes of this folder")
	}
	return string(out), nil
}

func hostOf(target string) (string, bool) {
	if strings.Contains(target, "://") {
		u, err := url.Parse(target)
		if err != nil || !slices.Contains(sshSchemes, u.Scheme) {
			return "", false
		}
		return strings.ToLower(u.Hostname()), true
	}
	from := strings.LastIndex(target, "]") + 1
	i := strings.IndexByte(target[from:], ':')
	if i < 0 || strings.Contains(target[:from+i], "/") {
		return "", false
	}
	return bareHost(target[:from+i]), true
}

func bareHost(target string) string {
	host := target[strings.LastIndex(target, "@")+1:]
	return strings.TrimSuffix(strings.ToLower(strings.Trim(host, "[]")), ".")
}

func cleanHosts(in []string) ([]string, error) {
	hosts := cleanList(in)
	for i, h := range hosts {
		if hosts[i] = bareHost(h); !hostPattern.MatchString(hosts[i]) {
			return nil, fmt.Errorf("hosts: %q is not a host name", clipLine(h, maxNameShown))
		}
	}
	return cleanList(hosts), nil
}
