package agentpick

import (
	"cmp"
	"errors"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	fieldAgent  = "agent"
	fieldModel  = "model"
	fieldEffort = "effort"
	fieldShown  = "agentShown"
)

func FormValue(c Catalog) map[string]any {
	return map[string]any{fieldShown: c.shown("")}
}

func FormRows(c Catalog, p Pick) []sdui.Node {
	picked := cmp.Or(p.Agent, defaultValue)
	starts := c.Agent("").Label
	if starts == ownerAgent {
		starts = "the owner's agent"
	}
	agents := []sdui.Option{{Value: defaultValue, Label: defaultWord + " (" + starts + ")"}}
	details := []Agent{c.Agent("")}
	var reasons []sdui.Node
	add := func(a Agent) {
		agents, details = append(agents, sdui.Option{Value: a.Agent, Label: a.Label}), append(details, a)
	}
	for _, a := range c.Agents {
		if a.Blocked != "" {
			reasons = append(reasons, sdui.MutedText(a.Blocked))
		}
		if a.Agent != "" && (a.Blocked == "" || a.Agent == picked) {
			add(a)
		}
	}
	if !slices.ContainsFunc(agents, func(o sdui.Option) bool { return o.Value == picked }) {
		add(c.Agent(picked))
	}
	rows := []sdui.Node{sdui.HStack(sdui.MutedText("Agent"), sdui.Select(fieldAgent, agents, picked))}
	for i, a := range details {
		id := agents[i].Value
		model, effort := "", ""
		if id == picked {
			model, effort = p.Model, p.Effort
		}
		row := sdui.HStack(
			sdui.MutedText("Model"), sdui.Select(fieldModel+"."+id, formOptions(a.Models, model), cmp.Or(normal(model), defaultValue)),
			sdui.MutedText("Effort"), sdui.Select(fieldEffort+"."+id, formOptions(a.Efforts, effort), cmp.Or(normal(effort), defaultValue)),
		)
		row.ShowIf = sdui.Expr("field('" + fieldAgent + "') == '" + strings.ReplaceAll(id, "'", "") + "'")
		rows = append(rows, row)
	}
	return append(rows, reasons...)
}

func FormPick(values map[string]string, was Pick) (Pick, error) {
	agent := values[fieldAgent]
	model, hasModel := values[fieldModel+"."+agent]
	effort, hasEffort := values[fieldEffort+"."+agent]
	shown, hasShown := values[fieldShown]
	if agent == "" || !hasModel || !hasEffort || !hasShown {
		return Pick{}, errors.New("invalid_params: the form has no agent, model or effort")
	}
	pick := Pick{Agent: normal(agent), Model: normal(model), Effort: normal(effort)}
	if pick == (Pick{Agent: normal(was.Agent), Model: normal(was.Model), Effort: normal(was.Effort)}) {
		return was, nil
	}
	return pick.pinned(shown), nil
}

func formOptions(opts []Option, current string) []sdui.Option {
	out := []sdui.Option{{Value: defaultValue, Label: defaultWord}}
	for _, o := range opts {
		if normal(o.Value) == "" {
			out[0].Label = cmp.Or(o.Label, defaultWord)
			continue
		}
		out = append(out, sdui.Option{Value: o.Value, Label: cmp.Or(o.Label, o.Value)})
	}
	if current = normal(current); current != "" && !slices.ContainsFunc(out, func(o sdui.Option) bool { return o.Value == current }) {
		out = append(out, sdui.Option{Value: current, Label: label(opts, current)})
	}
	return out
}
