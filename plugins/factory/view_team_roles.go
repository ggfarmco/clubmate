package main

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	fillPrefix    = "fill:"
	roleRowPrefix = "rolerow:"
	assignPrefix  = "assign:"

	iconAgent = "person.crop.circle"
	iconModel = "cpu"
	iconUser  = "person"
	iconGate  = "checkmark.shield"
	iconWork  = "play.circle"
	iconAlert = "exclamationmark.circle"

	toneAccent  = "accent"
	toneWarning = "warning"
	toneDanger  = "danger"

	textBareModel = "No agent instructions, memory or wiki"
	textCardsWait = "New cards will wait"
	textNobodyYet = "Nobody yet"
	textFreeNow   = "—"
	textNoNotes   = "No memory notes yet"

	numbersInLine = 3
)

type roleCards struct {
	held map[Address][]Card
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
		case c.State == stateWaitsForApproval && isHuman(r.Filler) && sameHuman(a.turnOf(ws, c), r.Filler):
			out.held[r.Filler] = append(out.held[r.Filler], c)
		}
	}
	return out
}

type cardWord struct {
	Card Card
	Text string
	Tone string
	asks bool
}

func (w cardWord) line() string { return "#" + cardNo(w.Card) + " " + w.Text }

func (w cardWord) rank() int {
	switch {
	case w.asks:
		return 0
	case w.Tone == toneDanger:
		return 1
	case w.Tone != "" && w.Tone != "neutral":
		return 2
	case w.Card.State == stateQueued:
		return 4
	}
	return 3
}

func (a *app) cardsStanding(ws string, b Board) []Card {
	all := a.withParts(ws, a.store.cards(ws, b.ID), nil)
	cut, off := map[string]bool{}, map[string]bool{}
	for _, c := range all {
		if c.Part != nil {
			cut[c.Part.Parent] = true
			off[c.Part.Parent] = off[c.Part.Parent] || !hasStep(b, c.Step)
		}
	}
	return slices.DeleteFunc(all, func(c Card) bool {
		if c.Draft || closed(c.State) || !cut[c.ID] || off[c.ID] {
			return c.Draft || closed(c.State)
		}
		_, asks := a.ownNeed(ws, b, c)
		return !asks
	})
}

func (a *app) ownNeed(ws string, b Board, c Card) (Need, bool) {
	n, ok := a.needOf(ws, b, c)
	return n, ok && !n.Held && (c.Part == nil || c.State != stateCapReached)
}

func (a *app) cardWord(ws string, b Board, c Card) cardWord {
	if own, ok := a.store.board(ws, c.Board); ok && c.Part != nil {
		b = own
	}
	if need, ok := a.ownNeed(ws, b, c); ok {
		if !a.waitsForMe(ws, c) {
			return cardWord{Card: c, Text: "waits for " + a.at(ws, c).whom(), Tone: "neutral", asks: true}
		}
		return cardWord{Card: c, Text: need.Question, Tone: cmp.Or(a.at(ws, c).alert(toneWarning), "neutral"), asks: true}
	}
	if part, ok := a.askingPart(ws, c); ok {
		w := a.cardWord(ws, b, part)
		w.Card, w.Text = c, w.line()
		return w
	}
	words := a.stateWords(ws, b, c)
	out := cardWord{Card: c, Text: cmp.Or(words.Short, words.Doing, words.line()), Tone: words.Tone}
	switch {
	case c.State == stateWorking && out.Text == "working":
		step, _ := stepOf(b, c.Step)
		role, _ := roleOf(b, step.Role)
		if name := stepNames(b, routeOrder(b))[c.Step]; name != role.Title {
			out.Text = name
		}
	case c.State == stateQueued && out.Text == "queued":
		out.Text = "in line"
	}
	return out
}

func (a *app) roleWords(ws string, b Board, r Role) []cardWord {
	return a.wordsOf(ws, b, slices.DeleteFunc(a.cardsStanding(ws, b), func(c Card) bool {
		s, ok := stepOf(b, c.Step)
		return !ok || s.Role != r.ID
	}))
}

