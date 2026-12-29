package main

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/lists"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	actionChoose = "choose"
	actionApply  = "apply"

	choiceNobody     = "nobody"
	choiceMoreAgents = "moreAgents"
	choiceMoreModels = "moreModels"
	choiceNewAgent   = "newAgent"

	agentsShown = 3
	formGap     = 8

	wordDoes       = "Who does it"
	wordGiveAccess = "Assign and give access"

	textOwnAgent = "Project agents have their own instructions, memory and wiki pages."
)

type roleDraft struct {
	board   Board
	role    Role
	base    []Address
	draft   []Address
	changed bool
}

func (a *app) roleForm(ws string, r Role) pageForm {
	now := a.workers(ws, r)
	return pageForm{Kind: formFill, Step: r.ID, Base: now, Draft: slices.Clone(now)}
}

func (a *app) draftOf(ws string, b Board, r Role, f pageForm) roleDraft {
	now := a.workers(ws, r)
	if !lists.SameMembers(now, f.Base) {
		return roleDraft{board: b, role: r, base: now, draft: now, changed: true}
	}
	return roleDraft{board: b, role: r, base: f.Base, draft: f.Draft}
}

func (d roleDraft) ready() bool {
	return !d.changed && !lists.SameMembers(d.base, d.draft)
}

func (f *pageForm) choose(choice string) {
	switch choice {
	case choiceMoreAgents:
		f.MoreAgents = !f.MoreAgents
	case choiceMoreModels:
		f.MoreModels = !f.MoreModels
	case choiceNobody:
		f.Draft = nil
	default:
		addr := Address(choice)
		switch {
		case !isAgentAddress(addr):
			f.Draft = []Address{addr}
		case slices.Contains(f.Draft, addr):
			f.Draft = slices.DeleteFunc(slices.Clone(f.Draft), func(x Address) bool { return x == addr })
		default:
			f.Draft = withAgent(f.Draft, addr)
		}
	}
}

func withAgent(draft []Address, addr Address) []Address {
	out := slices.DeleteFunc(slices.Clone(draft), func(x Address) bool { return !isAgentAddress(x) || x == addr })
	return append(out, addr)
}

func (a *app) roleFormView(ws, id string, b Board, r Role, f pageForm, mac bool) sdui.Node {
	d := a.draftOf(ws, b, r, f)
	agents, others := a.agentChoices(ws, d, f), a.otherChoices(ws, d, f)
	persons := a.peopleChoices(ws, d)
	first, second := choiceList(id+"/form/agents", agents), choiceList(id+"/form/others", others)
	people := choiceList(id+"/form/people", persons)
	who := a.roleSentence(ws, b, d.base)
	foot := sdui.WithGap(sdui.VStack(append([]sdui.Node{sdui.Divider()}, a.applyRows(ws, id, b, d, mac)...)...), formGap)
	lists := func() sdui.Node {
		all := []sdui.Node{sdui.WithGap(sdui.VStack(first, sdui.MutedText(textOwnAgent)), formGap)}
		if len(persons) > 0 {
			all = append(all, people)
		}
		return sdui.WithGap(sdui.VStack(append(all, second)...), 2*formGap)
	}
	if !mac {
		header := sdui.Header(r.Title, sdui.HeaderProps{Meta: who, Large: true})
		return sdui.VStack(sdui.Scroll(sdui.VStack(header, lists())), foot)
	}
	cursor := stopOr(slices.Concat(gridStops(agents), gridStops(persons), gridStops(others)), f.Cursor)
	first, people, second = first.WithFocus(cursor), people.WithFocus(cursor), second.WithFocus(cursor)
	head := sdui.VStack(sdui.HStack(sdui.StrongText(wordDoes), sdui.Spacer(), closeFormButton(id)), sdui.MutedText(who))
	return sdui.WithInset(sdui.WithGap(sdui.VStack(head, sdui.FitScroll(lists()), foot), 2*formGap), sdui.InsetPage)
}

func closeFormButton(id string) sdui.Node {
	return sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/close", "Close", "xmark"), actionCloseForm), sdui.VariantGhost))
}

func choiceList(id string, items []sdui.Item) sdui.Node {
	return sdui.WithPickLocal(sdui.WithAction(sdui.List(id, items, ""), actionChoose))
}

