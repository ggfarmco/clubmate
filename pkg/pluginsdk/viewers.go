package pluginsdk

import "context"

type viewerKey struct{}

func WithViewer(ctx context.Context, viewer string) context.Context {
	if ViewerFrom(ctx) == viewer {
		return ctx
	}
	return context.WithValue(ctx, viewerKey{}, viewer)
}

func ViewerFrom(ctx context.Context) string {
	viewer, _ := ctx.Value(viewerKey{}).(string)
	return viewer
}