func (a *app) wordsOf(ws string, b Board, cards []Card) []cardWord {
	out := make([]cardWord, 0, len(cards))
	for _, c := range cards {
		out = append(out, a.cardWord(ws, b, c))
	}
	slices.SortStableFunc(out, func(x, y cardWord) int {
		return cmp.Or(cmp.Compare(x.rank(), y.rank()), cmp.Compare(x.Card.Number, y.Card.Number), cmp.Compare(x.Card.ID, y.Card.ID))
	})
	return out
}

func (a *app) teamRows(ws string, b Board, page string) []sdui.Item {
	var items []sdui.Item
	items = append(items, sdui.Item{ID: "columns", Label: "Role", Section: true, Cells: []sdui.ItemCell{{Text: "Who does it"}, {Text: "Now"}}})
	busy := map[Address]bool{}
	for _, r := range b.Roles {
		workers := a.workers(ws, r)
		for _, addr := range workers {
			busy[addr] = true
		}
		who, tone, words := a.workersText(ws, workers), "", a.roleWords(ws, b, r)
		now := a.nowCell(words)
		if len(workers) == 0 {
			who = textNobodyYet
			if len(roleSteps(b, r)) > 0 {
				tone = toneWarning
				if len(words) == 0 {
					now = sdui.ItemCell{Text: textCardsWait}
				}
			}
		} else if gone := a.goneRuntime(ws, workers); gone != "" && !slices.ContainsFunc(words, func(w cardWord) bool { return w.rank() < 2 }) {
			now = sdui.ItemCell{Text: gone, Tone: toneWarning}
		} else if isPerson(workers[0]) {
			who = joinRow(who, strings.TrimSpace(a.handleOf(ws, workers[0])))
			if note := a.goneNote(ws, b, workers[0]); note != "" {
				who, tone = joinRow(who, note), toneWarning
			}
			if a.liveHuman(ws, b.ID, workers[0]) == userLocal && len(roleSteps(b, r)) > 0 && len(words) == 0 {
				now = sdui.ItemCell{Text: "No access, cards wait for " + a.whoName(ws, userLocal), Tone: toneWarning}
			}
		}
		items = append(items, teamRow(fillPrefix+r.ID, r.Title, sdui.ItemCell{Text: who, Tone: tone}, now))
	}
	if a.watches() {
		return items
	}
	rest := slices.DeleteFunc(slices.Clone(a.store.agents(ws)), func(ag Agent) bool { return busy[ag.address()] })
	if len(rest) > 0 {
		items = append(items, sdui.Item{ID: "others", Label: "Agents without a role here", Section: true, Cells: []sdui.ItemCell{{Text: "Role"}, {Text: "Now"}}})
	}
	for _, ag := range rest {
		items = append(items, teamRow(agentPage(ag.ID, b.ID), ag.Name, sdui.ItemCell{Text: cmp.Or(strings.Join(ag.Roles, ", "), "No role")}, a.nowCell(a.agentWords(ws, ag))))
	}
	return items
}

func teamRow(id, label string, who, now sdui.ItemCell) sdui.Item {
	row := sdui.Item{ID: id, Label: label, Detail: who.Text, Strong: true, Cells: []sdui.ItemCell{who, now}, ExcerptTone: cmp.Or(now.Tone, "neutral")}
	if now.Text != textFreeNow {
		row.Excerpt = joinRow(now.Text, now.Detail)
	}
	return row
}

func (a *app) nowCell(words []cardWord) sdui.ItemCell {
	if len(words) == 0 {
		return sdui.ItemCell{Text: textFreeNow}
	}
	cell := sdui.ItemCell{Text: words[0].line(), Tone: words[0].Tone}
	if n := len(words) - 1; n > 0 {
		cell.Detail = "and " + countNoun(n, "more card")
	}
	return cell
}

func (a *app) agentWords(ws string, ag Agent) []cardWord {
	var out []cardWord
	for _, c := range a.cardsOf(ws, ag) {
		if b, ok := a.store.board(ws, liveBoard(c.Board)); ok {
			w := a.cardWord(ws, b, c)
			w.Text += " on " + b.Title
			out = append(out, w)
		}
	}
	return out
}

