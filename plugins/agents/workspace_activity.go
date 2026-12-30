package main

import (
	"context"
	"time"

	"clubmate/pkg/pluginsdk"
)

type workspaceActivity struct {
	NeedsYou     int          `json:"needsYou,omitempty"`
	Running      int          `json:"running,omitempty"`
	Failed       int          `json:"failed,omitempty"`
	LastActiveAt time.Time    `json:"lastActiveAt,omitzero"`
	Away         *awayEntry   `json:"away,omitempty"`
	Waiting      []waitingRow `json:"waiting,omitempty"`
}

func (w workspaceActivity) empty() bool {
	return w.NeedsYou == 0 && w.Running == 0 && w.Failed == 0 && w.LastActiveAt.IsZero() && w.Away == nil
}

func (a *app) activityCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	return a.workspaceActivities(composerOwner(cmd.By, cmd.IsOwner()), func(rec record) string { return a.branchOf(ctx, rec) }), nil
}

// workspaceActivities counts for one reader: a handoff that the owner must allow waits for nobody else.
func (a *app) workspaceActivities(owner bool, branch func(record) string) map[string]workspaceActivity {
	byWS := a.listByWorkspace()
	for _, id := range append(a.runNeeds.workspaces(), a.cardNeeds.workspaces()...) {
		if _, ok := byWS[id]; !ok {
			byWS[id] = nil
		}
	}
	names, home := a.news.Spaces()
	entries := phoneAwayEntries(a.news, a.presentSpaces(names), home)
	for id := range entries {
		if _, ok := byWS[id]; !ok {
			byWS[id] = nil
		}
	}
	live := func(rec record) liveWaits {
		if s := a.session(rec.ID); s != nil {
			return s.liveWaits(rec)
		}
		return liveWaits{}
	}
	out := map[string]workspaceActivity{}
	for id, recs := range byWS {
		infos := a.activityInfos(id, copiesFor(owner, recs))
		act := activityOf(infos)
		act.Away = entries[id]
		if !act.empty() {
			act.Waiting = waitingRows(infos, live, branch)
			out[id] = act
		}
	}
	return out
}

func (a *app) activityInfos(workspaceID string, recs []*record) []sessionInfo {
	nest := nestsOf(recs)
	out := make([]sessionInfo, 0, len(recs))
	for _, rec := range recs {
		out = append(out, baseInfo(rec, nest))
	}
	out = append(out, a.needRows(workspaceID, recs)...)
	underCards(out)
	setGroups(out)
	return out
}

func activityOf(infos []sessionInfo) workspaceActivity {
	index := make(map[string]bool, len(infos))
	for _, info := range infos {
		index[info.ID] = true
	}
	var out workspaceActivity
	for _, info := range infos {
		if info.Service {
			continue
		}
		if info.waits() && !info.underCard {
			out.NeedsYou++
		}
		if info.Group == groupRunning && !index[groupParent(info)] {
			out.Running++
		}
		if info.Kind != "" {
			continue
		}
		if info.Status == statusError && !info.limitPaused() && !info.Hidden {
			out.Failed++
		}
		if info.UpdatedAt.After(out.LastActiveAt) {
			out.LastActiveAt = info.UpdatedAt.UTC()
		}
	}
	return out
}

func (i sessionInfo) waits() bool {
	return i.NeedsYou && !i.Service
}
