package main

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/limits"
)

const accountEvery = 30 * time.Second

// quotaDesk answers for what the accounts of the providers have used.
type quotaDesk struct {
	usage *limits.Tracker
	core  quotaCore
	host  *pluginsdk.Host
}

type quotaCore interface {
	signInWaits(agentID string) bool
	spendTree() limits.Tree
	// quotaReader gives a process of the agent that can be asked, and what to call after.
	quotaReader(ctx context.Context, ag agent.Agent) (harness.QuotaReader, func(), error)
	// ready is false when the plugin stops before it is ready.
	ready() bool
}

func quotasPart(a *app) quotaDesk { return quotaDesk{usage: &a.usage, core: a, host: a.host} }

func (q quotaDesk) load(context.Context) error {
	q.usage.Providers = q.providers
	go pluginsdk.Every(q.host.Own("follow the account of Claude"), accountEvery, q.usage.FollowClaude)
	go q.firstRead()
	return nil
}

// firstRead makes the limits known when nobody has opened them: a client shows its way to them only then.
func (q quotaDesk) firstRead() {
	if !q.core.ready() {
		return
	}
	if err := q.usage.Refresh(q.host.Own("read the limits at the start"), q.sources()); err != nil {
		logError("read the limits at the start", err)
	}
}

// turnEnded reads the limits again after a turn of an agent that does not tell them with its replies.
func (q quotaDesk) turnEnded(agentID string) {
	if ag, ok := agent.Get(agentID); ok {
		if _, reads := ag.(agent.LimitReader); reads {
			go q.usage.Follow(q.host.Own("read the limits after a turn"), agentID, q.sources())
		}
	}
}

func (q quotaDesk) providers() []limits.Provider {
	var out []limits.Provider
	for _, ag := range agent.All() {
		_, reads := ag.(agent.LimitReader)
		if reads || agent.Can(ag).Usage {
			out = append(out, limits.Provider{ID: ag.ID(), SignedOut: q.core.signInWaits(ag.ID()), ByTurn: !reads})
		}
	}
	return out
}

func (q quotaDesk) refreshCommand(ctx context.Context, cmd pluginsdk.CommandRun, _ struct{}) (any, error) {
	if err := q.usage.Refresh(ctx, q.sources()); err != nil {
		return nil, fmt.Errorf("read the limits: %w", err)
	}
	return q.report(cmd), nil
}

func (q quotaDesk) sources() []limits.Source {
	var out []limits.Source
	for _, ag := range agent.All() {
		if _, ok := ag.(agent.LimitReader); !ok {
			continue
		}
		out = append(out, limits.Source{Provider: ag.ID(), Read: func(ctx context.Context) ([]harness.Quota, error) {
			reader, done, err := q.core.quotaReader(ctx, ag)
			if err != nil {
				return nil, err
			}
			defer done()
			return reader.Quotas(ctx)
		}})
	}
	return out
}

// report is empty for a guest, another admin and an agent: the subscription is the owner's.
func (q quotaDesk) report(cmd pluginsdk.CommandRun) limits.Report {
	if !readsAccounts(cmd) {
		return limits.NoReport()
	}
	return q.usage.Report(q.core.spendTree())
}

// observer is what a process of the agent tells by itself.
func (q quotaDesk) observer(agentID string) func([]harness.Quota) {
	return func(quotas []harness.Quota) { q.usage.Observe(agentID, quotas) }
}

// meter reads the use and the cost from the updates of a session. Only Claude puts them there.
func (q quotaDesk) meter(ag agent.Agent) func(agentSession, session string, update json.RawMessage) {
	if !agent.Can(ag).Usage {
		return nil
	}
	return q.usage.ObserveClaude
}

// copyMeter reads only the limit windows: its spend goes to its author through copyspend, which must not count twice.
func (q quotaDesk) copyMeter(body json.RawMessage) { q.usage.ObserveClaude("", "", body) }

func (a *app) ready() bool {
	select {
	case <-a.loaded:
		return true
	case <-a.quit:
		return false
	}
}

func (a *app) quotaReader(ctx context.Context, ag agent.Agent) (harness.QuotaReader, func(), error) {
	a.mu.Lock()
	for p := range a.live {
		if r, ok := p.conn.(harness.QuotaReader); ok && p.agent == ag.ID() && p.alive() && !p.signedOver() {
			a.mu.Unlock()
			return r, func() {}, nil
		}
	}
	a.mu.Unlock()
	ag, here := anyRoute(a.stateDir, ag)
	if !here {
		return nil, nil, limits.ErrNoSource
	}
	conn, done, err := a.sideConn(ctx, ag, a.stateDir, func(bool) {}, nil)
	if err != nil {
		return nil, nil, err
	}
	r, ok := conn.(harness.QuotaReader)
	if !ok {
		done()
		return nil, nil, limits.ErrNoSource
	}
	return r, done, nil
}

// anyRoute is the agent for a question that never installs it: it takes the Codex that is here, also the one of the other route.
func anyRoute(stateDir string, ag agent.Agent) (agent.Agent, bool) {
	ag = routed(ag, "")
	in, ok := ag.(agent.Installer)
	return ag, !ok || in.Installed(stateDir)
}

// sideConn starts a process of the agent with no session and no MCP server, in root. Without events nobody hears what it tells.
func (a *app) sideConn(ctx context.Context, ag agent.Agent, root string, installing func(bool), events harness.Events) (harness.Conn, func(), error) {
	l, err := launcherFor(ctx, a.stateDir, ag, "", root, nil, a.envDrop.droppedFor(ag), true, installing)
	if err != nil {
		return nil, nil, err
	}
	p, err := startProc(l, ag.ID(), root, func(p *agentProc, _ string) { a.groups.Remove(p.pgid) }, nil, events)
	if err != nil {
		return nil, nil, err
	}
	a.groups.Add(p.pgid)
	// An install can come before, and it takes longer.
	ctx, cancel := context.WithTimeout(ctx, attachTimeout)
	defer cancel()
	if err := p.initialize(ctx); err != nil {
		p.shutdown()
		return nil, nil, err
	}
	return p.conn, p.shutdown, nil
}
