package main

import (
	"context"

	"clubmate/plugins/agents/graphs"
)

// updateGate reads the facts, stores the changed gate in one write and only then acts on the held work. A failed write changes
// nothing.
func (a *app) updateGate(ctx context.Context, args gateUpdateArgs) error {
	var saved []gateConfig
	var g gateConfig
	var then gateEffects
	err := a.changeGate(ctx, args.ID, func(gates []gateConfig, i int) (_ []gateConfig, err error) {
		if g, then, err = changedGate(gates, i, args, readGateFacts(ctx, a.graphs, gates[i], args)); err != nil {
			return nil, err
		}
		gates[i] = g
		saved = gates
		return gates, nil
	})
	if err != nil {
		return err
	}
	if then.pinned {
		a.keepPinned(ctx, g)
		logError("forget the gate's test passes", a.graphs.DropGateChecks(ctx, g.ID))
	}
	if then.dropCarried {
		a.dropCarriedGates(g.ID)
	}
	if then.paused {
		a.regateHolds(ctx, saved, g.ID, byGatePaused)
	}
	if then.rematched {
		a.regateHolds(ctx, saved, g.ID, byGateChanged)
	}
	if then.trusted {
		a.trustedHolds(g.ID)
	}
	return nil
}

func readGateFacts(ctx context.Context, engine *graphs.Engine, g gateConfig, args gateUpdateArgs) gateGraphFacts {
	var facts gateGraphFacts
	name := args.graphOf(g)
	if name != g.Graph {
		if name == "" {
			return facts
		}
		if facts.pin = gatePin(ctx, engine, g.Repo, name, g.Point); facts.pin.err != nil {
			return facts
		}
	}
	if args.Graph != nil || args.Test != nil {
		facts.usesTest = engine.GateUsesTest(ctx, g.Repo, name)
	}
	if args.Trust != nil {
		hash, _, err := engine.GateGraph(ctx, g.Repo, name)
		facts.trust = gateGraph{hash: hash, builtin: hash == graphs.BuiltinHash(name), err: err}
		facts.landOnly = heldPoint(g.Point) && engine.LandOnly(ctx, g.Repo, name)
	}
	return facts
}

// gatePin reads the graph that a gate is about to run. A graph that the form didn't show, or that can't decide, is refused.
func gatePin(ctx context.Context, engine *graphs.Engine, repo, graph, point string) gateGraph {
	info, err := engine.GateGraphInfo(ctx, repo, graph)
	if shown, ok := ctx.Value(formPin{}).(formPin); ok && (err != nil || shown != (formPin{repo, graph, info.Hash})) {
		return gateGraph{err: errGateChanged}
	}
	switch {
	case err != nil:
		return gateGraph{err: err}
	case !info.Decides:
		return gateGraph{err: graphs.GateUndecided(graph)}
	case heldPoint(point) && info.Land:
		return gateGraph{err: graphs.LandOnlyGraph(graph)}
	}
	return gateGraph{hash: info.Hash, builtin: info.Hash == graphs.BuiltinHash(graph)}
}
