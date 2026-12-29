package main

import (
	"strings"

	"clubmate/pkg/sdui"
)

// linkPlace turns the id of a row or a page of Agents, also one that an old notice or a stored link holds, into its route.
func linkPlace(id string) (string, sdui.Params) {
	kind, rest, _ := strings.Cut(id, ":")
	switch id {
	case "":
		return routeList, nil
	case openPage:
		return routeOpen, nil
	case decidePage:
		return routeDecide, nil
	case startPage:
		return routeNew, nil
	case awayPageID:
		return routeAwayPage, nil
	case timesPageID:
		return routeTimesPage, nil
	case dockGraphHelp:
		return routeGraphsList, nil
	case dockGateHelp:
		return routeGatesList, nil
	}
	switch kind + ":" {
	case runPrefix:
		return routeGraphsPage, sdui.Params{"run": runOf(id)}
	case graphPrefix:
		return routeGraphsPage, sdui.Params{"graph": rest}
	case gatePrefix:
		return routeGatesPage, sdui.Params{"gate": rest}
	case askPrefix:
		session, request, _ := strings.Cut(rest, "/")
		return routeAskDoc, sdui.Params{"session": session, "doc": request}
	}
	if session, ok := strings.CutPrefix(id, timesPrefix); ok {
		return routeTimesPage, sdui.Params{"session": session}
	}
	return routeSession, sdui.Params{"session": id}
}
