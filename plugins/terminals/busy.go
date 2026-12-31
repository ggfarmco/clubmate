package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const (
	unsavedLimit = 4 * time.Second
	nvimProcess  = "nvim"
)

type busyArgs struct {
	SessionID string `json:"sessionId"`
	For       string `json:"for"`
}

func (a *app) busyCommand(ctx context.Context, h *pluginsdk.Host, cmd pluginsdk.CommandRun) (any, error) {
	var args busyArgs
	if err := json.Unmarshal(cmd.Args, &args); err != nil {
		return nil, fmt.Errorf("terminals.busy args: %w", err)
	}
	if args.For != "" && args.For != forClose && args.For != forRestart {
		return nil, fmt.Errorf("terminals.busy: for must be %s or %s", forClose, forRestart)
	}
	asked, _, err := a.askClose(ctx, h, cmd.WorkspaceID, args.SessionID, args.For)
	return asked, err
}

func (a *app) askClose(ctx context.Context, h *pluginsdk.Host, workspaceID, id, verb string) (contract.TerminalBusy, string, error) {
	if id == "" {
		return contract.TerminalBusy{}, "", errNoTerminal
	}
	a.mu.Lock()
	s, r, ok, err := a.find(ctx, h, workspaceID, id)
	a.mu.Unlock()
	if err != nil || !ok || s.State != contract.SessionStateRunning || s.ChildPID <= 0 {
		return contract.TerminalBusy{}, "", err
	}
	nodes, err := h.ProcessTree(ctx, workspaceID, s.ID)
	if err != nil {
		return contract.TerminalBusy{}, "", err
	}
	newest, ok := newestDescendant(nodes, s.ChildPID)
	if !ok && !old(s) {
		return contract.TerminalBusy{}, "", nil
	}
	nvim := old(s) || runsNvim(nodes)
	c := closing{title: cmp.Or(r.Title, s.Title), process: newest.Comm, editor: r.Editor, verb: verb}
	if nvim {
		// Its newest child is a helper, such as the one that connects it to Clubmate.
		c.process = nvimProcess
	}
	c.files, c.unknown = unsaved(ctx, h, workspaceID, s.ID, r.Editor || nvim)
	return closeQuestion(c), c.title, nil
}

// unsaved runs without the lock of the plugin: editors asks the editor, which can take seconds.
func unsaved(ctx context.Context, h *pluginsdk.Host, workspaceID, session string, nvim bool) ([]string, bool) {
	ctx, cancel := context.WithTimeout(ctx, unsavedLimit)
	defer cancel()
	var held struct {
		Files   []string `json:"files"`
		Unknown bool     `json:"unknown"`
	}
	if err := h.RunCommand(ctx, cmdid.EditorsUnsaved, workspaceID, map[string]any{"session": session, "nvim": nvim}, &held); err != nil {
		fmt.Fprintln(os.Stderr, "terminals: unsaved files:", err)
		return nil, nvim
	}
	return held.Files, held.Unknown
}

func runsNvim(nodes []pluginsdk.ProcessNode) bool {
	return slices.ContainsFunc(nodes, func(n pluginsdk.ProcessNode) bool { return filepath.Base(n.Process.Comm) == nvimProcess })
}

func newestDescendant(nodes []pluginsdk.ProcessNode, root int) (pluginsdk.ProcessInfo, bool) {
	children := make(map[int][]pluginsdk.ProcessInfo, len(nodes))
	for _, n := range nodes {
		children[n.Process.PPID] = append(children[n.Process.PPID], n.Process)
	}
	var newest pluginsdk.ProcessInfo
	found := false
	queue := []int{root}
	for len(queue) > 0 {
		pid := queue[0]
		queue = queue[1:]
		for _, p := range children[pid] {
			if !found || p.StartTime.After(newest.StartTime) || (p.StartTime.Equal(newest.StartTime) && p.PID > newest.PID) {
				newest, found = p, true
			}
			queue = append(queue, p.PID)
		}
	}
	return newest, found
}
