package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
	"clubmate/plugins/internal/wikiroot"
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
	w.cards.Event(ctx, ev, func(ws string, _, _ *factoryapi.Refs) {
		if w.painter.Present(ws) {
			logError("render "+ws, w.renderNow(ctx, ws))
		}
	})
}

func (w *wiki) cardsFor(workspaceID string) *factoryapi.Refs {
	return w.cards.Draw(workspaceID, func() {
		logError("render "+workspaceID, w.renderNow(context.Background(), workspaceID))
	})
}

func pageFile(projects []wikiroot.Project, id string) (string, bool) {
	name, page, ok := splitID(id)
	if !ok {
		return "", false
	}
	page, err := cleanPage(page)
	at := slices.IndexFunc(projects, func(p wikiroot.Project) bool { return p.Name == name })
	if err != nil || at < 0 {
		return "", false
	}
	return filepath.Join(projects[at].Dir, filepath.FromSlash(page)), true
}

func (w *wiki) reveal(ctx context.Context, workspaceID, id string) error {
	ws, err := w.h.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	file, ok := pageFile(w.projects(ctx, ws), id)
	if !ok {
		return errNotFound
	}
	if _, err := os.Stat(file); err != nil {
		w.missing(ctx, workspaceID, id)
		return errNotFound
	}
	if pluginsdk.ViewerFrom(ctx) != "" {
		return nil
	}
	u := w.workspace(workspaceID)
	w.mu.Lock()
	u.showPage(id)
	u.opening = true
	w.mu.Unlock()
	return w.focusPage(ctx, workspaceID, id)
}

func (w *wiki) focusPage(ctx context.Context, workspaceID, id string) error {
	if err := w.renderNow(ctx, workspaceID); err != nil {
		return err
	}
	return w.h.Focus(ctx, workspaceID, sectionID, w.painter.Slot(id))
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
