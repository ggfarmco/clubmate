package main

import (
	"context"

	"clubmate/plugins/agents/internal/repocache"
)

const gitChangedTopic = "git.changed"

type gitChanged struct {
	Workspace string `json:"workspace"`
}

func (a *app) warmFolders(workspaceID string) {
	ctx, cancel := context.WithTimeout(a.host.Own("read the folders of a workspace"), repocache.ReadLimit)
	defer cancel()
	p, err := a.host.GetWorkspace(ctx, workspaceID)
	if err != nil {
		return
	}
	a.folders.Warm(p.Paths())
}
