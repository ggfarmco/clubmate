package launch

import (
	"context"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/gitrepo"
)

const renameWait = 5 * time.Second

func (s *Service) BranchSwitched(ctx context.Context, workspace, root string) {
	ctx, cancel := context.WithTimeout(ctx, renameWait)
	defer cancel()
	pluginsdk.LogError("editors", "rename the terminal of Neovim", s.rename(ctx, workspace, root))
}

func (s *Service) rename(ctx context.Context, workspace, root string) error {
	if !filepath.IsAbs(root) {
		return nil
	}
	list, err := s.ports.Terminals.Instances(ctx, workspace)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(list, func(t contract.TerminalInstance) bool { return t.Editor && !t.Exited && links.Same(t.Root, root) })
	if i < 0 || !renamesNvim(list[i].Title, branchAt(ctx, list[i].Root), filepath.Base(list[i].Root)) {
		return nil
	}
	t := list[i]
	return s.ports.Terminals.Rename(ctx, workspace, t.ID, nvimTitleAt(ctx, t.Root, titles(slices.Delete(list, i, i+1))))
}

func nvimTitleAt(ctx context.Context, root string, taken []string) string {
	project := root
	if tree, ok := gitrepo.RepoRoot(root); ok {
		project = tree
		if main, ok := gitrepo.PrimaryRoot(tree); ok {
			project = main
		}
	}
	return nvimTitle(branchAt(ctx, root), filepath.Base(root), filepath.Base(project), taken)
}

func branchAt(ctx context.Context, root string) string {
	branch := gitrepo.BranchAt(ctx, root)
	if gitrepo.Detached(branch) {
		return ""
	}
	return branch
}
