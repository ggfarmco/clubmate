package pluginsdk

import (
	"bytes"
	"context"
	"encoding/json"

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
