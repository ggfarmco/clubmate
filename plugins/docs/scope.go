package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/docext"
	"clubmate/pkg/docrender"
	"clubmate/pkg/files"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/wikiroot"
)

const (
	worktreesDir = ".worktrees"
	cardLimit    = 5 * time.Second
)

var (
	errNotInWorkspace = errors.New("not in workspace")
	errNotForAgents   = errors.New("not for agents: an agent offers a file with editor_open")
	errNotDocument    = errors.New("not a document")
	errTooLarge       = errors.New("too large")
	errNotFound       = errors.New("not found")
	errKeptCopy       = errors.New("this document is a stored copy: the editor does not open it")
)

func within(roots ...string) func(string) bool {
	return func(path string) bool {
		path = gitrepo.Canonical(filepath.Clean(path))
		return slices.ContainsFunc(roots, func(root string) bool { return root != "" && gitrepo.Within(path, root) })
	}
}

func load(path string, allow func(string) bool) (string, []byte, error) {
	abs := gitrepo.Canonical(filepath.Clean(path))
	if !allow(abs) {
		return abs, nil, errNotInWorkspace
	}
	if !viewable(abs) {
		return abs, nil, errNotDocument
	}
	info, err := os.Stat(abs)
	if errors.Is(err, os.ErrNotExist) {
		return abs, nil, errNotFound
	}
	if err != nil {
		return abs, nil, err
	}
	if !info.Mode().IsRegular() {
		return abs, nil, errNotDocument
	}
	f, err := os.OpenFile(abs, os.O_RDONLY|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return abs, nil, errNotFound
	}
	if err != nil {
		return abs, nil, err
	}
	defer f.Close()
	info, err = f.Stat()
	if err != nil {
		return abs, nil, err
	}
	if !info.Mode().IsRegular() {
		return abs, nil, errNotDocument
	}
	if info.Size() > docext.MaxBytes {
		return abs, nil, errTooLarge
	}
	src, err := io.ReadAll(io.LimitReader(f, docext.MaxBytes+1))
	if err != nil {
		return abs, nil, err
	}
	if len(src) > docext.MaxBytes {
		return abs, nil, errTooLarge
	}
	return abs, src, nil
}

type sessionsFn func() ([]agentsapi.Session, error)

func lazySessions(ctx context.Context, h *pluginsdk.Host, workspaceID string) sessionsFn {
	return sync.OnceValues(func() ([]agentsapi.Session, error) { return agentcall.Sessions(ctx, h, workspaceID) })
}

func (d *docs) landed(ws contract.Workspace, sessions sessionsFn, path string) string {
	sep := string(filepath.Separator)
	if !strings.Contains(path, sep+worktreesDir+sep) {
		return path
	}
	if _, err := os.Lstat(path); err == nil {
		return path
	}
	list, err := sessions()
	if err != nil {
		logError("landed copy of "+path, err)
		return path
	}
	path = gitrepo.Canonical(path)
	tree := ""
	for _, s := range list {
		if t := gitrepo.Canonical(s.Worktree); s.Worktree != "" && gitrepo.Within(path, t) && len(t) > len(tree) {
			tree = t
		}
	}
	rel, err := filepath.Rel(tree, path)
	if tree == "" || err != nil {
		return path
	}
	for _, f := range ws.Folders {
		folder := gitrepo.Canonical(f.Path)
		repo, ok := gitrepo.RepoRoot(folder)
		if !ok {
			continue
		}
		sub, err := filepath.Rel(repo, folder)
		if err != nil {
			continue
		}
		top := tree
		if sub != "." {
			if top, ok = strings.CutSuffix(tree, sep+sub); !ok {
				continue
			}
		}
		if !strings.HasPrefix(top, filepath.Join(repo, worktreesDir)+sep) {
			continue
		}
		if _, err := os.Lstat(filepath.Join(top, ".git")); err == nil {
			return path
		}
		if file := filepath.Join(folder, rel); files.IsFile(file) {
			return file
		}
	}
	return path
}

func viewable(path string) bool {
	return docext.Is(path) || docext.IsArtifact(path)
}

func render(src []byte, path string, allow func(string) bool, refs *factoryapi.Refs, image func(string, []byte) string) (docrender.Doc, string) {
	if docext.IsArtifact(path) {
		return docrender.Artifact(src, path), sdui.DocumentArtifact
	}
	return docrender.Render(src, docrender.Options{Path: path, Allowed: allow, Numbers: refs.Targets(string(src), docrender.BareText, nil), Image: image}), sdui.DocumentMarkdown
}

