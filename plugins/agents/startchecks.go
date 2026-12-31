package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
)

// modeAllows refuses a session that needs a mode in which the agent asks before each change, for an agent that has none.
func modeAllows(rec record) error {
	switch {
	case rec.pinnedMode() != "":
		return nil
	case rec.quiet():
		return errQuietAgent
	case rec.Discuss != nil:
		return errors.New("invalid_params: " + agent.May(agent.FactsOf(agentOf(rec)), agentsapi.ActionDiscuss).Text)
	}
	return nil
}

func (a *app) startAgent(workspaceID, from string, args newArgs) (agent.Agent, error) {
	start := runtime.Start{Agent: args.Agent, Pick: a.pick(), ByUser: args.byUser && !args.tuned()}
	if caller, err := a.lookup(workspaceID, from); err == nil {
		start.Caller = caller.snapshot().Agent
	}
	id := start.ID(rolesPart(a).jobs(), agent.IDs())
	ag, ok := agent.Get(id)
	if !ok {
		return nil, agent.Unknown(id)
	}
	if len(args.DisallowedTools) > 0 {
		if no := agent.May(agent.FactsOf(ag), agentsapi.ActionVoice); no.Code != "" {
			return nil, errors.New(no.Text)
		}
	}
	if _, ok := ag.(agent.Service); !ok && args.Mode != "" {
		return nil, fmt.Errorf("invalid_params: mode is only for %s", strings.Join(serviceAgents(), ", "))
	}
	return ag, nil
}

func serviceAgents() []string {
	var out []string
	for _, id := range agent.IDs() {
		if ag, _ := agent.Get(id); ag != nil {
			if _, ok := ag.(agent.Service); ok {
				out = append(out, id)
			}
		}
	}
	return out
}

type toolGatedError struct {
	agent string
	label string
	root  string
}

func (e toolGatedError) Error() string {
	return e.label + " can't run here: this repo has Tool call gates"
}

func (a *app) toolGatesAllow(ctx context.Context, ag agent.Agent, root string) error {
	if agent.Can(ag).CallGates {
		return nil
	}
	gates, err := a.gates(ctx)
	if err != nil {
		return err
	}
	return a.toolGated(ctx, ag, root, gates)
}

func (a *app) toolGated(ctx context.Context, ag agent.Agent, root string, gates []gateConfig) error {
	repos := toolGatedRepos(gates)
	if agent.Can(ag).CallGates || len(repos) == 0 {
		return nil
	}
	if primary := a.folders.PrimaryOf(ctx, root); primary != "" && slices.Contains(repos, primary) {
		return toolGatedError{agent: ag.ID(), label: ag.Label(), root: root}
	}
	return nil
}
