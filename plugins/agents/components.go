package main

import (
	"context"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/internal/hub"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/editorcall"
)

func (a *app) wire() {
	a.editors = editorcall.New(a.host, func() {
		a.graphs.Redraw(context.Background())
		a.kickAll()
	})
	a.envDrop = envDrop{host: a.host, stateDir: a.stateDir}
	a.memory = memoryHooks{core: a, host: a.host, notes: a.notes}
	a.limitWait = limitWaits{core: a, usage: &a.usage, host: a.host}
	a.setupChecks = setupChecks{core: a, stateDir: a.stateDir, host: a.host, groups: a.groups, login: runtime.NewLoginWatch(&a.setupChecks, usageLimitPrefixes)}
	a.firstSteps = firstSteps{core: a, host: a.host}
	a.secretAsks = secretAsks{core: a, graphs: a.graphs, host: a.host}
	a.grants = hub.NewGrants(a.host)
	a.hubLog = hub.NewLog(a.host)
	a.hubFeed = hub.NewFeed(a.hubLog)
	a.nightShift = nightShift{core: a, quit: a.quit, host: a.host, self: a.self, stateDir: a.stateDir, notes: a.notes}
}

func setupPart(a *app) *setupChecks { return &a.setupChecks }

func limitPart(a *app) *limitWaits { return &a.limitWait }

func secretPart(a *app) *secretAsks { return &a.secretAsks }

func nightPart(a *app) *nightShift { return &a.nightShift }

func partCommand[C any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun) (any, error)) commandFunc {
	return func(a *app, ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
		return fn(part(a), ctx, cmd)
	}
}

func partArgs[C, T any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun, T) (any, error)) commandFunc {
	return withArgs(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, args T) (any, error) {
		return fn(part(a), ctx, cmd, args)
	})
}

func partSession[C any](part func(*app) C, fn func(C, context.Context, pluginsdk.CommandRun, *session) (any, error)) commandFunc {
	return withSession(func(a *app, ctx context.Context, cmd pluginsdk.CommandRun, s *session) (any, error) {
		return fn(part(a), ctx, cmd, s)
	})
}
