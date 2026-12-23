package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	formExperts = "experts"
	formDecides = "decides"
	queryStep   = "step"

	actionVoters   = "councilVoters"
	actionVoteRule = "councilRule"

	choiceExperts = "experts:"
	choiceDecides = "decides:"
	choiceSeat    = "seat:"
	choiceYou     = "you"
	choiceVote    = "vote"
	votersOther   = "roles"

	titleExpert = "Experts"
	titleDecide = "Who decides after this step"

	expertsKeyLine = "j k move · ↩ tick · ⌘↩ apply · Esc back"
	decidesKeyLine = "j k move · ↩ choose · ⌘↩ apply · Esc back"
	textCouncilNow = "This changed in the meantime. This is how it is now; choose again."
)

func isCouncilForm(kind string) bool { return kind == formExperts || kind == formDecides }

func councilPage(board, role, step, kind string) string {
	return teamPage(board) + "?" + url.Values{queryRole: {role}, queryStep: {step}, queryForm: {kind}}.Encode()
}

func (d councilDraft) start(kind string) string {
	if kind == formDecides && d.Now.Committee != nil {
		return choiceVote
	}
	return ""
}

func (a *app) councilFormOf(ws string, b Board, q url.Values, f pageForm) pageForm {
	if f.Kind == "" && isCouncilForm(q.Get(queryForm)) {
		f = pageForm{Kind: q.Get(queryForm), Step: q.Get(queryRole), At: q.Get(queryStep)}
		s, _ := stepOf(b, f.At)
		f.Council = newCouncilDraft(s)
		f.Cursor = f.Council.start(f.Kind)
	}
	if !isCouncilForm(f.Kind) {
		return f
	}
	s, ok := stepOf(b, f.At)
	switch {
	case !ok || s.Role != f.Step || councilBlocked(s, f.Kind) != "":
		if r, ok := roleOf(b, f.Step); ok {
			return a.roleForm(ws, r)
		}
		return pageForm{}
	case !f.Council.Base.equal(councilOf(s)):
		f.Council = newCouncilDraft(s)
		f.Council.Changed = true
	}
	return f
}

func (a *app) openCouncilForm(ws, id string, b Board, f pageForm, step, kind string, mac bool) any {
	s, ok := stepOf(b, step)
	if !ok || councilBlocked(s, kind) != "" {
		return nil
	}
	f.Kind, f.Step, f.At, f.Council = kind, s.Role, s.ID, newCouncilDraft(s)
	f.Cursor = f.Council.start(kind)
	if mac {
		a.setForm(ws, id, f)
		return nil
	}
	page := councilPage(b.ID, s.Role, s.ID, kind)
	a.setForm(ws, page, f)
	return openPage(page)
}

func (a *app) councilKey(ws, id string, b Board, f pageForm, kind string, mac bool) any {
	role, ok := roleOf(b, f.Step)
	if !ok || f.Kind != formFill {
		return nil
	}
	steps := roleSteps(b, role)
	at := f.At
	for _, prefix := range []string{choiceExperts, choiceDecides} {
		if step, on := strings.CutPrefix(f.Cursor, prefix); on {
			at = step
		}
	}
	if s, ok := stepOf(b, at); ok && s.Role == role.ID && councilBlocked(s, kind) == "" {
		return a.openCouncilForm(ws, id, b, f, at, kind, mac)
	}
	if i := slices.IndexFunc(steps, func(s Step) bool { return councilBlocked(s, kind) == "" }); i >= 0 {
		return a.openCouncilForm(ws, id, b, f, steps[i].ID, kind, mac)
	}
	return nil
}

func (a *app) stepChoices(ws string, b Board, r Role, at string) []sdui.Item {
	var items []sdui.Item
	steps := roleSteps(b, r)
	if i := slices.IndexFunc(steps, func(s Step) bool { return s.ID == at }); i > 0 {
		steps = append([]Step{steps[i]}, slices.Delete(slices.Clone(steps), i, i+1)...)
	}
	names := stepNames(b, routeOrder(b))
	for _, s := range steps {
		items = append(items, sdui.Item{ID: "step:" + s.ID, Label: cmp.Or(names[s.ID], s.Title), Section: true, Strong: true})
		row := func(id, title, icon, now, kind string) sdui.Item {
			if why := councilBlocked(s, kind); why != "" {
				reason := lowerFirst(why)
				if why == textNotYours {
					why = now + " " + why
					reason = why
				}
				return sdui.Item{ID: id, Label: title, Detail: why, Icon: icon, Disabled: true, Grid: &sdui.ItemGrid{Label: title + ": " + reason, Still: true}}
			}
			return sdui.Item{ID: id, Label: title, Detail: now, Icon: icon, Grid: &sdui.ItemGrid{Label: title, Detail: now, Wide: true}}
		}
		experts := rolesOf(b, s.Experts)
		if len(s.Experts) == 0 && s.Code {
			experts += ". They would read the branch of the card."
		}
		items = append(items, row(choiceExperts+s.ID, titleExpert, iconExperts, experts, formExperts))
		if s.Gate != nil && !s.Gate.Final {
			items = append(items, row(choiceDecides+s.ID, "Who decides after it", iconGate, a.decidesAfter(ws, b, s), formDecides))
		}
	}
	return items
}

