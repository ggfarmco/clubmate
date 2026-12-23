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

	agentHelpText = "Instructions are the agent's prompt: who it is and how it works. Its memory grows from retros; add notes on its profile (N). Knowledge lists wiki pages it reads."
	newRoleText   = "I want to add a role to this board. Ask me what the role does, which steps it works on and who fills it."

	formFill     = "fill"
	formNewAgent = "newAgent"
	formResult   = "result"

	queryRole = "role"
	queryForm = "form"
	formAgent = "agent"

	runtimeTimeout = 3 * time.Second
)

var (
	teamKeys    = []string{"p", "n", "r", "shift+b", "shift+t", "shift+w", "shift+j", "esc", "cmd+n"}
	teamMacKeys = append([]string{"j", "k", "up", "down", "return", "c", "e", "x", "g"}, teamKeys...)
)

func roleKeyLine(b Board, r Role) string {
	line := []string{"j k move", "↩ select", "E instructions"}
	for _, k := range [][2]string{{formExperts, "X experts"}, {formDecides, "G who decides"}} {
		if slices.ContainsFunc(roleSteps(b, r), func(s Step) bool { return councilBlocked(s, k[0]) == "" }) {
			line = append(line, k[1])
		}
	}
	return strings.Join(append(line, "⌘↩ apply", "Esc cancel"), keySeparator)
}

func teamKeyLine(b Board, f pageForm) string {
	form := f.Kind
	switch form {
	case formFill:
		r, _ := roleOf(b, f.Step)
		return roleKeyLine(b, r)
	case formTexts:
		return textsKeyLine
	case formNewAgent:
		return "⌘↩ make · Esc cancel"
	case formExperts:
		return expertsKeyLine
	case formDecides:
		return decidesKeyLine
	}
	if isPeopleForm(form) {
		return peopleKeyLine(form)
	}
	return "j k move · ↩ open · C change role · E instructions · N new agent · P invite a person"
}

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
	case q.Get(queryForm) == formTexts && known && !a.watches():
		f = a.newTextsForm(b, r)
		a.setForm(ws, id, f)
		return f
	case mac:
		return f
	case q.Get(queryForm) == formAgent:
		return pageForm{Kind: formNewAgent, Step: r.ID}
	case known:
		return a.roleForm(ws, r)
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
	line := teamKeyLine(b, f)
	if !mac && f.Kind == formFill && known {
		return pageKeys(id, teamKeys, line, a.roleFormView(ws, id, b, role, f, mac))
	}
	if !mac && f.Kind == formTexts && known {
		return pageKeys(id, teamKeys, line, a.textsFormView(ws, id, b, role, f, mac))
	}
	if !mac && isCouncilForm(f.Kind) {
		return pageKeys(id, teamKeys, line, a.councilFormView(ws, id, b, f, mac))
	}
	if !mac && f.Kind == formNewAgent {
		return pageKeys(id, teamKeys, line, sdui.VStack(sdui.Header(newAgentTitle(role), sdui.HeaderProps{Meta: b.Title, Large: true}), sdui.Scroll(a.newAgentForm(ws, id, role, f))))
	}
	if !mac && isPeopleForm(f.Kind) {
		return pageKeys(id, teamKeys, line, a.peopleFormView(ws, id, b, f, mac))
	}
	invite := sdui.WithAction(sdui.Button(id+"/invite", "Invite…", "plus"), actionInvite)
	add := sdui.WithAction(sdui.Button(id+"/new", "New agent", "plus"), actionNewAgent)
	newRole := sdui.WithAction(sdui.Button(id+"/role", "New role…", "plus.bubble"), actionNewRole)
	head := []sdui.Node{a.teamHeader(ws, b, invite, add, newRole), boardViews(b, id)}
	rows := a.teamRows(ws, b, id, a.store.agents(ws))
	list := sdui.WithPickLocal(sdui.WithAction(sdui.List(id+"/roles", rows, ""), actionTeamRow))
	if !mac {
		return pageKeys(id, teamKeys, line, sdui.Scroll(sdui.VStack(append(head, list)...)))
	}
	var side sdui.Node
	switch {
	case f.Kind == formFill && known:
		side = sdui.WithAside(sdui.Split("horizontal", sdui.Scroll(list.WithMarked(fillPrefix+f.Step)), a.roleFormView(ws, id, b, role, f, mac)))
	case f.Kind == formTexts && known:
		side = sdui.WithAside(sdui.Split("horizontal", sdui.Scroll(list.WithMarked(textsPrefix+f.Step)), a.textsFormView(ws, id, b, role, f, mac)))
	case isCouncilForm(f.Kind):
		side = sdui.WithAside(sdui.Split("horizontal", sdui.Scroll(list.WithMarked(fillPrefix+f.Step)), a.councilFormView(ws, id, b, f, mac)))
	case f.Kind == formNewAgent:
		side = sdui.Split("horizontal", sdui.Scroll(list), sdui.Scroll(sdui.VStack(sdui.StrongText(newAgentTitle(role)), a.newAgentForm(ws, id, role, f))))
	case isPeopleForm(f.Kind):
		side = sdui.WithAside(sdui.Split("horizontal", sdui.Scroll(list.WithMarked(f.row())), a.peopleFormView(ws, id, b, f, mac)))
	default:
		side = sdui.Scroll(list.WithFocus(stopOr(gridStops(rows), a.cursor(ws, id))))
	}
	return pageKeys(id, teamMacKeys, line, sdui.VStack(append(head, side)...))
}

