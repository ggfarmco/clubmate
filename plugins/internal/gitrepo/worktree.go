package gitrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"

	"clubmate/pkg/files"
)

const GateTreePrefix = ".gate-"

var ErrNotRepo = errors.New("not a git folder")

type Worktree struct {
	Path    string
	Real    string
	Head    string
	Branch  string
	Bare    bool
	Locked  bool
	LockWhy string
}

type Folder struct {
	Repo     string
	Real     string
	Rel      string
	Trees    []Worktree
	Checkout Worktree
}

func Primary(ctx context.Context, worktree string) (string, error) {
	f, err := OpenFolder(ctx, worktree)
	switch {
	case errors.Is(err, ErrNotRepo):
		return "", nil
	case err != nil:
		return "", err
	case len(f.Trees) == 0:
		return "", nil
	}
	return f.Trees[0].Real, nil
}

func OpenFolder(ctx context.Context, repo string) (*Folder, error) {
	top, ok := RepoRoot(repo)
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotRepo, repo)
	}
	trees, err := Worktrees(ctx, top)
	if err != nil {
		return nil, err
	}
	resolved := Canonical(repo)
	checkout := Longest(trees, resolved)
	if checkout == nil {
		return nil, fmt.Errorf("%w: %s", ErrNotRepo, repo)
	}
	rel, err := filepath.Rel(checkout.Real, resolved)
	if err != nil {
		return nil, err
	}
	return &Folder{Repo: repo, Real: resolved, Rel: rel, Trees: trees, Checkout: *checkout}, nil
}

func (f *Folder) DefaultName(ctx context.Context) string {
	name, err := DefaultBranch(ctx, f.Checkout.Path)
	if err != nil {
		return ""
	}
	return name
}

func (f *Folder) Primary(defaultName string, t Worktree) bool {
	return t.Real == f.Trees[0].Real || defaultName != "" && t.Branch == defaultName
}

func (f *Folder) GateTree(t Worktree) bool {
	return filepath.Dir(t.Real) == filepath.Join(f.Trees[0].Real, ".worktrees") && strings.HasPrefix(filepath.Base(t.Real), GateTreePrefix)
}

func (f *Folder) Mapped(t Worktree) string {
	return filepath.Join(t.Real, f.Rel)
}

func (f *Folder) Selection(t Worktree) string {
	if f.Mapped(t) == f.Real {
		return ""
	}
	return filepath.Join(t.Path, f.Rel)
}

// OpenRoot is what an editor or a terminal opens for the worktree: the workspace folder in it, or its top when its branch does not have that folder.
func (f *Folder) OpenRoot(t Worktree) string {
	root := f.Mapped(t)
	if f.Selection(t) == "" {
		root = f.Repo
	}
	if !files.IsDir(root) {
		return t.Real
	}
	return root
}

func (f *Folder) Member(path string) (Worktree, bool) {
	if !filepath.IsAbs(path) {
		return Worktree{}, false
	}
	target := Canonical(filepath.Clean(path))
	for _, t := range f.Trees {
		if t.Real == target && !t.Bare {
			return t, true
		}
	}
	return Worktree{}, false
}

func Worktrees(ctx context.Context, top string) ([]Worktree, error) {
	out, err := Run(ctx, top, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, err
	}
	var trees []Worktree
	for field := range strings.SplitSeq(string(out), "\x00") {
		if path, ok := strings.CutPrefix(field, "worktree "); ok {
			trees = append(trees, Worktree{Path: path, Real: Canonical(path)})
			continue
		}
		if len(trees) == 0 {
			continue
		}
		t := &trees[len(trees)-1]
		if head, ok := strings.CutPrefix(field, "HEAD "); ok {
			t.Head = head
		} else if branch, ok := strings.CutPrefix(field, "branch "); ok {
			t.Branch = strings.TrimPrefix(branch, "refs/heads/")
		} else if field == "bare" {
			t.Bare = true
		} else if field == "locked" {
			t.Locked = true
		} else if why, ok := strings.CutPrefix(field, "locked "); ok {
			t.Locked, t.LockWhy = true, why
		}
	}
	return trees, nil
}

func IndexStamp(top string) string {
	dir := filepath.Join(top, ".git")
	if raw, err := os.ReadFile(dir); err == nil {
		link, ok := strings.CutPrefix(strings.TrimSpace(string(raw)), "gitdir:")
		if !ok {
			return ""
		}
		if dir = strings.TrimSpace(link); !filepath.IsAbs(dir) {
			dir = filepath.Join(top, dir)
		}
	}
	info, err := os.Stat(filepath.Join(dir, "index"))
	if err != nil {
		return ""
	}
	return strconv.FormatInt(info.ModTime().UnixNano(), 36) + "." + strconv.FormatInt(info.Size(), 36)
}

func InEveryWorktree(ctx context.Context, folder string) []string {
	folder = Canonical(folder)
	out := []string{folder}
	top, ok := RepoRoot(folder)
	if !ok {
		return out
	}
	trees, err := Worktrees(ctx, top)
	if err != nil {
		return out
	}
	checkout := Longest(trees, folder)
	if checkout == nil {
		return out
	}
	rel, err := filepath.Rel(checkout.Real, folder)
	if err != nil {
		return out
	}
	for _, t := range trees {
		if dir := filepath.Join(t.Real, rel); !t.Bare && dir != folder {
			out = append(out, dir)
		}
	}
	return out
}

func Longest(trees []Worktree, path string) *Worktree {
	var best *Worktree
	for i, t := range trees {
		if Within(path, t.Real) && (best == nil || len(t.Real) > len(best.Real)) {
			best = &trees[i]
		}
	}
	return best
}

func Within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

func RepoRoot(dir string) (string, bool) {
	home := Home()
	for !home.Is(dir) {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return dir, true
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", false
		}
		dir = parent
	}
	return "", false
}

type HomeDir struct {
	path string
	real string
}

func PrimaryRoot(root string) (string, bool) {
	if os.Getenv("GIT_DIR") != "" {
		return "", false
	}
	main, ok := mainRoot(root)
	if !ok {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(main, ".git", "HEAD")); err != nil {
		return "", false
	}
	return Canonical(main), true
}

func mainRoot(root string) (string, bool) {
	_, common, ok := resolveDirs(root)
	if !ok || filepath.Base(common) != ".git" {
		return "", false
	}
	return filepath.Dir(common), true
}

func Home() HomeDir {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return HomeDir{}
	}
	home = filepath.Clean(home)
	if c := homeCache.Load(); c != nil && c.path == home {
		return *c
	}
	real, err := filepath.EvalSymlinks(home)
	if err != nil {
		real = home
	}
	h := HomeDir{path: home, real: real}
	homeCache.Store(&h)
	return h
}

var homeCache atomic.Pointer[HomeDir]

func (h HomeDir) Is(dir string) bool {
	dir = filepath.Clean(dir)
	return h.path != "" && (dir == h.path || dir == h.real)
}

func Canonical(path string) string {
	rest := ""
	for dir := path; ; {
		if resolved, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(resolved, rest)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return path
		}
		rest = filepath.Join(filepath.Base(dir), rest)
		dir = parent
	}
}
