package starts

import (
	"context"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const (
	treePoll = 300 * time.Millisecond
	treeWait = 5 * time.Second

	treeTakenText = "the worktree %s already exists: type another branch, or remove the worktree"
	treeHalfText  = "the worktree %s exists, but Clubmate did not finish it for this session: remove it, then send any message, and the first prompt goes with it"
)

type Tree struct {
	Path   string `json:"path"`
	Branch string `json:"branch"`
	MadeBy string `json:"madeBy"`
}

func (t Tree) Free() error {
	if t.there() {
		return fmt.Errorf(treeTakenText, t.Branch)
	}
	return nil
}

func (t Tree) Make(ctx context.Context, make func(ctx context.Context) (string, error), known func(ctx context.Context) ([]Tree, error)) (string, error) {
	for {
		note, err := make(ctx)
		switch {
		case err == nil:
			return note, nil
		case strings.Contains(err.Error(), gitrepo.ErrBusy.Error()):
			if !pause(ctx) {
				return "", err
			}
		case !t.there():
			return "", err
		case t.madeBefore(ctx, known):
			return "", nil
		default:
			return "", fmt.Errorf(treeHalfText, t.Branch)
		}
	}
}

func (t Tree) madeBefore(ctx context.Context, known func(ctx context.Context) ([]Tree, error)) bool {
	ctx, cancel := context.WithTimeout(ctx, treeWait)
	defer cancel()
	for {
		trees, err := known(ctx)
		if err == nil && slices.ContainsFunc(trees, t.in) {
			return true
		}
		if !pause(ctx) {
			return false
		}
	}
}

func (t Tree) in(made Tree) bool {
	return made.Branch == t.Branch && made.MadeBy == t.MadeBy && gitrepo.Within(gitrepo.Canonical(t.Path), gitrepo.Canonical(made.Path))
}

func (t Tree) there() bool {
	_, err := os.Lstat(t.Path)
	return err == nil
}

func pause(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(treePoll):
		return true
	}
}
