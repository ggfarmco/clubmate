package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/graphs"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/roles"
	"clubmate/plugins/agents/internal/runtime"
	"clubmate/plugins/internal/agentsapi"
)

var errRole = errors.New("invalid_params: unknown role")

// roleDesk answers who does each kind of work.
type roleDesk struct {
	book    *roles.Book
	catalog *catalog
	host    *pluginsdk.Host
	parts   agent.TextParts
	core    roleCore
	// claudeNeeded checks Claude when an earlier check left it out.
	claudeNeeded func()
}

type roleCore interface {
	pick() string
	setPick(ctx context.Context, agentID string) error
	agentsChanged()
	factsNow(agentID string) runtime.AgentFacts
}

func rolesPart(a *app) roleDesk {
	serve := func(ctx context.Context, do func(ctx context.Context, c harness.Conn) error) error {
		return serveCodex(ctx, a.stateDir, a.codexService, do)
	}
	return roleDesk{book: a.roles, catalog: a.catalog, host: a.host, core: a, claudeNeeded: a.setupChecks.claudeNeeded, parts: agent.TextParts{CLI: &a.setupChecks.claude, Serve: serve}}
}

func (r roleDesk) load(ctx context.Context) error {
	return r.book.Load(ctx, r.host, func() (roles.Saved, error) {
		worked, err := r.claudeWorked(ctx)
		if err != nil || !worked {
			return roles.Saved{}, err
		}
		return rolesBefore(r.core.pick(), func(role roles.Role) roles.Choice {
			return rolePick(roles.Choice{Agent: agentsapi.LegacyAgent}, "", autoModel(role))
		}), nil
	})
}

// claudeWorked looks at the sessions only when no session has told the models of Claude.
func (r roleDesk) claudeWorked(ctx context.Context) (bool, error) {
	if _, ran := r.catalog.get(agentsapi.LegacyAgent); ran {
		return true, nil
	}
	recs, err := loadRecords(ctx, r.host)
	return slices.ContainsFunc(recs, func(rec record) bool { return agentOf(rec).ID() == agentsapi.LegacyAgent }), err
}

// claudeUse adds what the roles and the sessions know. A failed read counts as work of Claude.
func (r roleDesk) claudeUse(ctx context.Context, f runtime.ClaudeFacts) runtime.ClaudeUse {
	worked, err := r.claudeWorked(ctx)
	f.Worked = worked || err != nil
	f.Needed = f.Worked
	for _, role := range roles.All {
		f.Named = f.Named || r.book.Of(role).Agent == agentsapi.LegacyAgent
		f.Needed = f.Needed || r.now(role).Agent == agentsapi.LegacyAgent
	}
	return f.Use()
}

func autoModel(role roles.Role) modelFor {
	return func(agentID string) (string, string) {
		if m, ok := agentByID(agentID).(agent.RoleModeler); ok {
			return m.RoleModel(role)
		}
		return "", ""
	}
}

// now is who does a role at this moment.
func (r roleDesk) now(role roles.Role) roles.Choice {
	main, chosen := r.core.pick(), r.book.Of(role)
	if role == roles.Main && chosen.Agent != main {
		// The main agent moved, and the model was of the last one.
		chosen = roles.Choice{}
	}
	return rolePick(chosen, main, autoModel(role))
}

// nowFor is who does a role on the words of a session. With Auto it is the agent of the session, so that they go to no provider that nobody picked.
func (r roleDesk) nowFor(role roles.Role, sessionAgent string) roles.Choice {
	return rolePick(r.book.Of(role), sessionAgent, autoModel(role))
}

// jobs is the agent of the work that names none and that no session starts.
func (r roleDesk) jobs() string { return r.book.Jobs(r.core.pick()) }

// step is who does a step of a graph, and the model that the step named and does not get.
func (r roleDesk) step(role roles.Role, step roles.Choice) (roles.Choice, string) {
	by := r.now(role)
	if jobs := r.jobs(); role == roles.Main && by.Agent != jobs {
		by = rolePick(roles.Choice{Agent: jobs}, "", autoModel(role))
	}
	cat, known := r.catalog.get(by.Agent)
	return stepAgent(step, by, cat, known && len(cat.Models) > 0)
}

// starts gives a new session of the user the model of the main role, when they named none.
func (r roleDesk) starts(byUser bool, agentID, model, effort string) (string, string) {
	if main := r.now(roles.Main); byUser && model == "" && effort == "" && agentID == main.Agent {
		return main.Model, main.Effort
	}
	return model, effort
}

func (r roleDesk) graphStep(n graphs.StepAgent) (runs graphs.StepAgent, asked string) {
	by, asked := r.step(roles.Main, roles.Choice{Agent: n.Agent, Model: n.Model, Effort: n.Effort})
	return graphs.StepAgent{Agent: by.Agent, Model: by.Model, Effort: by.Effort}, asked
}

// reviewer refuses an agent that can't review, since another agent would send the change to a provider that nobody picked.
func (r roleDesk) reviewer(n graphs.GateNode) (runs roles.Choice, asked string, err error) {
	runs, asked = r.step(roles.Review, roles.Choice{Agent: n.Agent, Model: n.Model, Effort: n.Effort})
	if why := refusalOf(roles.Review, agentByID(runs.Agent)); why != "" {
		return runs, "", errors.New(why)
	}
	return runs, asked, nil
}