func (a *app) roleSentence(ws string, b Board, who []Address) string {
	if len(who) == 0 {
		return "Nobody has this role on " + b.Title + "."
	}
	verb := " has"
	if len(who) > 1 || who[0] == a.myAddress() {
		verb = " have"
	}
	names := a.workersText(ws, who)
	if isPerson(who[0]) {
		names = upperFirst(names)
	}
	return names + verb + " this role on " + b.Title + "."
}

func (a *app) agentChoices(ws string, d roleDraft, f pageForm) []sdui.Item {
	items := []sdui.Item{{ID: "agents", Label: "Project agents", Section: true, Strong: true}}
	var first, rest []Agent
	for _, ag := range a.store.agents(ws) {
		if hasRole(ag, d.role) || slices.Contains(d.base, ag.address()) {
			first = append(first, ag)
		} else {
			rest = append(rest, ag)
		}
	}
	hidden := 0
	for i, ag := range append(first, rest...) {
		if i >= max(agentsShown, len(first)) && !f.MoreAgents && !slices.Contains(d.draft, ag.address()) {
			hidden++
			continue
		}
		items = append(items, a.agentChoice(ws, d, ag))
	}
	switch {
	case hidden > 0:
		items = append(items, plainChoice(choiceMoreAgents, "Show "+countNoun(hidden, "more agent"), "chevron.right"))
	case f.MoreAgents:
		items = append(items, plainChoice(choiceMoreAgents, "Show fewer agents", "chevron.down"))
	}
	return append(items, plainChoice(choiceNewAgent, "New agent for "+d.role.Title+"…", "plus"))
}

func (a *app) agentChoice(ws string, d roleDraft, ag Agent) sdui.Item {
	about := titleCase(ag.Runtime)
	if about == "" {
		about = titleCase(defaultRuntime)
	}
	if !hasRole(ag, d.role) && len(ag.Roles) > 0 {
		about = strings.Join(ag.Roles, ", ")
	}
	parts := []string{about}
	if notes := a.notesWord(ag); notes != "" {
		parts = append(parts, notes)
	}
	if a.runtimeNote(ws, ag.Runtime) != "" {
		parts = append(parts, titleCase(ag.Runtime)+" is unavailable on this Mac")
	}
	item := choiceRow(string(ag.address()), ag.Name, strings.Join(parts, keySeparator), slices.Contains(d.draft, ag.address()), true)
	if words := a.agentWords(ws, ag); len(words) > 0 {
		now := sdui.GridNow{Text: words[0].line(), Tone: words[0].Tone}
		item.Grid.Now, item.Caption = []sdui.GridNow{now}, now.Text
	}
	return item
}

func (a *app) otherChoices(ws string, d roleDraft, f pageForm) []sdui.Item {
	has := func(addr Address) bool { return slices.Contains(d.draft, addr) }
	you := userLocal
	if len(d.base) == 1 && isUserAddress(d.base[0]) {
		you = d.base[0]
	}
	items := []sdui.Item{{ID: "others", Label: "Other choices", Section: true, Strong: true}}
	people := a.peopleChoices(ws, d)
	if len(people) == 0 {
		items = append(items, choiceRow(string(you), a.whoDid(ws, you), "Cards wait for you in Needs you", has(you), false))
	}
	inPeople := func(addr Address) bool {
		return slices.ContainsFunc(people, func(it sdui.Item) bool { return it.ID == string(addr) })
	}
	models, about := a.modelChoices(ws), textBareModel
	if len(a.cachedRuntimes(ws)) > 0 {
		about = "Not on this Mac now"
	}
	for _, addr := range d.base {
		if !isAgentAddress(addr) && addr != you && !inPeople(addr) && !slices.Contains(models, addr) {
			models = append(models, addr)
			items = append(items, choiceRow(string(addr), a.workerName(ws, addr), about, has(addr), false))
		}
	}
	hidden := 0
	for i, addr := range models {
		runtime, _ := modelOf(addr)
		switch {
		case slices.ContainsFunc(items, func(it sdui.Item) bool { return it.ID == string(addr) }):
		case i > 0 && !f.MoreModels && !has(addr) && !slices.Contains(d.base, addr):
			hidden++
		default:
			items = append(items, choiceRow(string(addr), a.workerName(ws, addr)+runtimeSuffix(runtime), textBareModel, has(addr), false))
		}
	}
	switch {
	case hidden > 0:
		items = append(items, plainChoice(choiceMoreModels, "More models…", "chevron.right"))
	case f.MoreModels:
		items = append(items, plainChoice(choiceMoreModels, "Fewer models", "chevron.down"))
	}
	return append(items, choiceRow(choiceNobody, "Leave unassigned", textCardsWait, len(d.draft) == 0, false))
}

