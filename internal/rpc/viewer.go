package rpc

import (
	"context"
	"fmt"

	"clubmate/pkg/contract"
)

const (
	viewerPlugin   = "remote"
	maxViewerBytes = 128
)

type viewerKey struct{}

func viewerOf(ctx context.Context, asked, caller string, agent bool) string {
	if device := farDevice(ctx); device != "" {
		return device
	}
	if !CallerFrom(ctx).IsPlugin() || agent || caller != "" || isAgentCall(ctx) || originFrom(ctx).caller != "" {
		return ""
	}
	return asked
}

func viaOf(ctx context.Context) string {
	if farDevice(ctx) != "" {
		return viewerPlugin
	}
	return CallerFrom(ctx).PluginID
}

func withViewer(ctx context.Context, viewer string) context.Context {
	return context.WithValue(ctx, viewerKey{}, viewer)
}

func viewerFrom(ctx context.Context) string {
	viewer, _ := ctx.Value(viewerKey{}).(string)
	return viewer
}

func checkViewer(viewer string) error {
	if len(viewer) > maxViewerBytes {
		return invalidParams(fmt.Sprintf("viewer is at most %d bytes", maxViewerBytes))
	}
	return nil
}

func (s *Server) viewerMethods() map[string]handlerFunc {
	return map[string]handlerFunc{
		"ui.viewer.forget": method(s.uiViewerForget),
		"ui.viewer.pair":   method(s.uiViewerPair),
	}
}

func (s *Server) uiViewerForget(ctx context.Context, p contract.ViewerPairParams) (empty, error) {
	u, err := s.viewerState(ctx, p.Viewer)
	if err != nil {
		return empty{}, err
	}
	return empty{}, u.legacy.ForgetViewer(ctx, p.Viewer, p.Pairing)
}

func (s *Server) uiViewerPair(ctx context.Context, p contract.ViewerPairParams) (empty, error) {
	u, err := s.viewerState(ctx, p.Viewer)
	if err != nil {
		return empty{}, err
	}
	u.legacy.PairViewer(p.Viewer, p.Pairing)
	return empty{}, nil
}

func (s *Server) viewerState(ctx context.Context, viewer string) (*uiState, error) {
	if CallerFrom(ctx).PluginID != viewerPlugin {
		return nil, invalidParams("only the remote plugin names viewers")
	}
	if err := checkViewer(viewer); err != nil {
		return nil, err
	}
	if viewer == "" {
		return nil, invalidParams("viewer is required")
	}
	return s.uiState()
}
