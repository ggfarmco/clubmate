package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// Ask documents, asides, discussions, the chats beside a wiki page, a card and Neovim.
var docsFamily = family{
	slot: func(ev pluginsdk.UIEvent) actFunc {
		switch {
		case ev.NodeID == chatHideNode:
			return func(*app, context.Context, pluginsdk.UIEvent) error { return nil }
		case isChatAction(ev):
			return (*app).chatAct
		}
		return nil
	},
	acts: map[string]actFunc{
		actAsk:     (*app).askAct,
		actAskOpen: (*app).askOpenAct,
		actAskOp:   (*app).askOpAct,
	},
	chat: joined(
		each[chatFunc](func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
			return a.asideAct(ctx, ev, s)
		}, actAsideFull, actAsideBeside, actAsideParent, actAsideNext, actAsideKeep, actAsideClose, actAsideHide),
		each[chatFunc](func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
			return a.sendBackAct(ctx, ev, s)
		}, actSendBackOpen, actSendBackDraft, actSendBackFrom, actSendBackSend, actSendBackCancel, actSendBackKey),
		map[string]chatFunc{
			actAsideQuote: (*app).askQuote,
			actAsideAsk: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
				value, err := itemID(ev)
				if err != nil {
					return err
				}
				return a.askAside(ctx, s, node, value)
			},
			actAsidePick: func(a *app, _ context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				value, err := itemID(ev)
				if err != nil {
					return err
				}
				return a.asidePick(ev.WorkspaceID, s.snapshot().ID, value, ev.By.Device)
			},
			actAskReopen: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.askReopenAct(ctx, ev.WorkspaceID, s)
			},
			actAskSend: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				request := s.askSendRequest(0)
				if request == "" {
					return errAskNoDoc
				}
				return a.askComposerSend(ctx, ev.WorkspaceID, s, request)
			},
			actOpenLaterDoc: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				value, err := itemID(ev)
				if err != nil {
					return err
				}
				return a.openLaterDoc(ctx, s, value)
			},
		},
	),
	verbs: each[chatFunc](func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
		return a.discussAct(ctx, ev, s, a.sessionState(ev.WorkspaceID, s.snapshot().ID))
	}, discussActions...),
	dock: map[dockPlace]func(screen) []sdui.Node{
		dockDiscuss: func(sc screen) []sdui.Node {
			_, docked := dockedPermission(sc)
			n, ok := discussCard(sc, docked || sc.View.AskDock != nil || sc.View.AskBar != nil)
			if sc.Live != nil {
				n = discussionEvents(n)
			}
			return oneNode(n, ok)
		},
		dockAskDoc: func(sc screen) []sdui.Node {
			sid := sc.View.Session.ID
			if d := sc.View.AskDock; d != nil {
				return []sdui.Node{askDockNode(sid, *d, sc.Now)}
			}
			if b := sc.View.AskBar; b != nil {
				_, docked := dockedPermission(sc)
				bar := askBarNode(sid, *b, !docked)
				if sc.Live != nil {
					bar = onEvent(bar, sdui.OnSubmit, sdui.Event(actAskSend))
				}
				return []sdui.Node{bar}
			}
			return nil
		},
		dockSendBack: func(sc screen) []sdui.Node {
			if sc.SendBack == nil {
				return nil
			}
			return []sdui.Node{sendBackPanel(sc.View.Session.ID, *sc.SendBack, sc.Live != nil)}
		},
	},
}
