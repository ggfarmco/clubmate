package main

import (
	"context"
	"errors"
	"slices"

	"github.com/sourcegraph/jsonrpc2"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
)

const killTries = 3

var (
	errCoreProcess = errors.New("a process of the Clubmate core is not killed here")
	errOrphanScope = errors.New("invalid_params: name one session, or pass all: true")
)

type killedEvent struct {
	Workspace string `json:"workspace"`
	PIDs      []int  `json:"pids"`
}

type orphanScope struct {
	Session string `json:"session,omitempty"`
	All     bool   `json:"all,omitempty"`
}

func (a *app) killTree(ctx context.Context, h *pluginsdk.Host, workspaceID string, target procRef) error {
	if _, ok := target.in(a.coreNodes()); ok {
		return errCoreProcess
	}
	for try := 1; ; try++ {
		nodes, err := h.ProcessTree(ctx, workspaceID, "")
		if err != nil {
			return err
		}
		if _, ok := target.in(nodes); !ok || !target.lives() {
			return pluginsdk.ErrGone
		}
		_, err = h.KillProcesses(ctx, pluginsdk.KillRequest{Processes: living(nodes, target), WorkspaceID: workspaceID})
		if !changed(err) || try == killTries {
			return err
		}
	}
}

// changed tells that a process ended between the list and the kill: the core then signals none of them.
func changed(err error) bool {
	refused, ok := errors.AsType[*jsonrpc2.Error](err)
	return ok && refused.Code == contract.CodeNotTracked
}

func living(nodes []pluginsdk.ProcessNode, target procRef) []contract.ProcessRef {
	var out []contract.ProcessRef
	for _, r := range subtree(nodes, target) {
		if n, ok := r.in(nodes); ok && r.lives() {
			out = append(out, contract.ProcessRef{PID: r.pid, Start: n.Process.StartTime})
		}
	}
	return out
}

func killOrphans(ctx context.Context, h *pluginsdk.Host, workspaceID string, scope orphanScope) ([]int, error) {
	if (scope.Session == "") == !scope.All {
		return nil, errOrphanScope
	}
	if !scope.All {
		groups, err := listGroups(ctx, h, workspaceID)
		if err != nil {
			return nil, err
		}
		if !slices.ContainsFunc(groups, func(g group) bool { return g.ID == scope.Session }) {
			return nil, pluginsdk.ErrGone
		}
	}
	return h.KillProcesses(ctx, pluginsdk.KillRequest{WorkspaceID: workspaceID, SessionID: scope.Session, OrphansOnly: true})
}

func (a *app) sweepAll(ctx context.Context, h *pluginsdk.Host) {
	for _, id := range a.autoKilled() {
		sweep(ctx, h, id)
	}
}

func sweep(ctx context.Context, h *pluginsdk.Host, workspaceID string) {
	killed, err := killOrphans(ctx, h, workspaceID, orphanScope{All: true})
	if err != nil {
		logError("auto-kill "+workspaceID, err)
		return
	}
	if len(killed) == 0 {
		return
	}
	_, err = h.Publish(ctx, killedTopic, killedEvent{Workspace: workspaceID, PIDs: killed})
	logError("publish "+killedTopic, err)
}

func subtree(nodes []pluginsdk.ProcessNode, root procRef) []procRef {
	if _, ok := root.in(nodes); !ok {
		return nil
	}
	children := make(map[int][]procRef, len(nodes))
	for _, n := range nodes {
		children[n.Process.PPID] = append(children[n.Process.PPID], refOf(n))
	}
	out, seen := []procRef{root}, map[procRef]bool{root: true}
	for i := 0; i < len(out); i++ {
		for _, child := range children[out[i].pid] {
			if !seen[child] {
				seen[child] = true
				out = append(out, child)
			}
		}
	}
	return out
}
