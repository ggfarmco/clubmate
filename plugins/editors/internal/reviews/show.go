package reviews

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

const (
	beforeMark = "Before "
	// A press on a screen lives for 15 s, so what the user reads about a silent Neovim must come before that.
	showWait = 12 * time.Second
)

type press struct {
	workspace string
	who       launch.Who
	from      string
	place     place
	left      string
	scope     *editorapi.Scope
	card      *editorapi.ReviewCard
	opener    string
	file      string
	reopen    bool
}

func (s *Service) Show(ctx context.Context, in Show) error {
	if forAgent(in.Who) {
		return errUserOnly
	}
	args := in.Review
	p := press{workspace: in.Workspace, who: in.Who, from: args.From, opener: args.Session, reopen: args.Worktree == ""}
	if rec, ok := s.records.ByID(args.ID); ok {
		p.place, p.left, p.scope = place{Worktree: rec.Worktree, BaseName: rec.BaseName, Head: rec.Head}, rec.Left, rec.Scope
		return s.bring(ctx, args.ID, p)
	}
	p.place = place{Worktree: gitrepo.Canonical(args.Worktree), BaseName: args.Base, Head: args.Head}
	if args.Worktree == "" || args.Base == "" || p.place.id("") != args.ID {
		return errUnknownReview
	}
	return s.bring(ctx, args.ID, p)
}

func (s *Service) Diff(ctx context.Context, in Diff) error {
	if forAgent(in.Who) {
		return errUserOnly
	}
	if err := checkDiff(in.DiffviewArgs); err != nil {
		return err
	}
	at, err := resolve(ctx, in.Cwd, cmp.Or(in.Rev, in.Base), in.Head)
	if err != nil {
		return err
	}
	p := press{workspace: in.Workspace, who: in.Who, from: in.From, place: at, scope: in.Scope, card: in.Card, opener: in.Session, file: in.File}
	if in.Turn > 0 {
		p.left = fmt.Sprintf(beforeMark+"turn %d", in.Turn)
	}
	scope := ""
	if in.Scope != nil {
		scope = in.Scope.ID
	}
	return s.bring(ctx, at.id(scope), p)
}

func (s *Service) bring(ctx context.Context, id string, p press) error {
	return s.shows.Alone(id, func() error { return s.show(ctx, id, p) })
}

func (s *Service) show(ctx context.Context, id string, p press) error {
	if stop, err := s.elsewhere(ctx, id, p); stop {
		return err
	}
	rec, err := s.take(ctx, id, p)
	if err != nil {
		return err
	}
	s.records.edit(id, func(r *standing) { r.showing++ })
	link, err := s.send(ctx, rec, p)
	working := errors.Is(err, links.ErrWorking)
	there := false
	s.events.wait(func() {
		s.records.edit(id, func(r *standing) { r.showing-- })
		there = s.settled(ctx, id, link)
	})
	if err != nil && !working {
		return links.Silent(link, err)
	}
	if !there && !working {
		return fmt.Errorf("%s did not show the review", cmp.Or(link.Editor.Name, "The editor"))
	}
	s.sends.shown(context.WithoutCancel(ctx), id)
	if working {
		return links.Silent(link, err)
	}
	return nil
}

func (s *Service) elsewhere(ctx context.Context, id string, p press) (stop bool, err error) {
	state, err := s.target(ctx, p.workspace, p.place.Worktree)
	if err != nil {
		return true, err
	}
	if state.Review == nil || state.Review.ID == editorapi.NeovimID {
		return false, nil
	}
	if s.inEditor(id, p.workspace) {
		return false, nil
	}
	return true, s.startTool(ctx, id, p)
}

func (s *Service) inEditor(id, workspace string) bool {
	at, _ := s.records.at(id)
	link, linked := s.ports.Linked.At(at.rec.ShownBy)
	return linked && at.state == shown && links.Serves(link, workspace)
}

func (s *Service) target(ctx context.Context, workspace, worktree string) (editorapi.State, error) {
	state, err := s.ports.Tools.State(ctx)
	missing := state.Review != nil && state.Review.Gone && state.Review.ID == editorapi.NeovimID
	if err != nil || state.Review != nil && !missing {
		return state, err
	}
	if _, ok := s.ports.Linked.Serving(workspace, worktree, contract.EditorCanReview); ok {
		return state, nil
	}
	if missing {
		return state, errors.New(editorapi.NeovimMissing)
	}
	return state, errors.New(editorapi.NoEditorChosen)
}

func (s *Service) take(ctx context.Context, id string, p press) (Record, error) {
	at, err := resolveBase(ctx, p.place.Worktree, p.place.BaseName, p.place.Head)
	if err != nil {
		return Record{}, err
	}
	return s.note(ctx, id, p, at, pressed, func(*Record) {})
}

