package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/gitrepo"
)

const (
	branchesTimeout = 5 * time.Second
	openBaseTimeout = 15 * time.Second
	invalidParams   = "invalid_params: "

	baseBadName    = "badName"
	baseNotLocal   = "noBranch"
	baseOnlyOrigin = "onlyOrigin"
	baseNoRepo     = "noRepo"

	wordsBadName    = "Git doesn't allow this as a branch name."
	wordsNoBranch   = "There is no branch %s on this Mac."
	wordsOnlyOrigin = "%s is on origin, but not on this Mac. Make a local branch from it, then try again."
	wordsNoRepo     = "This workspace has no git repository, so a card can't name a branch."
	wordsNotReady   = "The folder of %s is not ready yet. The next step of the card starts there."
)

type baseError struct {
	Kind   string
	Branch string
}

type landsInReply struct {
	Branch string `json:"branch"`
	Path   string `json:"path,omitempty"`
	Text   string `json:"text,omitempty"`
}

func (e baseError) Error() string {
	return invalidParams + e.words()
}

func (e baseError) words() string {
	switch e.Kind {
	case baseNotLocal:
		return fmt.Sprintf(wordsNoBranch, e.Branch)
	case baseOnlyOrigin:
		return fmt.Sprintf(wordsOnlyOrigin, e.Branch)
	case baseNoRepo:
		return wordsNoRepo
	}
	return wordsBadName
}

func (a *app) branches(ctx context.Context, ws, repo string) (BranchList, error) {
	ctx, cancel := context.WithTimeout(ctx, branchesTimeout)
	defer cancel()
	return a.exec.Branches(ctx, ws, repo)
}

func (a *app) checkBase(ctx context.Context, ws, repo, base string, fromOrigin bool) error {
	if base == "" {
		return nil
	}
	if !gitrepo.ValidBranchName(base) {
		return baseError{Kind: baseBadName}
	}
	list, err := a.branches(ctx, ws, repo)
	switch {
	case errors.Is(err, errNoRepo):
		return baseError{Kind: baseNoRepo, Branch: base}
	case err != nil:
		return fmt.Errorf("%s: %w", waitsForBranches, err)
	case slices.Contains(list.Local, base) || fromOrigin && slices.Contains(list.Origin, base):
		return nil
	case slices.Contains(list.Origin, base):
		return baseError{Kind: baseOnlyOrigin, Branch: base}
	}
	return baseError{Kind: baseNotLocal, Branch: base}
}

func (a *app) checkCardBase(ctx context.Context, ws, card, to string, base *string) error {
	c, ok := a.store.card(ws, card)
	if !ok {
		return errCardNotFound
	}
	want := c.Base
	if base != nil {
		want = *base
	}
	if want == c.Base && to == "" {
		return nil
	}
	if c.Epic != nil {
		return errCheckBase
	}
	b, ok := a.store.board(ws, cmp.Or(to, c.Board))
	if !ok {
		return errBoardNotFound
	}
	if c.Branch != "" && want != c.Base {
		return errBaseFixed(c, b)
	}
	return a.checkBase(ctx, ws, b.Repo, want, endsOf(b, c) == endsPR)
}

func (a *app) openBase(ctx context.Context, ws string, c Card, b Board) (Place, error) {
	base := startBase(c, b)
	place, err := a.exec.OpenBase(ctx, ws, b.Repo, base)
	if errors.Is(err, errBaseGone) && endsOf(b, c) == endsPR {
		return Place{Branch: base}, nil
	}
	return place, err
}

func (a *app) openLandsIn(ctx context.Context, ws string, c Card, b Board) landsInReply {
	out := landsInReply{Branch: landsIn(c, b)}
	base := startBase(c, b)
	if base == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, openBaseTimeout)
	defer cancel()
	place, err := a.openBase(ctx, ws, c, b)
	if err != nil {
		fmt.Fprintf(os.Stderr, "factory: open %s for card #%d: %v\n", base, c.Number, err)
		out.Text = fmt.Sprintf(wordsNotReady, base)
		return out
	}
	out.Path = place.Path
	return out
}

func baseProblem(base string, err error) string {
	bad, ok := errors.AsType[baseError](err)
	switch {
	case !ok:
		return waitsForBranches
	case bad.Kind == baseNoRepo:
		return "this workspace has no git repository"
	case bad.Kind == baseBadName:
		return fmt.Sprintf("git doesn't allow the board's branch name %q", base)
	}
	return fmt.Sprintf("The board's branch %s is not on this Mac", base)
}

func trimmed(s *string) *string {
	if s == nil {
		return nil
	}
	out := strings.TrimSpace(*s)
	return &out
}
