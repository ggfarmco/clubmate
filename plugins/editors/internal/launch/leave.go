package launch

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

// leaveLimit is shorter than the timeout of editors.leave-worktree, so a removal that was refused for time closes nothing later.
const leaveLimit = 45 * time.Second

var errRelativePath = errors.New("path must be absolute")

type Leave struct {
	Workspace string
	Path      string
	Force     bool
	Released  bool
}

// LeaveWorktree stops new starts in the worktree, checks every file that would be lost, and only then closes a terminal.
// The worktree stays closed for starts until git says that it is released.
func (s *Service) LeaveWorktree(ctx context.Context, in Leave) error {
	if !filepath.IsAbs(in.Path) {
		return errRelativePath
	}
	if in.Released {
		s.Release(in.Path)
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, leaveLimit)
	defer cancel()
	s.Hold(in.Path)
	err := s.leave(ctx, in)
	if err != nil {
		s.Release(in.Path)
	}
	return err
}

// GuardSwitch refuses a branch switch of the checkout at root while text would be lost, or while a Neovim in a terminal there has no link to say so.
func (s *Service) GuardSwitch(ctx context.Context, workspace, root string) error {
	list, err := s.terminals(ctx, workspace)
	if err != nil {
		return err
	}
	return s.ports.Linked.GuardSwitch(ctx, links.AtRisk{
		Workspace: workspace, Root: root,
		Terminals: silentNvim(list, s.ports.Linked.Linked(workspace).Links, func(at string) bool { return links.Same(at, root) }),
	})
}

func (s *Service) terminals(ctx context.Context, workspace string) ([]contract.TerminalInstance, error) {
	on, err := s.ports.Terminals.On(ctx)
	if err != nil || !on {
		return nil, err
	}
	return s.ports.Terminals.Instances(ctx, workspace)
}

func (s *Service) leave(ctx context.Context, in Leave) error {
	list, err := s.terminals(ctx, in.Workspace)
	if err != nil {
		return err
	}
	if !in.Force {
		if err := s.settle(ctx, in.Workspace, list); err != nil {
			return err
		}
	}
	folder := gitrepo.Canonical(in.Path)
	ends := endsWith(list, s.ports.Linked.Linked(in.Workspace).Links, func(root string) bool {
		return filepath.IsAbs(root) && gitrepo.Within(gitrepo.Canonical(root), folder)
	})
	if !in.Force {
		if err := s.lost(ctx, in, ends); err != nil {
			return err
		}
	}
	for _, t := range ends {
		if err := s.ports.Terminals.Close(ctx, in.Workspace, t.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) lost(ctx context.Context, in Leave, ends []contract.TerminalInstance) error {
	risk := links.AtRisk{Workspace: in.Workspace, Root: in.Path}
	for _, t := range ends {
		if t.Process != "" {
			risk.Terminals = append(risk.Terminals, links.AtRiskTerminal{Session: t.Session, Nvim: true})
		}
	}
	held := s.ports.Linked.Unsaved(ctx, risk)
	if !held.Any() {
		return ctx.Err()
	}
	return editorapi.UnsavedError(held.Files, held.Unknown)
}

// settle gives each running Neovim time to connect again after a restart of this plugin.
func (s *Service) settle(ctx context.Context, workspace string, list []contract.TerminalInstance) error {
	linked := s.ports.Linked.Linked(workspace).Links
	for _, t := range list {
		left := s.ports.Linked.Unsettled(time.Now())
		if left <= 0 {
			return nil
		}
		if t.Exited || !runsNvim(t.Process) || hasLink(linked, t.Session) {
			continue
		}
		if _, err := s.await(ctx, t.Session, contract.EditorCanUnsaved, left); err != nil && ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return nil
}
