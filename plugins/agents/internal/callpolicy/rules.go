package callpolicy

import "clubmate/plugins/internal/toolgate"

// Step is what the hook does with a call.
type Step int

const (
	Pass Step = iota
	// Refuse needs no core: the session may never make the call.
	Refuse
	// AskGate asks the core and lets nothing through without its yes.
	AskGate
	// AskSlot asks the core only for a place in the queue of heavy commands. With no answer the call runs, as with Claude.
	AskSlot
)

// Decide reads the policy for one call. Place is the repo of the call's folder, or empty.
func (p Policy) Decide(uses []toolgate.Use, place string) (Step, toolgate.Rule) {
	if len(uses) == 0 {
		return AskGate, toolgate.Rule{}
	}
	if hits := toolgate.HitsOf(p.Deny, uses); len(hits) > 0 {
		return Refuse, hits[0].Rule
	}
	if p.AskAll || p.gated(uses, p.Repo) || place != p.Repo && p.gated(uses, place) {
		return AskGate, toolgate.Rule{}
	}
	for _, u := range uses {
		if p.Slots && u.Tool == toolgate.Bash {
			return AskSlot, toolgate.Rule{}
		}
	}
	return Pass, toolgate.Rule{}
}

func (p Policy) gated(uses []toolgate.Use, repo string) bool {
	return repo != "" && len(toolgate.HitsOf(p.Rules[repo], uses)) > 0
}

// Elsewhere says that the rules of the call's folder ask, and not only those of the session's own repo.
func (p Policy) Elsewhere(uses []toolgate.Use, place string) bool {
	return place != "" && place != p.Repo && p.gated(uses, place)
}
