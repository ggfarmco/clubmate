package main

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

// ownPlaceCommands compare the workspace themselves. Git names the session that lands into a repo of another workspace,
// a message across workspaces has its own grant, a start names a session that does not exist yet,
// and the others have an answer of their own for a session that is not there.
var ownPlaceCommands = []string{
	"agents.land-gate", "agents.land-check", "agents.land-done", "agents.test-slot",
	"agents.send-across",
	"agents.new", "agents.continue",
	"agents.sessions", "agents.offer", "agents.doc-gate", "agents.times-open",
	"agents.plugin-ask", "agents.plugin-ask-withdraw", "agents.asked", "agents.secret-ask-withdraw",
}

// goneRoutes answer a session that is not there with ErrGone. The other pages say its id.
var goneRoutes = []string{routeNew, routeDecide, routeArchive, routeTimesPage}

func namedByCommand(cmd pluginsdk.CommandRun) []string {
	if slices.Contains(ownPlaceCommands, cmd.ID) {
		return nil
	}
	var args struct {
		Session  string   `json:"session"`
		Sessions []string `json:"sessions"`
	}
	// An arg of another shape is for the handler to refuse.
	_ = json.Unmarshal(cmd.Args, &args)
	return sessionIDs(append(args.Sessions, args.Session))
}

func namedByScreen(ev pluginsdk.UIEvent) []string {
	// A node has a name like "ask:<session>/<request>".
	node := strings.FieldsFunc(ev.NodeID+"/"+ev.Item, func(r rune) bool { return strings.ContainsRune("/:@#", r) })
	return sessionIDs(append(node, ev.Params[paramSession], ev.Params["aside"], ev.Params["from"]))
}

func sessionIDs(names []string) []string {
	return slices.DeleteFunc(names, func(name string) bool { return !agentsapi.Valid(name) })
}

// refuseForeign is the one place that compares the workspace of a named session with the workspace of the call.
// A session that is not there and a session of another workspace get the same answer.
// A call with no workspace has nothing to compare: the secrets plugin asks so for a session it knows from its token.
func (r *registry) refuseForeign(workspaceID string, named []string) error {
	if workspaceID == "" {
		return nil
	}
	for _, id := range named {
		if _, err := r.lookup(workspaceID, id); err != nil {
			return err
		}
	}
	return nil
}

type admission struct {
	registry *registry
	loaded   chan struct{}
}

// admit runs before a screen and an action. It waits for the records only when the call names a session, so a page without one opens at once.
func (d admission) admit(ctx context.Context, ev pluginsdk.UIEvent) error {
	named := namedByScreen(ev)
	if len(named) == 0 {
		return nil
	}
	select {
	case <-d.loaded:
	case <-ctx.Done():
		return ctx.Err()
	}
	// A row can go just before the press, and each page knows what to do then.
	named = slices.DeleteFunc(named, func(id string) bool { return d.registry.session(id) == nil })
	err := d.registry.refuseForeign(ev.WorkspaceID, named)
	if err == nil {
		return nil
	}
	if slices.Contains(goneRoutes, ev.Route) {
		return pluginsdk.ErrGone
	}
	return pluginsdk.WithReason(contract.ReasonGone, err)
}
