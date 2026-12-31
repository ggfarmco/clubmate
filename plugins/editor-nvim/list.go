package main

import (
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/gitrepo"
)

const (
	worktreesNode = "worktrees"
	exitedBadge   = "exited"
	actSelect     = "select"
	actQuit       = "quit"
	clientQuit    = "quitNvim"
	waitingDot    = "warning"
)

type listGroup struct {
	state string
	label string
}

var listGroups = []listGroup{
	{contract.StateRunning, "Running"},
	{contract.StateExited, "Exited"},
	{contract.StateNotStarted, "Not started"},
}

func listView(list []contract.Activity, waiting map[string]bool) sdui.Node {
	var items []sdui.Item
	for _, g := range listGroups {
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
	view := sdui.List(worktreesNode, items, "")
	view.On = map[string]sdui.Action{sdui.OnSelect: sdui.Event(actSelect)}
	return view
}