// reviewRuns names the real agent and model of each reviewer whose model is not the one that its node names.
func (r roleDesk) reviewRuns(nodes []graphs.GateNodeInfo) map[string]string {
	out := map[string]string{}
	for _, n := range nodes {
		var node graphs.Node
		if n.Step || json.Unmarshal([]byte(n.Other), &node) != nil {
			continue
		}
		if runs, asked := r.step(roles.Review, roles.Choice{Agent: node.Agent, Model: n.Model, Effort: n.Effort}); asked != "" {
			out[n.ID] = strings.Join(nonEmpty(agentLabel(runs.Agent), r.modelLabel(runs)), " · ")
		}
	}
	return out
}

type roleRow struct {
	Role roles.Role `json:"role"`
	// Choice is what is stored. Now is what the empty fields of it mean.
	roles.Choice
	Now    roleNow     `json:"now"`
	Agents []roleAgent `json:"agents"`
}

type roleNow struct {
	Agent      string `json:"agent"`
	Label      string `json:"label"`
	Model      string `json:"model,omitempty"`
	ModelLabel string `json:"modelLabel,omitempty"`
	Effort     string `json:"effort,omitempty"`
	Why        string `json:"why,omitempty"`
	// Unready is what the agent lacks at the moment, after its name.
	Unready string `json:"unready,omitempty"`
}

// roleAgent is an agent for the picker of a role. With a Why it can't do the role.
type roleAgent struct {
	Agent string `json:"agent"`
	Label string `json:"label"`
	Why   string `json:"why,omitempty"`
}

type rolesReply struct {
	Roles []roleRow `json:"roles"`
}

func (r roleDesk) listCommand(context.Context, pluginsdk.CommandRun, struct{}) (any, error) {
	return r.list(), nil
}

func (r roleDesk) list() rolesReply {
	var out rolesReply
	for _, role := range roles.All {
		out.Roles = append(out.Roles, r.row(role))
	}
	return out
}

func (r roleDesk) row(role roles.Role) roleRow {
	now := r.now(role)
	row := roleRow{Role: role, Choice: r.book.Of(role), Now: roleNow{Agent: now.Agent, Label: agentLabel(now.Agent), Model: now.Model, ModelLabel: r.modelLabel(now), Effort: now.Effort, Why: refusalOf(role, agentByID(now.Agent)), Unready: r.unready(role, now.Agent)}}
	if role == roles.Main {
		row.Choice = roles.Choice{Agent: now.Agent, Model: now.Model, Effort: now.Effort}
	}
	for _, ag := range agent.All() {
		row.Agents = append(row.Agents, roleAgent{Agent: ag.ID(), Label: ag.Label(), Why: refusalOf(role, ag)})
	}
	return row
}

func (r roleDesk) unready(role roles.Role, agentID string) string {
	// A session installs its agent, and a short text never does.
	installs := !role.Short()
	if t, ok := agentByID(agentID).(agent.TextReady); ok && !installs {
		installs = t.TextsReady(r.parts)
	}
	return unready(r.core.factsNow(agentID).State(), installs)
}

// tell lets the other plugins read the roles again when a role, its agent or the state of the agent moved.
func (r roleDesk) tell(ctx context.Context) error {
	raw, err := json.Marshal(r.list())
	if err != nil || !r.book.News(string(raw)) {
		return err
	}
	_, err = r.host.Publish(ctx, agentsapi.TopicRoles, nil)
	return err
}

func refusalOf(role roles.Role, ag agent.Agent) string {
	_, texts := ag.(agent.TextMaker)
	return roleRefusal(role, agent.FactsOf(ag), texts)
}

func (r roleDesk) modelLabel(c roles.Choice) string {
	cat, _ := r.catalog.get(c.Agent)
	if i := slices.IndexFunc(cat.Models, func(o agentsapi.Option) bool { return o.Value == c.Model }); i >= 0 {
		return cat.Models[i].Label
	}
	if n, ok := agentByID(c.Agent).(agent.ModelNamer); ok {
		return cmp.Or(n.ModelName(c.Model), c.Model)
	}
	return c.Model
}

type roleSetArgs struct {
	Role roles.Role `json:"role"`
	// The fields of roles.Choice that a caller may set.
	Agent  string `json:"agent"`
	Model  string `json:"model"`
	Effort string `json:"effort"`
}

func (r roleDesk) setCommand(ctx context.Context, cmd pluginsdk.CommandRun, args roleSetArgs) (any, error) {
	if !cmd.IsPerson() {
		return nil, errSettingUser
	}
	if err := r.set(ctx, args.Role, roles.Choice{Agent: args.Agent, Model: args.Model, Effort: args.Effort}); err != nil {
		return nil, err
	}
	return r.list(), nil
}

func (r roleDesk) set(ctx context.Context, role roles.Role, c roles.Choice) error {
	if !role.Known() {
		return errRole
	}
	if c.Agent != "" {
		ag, ok := agent.Get(c.Agent)
		if !ok {
			return agent.Unknown(c.Agent)
		}
		if why := refusalOf(role, ag); why != "" {
			return errors.New(why)
		}
	}
	auto, _ := autoModel(role)(c.Agent)
	cat, known := r.catalog.get(c.Agent)
	if why := choiceRefusal(role, c, auto, cat, known && len(cat.Models) > 0); why != "" {
		return fmt.Errorf("invalid_params: %s", why)
	}
	if role == roles.Main {
		if err := r.core.setPick(ctx, c.Agent); err != nil {
			return err
		}
	}
	if err := r.book.Set(ctx, role, c); err != nil {
		return err
	}
	r.claudeNeeded()
	r.core.agentsChanged()
	return nil
}
