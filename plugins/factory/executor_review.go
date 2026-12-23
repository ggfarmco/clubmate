package main

import (
	"context"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const basesTimeout = 8 * time.Second

func (e *localExecutor) ReviewBases(ctx context.Context, card, base string, commits []string) (ReviewBases, error) {
	tree, ok := e.Worktree(card)
	if !ok {
		return ReviewBases{}, errWorktreeGone
	}
	if _, err := os.Stat(tree); err != nil {
		return ReviewBases{}, errWorktreeGone
	}
	ctx, cancel := context.WithTimeout(ctx, basesTimeout)
	defer cancel()
	r := basesReader{e: e, tree: tree, base: baseRef(base)}
	out, err := r.read(ctx, commits)
	if err != nil {
		return ReviewBases{}, slowRead(ctx, err)
	}
	return out, nil
}

type basesReader struct {
	e          *localExecutor
	tree, base string
}

func (r basesReader) read(ctx context.Context, commits []string) (ReviewBases, error) {
	whole, err := r.word(ctx, "merge-base", r.base, "HEAD")
	if err != nil {
		return ReviewBases{}, err
	}
	out := ReviewBases{Whole: whole, Parents: map[string]string{}}
	if len(commits) == 0 {
		return out, nil
	}
	if out.Order, err = r.order(ctx, commits); err != nil {
		return ReviewBases{}, err
	}
	for _, c := range commits {
		if out.Parents[c], err = r.word(ctx, "rev-parse", "--verify", c+"^1"); err != nil {
			return ReviewBases{}, err
		}
	}
	if out.Outside, err = r.outside(ctx, out.Order, out.Parents); err != nil {
		return ReviewBases{}, err
	}
	last := out.Order[len(out.Order)-1]
	before, err := r.word(ctx, "merge-base", r.base, last)
	if err != nil {
		return ReviewBases{}, err
	}
	out.FromBase = before != whole
	if out.Carried, err = gitrepo.CarriedCommit(ctx, r.tree, last, whole); err != nil {
		return ReviewBases{}, err
	}
	out.After, err = r.changedSince(ctx, out.Carried)
	return out, err
}

func (r basesReader) order(ctx context.Context, commits []string) ([]string, error) {
	raw, err := r.e.git(ctx, r.tree, slices.Concat([]string{"rev-list", "--topo-order", "--reverse", "--ignore-missing"}, commits, []string{"^" + r.base})...)
	if err != nil {
		return nil, err
	}
	var out []string
	for sha := range strings.Lines(string(raw)) {
		for _, c := range commits {
			if strings.HasPrefix(sha, c) {
				out = append(out, c)
			}
		}
	}
	for _, c := range commits {
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (r basesReader) outside(ctx context.Context, order []string, parents map[string]string) (int, error) {
	files := map[string]bool{}
	for i, c := range order {
		parent := parents[c]
		upstream, err := r.word(ctx, "merge-base", r.base, parent)
		if err != nil {
			return 0, err
		}
		from := upstream
		if i > 0 {
			if from, err = gitrepo.CarriedTree(ctx, r.tree, order[i-1], upstream); err != nil {
				return 0, err
			}
		}
		names, err := r.names(ctx, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", from, parent)
		if err != nil {
			return 0, err
		}
		for _, name := range names {
			files[name] = true
		}
	}
	return len(files), nil
}

func (r basesReader) changedSince(ctx context.Context, commit string) (bool, error) {
	names, err := r.names(ctx, "diff", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--ignore-submodules", commit)
	if err != nil || len(names) > 0 {
		return len(names) > 0, err
	}
	names, err = r.names(ctx, "ls-files", "--others", "--exclude-standard", "-z")
	return len(names) > 0, err
}

func (r basesReader) names(ctx context.Context, args ...string) ([]string, error) {
	raw, err := r.e.git(ctx, r.tree, args...)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(strings.Split(string(raw), "\x00"), func(name string) bool { return name == "" }), nil
}

func (r basesReader) word(ctx context.Context, args ...string) (string, error) {
	raw, err := r.e.git(ctx, r.tree, args...)
	return strings.TrimSpace(string(raw)), err
}
