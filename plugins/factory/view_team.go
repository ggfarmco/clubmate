package main

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/factoryapi"
)

const (
	actionTeamRow     = "teamRow"
	actionNewAgent    = "newAgent"
	actionNewRole     = "newRole"
	actionMake        = "make"
	actionPickRuntime = "pickRuntime"

	agentHelpText = "Instructions are the agent's prompt: who it is and how it works. Its memory grows from retros; add notes on its profile. Knowledge lists wiki pages it reads."
	newRoleText   = "I want to add a role to this board. Ask me what the role does, which steps it works on and who fills it."

	actionTeamBack   = "teamBack"
	actionRoleChange = "roleChange"
	actionTeamAdd    = "teamAdd"

	formRole     = "role"
	formAdd      = "add"
	fromTable    = "table"
	roleCursor   = "/role"
	formFill     = "fill"
	formNewAgent = "newAgent"
	formResult   = "result"

	queryRole = "role"
	queryForm = "form"
	formAgent = "agent"

	runtimeTimeout = 3 * time.Second
)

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
	first, size := utf8.DecodeRuneInString(s)
	return string(unicode.ToUpper(first)) + s[size:]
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

func modelLabel(model string) string {
	if strings.ContainsAny(model, "-.0123456789") {
		return model
	}
	return titleCase(model)
}

func runtimeModel(ag Agent) string {
	return strings.TrimSpace(titleCase(cmp.Or(ag.Runtime, defaultRuntime)) + " " + modelLabel(ag.Model))
}

func (a *app) agentLine(ag Agent) string {
	if a.watches() {
		return ag.Name
	}
	return ag.Name + " · agent · " + runtimeModel(ag)
}

func (a *app) fillerNames(ws string, b Board, r Role) (who []string, byAgent bool) {
	if r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":") {
		who = append(who, a.whoName(ws, r.Filler))
	}
	for _, ag := range a.store.agents(ws) {
		if fills(ag, r) {
			who = append(who, a.agentLine(ag))
			byAgent = true
		}
	}
	return who, byAgent
}

func labeled(label string, n sdui.Node) sdui.Node {
	return sdui.HStack(sdui.MutedText(label), n)
}

func countNoun(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return strconv.Itoa(n) + " " + noun + "s"
}

func teamPage(board string) string {
	return kindTeam + ":" + board
}

func rolePage(board, role string) string {
	return teamPage(board) + "?" + url.Values{queryRole: {role}}.Encode()
}

func newAgentPage(board, role string) string {
	q := url.Values{queryForm: {formAgent}}
	if role != "" {
		q.Set(queryRole, role)
	}
	return teamPage(board) + "?" + q.Encode()
}

func (a *app) teamForm(ws, id, ref string, b Board, mac bool) pageForm {
	f := a.form(ws, id)
	_, q := pageQuery(ref)
	if !mac && len(q) == 0 {
		return pageForm{}
	}
	if f = a.councilFormOf(ws, b, q, f); f.Kind != "" {
		return f
	}
	if people := peopleFormOf(q); people.Kind != "" {
		return people
	}
	r, known := roleOf(b, q.Get(queryRole))
	switch {
	case !mac && q.Get(queryForm) == formAdd:
		return pageForm{Kind: formAdd}
	case q.Get(queryForm) == formTexts && known && !a.watches():
		f = a.newTextsForm(b, r)
		a.setForm(ws, id, f)
		return f
	case !mac && q.Get(queryForm) == formAgent:
		return pageForm{Kind: formNewAgent, Step: r.ID}
	case known:
		return pageForm{Kind: formRole, Step: r.ID}
	}
	return pageForm{}
}

