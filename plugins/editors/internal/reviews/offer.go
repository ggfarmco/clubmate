package reviews

import (
	"cmp"
	"context"
	"errors"
	"path/filepath"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/gitrepo"
)

var errNoTalk = errors.New("review: only the user or an agent in a conversation can open a review")

func (s *Service) Ask(ctx context.Context, in Ask) (editorapi.ReviewResult, error) {
	in.Base = cmp.Or(in.Base, defaultBase)
	if err := checkAsk(in); err != nil {
		return editorapi.ReviewResult{}, err
	}
	who := in.Who
	offers := who.Agent || who.Caller != "" && who.Via == ""
	if offers && who.Caller == "" {
		return editorapi.ReviewResult{}, errNoTalk
	}
	from := in.Cwd
	if from == "" && who.Caller != "" {
		from = s.session(ctx, in.Workspace, who.Caller).Worktree
	}
	if from == "" {
		from, _ = s.ports.Tools.Shown(ctx, in.Workspace)
	}
	if from == "" {
		return editorapi.ReviewResult{}, errNoReviewTree
	}
	at, err := resolve(ctx, from, in.Base, in.Head)
	if err != nil {
		return editorapi.ReviewResult{}, err
	}
	out := editorapi.ReviewResult{ID: at.id(""), Worktree: at.Worktree, Base: at.BaseName, Head: at.Head}
	if offers {
		out.Offered = true
		return out, s.offer(ctx, in, at, out.ID)
	}
	return out, s.bring(ctx, out.ID, press{workspace: in.Workspace, who: who, from: in.From, place: at, opener: who.Caller})
}

func (s *Service) offer(ctx context.Context, in Ask, at place, id string) error {
	if _, err := s.target(ctx, in.Workspace, at.Worktree); err != nil {
		return err
	}
	rows, err := s.nrev.Files(ctx, query{Worktree: at.Worktree, Base: at.Base, Head: at.Head}, countTimeout)
	if err != nil {
		return err
	}
	comments, err := s.nrev.List(ctx, at.Worktree)
	if err != nil {
		return err
	}
	return s.ports.Host.RunCommand(ctx, contract.CommandAgentsOffer, in.Workspace, contract.OfferRequest{
		Session: in.Who.Caller, Tool: contract.OfferReview,
		Label:  "Open the review of " + cmp.Or(at.Head, gitrepo.BranchAt(ctx, at.Worktree), filepath.Base(at.Worktree)),
		Detail: offerDetail(totals(rows, nil), len(stillOpen(inScope(comments, ""), nil))),
		Args:   contract.OfferArgs{Root: at.Worktree, Worktree: at.Worktree, Review: id, Base: at.BaseName, Head: at.Head},
	}, nil)
}
