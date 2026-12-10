package main

import (
	"context"
	"encoding/json"
	"fmt"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
	"clubmate/plugins/internal/tuihost"
)

const (
	sidebarSlot   = "editor-nvim.sidebar"
	worktreesNode = "worktrees"
	exitedBadge   = "exited"
	actQuit       = "quit"
	clientQuit    = "quitNvim"
	waitingDot    = "warning"
)

type sidebarGroup struct {
	state string
	label string
}

var sidebarGroups = []sidebarGroup{
	{contract.StateRunning, "Running"},
	{contract.StateExited, "Exited"},
	{contract.StateNotStarted, "Not started"},
}

func sidebarView(list []contract.Activity, waiting map[string]bool) sdui.Node {
	var items []sdui.Item
	for _, g := range sidebarGroups {
		var rows []sdui.Item
		for _, act := range list {
			if act.State != g.state {
				continue
			}
			row := sdui.Item{ID: act.Root, Label: act.Title, Icon: act.Glyph, Activity: act.ID}
			if waiting[gitrepo.Canonical(act.Root)] {
				row.Dot = waitingDot
			}
			switch act.State {
			case contract.StateExited:
				row.Badge = exitedBadge
			case contract.StateRunning:
				row.Menu = []sdui.MenuEntry{{Action: actQuit, Label: "Quit nvim", ClientAction: clientQuit}}
			}
			rows = append(rows, row)
		}
		if len(rows) > 0 {
			items = append(items, sdui.Item{ID: "section:" + g.state, Label: g.label, Section: true})
			items = append(items, rows...)
		}
	}
	if len(items) == 0 {
		return sdui.Empty("No worktrees")
	}
	return sdui.List(worktreesNode, items, "")
}

func (a *app) renderSidebar(ctx context.Context, h *pluginsdk.Host, workspaceID string, list []contract.Activity, waiting map[string]bool) {
	if _, err := h.Render(ctx, workspaceID, sidebarSlot, sidebarView(list, waiting)); err != nil {
		logError("sidebar", err)
	}
}

func (a *app) sidebarEvent(ctx context.Context, h *pluginsdk.Host, ev pluginsdk.UIEvent) error {
	if ev.NodeID != worktreesNode || ev.Action != "select" && ev.Action != actQuit {
		return fmt.Errorf("%w: %q", errUnknownAction, ev.Action)
	}
	var root string
	if err := json.Unmarshal(ev.Value, &root); err != nil {
		return fmt.Errorf("%s value: %w", ev.Action, err)
	}
	if ev.Action == actQuit {
		if ev.Agent {
			return errUserOnly
		}
		ctx, cancel := context.WithTimeout(ctx, tuihost.RootBudget)
		defer cancel()
		return a.host.CloseRoot(ctx, h, ev.WorkspaceID, root, false, false)
	}
	w, err := h.GetWorkspace(ctx, ev.WorkspaceID)
	if err != nil {
		return err
	}
	for _, act := range nvimActivities(h.PluginID(), worktreeRoots(ctx, w), a.host.Instances(ev.WorkspaceID)) {
		if act.Root == root && act.State == contract.StateNotStarted {
			_, err := a.host.Start(ctx, h, ev.WorkspaceID, root)
			return err
		}
	}
	return nil
}