func (a *app) teamView(ws, id, ref string, mac bool) sdui.Node {
	base, _ := pageQuery(ref)
	b, ok := a.store.board(ws, base)
	if !ok {
		return sdui.Empty(textGone)
	}
	f := a.teamForm(ws, id, ref, b, mac)
	role, known := roleOf(b, f.Step)
	allowed := func(kind string) bool {
		return known && slices.ContainsFunc(roleSteps(b, role), func(s Step) bool { return councilBlocked(s, kind) == "" })
	}
	keys := teamActions(teamKeyFacts{Board: b.ID, Mac: mac, Form: f.Kind, Done: f.Done != "", Experts: allowed(formExperts), Decides: allowed(formDecides)})
	if f.Kind == formAdd && !mac {
		return pageKeys(id, keys, sdui.VStack(sdui.Header("Add to "+nameTeam, sdui.HeaderProps{Meta: b.Title, Large: true}), asideBody(addForm(id))))
	}
	form, open := a.teamFormView(ws, id, b, role, f, mac)
	if open && !mac {
		return pageKeys(id, keys, form)
	}
	if known {
		return pageKeys(id, keys, a.roleView(ws, id, b, role, form, open, mac))
	}
	add := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/add", "Add", "plus"), actionAdd), sdui.VariantSecondary)
	add = dialogButton(add, mac, f.Kind == formAdd, func() sdui.Node { return addForm(id) })
	head := a.boardHeader(ws, id, b, sdui.HeaderProps{})
	rows := a.teamRows(ws, b, id)
	body := []sdui.Node{pageHeading(nameTeam, a.teamCounts(ws, b), mac, add)}
	if f.Kind == formResult {
		body = append(body, resultNode(id, f))
	}
	list := sdui.WithAction(sdui.List(id+"/roles", rows, ""), actionTeamRow)
	if !mac {
		return pageKeys(id, keys, sdui.VStack(append(head, asideBody(append(body, list)...))...))
	}
	at := stopOr(rowStops(rows), a.cursor(ws, id))
	if row := f.row(); row != "" {
		at = row
	}
	table := asideBody(append(body, list.WithFocus(at).WithKeyCursor())...)
	switch {
	case !open:
	case f.Kind == formNewAgent:
		table = sdui.Split("horizontal", table, form)
	default:
		table = sdui.WithAside(sdui.Split("horizontal", table, form))
	}
	return pageKeys(id, keys, sdui.VStack(append(head, table)...))
}

func addForm(id string) sdui.Node {
	entry := func(node, label, icon, action string) sdui.Node {
		return sdui.WithVariant(sdui.WithAction(sdui.Button(id+node, label, icon), action), sdui.VariantGhost)
	}
	return sdui.Form(id+"/form/add", sdui.WithGap(sdui.VStack(
		entry("/new", "New agent", "sparkles", actionNewAgent),
		entry("/role", "New role", "person.2", actionNewRole),
		entry("/invite", "Invite a person", iconUser, actionInvite),
	), formGap))
}

func (a *app) teamFormView(ws, id string, b Board, r Role, f pageForm, mac bool) (sdui.Node, bool) {
	switch {
	case r.ID != "" && f.Kind == formFill:
		return a.roleFormView(ws, id, b, r, f, mac), true
	case r.ID != "" && f.Kind == formTexts:
		return a.textsFormView(ws, id, b, r, f, mac), true
	case isCouncilForm(f.Kind):
		return a.councilFormView(ws, id, b, f, mac), true
	case f.Kind == formNewAgent:
		title := newAgentTitle(r)
		if !mac {
			return sdui.VStack(sdui.Header(title, sdui.HeaderProps{Meta: b.Title, Large: true}), asideBody(a.newAgentForm(ws, id, r, f))), true
		}
		return asideBody(sdui.HStack(sdui.StrongText(title), sdui.Spacer(), closeFormButton(id)), a.newAgentForm(ws, id, r, f)), true
	case isPeopleForm(f.Kind):
		return a.peopleFormView(ws, id, b, f, mac), true
	}
	return sdui.Node{}, false
}

