package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/plugins/internal/agentsapi"
)

const (
	routeWalks     = 200
	routeNameSteps = 2
	routeNameRunes = 36

	decidesYes = "yes"
	decidesMay = "may"
	decidesNo  = "no"

	landsAlone = "merges without you"
)

type returnPlan struct {
	Main    []agentsapi.DecisionStep
	Earlier []agentsapi.DecisionStep
}

func (a *app) returnsOf(ws string, b Board, c Card, step string, atGate bool) returnPlan {
	gate, ok := stepOf(b, step)
	if !ok {
		return returnPlan{}
	}
	var been []string
	if atGate && isFinal(gate) {
		been = stepsBeen(a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID)))
	}
	names := stepNames(b, routeOrder(b))
	describe := func(ids []string) []agentsapi.DecisionStep {
		out := make([]agentsapi.DecisionStep, 0, len(ids))
		for _, id := range ids {
			s, _ := stepOf(b, id)
			out = append(out, agentsapi.DecisionStep{ID: id, Title: cmp.Or(names[id], titleOf(s)), Worker: a.returnWorker(ws, b, c, s), Route: a.routeWords(b, c, id), Rounds: roundsLine(b, c, step, id)})
		}
		return out
	}
	places, earlier := returnIDs(b, gate, atGate, been)
	return returnPlan{Main: describe(places), Earlier: describe(earlier)}
}

func (a *app) returnWorker(ws string, b Board, c Card, s Step) string {
	role, ok := roleOf(b, s.Role)
	if !ok {
		return ""
	}
	open := a.store.openClaims(ws)
	can := a.candidates(ws, b, c, s, role, open)
	if len(can) == 0 {
		return ""
	}
	past, _ := a.store.pastOpen(ws, c.ID, s.ID, "")
	same, _ := a.store.sameAgent(ws, b, c, s)
	if first := can[0].address(); len(can) > 1 && first != past.Agent && first != same {
		return ""
	}
	return can[0].Name
}

func returnIDs(b Board, gate Step, atGate bool, been []string) (places, earlier []string) {
	add := func(id string) {
		if !slices.Contains(places, id) {
			places = append(places, id)
		}
	}
	back := backOrder(b, gate.ID)
	if !atGate {
		return back, nil
	}
	dev, coded := lastCodeStep(b)
	switch {
	case !agentLeads(b, gate) && isFinal(gate) && coded:
		add(dev.ID)
	case agentLeads(b, gate):
		add(gate.ID)
	}
	for _, id := range back {
		add(id)
	}
	if !isFinal(gate) {
		return places, nil
	}
	if coded {
		add(dev.ID)
	}
	order := routeOrder(b)
	for _, id := range slices.Backward(order[:max(0, slices.Index(order, gate.ID))]) {
		if s, _ := stepOf(b, id); agentLeads(b, s) && s.Kind != kindReview && slices.Contains(been, id) && !slices.Contains(places, id) {
			earlier = append(earlier, id)
		}
	}
	return places, earlier
}

func mayReturn(b Board, step, to string, atGate bool, been []string) bool {
	gate, ok := stepOf(b, step)
	if !ok {
		return false
	}
	places, earlier := returnIDs(b, gate, atGate, been)
	return slices.Contains(places, to) || slices.Contains(earlier, to)
}

func reviseStep(b Board, step string) (string, error) {
	s, _ := stepOf(b, step)
	if !isFinal(s) || agentLeads(b, s) {
		return step, nil
	}
	dev, ok := lastCodeStep(b)
	if !ok {
		return "", errNoCodeStep
	}
	return dev.ID, nil
}

func returnCard(c *Card, b Board, to string, by Address) []Entry {
	if c.Step != to {
		if c.Loops == nil {
			c.Loops = map[string]int{}
		}
		c.Loops[c.Step+">"+to]++
	}
	return backTo(c, b, to, by)
}

func errNoReturn(from, to string) error {
	return fmt.Errorf("the card can not go back from %s to %s", from, to)
}

func stepsBeen(entries []Entry) []string {
	var out []string
	for _, e := range entries {
		if e.Kind == entryMove {
			out = append(out, e.From, e.To)
		}
	}
	return out
}

func backOrder(b Board, from string) []string {
	order := routeOrder(b)
	var steps []Step
	for _, m := range b.Moves {
		if s, ok := stepOf(b, m.To); ok && m.From == from && m.Back {
			steps = append(steps, s)
		}
	}
	slices.SortStableFunc(steps, func(x, y Step) int {
		if x.Code != y.Code {
			if x.Code {
				return -1
			}
			return 1
		}
		return cmp.Compare(slices.Index(order, y.ID), slices.Index(order, x.ID))
	})
	out := make([]string, len(steps))
	for i, s := range steps {
		out[i] = s.ID
	}
	return out
}

