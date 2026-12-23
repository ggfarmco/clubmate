package main

import (
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	stepKeys = "j k step"

	openChange  = "Change who does it"
	openChoose  = "Choose who does it"
	openDecides = "Change who decides"

	textNobody     = "nobody yet"
	textNobodyDoes = "Nobody does it yet"
	textAssumption = "My assumption, not from your words."
	wordsPrefix    = "from your words: "
	wordsAssumed   = "my assumption"
	gatePrefix     = "gate" + keySeparator
)

type drawnRoute struct {
	node    sdui.Node
	assumed bool
	big     bool
}

func pickLine(page string, opens bool) sdui.HeaderPick {
	parts := []string{stepKeys, "Tab its moves"}
	if opens {
		parts = append(parts, "↩ change who does it")
	}
	line := strings.Join(append(parts, "Esc clear"), keySeparator)
	return sdui.HeaderPick{Node: page + routeSuffix, Hints: line, Keys: line + keysSuffix, KeysShort: shortKeyLine(line)}
}

func (a *app) stepWho(ws string, b Board, s Step) (names, full string, vacant bool) {
	r, ok := roleOf(b, s.Role)
	if !ok {
		return "no role", "No role", false
	}
	var short, long, runs []string
	add := func(name, run string) {
		short = append(short, name)
		if run != "" && !slices.Contains(runs, run) {
			runs = append(runs, run)
		}
		long = append(long, strings.Join(slices.DeleteFunc([]string{name, run}, func(p string) bool { return p == "" }), keySeparator))
	}
	if r.Filler != "" && !strings.HasPrefix(string(r.Filler), addrAgent+":") {
		add(a.whoName(ws, r.Filler), "")
	}
	for _, ag := range a.store.agents(ws) {
		if !fills(ag, r) {
			continue
		}
		run := ""
		if !a.watches() {
			run = runtimeModel(ag)
		}
		add(ag.Name, run)
	}
	if len(short) == 0 {
		return textNobody, textNobodyDoes, true
	}
	names = strings.Join(short, ", ")
	if len(runs) == 1 && !slices.Contains(long, short[0]) {
		return names, names + keySeparator + runs[0], false
	}
	return names, strings.Join(long, ", "), false
}

func (a *app) deciderSentence(ws string, b Board, s Step) string {
	g := s.Gate
	var line string
	switch {
	case opensPR(b, s):
		line = a.voice("Only you can approve. ", "Only %s can approve. ") + a.boardWords(ws, b).in("Clubmate then opens a pull request.")
	case g.Decider == "":
		return upperFirst(wordsNobodyApproves) + ": " + lineLandsItself + "."
	case g.Committee != nil:
		line = "The experts vote if a card goes on: " + ruleWords[g.Committee.Rule] + ". " + a.voice("You decide when the vote does not.", "%s decides when the vote does not.")
	case !isHuman(g.Decider):
		line = a.shortName(ws, g.Decider) + " decides if a card goes on."
	case g.Fallback == nil:
		line = a.voice("Only you decide if a card goes on. No fallback: it waits for you.", "Only %[1]s decides if a card goes on. No fallback: it waits for %[1]s.")
	default:
		line = a.voice("You decide if a card goes on. ", "%s decides if a card goes on. ") + a.shortName(ws, g.Fallback.To) + " decides after " + waitText(g.Fallback.After) + " without an answer."
	}
	if len(g.When) > 0 {
		line += " This gate is only for cards that change the " + strings.Join(g.When, " or ") + "."
	}
	return line
}

func (a *app) sourceSentence(text string) string {
	words, ok := strings.CutPrefix(text, wordsPrefix)
	switch {
	case text == "":
		return ""
	case ok:
		return a.voice("From your words", "From the words of %s") + ": “" + words + "”"
	}
	return a.voice(textAssumption, "An assumption, not from the words of %s.")
}

