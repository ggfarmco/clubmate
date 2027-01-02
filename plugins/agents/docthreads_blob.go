package main

import (
	"context"
	"strings"

	"clubmate/pkg/pluginsdk"
)

// picture serves a file that a message of this person's thread names. Its name is its sum, so it never changes.
func (r threadRoutes) picture(ctx context.Context, req pluginsdk.ScreenRequest, ref string) (pluginsdk.Blob, error) {
	thread, sum, ok := pictureNamed(ref)
	if !ok {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	path, err := r.threads.Picture(req.WorkspaceID, pluginsdk.AuthorOf(ctx), thread, sum)
	if err != nil {
		return pluginsdk.Blob{}, pluginsdk.ErrGone
	}
	return pluginsdk.Blob{Path: path}, nil
}

func pictureNamed(ref string) (thread, sum string, ok bool) {
	name, ours := strings.CutPrefix(ref, pictureRefStart)
	thread, sum, two := strings.Cut(name, "/")
	return thread, sum, ours && two
}
