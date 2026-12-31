package editorroot

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

type CodeRootArgs struct {
	Folder string `json:"folder"`
}

type CodeRoot struct {
	Folder string `json:"folder"`
	Root   string `json:"root"`
}

func Home(p pluginsdk.Workspace, folder string) (string, error) {
	paths := p.Paths()
	if slices.Contains(paths, folder) && files.IsDir(folder) {
		return folder, nil
	}
	if i := slices.IndexFunc(paths, files.IsDir); i >= 0 {
		return paths[i], nil
	}
	return os.UserHomeDir()
}

func Locate(ctx context.Context, p pluginsdk.Workspace, path string) (int, string) {
	if !filepath.IsAbs(path) {
		return -1, ""
	}
	target := gitrepo.Canonical(filepath.Clean(path))
	if i, f, tree, ok := worktreeOf(ctx, p, target); ok {
		if f.Selection(tree) == "" {
			return i, p.Folders[i].Path
		}
		return i, f.Mapped(tree)
	}
	if i := containing(p.Paths(), target); i >= 0 {
		return i, p.Folders[i].Path
	}
	return -1, ""
}

func WorkRoot(ctx context.Context, p pluginsdk.Workspace, path string, prefer func(root string) bool) string {
	if _, root := Locate(ctx, p, path); root != "" || !filepath.IsAbs(path) {
		return root
	}
	target := gitrepo.Canonical(filepath.Clean(path))
	first := ""
	for _, folder := range p.Folders {
		f, err := gitrepo.OpenFolder(ctx, folder.Path)
		if err != nil {
			continue
		}
		tree := gitrepo.Longest(f.Trees, target)
		if tree == nil {
			continue
		}
		root := f.OpenRoot(*tree)
		if prefer(root) {
			return root
		}
		first = cmp.Or(first, root)
	}
	return first
}

func worktreeOf(ctx context.Context, p pluginsdk.Workspace, target string) (int, *gitrepo.Folder, gitrepo.Worktree, bool) {
	for i, folder := range p.Folders {
		f, err := gitrepo.OpenFolder(ctx, folder.Path)
		if errors.Is(err, gitrepo.ErrNotRepo) {
			continue
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "worktree list:", err)
			continue
		}
		owning := gitrepo.Longest(f.Trees, target)
		if owning == nil || !gitrepo.Within(target, f.Mapped(*owning)) {
			continue
		}
		return i, f, *owning, true
	}
	return -1, nil, gitrepo.Worktree{}, false
}

func containing(roots []string, target string) int {
	found, longest := -1, -1
	for i, r := range roots {
		dir := gitrepo.Canonical(r)
		if gitrepo.Within(target, dir) && len(dir) > longest {
			found, longest = i, len(dir)
		}
	}
	return found
}
