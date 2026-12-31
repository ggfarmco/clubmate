package main

import (
	"context"
	"encoding/json"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

// Graphs, land gates, times, the away report, the settings.
var pagesFamily = family{
	page: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) (reply any, mine bool, err error) {
		page := ev.Action != actBack && !startAction(ev.Action)
		kind, id, view := parseViewSlot(ev.Slot)
		selected, shown := a.shownPage(ev.WorkspaceID)
		switch {
		case page && view && kind == contract.ActivityPage && id != openPage:
			reply, err = a.pageEvent(ctx, ev, id)
		case page && ev.Slot == mainSlot && shown:
			reply, err = a.pageEvent(ctx, ev, selected)
		default:
			return nil, false, nil
		}
		return reply, true, err
	},
	acts: joined(
		each[actFunc]((*app).queueAct, actQueuePlace, actQueueUp, actQueueDown, actQueueSkip, actQueueOpen, actQueueRemove),
		map[string]actFunc{
			actOpenGraphs: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				sid, _, _ := strings.Cut(ev.NodeID, "/")
				s, err := a.lookup(ev.WorkspaceID, sid)
				if err != nil {
					return err
				}
				if run := s.snapshot().Run; run != nil {
					return a.showRun(ctx, ev.WorkspaceID, run.ID)
				}
				return nil
			},
			actRemoveRun: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				id, err := treeItemID(ev)
				if err != nil {
					return err
				}
				args, err := json.Marshal(map[string]string{"id": runOf(id)})
				if err != nil {
					return err
				}
				_, err = a.graphs.Command(ctx, pluginsdk.CommandRun{ID: graphCommandPrefix + "delete", WorkspaceID: ev.WorkspaceID, Args: args})
				return err
			},
			actGateDelete: func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error {
				id, err := treeItemID(ev)
				if err != nil {
					return err
				}
				return a.deleteGate(ctx, ev.WorkspaceID, strings.TrimPrefix(id, gatePrefix))
			},
		},
	),
	chat: map[string]chatFunc{
		actTimes: func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, _ string) error {
			return a.host.ShowPlace(ctx, ev.WorkspaceID, routeTimesPage, sdui.Params{"session": s.snapshot().ID})
		},
	},
}
