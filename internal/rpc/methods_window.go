package rpc

import (
	"context"
	"errors"

	"clubmate/internal/sdui"
)

type uiWindowParams struct {
	Subscription string `json:"subscription"`
	sdui.WindowRequest
}

type uiWindowResult struct {
	More bool `json:"more,omitempty"`
}

func (s *Server) windowMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.window": method(s.uiWindow),
	}
}

func (s *Server) uiWindow(ctx context.Context, p uiWindowParams) (uiWindowResult, error) {
	value, _ := subscriptionsFrom(ctx).value(kindScreen, p.Subscription)
	sub, ok := value.(*sdui.ScreenSub)
	if !ok {
		return uiWindowResult{}, errUnknownSubscription
	}
	more, err := sub.Window(p.WindowRequest)
	if errors.Is(err, sdui.ErrWindow) {
		return uiWindowResult{}, invalidParams(err.Error())
	}
	return uiWindowResult{More: more}, err
}
