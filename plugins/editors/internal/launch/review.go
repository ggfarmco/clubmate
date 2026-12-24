package launch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/editorapi"
)

const theReview = "The review"

func (s *Service) StartReview(ctx context.Context, in ReviewStart) (Started, error) {
	t, err := s.target(ctx, ForReviews)
	if err != nil {
		return Started{}, err
	}
	if t.ID != CommandID {
		return Started{}, errors.New(cmp.Or(t.Problem, editorapi.NoEditorChosen))
	}
	may := mayLaunch(in.Who, in.From, t.Terminal)
	if may != start && may != startQuietly {
		return Started{}, errors.New(onTheMac(theReview, t.Name))
	}
	if err := s.terminalsOn(ctx, ForReviews, t); err != nil {
		return Started{}, err
	}
	list, err := s.ports.Terminals.Instances(ctx, in.Workspace)
	if err != nil {
		return Started{}, err
	}
	was := slices.IndexFunc(list, func(one contract.TerminalInstance) bool { return one.ID == in.Was.Terminal })
	open := was >= 0 && OwnTerminal(list, in.Was.Terminal)
	if open && in.Reopen {
		return in.Was, s.front(ctx, in, may)
	}
	if t.Gone {
		return Started{}, errors.New(t.gone())
	}
	now, err := t.command.changes(ctx, in)
	if err != nil {
		return Started{}, fmt.Errorf("Couldn't read the changes: %w", err)
	}
	if open && in.Was.Command == t.text && t.command.shows(in.Was, now) {
		return in.Was, s.front(ctx, in, may)
	}
	argv, err := s.held(reviewArgv(t.command.at(t.at), in.Worktree, now), "--review", in.ID)
	if err != nil {
		return Started{}, err
	}
	id, err := s.ports.Terminals.New(ctx, Terminal{
		Workspace: in.Workspace, Command: argv, Title: reviewTitle(t.Name, in.Subject, in.Worktree), Root: in.Worktree, Quiet: may == startQuietly, Once: true,
	})
	if err != nil {
		return Started{}, err
	}
	if open {
		pluginsdk.LogError("editors", "rename the old review", s.ports.Terminals.Rename(ctx, in.Workspace, in.Was.Terminal, oldTitle(list[was].Title, titles(list))))
	}
	return Started{Terminal: id, Command: t.text, Base: now.base, Tree: now.tree}, nil
}

func (s *Service) ReviewArgv(ctx context.Context, in ReviewStart) (argv []string, now Started, err error) {
	c, at, refused := s.check(ForReviews, in.Command)
	if refused != nil {
		return nil, Started{}, refused
	}
	read, err := c.changes(ctx, in)
	return reviewArgv(c.at(at), in.Worktree, read), Started{Command: in.Command, Base: read.base, Tree: read.tree}, err
}

func (s *Service) ReviewTerminals(ctx context.Context, workspace string) (runs map[string]bool, err error) {
	list, err := s.ports.Terminals.Instances(ctx, workspace)
	return ownTerminals(list), err
}

func (s *Service) CloseReview(ctx context.Context, workspace, terminal string) error {
	runs, err := s.ReviewTerminals(ctx, workspace)
	if _, own := runs[terminal]; err != nil || !own {
		return err
	}
	return s.ports.Terminals.Close(ctx, workspace, terminal)
}

func (s *Service) front(ctx context.Context, in ReviewStart, may verdict) error {
	if may == startQuietly {
		return nil
	}
	return s.ports.Terminals.Show(ctx, in.Workspace, in.Was.Terminal)
}

func (c command) shows(was Started, now changes) bool {
	return c.comparesItself() || was.Base == now.base && was.Tree == now.tree
}

func ProgramOf(text string) string {
	return programName(asStored(text).prog())
}

func titles(list []contract.TerminalInstance) []string {
	out := make([]string, len(list))
	for i, t := range list {
		out[i] = t.Title
	}
	return out
}
