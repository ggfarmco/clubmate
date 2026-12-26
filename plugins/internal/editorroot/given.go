package editorroot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

var (
	ErrRoot    = errors.New("invalid_params: root must be an absolute path")
	ErrOutside = errors.New("invalid_params: root is not in a folder or worktree of the workspace")
)

func GoneError(root string) error {
	return pluginsdk.WithReason(contract.ReasonGone, fmt.Errorf("the folder is no longer there: %s", root))
}

func Given(ctx context.Context, p pluginsdk.Workspace, root string) (string, error) {
	if !filepath.IsAbs(root) {
		return "", ErrRoot
	}
	root = filepath.Clean(root)
	if !files.IsDir(root) {
		return "", GoneError(root)
	}
	target := gitrepo.Canonical(root)
	if own, found := treeRoot(ctx, p, target); found {
		if gitrepo.Canonical(own) != target {
			return "", fmt.Errorf("invalid_params: root is inside the worktree %s: pass that path", own)
		}
		return own, nil
	}
	if containing(p.Paths(), target) >= 0 {
		return root, nil
	}
	if home, err := Home(p, ""); err == nil && gitrepo.Canonical(home) == target {
		return root, nil
	}
	return "", ErrOutside
}

func treeRoot(ctx context.Context, p pluginsdk.Workspace, target string) (string, bool) {
	first := ""
	for {
		i, f, tree, ok := worktreeOf(ctx, p, target)
		if !ok {
			return first, first != ""
		}
		own := p.Folders[i].Path
		if f.Selection(tree) != "" {
			own = f.Mapped(tree)
		}
		if gitrepo.Canonical(own) == target {
			return own, true
		}
		first = cmp.Or(first, own)
		p.Folders = p.Folders[i+1:]
	}
}

func For(ctx context.Context, p pluginsdk.Workspace, path string) (string, error) {
	if _, root := Locate(ctx, p, path); root != "" {
		return root, nil
	}
	return Home(p, "")
}