func (a *app) teamCounts(ws string, b Board) string {
	agents, you := map[Address]bool{}, false
	vacant := 0
	for _, r := range b.Roles {
		who := a.workers(ws, r)
		for _, addr := range who {
			if isHuman(addr) {
				you = true
			} else {
				agents[addr] = true
			}
		}
		if len(who) == 0 && len(roleSteps(b, r)) > 0 {
			vacant++
		}
	}
	who := countNoun(len(agents), "agent")
	switch {
	case you && len(agents) == 0:
		who = "only " + a.whom()
	case you:
		who += " and " + a.whom()
	}
	parts := []string{countNoun(len(b.Roles), "role"), who}
	if vacant > 0 {
		parts = append(parts, countNoun(vacant, "role")+" without anyone")
	}
	return joinRow(parts...)
}

func (a *app) roleView(ws, id string, b Board, r Role, form sdui.Node, open, mac bool) sdui.Node {
	props := sdui.HeaderProps{Meta: "Role on " + b.Title, Large: true}
	var actions []sdui.Node
	if mac {
		props.Back = &sdui.HeaderBack{ID: id + backSuffix, Label: nameTeam, Action: actionTeamBack}
	}
	if !a.watches() {
		actions = append(actions, sdui.WithAction(sdui.Button(id+changeSuffix, "Change", "pencil"), actionRoleChange))
	}
	header := sdui.WithInline(sdui.Header(r.Title, props, append(actions, a.boardMenu(ws, id, b)...)...))
	line, tone := a.roleLine(ws, b, r)
	about := sdui.Text(line)
	if tone != "" {
		about = sdui.WithTone(about, tone)
	}
	main := sdui.WithAction(sdui.List(id+"/roleBody", a.roleBody(ws, b, r), ""), actionTeamRow)
	side := sdui.WithAction(sdui.List(id+"/roleSide", a.roleSide(ws, b, r), ""), actionTeamRow)
	if !mac {
		return sdui.VStack(header, asideBody(about, main, side))
	}
	at := a.cursor(ws, id+roleCursor)
	body := asideBody(about, main.WithFocus(at).WithKeyCursor())
	aside := form
	if !open {
		aside = asideBody(side.WithFocus(at).WithKeyCursor())
	}
	return sdui.VStack(header, sdui.WithAside(sdui.Split("horizontal", body, aside)))
}

func newAgentTitle(r Role) string {
	if r.Title == "" {
		return "New agent"
	}
	return "New agent for " + r.Title
}

func (a *app) newAgentForm(ws, id string, r Role, f pageForm) sdui.Node {
	fields := []sdui.Node{
		sdui.MutedText(agentHelpText),
		labeled("Name", sdui.TextField(id+"/form/name", "", "Product")),
		labeled("Roles", sdui.TextField(id+"/form/roles", r.Title, "Developer, QA")),
	}
	fields = append(fields, a.runtimeFields(ws, id+"/form", f.Runtime, "", "")...)
	fields = append(fields,
		labeled("Instructions", sdui.WithLines(sdui.TextField(id+"/form/instructions", "", "Its prompt: who it is and how it works. E.g. You are a careful analyst; read the card as the person who asked."), 6)),
		labeled("Takes", sdui.TextField(id+"/form/steps", "", "Step ids, comma separated; empty: every step of its roles")),
		labeled("Knowledge", sdui.TextField(id+"/form/knowledge", "", "Wiki pages, comma separated")),
	)
	made := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/make", "Make", ""), actionMake), sdui.VariantPrimary), "cmd+return"))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	return sdui.WithAction(sdui.Form(id+"/form", append(fields, sdui.HStack(made, cancel))...), actionMake)
}

