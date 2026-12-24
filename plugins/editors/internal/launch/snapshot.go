package launch

import (
	"context"
	"errors"
	"fmt"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const (
	snapshotWait    = 10 * time.Second
	snapshotSubject = "Uncommitted changes"
)

var errSnapshotSlow = fmt.Errorf("git took more than %d s", int(snapshotWait.Seconds()))

type changes struct {
	base string
	head string
	tree string
}

func (c command) changes(ctx context.Context, in ReviewStart) (changes, error) {
	out := changes{base: in.Base}
	if c.comparesItself() {
		return out, nil
	}
	ctx, cancel := context.WithTimeout(ctx, snapshotWait)
	defer cancel()
	var err error
	if out.head, out.tree, err = headOf(ctx, in.Worktree, in.Head); err != nil && errors.Is(ctx.Err(), context.DeadlineExceeded) {
		err = errSnapshotSlow
	}
	return out, err
}

func headOf(ctx context.Context, worktree, head string) (commit, tree string, err error) {
	if head != "" {
		if commit, err = gitrepo.ResolveCommit(ctx, worktree, head); err != nil {
			return "", "", err
		}
		tree, err = gitrepo.TreeOf(ctx, worktree, commit)
		return commit, tree, err
	}
	tree, last, err := gitrepo.Snapshot(ctx, worktree)
	if err != nil {
		return "", "", err
	}
	if last != "" {
		committed, err := gitrepo.TreeOf(ctx, worktree, last)
		if err != nil || committed == tree {
			return last, tree, err
		}
	}
	commit, err = gitrepo.CommitTree(ctx, worktree, tree, last, snapshotSubject)
	return commit, tree, err
}
