package main

import (
	"context"
	"errors"
	"slices"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	terminalsPlugin = "terminals"

	topicRemoving  = "git.worktree.removing"
	topicVacating  = "git.worktree.vacating"
	topicReleased  = "git.worktree.released"
	topicSwitching = "git.worktree.switching"
	topicSwitched  = "git.worktree.switched"
)

type consumers struct {
	h           *pluginsdk.Host
	workspaceID string
}

type worktreeEvent struct {
	Path   string `json:"path,omitempty"`
	Root   string `json:"root"`
	Force  bool   `json:"force,omitempty"`
	Except string `json:"except,omitempty"`
	// Released tells a command that handles both events which one it got.
	Released bool `json:"released,omitempty"`
}

type handlerInfo struct {
	Plugin  string   `json:"plugin"`
	Handles []string `json:"handles"`
}

func (c consumers) switching(ctx context.Context, root string) error {
	return refusal(c.h.Broadcast(ctx, topicSwitching, c.workspaceID, worktreeEvent{Root: root}))
}

func (c consumers) switched(ctx context.Context, root string) error {
	return c.h.Broadcast(ctx, topicSwitched, c.workspaceID, worktreeEvent{Root: root})
}

func (c consumers) removing(ctx context.Context, path, root string, force bool) error {
	return refusal(c.h.Broadcast(ctx, topicRemoving, c.workspaceID, worktreeEvent{Path: path, Root: root, Force: force}))
}

func (c consumers) vacating(ctx context.Context, path, root, except string) error {
	return c.h.Broadcast(ctx, topicVacating, c.workspaceID, worktreeEvent{Path: path, Root: root, Except: except})
}

func (c consumers) released(ctx context.Context, path, root string) error {
	return c.h.Broadcast(ctx, topicReleased, c.workspaceID, worktreeEvent{Path: path, Root: root, Released: true})
}

func removingOwners(ctx context.Context, h *pluginsdk.Host) (map[string]bool, error) {
	var cmds []handlerInfo
	if err := h.Call(ctx, "command.list", struct{}{}, &cmds); err != nil {
		return nil, err
	}
	owners := map[string]bool{}
	for _, c := range cmds {
		if slices.Contains(c.Handles, topicRemoving) {
			owners[c.Plugin] = true
		}
	}
	return owners, nil
}

// editorTerminals are the sessions of the terminals that Clubmate opened for an editor: they end with the worktree.
func editorTerminals(ctx context.Context, h *pluginsdk.Host, workspaceID string) (map[string]bool, error) {
	var list []contract.TerminalInstance
	if err := h.RunCommand(ctx, cmdid.TerminalsInstances, workspaceID, struct{}{}, &list); err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, t := range list {
		out[t.Session] = t.Editor
	}
	return out, nil
}

func refusal(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(rpcMessage(err))
}