func resultNode(id string, f pageForm) sdui.Node {
	nodes := []sdui.Node{sdui.StrongText(f.Step)}
	for _, line := range f.Lines {
		nodes = append(nodes, sdui.Text(line))
	}
	nodes = append(nodes, sdui.WithAction(sdui.Button(id+"/form/close", "Close", ""), actionCloseForm))
	return sdui.Card("", "info.circle", nodes...)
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
		info = RuntimeInfo{Name: runtime, Why: whyNoRuntime}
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
	if out, handled, err := a.peopleAct(ctx, ev, id, b, a.teamForm(ws, id, ref, b, mac), mac); handled {
		return out, err
	}
	if out, handled, err := a.textsAct(ctx, ev, id, ref, b, a.teamForm(ws, id, ref, b, mac), mac); handled {
		return out, err
	}
	if out, handled, err := a.councilAct(ctx, ev, id, ref, b, a.teamForm(ws, id, ref, b, mac), mac); handled {
		return out, err
	}
	switch ev.Action {
	case actionKey:
		combo, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.teamKey(ctx, ev, id, ref, b, combo, mac)
	case actionNewAgent:
		return a.askNewAgent(ws, id, ref, b, mac), nil
	case actionNewRole:
		return a.newRole(ctx, ev, id, b, mac)
	case actionCloseForm:
		return a.closeTeamForm(ctx, ws, id, ref, b, mac)
	case actionAdd:
		if shutsDialog(ev) {
			return nil, a.endDialog(ctx, ws, id, formAdd, mac)
		}
		if !mac {
			return openPage(teamPage(b.ID) + "?" + url.Values{queryForm: {formAdd}}.Encode()), nil
		}
		a.setForm(ws, id, pageForm{Kind: formAdd})
		return nil, nil
	case actionTeamBack:
		return a.leaveRole(ctx, ws, id, ref, b)
	case actionRoleChange:
		a.changeRole(ws, id, b, a.teamForm(ws, id, ref, b, mac).Step)
		return nil, nil
	case actionTeamRow:
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		f := a.teamForm(ws, id, ref, b, mac)
		if mac {
			a.moveCursor(ws, teamCursor(id, f), func(string) string { return target })
		}
		return a.openTeamStop(ctx, ev, id, b, f, target, mac)
	case actionChoose:
		choice, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.chooseWorker(ws, id, ref, b, choice, mac), nil
	case actionApply:
		f := a.teamForm(ws, id, ref, b, mac)
		role, ok := roleOf(b, f.Step)
		if !ok || f.Kind != formFill {
			return nil, nil
		}
		done, err := a.applyRole(ctx, ev, b, role, f)
		if err != nil || !done {
			return nil, err
		}
		return a.closeTeamForm(ctx, ws, id, ref, b, mac)
	case actionPickRuntime:
		runtime, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		f := a.teamForm(ws, id, ref, b, mac)
		f.Runtime = runtime
		a.setForm(ws, id, f)
		return nil, nil
	case actionMake:
		return a.makeAgent(ctx, ev, id, ref, b, mac)
	}
	return nil, fmt.Errorf("unknown action %q", ev.Action)
}

func (a *app) teamKey(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, combo string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	f := a.teamForm(ws, id, ref, b, mac)
	switch combo {
	case "j", "down":
		a.moveTeam(ws, id, ref, b, 1)
	case "k", "up":
		a.moveTeam(ws, id, ref, b, -1)
	case keyReturn:
		stops, cursor := a.teamStops(ws, id, b, f)
		switch {
		case !slices.Contains(stops, cursor):
			a.moveTeam(ws, id, ref, b, 0)
			return nil, nil
		case f.Kind == formFill || isCouncilForm(f.Kind):
			return a.chooseWorker(ws, id, ref, b, cursor, mac), nil
		}
		return a.openTeamStop(ctx, ev, id, b, f, cursor, mac)
	case "c", "e":
		role := f.Step
		if f.Kind == "" {
			role = stopRole(stopOr(rowStops(a.teamRows(ws, b, id)), a.cursor(ws, id)))
		}
		switch {
		case role == "" || f.Kind != "" && f.Kind != formRole:
		case combo == "e":
			return a.openTexts(ctx, ws, id, b, role, mac)
		default:
			a.changeRole(ws, id, b, role)
		}
	case "x":
		return a.councilKey(ws, id, b, f, formExperts, mac), nil
	case "g":
		return a.councilKey(ws, id, b, f, formDecides, mac), nil
	case "p":
		return a.openInvite(ctx, ws, id, b, mac)
	case "n":
		return a.askNewAgent(ws, id, ref, b, mac), nil
	case "r":
		return a.newRole(ctx, ev, id, b, mac)
	case "esc":
		if f.Kind != "" {
			return a.closeTeamForm(ctx, ws, id, ref, b, mac)
		}
		return a.show(ctx, ws, boardPage(b.ID), mac)
	case "cmd+n":
		return a.show(ctx, ws, pageIdea, mac)
	}
	return nil, nil
}