func (a *app) routeOf(ws, id string, live, b Board, mac, picks bool) drawnRoute {
	w := workflowOf(b)
	var nodes []sdui.GraphNode
	var edges []sdui.GraphEdge
	anyAssumed := false
	notOn := live.Pending != nil && mergeChanged(live, b)
	gates, vacant := map[string]string{}, map[string]bool{}
	for i, sid := range routeOrder(b) {
		if w.ends[sid] {
			continue
		}
		s, _ := stepOf(b, sid)
		text, assumed := sourceLine(b, s.ID)
		who := a.stepFiller(ws, b, s)
		names, full, empty := a.stepWho(ws, b, s)
		vacant[sid] = empty
		pick := &sdui.StepPick{Who: full, Groups: w.moveGroups(sid)}
		if n := len(s.Experts); n > 0 {
			count := keySeparator + countNoun(n, "expert")
			who, names = who+count, names+count
		}
		tips := []string{w.names[sid] + " · " + who}
		node := sdui.GraphNode{ID: s.ID, Label: w.names[sid], Detail: who, Start: i == 0, Pending: assumed}
		if isGate(s) {
			gates[sid] = a.gateWords(ws, b, s)
			if w.Big && opensPR(b, s) {
				gates[sid] = "only " + a.whom()
			}
			node.Kind, node.KindLabel = sdui.KindCheck, gatePrefix+gates[sid]
			pick.Lines = append(pick.Lines, a.deciderSentence(ws, b, s))
			if to := w.Closes[sid]; to != "" && !opensPR(b, s) {
				pick.Lines = append(pick.Lines, "A yes sends the card to "+w.names[to]+".")
			}
			gateText, gateAssumed := sourceLine(b, "gate:"+s.ID)
			tips = append(tips, gatePrefix+a.ruleLine(ws, b, s))
			if gateText != "" && gateText != text {
				tips = append(tips, "gate "+gateText)
			}
			node.Pending = node.Pending || gateAssumed
		}
		if len(s.Experts) > 0 {
			pick.Lines = append(pick.Lines, "Experts look at each card first: "+changeSide{Board: b}.roles(s.Experts)+".")
		}
		anyAssumed = anyAssumed || node.Pending
		if text != "" {
			tips = append(tips, text)
			pick.Lines = append(pick.Lines, a.sourceSentence(text))
		}
		if live.Pending != nil && !hasStep(live, s.ID) {
			node.Tag = tagNew
		}
		if notOn && isFinal(s) && node.Tag == "" {
			node.Tag = tagNotOn
		}
		if mac && !a.watches() {
			pick.Open = openLabel(b, s, empty)
		}
		if w.Big {
			node.StepMarks = sdui.StepMarks{No: w.number(sid), Short: names, Vacant: empty, Decides: gates[sid], Also: w.waysOn(sid, w.alsoText(w.More[sid])), Counts: countsText(w.In[sid], w.Out[sid])}
		} else {
			node.Short, node.Vacant = names, empty
		}
		if picks || !mac && w.Big {
			node.Pick = pick
		}
		var out []sdui.GraphEdge
		node.Outs, out = w.lines(b, sid)
		edges = append(edges, out...)
		node.Tooltip = strings.Join(tips, "\n")
		nodes = append(nodes, node)
	}
	out := drawnRoute{assumed: anyAssumed, big: w.Big}
	if !mac {
		out.node = a.phoneRoute(ws, id, b, w, nodes)
		return out
	}
	props := sdui.GraphProps{Nodes: nodes, Edges: edges, Static: a.watches(), Fill: true, Full: true, FullBack: nameHowto}
	if w.Big {
		path := sdui.GraphPath{Main: w.Main}
		for _, t := range w.Trays {
			path.Trays = append(path.Trays, sdui.StepTray{Steps: t.Steps, From: t.From, To: t.To, Also: w.alsoText(t.Also)})
		}
		props.Path = &path
		props.Overview = w.overview(gates, "only "+a.whom(), a.voice("Only you decide at", "Only %s decides at"), vacant)
	}
	out.node = sdui.Graph(id+routeSuffix, props)
	return out
}

func opensPR(b Board, s Step) bool {
	return isFinal(s) && b.Ends == endsPR
}

func openLabel(b Board, s Step, vacant bool) string {
	if isFinal(s) {
		return openDecides
	}
	if _, ok := roleOf(b, s.Role); !ok {
		return ""
	}
	if vacant {
		return openChoose
	}
	return openChange
}