func (a *app) teamHeader(ws string, b Board, actions ...sdui.Node) sdui.Node {
	cards := a.store.cards(ws, b.ID)
	working := 0
	for _, c := range cards {
		if c.State == stateWorking || c.State == stateParts || c.State == stateCouncil {
			working++
		}
	}
	meta := "No cards in progress"
	if working > 0 {
		meta = countNoun(working, "card") + " in progress"
	}
	props := sdui.HeaderProps{Icon: "square.grid.3x2", Meta: meta, Large: true}
	switch n := a.boardNeedCount(ws, cards, b.ID); {
	case n == 0 || a.watches():
	case n == 1:
		props.Badges = []sdui.HeaderBadge{{Text: "1 needs you", Tone: toneWarning}}
	default:
		props.Badges = []sdui.HeaderBadge{{Text: strconv.Itoa(n) + " need you", Tone: toneWarning}}
	}
	return sdui.WithInline(sdui.Header(b.Title, props, actions...))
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
	case actionTeamRow:
		target, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if mac {
			a.moveCursor(ws, id, func(string) string { return target })
		}
		return a.openTeamStop(ctx, ev, id, b, target, mac)
	case actionChoose:
		choice, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		return a.chooseRow(ctx, ws, id, ref, b, choice, mac)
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
		a.moveTeam(ws, id, b, 1)
	case "k", "up":
		a.moveTeam(ws, id, b, -1)
	case "return":
		if f.Kind == formNewAgent || f.Kind == formTexts || isPeopleForm(f.Kind) {
			return nil, nil
		}
		stops, cursor := a.teamStops(ws, id, b, f)
		if !slices.Contains(stops, cursor) {
			a.moveTeam(ws, id, b, 0)
			return nil, nil
		}
		if f.Kind == formFill || isCouncilForm(f.Kind) {
			return a.chooseRow(ctx, ws, id, ref, b, cursor, mac)
		}
		return a.openTeamStop(ctx, ev, id, b, cursor, mac)
	case "c":
		stops, cursor := a.teamStops(ws, id, b, f)
		if role := stopRole(stopOr(stops, cursor)); f.Kind == "" && role != "" {
			return a.openRole(ws, id, b, role, mac), nil
		}
	case "e":
		if f.Kind == formFill {
			return a.openTexts(ctx, ws, id, b, f.Step, f, mac)
		}
		stops, cursor := a.teamStops(ws, id, b, f)
		if role := stopRole(stopOr(stops, cursor)); f.Kind == "" && role != "" {
			return a.openTexts(ctx, ws, id, b, role, f, mac)
		}
	case "x":
		return a.councilKey(ws, id, b, f, formExperts, mac), nil
	case "g":
		return a.councilKey(ws, id, b, f, formDecides, mac), nil
	case "p":
		return a.openPeopleForm(ctx, ws, id, b, pageForm{Kind: formInvite}, mac)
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

func (a *app) teamStops(ws, id string, b Board, f pageForm) (stops []string, cursor string) {
	if role, ok := roleOf(b, f.Step); ok && f.Kind == formFill {
		d := a.draftOf(ws, b, role, f)
		stops = slices.Concat([]string{textsPrefix + role.ID}, gridStops(a.agentChoices(ws, d, f)), gridStops(a.otherChoices(ws, d, f)), gridStops(a.stepChoices(ws, b, role, f.At)))
		return stops, cmp.Or(f.Cursor, firstChoice(stops))
	}
	if isCouncilForm(f.Kind) {
		stops = a.councilStops(ws, b, f)
		return stops, cmp.Or(f.Cursor, stopOr(stops, ""))
	}
	stops = gridStops(a.teamRows(ws, b, id, a.store.agents(ws)))
	return stops, cmp.Or(a.cursor(ws, id), stopOr(stops, ""))
}

func (a *app) moveTeam(ws, id string, b Board, delta int) {
	f := a.form(ws, id)
	stops, _ := a.teamStops(ws, id, b, f)
	if isCouncilForm(f.Kind) {
		a.editForm(ws, id, func(f *pageForm) { f.Cursor = stepStop(stops, f.Cursor, delta) })
		return
	}
	if f.Kind == formFill {
		a.editForm(ws, id, func(f *pageForm) { f.Cursor = stepStop(stops, cmp.Or(f.Cursor, firstChoice(stops)), delta) })
		return
	}
	if f.Kind == "" {
		a.moveCursor(ws, id, func(at string) string { return stepStop(stops, at, delta) })
	}
}

func (a *app) openTeamStop(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, target string, mac bool) (any, error) {
	ws := ev.WorkspaceID
	switch {
	case strings.HasPrefix(target, fillPrefix):
		return a.openRole(ws, id, b, stopRole(target), mac), nil
	case strings.HasPrefix(target, textsPrefix):
		return a.openTexts(ctx, ws, id, b, stopRole(target), pageForm{}, mac)
	case strings.HasPrefix(target, assignPrefix):
		return nil, a.assignShown(ctx, ev, b, target)
	}
	if out, handled, err := a.openPeopleStop(ctx, ws, id, b, target, mac); handled {
		return out, err
	}
	if rest, ok := strings.CutPrefix(target, roleRowPrefix); ok {
		_, agent, _ := strings.Cut(rest, ":")
		return a.show(ctx, ws, agentPage(agent, b.ID), mac)
	}
	if kind, _ := pageOf(target); kind != kindAgent {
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
		page := rolePage(b.ID, r.ID)
		a.setForm(ws, page, a.roleForm(ws, r))
		return openPage(page)
	}
	a.moveCursor(ws, id, func(string) string { return fillPrefix + r.ID })
	a.setForm(ws, id, a.roleForm(ws, r))
	return nil
}

func firstChoice(stops []string) string {
	return stops[min(1, len(stops)-1)]
}

func (a *app) chooseRow(ctx context.Context, ws, id, ref string, b Board, choice string, mac bool) (any, error) {
	if strings.HasPrefix(choice, textsPrefix) {
		return a.openTexts(ctx, ws, id, b, stopRole(choice), a.teamForm(ws, id, ref, b, mac), mac)
	}
	return a.chooseWorker(ws, id, ref, b, choice, mac), nil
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
	for prefix, kind := range map[string]string{choiceExperts: formExperts, choiceDecides: formDecides} {
		if step, on := strings.CutPrefix(choice, prefix); on {
			return a.openCouncilForm(ws, id, b, f, step, kind, mac)
		}
	}
	now := a.workers(ws, role)
	if choice == choiceNewAgent {
		d := a.draftOf(ws, b, role, f)
		return a.openNewAgent(ws, id, b, pageForm{Kind: formNewAgent, Step: role.ID, Base: d.base, Draft: d.draft}, mac)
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
	if isCouncilForm(f.Kind) {
		f.Cursor = map[string]string{formExperts: choiceExperts, formDecides: choiceDecides}[f.Kind] + f.At
	}
	if _, ok := roleOf(b, f.Step); ok && (f.Kind == formNewAgent || isCouncilForm(f.Kind) || f.Kind == formTexts && f.Texts.Role) {
		return a.backToRole(ctx, ws, id, b, f, mac)
	}
	a.setForm(ws, id, pageForm{})
	if !mac {
		return replacePage(teamPage(b.ID)), nil
	}
	if _, q := pageQuery(ref); len(q) > 0 {
		return a.show(ctx, ws, teamPage(b.ID), mac)
	}
	return nil, a.focusKeys(ctx, ws, id)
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