func phoneSteps(rows []sdui.Item) []sdui.Item {
	out := slices.Clone(rows)
	for i, it := range out {
		if it.Grid != nil && it.Grid.Still {
			out[i].Grid = &sdui.ItemGrid{Label: it.Label, Detail: it.Detail, Plain: true}
		}
	}
	return out
}

func (a *app) decidesAfter(ws string, b Board, s Step) string {
	switch {
	case s.Gate == nil || s.Gate.Decider == "":
		return "Nobody"
	case s.Gate.Committee != nil:
		return committeeWords(b, s)
	case a.isOwner(s.Gate.Decider):
		return "You"
	}
	return a.shortName(ws, s.Gate.Decider)
}

func (a *app) councilFormView(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	s, _ := stepOf(b, f.At)
	d, title, name := f.Council, titleExpert, stepNames(b, routeOrder(b))[s.ID]
	if mac {
		f.Cursor = stopOr(a.councilStops(ws, b, f), f.Cursor)
	}
	if f.Kind == formDecides {
		title = titleDecide
	}
	body := a.expertsBody(ws, id, b, s, d, f.Cursor)
	if f.Kind == formDecides {
		body = a.decidesBody(ws, id, b, s, d, f.Cursor)
	}
	if d.Changed {
		body = append([]sdui.Node{sdui.WithTone(sdui.Text(textCouncilNow), toneWarning)}, body...)
	}
	foot := sdui.WithGap(sdui.VStack(append([]sdui.Node{sdui.Divider()}, a.councilFoot(ws, id, b, s, f, mac)...)...), 2*formGap)
	scroll := sdui.WithGap(sdui.VStack(body...), sectionGap)
	if !mac {
		header := sdui.Header(title, sdui.HeaderProps{Meta: name + keySeparator + b.Title, Large: true})
		return sdui.VStack(sdui.Scroll(sdui.VStack(header, sdui.WithInset(scroll, sdui.InsetPage))), sdui.WithInset(foot, sdui.InsetPage))
	}
	shut := sdui.WithIconOnly(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/close", "Close", "xmark"), actionCloseForm), sdui.VariantGhost))
	head := sdui.VStack(sdui.HStack(sdui.StrongText(title), sdui.Spacer(), shut), sdui.MutedText(name))
	return sdui.WithInset(sdui.WithGap(sdui.VStack(head, sdui.FitScroll(scroll), foot), 2*formGap), sdui.InsetPage)
}

func (a *app) expertsBody(ws, id string, b Board, s Step, d councilDraft, cursor string) []sdui.Node {
	who := "before " + stepLead(b, s.ID)
	if r, ok := roleOf(b, s.Role); ok && isUserAddress(r.Filler) {
		who = "before you take the step"
	}
	about := sdui.MutedText("They read the card at the same time, " + who + ". Nobody sees another opinion until all are done.")
	return append([]sdui.Node{about}, a.seatPicker(ws, id, b, s, d.Now.Experts, cursor)...)
}

func (a *app) seatPicker(ws, id string, b Board, s Step, picked []string, cursor string) []sdui.Node {
	rows := a.seatChoices(ws, b, s, picked)
	list := choiceList(id+"/form/seats", rows)
	if stops := gridStops(rows); cursor != "" && slices.Contains(stops, cursor) {
		list = list.WithFocus(cursor)
	}
	return []sdui.Node{section(sdui.StrongText(fmt.Sprintf("Pick %d to %d roles", leastSeats, mostSeats)), list)}
}

func (a *app) seatChoices(ws string, b Board, s Step, picked []string) []sdui.Item {
	roles := slices.DeleteFunc(slices.Clone(b.Roles), func(r Role) bool { return r.ID == s.Role })
	rank := func(r Role) int {
		if isUserAddress(r.Filler) {
			return 2
		}
		return min(len(roleSteps(b, r)), 1)
	}
	slices.SortStableFunc(roles, func(x, y Role) int {
		return cmp.Compare(rank(x), rank(y))
	})
	items := make([]sdui.Item, 0, len(roles))
	for _, r := range roles {
		if isUserAddress(r.Filler) {
			why := "your own role"
			if s.Gate != nil && isUserAddress(s.Gate.Decider) {
				why = "you decide at the gate"
			}
			items = append(items, sdui.Item{ID: choiceSeat + r.ID, Label: r.Title, Caption: why, Disabled: true, Grid: &sdui.ItemGrid{Label: r.Title, Still: true, Now: []sdui.GridNow{{Text: why, Tone: "neutral"}}}})
			continue
		}
		item := choiceRow(choiceSeat+r.ID, r.Title, a.seatWho(ws, r), slices.Contains(picked, r.ID), true)
		item.Grid.Now = []sdui.GridNow{{Text: item.Detail}}
		item.Detail, item.Grid.Detail, item.Caption = "", "", item.Detail
		items = append(items, item)
	}
	return items
}

func (a *app) seatWho(ws string, r Role) string {
	who := a.workers(ws, r)
	switch len(who) {
	case 0:
		return "nobody"
	case 1:
		return a.workerName(ws, who[0]) + keySeparator + a.seatRuntime(ws, r)
	}
	return fmt.Sprintf("%s and %d more", a.workerName(ws, who[0]), len(who)-1) + keySeparator + a.seatRuntime(ws, r)
}

func (a *app) seatRuntime(ws string, r Role) string {
	var out []string
	for _, addr := range a.workers(ws, r) {
		name, _ := modelOf(addr)
		if ag, ok := a.agentAt(ws, addr); ok {
			name = cmp.Or(ag.Runtime, defaultRuntime)
		}
		if name = titleCase(name); name != "" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return strings.Join(out, " or ")
}

func (a *app) seatWarnings(ws string, b Board, picked []string, missing string) []string {
	var out []string
	for _, f := range seatFaults(b, picked, func(r Role) []Address { return a.workers(ws, r) }) {
		if f.nobody() {
			out = append(out, f.Role.Title+" "+missing+" until somebody has this role.")
			continue
		}
		out = append(out, fmt.Sprintf("%s is both %s and %s, so these two opinions are not independent.", a.workerName(ws, f.Agent), f.Other.Title, f.Role.Title))
	}
	return out
}

func (a *app) decidesBody(ws, id string, b Board, s Step, d councilDraft, cursor string) []sdui.Node {
	rows := decideRows(d)
	list := choiceList(id+"/form/who", rows)
	if cursor != "" && slices.Contains(gridStops(rows), cursor) {
		list = list.WithFocus(cursor)
	}
	body := []sdui.Node{list}
	m := d.Now.Committee
	if m == nil {
		return body
	}
	var fields []sdui.Node
	if len(s.Experts) > 0 {
		value, other := "", "Other roles"
		if d.Others {
			value = votersOther
			if len(m.Roles) > 0 {
				other = rolesOf(b, m.Roles)
			}
		}
		options := []sdui.Option{{Label: fmt.Sprintf("The %d experts", len(s.Experts))}, {Value: votersOther, Label: other}}
		fields = append(fields, labeled("Voters", sdui.WithAction(sdui.Select(id+"/form/voters", options, value), actionVoters)))
	}
	rules := []sdui.Option{{Value: ruleAll, Label: "All of them"}, {Value: ruleMajority, Label: "More than half"}}
	fields = append(fields, labeled("Must be for it", sdui.WithAction(sdui.Select(id+"/form/rule", rules, m.Rule), actionVoteRule)))
	body = append(body, section(fields...))
	voters := d.voters()
	if d.Others {
		body = append(body, a.seatPicker(ws, id, b, s, m.Roles, cursor)...)
	}
	if d.problem(formDecides) != "" {
		return body
	}
	on, _ := mainNext(b, s.ID)
	lines := []sdui.Node{sdui.StrongText("What a vote does")}
	for _, l := range voteLines(m.Rule, len(voters), cmp.Or(stepNames(b, routeOrder(b))[on], "the next step"), stepLead(b, s.ID)) {
		lines = append(lines, sdui.Markdown("**"+l.When+":** "+l.Then))
	}
	var fresh, kept []string
	for _, id := range voters {
		r, _ := roleOf(b, id)
		switch {
		case len(a.workers(ws, r)) == 0:
		case slices.Contains(s.Experts, id):
			kept = append(kept, r.Title)
		default:
			fresh = append(fresh, r.Title)
		}
	}
	return append(body, section(append(lines, sdui.MutedText(voteSessions(fresh, kept)))...))
}

func decideRows(d councilDraft) []sdui.Item {
	return []sdui.Item{
		choiceRow(choiceYou, "You", "Each card waits for you.", d.Now.Committee == nil, false),
		choiceRow(choiceVote, "The experts vote", "A card can go on without you.", d.Now.Committee != nil, false),
	}
}

func (a *app) councilStops(ws string, b Board, f pageForm) []string {
	s, _ := stepOf(b, f.At)
	if f.Kind == formExperts {
		return gridStops(a.seatChoices(ws, b, s, nil))
	}
	stops := gridStops(decideRows(f.Council))
	if f.Council.Now.Committee != nil && f.Council.Others {
		stops = append(stops, gridStops(a.seatChoices(ws, b, s, nil))...)
	}
	return stops
}

func (a *app) sessionsFor(ws string, b Board, s Step, experts []string) (n int, costs []seatCost) {
	for _, id := range append(slices.Clone(experts), s.Role) {
		r, ok := roleOf(b, id)
		if !ok || isUserAddress(r.Filler) || id != s.Role && len(a.workers(ws, r)) == 0 {
			continue
		}
		n++
		if runtime := a.seatRuntime(ws, r); runtime != "" {
			costs = append(costs, seatCost{Name: r.Title, Runtime: runtime})
		}
	}
	return n, costs
}

func (a *app) councilFoot(ws, id string, b Board, s Step, f pageForm, mac bool) []sdui.Node {
	d := f.Council
	apply := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/apply", "Apply", ""), actionApply), sdui.VariantPrimary), "cmd+return")
	buttons := sdui.HStack(apply, cancelButton(id, mac))
	if !d.ready(f.Kind) {
		buttons = sdui.HStack(sdui.WithDisabled(apply), cancelButton(id, mac))
	}
	var out []sdui.Node
	picked, missing := d.Now.Experts, "gives no opinion"
	if f.Kind == formDecides {
		picked, missing = d.voters(), "gives no vote"
	}
	for _, line := range a.seatWarnings(ws, b, picked, missing) {
		out = append(out, sdui.WithTone(sdui.Text(line), toneWarning))
	}
	if problem := d.problem(f.Kind); problem != "" {
		return append(out, sdui.Text(problem), buttons)
	}
	if f.Kind == formExperts {
		out = append(out, a.priceNode(ws, b, s, d))
	}
	if d.ready(f.Kind) {
		for _, line := range a.councilEffect(ws, b, s, d, f.Kind) {
			out = append(out, sdui.Text(line))
		}
		if line := a.pendingCouncil(ws, b, s, f.Kind); line != "" {
			out = append(out, sdui.WithTone(sdui.Text(line), toneWarning))
		}
	}
	return append(out, buttons)
}

func (a *app) priceNode(ws string, b Board, s Step, d councilDraft) sdui.Node {
	n, costs := a.sessionsFor(ws, b, s, d.Now.Experts)
	was, _ := a.sessionsFor(ws, b, s, d.Base.Experts)
	nodes := []sdui.Node{sdui.Text(sessionsText(n, was, "card"))}
	if len(d.Now.Experts) > 0 {
		lead := " and " + stepLead(b, s.ID)
		experts := n - 1
		if r, _ := roleOf(b, s.Role); isUserAddress(r.Filler) {
			lead, experts = "", n
		}
		nodes = append(nodes, sdui.MutedText(strings.TrimSpace(countNoun(experts, "expert")+lead+". "+limitText(costs))))
	}
	return sdui.WithGap(sdui.VStack(nodes...), formGap/2)
}

func (a *app) councilEffect(ws string, b Board, s Step, d councilDraft, kind string) []string {
	var seated, waits []string
	for _, c := range a.store.cards(ws, b.ID) {
		if c.Step != s.ID {
			continue
		}
		k := c.council
		if kind == formDecides {
			k = c.ballot
		}
		if k != nil && k.Step == s.ID && !k.Closed && !k.Over && c.live(k) {
			seated = append(seated, "#"+cardNo(c))
		}
		if r, ok := a.openGateOf(ws, c); ok && kind == formDecides && isUserAddress(r.To) {
			waits = append(waits, "#"+cardNo(c))
		}
	}
	var out []string
	if n := len(seated); n > 0 && kind == formExperts {
		out = append(out, texts.And(seated)+oneOrMany(n, " is with its experts now. It keeps the old list.", " are with their experts now. They keep the old list."))
	} else if n > 0 {
		out = append(out, "The experts vote on "+texts.And(seated)+" now. "+oneOrMany(n, "That vote goes on as before.", "Those votes go on as before."))
	}
	if n := len(waits); n > 0 && d.Now.Committee != nil {
		out = append(out, texts.And(waits)+oneOrMany(n, " waits for you at this gate now, and stays with you.", " wait for you at this gate now, and stay with you."))
	}
	return out
}

func (a *app) pendingCouncil(ws string, b Board, s Step, kind string) string {
	if b.Pending == nil {
		return ""
	}
	next, ok := stepOf(*b.Pending, s.ID)
	if !ok {
		return ""
	}
	now, then, what := councilOf(s), councilOf(next), "has another list here"
	differs := !slices.Equal(now.Experts, then.Experts)
	if kind == formDecides {
		differs, what = !now.Committee.equal(then.Committee), "also changes who decides here"
	}
	if !differs {
		return ""
	}
	from := "The change that waits to be switched on"
	if by := a.proposedLine(ws, b.PendingBy); by != "" {
		from += " (" + lowerFirst(by) + ")"
	}
	return from + " " + what + ". Apply uses yours now. Switching that change on replaces it."
}

func (a *app) councilAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, f pageForm, mac bool) (out any, handled bool, err error) {
	ws, d := ev.WorkspaceID, f.Council
	if !isCouncilForm(f.Kind) {
		return nil, false, nil
	}
	switch ev.Action {
	case actionApply:
		s, _ := stepOf(b, f.At)
		if !d.ready(f.Kind) {
			return nil, true, nil
		}
		args := newCouncilArgs(b.ID, s.ID, d.next(), d.Base)
		if _, err := a.run(ctx, ev, cmdid.FactoryCouncilSet, args); err != nil {
			if errors.Is(err, errCouncilStale) {
				return nil, true, nil
			}
			return nil, true, err
		}
		b, _ = a.store.board(ws, b.ID)
		out, err = a.closeTeamForm(ctx, ws, id, ref, b, mac)
		return out, true, err
	case actionVoters, actionVoteRule:
		value, err := choiceValue(ev.Value)
		if err != nil || d.Now.Committee == nil {
			return nil, true, err
		}
		if ev.Action == actionVoters {
			d.Others = value == votersOther
		} else {
			d.Now.Committee = &Committee{Roles: d.Now.Committee.Roles, Rule: value}
		}
	default:
		return nil, false, nil
	}
	d.Changed = false
	f.Council = d
	a.setForm(ws, id, f)
	return nil, true, nil
}

func (a *app) chooseCouncil(ws, id string, b Board, f pageForm, choice string) {
	d := f.Council
	d.Changed = false
	switch {
	case choice == choiceYou:
		d.Now.Committee = nil
	case choice == choiceVote && d.Now.Committee == nil:
		m := &Committee{Rule: ruleAll}
		if d.Base.Committee != nil {
			m = d.Base.Committee.clone()
		}
		d.Now.Committee, d.Others = m, len(m.Roles) > 0 || len(d.Now.Experts) == 0
	case strings.HasPrefix(choice, choiceSeat):
		role := strings.TrimPrefix(choice, choiceSeat)
		if r, ok := roleOf(b, role); !ok || isUserAddress(r.Filler) || role == f.Step {
			return
		}
		d = d.toggled(f.Kind, role)
	}
	f.Council, f.Cursor = d, choice
	a.setForm(ws, id, f)
}

func (a *app) councilChange(ws string, live Board) (nodes []sdui.Node, shown bool) {
	next := *live.Pending
	was, will := stepNames(live, routeOrder(live)), stepNames(next, routeOrder(next))
	for _, s := range next.Steps {
		old, ok := stepOf(live, s.ID)
		if !ok {
			continue
		}
		now, then, name := councilOf(old), councilOf(s), cmp.Or(was[s.ID], will[s.ID])
		var lines []string
		if !slices.Equal(now.Experts, then.Experts) {
			nodes = append(nodes, nowThen("Experts at "+name, rolesOf(live, now.Experts), rolesOf(next, then.Experts)))
			n, _ := a.sessionsFor(ws, next, s, then.Experts)
			before, _ := a.sessionsFor(ws, live, old, now.Experts)
			lines = append(lines, sessionsText(n, before, "card on this step")+".")
		}
		if !now.Committee.equal(then.Committee) {
			nodes = append(nodes, nowThen("Who decides after "+name, a.decidesAfter(ws, live, old), a.decidesAfter(ws, next, s)))
			if then.Committee != nil {
				lines = append(lines, "A card can pass this step without you.")
			}
		}
		if len(lines) > 0 {
			nodes = append(nodes, sdui.Text(strings.Join(lines, " ")))
		}
	}
	return nodes, len(nodes) > 0
}
