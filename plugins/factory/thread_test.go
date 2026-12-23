package main

import (
	"context"
)

func (f *fakeExecutor) sessionTitle(_ context.Context, _, session string) string {
	return "Title of " + session
}
