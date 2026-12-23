package main

import (
	"context"
	"errors"
	"regexp"
	"time"

	"clubmate/pkg/pluginsdk"
)

const (
	cardPagePrefix = "card:"
	viewSlotPrefix = "factory.view/page/"
	focusTimeout   = 3 * time.Second
)

var (
	errUserOnlyReveal = errors.New("only the user can reveal a page")
	errRevealTarget   = errors.New("invalid_params: give either card or page")
	errRevealPage     = errors.New("invalid_params: page is not a Factory page id")

	pageIDForm = regexp.MustCompile(`^(needs|mine|idea|link|morning(\?[A-Za-z0-9_=&.-]{1,80})?|(board|card|gate|team|agent|howto|journal|move|server):[A-Za-z0-9_.:-]{1,120}(\?[A-Za-z0-9_=&.-]{1,120})?)$`)
)

type revealArgs struct {
	Card string `json:"card"`
	Page string `json:"page"`
}

func revealCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args revealArgs) (any, error) {
	if cmd.Agent || cmd.Caller != "" {
		return nil, errUserOnlyReveal
	}
	page := args.Page
	switch {
	case (args.Card == "") == (args.Page == ""):
		return nil, errRevealTarget
	case args.Card != "":
		page = cardPagePrefix + args.Card
		if _, ok := a.store.card(cmd.WorkspaceID, args.Card); !ok {
			page = a.cardTarget(cmd.WorkspaceID, args.Card)
			if page == cardPagePrefix+args.Card && a.linkOfCard(cmd.WorkspaceID, args.Card) == nil && !a.people.wasClosed(args.Card) {
				return nil, errCardNotFound
			}
		}
	case !pageIDForm.MatchString(page) || len(page) > maxPageIDBytes:
		return nil, errRevealPage
	}
	if page == pageMorning {
		return nil, a.openAway(ctx, cmd.WorkspaceID)
	}
	if a.ui != nil && a.uiHost != nil {
		a.openAnew(cmd.WorkspaceID, page)
		a.arrive(cmd.WorkspaceID, page)
		a.renderView(ctx, cmd.WorkspaceID, page)
	}
	ctx, cancel := context.WithTimeout(ctx, focusTimeout)
	defer cancel()
	params := map[string]string{"workspaceId": cmd.WorkspaceID, "section": factorySection, "slot": viewSlotPrefix + page}
	if field := a.answerFocus(cmd.WorkspaceID, page); field != "" {
		params["node"] = field
	}
	return nil, a.host.Call(ctx, "ui.focus", params, nil)
}

func (a *app) openAway(ctx context.Context, ws string) error {
	ctx, cancel := context.WithTimeout(ctx, focusTimeout)
	defer cancel()
	return a.exec.OpenAway(ctx, ws)
}
