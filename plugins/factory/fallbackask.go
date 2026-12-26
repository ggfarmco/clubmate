package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/plural"
)

const (
	askKindFallbacks  = "fallbacks"
	maxFallbackAgents = 50
)

var (
	errFallbacksUser   = errors.New("only the user can change these fallbacks; an agent session of Clubmate asks them with factory_fallbacks_set")
	errFallbackAgents  = fmt.Errorf("invalid_params: agents must be 1 to %d agent ids, as in fa_… (factory_agents lists them)", maxFallbackAgents)
	errFallbacksEmpty  = errors.New("invalid_params: fallbacks must have at least one kind=address")
	errFallbacksSame   = errors.New("these agents have these fallbacks already: nothing to change")
	errFallbacksEdited = errors.New("changed since the question")
)

type fallbacksSetArgs struct {
	Agents    []string `json:"agents"`
	Fallbacks []string `json:"fallbacks"`
}

type fallbackChange struct {
	Agent string             `json:"agent"`
	Name  string             `json:"name"`
	Old   map[string]Address `json:"old,omitempty"`
	New   map[string]Address `json:"new,omitempty"`
}

func fallbacksSetCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args fallbacksSetArgs) (any, error) {
	if !isUser(cmd) && !agentCall(cmd) {
		return nil, errFallbacksUser
	}
	ws := cmd.WorkspaceID
	ids := slices.Compact(slices.Sorted(slices.Values(args.Agents)))
	if len(ids) == 0 || len(ids) > maxFallbackAgents {
		return nil, errFallbackAgents
	}
	if len(args.Fallbacks) == 0 {
		return nil, errFallbacksEmpty
	}
	set, err := a.fallbackMap(ctx, ws, args.Fallbacks)
	if err != nil {
		return nil, err
	}
	var agents []Agent
	for _, id := range ids {
		ag, ok := a.store.agent(ws, id)
		if !ok {
			return nil, fmt.Errorf("%s: %w", id, errAgentNotFound)
		}
		agents = append(agents, ag)
	}
	changes, err := fallbackChanges(agents, args.Fallbacks, set)
	if err != nil {
		return nil, err
	}
	if isUser(cmd) {
		if err := a.applyFallbacks(ctx, ws, changes); err != nil {
			return nil, err
		}
		a.poke(ws)
		return map[string]int{"changed": len(changes)}, nil
	}
	return a.openAsk(ctx, cmd, boardAsk{Kind: askKindFallbacks, Fallbacks: changes}, agentsapi.PluginAskArgs{
		Title:   fmt.Sprintf("Change who takes over for %s?", plural.N(len(changes), "agent")),
		Text:    cardText(fallbackLines(changes, a.namesOf(ws))),
		Caption: "Yes changes exactly these agents. If one of them changes first, nothing is changed.",
		Options: askOptions("Change", "Don't change"),
	})
}

func fallbackChanges(agents []Agent, given []string, set map[string]Address) ([]fallbackChange, error) {
	var out []fallbackChange
	for _, ag := range agents {
		next := maps.Clone(ag.Fallbacks)
		if next == nil {
			next = map[string]Address{}
		}
		for _, item := range given {
			kind, _, _ := strings.Cut(item, "=")
			delete(next, strings.TrimSpace(kind))
		}
		maps.Copy(next, set)
		if maps.Equal(next, ag.Fallbacks) {
			continue
		}
		if !limitFallbackOK(Agent{Runtime: ag.Runtime, Fallbacks: next}) {
			return nil, fmt.Errorf("%s: %w", ag.Name, errFallbackLimit)
		}
		out = append(out, fallbackChange{Agent: ag.ID, Name: ag.Name, Old: ag.Fallbacks, New: next})
	}
	if len(out) == 0 {
		return nil, errFallbacksSame
	}
	slices.SortStableFunc(out, func(x, y fallbackChange) int { return strings.Compare(x.Name, y.Name) })
	return out, nil
}

func fallbackLines(changes []fallbackChange, name namer) []string {
	who := func(to Address) string {
		if to == "" {
			return "nobody"
		}
		return name(to)
	}
	words := map[string]string{fallbackLimit: "on a usage limit", fallbackQuestion: "when you do not answer its question"}
	var out []string
	for _, c := range changes {
		for _, kind := range fallbackKinds {
			if c.Old[kind] != c.New[kind] {
				out = append(out, fmt.Sprintf("%s %s: %s → %s", inQuotes(c.Name), words[kind], who(c.Old[kind]), who(c.New[kind])))
			}
		}
	}
	return out
}

func (a *app) applyFallbacks(ctx context.Context, ws string, changes []fallbackChange) error {
	checked := map[Address]bool{}
	for _, c := range changes {
		for kind, to := range c.New {
			if c.Old[kind] == to || checked[to] {
				continue
			}
			if err := a.checkFiller(ctx, ws, "", to); err != nil {
				return err
			}
			checked[to] = true
		}
	}
	return a.store.setFallbacks(ctx, ws, changes)
}

func (s *store) setFallbacks(ctx context.Context, ws string, changes []fallbackChange) error {
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	agents := make([]Agent, 0, len(changes))
	for _, c := range changes {
		ag, ok := s.agent(ws, c.Agent)
		if !ok {
			return fmt.Errorf("%s: %w", c.Name, errAgentNotFound)
		}
		if !maps.Equal(ag.Fallbacks, c.Old) && !maps.Equal(ag.Fallbacks, c.New) {
			return fmt.Errorf("the fallbacks of %s %w", c.Name, errFallbacksEdited)
		}
		for kind, to := range c.New {
			if k, ref, err := ParseAddress(string(to)); err == nil && k == addrAgent && c.Old[kind] != to {
				if _, found := s.agent(ws, ref); !found {
					return errAgentNotFound
				}
			}
		}
		ag.Fallbacks = maps.Clone(c.New)
		if !limitFallbackOK(ag) {
			return fmt.Errorf("%s: %w", c.Name, errFallbackLimit)
		}
		agents = append(agents, ag)
	}
	for _, ag := range agents {
		if err := s.h.StorageSet(ctx, agentKey(ws, ag.ID), ag); err != nil {
			return err
		}
		s.mu.Lock()
		s.state[ws].agents[ag.ID] = ag.clone()
		s.touched(ws, "", "")
		s.mu.Unlock()
	}
	return nil
}

func (a *app) fallbacksAsked(ctx context.Context, ws string, ask boardAsk, yes bool) string {
	names := make([]string, 0, len(ask.Fallbacks))
	for _, c := range ask.Fallbacks {
		names = append(names, inQuotes(c.Name))
	}
	list := strings.Join(names, ", ")
	if !yes {
		return fmt.Sprintf("The user said no: the fallbacks of %s were not changed. Do not ask again until the user writes about it.", list)
	}
	if ask.Result != "" {
		return ask.Result
	}
	if err := a.applyFallbacks(ctx, ws, ask.Fallbacks); err != nil {
		return fmt.Sprintf("The user said yes, but the change of the fallbacks of %s failed: %v. Read factory_agents, tell the user why, and ask again with factory_fallbacks_set when it is right.", list, err)
	}
	ask.Result = fmt.Sprintf("The user said yes: the fallbacks of %s are changed.", list)
	a.logAsk(ask.ID, "keep the result of", a.store.h.StorageSet(ctx, askKey(ws, ask.ID), ask))
	return ask.Result
}