func (a *app) goneRuntime(ws string, workers []Address) string {
	for _, addr := range workers {
		runtime, _ := modelOf(addr)
		ag, isAgent := a.agentAt(ws, addr)
		if isAgent {
			runtime = cmp.Or(ag.Runtime, legacyRuntime)
		}
		if runtime == "" || a.runtimeNote(ws, runtime) == "" {
			continue
		}
		line := titleCase(runtime) + " is unavailable"
		if to := ag.Fallbacks[fallbackLimit]; to != "" {
			line += keySeparator + a.shortName(ws, to) + " takes over"
		}
		return line
	}
	return ""
}

func (a *app) roleLine(ws string, b Board, r Role) (text, tone string) {
	names, steps := stepNames(b, routeOrder(b)), roleSteps(b, r)
	var titles []string
	for _, s := range steps {
		titles = append(titles, names[s.ID])
	}
	if len(steps) == 0 {
		return "No step of the board uses this role.", ""
	}
	line := countNoun(len(steps), "step") + ": " + texts.And(titles) + ". "
	switch who := a.workers(ws, r); {
	case len(who) == 0:
		return line + "Nobody has this role yet, so its cards wait.", toneWarning
	case isPerson(who[0]) && a.liveHuman(ws, b.ID, who[0]) == userLocal:
		if a.goneNote(ws, b, who[0]) != "" {
			return line + upperFirst(a.whoName(ws, who[0])) + " has no access here any more, so its cards wait for " + a.whoName(ws, userLocal) + ".", toneWarning
		}
		return line + upperFirst(a.whoName(ws, who[0])) + " can't act on this board now, so its cards wait for " + a.whoName(ws, userLocal) + ".", toneWarning
	case isHuman(who[0]):
		if final, ok := finalStep(b); ok && final.Role == r.ID && final.Gate.Decider != "" && isPerson(who[0]) && a.forGate(ws, b, final).whom() != a.asFor(ws, who[0]).whom() {
			line += "At " + names[final.ID] + ", " + a.forGate(ws, b, final).voice("you decide", "%s decides") + ": only a person with Merge changes can. "
		}
		return line + a.asFor(ws, who[0]).voice("Its cards wait for you in "+nameNeeds+".", "Its cards wait for %s."), ""
	case len(who) == 1:
		return line + a.workersText(ws, who) + " takes the next card.", ""
	}
	return line + "A free agent of the role takes the next card.", ""
}

func (a *app) roleBody(ws string, b Board, r Role) []sdui.Item {
	var out []sdui.Item
	head := func(id, title string) { out = append(out, sdui.Item{ID: "head:" + id, Label: title, Section: true}) }
	head("now", "Now")
	words := a.roleWords(ws, b, r)
	for _, w := range words {
		who := ""
		if cl, held := a.store.claim(ws, w.Card.ID); held {
			who = a.workerName(ws, cl.Agent)
		}
		out = append(out, wordRow(w, who))
	}
	if len(words) == 0 {
		out = append(out, sdui.Item{ID: "free", Label: "No card at this role", Disabled: true})
	}
	w, steps := workflowOf(b), roleSteps(b, r)
	if len(steps) > 0 {
		head("steps", "Steps")
	}
	for _, s := range steps {
		out = append(out, w.stepItem(rowStep, s.ID))
	}
	if a.watches() {
		return out
	}
	text, more := textsLine(b, r)
	head("texts", wordTexts)
	return append(out, sdui.Item{ID: textsPrefix + r.ID, Label: cmp.Or(text, "None on this board yet"), Excerpt: more, ExcerptTone: "neutral", Icon: iconTexts, Strong: true})
}

func wordRow(w cardWord, who string) sdui.Item {
	return sdui.Item{ID: cardPage(w.Card.ID), Lead: "#" + cardNo(w.Card), Label: w.Card.Title, Excerpt: joinRow(w.Text, who), ExcerptTone: cmp.Or(w.Tone, "neutral"), Strong: true}
}

