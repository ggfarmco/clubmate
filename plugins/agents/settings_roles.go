package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/roles"
)

const (
	actRoleSet     = "role-set"
	actRoleConfirm = "role-confirm"
	actMainModel   = "main-model"

	paramKind = "kind"
	roleKind  = "role/" // the form of one role
	mainKind  = "main/" // the question before another main agent

	computerWait = 2 * time.Second
)

// rolePages shows the roles: a sheet to read them, and the rows of the settings page that change them.
type rolePages struct{ app *app }

func (p rolePages) add(host *pluginsdk.Host) {
	host.Route(routeRoles, p.screen)
	host.On(routeSettings, actRoleSet, p.set)
	host.On(routeSettings, actRoleConfirm, p.confirm)
	host.On(routeSettings, actMainModel, p.set)
}

func (p rolePages) desk() roleDesk { return rolesPart(p.app) }

func (p rolePages) screen(ctx context.Context, _ pluginsdk.ScreenRequest) (sdui.Screen, error) {
	tree := readRoles(p.desk().list().Roles, p.computer(ctx))
	return sdui.Screen{Tree: tree, Meta: sdui.ScreenMeta{Title: rolesTitle}}, nil
}

func (p rolePages) computer(ctx context.Context) string {
	ctx, cancel := context.WithTimeout(ctx, computerWait)
	defer cancel()
	var st remoteStatus
	logError("read the name of the computer", p.app.host.RunCommand(ctx, remoteStatusCmd, "", nil, &st))
	return cmp.Or(st.Computer.Name, "the computer")
}

// group is the part of the settings page with the roles.
func (p rolePages) group(rows []roleRow) sdui.Node {
	provider := ""
	if ac, ok := agentByID(p.app.pick()).(agent.Accounter); ok {
		provider = ac.Provider()
	}
	return sdui.SettingsGroup(rolesID, rolesTitle, rolesSummary(rows, provider), roleRows(rows)...)
}

func (p rolePages) sheet(ctx context.Context, kind string) (sdui.Screen, error) {
	if to, ok := strings.CutPrefix(kind, mainKind); ok {
		move, err := p.move(to)
		if err != nil {
			return sdui.Screen{}, pluginsdk.ErrGone
		}
		return move.screen(), nil
	}
	role := roles.Role(strings.TrimPrefix(kind, roleKind))
	if !role.Known() {
		return sdui.Screen{}, pluginsdk.ErrGone
	}
	picks, err := p.picks(ctx, role)
	if err != nil {
		return sdui.Screen{}, err
	}
	if role == roles.Main {
		return mainModelForm(picks[0]), nil
	}
	return roleForm(p.desk().row(role), agentLabel(p.app.pick()), picks), nil
}

// picks are the choices of the form of a role. The form of the main role has only the agent that is picked.
func (p rolePages) picks(ctx context.Context, role roles.Role) ([]heirChoice, error) {
	desk := p.desk()
	list, err := p.app.agentList(ctx, catalogArgs{})
	if err != nil {
		return nil, err
	}
	row, refused := desk.row(role), map[string]string{}
	var all []heirChoice
	var main heirChoice
	for _, e := range list.Agents {
		c := agentChoice(&p.app.usage, e)
		refused[c.ID] = refusalOf(role, agentByID(c.ID))
		model, effort := row.Model, row.Effort
		if own, ownEffort := autoModel(role)(c.ID); row.Agent != c.ID || model == "" && role != roles.Main {
			model, effort = own, ownEffort
		}
		c.Models, c.Model = heirOptions(withModel(e.Models, model, desk.modelLabel(roles.Choice{Agent: c.ID, Model: model})), model, "")
		c.Efforts, c.Effort = heirOptions(e.Efforts, effort, "")
		if c.ID == p.app.pick() {
			main = c
		}
		all = append(all, c)
	}
	if role != roles.Main {
		return rolePicks(row, main, all, refused), nil
	}
	for i, o := range main.Models {
		if o.Value == pickDefault {
			main.Models[i].Label = mainLast
		}
	}
	return []heirChoice{main}, nil
}

func (p rolePages) move(to string) (mainMove, error) {
	ag, ok := agent.Get(to)
	if !ok {
		return mainMove{}, agent.Unknown(to)
	}
	c := agentChoice(&p.app.usage, catalogEntry{Agent: to, Label: ag.Label()})
	return movesTo(c, p.app.pick(), p.app.roles.Of, func(r roles.Role) string { return refusalOf(r, ag) }), nil
}

// pick is the radio of an agent. It asks first when the pick also moves roles to another provider.
func (p rolePages) pick(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	var to string
	if err := json.Unmarshal(ev.Value, &to); err != nil {
		return sdui.Result{}, fmt.Errorf("%s: %w", agentPickID, err)
	}
	move, err := p.move(to)
	switch {
	case err != nil:
		return sdui.Result{}, err
	case move.asks():
		return sdui.Result{Nav: &sdui.Nav{Push: &sdui.NavTarget{Route: routeSettings, Params: sdui.Params{paramKind: mainKind + to}}}}, nil
	}
	return sdui.Result{}, p.app.setPick(ctx, to)
}

func (p rolePages) confirm(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	to, ok := strings.CutPrefix(ev.Params[paramKind], mainKind)
	if !ev.IsOwnerHere() || !ok {
		return sdui.Result{}, errUserAction
	}
	var sent handoffSent
	if err := json.Unmarshal(ev.Value, &sent); err != nil {
		return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
	}
	move, err := p.move(to)
	if err != nil {
		return sdui.Result{}, err
	}
	if sent.field(handoffFormSeen) != move.seen() {
		return sdui.Result{}, p.stale(ctx, ev)
	}
	if err := p.app.setPick(ctx, to); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}

func (p rolePages) set(ctx context.Context, ev pluginsdk.UIEvent) (sdui.Result, error) {
	role := roles.Role(strings.TrimPrefix(ev.Params[paramKind], roleKind))
	if !ev.IsOwnerHere() || !role.Known() || (role == roles.Main) != (ev.Action == actMainModel) {
		return sdui.Result{}, errUserAction
	}
	var sent handoffSent
	if err := json.Unmarshal(ev.Value, &sent); err != nil {
		return sdui.Result{}, fmt.Errorf("%s value: %w", ev.Action, err)
	}
	picks, err := p.picks(ctx, role)
	if err != nil {
		return sdui.Result{}, err
	}
	args, err := sent.args("", "", picks)
	switch {
	case errors.Is(err, errHandoffChanged):
		return sdui.Result{}, p.stale(ctx, ev)
	case err != nil:
		return sdui.Result{}, err
	}
	if err := p.desk().set(ctx, role, roles.Choice{Agent: unpicked(args.Agent), Model: args.Model, Effort: args.Effort}); err != nil {
		return sdui.Result{}, err
	}
	return sdui.Result{Nav: &sdui.Nav{Pop: true}}, nil
}

// stale draws the form again with what is true now.
func (p rolePages) stale(ctx context.Context, ev pluginsdk.UIEvent) error {
	logError("draw the form of a role", p.app.host.Invalidate(ctx, "", routeSettings, ev.Params))
	return errRoleSeen
}
