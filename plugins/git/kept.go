package main

import (
	"context"
	"errors"
	"os"

	"clubmate/pkg/pluginsdk"
)

const keptPrefix = "kept/"

type keptTree struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Path      string `json:"path"`
	Branch    string `json:"branch"`
	Head      string `json:"head"`
	Caller    string `json:"caller,omitempty"`
}

func keptKey(workspaceID, real string) string {
	return keptPrefix + workspaceID + "/" + real
}

func (p *landPlan) markKept(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	k := keptTree{Workspace: workspaceID, Repo: p.folder.Repo, Path: p.own.Path, Branch: p.source, Head: p.head, Caller: p.caller}
	logError("mark kept "+p.own.Path, h.StorageSet(ctx, keptKey(workspaceID, p.own.Real), k))
}

func (a *app) sweepKept(ctx context.Context, h *pluginsdk.Host, workspaceID string, stopEditors bool) {
	prefix := keptPrefix
	if workspaceID != "" {
		prefix += workspaceID + "/"
	}
	a.sweepMu.Lock()
	defer a.sweepMu.Unlock()
	keys, err := h.StorageList(ctx, prefix)
	if err != nil {
		logError("list kept worktrees", err)
		return
	}
	for _, key := range keys {
		var k keptTree
		if found, err := h.StorageGet(ctx, key, &k); err != nil || !found {
			logError("read "+key, err)
			continue
		}
		drop, err := a.sweepOne(ctx, h, k, stopEditors)
		logError("sweep kept "+k.Path, err)
		if drop {
			logError("unmark "+k.Path, h.StorageDelete(ctx, key))
		}
	}
}

func (a *app) sweepOne(ctx context.Context, h *pluginsdk.Host, k keptTree, stopEditors bool) (bool, error) {
	workspaceID := k.Workspace
	if _, err := os.Stat(k.Path); errors.Is(err, os.ErrNotExist) {
		return true, nil
	}
	if head, err := revParse(ctx, k.Path, currentHead); err != nil || head != k.Head {
		return err == nil, err
	}
	use, err := worktreeUsers(ctx, h, workspaceID, k.Path)
	if err != nil || len(use.terminals) > 0 || len(use.editors) > 0 && !stopEditors {
		return false, err
	}
	var check landCheckReply
	if err := h.RunCommand(ctx, landCheckCmd, workspaceID, landCheckCall{Session: k.Caller, Worktree: k.Path}, &check); err != nil || check.Refuse != "" || len(check.Busy) > 0 {
		return false, err
	}
	f, err := gitFolder(ctx, h, workspaceID, k.Repo)
	if err != nil {
		return false, err
	}
	s := a.get(workspaceID)
	if !s.claim() {
		return false, errOpBusy
	}
	defer s.release()
	remove, err := prepareRemove(ctx, h, workspaceID, worktreeArgs{Repo: k.Repo, Path: k.Path}, hookCaller{session: k.Caller})
	if err != nil {
		return false, err
	}
	if _, err := remove(ctx, &opReport{}); err != nil {
		return false, err
	}
	err = forceDeleteBranch(ctx, f.Trees[0].Path, k.Branch, k.Head)
	a.dropBaseIfGone(ctx, h, f.Trees[0], k.Branch)
	if errors.Is(err, errBranchMoved) {
		err = nil
	}
	return true, err
}
