package editorroot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const RootTopicSuffix = ".root"

var ErrNotFolder = errors.New("not a folder of the workspace")

type Roots struct {
	current    map[string]string
	workspaces map[string]pluginsdk.Workspace
	deleted    map[string]bool
	scratch    map[string]string
	chosen     map[string]string
}

type CodeRootArgs struct {
	Folder string `json:"folder"`
}

type CodeRoot struct {
	Folder string `json:"folder"`
	Root   string `json:"root"`
}

type RootEvent struct {
	Workspace string `json:"workspace"`
	Folder    string `json:"folder"`
}

func NewRoots() Roots {
	return Roots{current: map[string]string{}, workspaces: map[string]pluginsdk.Workspace{}, deleted: map[string]bool{}, scratch: map[string]string{}, chosen: map[string]string{}}
}

func (r Roots) Scratch(workspaceID, root string) {
	r.scratch[workspaceID] = root
}

func (r Roots) Seed(workspaceID, root string) {
	if !r.Seeded(workspaceID) {
		r.scratch[workspaceID] = root
	}
}

func (r Roots) Seeded(workspaceID string) bool {
	_, ok := r.scratch[workspaceID]
	return ok
}

func (r Roots) Choose(workspaceID, folder string) {
	r.chosen[workspaceID] = folder
}

func (r Roots) Follow(p pluginsdk.Workspace) (string, bool, bool, error) {
	if r.deleted[p.ID] {
		return "", false, false, nil
	}
	root := r.scratch[p.ID]
	if !filepath.IsAbs(root) || !isDir(root) {
		home, err := Home(p, r.chosen[p.ID])
		if err != nil {
			return "", false, false, err
		}
		root = home
	}
	prev, known := r.current[p.ID]
	r.current[p.ID] = root
	r.workspaces[p.ID] = p
	return root, known && prev != root, true, nil
}

func Home(p pluginsdk.Workspace, folder string) (string, error) {
	paths := p.Paths()
	if slices.Contains(paths, folder) && isDir(folder) {
		return folder, nil
	}
	if i := slices.IndexFunc(paths, isDir); i >= 0 {
		return paths[i], nil
	}
	return os.UserHomeDir()
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func (r Roots) Current(workspaceID string) (string, bool) {
	if r.deleted[workspaceID] {
		return "", false
	}
	root, ok := r.current[workspaceID]
	return root, ok
}

func (r Roots) Workspace(workspaceID string) pluginsdk.Workspace {
	return r.workspaces[workspaceID]
}

func (r Roots) Tracked() []string {
	ids := make([]string, 0, len(r.current))
	for id := range r.current {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	return ids
}

func (r Roots) Drop(workspaceID string) {
	delete(r.current, workspaceID)
	delete(r.workspaces, workspaceID)
	delete(r.scratch, workspaceID)
	delete(r.chosen, workspaceID)
	r.deleted[workspaceID] = true
}

func (r Roots) Deleted(workspaceID string) bool {
	return r.deleted[workspaceID]
}

func Want(p pluginsdk.Workspace, folder string) (string, error) {
	for _, f := range p.Folders {
		if f.Path == folder {
			return f.Root(), nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrNotFolder, folder)
}

func Describe(p pluginsdk.Workspace, root string) CodeRoot {
	for _, f := range p.Folders {
		if f.Root() == root {
			return CodeRoot{Folder: f.Path, Root: root}
		}
	}
	if slices.Contains(p.Paths(), root) {
		return CodeRoot{Folder: root, Root: root}
	}
	return CodeRoot{Root: root}
}

func PublishMoved(ctx context.Context, h *pluginsdk.Host, p pluginsdk.Workspace, root string) error {
	topic := h.PluginID() + RootTopicSuffix
	_, err := h.Publish(ctx, topic, RootEvent{Workspace: p.ID, Folder: Describe(p, root).Folder})
	return err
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
