package codex

import (
	"cmp"
	"encoding/json"
	"slices"
	"strings"

	"clubmate/pkg/texts"
	"clubmate/plugins/agents/harness"
)

const (
	optionModel  = "model"
	optionEffort = "reasoning_effort"
	// optionCollaboration is the id and the category.
	optionCollaboration = "collaboration_mode"

	collaborateDefault = "default"
	collaboratePlan    = "plan"
)

// options are the choices of a session. The ids are those of codex-acp, which the saved choices name.
func (t *thread) options(models []model) []harness.ConfigOption {
	current, effort := t.model, t.effort
	m := harness.ConfigOption{ID: optionModel, Name: "Model", Description: "Model Codex uses for the session", Category: harness.CategoryModel, Type: harness.ConfigSelect, CurrentValue: quoted(current)}
	known, listed := findModel(models, current)
	if !listed && current != "" {
		m.Options = append(m.Options, harness.ConfigChoice{Value: current, Name: modelName(current)})
	}
	for _, x := range models {
		if !x.Hidden || x.ID == current {
			m.Options = append(m.Options, harness.ConfigChoice{Value: x.ID, Name: modelName(cmp.Or(x.DisplayName, x.ID)), Description: x.Description})
		}
	}
	out := []harness.ConfigOption{m}
	e := harness.ConfigOption{ID: optionEffort, Name: "Reasoning effort", Description: "How much reasoning effort the model should use", Category: harness.CategoryThoughtLevel, Type: harness.ConfigSelect, CurrentValue: quoted(effort)}
	for _, x := range known.Efforts {
		e.Options = append(e.Options, harness.ConfigChoice{Value: x.Effort, Name: texts.Upper(x.Effort), Description: x.Description})
	}
	if len(e.Options) == 0 && effort != "" {
		e.Options = []harness.ConfigChoice{{Value: effort, Name: texts.Upper(effort)}}
	}
	if len(e.Options) > 0 {
		out = append(out, e)
	}
	if t.alone {
		// Nobody can end the plan mode of a session that nobody watches.
		return out
	}
	return append(out, harness.ConfigOption{ID: optionCollaboration, Name: "Collaboration mode", Description: "How Codex collaborates for subsequent turns", Category: optionCollaboration, Type: harness.ConfigSelect, CurrentValue: quoted(t.collaborates()), Options: []harness.ConfigChoice{
		{Value: collaborateDefault, Name: "Default"},
		{Value: collaboratePlan, Name: "Plan", Description: "Plan before making changes"},
	}})
}

func (t *thread) collaborates() string { return cmp.Or(t.collab, collaborateDefault) }

// collaboration is what Codex takes for the mode of the thread. It names the model and the effort too, and would drop an effort that is not there.
func (t *thread) collaboration() *collaboration {
	out := &collaboration{Mode: t.collaborates(), Settings: collaborationSettings{Model: t.model}}
	if t.effort != "" {
		out.Settings.Effort = &t.effort
	}
	return out
}

func findModel(models []model, id string) (model, bool) {
	i := slices.IndexFunc(models, func(m model) bool { return m.ID == id || m.Model == id })
	if i < 0 {
		return model{}, false
	}
	return models[i], true
}

// effortFor keeps the effort when the model has it.
func effortFor(models []model, id, want string) string {
	m, ok := findModel(models, id)
	if !ok || slices.ContainsFunc(m.Efforts, func(e effort) bool { return e.Effort == want }) {
		return want
	}
	return m.DefaultEffort
}

func quoted(s string) json.RawMessage {
	raw, _ := json.Marshal(s)
	return raw
}

// modelName is "6.3 Astra" for gpt-6.3-astra.
func modelName(id string) string {
	id = strings.TrimPrefix(strings.ToLower(id), "gpt-")
	parts := strings.FieldsFunc(id, func(r rune) bool { return r == '-' || r == '/' || r == ' ' })
	for i, p := range parts {
		parts[i] = texts.Upper(p)
	}
	return strings.Join(parts, " ")
}
