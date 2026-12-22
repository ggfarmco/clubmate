package rpc

import (
	"cmp"
	"context"
	"encoding/json"
	"slices"
	"sync"

	"clubmate/internal/bus"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
)

const activitiesReadPage = 1000

type activityKey struct {
	workspace, plugin string
}

type activityList struct {
	seq  int64
	list []contract.Activity
}

type activityBoard struct {
	seedMu sync.Mutex
	seeded bool
	mu     sync.Mutex
	lists  map[activityKey]activityList
}

type activitiesListParams struct {
	Workspace string `json:"workspace"`
}

func (s *Server) activitiesMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"activities.list": method(func(ctx context.Context, p activitiesListParams) ([]contract.Activities, error) {
			if err := s.requireWorkspace(ctx, p.Workspace); err != nil {
				return nil, err
			}
			if err := s.seedActivities(ctx); err != nil {
				return nil, err
			}
			return s.activities.of(p.Workspace), nil
		}),
	}
}

func (s *Server) seedActivities(ctx context.Context) error {
	b := &s.activities
	b.seedMu.Lock()
	defer b.seedMu.Unlock()
	if b.seeded || s.bus == nil {
		return nil
	}
	var after int64
	for {
		page, err := s.bus.Read(ctx, contract.TopicActivities, after, activitiesReadPage)
		if err != nil {
			return err
		}
		for _, e := range page {
			b.record(e)
		}
		if len(page) < activitiesReadPage {
			break
		}
		after = page[len(page)-1].Seq
	}
	b.seeded = true
	return nil
}

func (b *activityBoard) record(e bus.Event) {
	if e.Topic != contract.TopicActivities {
		return
	}
	var a contract.Activities
	if json.Unmarshal(e.Payload, &a) != nil || a.Workspace == "" || a.Plugin == "" || e.Source != "plugin:"+a.Plugin {
		return
	}
	key := activityKey{a.Workspace, a.Plugin}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.lists == nil {
		b.lists = map[activityKey]activityList{}
	}
	if b.lists[key].seq >= e.Seq {
		return
	}
	b.lists[key] = activityList{seq: e.Seq, list: a.List}
}

func (b *activityBoard) of(workspace string) []contract.Activities {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := []contract.Activities{}
	for key, l := range b.lists {
		if key.workspace == workspace {
			out = append(out, contract.Activities{Workspace: workspace, Plugin: key.plugin, List: lists.NonNil(l.list)})
		}
	}
	slices.SortFunc(out, func(a, b contract.Activities) int { return cmp.Compare(a.Plugin, b.Plugin) })
	return out
}
