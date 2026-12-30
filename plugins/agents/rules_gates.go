package main

import (
	"strings"

	"clubmate/plugins/agents/graphs"
)

// gateGraph is one reading of the graph of a gate.
type gateGraph struct {
	hash    string
	builtin bool
	err     error
}

// gateGraphFacts is what the change of a gate must know about its graph. Only what the arguments ask for is read.
type gateGraphFacts struct {
	pin      gateGraph // the other graph that the change names
	trust    gateGraph // the graph of the gate as it is on the disk now
	usesTest bool
	landOnly bool
}

// gateEffects says what follows a change once it is stored.
type gateEffects struct {
	pinned      bool // the gate has another pin: its graph is kept, and earlier passes of its test don't count
	dropCarried bool
	paused      bool
	rematched   bool
	trusted     bool
}

// changedGate gives gate i with the change, and what follows it. It changes nothing in gates.
func changedGate(gates []gateConfig, i int, args gateUpdateArgs, facts gateGraphFacts) (gateConfig, gateEffects, error) {
	old := gates[i]
	next, err := args.rounds(old)
	if err != nil {
		return old, gateEffects{}, err
	}
	for _, match := range []func(gateConfig) (gateConfig, bool, error){args.into, args.toolCall, args.done} {
		g, set, err := match(next)
		if err == nil && set {
			err = sameMatch(gates, g)
		}
		if err != nil {
			return old, gateEffects{}, err
		}
		next = g
	}
	if next, err = args.graph(next, facts); err != nil {
		return old, gateEffects{}, err
	}
	return next, args.effects(old, next), nil
}

func (args gateUpdateArgs) rounds(g gateConfig) (gateConfig, error) {
	if args.Rounds != nil {
		if *args.Rounds < 1 {
			return g, errGateRounds
		}
		g.Rounds = *args.Rounds
	}
	if args.Paused != nil {
		g.Paused = *args.Paused
	}
	return g, nil
}

func (args gateUpdateArgs) into(g gateConfig) (_ gateConfig, set bool, err error) {
	switch {
	case args.Into == nil:
		return g, false, nil
	case g.Point == gatePointTool:
		return g, false, errGateToolMatch
	case g.Point != gatePointLand:
		return g, false, errGateTurnInto
	}
	g.Into = *args.Into
	return g, true, validInto(g.Into)
}

func (args gateUpdateArgs) toolCall(g gateConfig) (_ gateConfig, set bool, err error) {
	switch {
	case args.Tool == nil && args.How == nil && args.Text == nil:
		return g, false, nil
	case g.Point != gatePointTool:
		return g, false, errGateToolOnly
	case args.Tool != nil && strings.TrimSpace(*args.Tool) == "":
		return g, false, errGateTool
	}
	tool, how, text := given(args.Tool, g.Tool), given(args.How, g.How), given(args.Text, g.Text)
	if args.How == nil {
		how = toolHowAfter(strings.TrimSpace(tool), how)
	}
	m, err := toolMatch(tool, how, text)
	g.Tool, g.How, g.Text = m.Tool, m.How, m.Text
	return g, true, err
}

func (args gateUpdateArgs) done(g gateConfig) (_ gateConfig, set bool, err error) {
	switch {
	case args.Sessions == nil && args.Wrote == nil:
		return g, false, nil
	case g.Point == gatePointTool:
		return g, false, errGateToolMatch
	case g.Point != gatePointTurn:
		return g, false, errGateLandOnly
	}
	g.Sessions, g.Wrote, err = doneMatch(given(args.Sessions, g.Sessions), given(args.Wrote, g.Wrote))
	return g, true, err
}

// graph sets the graph, its test and the trust in it.
func (args gateUpdateArgs) graph(g gateConfig, facts gateGraphFacts) (gateConfig, error) {
	name := args.graphOf(g)
	switch {
	case args.Graph != nil && name == "":
		return g, errGateGraph
	case name != g.Graph && facts.pin.err != nil:
		return g, facts.pin.err
	case name != g.Graph:
		g.Graph, g.Pin, g.PinBuiltin = name, facts.pin.hash, facts.pin.builtin
	}
	if args.Test != nil {
		test, err := gateTest(g.Point, *args.Test)
		if err != nil {
			return g, err
		}
		g.Test = test
	}
	if (args.Test != nil || args.Graph != nil) && g.Test == "" && facts.usesTest {
		return g, graphs.ErrGateNoTest
	}
	if args.Trust == nil {
		return g, nil
	}
	switch {
	case facts.trust.err != nil:
		return g, facts.trust.err
	case *args.Trust != facts.trust.hash:
		return g, errTrustStale
	case facts.landOnly:
		return g, graphs.LandOnlyGraph(g.Graph)
	}
	g.Pin, g.PinBuiltin = facts.trust.hash, facts.trust.builtin
	return g, nil
}

// graphOf names the graph that the gate has after the change.
func (args gateUpdateArgs) graphOf(g gateConfig) string {
	if args.Graph == nil {
		return g.Graph
	}
	return strings.TrimSpace(*args.Graph)
}

func (args gateUpdateArgs) effects(old, next gateConfig) gateEffects {
	return gateEffects{
		pinned:      args.Trust != nil || next.Graph != old.Graph,
		dropCarried: next.Paused && !old.Paused,
		paused:      args.Paused != nil && *args.Paused,
		rematched:   args.Sessions != nil || args.Wrote != nil || args.Tool != nil || args.How != nil || args.Text != nil,
		trusted:     args.Trust != nil || args.Graph != nil,
	}
}

func given[T any](v *T, or T) T {
	if v == nil {
		return or
	}
	return *v
}
