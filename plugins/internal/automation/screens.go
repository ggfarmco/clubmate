package automation

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
)

type ObjectAction = func(ctx context.Context, ev pluginsdk.UIEvent, id string) (sdui.Result, error)

// Screens are the routes of a plugin that keeps its objects in a Registry: nothing is drawn or done before the objects are read, and an action names its object.
type Screens struct {
	Host  *pluginsdk.Host
	Ready <-chan struct{}
	Flush func(ctx context.Context)
}

func (s Screens) Route(route string, draw pluginsdk.ScreenFunc) {
	s.Host.Route(route, func(ctx context.Context, r pluginsdk.ScreenRequest) (sdui.Screen, error) {
		if err := WaitReady(ctx, s.Ready); err != nil {
			return sdui.Screen{}, err
		}
		return draw(ctx, r)
	})
}

func (s Screens) On(route, action string, act ObjectAction) {
	s.Host.On(route, action, func(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
		if err := WaitReady(ctx, s.Ready); err != nil {
			return sdui.Result{}, err
		}
		id, err := EventID(ev)
		if err != nil {
			return sdui.Result{}, err
		}
		defer s.Flush(ctx)
		return act(ctx, ev, id)
	})
}

func AskAction(ask AskFunc) ObjectAction {
	return func(ctx context.Context, ev pluginsdk.UIEvent, _ string) (sdui.Result, error) {
		return sdui.Result{}, AskFromRow(ctx, ev, ask)
	}
}

func RevealSession(ctx context.Context, h *pluginsdk.Host, workspace, session string) (sdui.Result, error) {
	if err := agentcall.Reveal(ctx, h, workspace, session); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Value: agentcall.Open(session, 0)}, nil
}
