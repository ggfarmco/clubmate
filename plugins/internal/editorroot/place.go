package editorroot

import (
	"context"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func OpenLocal(ctx context.Context, h *pluginsdk.Host, workspaceID, route string, params sdui.Params) error {
	if by, ok := pluginsdk.SubjectFrom(ctx); ok && by.Kind == contract.KindApp && !by.Local {
		return nil
	}
	return h.ShowPlace(ctx, workspaceID, route, params)
}
