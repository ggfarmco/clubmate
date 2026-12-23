package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	fillPrefix    = "fill:"
	roleRowPrefix = "rolerow:"
	assignPrefix  = "assign:"

	iconAgent  = "person.crop.circle"
	iconModel  = "cpu"
	iconUser   = "person"
	iconNobody = "circle.dashed"
	iconGate   = "checkmark.shield"
	iconWork   = "play.circle"
	iconAlert  = "exclamationmark.circle"

	toneAccent  = "accent"
	toneWarning = "warning"
	toneDanger  = "danger"

	leadAvailable = "Available instead"
	leadPrevious  = "Previous worker"

	textBareModel  = "No agent instructions, memory or wiki"
	textUnassigned = "Unassigned"
	textCardsWait  = "New cards will wait"
	textNoNotes    = "No memory notes yet"

	numbersInLine = 3
)

type roleCards struct {
	held  map[Address][]Card
	loose []Card
}

func (a *app) roleCards(ws string, b Board, r Role) roleCards {
	out := roleCards{held: map[Address][]Card{}}
	held := func(p Card) bool { _, ok := a.store.claim(ws, p.ID); return ok }
	for _, c := range a.withParts(ws, a.store.cards(ws, b.ID), held) {
		s, ok := stepOf(b, c.Step)
		if !ok || s.Role != r.ID || c.State == stateDone || c.State == stateWontDo {
			continue
		}
		cl, claimed := a.store.claim(ws, c.ID)
		switch {
		case claimed:
			out.held[cl.Agent] = append(out.held[cl.Agent], c)
		case c.State == stateAsksYou && isHuman(r.Filler):
			out.held[r.Filler] = append(out.held[r.Filler], c)
		default:
			out.loose = append(out.loose, c)
		}
	}
	return out
}

func (a *app) teamRows(ws string, b Board, page string, agents []Agent) []sdui.Item {
	items := append(a.peopleRows(ws, b, page), sdui.Item{ID: "columns", Label: "Board roles", Section: true, Cells: []sdui.ItemCell{{Text: "Assigned to"}, {Text: "Current cards"}}, Grid: &sdui.ItemGrid{Label: "Board role"}})
	listed := map[Address]bool{}
	for _, r := range b.Roles {
		rows, who := a.roleRows(ws, b, r, agents)
		items = append(items, rows...)
		for _, addr := range who {
			listed[addr] = true
		}
	}
	if a.watches() {
		return items
	}
	rest := slices.DeleteFunc(slices.Clone(agents), func(ag Agent) bool { return listed[ag.address()] })
	if len(rest) == 0 {
		return items
	}
	items = append(items, sdui.Item{ID: "others", Label: "Project agents without a role here", Section: true, Strong: true})
	for _, ag := range rest {
		items = append(items, a.otherAgentRow(ws, b, ag))
	}
	return items
}

func (a *app) roleRows(ws string, b Board, r Role, agents []Agent) (rows []sdui.Item, listed []Address) {
	workers, cards := a.workers(ws, r), a.roleCards(ws, b, r)
	steps := roleSteps(b, r)
	change := "Change"
	if len(workers) == 0 {
		change = "Assign"
	}
	head := sdui.Item{ID: fillPrefix + r.ID, Label: r.Title, Detail: "Change assignment", Icon: "pencil", Grid: &sdui.ItemGrid{Label: r.Title, Detail: strings.Join(stepWords(r, steps), keySeparator), Change: change}}
	if a.watches() {
		head.Detail, head.Icon = head.Grid.Detail, "person.2"
	}
	rows = append(rows, head)
	previous := previousWorkers(workers, cards)
	for _, addr := range workers {
		now := append(a.workerNow(ws, addr, cards.held[addr], false), a.elsewhere(ws, b, addr)...)
		if len(now) == 0 && len(previous) > 0 {
			now = []sdui.GridNow{{Text: "Takes new cards"}}
		}
		rows = append(rows, a.workerRow(ws, b, r, addr, "", now))
	}
	if len(workers) == 0 {
		rows = append(rows, nobodyRow(r, len(steps) > 0))
	}
	for _, addr := range previous {
		rows = append(rows, a.workerRow(ws, b, r, addr, leadPrevious, a.workerNow(ws, addr, cards.held[addr], true)))
	}
	listed = append(slices.Clone(workers), previous...)
	if !a.watches() && !slices.ContainsFunc(workers, isAgentAddress) {
		for _, ag := range agents {
			if hasRole(ag, r) && !slices.Contains(listed, ag.address()) {
				listed = append(listed, ag.address())
				rows = append(rows, a.availableRows(b, r, ag, workers)...)
			}
		}
	}
	rows = append(rows, a.looseRows(ws, r, cards.loose, len(workers) > 0)...)
	for _, s := range steps {
		if s.Gate != nil {
			rows = append(rows, a.gateRow(ws, b, r, s, len(steps) > 1))
		}
	}
	if row, some := textsRow(b, r); some && !a.watches() {
		rows = append(rows, row)
	}
	return rows, listed
}

