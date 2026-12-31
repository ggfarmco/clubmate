package main

import (
	"context"
	"fmt"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type (
	replyFunc func(a *app, ctx context.Context, ev pluginsdk.UIEvent) (reply any, mine bool, err error)
	actFunc   func(a *app, ctx context.Context, ev pluginsdk.UIEvent) error
	chatFunc  func(a *app, ctx context.Context, ev pluginsdk.UIEvent, s *session, node string) error
)

// family is one area of the plugin: the actions it takes and the panes it draws. Its entry is in its own family_*.go, so the
// part that moves an area to routes takes it out of there.
type family struct {
	// page takes a whole pane before anything asks who the caller is.
	page replyFunc
	// reply takes an action whose answer goes back to the client that pressed.
	reply replyFunc
	// slot takes every action of a pane.
	slot  func(ev pluginsdk.UIEvent) actFunc
	acts  map[string]actFunc
	chat  map[string]chatFunc
	verbs map[string]chatFunc
	dock  map[dockPlace]func(sc screen) []sdui.Node
}

// dockPlace is the order of what stands between the transcript and the composer.
type dockPlace int

const (
	dockDiscuss dockPlace = iota
	dockQuestion
	dockAskDoc
	dockQueue
	dockSendBack
	dockPlaces
)

// families is filled by init: an entry reaches the handlers that read the table, and Go refuses such a circle in a value.
var families []*family

func init() {
	families = []*family{&askFamily, &chatFamily, &docsFamily, &listFamily, &pagesFamily}
}

func each[F any](fn F, names ...string) map[string]F {
	out := make(map[string]F, len(names))
	for _, name := range names {
		out[name] = fn
	}
	return out
}

func joined[F any](sets ...map[string]F) map[string]F {
	out := map[string]F{}
	for _, set := range sets {
		for name, fn := range set {
			out[name] = fn
		}
	}
	return out
}

func actFuncOf(ev pluginsdk.UIEvent) actFunc {
	for _, f := range families {
		if f.slot == nil {
			continue
		}
		if fn := f.slot(ev); fn != nil {
			return fn
		}
	}
	for _, f := range families {
		if fn := f.acts[ev.Action]; fn != nil {
			return fn
		}
	}
	return nil
}

func verbOf(action string) string {
	verb, _, _ := strings.Cut(action, ".")
	return verb
}

func chatFuncOf(action string) chatFunc {
	verb := verbOf(action)
	for _, f := range families {
		if fn := f.chat[action]; fn != nil {
			return fn
		}
		if fn := f.verbs[verb]; fn != nil {
			return fn
		}
	}
	return nil
}

func dockNodes(sc screen) []sdui.Node {
	var out []sdui.Node
	for place := range dockPlaces {
		for _, f := range families {
			if draw := f.dock[place]; draw != nil {
				out = append(out, draw(sc)...)
			}
		}
	}
	return out
}

func toolOf(ev pluginsdk.UIEvent, node string) (string, error) {
	tool, ok := strings.CutPrefix(node, "tool/")
	if !ok {
		return "", fmt.Errorf("%w: %s on %q", errUnknownAction, ev.Action, ev.NodeID)
	}
	return tool, nil
}
