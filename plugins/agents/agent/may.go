package agent

import "clubmate/plugins/internal/agentsapi"

// The codes of a Refusal.
const (
	RefusedGone        = "agentGone"
	RefusedUnsupported = "notSupported"
)

// Facts is what May knows of an agent.
type Facts struct {
	Label     string
	Gone      bool
	CallGates bool
	Slots     bool
	Asides    bool
	Reviews   bool
	Discusses bool
	// DayOnly is why the agent can't run at night although it can hold a discussion.
	DayOnly string
}

type need struct {
	met func(Facts) bool
	why string
}

func always(Facts) bool { return true }

func discusses(f Facts) bool { return f.Discusses }

var needs = map[string]need{
	agentsapi.ActionHandoff:   {met: always},
	agentsapi.ActionVoice:     {func(f Facts) bool { return f.CallGates }, " can't keep to the commands that voice allows yet"},
	agentsapi.ActionReview:    {func(f Facts) bool { return f.Reviews }, " can't review a landing yet"},
	agentsapi.ActionAside:     {func(f Facts) bool { return f.Asides }, " can't have asides yet"},
	agentsapi.ActionDiscuss:   {discusses, " can't hold a discussion"},
	agentsapi.ActionNight:     {discusses, " offers no mode in which it asks before each change, so it can't run at night"},
	agentsapi.ActionCallGates: {func(f Facts) bool { return f.CallGates }, " can't hold its tool calls for a gate yet"},
	agentsapi.ActionSlots:     {func(f Facts) bool { return f.Slots }, " doesn't wait for the resource limits yet"},
}

// May says why an agent may not do an action. The zero Refusal is a yes.
func May(f Facts, action string) agentsapi.Refusal {
	n, known := needs[action]
	switch {
	case !known:
		return agentsapi.Refusal{}
	case f.Gone:
		return agentsapi.Refusal{Code: RefusedGone, Text: GoneText(f.Label)}
	case !n.met(f):
		return agentsapi.Refusal{Code: RefusedUnsupported, Text: f.Label + n.why}
	case action == agentsapi.ActionNight && f.DayOnly != "":
		return agentsapi.Refusal{Code: RefusedUnsupported, Text: f.Label + f.DayOnly}
	}
	return agentsapi.Refusal{}
}

func FactsOf(a Agent) Facts {
	_, gone := a.(gone)
	_, gates := a.(CallGates)
	_, slots := a.(Slots)
	_, asides := a.(Asides)
	_, reviews := a.(Reviewer)
	_, discusses := a.(Discusser)
	f := Facts{Label: a.Label(), Gone: gone, CallGates: gates, Slots: slots, Asides: asides, Reviews: reviews, Discusses: discusses}
	if d, ok := a.(DayOnly); ok {
		f.DayOnly = d.NotAtNight()
	}
	return f
}

func refusals(f Facts) map[string]agentsapi.Refusal {
	var out map[string]agentsapi.Refusal
	for action := range needs {
		if r := May(f, action); r.Code != "" {
			if out == nil {
				out = map[string]agentsapi.Refusal{}
			}
			out[action] = r
		}
	}
	return out
}
