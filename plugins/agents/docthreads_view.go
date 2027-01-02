package main

import (
	"context"
	"encoding/json"
	"maps"
	"slices"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func (r threadRoutes) screen(ctx context.Context, req pluginsdk.ScreenRequest) (sdui.Screen, error) {
	path := req.Params[paramPath]
	if path == "" {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	if err := r.ready(ctx); err != nil {
		return sdui.Screen{}, err
	}
	author, threads, err := r.threads.Screen(ctx, req.WorkspaceID, pluginsdk.AuthorOf(ctx), path)
	if err != nil {
		return sdui.Screen{}, err
	}
	data, err := json.Marshal(author)
	if err != nil {
		return sdui.Screen{}, err
	}
	nodes := []sdui.Node{sdui.ReviewNode(threadAuthor, string(data), "", sortedNames(r.acts())...)}
	for _, t := range threads {
		if data, err = json.Marshal(t); err != nil {
			return sdui.Screen{}, err
		}
		nodes = append(nodes, sdui.ReviewNode(threadPrefix+t.ID, string(data), t.Live))
	}
	return sdui.Screen{Tree: sdui.VStack(nodes...)}, nil
}

func sortedNames(acts map[string]threadFunc) []string { return slices.Sorted(maps.Keys(acts)) }
