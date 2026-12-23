package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"
)

var (
	carriedDates = []string{"GIT_AUTHOR_DATE=@0 +0000", "GIT_COMMITTER_DATE=@0 +0000"}
	errNoTree    = errors.New("git merge-tree gave no tree")
)

func CarriedCommit(ctx context.Context, repo, last, upstream string) (string, error) {
	tree, err := CarriedTree(ctx, repo, last, upstream)
	if err != nil {
		return "", err
	}
	return commitTree(ctx, repo, slices.Concat(Identity, carriedDates), tree, last, "Carried")
}

func CarriedTree(ctx context.Context, repo, last, upstream string) (string, error) {
	args := append(slices.Clone(mergePins), "merge-tree", "--write-tree", last, upstream)
	out, err := runWith(ctx, repo, nil, args...)
	if err != nil && !conflicted(err) {
		return "", fmt.Errorf("git merge-tree: %w", err)
	}
	tree, _, _ := strings.Cut(string(out), "\n")
	if tree == "" {
		return "", errNoTree
	}
	return tree, nil
}

func conflicted(err error) bool {
	exit, ok := errors.AsType[*exec.ExitError](err)
	return ok && exit.ExitCode() == 1
}
