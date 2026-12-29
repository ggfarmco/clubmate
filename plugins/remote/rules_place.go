package main

import (
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/factoryapi"
)

const (
	gatePrefix = "gt_"
	runPrefix  = "gr_"
	cardPrefix = "fc_"

	wikiSection    = "wiki"
	factorySection = "factory"
	gatesSection   = cmdid.AgentsGates
)

// placeOf is the route that a press on a push opens. Without one the app opens the page that lists what needs the user.
func placeOf(workspace string, n notifyPayload) *contract.Place {
	if n.Question != "" && workspace != "" {
		return &contract.Place{Workspace: workspace, Route: "agents.question", Params: sdui.Params{"question": n.Question}}
	}
	route, params := openPlace(n.Open)
	if route == "" {
		route, params = sessionPlace(n.Session)
	}
	if route == "" && n.Open != nil && n.Open.Section == factorySection {
		route = "factory.needs"
	}
	if route == "" || workspace == "" {
		return nil
	}
	return &contract.Place{Workspace: workspace, Route: route, Params: params}
}

func openPlace(open *contract.NotificationOpen) (string, sdui.Params) {
	if open == nil {
		return "", nil
	}
	switch open.Section {
	case wikiSection:
		return "wiki.page", sdui.Params{"page": open.Page}
	case gatesSection:
		return "agents.gates.page", sdui.Params{"gate": open.Page}
	case factorySection:
		base, query := factoryapi.SplitPage(open.Page)
		if request, ok := strings.CutPrefix(base, "gate:"); ok && request != "" && !strings.Contains(request, ":") && query.Get("card") != "" {
			return "factory.gate", sdui.Params{"request": request, "card": query.Get("card")}
		}
		card, session := factoryapi.CardOf(open.Page)
		if card != "" {
			return cardPlace(card, session)
		}
	}
	return "", nil
}

func sessionPlace(session string) (string, sdui.Params) {
	switch {
	case strings.HasPrefix(session, agentSessionPrefix):
		return "agents.session", sdui.Params{"session": session}
	case strings.HasPrefix(session, gatePrefix):
		return "agents.gates.page", sdui.Params{"gate": session}
	case strings.HasPrefix(session, runPrefix):
		return "agents.graphs.page", sdui.Params{"run": session}
	case strings.HasPrefix(session, cardPrefix):
		return cardPlace(session, "")
	}
	return "", nil
}

func cardPlace(card, session string) (string, sdui.Params) {
	params := sdui.Params{"card": card}
	if session != "" {
		params["session"] = session
	}
	return cmdid.FactoryCard, params
}
