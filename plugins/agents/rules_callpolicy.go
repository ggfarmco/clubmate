package main

import (
	"fmt"
	"strings"

	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/internal/toolgate"
)

const (
	hookOffFormat  = "%s can't start here: its tool checks are off (%s). %s"
	hookOffLimits  = "Turn off Resource limits, or pick another agent."
	hookOffOther   = "Pick another agent."
	hookOffPassing = "%s doesn't show its tool calls to Clubmate: %s"

	claudeBash = "Bash("
	mcpTools   = "mcp__"
)

// policyFacts is what a policy is made of.
type policyFacts struct {
	gates []gateConfig
	// known is false when the gates could not be read, and placed when nobody knows the repo of the session.
	known, placed bool
	primary       string
	// reviewer checks a call or a landing, so no gate holds its own calls.
	reviewer bool
	denied   []string
	slots    bool
}

func policyOf(f policyFacts) callpolicy.Policy {
	p := callpolicy.Policy{Deny: deniedRules(f.denied), Slots: f.slots}
	if f.reviewer {
		return p
	}
	repos := toolGatedRepos(f.gates)
	p.AskAll = !f.known || !f.placed && len(repos) > 0
	p.Repo = f.primary
	for _, repo := range repos {
		if rules := toolRulesOf(f.gates, repo); len(rules) > 0 {
			if p.Rules == nil {
				p.Rules = map[string][]toolgate.Rule{}
			}
			p.Rules[repo] = rules
		}
	}
	return p
}

// deniedRules reads the names of a session's refused tools, which are in the words of Claude: Edit, mcp__server, Bash(git push:*).
func deniedRules(names []string) []toolgate.Rule {
	var out []toolgate.Rule
	for _, name := range names {
		command, isBash := strings.CutPrefix(name, claudeBash)
		switch {
		case isBash:
			command = strings.TrimSuffix(strings.TrimSuffix(command, ")"), ":*")
			out = append(out, toolgate.Rule{Tool: toolgate.Bash, How: toolgate.HowCommand, Text: strings.TrimSpace(strings.TrimSuffix(command, "*"))})
		case strings.HasPrefix(name, mcpTools) && !strings.Contains(name[len(mcpTools):], "__"):
			out = append(out, toolgate.Rule{Tool: name + "__*"})
		default:
			tool, _, _ := strings.Cut(name, "(")
			out = append(out, toolgate.Rule{Tool: tool})
		}
	}
	return out
}

// hookOffRefusal says why a session may not work with no hook, and what the user can do. It is empty when nothing would be lost.
func hookOffRefusal(label, why string, p callpolicy.Policy) string {
	if why == "" || !p.Limits() {
		return ""
	}
	exits := hookOffOther
	if p.OnlySlots() {
		exits = hookOffLimits
	}
	return fmt.Sprintf(hookOffFormat, label, strings.TrimSuffix(why, "."), exits)
}

// sameHits says if a held call still matches a gate, with all that the call does.
func sameHits(uses []toolgate.Use, g *gateConfig) bool {
	return g != nil && len(toolgate.HitsOf([]toolgate.Rule{{ID: g.ID, Tool: g.Tool, How: g.How, Text: g.Text}}, uses)) > 0
}
