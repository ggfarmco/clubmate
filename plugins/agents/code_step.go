package main

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actOpenGraphs = "openGraphs"
	stepNote      = "It starts on its own when the graph reaches it. You can write here once it has run."
	stepNoteAfter = "It starts on its own when %s, and gets %s result. You can write here once it has run."

	onDone     = "done"
	onError    = "error"
	onAsks     = "asks"
	onOutcome  = "outcome"
	openGraphs = "Open run"
	newChat    = "New chat"
)

var (
	afterVerbs = map[string]string{
		onDone:  "finishes its turn",
		onError: "stops with an error",
		onAsks:  "asks a question",
	}
	stepStates = map[string]struct{ label, tone string }{
		statusWaiting: {needsYouBadge, "warning"},
		statusRunning: {"running", ""},
		statusDone:    {"done", ""},
		statusIdle:    {"not started", ""},
		statusError:   {"failed", "danger"},
		statusClosed:  {"closed", ""},
	}
)

func unstartedStep(sc screen) bool {
	return sc.View.Session.Run != nil && startable(sc)
}

func stepView(sc screen, recs []*record) sdui.Node {
	rec := sc.View.Session
	sid := rec.ID
	nodes := []sdui.Node{sdui.VStack(
		sdui.Icon(graphIcon),
		sdui.Node{Type: "text", Props: map[string]any{"text": nodeLabel(rec) + " is a step of " + stepGraph(rec), "style": "title"}},
		sdui.MutedText(stepNoteFor(rec.Run.After)),
	)}
	steps := recordValues(slices.DeleteFunc(slices.Clone(recs), func(r *record) bool { return runID(*r) != rec.Run.ID }))
	slices.SortStableFunc(steps, startedFirst)
	for _, step := range steps {
		state := cmp.Or(stepStates[step.Status], stepStates[statusIdle])
		label := state.label
		if roles, _ := afterByRole(step.Run.After); step.Status == statusIdle && len(roles) > 0 {
			label += " · runs after " + joinOr(roles)
		}
		glyph, value := sdui.Icon(cmp.Or(statusIcons[step.Status], statusIcons[statusIdle])), sdui.MutedText(label)
		if tone := statusTones[step.Status]; tone != "" {
			glyph = sdui.WithTone(glyph, tone)
		}
		if state.tone != "" {
			value = sdui.WithTone(sdui.Text(label), state.tone)
		}
		nodes = append(nodes, sdui.HStack(sdui.MutedText(nodeLabel(step)), glyph, value))
	}
	open := sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+actOpenGraphs, openGraphs, ""), actOpenGraphs), "secondary")
	chat := sdui.WithVariant(sdui.WithAction(sdui.Button(chatNewNode+"/step", newChat, ""), actChatNew), "ghost")
	if sc.Live != nil {
		chat = sdui.Spacer()
	}
	nodes = append(nodes, sdui.HStack(open, chat))
	return sdui.CenteredTranscript(sid+"/transcript", nodes...)
}

func stepComposer(sc screen) sdui.Node {
	rec := sc.View.Session
	return sdui.Composer(sc.Composer, sdui.ComposerProps{
		Placeholder: nodeLabel(rec) + " runs as part of " + stepGraph(rec),
		Agent:       agentLabel(rec.Agent),
		Modes:       modeOptions(sc.View),
		ModesRight:  contract.RightAdmin,
		Mode:        rec.Mode,
		Disabled:    true,
	})
}

func stepGraph(rec record) string {
	return cmp.Or(rec.Run.Title, graphRun)
}

func stepNoteFor(after []agentsapi.RunAfter) string {
	roles, verbs := afterByRole(after)
	if len(roles) == 0 {
		return stepNote
	}
	whens := make([]string, 0, len(roles))
	for _, role := range roles {
		whens = append(whens, role+" "+joinOr(verbs[role]))
	}
	whose := "their"
	if len(roles) == 1 {
		whose = roles[0] + "'s"
	}
	return fmt.Sprintf(stepNoteAfter, joinOr(whens), whose)
}

func afterByRole(after []agentsapi.RunAfter) ([]string, map[string][]string) {
	var roles []string
	verbs := map[string][]string{}
	for _, a := range after {
		verb := cmp.Or(afterVerbs[a.On], afterVerbs[onDone])
		if a.On == onOutcome {
			verb = "says " + a.Outcome
		}
		if _, ok := verbs[a.Role]; !ok {
			roles = append(roles, a.Role)
		}
		verbs[a.Role] = append(verbs[a.Role], verb)
	}
	return roles, verbs
}

func joinOr(parts []string) string {
	return strings.Join(parts, " or ")
}
