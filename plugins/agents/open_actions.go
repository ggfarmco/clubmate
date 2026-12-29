package main

import (
	"cmp"
	"context"
	"errors"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	focusQueue    = "queue"
	focusComposer = "composer"
	focusSession  = "session"
	composerNode  = "/composer"
)

var openActions = []string{actOpenSend, actOpenLater, actOpenBacklog, actOpenNoAll, actOpenConvert, actOpenSession, actOpenReveal, actOpenKey}

type questionRoutes struct{ a *app }

func (q questionRoutes) openAct(ctx context.Context, ev pluginsdk.UIEvent, s *session) error {
	if !ev.IsPerson() {
		return errUserAction
	}
	sid := s.snapshot().ID
	if !strings.HasPrefix(ev.NodeID, openFormNode(sid)+"/") && ev.Action != actOpenReveal {
		return pluginsdk.ErrGone
	}
	cmd := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID}
	switch ev.Action {
	case actOpenSession, actOpenReveal:
		goesTo(ctx, routeSession, sdui.Params{paramSession: sid})
		return nil
	case actOpenConvert:
		_, err := q.a.openConvertCommand(ctx, cmd, sessionArgs{Session: sid})
		return err
	case actOpenSend:
		var values map[string]any
		if err := decode(ev.Value, &values); err != nil {
			return err
		}
		args := openValues(sid, values)
		if args.picked() == 0 {
			return errOpenEmpty
		}
		_, err := q.a.answerOpen(ctx, s, ev.WorkspaceID, args, nil)
		return err
	}
	var target openTarget
	if err := decode(ev.Value, &target); err != nil {
		return err
	}
	return q.openTarget(ctx, ev, s, target)
}

type openTarget struct {
	Session string   `json:"session"`
	Items   []string `json:"items"`
	Key     string   `json:"key"`
}

func (q questionRoutes) openTarget(ctx context.Context, ev pluginsdk.UIEvent, s *session, target openTarget) error {
	sid := s.snapshot().ID
	cmd := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID}
	if ev.Action == actOpenKey {
		switch target.Key {
		case "l":
			ev.Action = actOpenLater
		case openBacklogKey:
			ev.Action = actOpenBacklog
		case "shift+delete":
			ev.Action = actOpenNoAll
		case "delete":
			if len(target.Items) != 1 {
				return pluginsdk.ErrGone
			}
			ev.Action = actOpenNoAll
		case "1", "2", "3", "4", "o":
			if len(target.Items) != 1 {
				return pluginsdk.ErrGone
			}
		default:
			return pluginsdk.ErrGone
		}
	}
	if len(target.Items) == 0 {
		return pluginsdk.ErrGone
	}
	args := openPickArgs{Session: sid, Items: target.Items}
	switch ev.Action {
	case actOpenBacklog:
		_, err := q.a.openBacklogCommand(ctx, cmd, args)
		return err
	case actOpenNoAll:
		_, err := q.a.openNoCommand(ctx, cmd, args)
		return err
	case actOpenLater:
		s.openMu.Lock()
		defer s.openMu.Unlock()
		if _, err := s.openPicked(target.Items); err != nil {
			return err
		}
		if len(target.Items) != len(s.openList()) {
			return pluginsdk.ErrGone
		}
		s.resolveOpen(openChange{Later: true})
		return nil
	case actOpenKey:
		items, err := s.openPicked(target.Items)
		if err != nil {
			return err
		}
		return q.a.askArmed(ctx, ev.WorkspaceID, s, items[0], target.Key)
	}
	return errUnknownAction
}

func (q questionRoutes) sendAll(ctx context.Context, ev pluginsdk.UIEvent) error {
	var batch struct {
		Sessions []openAnswerArgs `json:"sessions"`
	}
	if err := decode(ev.Value, &batch); err != nil {
		return err
	}
	if len(batch.Sessions) == 0 {
		return errOpenEmpty
	}
	var errs []error
	for _, args := range batch.Sessions {
		if args.Session == "" || args.picked() == 0 {
			return errOpenEmpty
		}
		s, err := q.a.lookup(ev.WorkspaceID, args.Session)
		if err == nil {
			_, err = q.a.answerOpen(ctx, s, ev.WorkspaceID, args, nil)
		}
		errs = append(errs, err)
	}
	return errors.Join(errs...)
}

func (st *sessionUI) jumpToOpen(sid, entry string, turn int) {
	st.expanded[entry] = true
	st.anchor, st.anchorTurn, st.anchorBy = openKeysID(sid), turn, anchoredByJump
	st.anchorRev++
	st.window.reveal = entryOpenItems + "/" + entry
}

func (a *app) openToggleCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	if a.bySession(cmd) {
		return nil, errUserAction
	}
	return sdui.NavTarget{Route: routeOpen}, nil
}

func (q questionRoutes) open(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
	if err := q.ready(ctx); err != nil {
		return sdui.Screen{}, err
	}
	page := openQueueScreen{Now: time.Now()}
	add := func(id string) {
		if s := q.a.session(id); s != nil {
			rec := s.snapshot()
			page.Cards = append(page.Cards, openQueueCard{Rec: rec, Data: s.openCard(), Branch: q.a.branchOf(ctx, rec)})
		}
	}
	for _, e := range q.a.openQueue(r.WorkspaceID) {
		add(e.Session)
	}
	for _, rec := range q.a.list(r.WorkspaceID) {
		if rec.MayAsk && rec.OpenCount == 0 && !rec.closed() {
			add(rec.ID)
		}
	}
	return sdui.Screen{Tree: withEvents(openQueueView(page))}, nil
}

func (a *app) takeFocusAfter(workspaceID string) (string, string) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	defer a.uiMu.Unlock()
	focus, sid := p.focusAfter, cmp.Or(p.focusFor, p.selected)
	p.focusAfter, p.focusFor = "", ""
	return focus, sid
}

func (a *app) focusNext(workspaceID, focus, sid string) {
	p := a.workspaceState(workspaceID)
	a.uiMu.Lock()
	p.focusAfter, p.focusFor = focus, sid
	a.uiMu.Unlock()
}
