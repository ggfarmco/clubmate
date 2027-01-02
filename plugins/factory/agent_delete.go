package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
)

var (
	errAgentInUse     = errors.New("the agent is still in use")
	errAgentFillsRole = errors.New("only the user deletes an agent that fills a role of a board")
)

type agentDeleteArgs struct {
	Agent string `json:"agent"`
}

func agentDeleteCommand(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args agentDeleteArgs) (any, error) {
	if !teamCaller(cmd) {
		return nil, errPluginTeam
	}
	ws := cmd.WorkspaceID
	ag, ok := a.store.agent(ws, args.Agent)
	if !ok {
		return nil, errAgentNotFound
	}
	if !isUser(cmd) && a.fillsAnyRole(ws, ag) {
		return nil, errAgentFillsRole
	}
	err := a.store.deleteAgent(ctx, ws, ag.ID, func() error {
		if uses := a.agentUses(ws, ag); len(uses) > 0 {
			return fmt.Errorf("%w: %s", errAgentInUse, strings.Join(uses, "; "))
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	a.notes.unload(ws)
	a.poke(ws)
	return a.viewAgent(ag), nil
}

func (a *app) fillsAnyRole(ws string, ag Agent) bool {
	for _, b := range a.store.boards(ws) {
		if slices.ContainsFunc(boardRoles(b), func(r Role) bool { return fills(ag, r) }) {
			return true
		}
	}
	return false
}

func (a *app) agentUses(ws string, ag Agent) []string {
	addr := ag.address()
	var uses []string
	for _, cl := range a.store.claimList(ws) {
		if cl.Agent == addr {
			uses = append(uses, "it works on card "+a.cardName(ws, cl.Card))
		}
	}
	for _, c := range a.store.cardsAll(ws, "") {
		if k := c.atWork(); k != nil && slices.ContainsFunc(k.Seats, func(s seat) bool { return s.State == seatWorking && s.Agent == addr }) {
			uses = append(uses, "it gives an opinion on card "+cardTitle(c))
		}
	}
	for _, b := range a.store.boards(ws) {
		for _, r := range boardRoles(b) {
			if r.Filler == addr || slices.Contains(r.agents(), ag.ID) {
				uses = append(uses, fmt.Sprintf("it fills the role %s of the board %s", cmp.Or(r.Title, r.ID), b.Title))
			}
		}
		for _, s := range boardSteps(b) {
			if s.Gate != nil && (s.Gate.Decider == addr || s.Gate.Fallback != nil && s.Gate.Fallback.To == addr) {
				uses = append(uses, fmt.Sprintf("it decides the gate of the step %s of the board %s", cmp.Or(s.Title, s.ID), b.Title))
			}
		}
	}
	for _, other := range a.store.agents(ws) {
		for _, kind := range slices.Sorted(maps.Keys(other.Fallbacks)) {
			if other.ID != ag.ID && other.Fallbacks[kind] == addr {
				uses = append(uses, fmt.Sprintf("it is the %s fallback of %s", kind, other.Name))
			}
		}
	}
	for _, c := range a.store.cardsAll(ws, "") {
		for _, r := range a.store.requestsOf(ws, c.ID) {
			if r.Verdict == nil && (r.Decider == addr || r.To == addr || r.Fallback != nil && r.Fallback.To == addr) {
				uses = append(uses, "it decides an open request on card "+cardTitle(c))
			}
		}
	}
	return slices.Compact(uses)
}

func (a *app) cardName(ws, id string) string {
	if c, ok := a.store.card(ws, id); ok {
		return cardTitle(c)
	}
	return id
}

func boardRoles(b Board) []Role {
	if b.Pending == nil {
		return b.Roles
	}
	return append(slices.Clone(b.Roles), b.Pending.Roles...)
}

func boardSteps(b Board) []Step {
	if b.Pending == nil {
		return b.Steps
	}
	return append(slices.Clone(b.Steps), b.Pending.Steps...)
}

func agentRefs(b Board) []Address {
	var out []Address
	add := func(addr Address) {
		if kind, _, err := ParseAddress(string(addr)); err == nil && kind == addrAgent && !slices.Contains(out, addr) {
			out = append(out, addr)
		}
	}
	for _, r := range boardRoles(b) {
		add(r.Filler)
		for _, id := range r.agents() {
			add(agentAddress(id))
		}
	}
	for _, s := range boardSteps(b) {
		if s.Gate == nil {
			continue
		}
		add(s.Gate.Decider)
		if s.Gate.Fallback != nil {
			add(s.Gate.Fallback.To)
		}
	}
	return out
}

func (s *store) checkNewAgentRefs(ws string, old, next Board) error {
	before := agentRefs(old)
	for _, addr := range agentRefs(next) {
		if slices.Contains(before, addr) {
			continue
		}
		_, ref, _ := ParseAddress(string(addr))
		if _, ok := s.agent(ws, ref); !ok {
			return errAgentNotFound
		}
	}
	return nil
}

func (s *store) deleteAgent(ctx context.Context, ws, id string, check func() error) error {
	if err := s.ensure(ctx, ws); err != nil {
		return err
	}
	defer s.lock(ws)()
	if _, ok := s.agent(ws, id); !ok {
		return errAgentNotFound
	}
	if err := check(); err != nil {
		return err
	}
	if err := s.h.StorageSet(ctx, goneNotesKey(ws, id), true); err != nil {
		return err
	}
	if err := s.h.StorageDelete(ctx, agentKey(ws, id)); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.state[ws].agents, id)
	s.touched(ws, "", "")
	return nil
}

func (s *store) keepNotes(ctx context.Context, ws, id string) (bool, error) {
	defer s.lock(ws)()
	if _, ok := s.agent(ws, id); !ok {
		return false, nil
	}
	return true, s.h.StorageDelete(ctx, goneNotesKey(ws, id))
}
