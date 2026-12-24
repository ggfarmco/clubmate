package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"clubmate/plugins/internal/gitapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	factoryPlugin = "factory"
	pushLimit     = 14 * time.Minute
	pushLines     = 20
)

var (
	errPushVia      = errors.New("git.push-branch is only for the factory plugin")
	errPushArgs     = errors.New("path, branch, tip and into are required")
	errPushDefault  = errors.New("a pull request branch is never the target branch or the default branch")
	errPushMoved    = errors.New("the worktree moved: its branch or commit is not the one to push")
	errPushDirty    = errors.New("the worktree has changes that are not committed: commit them or take them back first")
	errNoRemoteBase = errors.New("origin has no such branch")
)

func pushBranchCommand(ctx context.Context, a *app, c call) (any, error) {
	if c.via != factoryPlugin || c.agent {
		return nil, errPushVia
	}
	branch, into := c.args.Branch, c.args.Into
	if c.args.Path == "" || branch == "" || c.args.Tip == "" || into == "" {
		return nil, errPushArgs
	}
	if !filepath.IsAbs(c.args.Path) {
		return nil, errRelativePath
	}
	f, own, err := folderOf(ctx, c, c.args.Path)
	if err != nil {
		return nil, err
	}
	if err := validBranch(ctx, own.Path, branch); err != nil {
		return nil, err
	}
	if branch == into || branch == f.DefaultName(ctx) {
		return nil, errPushDefault
	}
	head, err := revParse(ctx, own.Path, currentHead)
	if err != nil {
		return nil, err
	}
	if own.Branch != branch || head != c.args.Tip {
		return nil, errPushMoved
	}
	status, err := run(ctx, own.Path, "status", "--porcelain", "--untracked-files=no")
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(string(status)) != "" {
		return gitapi.Pushed{Kind: gitapi.PushDirty, Text: errPushDirty.Error()}, nil
	}
	missing, err := a.pushReceipt(ctx, c, f, own, into)
	if err != nil {
		return nil, err
	}
	if missing != "" {
		return gitapi.Pushed{Kind: gitapi.PushNoReceipt, Text: missing}, nil
	}
	return push(ctx, own.Path, head, branch), nil
}

func (a *app) pushReceipt(ctx context.Context, c call, f *folder, own gitrepo.Worktree, into string) (string, error) {
	target := originRemote + "/" + into
	old, err := remoteTip(ctx, own.Path, target)
	if err != nil {
		return "", err
	}
	script, err := repoScript(ctx, own.Path, old, landTestScript)
	if err != nil || script == nil {
		return "", err
	}
	tree, err := revParse(ctx, own.Path, "HEAD^{tree}")
	if err != nil {
		return "", err
	}
	receipt, err := a.receiptOf(ctx, c, f.Trees[0].Real, tree, scriptSum(script))
	if err != nil || receipt != nil {
		return "", err
	}
	return fmt.Sprintf("no passing test run for this tree: call git_test with path %s and into %s first.", own.Path, target), nil
}

func remoteTip(ctx context.Context, dir, name string) (string, error) {
	ref := remotesPrefix + name
	exists, err := refExists(ctx, dir, ref)
	if err != nil {
		return "", err
	}
	if !exists {
		return "", fmt.Errorf("%w: %s", errNoRemoteBase, name)
	}
	return revParse(ctx, dir, ref+"^{commit}")
}

func push(ctx context.Context, dir, tip, branch string) gitapi.Pushed {
	ctx, cancel := context.WithTimeout(ctx, pushLimit)
	defer cancel()
	said, err := gitrepo.Unattended(ctx, dir, "push", "--porcelain", "--no-follow-tags", "--recurse-submodules=no", originRemote, tip+":"+headsPrefix+branch)
	if err == nil {
		return gitapi.Pushed{Tip: tip}
	}
	out := gitapi.Pushed{Kind: pushFailure(said), Text: lastLines(said, pushLines)}
	if ctx.Err() != nil {
		out.Kind, out.Text = gitapi.GitOther, fmt.Sprintf("git push did not end in %s", pushLimit)
	}
	return out
}

func pushFailure(said string) string {
	low := strings.ToLower(said)
	has := func(words ...string) bool {
		for _, w := range words {
			if strings.Contains(low, w) {
				return true
			}
		}
		return false
	}
	switch {
	case has("failed to push some refs") && !has("[rejected]", "[remote rejected]", "[remote failure]"):
		return cmp.Or(remoteFailure(gitLines(low)), gitapi.PushHook)
	case has("(fetch first)", "(non-fast-forward)"):
		return gitapi.PushBehind
	case has("[remote rejected]", "repository not found", "error: 403", "permission to", "does not appear to be a git repository"):
		return gitapi.PushNoAccess
	}
	return cmp.Or(remoteFailure(low), gitapi.GitOther)
}

func gitLines(low string) string {
	var own []string
	for line := range strings.Lines(low) {
		if strings.HasPrefix(line, "fatal:") || strings.HasPrefix(line, "error: rpc failed") || strings.HasPrefix(line, "send-pack:") {
			own = append(own, line)
		}
	}
	return strings.Join(own, "")
}

func remoteFailure(low string) string {
	for _, f := range []struct {
		kind  string
		words []string
	}{
		{gitapi.GitOffline, []string{"could not resolve host", "failed to connect", "couldn't connect", "connection timed out", "connection refused", "connection reset", "network is unreachable", "no route to host", "operation timed out", "early eof", "the remote end hung up unexpectedly", "error: 429", "error: 500", "error: 502", "error: 503", "error: 504"}},
		{gitapi.GitSignedOut, []string{"could not read username", "could not read password", "authentication failed", "terminal prompts disabled", "permission denied (", "host key verification failed", "error: 401"}},
	} {
		for _, w := range f.words {
			if strings.Contains(low, w) {
				return f.kind
			}
		}
	}
	return ""
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(strings.ToValidUTF8(text, "")), "\n")
	return strings.Join(lines[max(0, len(lines)-n):], "\n")
}