// peopleChoices is empty while the owner is alone: the picker then has only the row of the owner.
func (a *app) peopleChoices(ws string, d roleDraft) []sdui.Item {
	if a.folks == nil {
		return nil
	}
	members, _ := a.folks.Of(ws)
	shown := contract.Others(members, "")
	for _, addr := range slices.Concat(d.base, d.draft) {
		if isPerson(addr) && memberAt(shown, addr).ID == "" {
			m, _ := a.folks.Named(ws, personOf(addr))
			m.ID, m.Gone = personOf(addr), true
			shown = append(shown, m)
		}
	}
	if len(shown) == 0 {
		return nil
	}
	has := func(addr Address) bool { return slices.Contains(d.draft, addr) }
	gives := a.me == nil || givesAccess(a.me.by)
	owner := "Cards wait for you in Needs you"
	if a.me != nil {
		owner = "Cards wait for them in Needs you"
	}
	you := userLocal
	if len(d.base) == 1 && isUserAddress(d.base[0]) {
		you = d.base[0]
	}
	items := []sdui.Item{
		{ID: "people", Label: "People", Section: true, Strong: true},
		choiceRow(string(you), a.whoDid(ws, you), owner, has(you), false),
	}
	for _, m := range shown {
		addr := personAddress(m.ID)
		name, note := cmp.Or(m.Name, namelessPerson), roleNote(m, d.board, gives)
		if addr == a.myAddress() {
			name, note = "You", cmp.Or(note, "Cards wait for you in Needs you")
		}
		item := choiceRow(string(addr), upperFirst(name), joinRow(handleWord(m), note), has(addr), false)
		if _, err := roleAccess(m, d.board.ID, true, gives); err != nil && !has(addr) && !slices.Contains(d.base, addr) {
			item.Disabled, item.Grid.Still = true, true
		}
		items = append(items, item)
	}
	return items
}

func handleWord(m contract.Member) string {
	if m.Handle == "" {
		return ""
	}
	return "@" + m.Handle
}

// accessOf is the person who gets access together with the role. The button then says so, and its press is the yes to it.
func (a *app) accessOf(ws string, d roleDraft) (contract.Member, bool) {
	if len(d.draft) != 1 || !isPerson(d.draft[0]) || !d.ready() || a.folks == nil {
		return contract.Member{}, false
	}
	m, err := a.folks.Named(ws, personOf(d.draft[0]))
	if err != nil {
		return contract.Member{}, false
	}
	write, err := roleAccess(m, d.board.ID, true, a.me == nil || givesAccess(a.me.by))
	return m, write && err == nil
}

func (a *app) modelChoices(ws string) []Address {
	var first, rest []Address
	for _, r := range a.cachedRuntimes(ws) {
		if !r.Usable {
			continue
		}
		for _, m := range pickerModels(r) {
			addr := Address(addrModel + ":" + r.Name + "/" + m)
			if r.Name == defaultRuntime {
				first = append(first, addr)
			} else {
				rest = append(rest, addr)
			}
		}
	}
	return append(first, rest...)
}

func choiceRow(id, label, detail string, on, many bool) sdui.Item {
	icon, tone := "circle", ""
	if many {
		icon = "square"
	}
	switch {
	case on && many:
		icon, tone = "checkmark.square.fill", toneAccent
	case on:
		icon, tone = "largecircle.fill.circle", toneAccent
	}
	return sdui.Item{ID: id, Label: label, Detail: detail, Icon: icon, Tone: tone, Grid: &sdui.ItemGrid{Label: label, Detail: detail, Wide: true}}
}

func plainChoice(id, label, icon string) sdui.Item {
	return sdui.Item{ID: id, Label: label, Icon: icon, Grid: &sdui.ItemGrid{Label: label, Wide: true}}
}