func teamCursor(id string, f pageForm) string {
	if f.Kind == formRole {
		return id + roleCursor
	}
	return id
}

func (a *app) formOrigin(ws, id string) string {
	if a.form(ws, id).Kind == formRole {
		return ""
	}
	return fromTable
}

func (a *app) changeRole(ws, id string, b Board, role string) {
	if r, ok := roleOf(b, role); ok {
		f := a.roleForm(ws, r)
		f.At = a.formOrigin(ws, id)
		a.setForm(ws, id, f)
	}
}

func (a *app) leaveRole(ctx context.Context, ws, id, ref string, b Board) (any, error) {
	a.setForm(ws, id, pageForm{})
	if _, q := pageQuery(ref); len(q) > 0 {
		return a.show(ctx, ws, teamPage(b.ID), true)
	}
	return nil, a.focusKeys(ctx, ws, id)
}

func (a *app) teamStops(ws, id string, b Board, f pageForm) (stops []string, cursor string) {
	if role, ok := roleOf(b, f.Step); ok && f.Kind == formFill {
		d := a.draftOf(ws, b, role, f)
		stops = append(gridStops(a.agentChoices(ws, d, f)), gridStops(a.otherChoices(ws, d, f))...)
		return stops, cmp.Or(f.Cursor, stopOr(stops, ""))
	} else if ok && f.Kind == formRole {
		return rowStops(append(a.roleBody(ws, b, role), a.roleSide(ws, b, role)...)), a.cursor(ws, id+roleCursor)
	}
	if isCouncilForm(f.Kind) {
		stops = a.councilStops(ws, b, f)
		return stops, cmp.Or(f.Cursor, stopOr(stops, ""))
	}
	if f.Kind != "" {
		return nil, ""
	}
	stops = rowStops(a.teamRows(ws, b, id))
	return stops, stopOr(stops, a.cursor(ws, id))
}

func (a *app) moveTeam(ws, id, ref string, b Board, delta int) {
	f := a.teamForm(ws, id, ref, b, true)
	stops, at := a.teamStops(ws, id, b, f)
	next := stepStop(stops, at, delta)
	switch {
	case isCouncilForm(f.Kind) || f.Kind == formFill:
		a.editForm(ws, id, func(f *pageForm) { f.Cursor = next })
	case f.Kind == formRole && at == "" && len(stops) > 0:
		a.moveCursor(ws, id+roleCursor, func(string) string { return stops[0] })
	case f.Kind == "" || f.Kind == formRole:
		a.moveCursor(ws, teamCursor(id, f), func(string) string { return next })
	}
}

func (a *app) openTeamStop(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, f pageForm, target string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	if step, ok := strings.CutPrefix(target, rowStep); ok {
		return a.showStep(ctx, ws, b, step, mac)
	}
	for prefix, kind := range map[string]string{choiceExperts: formExperts, choiceDecides: formDecides} {
		if step, ok := strings.CutPrefix(target, prefix); ok {
			return a.openCouncilForm(ws, id, b, f, step, kind, mac), nil
		}
	}
	switch {
	case strings.HasPrefix(target, fillPrefix):
		return a.openRole(ws, id, b, stopRole(target), mac), nil
	case strings.HasPrefix(target, textsPrefix):
		return a.openTexts(ctx, ws, id, b, stopRole(target), mac)
	case strings.HasPrefix(target, assignPrefix):
		return nil, a.assignShown(ctx, ev, b, target)
	case target == rowChange:
		a.changeRole(ws, id, b, f.Step)
		return nil, nil
	}
	if out, handled, err := a.openPeopleStop(ctx, ws, id, b, target, mac); handled {
		return out, err
	}
	if rest, ok := strings.CutPrefix(target, roleRowPrefix); ok {
		_, agent, _ := strings.Cut(rest, ":")
		target = agentPage(agent, b.ID)
	}
	if kind, _ := pageOf(target); kind != kindAgent && kind != kindCard {
		return nil, nil
	}
	return a.show(ctx, ws, target, mac)
}

