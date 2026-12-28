package main

import (
	"context"
	"fmt"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	menuNode     = "/menu/"
	menuTakes    = "takes"
	menuStops    = "stops"
	menuTakesOff = "Accept cards from automation"
	menuStopsOff = "Stop cards from automation"

	menuAutomation = "automation"
	menuSettings   = "settings"
	menuBoard      = "board"
)

var menuCombos = map[string]string{
	"c":       actionChange,
	"t":       actionTrial,
	"m":       actionMergeOpen,
	"b":       actionBranchesOpen,
	"shift+e": actionExport,
}

func (a *app) boardMenu(ws, id string, b Board) []sdui.Node {
	if a.watches() || a.stoppedHere(ws, b.ID) {
		return nil
	}
	entry := func(node, label, icon, action string, words sdui.MenuWords) sdui.Node {
		return sdui.WithMenu(sdui.WithAction(sdui.Button(id+menuNode+node, label, icon), action), words)
	}
	node, label := menuTakes, menuTakesOff
	if b.Automation.On {
		node, label = menuStops, menuStopsOff
	}
	menu := []sdui.Node{
		entry(node, label, "arrow.clockwise", actionAutomation, sdui.MenuWords{Label: "Cards from automation", Detail: a.automationLimit(ws, b), Checked: &b.Automation.On, Group: menuAutomation}),
		entry(actionChange, "Change the board…", "bubble.left", actionChange, sdui.MenuWords{Label: "Change the board", Group: menuSettings}),
	}
	if _, ok := a.mergeAtOf(b); ok {
		menu = append(menu, entry(formMerge, mergeLabel, mergeIcon, actionMergeOpen, sdui.MenuWords{Label: "Merge settings", Group: menuSettings}))
	}
	menu = append(menu, entry(formBranches, branchesLabel, branchesIcon, actionBranchesOpen, sdui.MenuWords{Label: "Branches", Group: menuSettings}))
	if checkable(b) {
		menu = append(menu, entry(actionTrial, checkLabel, "checkmark.circle", actionTrial, sdui.MenuWords{Label: checkLabel, Group: menuSettings}))
	}
	menu = append(menu,
		entry(actionInvite, "Invite a person…", "person.badge.plus", actionInvite, sdui.MenuWords{Label: "Invite a person", Group: menuBoard}),
		entry(actionExport, "Export", "square.and.arrow.up", actionExport, sdui.MenuWords{Label: "Export", Group: menuBoard}),
	)
	if b.Live {
		menu = append(menu, entry(actionSwitchOff, "Switch it off", "power", actionSwitchOff, sdui.MenuWords{Label: "Switch it off", Group: menuBoard}))
	}
	return menu
}

func (a *app) boardMenuAct(ctx context.Context, ev pluginsdk.UIEvent, id, action string, b Board, mac bool) (out any, handled bool, err error) {
	ws, page := ev.WorkspaceID, howtoPage(b.ID)
	kind, _ := pageOf(id)
	if kind == kindHowto {
		page = id
	}
	result := func(title string, lines ...string) (any, bool, error) {
		out, err := a.openBoardForm(ctx, ws, id, page, pageForm{Kind: formResult, Step: title, Lines: lines}, mac)
		return out, true, err
	}
	switch action {
	case actionAutomation:
		on, err := automationAsked(ev)
		if err == nil {
			out, err = a.run(ctx, ev, cmdid.FactoryAutomation, automationArgs{Board: b.ID, On: &on})
		}
		return out, true, err
	case actionInvite:
		out, err = a.openInvite(ctx, ws, id, b, mac)
		return out, true, err
	case actionChange:
		out, err = a.openBoardForm(ctx, ws, id, page, pageForm{Kind: formChange}, mac)
		return out, true, err
	case actionMergeOpen, actionBranchesOpen:
		if mac && page != id {
			if _, err := a.show(ctx, ws, page, true); err != nil {
				return nil, true, err
			}
		}
		if action == actionMergeOpen {
			out, err = a.openMerge(ctx, ws, page, b, mac)
		} else {
			out, err = a.openBranches(ctx, ws, page, b, mac)
		}
		return out, true, err
	case actionTrial:
		out, err := a.run(ctx, ev, cmdid.FactoryTrial, boardArgs{Board: b.ID})
		if err != nil {
			return nil, true, err
		}
		return result(checkLabel, trialLines(b, out)...)
	case actionExport:
		out, err := a.run(ctx, ev, cmdid.FactoryExport, exportArgs{Board: b.ID, Path: exportName(b.Title)})
		if err != nil {
			return nil, true, err
		}
		return result("Export", exportLine(out))
	case actionSwitchOff:
		if _, err := a.run(ctx, ev, cmdid.FactoryBoardOff, boardArgs{Board: b.ID}); err != nil {
			return nil, true, err
		}
		return result("Switched off", switchedOffText)
	}
	return nil, false, nil
}

func exportLine(out any) string {
	if w, ok := out.(exportWritten); ok {
		return fmt.Sprintf("Exported to %s (%d bytes).", w.Path, w.Bytes)
	}
	return "Exported."
}

func automationAsked(ev pluginsdk.UIEvent) (bool, error) {
	switch {
	case strings.HasSuffix(ev.NodeID, menuNode+menuTakes):
		return true, nil
	case strings.HasSuffix(ev.NodeID, menuNode+menuStops):
		return false, nil
	}
	var on bool
	err := jsonValue(ev.Value, &on)
	return on, err
}

func (a *app) openBoardForm(ctx context.Context, ws, id, page string, f pageForm, mac bool) (any, error) {
	a.setForm(ws, page, f)
	if page == id {
		return nil, nil
	}
	return a.show(ctx, ws, page, mac)
}

func (a *app) openInvite(ctx context.Context, ws, id string, b Board, mac bool) (any, error) {
	page, f := teamPage(b.ID), pageForm{Kind: formInvite, Board: b.ID}
	if kind, _ := pageOf(id); kind == kindTeam {
		page = id
	}
	if !mac {
		return a.openPeopleForm(ctx, ws, page, b, f, false)
	}
	return a.openBoardForm(ctx, ws, id, page, f, true)
}