func (d *docs) scope(ctx context.Context, ws contract.Workspace, sessions sessionsFn) func(string) bool {
	return allowed(ctx, ws, d.sessionUploads(ws.ID, sessions), factoryapi.DossierFolder(d.factory, ws.ID, ""), func(card string) error {
		ctx, cancel := context.WithTimeout(ctx, cardLimit)
		defer cancel()
		return d.h.RunCommand(ctx, cmdid.FactoryCard, ws.ID, map[string]any{"card": card, "limit": 1}, nil)
	})
}

// allowed opens the files of the workspace and the stored copies of its cards. Work.see opens no board, so the copies of a card are
// there for a guest only while Factory shows the card to them, and not when it gives no answer.
func allowed(ctx context.Context, ws contract.Workspace, uploads []string, kept string, shows func(card string) error) func(string) bool {
	if pluginsdk.AskedBy(ctx) == "" {
		if kept != "" {
			uploads = append(uploads, kept)
		}
		return workspaceScope(ctx, ws, uploads)
	}
	files := workspaceScope(ctx, ws, uploads)
	if kept == "" {
		return files
	}
	kept = gitrepo.Canonical(kept)
	open := map[string]bool{}
	return func(path string) bool {
		path = gitrepo.Canonical(filepath.Clean(path))
		if !gitrepo.Within(path, kept) {
			return files(path)
		}
		card, ok := factoryapi.DossierCard(kept, path)
		if !ok {
			return false
		}
		sees, asked := open[card]
		if !asked {
			sees = shows(card) == nil
			open[card] = sees
		}
		return sees
	}
}

func (d *docs) keptCopy(ws, path string) bool {
	kept := factoryapi.DossierFolder(d.factory, ws, "")
	return kept != "" && gitrepo.Within(gitrepo.Canonical(filepath.Clean(path)), gitrepo.Canonical(kept))
}

// fileName is the name of a document for a person. The stored copy of a card has a time in its file name, which nobody gave it.
func (d *docs) fileName(ws, path string) string {
	if d.keptCopy(ws, path) {
		return factoryapi.KeptName(path)
	}
	return filepath.Base(path)
}

// titleOf is the title of a document. Without a heading that is its file name, as fileName gives it.
func titleOf(doc docrender.Doc, path, name string) string {
	if doc.Title == docext.FileTitle(path) {
		return docext.FileTitle(name)
	}
	return doc.Title
}

func (d *docs) listScope(ctx context.Context, ws contract.Workspace, sessions sessionsFn) func(string) bool {
	entries, err := os.ReadDir(d.uploads)
	if err != nil || len(entries) == 0 {
		return workspaceScope(ctx, ws, nil)
	}
	held := make(map[string]bool, len(entries))
	for _, e := range entries {
		held[e.Name()] = true
	}
	return workspaceScope(ctx, ws, slices.DeleteFunc(d.sessionUploads(ws.ID, sessions), func(dir string) bool { return !held[filepath.Base(dir)] }))
}

func (d *docs) sessionUploads(workspaceID string, sessions sessionsFn) []string {
	if d.uploads == "" {
		return nil
	}
	list, err := sessions()
	if err != nil {
		logError("upload scope "+workspaceID, err)
		return nil
	}
	dirs := make([]string, 0, len(list))
	for _, s := range list {
		if s.ID != "" && filepath.Base(s.ID) == s.ID {
			dirs = append(dirs, filepath.Join(d.uploads, s.ID))
		}
	}
	return dirs
}

func workspaceScope(ctx context.Context, ws contract.Workspace, uploads []string) func(string) bool {
	var roots []string
	for _, f := range ws.Folders {
		roots = append(roots, gitrepo.InEveryWorktree(ctx, f.Path)...)
	}
	for _, dir := range append(uploads, wikiDirs(ctx, ws)...) {
		roots = append(roots, gitrepo.Canonical(dir))
	}
	return within(roots...)
}

func wikiDirs(ctx context.Context, ws contract.Workspace) []string {
	var dirs []string
	for _, f := range ws.Folders {
		p, ok, err := wikiroot.Find(ctx, f.Path)
		if err != nil {
			logError("wiki of "+f.Path, err)
			continue
		}
		if ok && !slices.Contains(dirs, p.Dir) {
			dirs = append(dirs, p.Dir)
		}
	}
	return dirs
}