func (w workflow) lines(b Board, step string) ([]sdui.GraphOut, []sdui.GraphEdge) {
	var outs []sdui.GraphOut
	var edges []sdui.GraphEdge
	for _, m := range w.moves {
		if m.From != step {
			continue
		}
		if w.ends[m.To] {
			outs = append(outs, sdui.GraphOut{ID: outDone, Label: strings.ToLower(w.names[m.To]), State: sdui.EdgePlain, End: true})
			continue
		}
		out := sdui.GraphOut{ID: m.To, Label: "→ " + w.names[m.To], State: sdui.EdgePlain}
		edge := sdui.GraphEdge{From: step, Out: m.To, To: m.To, State: sdui.EdgePlain}
		tip := w.names[m.From] + " → " + w.names[m.To]
		if m.Back {
			out.Label = "↩ " + w.names[m.To]
			out.State, edge.State = sdui.EdgeNever, sdui.EdgeNever
			tip = w.names[m.From] + " sends back to " + w.names[m.To]
			if m.Cap > 0 {
				out.Label += fmt.Sprintf(" · cap %d", m.Cap)
				edge.Label = fmt.Sprintf("back · cap %d", m.Cap)
				tip += fmt.Sprintf(" · up to %d rounds", m.Cap)
			}
		}
		if text, _ := sourceLine(b, m.From+">"+m.To); text != "" {
			tip += " · " + text
		}
		edge.Tooltip = tip
		outs = append(outs, out)
		edges = append(edges, edge)
	}
	return outs, edges
}

func (a *app) phoneRoute(ws, id string, b Board, w workflow, nodes []sdui.GraphNode) sdui.Node {
	steps := make([]sdui.RouteStep, 0, len(nodes))
	var yours []string
	for _, n := range nodes {
		s, _ := stepOf(b, n.ID)
		step := sdui.RouteStep{ID: n.ID, Label: n.Label, Note: n.Detail, State: sdui.StepAhead, StepMarks: n.StepMarks}
		if n.Tag == tagNew {
			step.Tag = tagNew
		}
		if n.Pending {
			step.Short += keySeparator + wordsAssumed
		}
		if !w.Big {
			step.Also = w.waysOn(n.ID, w.alsoNames(n.ID))
			step.Pick = nil
		}
		if isGate(s) {
			step.Gate = a.gateBrief(ws, b, s)
			if n.Tag == tagNotOn {
				step.Gate += keySeparator + tagNotOn
			}
			step.Decides = strings.TrimPrefix(step.Gate, gatePrefix)
			if isHuman(s.Gate.Decider) && s.Gate.Committee == nil {
				yours = append(yours, n.ID)
			}
		}
		step.Back = w.backLine(n.ID)
		steps = append(steps, step)
	}
	route := sdui.Route(id+routeSuffix, steps)
	if !w.Big {
		return route
	}
	trays := make([]sdui.StepTray, 0, len(w.Trays))
	for _, t := range w.Trays {
		tray := sdui.StepTray{Steps: t.Steps, From: t.From, To: t.To}
		on := t.Also
		if t.To != "" {
			on = w.sorted(append(slices.Clone(t.Also), t.To))
		}
		if len(on) > 0 {
			tray.Note = "goes on to " + w.places(on)
		}
		if len(t.Steps) > 1 {
			tray.Title = countNoun(len(t.Steps), "step") + " beside the path"
		} else {
			tray.Note = strings.Join(slices.DeleteFunc([]string{"beside the path", tray.Note}, func(p string) bool { return p == "" }), ", ")
		}
		trays = append(trays, tray)
	}
	return sdui.WithRoutePlan(route, w.summary(yours, a.voice("You decide", "%s decides")), trays)
}

func (w workflow) backLine(step string) string {
	var backs []string
	for _, m := range w.moves {
		if m.From != step || !m.Back {
			continue
		}
		back := "↩ back to " + w.names[m.To]
		if m.Cap > 0 {
			back += fmt.Sprintf(", cap %d", m.Cap)
		}
		backs = append(backs, back)
	}
	return strings.Join(backs, keySeparator)
}

func (a *app) gateBrief(ws string, b Board, s Step) string {
	parts := []string{"gate"}
	if len(s.Gate.When) > 0 {
		parts = append(parts, "only on "+strings.Join(s.Gate.When, " or ")+" changes")
	}
	return strings.Join(append(parts, a.gateWords(ws, b, s)), keySeparator)
}
