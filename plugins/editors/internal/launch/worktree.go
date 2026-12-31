package launch

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/files"
	"clubmate/plugins/internal/editorroot"
)

const (
	folderPrefix = "folder/"
	rootsKey     = "roots"
	openFinder   = "-R"
)

var (
	errUserWorktree = errors.New("only the user opens a worktree in the editor")
	errUserFolder   = errors.New("only the user chooses the folder")
	errNotFolder    = errors.New("not a folder of the workspace")
	errUserTerminal = errors.New("only the user opens a terminal here")
	errNoWorktree   = errors.New("root must be a folder or a worktree of the workspace")
	errPathAbsolute = errors.New("path must be absolute")
	errRootAbsolute = errors.New("root must be absolute")
	errNoFile       = errors.New("No connected editor has a file open.")
)

type WorktreeOpened struct {
	Terminal string `json:"terminal,omitempty"`
}

type OpenWorktree struct {
	Workspace string
	Root      string
	From      string
	Who       Who
}

func (s *Service) OpenWorktree(ctx context.Context, in OpenWorktree) (WorktreeOpened, error) {
	t, err := s.target(ctx, ForFiles)
	if err != nil {
		return WorktreeOpened{}, err
	}
	switch {
	case in.Who.Agent || in.Who.Caller != "":
		return WorktreeOpened{}, errUserWorktree
	case t.ID == "":
		return WorktreeOpened{}, errors.New(t.Problem)
	case t.ID == CommandID:
		return WorktreeOpened{}, errors.New(filesOnly(t.Name))
	case mayOpenWorktree(in.Who, in.From) == refuse:
		return WorktreeOpened{}, errors.New(onTheMac(in.Root, t.Name))
	case !filepath.IsAbs(in.Root) || !files.IsDir(in.Root):
		return WorktreeOpened{}, errNoWorktree
	}
	root, err := s.ports.Workspaces.Locate(ctx, in.Workspace, in.Root)
	if err != nil {
		return WorktreeOpened{}, err
	}
	if root == "" {
		return WorktreeOpened{}, errNoWorktree
	}
	if t.Neovim {
		return s.nvimWorktree(ctx, in.Workspace, root)
	}
	return WorktreeOpened{}, s.openFolder(ctx, t, root)
}

func (s *Service) nvimWorktree(ctx context.Context, workspace, root string) (WorktreeOpened, error) {
	link, terminal, err := s.nvimFor(ctx, nvimAsk{workspace: workspace, root: root, capability: contract.EditorCanOpen, show: true, bare: true})
	if err != nil || terminal != "" {
		return WorktreeOpened{Terminal: terminal}, err
	}
	terminal, err = s.TerminalOf(ctx, link)
	if err != nil || terminal == "" {
		return WorktreeOpened{}, err
	}
	return WorktreeOpened{Terminal: terminal}, s.ports.Terminals.Show(ctx, workspace, terminal)
}

func (s *Service) openFolder(ctx context.Context, t target, root string) error {
	if t.Gone {
		return errors.New(t.gone())
	}
	if s.closed(root) {
		return errRemoving
	}
	return s.run(ctx, t, Run{Dir: root, Argv: t.known.folderArgv(t.at, root)})
}

func (s *Service) Shown(ctx context.Context, workspace string) (string, error) {
	if root := s.usedRoot(workspace); root != "" {
		return root, nil
	}
	p, err := s.ports.Workspaces.Get(ctx, workspace)
	if err != nil {
		return "", err
	}
	return s.rootOf(ctx, p)
}

func (s *Service) CodeRoot(ctx context.Context, workspace, folder string, who Who) (editorroot.CodeRoot, error) {
	p, err := s.ports.Workspaces.Get(ctx, workspace)
	if err != nil {
		return editorroot.CodeRoot{}, err
	}
	if folder != "" {
		if err := s.chooseFolder(ctx, p, folder, who); err != nil {
			return editorroot.CodeRoot{}, err
		}
	}
	root, err := s.rootOf(ctx, p)
	if err != nil {
		return editorroot.CodeRoot{}, err
	}
	out := codeRootOf(p, root)
	if out.Folder == "" {
		if i, _ := editorroot.Locate(ctx, p, root); i >= 0 {
			out.Folder = p.Folders[i].Path
		}
	}
	return out, nil
}