func previousWorkers(workers []Address, cards roleCards) []Address {
	var out []Address
	for addr := range cards.held {
		if !slices.Contains(workers, addr) {
			out = append(out, addr)
		}
	}
	slices.Sort(out)
	return out
}

func roleSteps(b Board, r Role) []Step {
	var out []Step
	for _, s := range b.Steps {
		if s.Role == r.ID {
			out = append(out, s)
		}
	}
	return out
}

func stepWords(r Role, steps []Step) []string {
	var out []string
	for _, s := range steps {
		title := stepWord(r, s)
		if !strings.EqualFold(title, r.Title) && !slices.Contains(out, title) {
			out = append(out, title)
		}
	}
	return out
}

func stepWord(r Role, s Step) string {
	title := cmp.Or(s.Title, s.ID)
	who, after, ok := strings.Cut(title, ": ")
	if ok && strings.TrimSpace(after) != "" && !strings.HasPrefix(who, r.Title+" ") {
		title = strings.TrimSpace(after)
	}
	return titleCase(title)
}

func (a *app) workerRow(ws string, b Board, r Role, addr Address, lead string, now []sdui.GridNow) sdui.Item {
	item := sdui.Item{Label: a.workerName(ws, addr), Caption: nowLine(now), Grid: &sdui.ItemGrid{Column: 1, Lead: lead, Now: now}}
	detail := a.workerDetail(ws, addr)
	if ag, ok := a.agentAt(ws, addr); ok {
		item.ID, item.Icon = roleRowPrefix+r.ID+":"+ag.ID, iconAgent
	} else {
		item.ID, item.Icon = "worker:"+r.ID+":"+string(addr), iconModel
		item.Disabled, item.Grid.Still = true, true
		if isHuman(addr) {
			item.Icon = iconUser
		}
	}
	older := "Assigned to " + r.Title
	if lead != "" {
		detail, older = "No new cards", lead+" of "+r.Title
	}
	item.Grid.Label, item.Grid.Detail = item.Label, detail
	item.Detail = older + keySeparator + detail
	return item
}

func nobodyRow(r Role, hasStep bool) sdui.Item {
	item := sdui.Item{ID: "nobody:" + r.ID, Label: textUnassigned, Icon: iconNobody, Disabled: true, Grid: &sdui.ItemGrid{Column: 1, Label: textUnassigned, Detail: "No step uses this role", Still: true}}
	if hasStep {
		item.Tone, item.Grid.Detail = toneWarning, textCardsWait
	}
	item.Detail = r.Title + keySeparator + item.Grid.Detail
	return item
}

func (a *app) availableRows(b Board, r Role, ag Agent, workers []Address) []sdui.Item {
	name := ag.Name
	if strings.EqualFold(name, r.Title) {
		name += " (agent)"
	}
	detail := cmp.Or(a.notesWord(ag), "Agent")
	shown := ""
	if len(workers) > 0 {
		shown = string(workers[0])
	}
	return []sdui.Item{
		{ID: roleRowPrefix + r.ID + ":" + ag.ID, Label: name, Detail: "Available for " + r.Title + keySeparator + detail, Icon: iconAgent, Grid: &sdui.ItemGrid{Column: 1, Label: name, Detail: detail, Lead: leadAvailable}},
		{ID: assignPrefix + r.ID + ":" + ag.ID + ":" + shown, Label: "Assign " + name, Detail: "Takes the new " + r.Title + " cards of " + b.Title, Icon: "person.badge.plus", Grid: &sdui.ItemGrid{Column: 2, Label: "Assign agent"}},
	}
}