func (a *app) applyRows(ws, id string, b Board, d roleDraft, mac bool) []sdui.Node {
	apply := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/apply", applyWord(d), ""), actionApply), sdui.VariantPrimary), "cmd+return")
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	if !mac {
		apply = sdui.WithFill(apply)
	}
	var rows []sdui.Node
	who, access := a.accessOf(ws, d)
	switch {
	case access:
		rows = append(rows, accessWarning(who, b)...)
		apply.Props["label"] = wordGiveAccess
	case d.changed:
		rows = append(rows, sdui.WithTone(sdui.Text("The role changed in the meantime. This is who has it now; choose again."), toneWarning))
	case d.ready():
		rows = append(rows, sdui.Text(a.applySentence(ws, d)), sdui.MutedText(a.stayingSentence(ws, b, d)))
	}
	if !d.ready() {
		apply = sdui.WithDisabled(apply)
	}
	if access && mac {
		return append(rows, sdui.WithWrap(spaced(apply, cancel)))
	}
	return append(rows, sdui.HStack(apply, cancel))
}

func (d roleDraft) removed() []Address {
	return slices.DeleteFunc(slices.Clone(d.base), func(addr Address) bool { return slices.Contains(d.draft, addr) })
}

func (d roleDraft) replacesAll() bool {
	return len(d.base) > 0 && len(d.draft) > 0 && len(d.removed()) == len(d.base)
}

func applyWord(d roleDraft) string {
	if d.ready() && d.replacesAll() && isAgentAddress(d.base[0]) {
		return "Replace " + countNoun(len(d.base), "agent")
	}
	return "Apply changes"
}

func (a *app) applySentence(ws string, d roleDraft) string {
	switch {
	case len(d.draft) == 0:
		return "Nobody will take new cards. They wait until you assign the role."
	case d.replacesAll():
		return a.workersText(ws, d.draft) + " will replace " + a.objectText(ws, d.base) + "."
	case len(d.draft) == 1:
		only := ""
		if len(d.base) > 1 {
			only = "Only "
		}
		return only + a.workersText(ws, d.draft) + " will take new cards."
	}
	return a.workersText(ws, d.draft) + " will take new cards."
}

func (a *app) objectText(ws string, addrs []Address) string {
	if len(addrs) == 1 && addrs[0] == a.myAddress() {
		return "you"
	}
	return a.workersText(ws, addrs)
}

func (a *app) stayingSentence(ws string, b Board, d roleDraft) string {
	cards := a.roleCards(ws, b, d.role)
	var parts []string
	for _, addr := range d.removed() {
		held := cards.held[addr]
		if len(held) == 0 {
			continue
		}
		numbers := make([]string, 0, len(held))
		for _, c := range held {
			numbers = append(numbers, "#"+cardNo(c))
		}
		if isHuman(addr) {
			parts = append(parts, texts.And(numbers)+oneOrMany(len(held), " stays", " stay")+" with "+a.whoName(ws, addr)+".")
			continue
		}
		parts = append(parts, a.workerName(ws, addr)+" will finish its step on "+texts.And(numbers)+".")
	}
	return strings.Join(append(parts, "Other boards stay the same."), " ")
}

func (a *app) applyRole(ctx context.Context, ev pluginsdk.UIEvent, b Board, r Role, f pageForm) (done bool, err error) {
	d := a.draftOf(ev.WorkspaceID, b, r, f)
	if !d.ready() {
		return false, errRoleChanged
	}
	expect := append([]Address{}, d.base...)
	args := fillArgs{Board: b.ID, Role: r.ID, Expect: &expect, Edit: &b.Edit, GiveAccess: f.Access}
	if len(d.draft) == 1 && !isAgentAddress(d.draft[0]) {
		args.Filler = d.draft[0]
	} else {
		args.Agents = addressSet(d.draft)
	}
	if _, err := a.run(ctx, ev, cmdid.FactoryFill, args); err != nil {

		return false, err
	}
	return true, nil
}

func (a *app) assignShown(ctx context.Context, ev pluginsdk.UIEvent, b Board, target string) error {
	parts := strings.SplitN(target, ":", 4)
	if len(parts) != 4 {
		return errRoleNotFound
	}
	expect := []Address{}
	if parts[3] != "" {
		expect = append(expect, Address(parts[3]))
	}
	_, err := a.run(ctx, ev, cmdid.FactoryFill, fillArgs{Board: b.ID, Role: parts[1], Agents: agentSet([]string{parts[2]}), Expect: &expect})
	return err
}

func addressSet(addrs []Address) *[]string {
	ids := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		ids = append(ids, string(addr))
	}
	return agentSet(ids)
}
