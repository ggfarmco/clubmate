package pluginsdk

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"slices"

	"clubmate/pkg/contract"
)

func PublishActivities(ctx context.Context, h *Host, workspace, plugin string, list []contract.Activity) error {
	seen := make(map[string]bool, len(list))
	out := make([]contract.Activity, 0, min(len(list), contract.MaxActivities))
	for _, a := range list {
		if a.ID == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		out = append(out, a)
		if len(out) == contract.MaxActivities {
			break
		}
	}
	raw, err := json.Marshal(contract.Activities{Workspace: workspace, Plugin: plugin, List: out})
	if err != nil {
		return err
	}
	key := workspace + "\x00" + plugin
	h.activitiesMu.Lock()
	defer h.activitiesMu.Unlock()
	if bytes.Equal(h.activitiesSent[key], raw) {
		return nil
	}
	if _, err := h.Publish(ctx, contract.TopicActivities, json.RawMessage(raw)); err != nil {
		return err
	}
	if h.activitiesSent == nil {
		h.activitiesSent = map[string][]byte{}
	}
	h.activitiesSent[key] = raw
	return nil
}

const (
	SuggestLimit       = 8
	ReasonSameWorktree = "same worktree"
	ReasonNeedsYou     = "needs you"
	ReasonRunning      = "running"
	ReasonNotStarted   = "not started"
)

type SuggestArgs struct {
	Workspace  string   `json:"workspace"`
	Root       string   `json:"root"`
	Activities []string `json:"activities"`
	Limit      int      `json:"limit"`
}

type SuggestReply struct {
	IDs     []string          `json:"ids"`
	Reasons map[string]string `json:"reasons,omitempty"`
}

func Suggest(list []contract.Activity, args SuggestArgs, pick func(contract.Activity) (reason string, rank int, ok bool)) SuggestReply {
	type picked struct {
		id, reason string
		rank       int
	}
	var all []picked
	for _, a := range list {
		if slices.Contains(args.Activities, a.ID) {
			continue
		}
		if reason, rank, ok := pick(a); ok {
			all = append(all, picked{a.ID, reason, rank})
		}
	}
	slices.SortStableFunc(all, func(x, y picked) int { return cmp.Compare(x.rank, y.rank) })
	limit := args.Limit
	if limit <= 0 || limit > SuggestLimit {
		limit = SuggestLimit
	}
	out := SuggestReply{IDs: []string{}, Reasons: map[string]string{}}
	for _, p := range all[:min(len(all), limit)] {
		out.IDs = append(out.IDs, p.id)
		out.Reasons[p.id] = p.reason
	}
	return out
}