func (a *app) otherAgentRow(ws string, b Board, ag Agent) sdui.Item {
	now := append(a.workerNow(ws, ag.address(), slices.DeleteFunc(a.cardsOf(ws, ag), func(c Card) bool { return !onBoard(b, c) }), false), a.elsewhere(ws, b, ag.address())...)
	if len(now) == 0 {
		now = []sdui.GridNow{{Text: "No matching role on this board", Tone: "neutral"}}
		if i := slices.IndexFunc(b.Roles, func(r Role) bool { return hasRole(ag, r) }); i >= 0 {
			now[0].Text = "Not assigned to " + b.Roles[i].Title + " on this board"
		}
	}
	detail := a.workerDetail(ws, ag.address())
	return sdui.Item{ID: agentPage(ag.ID, b.ID), Label: ag.Name, Detail: detail, Caption: nowLine(now), Icon: iconAgent, Grid: &sdui.ItemGrid{Label: ag.Name, Detail: detail, Now: now}}
}

func (a *app) looseRows(ws string, r Role, cards []Card, filled bool) []sdui.Item {
	var line []Card
	var out []sdui.Item
	for _, c := range cards {
		now, waits := a.looseNow(ws, c)
		if waits {
			line = append(line, c)
			continue
		}
		out = append(out, looseRow(r, cardNo(c), now))
	}
	if len(line) == 0 {
		return out
	}
	numbers := cardNumbers(line)
	if filled {
		return append(out, looseRow(r, "line", sdui.GridNow{Text: countNoun(len(line), "card") + " in line", Detail: numbers, Tone: "neutral"}))
	}
	verb := " is waiting"
	if len(line) > 1 {
		verb = " are waiting"
	}
	return append(out, looseRow(r, "line", sdui.GridNow{Text: numbers + verb + " for someone to take this role", Icon: iconAlert, Tone: toneWarning}))
}

func (a *app) looseNow(ws string, c Card) (now sdui.GridNow, waits bool) {
	number := "#" + cardNo(c)
	switch {
	case c.atWork() != nil:
		return expertsNow(c, c.atWork()), false
	case c.State != stateQueued && c.State != stateWorking:
		return a.cardNow(c, false), false
	case c.Landing.asksPR():
		text, _, _ := a.prLine(Board{}, c)
		return sdui.GridNow{Text: number + text, Icon: iconWork, Tone: toneAccent}, false
	case c.Landing != nil && c.Landing.Go:
		return sdui.GridNow{Text: "Landing " + number, Detail: c.Title, Icon: iconWork, Tone: toneAccent}, false
	case c.State == stateQueued || a.orphaned(ws, c):
		return sdui.GridNow{}, true
	}
	gate, ok := a.openGateOf(ws, c)
	if !ok {
		return a.cardNow(c, false), false
	}
	name, verb := a.workerName(ws, gate.To), " decides on "
	if gate.Ran != "" {
		name = titleCase(gate.Ran)
	}
	if name == "You" {
		verb = " decide on "
	}
	return sdui.GridNow{Text: name + verb + number, Detail: c.Title, Icon: iconWork, Tone: toneAccent}, false
}

func looseRow(r Role, key string, now sdui.GridNow) sdui.Item {
	return sdui.Item{ID: "cards:" + r.ID + ":" + key, Label: r.Title, Caption: nowLine([]sdui.GridNow{now}), Icon: now.Icon, Tone: attention(now.Tone), Disabled: true, Grid: &sdui.ItemGrid{Label: r.Title, Still: true, Now: []sdui.GridNow{now}}}
}

func attention(tone string) string {
	if tone == toneWarning || tone == toneDanger {
		return tone
	}
	return ""
}

func cardNumbers(cards []Card) string {
	numbers := make([]string, 0, len(cards))
	for _, c := range cards[:min(numbersInLine, len(cards))] {
		numbers = append(numbers, "#"+cardNo(c))
	}
	if more := len(cards) - len(numbers); more > 0 {
		return strings.Join(numbers, ", ") + " and " + strconv.Itoa(more) + " more"
	}
	return strings.Join(numbers, ", ")
}