func (a *app) openRole(ws, id string, b Board, role string, mac bool) any {
	r, ok := roleOf(b, role)
	if !ok {
		return nil
	}
	if !mac {
		return openPage(rolePage(b.ID, r.ID))
	}
	a.moveCursor(ws, id, func(string) string { return fillPrefix + r.ID })
	a.moveCursor(ws, id+roleCursor, func(string) string { return "" })
	a.setForm(ws, id, pageForm{Kind: formRole, Step: r.ID})
	return nil
}

func (a *app) showRole(ctx context.Context, ws string, b Board, role string, mac bool) (any, error) {
	team := teamPage(b.ID)
	if out := a.openRole(ws, team, b, role, mac); !mac {
		return out, nil
	}
	return a.show(ctx, ws, team, mac)
}

func (a *app) chooseWorker(ws, id, ref string, b Board, choice string, mac bool) any {
	f := a.teamForm(ws, id, ref, b, mac)
	if isCouncilForm(f.Kind) {
		a.chooseCouncil(ws, id, b, f, choice)
		return nil
	}
	role, ok := roleOf(b, f.Step)
	if !ok || f.Kind != formFill {
		return nil
	}
	now := a.workers(ws, role)
	if choice == choiceNewAgent {
		d := a.draftOf(ws, b, role, f)
		return a.openNewAgent(ws, id, b, pageForm{Kind: formNewAgent, Step: role.ID, At: f.At, Base: d.base, Draft: d.draft}, mac)
	}
	a.editForm(ws, id, func(cur *pageForm) {
		if cur.Kind != formFill {
			*cur = f
		}
		if !lists.SameMembers(now, cur.Base) {
			cur.Base, cur.Draft = now, slices.Clone(now)
		}
		cur.Cursor = choice
		cur.choose(choice)
	})
	return nil
}

func (a *app) askNewAgent(ws, id, ref string, b Board, mac bool) any {
	switch a.teamForm(ws, id, ref, b, mac).Kind {
	case formNewAgent:
		return nil
	case formFill:
		return a.chooseWorker(ws, id, ref, b, choiceNewAgent, mac)
	case formRole:
		r, _ := roleOf(b, a.teamForm(ws, id, ref, b, mac).Step)
		f := a.roleForm(ws, r)
		f.Kind = formNewAgent
		return a.openNewAgent(ws, id, b, f, mac)
	}
	return a.openNewAgent(ws, id, b, pageForm{Kind: formNewAgent}, mac)
}

func (a *app) openNewAgent(ws, id string, b Board, f pageForm, mac bool) any {
	if mac {
		a.setForm(ws, id, f)
		return nil
	}
	page := newAgentPage(b.ID, f.Step)
	a.setForm(ws, page, f)
	return openPage(page)
}

func (a *app) closeTeamForm(ctx context.Context, ws, id, ref string, b Board, mac bool) (any, error) {
	f := a.teamForm(ws, id, ref, b, mac)
	role, onRole := roleOf(b, f.Step)
	switch {
	case onRole && f.Kind == formNewAgent:
		return a.backToRole(ctx, ws, id, b, f, mac)
	case onRole && f.At == fromTable && mac:
		a.setForm(ws, id, pageForm{})
		return nil, a.focusKeys(ctx, ws, id)
	case onRole && f.Kind != formRole && mac:
		a.setForm(ws, id, pageForm{Kind: formRole, Step: role.ID})
		return nil, a.focusKeys(ctx, ws, id)
	case onRole && f.Kind != formRole:
		a.setForm(ws, id, pageForm{})
		if page := rolePage(b.ID, role.ID); page != id {
			return replacePage(page), nil
		}
		return nil, nil
	case mac:
		return a.leaveRole(ctx, ws, id, ref, b)
	}
	a.setForm(ws, id, pageForm{})
	if id == teamPage(b.ID) {
		return nil, nil
	}
	return replacePage(teamPage(b.ID)), nil
}

