package agentpick

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentcall"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/automation"
)

const (
	Command      = cmdid.AgentsModels
	agentsNew    = cmdid.AgentsNew
	Action       = "agentPick"
	DraftAction  = "agentDraft"
	controlPart  = "/agent"
	panelPart    = "panel"
	resetPart    = "reset"
	defaultWord  = "Default"
	defaultValue = "default"
	ownerAgent   = "The owner's agent"
	unnamedAgent = "Default agent"
	blockedWord  = "can't run here"
)

type Option struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Short string `json:"short,omitempty"`
}

type Agent struct {
	Agent        string        `json:"agent"`
	Label        string        `json:"label"`
	State        string        `json:"state"`
	Word         string        `json:"word,omitempty"`
	Failure      string        `json:"failure,omitempty"`
	Default      bool          `json:"isDefault,omitempty"`
	Blocked      string        `json:"blocked,omitempty"`
	Models       []Option      `json:"models"`
	Efforts      []Option      `json:"efforts"`
	Modes        []Option      `json:"modes"`
	DefaultModel string        `json:"default"`
	Can          agentsapi.Can `json:"can"`
}

type Catalog struct {
	Agents []Agent `json:"agents"`
}

type Pick struct {
	Agent  string `json:"agent,omitempty"`
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

type Call func(ctx context.Context, args json.RawMessage) (json.RawMessage, error)

var errNoPick = errors.New("no agent picked")

func Load(ctx context.Context, workspace, owner string, workspaces func(context.Context) ([]pluginsdk.Workspace, error), sessions func(context.Context, string) ([]agentsapi.Session, error), run func(context.Context, automation.CommandRequest) (json.RawMessage, error)) (Catalog, error) {
	var root string
	if all, err := workspaces(ctx); err == nil {
		root = Root(all, workspace)
	}
	cat, err := Fetch(ctx, func(ctx context.Context, args json.RawMessage) (json.RawMessage, error) {
		return run(ctx, automation.CommandRequest{ID: Command, WorkspaceID: workspace, Args: args})
	}, root, agentsapi.ModelsForJob)
	if owner == "" {
		return cat, err
	}
	all, listErr := sessions(ctx, workspace)
	return cat.StartedBy(owner, all), errors.Join(err, listErr)
}

func Fetch(ctx context.Context, call Call, root, starts string) (Catalog, error) {
	fields := map[string]string{"root": root}
	if starts != "" {
		fields["for"] = starts
	}
	args, err := json.Marshal(fields)
	if err != nil {
		return Catalog{}, err
	}
	raw, err := call(ctx, args)
	if err != nil {
		return Catalog{}, fmt.Errorf("%s: %w", Command, err)
	}
	var c Catalog
	if err := json.Unmarshal(raw, &c); err != nil {
		return Catalog{}, fmt.Errorf("%s: %w", Command, err)
	}
	return c, nil
}

func FromArgs(args json.RawMessage) Pick {
	var p Pick
	_ = json.Unmarshal(args, &p)
	return p
}

func (p Pick) Apply(fields map[string]any) {
	for key, value := range map[string]string{"agent": p.Agent, "model": p.Model, "effort": p.Effort} {
		if value == "" {
			delete(fields, key)
			continue
		}
		fields[key] = value
	}
}

func (c Catalog) Agent(id string) Agent {
	for _, a := range c.Agents {
		if a.Agent == id || id == "" && a.Default {
			return a
		}
	}
	if id == "" && len(c.Agents) > 0 {
		return c.Agents[0]
	}
	return Agent{Agent: id, Label: cmp.Or(automation.Capitalize(id), unnamedAgent)}
}

// Refusal says why the agent may not do an action. An empty action asks only if the agent exists.
// A catalog that could not be read refuses nothing: agents.new checks again.
func (c Catalog) Refusal(agent, action string) string {
	if agent == "" || len(c.Agents) == 0 {
		return ""
	}
	for _, a := range c.Agents {
		if a.Agent == agent {
			return a.Can.Actions[action].Text
		}
	}
	return fmt.Sprintf("unknown agent %q", agent)
}

func (c Catalog) StartedBy(owner string, sessions []agentsapi.Session) Catalog {
	s, known := agentcall.Find(sessions, owner)
	starts := s.Agent
	if known && starts == "" {
		return c
	}
	agents := slices.Clone(c.Agents)
	found := false
	for i := range agents {
		a := &agents[i]
		a.Default = known && a.Agent == starts
		found = found || a.Default
		if a.Word == defaultValue {
			a.Word = ""
		}
		if a.Default && a.Word == "" {
			a.Word = defaultValue
		}
	}
	if !found {
		a := Agent{Label: ownerAgent, Default: true}
		if known {
			a = Agent{Agent: starts, Label: automation.Capitalize(starts), Default: true}
		}
		agents = slices.Insert(agents, 0, a)
	}
	return Catalog{Agents: agents}
}

func (c Catalog) shown(agent string) string {
	if agent == "" && len(c.Agents) == 0 {
		return ""
	}
	return c.Agent(agent).Agent
}

func (p Pick) pinned(shown string) Pick {
	if p.Agent == "" && (p.Model != "" || p.Effort != "") {
		p.Agent = shown
	}
	return p
}

func (c Catalog) Words(p Pick) string {
	a := c.Agent(p.Agent)
	parts := []string{a.Label}
	model, effort := normal(p.Model), normal(p.Effort)
	if model == "" && effort == "" {
		return strings.Join(append(parts, defaultWord), " · ")
	}
	parts = append(parts, cmp.Or(label(a.Models, model), defaultWord))
	if effort != "" {
		parts = append(parts, label(a.Efforts, effort))
	}
	return strings.Join(parts, " · ")
}

func (c Catalog) ModelWords(p Pick) string {
	a := c.Agent(p.Agent)
	model, effort := normal(p.Model), normal(p.Effort)
	if model == "" && effort == "" {
		return ""
	}
	parts := []string{cmp.Or(label(a.Models, model), defaultWord)}
	if effort != "" {
		parts = append(parts, label(a.Efforts, effort))
	}
	return strings.Join(parts, " · ")
}

func label(opts []Option, value string) string {
	if value == "" {
		return ""
	}
	for _, o := range opts {
		if strings.EqualFold(o.Value, value) {
			return cmp.Or(o.Label, o.Value)
		}
	}
	return automation.Capitalize(value)
}

func normal(value string) string {
	if strings.EqualFold(value, defaultValue) {
		return ""
	}
	return value
}

func Target(nodeID string) (string, bool) {
	if owner, ok := strings.CutSuffix(nodeID, controlPart); ok {
		return owner, true
	}
	i := strings.LastIndex(nodeID, controlPart+"/")
	if i < 0 {
		return "", false
	}
	col, rest, ok := strings.Cut(nodeID[i+len(controlPart)+1:], "/")
	switch {
	case col == panelPart && !ok:
	case col == resetPart && ok && rest != "" && !strings.Contains(rest, "/"):
	case (col == "a" || col == "m" || col == "e") && ok && isIndex(rest):
	default:
		return "", false
	}
	return nodeID[:i], true
}

func isIndex(s string) bool {
	_, err := strconv.Atoi(s)
	return err == nil && s != "" && !strings.ContainsAny(s, "+-")
}

func Picked(nodeID string, value json.RawMessage) (Pick, error) {
	if i := strings.LastIndex(nodeID, controlPart+"/"+resetPart+"/"); i >= 0 {
		return Pick{Agent: nodeID[i+len(controlPart+"/"+resetPart+"/"):]}, nil
	}
	var text string
	if err := json.Unmarshal(value, &text); err != nil || text == "" {
		return Pick{}, errNoPick
	}
	var p Pick
	if err := json.Unmarshal([]byte(text), &p); err != nil {
		return Pick{}, fmt.Errorf("agent pick: %w", err)
	}
	return p, nil
}

type Panel struct {
	Owner  string
	Action string
	Refuse func(Agent) string
}

func Control(c Catalog, p Pick, panel Panel) sdui.Node {
	id := panel.Owner + controlPart
	button := sdui.WithAction(sdui.WithVariant(sdui.Button(id, c.Words(p)+" ⌄", ""), sdui.VariantSecondary), panel.Action)
	return sdui.WithPopover(button, form(id, c, p, panel))
}

func form(id string, c Catalog, p Pick, panel Panel) sdui.Node {
	picked := c.Agent(p.Agent)
	agents := c.Agents
	if len(agents) == 0 {
		agents = []Agent{picked}
	}
	radio := func(col string, i int, label string, on bool, next Pick) sdui.Node {
		return sdui.WithAction(sdui.Radio(id+"/"+col+"/"+strconv.Itoa(i), text(next), label, on), panel.Action)
	}
	agentCol := []sdui.Node{sdui.MutedText("Agent")}
	var reasons []string
	for i, a := range agents {
		why := a.Blocked
		if why == "" && panel.Refuse != nil {
			why = panel.Refuse(a)
		}
		word := a.Word
		if why != "" {
			word = blockedWord
			reasons = append(reasons, why)
		}
		r := radio("a", i, a.Label, a.Agent == picked.Agent, Pick{Agent: a.Agent})
		if why != "" {
			r = sdui.WithDisabled(r)
		}
		if word != "" {
			r.Children = []sdui.Node{sdui.MutedText(word)}
		}
		agentCol = append(agentCol, r)
	}
	model, effort := normal(p.Model), normal(p.Effort)
	shown := c.shown(p.Agent)
	modelCol := []sdui.Node{sdui.MutedText("Model")}
	for i, o := range withDefault(picked.Models) {
		modelCol = append(modelCol, radio("m", i, o.Label, normal(o.Value) == model, Pick{Agent: p.Agent, Model: normal(o.Value), Effort: effort}.pinned(shown)))
	}
	effortCol := []sdui.Node{sdui.MutedText("Effort")}
	for i, o := range withDefault(picked.Efforts) {
		effortCol = append(effortCol, radio("e", i, o.Label, normal(o.Value) == effort, Pick{Agent: p.Agent, Model: model, Effort: normal(o.Value)}.pinned(shown)))
	}
	note := "Models and efforts as " + picked.Label + " reported them in its latest session."
	if len(picked.Models) == 0 && len(picked.Efforts) == 0 {
		note = picked.Label + " hasn't run here yet, so it uses its own model and effort. Its list fills in after its first session."
	}
	rows := []sdui.Node{sdui.HStack(sdui.VStack(agentCol...), sdui.VStack(modelCol...), sdui.VStack(effortCol...)), sdui.MutedText(note)}
	if model != "" || effort != "" {
		reset := sdui.WithAction(sdui.WithVariant(sdui.Button(id+"/"+resetPart+"/"+picked.Agent, "Use "+picked.Label+"'s defaults", ""), sdui.VariantGhost), panel.Action)
		rows = append(rows, sdui.HStack(reset))
	}
	for _, why := range reasons {
		rows = append(rows, sdui.MutedText(why))
	}
	return sdui.Form(id+"/"+panelPart, rows...)
}

func withDefault(opts []Option) []Option {
	for _, o := range opts {
		if normal(o.Value) == "" {
			return opts
		}
	}
	return append([]Option{{Label: defaultWord}}, opts...)
}

func Root(workspaces []pluginsdk.Workspace, id string) string {
	for _, ws := range workspaces {
		if ws.ID != id {
			continue
		}
		for _, f := range ws.Folders {
			return f.Path
		}
	}
	return ""
}