func (s *Service) note(ctx context.Context, id string, p press, at place, what sign, more func(*Record)) (Record, error) {
	var title string
	if p.opener != "" {
		title = s.session(ctx, p.workspace, p.opener).Title
	}
	if what == pressed {
		if err := s.leaveOld(ctx, id, p.workspace); err != nil {
			return Record{}, err
		}
	}
	was, _ := s.records.at(id)
	if link, ok := s.ports.Linked.At(was.rec.ShownBy); ok && was.state == shown && (what == ran || was.rec.Workspace != p.workspace) {
		defer func() {
			logError("move "+id, s.ports.Linked.Call(ctx, link, contract.EditorReviewClose, idParams{ID: id}, nil))
		}()
	}
	_, now, err := s.records.meet(ctx, id, happening{what: what}, func(r *Record) error {
		if r.Workspace != p.workspace && what == pressed {
			r.ShownBy = ""
		}
		r.Workspace = p.workspace
		if what == ran || was.state != shown || r.BaseName != at.BaseName || r.Head != at.Head {
			r.Worktree, r.BaseName, r.Base, r.Head = at.Worktree, at.BaseName, at.Base, at.Head
		}
		if p.opener != "" {
			r.Opener, r.OpenerTitle = p.opener, title
		}
		if p.card != nil || p.opener != "" {
			r.Card = p.card
		}
		if p.scope != nil {
			r.Scope = p.scope
		}
		r.label(cmp.Or(p.left, at.Left))
		r.UsedAt = time.Now()
		more(r)
		return nil
	})
	s.Follow(p.workspace)
	return now.rec, err
}

func (s *Service) leaveOld(ctx context.Context, id, workspace string) error {
	was, _ := s.records.at(id)
	link, ok := s.ports.Linked.At(was.rec.ShownBy)
	if !ok || was.state != shown || links.Serves(link, workspace) {
		return nil
	}
	if err := s.finish(ctx, id, happening{what: missed, by: link.Instance}); err != nil {
		return err
	}
	logError("move "+id, s.ports.Linked.Call(ctx, link, contract.EditorReviewClose, idParams{ID: id}, nil))
	return nil
}

func (s *Service) send(ctx context.Context, rec Record, p press) (links.Link, error) {
	show := p.who.User || p.from == editorapi.FromMac
	wait, cancel := context.WithTimeout(ctx, showWait)
	defer cancel()
	link, err := s.linkFor(wait, rec, show)
	if err != nil {
		if wait.Err() != nil && ctx.Err() == nil {
			return link, errors.New(editorapi.NeovimSilent)
		}
		return link, err
	}
	reveal := func() {}
	if show && link.Session != "" {
		reveal = func() { logError("show Neovim", s.ports.Tools.Reveal(ctx, link)) }
	}
	left, right := sides(rec)
	params := showParams{
		ID: rec.ID, Worktree: rec.Worktree, BaseName: rec.BaseName, Base: rec.Base, Head: rec.Head, Scope: rec.Scope, Layout: s.layoutOf(ctx, link),
		Labels: labels{Left: left, Right: right}, About: aboutOf(rec, gitrepo.BranchAt(ctx, rec.Worktree), rec.RecipientTitle), File: p.file,
	}
	return link, links.Revealing(reveal, func() error { return s.ports.Linked.Call(wait, link, contract.EditorReviewShow, params, nil) })
}

func (s *Service) linkFor(ctx context.Context, rec Record, show bool) (links.Link, error) {
	if link, ok := s.ports.Linked.At(rec.ShownBy); ok && link.Can(contract.EditorCanReview) && links.Serves(link, rec.Workspace) {
		return link, nil
	}
	if link, ok := s.ports.Linked.Serving(rec.Workspace, rec.Worktree, contract.EditorCanReview); ok {
		return link, nil
	}
	return s.ports.Tools.Nvim(ctx, rec.Workspace, rec.Worktree, show)
}

func (s *Service) settled(ctx context.Context, id string, link links.Link) bool {
	open, _ := s.ports.Linked.Present(link.Instance)
	if i := slices.IndexFunc(open, func(r contract.EditorReview) bool { return r.ID == id }); i >= 0 {
		s.reported(link, open[i])
	} else if at, ok := s.records.at(id); ok && at.showing == 0 {
		logError("keep "+id, s.finish(ctx, id, happening{what: missed, by: link.Instance}))
	}
	at, _ := s.records.at(id)
	return at.state == shown
}

func (s *Service) session(ctx context.Context, workspace, id string) agentsapi.Session {
	list, err := s.sends.ports.Agents.Sessions(ctx, workspace)
	logError("read the sessions", err)
	session, _ := agentcall.Find(list, id)
	return session
}