func codeRootOf(p contract.Workspace, root string) editorroot.CodeRoot {
	if slices.Contains(p.Paths(), root) {
		return editorroot.CodeRoot{Folder: root, Root: root}
	}
	return editorroot.CodeRoot{Root: root}
}

func (s *Service) chooseFolder(ctx context.Context, p contract.Workspace, folder string, who Who) error {
	if !who.User {
		return errUserFolder
	}
	if !slices.Contains(p.Paths(), folder) {
		return fmt.Errorf("%w: %s", errNotFolder, folder)
	}
	if err := s.ports.Store.StorageSet(ctx, folderPrefix+p.ID, folder); err != nil {
		return err
	}
	return s.turns.Alone(rootsKey, func() error { return s.rootMoved(ctx, p) })
}

// RootsChanged tells the readers about each workspace whose root is another one now. Right after a start the Neovims are not connected yet, so it waits for them.
func (s *Service) RootsChanged(ctx context.Context) error {
	if s.ports.Linked.Unsettled(time.Now()) > 0 {
		return nil
	}
	return s.turns.Alone(rootsKey, func() error {
		all, err := s.ports.Workspaces.All(ctx)
		errs := []error{err}
		for _, p := range all {
			errs = append(errs, s.rootMoved(ctx, p))
		}
		return errors.Join(errs...)
	})
}

func (s *Service) rootMoved(ctx context.Context, p contract.Workspace) error {
	root, err := s.rootOf(ctx, p)
	if err != nil {
		return err
	}
	if s.roots[p.ID] == root {
		return nil
	}
	if err := s.ports.RootMoved(ctx, p.ID, codeRootOf(p, root).Folder); err != nil {
		return err
	}
	s.roots[p.ID] = root
	return nil
}

func (s *Service) rootOf(ctx context.Context, p contract.Workspace) (string, error) {
	if root := s.usedRoot(p.ID); root != "" {
		return root, nil
	}
	var chosen string
	if _, err := s.ports.Store.StorageGet(ctx, folderPrefix+p.ID, &chosen); err != nil {
		return "", err
	}
	return editorroot.Home(p, chosen)
}

func (s *Service) usedRoot(workspace string) string {
	link, ok := s.ports.Linked.LastUsed(workspace)
	if !ok || len(link.Roots) == 0 {
		return ""
	}
	return link.Roots[0]
}

// Spot names a file, or the worktree whose editor has it open.
type Spot struct {
	Path string
	Root string
}

func (s *Service) RevealFile(ctx context.Context, workspace string, at Spot) error {
	path, err := s.fileOf(workspace, at)
	if err != nil {
		return err
	}
	if path == "" {
		return errNoFile
	}
	return s.run(ctx, target{Name: "Finder"}, Run{Dir: "/", Argv: []string{openTool, openFinder, path}})
}

func (s *Service) TerminalHere(ctx context.Context, workspace string, at Spot, who Who) error {
	if !who.User {
		return errUserTerminal
	}
	path, err := s.fileOf(workspace, at)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	switch {
	case path == "" && at.Root != "":
		dir = at.Root
	case path == "":
		if dir, err = s.Shown(ctx, workspace); err != nil {
			return err
		}
	}
	_, err = s.ports.Terminals.New(ctx, Terminal{Workspace: workspace, Root: dir})
	return err
}

func (s *Service) fileOf(workspace string, at Spot) (string, error) {
	if at.Path != "" && !filepath.IsAbs(at.Path) {
		return "", errPathAbsolute
	}
	if at.Root != "" && !filepath.IsAbs(at.Root) {
		return "", errRootAbsolute
	}
	if at.Path != "" {
		return filepath.Clean(at.Path), nil
	}
	link, ok := s.ports.Linked.Find(at.Root, contract.EditorCanOpen, "")
	if at.Root == "" && (!ok || link.Workspace != workspace) {
		link, _ = s.ports.Linked.LastUsed(workspace)
	}
	if !filepath.IsAbs(link.Active.Path) {
		return "", nil
	}
	return link.Active.Path, nil
}
