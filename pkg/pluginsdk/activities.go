package pluginsdk

import (
	"bytes"
	"context"
	"encoding/json"

	"clubmate/pkg/contract"
)

// maxActivitiesSize is below the 64 KiB that the bus takes for one event.
const maxActivitiesSize = 60 << 10

// PublishActivities sends the start of the list that fits in one event, so the caller puts first what must not be lost.
func PublishActivities(ctx context.Context, h *Host, workspace, plugin string, list []contract.Activity) error {
	raw, err := activitiesEvent(workspace, plugin, list)
	if err != nil {
		return err
	}
	key := workspace + "\x00" + plugin
	h.activitiesMu.Lock()
	defer h.activitiesMu.Unlock()
	if bytes.Equal(h.activitiesSent[key], raw) {
		return nil
	}
	if _, err := h.Publish(ctx, contract.TopicActivities, raw); err != nil {
		return err
	}
	if h.activitiesSent == nil {
		h.activitiesSent = map[string][]byte{}
	}
	h.activitiesSent[key] = raw
	return nil
}

func activitiesEvent(workspace, plugin string, list []contract.Activity) (json.RawMessage, error) {
	out := contract.Activities{Workspace: workspace, Plugin: plugin, List: make([]contract.Activity, 0, min(len(list), contract.MaxActivities))}
	empty, err := json.Marshal(out)
	if err != nil {
		return nil, err
	}
	size := len(empty)
	seen := make(map[string]bool, len(list))
	for _, a := range list {
		if a.ID == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		entry, err := json.Marshal(a)
		if err != nil {
			return nil, err
		}
		size += len(entry) + len(",")
		if size > maxActivitiesSize || len(out.List) == contract.MaxActivities {
			break
		}
		out.List = append(out.List, a)
	}
	return json.Marshal(out)
}