func (a *app) gateRow(ws string, b Board, r Role, s Step, named bool) sdui.Item {
	text := a.gateLineText(ws, b, r, s, named)
	return sdui.Item{ID: "gate:" + s.ID, Label: r.Title + " gate", Detail: text, Icon: iconGate, Disabled: true, Grid: &sdui.ItemGrid{Label: text, Still: true}}
}

func (a *app) gateLineText(ws string, b Board, r Role, s Step, named bool) string {
	if s.Gate.Decider == "" {
		return "Nobody approves: " + lineLandsItself
	}
	who := []Address{s.Gate.Decider}
	name, verb := "The requester", "approves"
	if len(who) > 0 {
		name = a.workersText(ws, who)
	}
	if name == "You" || len(who) > 1 {
		verb = "approve"
	}
	what := "each card"
	switch {
	case s.Gate.Final:
		verb, what = strings.Replace(verb, "approve", "give", 1), "final approval"
	case len(s.Gate.When) > 0:
		what = strings.Join(s.Gate.When, " or ") + " changes"
	}
	text := name + " " + verb + " " + what
	if named && !s.Gate.Final {
		text += " after " + stepWord(r, s)
	}
	if m := s.Gate.Committee; m != nil {
		text = "The experts vote on " + what
		if named {
			text += " after " + stepWord(r, s)
		}
		text += keySeparator + ruleWords[m.Rule] + keySeparator + a.voice("you decide when the vote does not", "%s decides when the vote does not")
	}
	fb := s.Gate.Fallback
	if fb == nil {
		return text + keySeparator + "No fallback"
	}
	return text + keySeparator + fmt.Sprintf("%s decides if %s for %s", a.shortName(ws, fb.To), a.noAnswer(), waitText(fb.After))
}

func (a *app) workerNow(ws string, addr Address, cards []Card, previous bool) []sdui.GridNow {
	var out []sdui.GridNow
	runtime, _ := modelOf(addr)
	if ag, ok := a.agentAt(ws, addr); ok {
		runtime = cmp.Or(ag.Runtime, defaultRuntime)
	}
	if runtime != "" && a.runtimeNote(ws, runtime) != "" {
		out = append(out, sdui.GridNow{Text: titleCase(runtime) + " is unavailable on this Mac", Icon: iconAlert, Tone: toneWarning})
	}
	for _, c := range cards {
		if isHuman(addr) {
			out = append(out, sdui.GridNow{Text: "#" + cardNo(c) + a.voice(" waits for you", " waits for %s"), Detail: c.Title, Icon: iconAlert, Tone: a.alert(toneWarning)})
			continue
		}
		if k := c.atWork(); k != nil && !slices.ContainsFunc(k.Seats, func(s seat) bool { return s.State == seatWorking && s.Agent == addr }) {
			out = append(out, expertsNow(c, k))
			continue
		}
		out = append(out, a.cardNow(c, previous))
	}
	return out
}

func (a *app) elsewhere(ws string, b Board, addr Address) []sdui.GridNow {
	ag, ok := a.agentAt(ws, addr)
	if !ok || a.watches() {
		return nil
	}
	var out []sdui.GridNow
	for _, c := range a.cardsOf(ws, ag) {
		if !onBoard(b, c) {
			out = append(out, a.cardHere(ws, b, c))
		}
	}
	return out
}

func (a *app) cardHere(ws string, b Board, c Card) sdui.GridNow {
	line := a.cardNow(c, false)
	if home, ok := a.store.board(ws, liveBoard(c.Board)); ok && !onBoard(b, c) {
		line.Text, line.Detail = line.Text+" on "+home.Title, ""
	}
	return line
}

func expertsNow(c Card, k *council) sdui.GridNow {
	words := "Experts look at #"
	if k.Kind == councilVotes {
		words = "Experts vote on #"
	}
	return sdui.GridNow{Text: words + cardNo(c), Detail: c.Title, Icon: iconExperts, Tone: "neutral"}
}

