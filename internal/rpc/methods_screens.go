package rpc

import (
	"context"
	"fmt"
	"slices"
	"time"

	"clubmate/internal/sdui"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
	pubsdui "clubmate/pkg/sdui"
)

const (
	notifyUIFrame = "ui.frame"

	maxConnScreens   = 32
	maxPluginScreens = 1024
	maxMinIntervalMS = 60_000
	maxOpenWindows   = 64

	lifecycleTimeout = 5 * time.Second
)

var (
	screenIdioms = []string{"phone", "pad", "desktop"}
	screenWidths = []string{"compact", "regular"}
	screenInputs = []string{"touch", "pointer"}
)

type screenTarget struct {
	WorkspaceID string         `json:"workspaceId"`
	Route       string         `json:"route"`
	Params      pubsdui.Params `json:"params,omitempty"`
}

func (s *Server) screenMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.screens": catalogMethod(s, s.uiScreens),
		"ui.open":    method(s.openLive),
		"ui.close":   method(s.uiClose),

		pubsdui.MethodViewFrame: method(s.screenFrame),
	}
}

func (s *Server) uiScreens(ctx context.Context, workspaceID string) ([]sdui.ScreenRoute, error) {
	u, err := s.uiState()
	if err != nil {
		return nil, err
	}
	return lists.NonNil(slices.DeleteFunc(u.routes.List(), func(r sdui.ScreenRoute) bool {
		return !s.pluginEnabled(r.Plugin) || !s.inCatalog(ctx, workspaceID, r.Scope, r.Right, r.On)
	})), nil
}

func checkEnv(env pubsdui.Env) error {
	if !slices.Contains(screenIdioms, env.Idiom) || !slices.Contains(screenWidths, env.Width) || !slices.Contains(screenInputs, env.Input) {
		return invalidParams(fmt.Sprintf("env needs idiom %v, width %v and input %v", screenIdioms, screenWidths, screenInputs))
	}
	return nil
}

func (s *Server) uiClose(ctx context.Context, p contract.Subscription) (empty, error) {
	return empty{}, subscriptionsFrom(ctx).cancel(kindScreen, p.Subscription)
}

func (s *Server) requireScreen(ctx context.Context, u *uiState, t screenTarget) (sdui.ScreenRoute, error) {
	def, ok := u.routes.Def(t.Route)
	if !ok {
		return def, invalidParams(fmt.Sprintf("unknown screen: %q", t.Route))
	}
	if err := def.CheckParams(t.Params); err != nil {
		return def, invalidParams(err.Error())
	}
	if def.Scope != sdui.ScopeApp {
		return def, s.requireWorkspace(ctx, t.WorkspaceID)
	}
	if t.WorkspaceID != "" {
		return def, invalidParams(fmt.Sprintf("screen %q is app-scope and takes an empty workspaceId", t.Route))
	}
	return def, nil
}

func screenLimit(ctx context.Context) int {
	if CallerFrom(ctx).IsPlugin() {
		return maxPluginScreens
	}
	return maxConnScreens
}

func tooManyScreens(limit int) error {
	return invalidParams(fmt.Sprintf("a connection keeps at most %d open screens", limit))
}
