package main

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	actionTeamRow     = "teamRow"
	actionNewAgent    = "newAgent"
	actionNewRole     = "newRole"
	actionAgentFor    = "agentFor"
	bareModelText     = "A model fills the role bare: no prompt, memory or knowledge. An agent has its own instructions (its prompt), memory notes that grow from retros, and wiki pages it knows."
	agentHelpText     = "Instructions are the agent's prompt: who it is and how it works. Its memory grows from retros; add notes on its profile (N). Knowledge lists wiki pages it reads."
	newRoleText       = "I want to add a role to this board. Ask me what the role does, which steps it works on and who fills it."
	actionFill        = "fill"
	actionMake        = "make"
	actionPickRuntime = "pickRuntime"

	formFill     = "fill"
	formNewAgent = "newAgent"
	formResult   = "result"

	fillPrefix     = "fill:"
	roleRowPrefix  = "rolerow:"
	runtimeTimeout = 3 * time.Second
)

const teamKeyLine = "j k role · ↩ open or fill · N new agent · R new role · ⇧B board · Esc board"

var teamKeys = []string{"n", "r", "shift+b", "shift+t", "shift+h", "shift+j", "esc", "cmd+n"}

func (a *app) warmRuntimes(ctx context.Context, ws string) {
	if a.exec == nil || a.ui == nil {
		return
	}
	rctx, cancel := context.WithTimeout(ctx, runtimeTimeout)
	defer cancel()
	infos := a.exec.Runtimes(rctx, ws, "")
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	a.ui.pages(ws).runtimes = infos
}

func (a *app) cachedRuntimes(ws string) []RuntimeInfo {
	if a.ui == nil {
		return nil
	}
	a.ui.mu.Lock()
	defer a.ui.mu.Unlock()
	return slices.Clone(a.ui.pages(ws).runtimes)
}

func titleCase(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func agentPage(agent, board string) string {
	id := kindAgent + ":" + agent
	if board != "" {
		id += "?board=" + board
	}
	return id
}

func runtimeSuffix(runtime string) string {
	if runtime == "" || runtime == defaultRuntime {
		return ""
	}
	return " · " + titleCase(runtime)
}

type roleCounts struct {
	working, queued, asks, waits int
}

func countRole(b Board, cards []Card, role string) roleCounts {
	var n roleCounts
	for _, s := range b.Steps {
		if s.Role != role {
			continue
		}
		for _, c := range cards {
			if c.Step != s.ID {
				continue
			}
			switch c.State {
			case stateWorking:
				n.working++
			case stateQueued:
				n.queued++
			case stateAsksYou:
				n.asks++
			case stateWaitsForApproval:
				n.waits++
			}
		}
	}
	return n
}

func modelLabel(model string) string {
	if strings.ContainsAny(model, "-.0123456789") {
		return model
	}
	return titleCase(model)
}

func runtimeModel(ag Agent) string {
	return strings.TrimSpace(titleCase(cmp.Or(ag.Runtime, defaultRuntime)) + " " + modelLabel(ag.Model))
}

func agentLine(ag Agent) string {
	return ag.Name + " · agent · " + runtimeModel(ag)
}

func (a *app) fillerNames(ws string, b Board, r Role) (who []string, byAgent bool) {
	if r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":") {
		who = append(who, a.whoName(ws, r.Filler))
	}
	for _, ag := range a.store.agents(ws) {
		if fills(ag, b, r) {
			who = append(who, agentLine(ag))
			byAgent = true
		}
	}
	return who, byAgent
}

func (n roleCounts) text() string {
	var parts []string
	switch {
	case n.asks > 0:
		parts = append(parts, "asks you")
	case n.waits > 0:
		parts = append(parts, "waits for your approval")
	}
	if n.working > 0 {
		parts = append(parts, strconv.Itoa(n.working)+" working")
	}
	if n.queued > 0 {
		parts = append(parts, strconv.Itoa(n.queued)+" queued")
	}
	return strings.Join(parts, ", ")
}

func labeled(label string, n sdui.Node) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), n)
}

func (a *app) gateWho(ws string, b Board, s Step) string {
	parts := []string{a.deciderName(ws, b, s)}
	if fb := s.Gate.Fallback; fb != nil {
		parts = append(parts, fmt.Sprintf("if you are away or silent %d min: %s", int(fb.After.Minutes()), a.whoName(ws, fb.To)))
	}
	return strings.Join(parts, " · ")
}