func (a *app) cardNow(c Card, previous bool) sdui.GridNow {
	number := "#" + cardNo(c)
	switch c.State {
	case stateAsksYou:
		return sdui.GridNow{Text: a.voice("Asks you about ", "Asks %s about ") + number, Icon: iconAlert, Tone: a.alert(toneWarning)}
	case stateWaitsForApproval:
		return sdui.GridNow{Text: number + a.voice(" needs your approval", " waits for %s"), Icon: iconGate, Tone: a.alert(toneWarning)}
	case stateWaitsForLimit:
		now := sdui.GridNow{Text: number + " waits for the usage limit", Icon: "clock", Tone: "neutral"}
		if c.LimitBack != nil {
			now.Detail = "back " + c.LimitBack.Local().Format(clockLayout)
		}
		return now
	case stateWaitsForCard:
		return sdui.GridNow{Text: number + " waits for another card", Icon: "clock", Tone: "neutral"}
	case stateBlocked:
		return sdui.GridNow{Text: number + " stuck", Detail: cmp.Or(c.Why, "no reason given"), Icon: iconAlert, Tone: toneDanger}
	case statePullRequest, statePRClosed:
		text, tone, _ := a.prLine(Board{}, c)
		return sdui.GridNow{Text: number + keySeparator + text, Icon: iconPR, Tone: tone}
	case stateCapReached:
		return sdui.GridNow{Text: number + " stuck", Detail: joinRow(whyOutOfRounds, c.Why), Icon: iconAlert, Tone: a.alert(toneDanger)}
	}
	word := "Working on "
	if previous {
		word = "Finishing "
	}
	return sdui.GridNow{Text: word + number, Detail: c.Title, Icon: iconWork, Tone: toneAccent}
}

func nowLine(now []sdui.GridNow) string {
	parts := make([]string, 0, len(now))
	for _, n := range now {
		text := n.Text
		if n.Detail != "" {
			text += keySeparator + n.Detail
		}
		parts = append(parts, text)
	}
	return strings.Join(parts, "\n")
}

func (a *app) agentAt(ws string, addr Address) (Agent, bool) {
	kind, ref, err := ParseAddress(string(addr))
	if err != nil || kind != addrAgent {
		return Agent{}, false
	}
	return a.store.agent(ws, ref)
}

func isAgentAddress(addr Address) bool {
	return strings.HasPrefix(string(addr), addrAgent+":")
}

func (a *app) workerName(ws string, addr Address) string {
	if isUserAddress(addr) {
		return "You"
	}
	return a.whoName(ws, addr)
}

func (a *app) workersText(ws string, addrs []Address) string {
	names := make([]string, 0, len(addrs))
	for _, addr := range addrs {
		names = append(names, a.workerName(ws, addr))
	}
	return texts.And(names)
}

func (a *app) workerDetail(ws string, addr Address) string {
	if isHuman(addr) {
		return a.voice("Cards go to Needs you", "Cards wait for %s")
	}
	ag, ok := a.agentAt(ws, addr)
	if !ok {
		return textBareModel
	}
	if notes := a.notesWord(ag); notes != "" {
		return "Agent" + keySeparator + notes
	}
	return "Agent"
}

func (a *app) notesWord(ag Agent) string {
	notes, ok := a.profileNotes(ag)
	switch {
	case !ok:
		return ""
	case len(notes) == 0:
		return textNoNotes
	}
	return countNoun(len(notes), "memory note")
}

func stopRole(id string) string {
	for _, prefix := range []string{fillPrefix, roleRowPrefix, assignPrefix, textsPrefix} {
		if rest, ok := strings.CutPrefix(id, prefix); ok {
			role, _, _ := strings.Cut(rest, ":")
			return role
		}
	}
	return ""
}

func gridStops(items []sdui.Item) []string {
	var out []string
	for _, it := range items {
		if !it.Section && it.Grid != nil && !it.Grid.Still {
			out = append(out, it.ID)
		}
	}
	return out
}

func stopOr(stops []string, cursor string) string {
	if slices.Contains(stops, cursor) {
		return cursor
	}
	if role := stopRole(cursor); role != "" && slices.Contains(stops, fillPrefix+role) {
		return fillPrefix + role
	}
	if len(stops) == 0 {
		return ""
	}
	return stops[0]
}

func stepStop(stops []string, cursor string, delta int) string {
	at := stopOr(stops, cursor)
	if at == "" {
		return ""
	}
	i := slices.Index(stops, at) + delta
	return stops[max(0, min(i, len(stops)-1))]
}
