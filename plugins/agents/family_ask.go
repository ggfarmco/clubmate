package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/editorcall"
)

// Questions, permissions, open items, the decide sheet, a repo to connect, a landing to approve, a sign-in.
var askFamily = family{
	acts: map[string]actFunc{actRefused: (*app).refusedAct},
	chat: joined(
		each[chatFunc](func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
			return questionRoutes{a}.openAct(ctx, ev, s)
		}, openActions...),
		each[chatFunc](func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error {
			return a.reposAct(ctx, ev, s, node)
		}, reposActions...),
		each[chatFunc]((*app).elicitAct, actElicitation, actElicitPick, actElicitDecline, actElicitOpen, actElicitDoc, actElicitAskDoc, actElicitAskAgain, actElicitAnswerHere),
		map[string]chatFunc{
			actPermission: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				var v agentsapi.PermissionArgs
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				sid := s.snapshot().ID
				if v.Session != "" && v.Session != sid || ev.NodeID != sid+"/permission/"+v.Request {
					return pluginsdk.ErrGone
				}
				if found, err := a.answerPluginAsk(ctx, s, v.Request, v.Option); found {
					return err
				}
				return s.answer(ctx, v.Request, v.Option, deviceOf(ev.Device != ""))
			},
			actConnectAnswer: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, _ *session, node string) error {
				var v connectAnswerArgs
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				if node != connectHeadNode+"/"+v.Request || v.Seen == "" {
					return pluginsdk.ErrGone
				}
				return a.answerConnect(ctx, ev.WorkspaceID, v)
			},
			actLandAnswer: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, _ *session, _ string) error {
				var v landAnswerArgs
				if err := decode(ev.Value, &v); err != nil {
					return err
				}
				return a.landAct(ctx, ev.WorkspaceID, editorcall.From(ev), v)
			},
			actSignIn: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
				return a.signIn(ctx, ev.WorkspaceID, s, a.sessionState(ev.WorkspaceID, s.snapshot().ID))
			},
			actSignInCancel: func(a *app, _ context.Context, _ pluginsdk.UIEvent, s *session, _ string) error {
				a.setupChecks.work.CancelSignIn(agentOf(s.snapshot()).ID())
				return nil
			},
		},
	),
	dock: map[dockPlace]func(screen) []sdui.Node{
		dockQuestion: func(sc screen) []sdui.Node {
			docked := oneNode(dockedPermission(sc))
			if sc.HandoffAsk != nil {
				docked = append(docked, handoffBelow(*sc.HandoffAsk, len(docked) > 0))
			}
			return docked
		},
	},
}

func oneNode(n sdui.Node, ok bool) []sdui.Node {
	if !ok {
		return nil
	}
	return []sdui.Node{n}
}
