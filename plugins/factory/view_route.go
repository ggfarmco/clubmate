package main

import (
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	openChange  = "Change who does it"
	openChoose  = "Choose who does it"
	openDecides = "Change who decides"

	textNobody     = "nobody yet"
	textAssumedYes = "The Board writer assumed that someone approves this step."
	textNobodyDoes = "Nobody does it yet"
	textAssumption = "The Board writer assumed this step."
	wordsPrefix    = "from your words: "
	wordsAssumed   = "my assumption"
	gatePrefix     = "gate" + keySeparator
)

func pickLine(page string, opens bool) sdui.HeaderPick {
	actions := pickedStepActions(opens)
	return sdui.HeaderPick{Node: page + routeSuffix, Hints: actionHints(actions), Entries: keyEntries(actions)}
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
	a = a.forGate(ws, b, s)
	var line string
	switch {
	case opensPR(b, s):
		return a.voice("Only you can approve. ", "Only %s can approve. ") + a.boardWords(ws, b).in("Clubmate then opens a pull request.")
	case g.Decider == "":
		return upperFirst(wordsNobodyApproves) + ": " + lineLandsItself + "."
	case g.Committee != nil:
		line = "The experts vote if a card goes on: " + ruleWords[g.Committee.Rule] + ". " + a.voice("You decide when the vote does not.", "%s decides when the vote does not.")
	case !isHuman(g.Decider):
		line = a.shortName(ws, g.Decider) + " decides if a card goes on."
	case g.Fallback == nil:
		line = a.voice("Only you decide if a card goes on. It waits until you answer.", "Only %[1]s decides if a card goes on. It waits until %[1]s answers.")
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
	return textAssumption
}

func (a *app) routePicture(ws, id string, live, b Board) (graph sdui.Node, assumed bool) {
	w := workflowOf(b)
	var nodes []sdui.GraphNode
	var edges []sdui.GraphEdge
	notOn := live.Pending != nil && mergeChanged(live, b)
	gates, vacant := map[string]string{}, map[string]bool{}
	for i, sid := range routeOrder(b) {
		if w.ends[sid] {
			continue
		}
		s, _ := stepOf(b, sid)
		source, guess := sourceLine(b, s.ID)
		names, full, empty := a.stepWho(ws, b, s)
		vacant[sid] = empty
		lines, gateGuess := a.stepLines(ws, b, w, s)
		node := sdui.GraphNode{ID: s.ID, Label: w.names[sid], Detail: names, Start: i == 0, Pending: guess || gateGuess, Pick: &sdui.StepPick{Who: full, Groups: w.moveGroups(sid), Lines: lines}}
		tips := []string{w.names[sid] + " · " + full}
		if isGate(s) {
			gates[sid] = a.gateWords(ws, b, s)
			if w.Big && opensPR(b, s) {
				gates[sid] = "only " + a.whom()
			}
			node.Kind, node.KindLabel = sdui.KindCheck, gatePrefix+gates[sid]
			tips = append(tips, gatePrefix+a.ruleLine(ws, b, s))
		}
		if source != "" {
			tips = append(tips, source)
		}
		assumed = assumed || node.Pending
		if live.Pending != nil && !hasStep(live, s.ID) {
			node.Tag = tagNew
		} else if notOn && isFinal(s) {
			node.Tag = tagNotOn
		}
		if !a.watches() {
			node.Pick.Open = openLabel(b, s, empty)
		}
		if w.Big {
			node.StepMarks = sdui.StepMarks{No: w.number(sid), Short: names, Vacant: empty, Decides: gates[sid], Also: w.waysOn(sid, w.alsoText(w.More[sid])), Counts: countsText(w.In[sid], w.Out[sid]), Pick: node.Pick}
		} else {
			node.Short, node.Vacant = names, empty
		}
		var out []sdui.GraphEdge
		node.Outs, out = w.lines(b, sid)
		edges = append(edges, out...)
		node.Tooltip = strings.Join(tips, "\n")
		nodes = append(nodes, node)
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
	graph = sdui.Graph(id+routeSuffix, props)
	if !props.Static {
		graph = sdui.WithOn(graph, sdui.OnSelect, sdui.Event(actionOpen))
	}
	return graph, assumed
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

func (a *app) gateBrief(ws string, b Board, s Step) string {
	parts := []string{"gate"}
	if len(s.Gate.When) > 0 && !opensPR(b, s) {
		parts = append(parts, "only on "+strings.Join(s.Gate.When, " or ")+" changes")
	}
	return strings.Join(append(parts, a.gateWords(ws, b, s)), keySeparator)
}

func (a *app) stepLines(ws string, b Board, w workflow, s Step) (lines []string, gateGuess bool) {
	source, guess := sourceLine(b, s.ID)
	if isGate(s) {
		lines = append(lines, a.deciderSentence(ws, b, s))
		if to := w.Closes[s.ID]; to != "" && !opensPR(b, s) {
			lines = append(lines, "A yes sends the card to "+w.names[to]+".")
		}
		_, gateGuess = sourceLine(b, "gate:"+s.ID)
	}
	if len(s.Experts) > 0 {
		lines = append(lines, "Experts look at each card first: "+changeSide{Board: b}.roles(s.Experts)+".")
	}
	if source != "" {
		lines = append(lines, a.sourceSentence(source))
	}
	if gateGuess && !guess {
		lines = append(lines, textAssumedYes)
	}
	return lines, gateGuess
}