func (w workflow) stepItem(prefix, step string) sdui.Item {
	item := sdui.Item{ID: prefix + step, Label: w.names[step], Strong: true}
	if n := w.number(step); n > 0 {
		item.Lead = strconv.Itoa(n)
	}
	return item
}

func (a *app) roleSide(ws string, b Board, r Role) []sdui.Item {
	workers := a.workers(ws, r)
	title := "Who does it"
	if len(workers) > 0 {
		title += keySeparator + strconv.Itoa(len(workers))
	}
	out := []sdui.Item{{ID: "head:who", Label: title, Section: true}}
	for _, addr := range workers {
		row := sdui.Item{ID: "worker:" + string(addr), Label: a.workerName(ws, addr), Icon: iconModel, Excerpt: textBareModel, ExcerptTone: "neutral", Strong: true, Disabled: true}
		if ag, ok := a.agentAt(ws, addr); ok {
			row.ID, row.Icon, row.Excerpt, row.Disabled = roleRowPrefix+r.ID+":"+ag.ID, iconAgent, a.slotsWord(ws, ag), a.watches()
			if gone := a.goneRuntime(ws, []Address{addr}); gone != "" {
				row.Excerpt, row.ExcerptTone = gone, toneWarning
			}
		} else if isHuman(addr) {
			row.Icon, row.Excerpt = iconUser, joinRow(strings.TrimSpace(a.handleOf(ws, addr)), a.asFor(ws, addr).voice("Cards go to "+nameNeeds, "Cards wait for %s"))
			if isPerson(addr) && a.liveHuman(ws, b.ID, addr) == userLocal {
				row.Excerpt, row.ExcerptTone = cmp.Or(a.goneNote(ws, b, addr), "No access to act here")+". Cards wait for "+a.whoName(ws, userLocal), toneWarning
			}
		}
		out = append(out, row)
	}
	if a.watches() {
		if len(workers) == 0 {
			out = append(out, sdui.Item{ID: "nobody", Label: textNobodyYet, Disabled: true})
		}
		return out
	}
	add := "Choose who does it"
	if slices.ContainsFunc(workers, isAgentAddress) {
		add = "Add an agent"
	} else {
		shown := ""
		if len(workers) > 0 {
			shown = string(workers[0])
		}
		for _, ag := range a.store.agents(ws) {
			if hasRole(ag, r) {
				out = append(out, sdui.Item{ID: assignPrefix + r.ID + ":" + ag.ID + ":" + shown, Label: "Give it to " + ag.Name, Excerpt: a.notesWord(ag), ExcerptTone: "neutral", Icon: "person.badge.plus", Strong: true})
			}
		}
	}
	out = append(out, sdui.Item{ID: rowChange, Label: add, Icon: "plus", Strong: true})
	return append(out, a.stepChoices(ws, b, r)...)
}

func (a *app) slotsWord(ws string, ag Agent) string {
	busy, most := len(a.cardsOf(ws, ag)), a.cardsChoiceOf(ws, ag).most()
	if busy == 0 {
		return "free, takes up to " + countNoun(most, "card")
	}
	return fmt.Sprintf("%d of %s", busy, countNoun(most, "card"))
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

func stepWord(r Role, s Step) string {
	title := cmp.Or(s.Title, s.ID)
	who, after, ok := strings.Cut(title, ": ")
	if ok && strings.TrimSpace(after) != "" && !strings.HasPrefix(who, r.Title+" ") {
		title = strings.TrimSpace(after)
	}
	return titleCase(title)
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
	if isHuman(addr) {
		return a.whoDid(ws, addr)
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

// goneNote is roleNote for a person whom the owner removed from the workspace, and nothing for everybody else.
func (a *app) goneNote(ws string, b Board, addr Address) string {
	if !isPerson(addr) || a.folks == nil {
		return ""
	}
	m, err := a.folks.Named(ws, personOf(addr))
	if errors.Is(err, pluginsdk.ErrNoPerson) {
		m.Gone = true
	}
	if !m.Gone {
		return ""
	}
	return roleNote(m, b, false)
}