func (a *app) backToRole(ctx context.Context, ws, id string, b Board, f pageForm, mac bool) (any, error) {
	f = pageForm{Kind: formFill, Step: f.Step, At: f.At, Base: f.Base, Draft: f.Draft, Cursor: f.Cursor}
	if !mac {
		a.setForm(ws, id, pageForm{})
		a.setForm(ws, rolePage(b.ID, f.Step), f)
		return replacePage(rolePage(b.ID, f.Step)), nil
	}
	a.setForm(ws, id, f)
	return nil, a.focusKeys(ctx, ws, id)
}

func (a *app) focusKeys(ctx context.Context, ws, id string) error {
	return a.focusNode(ctx, ws, id, keysNode)
}

func (a *app) focusNode(ctx context.Context, ws, id, node string) error {
	if a.uiHost == nil {
		return nil
	}
	page := id
	if from, _ := ctx.Value(originKey{}).(string); factoryapi.WithSession(from, "") == id {
		page = from
	}
	a.renderView(ctx, ws, page)
	return a.uiHost.FocusNode(ctx, ws, factorySection, viewSlot(page), id+"/"+node)
}

func (a *app) makeAgent(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, mac bool) (any, error) {
	ws := ev.WorkspaceID
	f, fields := a.teamForm(ws, id, ref, b, mac), fieldsValue(ev.Value)
	runtime := cmp.Or(fields[id+"/form/runtime"], f.Runtime, defaultRuntime)
	model, effort := fields[id+"/form/model"], fields[id+"/form/effort"]
	instructions := fields[id+"/form/instructions"]
	steps, knowledge := splitNames(fields[id+"/form/steps"]), splitNames(fields[id+"/form/knowledge"])
	args := agentWriteArgs{Name: fields[id+"/form/name"], Roles: splitNames(fields[id+"/form/roles"]), Runtime: &runtime, Model: &model, Effort: &effort, Instructions: &instructions, Steps: &steps, Knowledge: &knowledge}
	role, onRole := roleOf(b, f.Step)
	if onRole {
		if err := a.keepWorkers(ctx, ev, b, role, args); err != nil {
			return nil, err
		}
	}
	out, err := a.run(ctx, ev, cmdid.FactoryAgentWrite, args)
	if err != nil {
		return nil, err
	}
	ag, ok := out.(agentView)
	if !ok {
		return a.closeTeamForm(ctx, ws, id, ref, b, mac)
	}
	if !onRole {
		a.setForm(ws, id, pageForm{})
		if !mac {
			return replacePage(agentPage(ag.ID, b.ID)), nil
		}
		return a.show(ctx, ws, agentPage(ag.ID, b.ID), mac)
	}
	f.Draft, f.Cursor = withAgent(f.Draft, ag.address()), string(ag.address())
	return a.backToRole(ctx, ws, id, b, f, mac)
}

func (a *app) keepWorkers(ctx context.Context, ev pluginsdk.UIEvent, b Board, r Role, args agentWriteArgs) error {
	var ag Agent
	if err := args.apply(&ag); err != nil {
		return err
	}
	if !fills(ag, r) {
		return nil
	}
	now := append([]Address{}, a.workers(ev.WorkspaceID, r)...)
	_, err := a.run(ctx, ev, cmdid.FactoryFill, fillArgs{Board: b.ID, Role: r.ID, Agents: addressSet(now), Expect: &now})
	return err
}
