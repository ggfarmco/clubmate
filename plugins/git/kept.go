package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/gitrepo"
)

const keptPrefix = "kept/"

type keptTree struct {
	Workspace string `json:"workspace"`
	Repo      string `json:"repo"`
	Path      string `json:"path"`
	Branch    string `json:"branch"`
	Head      string `json:"head"`
	Caller    string `json:"caller,omitempty"`
	// AfterTurn says that only the turn of the caller holds the worktree, so it goes at the end of that turn and the caller stays open.
	AfterTurn bool `json:"afterTurn,omitempty"`
}

// except is the session that stays open when the worktree goes.
func (k keptTree) except() string {
	if k.AfterTurn {
		return k.Caller
	}
	return ""
}

func keptKey(workspaceID, real string) string {
	return keptPrefix + workspaceID + "/" + real
}

func (p *landPlan) markKept(ctx context.Context, h *pluginsdk.Host, workspaceID string, afterTurn bool) {
	k := keptTree{Workspace: workspaceID, Repo: p.folder.Repo, Path: p.own.Path, Branch: p.source, Head: p.head, Caller: p.caller, AfterTurn: afterTurn}
	logError("mark kept "+p.own.Path, h.StorageSet(ctx, keptKey(workspaceID, p.own.Real), k))
}

func (a *app) sweepKept(ctx context.Context, h *pluginsdk.Host) {
	a.sweepMu.Lock()
	defer a.sweepMu.Unlock()
	screens, err := h.ClientScreens(ctx, "")
	if err != nil {
		logError("read the screens of the clients", err)
		return
	}
	eachKept(ctx, h, func(key string, k keptTree) {
		if !a.keptOnScreen(ctx, h, k, screens) {
			a.sweepMarked(ctx, h, key, k, false)
		}
	})
}

// sweepTurn removes the worktrees that waited for the end of a turn of this session.
func (a *app) sweepTurn(ctx context.Context, h *pluginsdk.Host, session string) {
	a.sweepMu.Lock()
	defer a.sweepMu.Unlock()
	eachKept(ctx, h, func(key string, k keptTree) {
		if k.AfterTurn && k.Caller == session {
			a.sweepMarked(ctx, h, key, k, false)
		}
	})
}

func (a *app) sweepUnseen(ctx context.Context, h *pluginsdk.Host) {
	a.sweepMu.Lock()
	defer a.sweepMu.Unlock()
	now, seen := time.Now(), map[string]time.Time{}
	screens, err := h.ClientScreens(ctx, "")
	logError("read the screens of the clients", err)
	eachKept(ctx, h, func(key string, k keptTree) {
		if k.AfterTurn && a.sweepMarked(ctx, h, key, k, false) {
			return
		}
		onScreen := err != nil || a.keptOnScreen(ctx, h, k, screens)
		last, due := keptDue(a.seenKept[key], onScreen, now)
		if due {
			if a.sweepMarked(ctx, h, key, k, true) {
				return
			}
			last = now
		}
		seen[key] = last
	})
	a.seenKept = seen
}

func (a *app) keptOnScreen(ctx context.Context, h *pluginsdk.Host, k keptTree, screens []contract.ClientScreen) bool {
	dir := gitrepo.Canonical(k.Path)
	if showsTree(screens, dir, nil) {
		return true
	}
	sessions, err := h.ListSessions(ctx, k.Workspace, false)
	if err != nil {
		logError("sessions of "+k.Workspace, err)
		return true
	}
	inside := map[string]bool{}
	for _, s := range sessions {
		inside[s.ID] = filepath.IsAbs(s.Cwd) && gitrepo.Within(gitrepo.Canonical(s.Cwd), dir)
	}
	return showsTree(screens, dir, inside)
}

func eachKept(ctx context.Context, h *pluginsdk.Host, fn func(key string, k keptTree)) {
	keys, err := h.StorageList(ctx, keptPrefix)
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
		fn(key, k)
	}
}

func (a *app) sweepMarked(ctx context.Context, h *pluginsdk.Host, key string, k keptTree, stopEditors bool) bool {
	drop, err := a.sweepOne(ctx, h, k, stopEditors)
	logError("sweep kept "+k.Path, err)
	if drop {
		logError("unmark "+k.Path, h.StorageDelete(ctx, key))
	}
	return drop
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
	if err := h.RunCommand(ctx, landCheckCmd, workspaceID, landCheckCall{Session: k.Caller, Worktree: k.Path}, &check); err != nil || check.Refuse != "" || check.Waits || len(check.Busy) > 0 {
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
	remove, err := prepareRemove(ctx, h, workspaceID, worktreeArgs{Repo: k.Repo, Path: k.Path}, k.except(), hookCaller{session: k.Caller})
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
