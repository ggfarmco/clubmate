package main

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/environ"
)

const (
	toolGitHub = "gh"
	toolGitLab = "glab"

	forgeCallLimit   = 20 * time.Second
	forgeCreateLimit = 60 * time.Second
	forgeBytes       = 1 << 20
	remoteOrigin     = "origin"
)

var (
	forgeDropEnv = []string{"GH_REPO", "GH_HOST", "GH_DEBUG", "GH_FORCE_TTY", "GITLAB_HOST", "GITLAB_URI", "GITLAB_API_HOST", "GITLAB_REPO", "GITLAB_GROUP", "GL_HOST", "CLICOLOR_FORCE", "DEBUG"}
	anyHostToken = []string{"GH_TOKEN", "GITHUB_TOKEN", "GH_ENTERPRISE_TOKEN", "GITHUB_ENTERPRISE_TOKEN", "GITLAB_TOKEN", "GITLAB_ACCESS_TOKEN", "OAUTH_TOKEN"}
	forgeEnv     = []string{"GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "GLAB_CHECK_UPDATE=false", "NO_PROMPT=1", "GIT_TERMINAL_PROMPT=0", "NO_COLOR=1", "LC_ALL=C"}
)

type forge interface {
	Access(ctx context.Context, r repoRef) (forgeAccess, error)
	Find(ctx context.Context, r repoRef, head, base string) (int, bool, error)
	Create(ctx context.Context, r repoRef, n forgeNew) (int, error)
	Read(ctx context.Context, r repoRef, number int) (forgePR, error)
}

func detectForge(ctx context.Context, dir string) (forge, repoRef, error) {
	ctx, cancel := context.WithTimeout(ctx, forgeCallLimit)
	defer cancel()
	raw, err := runGit(ctx, dir, "config", "--get", "remote."+remoteOrigin+".url")
	if err != nil {
		if ctx.Err() != nil {
			return nil, repoRef{}, forgeError{Kind: failSlow}
		}
		return nil, repoRef{}, forgeError{Kind: failOtherHost}
	}
	urls := []string{string(raw)}
	if real, err := runGit(ctx, dir, "remote", "get-url", remoteOrigin); err == nil {
		urls = append(urls, string(real))
	}
	var first repoRef
	var wait *forgeError
	for _, u := range urls {
		host, path, ok := parseRemote(u)
		if !ok {
			continue
		}
		for _, name := range slices.Compact([]string{host, sshHost(ctx, u, host)}) {
			kind, fail := forgeOf(ctx, dir, name)
			if fail.temporary() {
				wait = &fail
			}
			r := repoRef{Kind: kind, Host: name, Path: path, Dir: dir}
			switch r.Kind {
			case forgeGitHub:
				return github{}, r, nil
			case forgeGitLab:
				return gitlab{}, r, nil
			}
			if first.Host == "" {
				first = r
			}
		}
	}
	if wait != nil {
		return nil, first, *wait
	}
	return nil, first, forgeError{Kind: failOtherHost, Host: first.Host}
}

func sshHost(ctx context.Context, remote, host string) string {
	if strings.HasPrefix(strings.TrimSpace(remote), "http") || namedForge(host) != "" || strings.HasPrefix(host, "-") {
		return host
	}
	out, _, err := runTool(ctx, "", os.Environ(), "", "ssh", "-G", host)
	if err != nil {
		return host
	}
	for line := range strings.Lines(string(out)) {
		if name, ok := strings.CutPrefix(line, "hostname "); ok {
			real, _, _ := parseRemote("ssh://" + strings.TrimSpace(name) + "/a/b")
			if real != "" {
				return real
			}
		}
	}
	return host
}

func forgeOf(ctx context.Context, dir, host string) (kind string, fail forgeError) {
	if kind := namedForge(host); kind != "" {
		return kind, forgeError{}
	}
	if strings.HasPrefix(host, "-") {
		return "", forgeError{}
	}
	if _, err := forgeCall(ctx, forgeCallLimit, repoRef{Host: host, Dir: dir}, toolGitHub, "", "auth", "token", "--hostname", host); err == nil {
		return forgeGitHub, forgeError{}
	}
	_, err := forgeCall(ctx, forgeCallLimit, repoRef{Host: host, Dir: dir}, toolGitLab, "", "auth", "status", "--hostname", host)
	if err == nil {
		return forgeGitLab, forgeError{}
	}
	return likelyForge(host), forgeFail(err)
}

func forgeCall(ctx context.Context, limit time.Duration, r repoRef, tool, stdin string, args ...string) ([]byte, error) {
	if _, err := exec.LookPath(tool); err != nil {
		return nil, forgeError{Kind: failNoCLI, Host: r.Host, Tool: tool}
	}
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	out, said, err := runTool(ctx, r.Dir, forgeEnviron(r.Host), stdin, tool, args...)
	if ctx.Err() != nil {
		return nil, forgeError{Kind: failSlow, Host: r.Host, Tool: tool}
	}
	if err != nil {
		exit := -1
		if ee, ok := errors.AsType[*exec.ExitError](err); ok {
			exit = ee.ExitCode()
		}
		return out, failureOf(tool, r.Host, strings.TrimSpace(said+"\n"+string(out[:min(len(out), 1024)])), exit)
	}
	if len(out) >= forgeBytes {
		return nil, forgeError{Kind: failOther, Host: r.Host, Tool: tool, Detail: "the answer is too long"}
	}
	return out, nil
}

func forgeEnviron(host string) []string {
	env := environ.Drop(os.Environ(), forgeDropEnv...)
	if namedForge(host) == "" {
		env = environ.Drop(env, anyHostToken...)
	}
	return append(env, forgeEnv...)
}

func forgeFail(err error) forgeError {
	if e, ok := errors.AsType[forgeError](err); ok {
		return e
	}
	return forgeError{Kind: failOther, Detail: err.Error()}
}
