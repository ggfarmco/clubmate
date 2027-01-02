package main

import (
	"context"
	"errors"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const (
	// epicSuffix makes the key of the folder of a shared branch. The id of the epic alone may still have the folder that its card had before.
	epicSuffix = "~epic"

	// mergedTimeout is shorter than the time that the agents plugin gives to factory.may-land.
	mergedTimeout = 2 * time.Second
)

// EpicBase is a shared branch to make. Key names its folder for RemoveWorktree. An empty Base is the default branch of the repo; Remote is set on a board that ends with a pull request.
type EpicBase struct{ Workspace, Repo, Key, Branch, Base, Remote string }

func (e *localExecutor) MakeBase(ctx context.Context, b EpicBase) error {
	lock := e.lock("card:" + b.Key)
	lock.Lock()
	defer lock.Unlock()
	s := StepStart{Workspace: b.Workspace, Repo: b.Repo, Card: b.Key, Branch: b.Branch, Base: b.Base, Remote: b.Remote}
	place, err := e.OpenBase(ctx, b.Workspace, b.Repo, b.Branch)
	path, repo := place.Path, place.Docs
	if errors.Is(err, errBaseGone) {
		path, repo, err = e.newWorktree(ctx, s)
	}
	if err != nil {
		return err
	}
	return e.keepTree(ctx, s, repo, path)
}

func (e *localExecutor) Merged(ctx context.Context, _, card, branch string) (bool, error) {
	e.mu.Lock()
	rec := e.cards[card]
	e.mu.Unlock()
	if rec.Worktree == "" || rec.Branch == "" {
		return false, errWorktreeGone
	}
	ctx, cancel := context.WithTimeout(ctx, mergedTimeout)
	defer cancel()
	return gitrepo.IsAncestor(ctx, rec.Worktree, "refs/heads/"+branch, "refs/heads/"+rec.Branch)
}
