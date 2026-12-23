package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"path/filepath"
	"strings"

	"clubmate/plugins/internal/gitrepo"
)

func testStateCommand(ctx context.Context, a *app, c call) (any, error) {
	if c.via != discardPlugin || c.agentCall {
		return nil, errTestStateVia
	}
	if !filepath.IsAbs(c.args.Path) {
		return nil, errRelativePath
	}
	ctx, cancel := context.WithTimeout(ctx, testStateWait)
	defer cancel()
	f, own, err := folderOf(ctx, c, c.args.Path)
	if err != nil {
		return nil, err
	}
	shared := own.Real == f.Trees[0].Real || own.Branch == ""
	mode := landModeBranch
	if shared {
		mode = landModeIndex
	}
	into, _, target, old, _, err := a.landTarget(ctx, c, f, own, mode)
	if err != nil {
		return nil, err
	}
	script, err := repoScript(ctx, target.Path, old, landTestScript)
	if err != nil {
		return nil, err
	}
	head, err := revParse(ctx, own.Path, currentHead)
	if err != nil {
		return nil, err
	}
	out := testState{Script: script != nil, Head: head}
	if script == nil {
		return out, nil
	}
	q := testLookup{a: a, c: c, repo: f.Trees[0].Real, sum: scriptSum(script)}
	switch {
	case !shared && own.Branch != into:
		err = q.branch(ctx, own, old, &out)
	case c.args.Session != "":
		err = q.staged(ctx, own, &out)
	}
	return out, err
}

type testLookup struct {
	a    *app
	c    call
	repo string
	sum  string
}

func (q testLookup) staged(ctx context.Context, own gitrepo.Worktree, out *testState) error {
	tree, err := gitrepo.StagedTree(ctx, own.Path)
	if err != nil {
		return err
	}
	receipts, err := q.a.testKeys(ctx, q.c, landTestPrefix)
	if err != nil || len(receipts[receiptKey(q.repo, tree, q.sum)]) > 0 {
		return err
	}
	return q.failure(ctx, tree, q.c.args.Session, out)
}

func (q testLookup) branch(ctx context.Context, own gitrepo.Worktree, target string, out *testState) error {
	tree, err := revParse(ctx, own.Path, out.Head+"^{tree}")
	if err != nil {
		return err
	}
	status, err := run(ctx, own.Path, "status", "--porcelain")
	if err != nil {
		return err
	}
	receipts, err := q.a.testKeys(ctx, q.c, landTestPrefix)
	if err != nil {
		return err
	}
	if len(bytes.TrimSpace(status)) == 0 {
		receipt, err := q.a.readReceipt(ctx, q.c, receipts[receiptKey(q.repo, tree, q.sum)])
		if err != nil {
			return err
		}
		if receipt != nil {
			out.Outcome, out.Note = testPassed, receipt.Note
			return nil
		}
		if err := q.failure(ctx, tree, "", out); err != nil || out.Outcome != "" {
			return err
		}
	}
	out.Before, err = q.passedBefore(ctx, own, target, receipts)
	return err
}

func (q testLookup) failure(ctx context.Context, tree, session string, out *testState) error {
	keys, err := q.a.testKeys(ctx, q.c, landFailPrefix)
	if err != nil {
		return err
	}
	for _, key := range keys[receiptKey(q.repo, tree, q.sum)] {
		var f failRecord
		if _, err := q.c.h.StorageGet(ctx, key, &f); err != nil {
			return err
		}
		if session == "" || f.Session == session {
			out.Outcome, out.Note = testFailed, f.Note
			if f.TimedOut {
				out.Outcome = testTimedOut
			}
			return nil
		}
	}
	return nil
}

func (q testLookup) passedBefore(ctx context.Context, own gitrepo.Worktree, target string, receipts testKeys) (bool, error) {
	log, err := run(ctx, own.Path, "log", "-g", "--format=%H %T", "-n", testReflog, headsPrefix+own.Branch, "--")
	if err != nil {
		return false, err
	}
	seen := map[string]bool{}
	for line := range strings.Lines(string(log)) {
		commit, tree, _ := strings.Cut(strings.TrimSpace(line), " ")
		if seen[commit] || len(receipts[receiptKey(q.repo, tree, q.sum)]) == 0 {
			continue
		}
		seen[commit] = true
		landed, err := isAncestor(ctx, own.Path, commit, target)
		if err != nil {
			return false, err
		}
		if !landed {
			return true, nil
		}
	}
	return false, nil
}

func isAncestor(ctx context.Context, dir, commit, of string) (bool, error) {
	out, err := gitrepo.Run(ctx, dir, "merge-base", "--is-ancestor", commit, of)
	if ee, ok := errors.AsType[*exec.ExitError](err); ok && ee.ExitCode() == 1 {
		return false, nil
	}
	return err == nil, gitError(out, err)
}
