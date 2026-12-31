package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

const attachTimeout = 10 * time.Second

var errNoBoard = errors.New("no board answers in this workspace, so cards cannot be attached; nothing was written")

type cardOut struct {
	ID     string `json:"id"`
	Number int    `json:"number"`
	Title  string `json:"title"`
	State  string `json:"state,omitempty"`
	Note   string `json:"note,omitempty"`
}

func (w *wiki) cardsEvent(ctx context.Context, ev pluginsdk.Event) {
	w.cards.Event(ctx, ev, func(ws string, _, _ *factoryapi.Refs) { w.redraw(ctx, ws, pageRoutes...) })
}

func (w *wiki) cardsFor(ctx context.Context, workspaceID string) *factoryapi.Refs {
	return w.cards.Draw(ctx, workspaceID, func(ctx context.Context) { w.redraw(ctx, workspaceID, pageRoutes...) })
}

func (w *wiki) missing(ctx context.Context, workspaceID, id string) {
	_, page, _ := splitID(id)
	w.changed(ctx, workspaceID, page)
}

func cardsOut(cards []factoryapi.CardRef) (out []cardOut, total int) {
	for _, c := range cards[:min(len(cards), defaultLimit)] {
		out = append(out, cardOut{ID: c.ID, Number: c.Number, Title: c.Title, State: c.State, Note: c.Note})
	}
	return out, len(cards)
}

func (w *wiki) wantedCards(ctx context.Context, workspaceID, page string, asked []string) ([]string, error) {
	if len(asked) == 0 {
		return nil, nil
	}
	refs, err := w.cards.Refresh(ctx, workspaceID)
	if err != nil || refs == nil {
		return nil, errors.Join(errNoBoard, err)
	}
	on := refs.OnPage(page)
	var ids []string
	for _, ref := range asked {
		c, ok := refs.Find(strings.TrimSpace(ref))
		if !ok {
			return nil, fmt.Errorf("no card %q in this workspace; nothing was written", ref)
		}
		if !slices.Contains(ids, c.ID) && !slices.ContainsFunc(on, func(o factoryapi.CardRef) bool { return o.ID == c.ID }) {
			ids = append(ids, c.ID)
		}
	}
	if len(on)+len(ids) > factoryapi.MaxWikiCards {
		return nil, fmt.Errorf("the page has %d of %d cards; nothing was written", len(on), factoryapi.MaxWikiCards)
	}
	return ids, nil
}

func (w *wiki) attach(ctx context.Context, cmd pluginsdk.CommandRun, place factoryapi.PinPlace, cards []string, auto bool) (note string, failed bool) {
	if len(cards) == 0 {
		return "", false
	}
	ctx, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	var out factoryapi.Attached
	err := w.h.RunCommandFor(ctx, cmd.Caller, cmdid.FactoryAttach, cmd.WorkspaceID, factoryapi.Attach{Cards: cards, PinPlace: place, Auto: auto}, &out)
	switch {
	case auto && factoryapi.Off(err):
		return "", false
	case err != nil:
		return "The page is written, but its cards are not attached: " + err.Error(), true
	case auto || len(out.Skipped) == 0:
		return "", false
	}
	why := make([]string, 0, len(out.Skipped))
	for _, s := range out.Skipped {
		why = append(why, s.Card+": "+s.Why)
	}
	return "Not attached: " + strings.Join(why, "; "), false
}
