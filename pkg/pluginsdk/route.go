package pluginsdk

import (
	"context"
	"errors"
	"fmt"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

var (
	ErrGone     = WithReason(contract.ReasonGone, errors.New("it is no longer there"))
	ErrNotBuilt = errors.New("not built")
	ErrNoApp    = errors.New("no open Clubmate app can show this page")
)

func (h *Host) Route(id string, fn ScreenFunc) {
	s := h.screens
	s.mu.Lock()
	if s.routes == nil {
		s.routes = map[string]bool{}
	}
	s.routes[id] = true
	if s.funcs == nil {
		s.funcs = map[string]ScreenFunc{}
	}
	s.funcs[id] = fn
	s.mu.Unlock()
}

func (h *Host) OpenPlace(ctx context.Context, p contract.ClientOpenParams) (contract.ClientOpenResult, error) {
	var out contract.ClientOpenResult
	asker, err := askerOf(ctx)
	if err != nil {
		return out, fmt.Errorf("open %s: %w", p.Route, err)
	}
	err = h.Call(ctx, contract.MethodClientOpen, openPlaceParams{ClientOpenParams: p, onBehalfOf: asker}, &out)
	return out, err
}

// ShowPlace is OpenPlace for a caller that has nothing else to do when no app took the place.
func (h *Host) ShowPlace(ctx context.Context, workspace, route string, params sdui.Params) error {
	got, err := h.OpenPlace(ctx, contract.ClientOpenParams{Place: contract.Place{Workspace: workspace, Route: route, Params: params}})
	if err == nil && !got.Delivered && !got.Offered {
		return ErrNoApp
	}
	return err
}

func (h *Host) ClientScreens(ctx context.Context, device string) ([]contract.ClientScreen, error) {
	var out []contract.ClientScreen
	err := h.Call(ctx, contract.MethodWhere, contract.WhereParams{Device: device}, &out)
	return out, err
}

func (h *Host) Computer(ctx context.Context, name string) (contract.Computer, error) {
	var out contract.Computer
	err := h.Call(ctx, contract.MethodComputer, contract.ComputerParams{Name: name}, &out)
	return out, err
}

type openPlaceParams struct {
	contract.ClientOpenParams
	onBehalfOf
}

func passedBy(ctx context.Context) *Subject {
	by, ok := SubjectFrom(ctx)
	if !ok {
		return nil
	}
	return &by
}