func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func gateWaits(cards []Card, s Step) string {
	n := 0
	for _, c := range cards {
		if c.Step == s.ID && c.State == stateWaitsForApproval {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return strconv.Itoa(n) + " waits"
}

func (a *app) teamView(ws, id, ref string) sdui.Node {
	base, _ := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	cards := a.store.cards(ws, b.ID)
	agents := a.store.agents(ws)
	var items []sdui.Item
	filling := map[string]bool{}
	for _, r := range b.Roles {
		state := countRole(b, cards, r.ID).text()
		var rows []sdui.Item
		if r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":") {
			rows = append(rows, sdui.Item{ID: fillPrefix + r.ID, Label: r.Title, Detail: a.whoName(ws, r.Filler), Caption: state, Icon: "person"})
		}
		for _, ag := range agents {
			if !fills(ag, b, r) {
				continue
			}
			filling[ag.ID] = true
			page := agentPage(ag.ID, b.ID)
			detail := agentLine(ag)
			if ag.CardsAtOnce > 1 {
				detail += " · " + strconv.Itoa(ag.CardsAtOnce) + " at once"
			}
			rows = append(rows, sdui.Item{ID: roleRowPrefix + r.ID + ":" + ag.ID, Label: r.Title, Detail: detail, Caption: state, Icon: "person.crop.circle", Activity: pageActivity(page)})
		}
		if len(rows) == 0 {
			rows = append(rows, sdui.Item{ID: fillPrefix + r.ID, Label: r.Title, Detail: "empty · fill it", Icon: "person.badge.plus", Tone: "warning"})
		}
		items = append(items, rows...)
		for _, s := range b.Steps {
			if s.Role == r.ID && s.Gate != nil {
				items = append(items, sdui.Item{ID: "gate:" + s.ID, Label: r.Title + " gate", Detail: a.gateWho(ws, b, s), Caption: gateWaits(cards, s), Icon: "checkmark.seal"})
			}
		}
	}
	for _, ag := range agents {
		if filling[ag.ID] {
			continue
		}
		page := agentPage(ag.ID, b.ID)
		items = append(items, sdui.Item{ID: page, Label: strings.Join(ag.Roles, ", "), Detail: agentLine(ag), Caption: "not on a role of this board", Icon: "person.crop.circle", Faint: true, Activity: pageActivity(page)})
	}
	add := sdui.WithAction(sdui.Button(id+"/new", "New agent", "plus"), actionNewAgent)
	role := sdui.WithAction(sdui.Button(id+"/role", "New role…", "plus.bubble"), actionNewRole)
	header := sdui.Header("Team · "+b.Title, sdui.HeaderProps{Icon: "person.2", Meta: countNoun(len(agents), "agent") + " · who fills each role"}, add, role)
	body := []sdui.Node{header, boardViews(b, id)}
	if f := a.form(ws, id); f.Kind != "" {
		body = append(body, a.teamForm(ws, id, b, f))
	}
	body = append(body, sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/roles", items, ""), actionTeamRow)))
	return pageKeys(id, teamKeys, teamKeyLine, sdui.VStack(body...))
}

func (a *app) teamForm(ws, id string, b Board, f pageForm) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	switch f.Kind {
	case formFill:
		role, _ := roleOf(b, f.Step)
		options := a.fillerOptions(ws, role)
		current := string(role.Filler)
		if current == "" {
			current = firstValue(options)
		}
		pick := labeled("Filled by", sdui.Select(id+"/form/filler", options, current))
		fill := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/fill", "Fill", ""), actionFill), sdui.VariantPrimary), "cmd+return"))
		agent := sdui.WithAction(sdui.Button(id+"/form/agent", "New agent for "+role.Title+"…", "person.badge.plus"), actionAgentFor)
		return sdui.Form(id+"/form", sdui.StrongText("Fill "+role.Title+" with…"), pick, sdui.HStack(fill, agent, cancel), sdui.MutedText(bareModelText))
	case formNewAgent:
		title, roles := "New agent", ""
		if role, ok := roleOf(b, f.Step); ok {
			title, roles = "New agent for "+role.Title, role.Title
		}
		fields := []sdui.Node{
			sdui.StrongText(title),
			sdui.MutedText(agentHelpText),
			labeled("Name", sdui.TextField(id+"/form/name", "", "Product")),
			labeled("Roles", sdui.TextField(id+"/form/roles", roles, "Developer, QA")),
		}
		fields = append(fields, a.runtimeFields(ws, id+"/form", f.Runtime, "", "")...)
		fields = append(fields,
			labeled("Instructions", sdui.WithLines(sdui.TextField(id+"/form/instructions", "", "Its prompt: who it is and how it works. E.g. You are a careful analyst; read the card as the person who asked."), 6)),
			labeled("Takes", sdui.TextField(id+"/form/steps", "", "Step ids, comma separated; empty: every step of its roles")),
			labeled("Knowledge", sdui.TextField(id+"/form/knowledge", "", "Wiki pages, comma separated")),
		)
		made := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/make", "Make", ""), actionMake), sdui.VariantPrimary), "cmd+return"))
		fields = append(fields, sdui.HStack(made, cancel))
		return sdui.Form(id+"/form", fields...)
	case formResult:
		return resultNode(id, f)
	}
	return sdui.Empty("")
}

func resultNode(id string, f pageForm) sdui.Node {
	nodes := []sdui.Node{sdui.StrongText(f.Step)}
	for _, line := range f.Lines {
		nodes = append(nodes, sdui.Text(line))
	}
	nodes = append(nodes, sdui.WithAction(sdui.Button(id+"/form/close", "Close", ""), actionCloseForm))
	return sdui.Card("", "info.circle", nodes...)
}

func firstValue(options []sdui.Option) string {
	if len(options) == 0 {
		return ""
	}
	return options[0].Value
}

func (a *app) fillerOptions(ws string, role Role) []sdui.Option {
	options := []sdui.Option{{Value: string(userLocal), Label: "You"}}
	var own, other, idle []sdui.Option
	for _, ag := range a.store.agents(ws) {
		option := sdui.Option{Value: addrAgent + ":" + ag.ID, Label: ag.Name + " · agent" + runtimeSuffix(ag.Runtime)}
		switch {
		case len(ag.Roles) == 0:
			option.Label += " · no role"
			idle = append(idle, option)
		case hasRole(ag, role):
			own = append(own, option)
		default:
			option.Label += " · " + strings.Join(ag.Roles, ", ")
			other = append(other, option)
		}
	}
	options = append(options, own...)
	options = append(options, other...)
	for _, r := range a.cachedRuntimes(ws) {
		if !r.Usable {
			continue
		}
		for _, m := range pickerModels(r) {
			addr := Address(addrModel + ":" + r.Name + "/" + m)
			options = append(options, sdui.Option{Value: string(addr), Label: a.whoName(ws, addr) + runtimeSuffix(r.Name)})
		}
	}
	return append(options, idle...)
}

func hasRole(ag Agent, role Role) bool {
	return slices.ContainsFunc(ag.Roles, func(name string) bool {
		return strings.EqualFold(name, role.ID) || strings.EqualFold(name, role.Title)
	})
}

func pickerModels(r RuntimeInfo) []string {
	models := r.Models
	if len(models) == 0 && r.Default != "" {
		models = []string{r.Default}
	}
	short := slices.DeleteFunc(slices.Clone(models), func(m string) bool {
		return strings.ContainsAny(m, "0123456789")
	})
	if len(short) == 0 {
		return slices.Compact(models)
	}
	return slices.Compact(short)
}

func (a *app) runtimeFields(ws, base, runtime, model, effort string) []sdui.Node {
	infos := a.cachedRuntimes(ws)
	runtime = cmp.Or(runtime, defaultRuntime)
	var runtimes []sdui.Option
	for _, r := range infos {
		label := titleCase(r.Name)
		if !r.Usable {
			label += " · cannot run here"
		}
		runtimes = append(runtimes, sdui.Option{Value: r.Name, Label: label})
	}
	i := slices.IndexFunc(infos, func(r RuntimeInfo) bool { return r.Name == runtime })
	var info RuntimeInfo
	if i >= 0 {
		info = infos[i]
	} else {
		runtimes = append(runtimes, sdui.Option{Value: runtime, Label: titleCase(runtime) + " · not on this Mac"})
		info = RuntimeInfo{Name: runtime, Why: "this Mac does not have it"}
	}
	models := []sdui.Option{{Value: "", Label: defaultLabel(info.Default)}}
	models = append(models, valueOptions(info.Models, model)...)
	efforts := []sdui.Option{{Value: "", Label: "Default"}}
	efforts = append(efforts, valueOptions(info.Efforts, effort)...)
	nodes := []sdui.Node{
		labeled("Runtime", sdui.WithAction(sdui.Select(base+"/runtime", runtimes, runtime), actionPickRuntime)),
		labeled("Model", sdui.Select(base+"/model", models, model)),
		labeled("Effort", sdui.Select(base+"/effort", efforts, effort)),
	}
	if !info.Usable {
		nodes = append(nodes, sdui.WithTone(sdui.MutedText(fmt.Sprintf("%s cannot run here: %s", titleCase(runtime), cmp.Or(info.Why, "it is not usable"))), "warning"))
	}
	return nodes
}

func defaultLabel(def string) string {
	if def == "" {
		return "Default"
	}
	return "Default (" + def + ")"
}

func valueOptions(values []string, current string) []sdui.Option {
	options := make([]sdui.Option, 0, len(values)+1)
	for _, v := range values {
		options = append(options, sdui.Option{Value: v, Label: v})
	}
	if current != "" && !slices.Contains(values, current) {
		options = append(options, sdui.Option{Value: current, Label: current + " · not in the list"})
	}
	return options
}

func splitNames(s string) []string {
	var out []string
	for part := range strings.SplitSeq(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func (a *app) newRole(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, mac bool) (any, error) {
	out, err := a.run(ctx, ev, cmdid.FactoryBoardTalk, boardTalkArgs{Board: b.ID, Text: newRoleText})
	if err != nil {
		return nil, err
	}
	return a.openWriter(ctx, ev.WorkspaceID, id, out, mac)
}

func (a *app) teamAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	base, _ := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok {
		return nil, errBoardNotFound
	}
	fields := fieldsValue(ev.Value)
	switch ev.Action {
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		switch combo {
		case "n":
			a.setForm(ws, id, pageForm{Kind: formNewAgent})
		case "r":
			return a.newRole(ctx, ev, id, b, mac)
		case "esc":
			if a.form(ws, id).Kind != "" {
				a.setForm(ws, id, pageForm{})
				return nil, nil
			}
			return a.show(ctx, ws, boardPage(b.ID), mac)
		case "cmd+n":
			return a.show(ctx, ws, pageIdea, mac)
		}
		return nil, nil
	case actionNewAgent:
		a.setForm(ws, id, pageForm{Kind: formNewAgent})
	case actionNewRole:
		return a.newRole(ctx, ev, id, b, mac)
	case actionCloseForm:
		a.setForm(ws, id, pageForm{})
	case actionAgentFor:
		a.setForm(ws, id, pageForm{Kind: formNewAgent, Step: a.form(ws, id).Step})
	case actionTeamRow:
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if role, ok := strings.CutPrefix(target, fillPrefix); ok {
			a.setForm(ws, id, pageForm{Kind: formFill, Step: role})
			return nil, nil
		}
		if rest, ok := strings.CutPrefix(target, roleRowPrefix); ok {
			_, agent, _ := strings.Cut(rest, ":")
			return a.show(ctx, ws, agentPage(agent, b.ID), mac)
		}
		if kind, _ := pageOf(target); kind != kindAgent {
			return nil, nil
		}
		return a.show(ctx, ws, target, mac)
	case actionPickRuntime:
		runtime, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		f := a.form(ws, id)
		f.Runtime = runtime
		a.setForm(ws, id, f)
	case actionFill:
		f := a.form(ws, id)
		role, _ := roleOf(b, f.Step)
		options := a.fillerOptions(ws, role)
		filler := cmp.Or(fields[id+"/form/filler"], string(role.Filler), firstValue(options))
		_, err := a.run(ctx, ev, cmdid.FactoryFill, fillArgs{Board: b.ID, Role: f.Step, Filler: Address(filler)})
		return nil, a.closeAfter(ws, id, err)
	case actionMake:
		f := a.form(ws, id)
		runtime := cmp.Or(fields[id+"/form/runtime"], f.Runtime, defaultRuntime)
		model, effort := fields[id+"/form/model"], fields[id+"/form/effort"]
		instructions := fields[id+"/form/instructions"]
		steps, knowledge := splitNames(fields[id+"/form/steps"]), splitNames(fields[id+"/form/knowledge"])
		args := agentWriteArgs{Name: fields[id+"/form/name"], Roles: splitNames(fields[id+"/form/roles"]), Runtime: &runtime, Model: &model, Effort: &effort, Instructions: &instructions, Steps: &steps, Knowledge: &knowledge}
		out, err := a.run(ctx, ev, cmdid.FactoryAgentWrite, args)
		if err != nil {
			return nil, err
		}
		ag, ok := out.(agentView)
		if !ok {
			a.setForm(ws, id, pageForm{})
			return nil, nil
		}
		if _, isRole := roleOf(b, f.Step); isRole {
			if _, err := a.run(ctx, ev, cmdid.FactoryFill, fillArgs{Board: b.ID, Role: f.Step, Filler: Address(addrAgent + ":" + ag.ID)}); err != nil {
				return nil, err
			}
		}
		a.setForm(ws, id, pageForm{})
		return a.show(ctx, ws, agentPage(ag.ID, b.ID), mac)
	default:
		return nil, fmt.Errorf("unknown action %q", ev.Action)
	}
	return nil, nil
}
