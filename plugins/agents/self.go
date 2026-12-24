package main

import (
	"context"
	"fmt"
	"os"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/selfrepo"
)

const (
	selfTimeout = selfrepo.Timeout

	selfPluginType   = "local"
	selfKey          = "self.enabled"
	selfEnabledID    = "self-enabled"
	selfResetID      = "self-reset"
	selfHint         = "Once a day Claude reads all your sessions and may change its prompt and skills without asking. Uses your Claude limit."
	selfResetConfirm = "Empty the agent's prompt and skills? Memory stays."
)

type selfParts = agent.SelfParts

type selfChange = selfrepo.Change

type applied = selfrepo.Applied

func (a *app) selfFor(ctx context.Context, rec record) selfParts {
	if rec.restricted() || rec.isAside() || rec.quiet() || !a.selfEnabled(ctx) {
		return selfParts{}
	}
	return a.self.Parts()
}

func (a *app) selfEnabled(ctx context.Context) bool {
	var on bool
	if found, err := a.host.StorageGet(ctx, selfKey, &on); err != nil || !found {
		return false
	}
	return on
}

func (a *app) setSelfEnabled(ctx context.Context, on bool) error {
	if err := a.host.StorageSet(ctx, selfKey, on); err != nil {
		return err
	}
	if !on {
		a.nightShift.stopNight()
	}
	a.refreshSettings(ctx)
	return nil
}

func (a *app) resetSelf(ctx context.Context) error {
	err := a.self.Reset(ctx)
	a.refreshSettings(ctx)
	return err
}

func (a *app) ensureSelf(ctx context.Context) {
	ctx, cancel := context.WithTimeout(ctx, selfTimeout)
	defer cancel()
	if err := a.self.Ensure(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "agents: self repo:", err)
	}
}
