package main

import (
	"errors"
	"maps"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/plugins/agents/agent"
)

var (
	errQuietAgent = errors.New("the agent offers no mode in which it asks before each change, so it cannot run a night session of the Factory")
	errQuietMode  = errors.New("the mode of a night session of the Factory doesn't change")
)

func (r record) quiet() bool {
	return r.Card != nil && r.Card.Quiet
}

// ownToolsOnly closes the MCP servers, apps, web search and subagents that the user gave to the agent: they run with no request when a server calls its tool harmless.
func (r record) ownToolsOnly() bool {
	return r.quiet() || purposeOf(r) != agent.PurposeWork
}

func (r record) unlisted() bool {
	return r.Night != "" || r.quiet()
}

func (r record) confined() *agent.Night {
	switch {
	case r.Night != "":
		return &agent.Night{Tools: nightTools, MaxTurns: nightMaxTurns, Allow: r.Allow}
	case r.quiet():
		return &agent.Night{Tools: quietReads, Allow: quietAllow()}
	}
	return nil
}

func (r record) mcpEnv(env map[string]string) map[string]string {
	if !r.quiet() {
		return env
	}
	out := map[string]string{contract.MCPToolsEnv: strings.Join(quietTools, ",")}
	maps.Copy(out, env)
	return out
}