func lastCodeStep(b Board) (Step, bool) {
	if derivedBoard(b.ID) {
		return developerStep(b)
	}
	order, route := routeOrder(b), mainRoute(b)
	for _, ids := range [][]string{route, order} {
		for _, id := range slices.Backward(ids) {
			if s, ok := stepOf(b, id); ok && s.Code && s.Kind != kindReview {
				return s, true
			}
		}
	}
	return developerStep(b)
}

func agentLeads(b Board, s Step) bool {
	r, ok := roleOf(b, s.Role)
	return ok && !isHuman(r.Filler)
}

func titleOf(s Step) string { return cmp.Or(s.Title, s.ID) }

func placeName(b Board, id string) string {
	s, _ := stepOf(b, id)
	return cmp.Or(titleOf(s), id)
}

func roundsLine(b Board, c Card, from, to string) string {
	m, ok := allowed(b, from, to)
	n := c.Loops[from+">"+to]
	if !ok || !m.Back || n < m.Cap {
		return ""
	}
	return fmt.Sprintf("%d of %d rounds used. You can still send it back.", n, m.Cap)
}

type routeEnd struct {
	Mid  []string
	At   string
	Gate string
}

func routeEnds(b Board, c Card, id string) ([]routeEnd, bool) {
	var out []routeEnd
	var walk func(id string, mid, seen []string) bool
	walk = func(id string, mid, seen []string) bool {
		if len(out) >= routeWalks {
			return false
		}
		s, _ := stepOf(b, id)
		if len(seen) > 0 && agentLeads(b, s) {
			mid = append(slices.Clone(mid), titleOf(s))
		}
		gate := userDecides(b, c, s)
		if gate != decidesNo {
			out = append(out, routeEnd{Mid: mid, At: titleOf(s), Gate: gate})
		}
		if gate == decidesYes {
			return true
		}
		seen = append(slices.Clone(seen), id)
		last := true
		for _, m := range b.Moves {
			if m.From != id || m.Back || slices.Contains(seen, m.To) {
				continue
			}
			last = false
			if !walk(m.To, mid, seen) {
				return false
			}
		}
		if last {
			out = append(out, routeEnd{Mid: mid, At: titleOf(s), Gate: decidesNo})
		}
		return true
	}
	return out, walk(id, nil, nil)
}

// routeWords is routeLine for this reader. Several people may decide on the way, so another person reads no name.
func (a *app) routeWords(b Board, c Card, step string) string {
	line := routeLine(b, c, step)
	if a.me == nil && !a.forOther() {
		return line
	}
	return strings.NewReplacer("You may decide", "A person may decide", "You decide", "A person decides", "you decide", "a person decides", "without you", "without a person").Replace(line)
}

func userDecides(b Board, c Card, s Step) string {
	switch {
	case isFinal(s) && c.landsShared():
		return decidesNo
	case isFinal(s) && endsOf(b, c) == endsPR:
		return decidesYes
	case s.Gate == nil || !isHuman(s.Gate.Decider):
		return decidesNo
	case s.Gate.Committee != nil:
		return decidesMay
	case gateApplies(*s.Gate, c):
		return decidesYes
	}
	return decidesMay
}

func routeLine(b Board, c Card, step string) string {
	ends, whole := routeEnds(b, c, step)
	var at, may []string
	var paths [][]string
	alone := false
	add := func(list *[]string, name string) {
		if !slices.Contains(*list, name) {
			*list = append(*list, name)
		}
	}
	for _, e := range ends {
		switch e.Gate {
		case decidesYes:
			add(&at, e.At)
			paths = append(paths, e.Mid)
		case decidesMay:
			add(&may, e.At)
		default:
			alone = true
		}
	}
	tail := ""
	if alone {
		tail = ", or " + landsAlone
	}
	switch {
	case len(at) == 0 && len(may) == 0:
		return upperFirst(landsAlone)
	case len(at) == 0:
		return "You may decide at " + strings.Join(may, " or ") + ", else " + landsAlone
	case len(at) > 1 || len(may) > 0 || !whole:
		return "You decide at " + strings.Join(append(may, at...), " or ") + tail
	}
	least, most := len(paths[0]), len(paths[0])
	same := true
	for _, p := range paths {
		least, most = min(least, len(p)), max(most, len(p))
		same = same && slices.Equal(p, paths[0])
	}
	if most == 0 {
		return "You decide at " + at[0] + tail
	}
	names := strings.Join(paths[0], " → ")
	named := same && len(paths[0]) <= routeNameSteps && len([]rune(names)) <= routeNameRunes
	mid := names
	switch {
	case named:
	case least == most:
		mid = countNoun(least, "step")
	default:
		mid = strconv.Itoa(least) + "–" + strconv.Itoa(most) + " steps"
	}
	line := upperFirst(mid) + " → you decide"
	if !named || paths[0][len(paths[0])-1] != at[0] {
		line += " at " + at[0]
	}
	return line + tail
}
