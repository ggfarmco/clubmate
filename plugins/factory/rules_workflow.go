package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/sdui"
)

const (
	bigSteps = 16
	bigMoves = 32

	maxStepNames   = 2
	maxPathGates   = 3
	maxBusiestStep = 2
)

type sideTray struct {
	Steps    []string
	From, To string
	Also     []string
}

type workflow struct {
	Main, Side []string
	Trays      []sideTray
	In, Out    map[string]int
	More       map[string][]string
	Closes     map[string]string
	Big        bool

	names map[string]string
	place map[string]int
	ends  map[string]bool
	moves []Move
}

func workflowOf(b Board) workflow {
	order := routeOrder(b)
	w := workflow{In: map[string]int{}, Out: map[string]int{}, More: map[string][]string{}, Closes: map[string]string{}, names: stepNames(b, order), place: map[string]int{}, ends: map[string]bool{}, moves: b.Moves}
	for _, s := range b.Steps {
		w.ends[s.ID] = endStep(b, s)
	}
	path := mainRoute(b)
	for i, id := range order {
		switch {
		case w.ends[id]:
			w.place[id] = len(order) + i
		case slices.Contains(path, id):
			w.Main = append(w.Main, id)
			w.place[id] = i
		default:
			w.Side = append(w.Side, id)
			w.place[id] = i
		}
	}
	drawn := 0
	for _, m := range b.Moves {
		if !w.ends[m.To] {
			drawn++
		}
		if m.Back {
			w.Out[m.From]++
			w.In[m.To]++
		}
	}
	w.Big = len(w.Main)+len(w.Side) > bigSteps || drawn > bigMoves
	if w.Big {
		w.Trays = w.trays()
	}
	for i, id := range order {
		shown := map[string]bool{}
		if at := slices.Index(path, id); at >= 0 && at+1 < len(path) {
			next := path[at+1]
			shown[next] = true
			if w.ends[next] && len(w.forward(id)) > 1 {
				w.Closes[id] = next
			}
		} else if at < 0 && !w.Big && i+1 < len(order) {
			shown[order[i+1]] = true
		}
		for _, t := range w.Trays {
			if t.From == id {
				for _, s := range t.Steps {
					shown[s] = true
				}
			}
		}
		if w.Big && !slices.Contains(w.Main, id) {
			continue
		}
		if more := slices.DeleteFunc(w.forward(id), func(to string) bool { return shown[to] }); len(more) > 0 {
			w.More[id] = more
		}
	}
	return w
}

func (w workflow) forward(from string) []string {
	var out []string
	for _, m := range w.moves {
		if m.From == from && !m.Back {
			out = append(out, m.To)
		}
	}
	return w.sorted(out)
}

func (w workflow) sorted(ids []string) []string {
	slices.SortStableFunc(ids, func(x, y string) int { return cmp.Compare(w.place[x], w.place[y]) })
	return slices.Compact(ids)
}

func (w workflow) trays() []sideTray {
	var trays []sideTray
	for _, id := range w.Side {
		if slices.ContainsFunc(trays, func(t sideTray) bool { return slices.Contains(t.Steps, id) }) {
			continue
		}
		group, queue := map[string]bool{id: true}, []string{id}
		for len(queue) > 0 {
			at := queue[0]
			queue = queue[1:]
			for _, m := range w.moves {
				next := ""
				switch {
				case m.Back:
				case m.From == at:
					next = m.To
				case m.To == at:
					next = m.From
				}
				if next != "" && !group[next] && slices.Contains(w.Side, next) {
					group[next] = true
					queue = append(queue, next)
				}
			}
		}
		t := w.tray(group)
		if i := slices.IndexFunc(trays, func(o sideTray) bool { return t.From != "" && o.From == t.From && o.To == t.To }); i >= 0 {
			trays[i].Steps = w.sorted(append(trays[i].Steps, t.Steps...))
			trays[i].Also = w.sorted(append(trays[i].Also, t.Also...))
			continue
		}
		trays = append(trays, t)
	}
	return trays
}

func (w workflow) tray(group map[string]bool) sideTray {
	t := sideTray{Steps: slices.DeleteFunc(slices.Clone(w.Side), func(id string) bool { return !group[id] })}
	var ins, outs []string
	for _, m := range w.moves {
		switch {
		case m.Back:
		case group[m.To] && !group[m.From]:
			ins = append(ins, m.From)
		case group[m.From] && !group[m.To]:
			outs = append(outs, m.To)
		}
	}
	ins, outs = w.sorted(ins), w.sorted(outs)
	if len(ins) > 0 {
		t.From = ins[0]
	}
	steps := slices.DeleteFunc(slices.Clone(outs), func(id string) bool { return w.ends[id] })
	if i := slices.IndexFunc(steps, func(id string) bool { return t.From == "" || w.place[id] > w.place[t.From] }); i >= 0 {
		t.To = steps[i]
	} else if len(steps) > 0 {
		t.To = steps[0]
	}
	t.Also = slices.DeleteFunc(outs, func(id string) bool { return id == t.To })
	return t
}

func (w workflow) number(id string) int {
	return slices.Index(w.Main, id) + 1
}

func (w workflow) ref(id string) sdui.StepRef {
	if w.ends[id] {
		return sdui.StepRef{Label: w.names[id]}
	}
	return sdui.StepRef{ID: id}
}

func (w workflow) places(ids []string) string {
	numbers := make([]string, 0, len(ids))
	var names []string
	for _, id := range ids {
		if n := w.number(id); n > 0 {
			numbers = append(numbers, strconv.Itoa(n))
		} else {
			names = append(names, w.names[id])
		}
	}
	if len(numbers) > 0 {
		names = append([]string{oneOrMany(len(numbers), "step ", "steps ") + joinAnd(numbers)}, names...)
	}
	return joinAnd(names)
}

func joinAnd(parts []string) string {
	if len(parts) < 2 {
		return strings.Join(parts, "")
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

func (w workflow) alsoText(to []string) string {
	switch {
	case len(to) == 0:
		return ""
	case len(to) > maxStepNames, len(to) > 1 && slices.ContainsFunc(to, func(id string) bool { return w.number(id) == 0 }):
		return "also to " + countNoun(len(to), "step")
	}
	return "also to " + w.places(to)
}

func (w workflow) waysOn(id, also string) string {
	parts := []string{also}
	if to := w.Closes[id]; to != "" {
		parts = []string{"goes on to " + w.names[to], also}
	}
	return strings.Join(slices.DeleteFunc(parts, func(p string) bool { return p == "" }), ", ")
}

func (w workflow) alsoNames(id string) string {
	names := make([]string, 0, len(w.More[id]))
	for _, to := range w.More[id] {
		names = append(names, w.names[to])
	}
	if len(names) == 0 {
		return ""
	}
	verb := "also to "
	if slices.Contains(w.Side, id) && len(names) == len(w.forward(id)) {
		verb = "goes on to "
	}
	return verb + strings.Join(names, ", ")
}

func countsText(in, out int) string {
	var parts []string
	if in > 0 {
		parts = append(parts, fmt.Sprintf("%d in", in))
	}
	if out > 0 {
		parts = append(parts, fmt.Sprintf("%d out", out))
	}
	if len(parts) == 0 {
		return ""
	}
	return "back: " + strings.Join(parts, ", ")
}

func (w workflow) moveGroups(step string) []sdui.StepGroup {
	var out []sdui.StepGroup
	for _, g := range []struct {
		kind, title string
		back, in    bool
	}{
		{sdui.MovesNext, "Goes on to", false, false},
		{sdui.MovesBack, "Sends back to", true, false},
		{sdui.MovesFrom, "Comes from", false, true},
		{sdui.MovesReturns, "Comes back from", true, true},
	} {
		caps := map[string]int{}
		var ids []string
		for _, m := range w.moves {
			from, to := m.From, m.To
			if g.in {
				from, to = to, from
			}
			if from == step && m.Back == g.back {
				ids = append(ids, to)
				caps[to] = m.Cap
			}
		}
		if len(ids) == 0 {
			continue
		}
		group := sdui.StepGroup{Kind: g.kind, Title: g.title}
		if w.Big && len(ids) > 1 {
			group.Title += " " + countNoun(len(ids), "step")
		}
		ids = w.sorted(ids)
		same := !slices.ContainsFunc(ids, func(id string) bool { return caps[id] != caps[ids[0]] })
		if n := caps[ids[0]]; same && n > 0 {
			group.Note = "up to " + countNoun(n, "round") + oneOrMany(len(ids), "", " each")
		}
		for _, id := range ids {
			ref := w.ref(id)
			if n := caps[id]; !same && n > 0 {
				ref.Note = fmt.Sprintf("up to %d", n)
			}
			group.Steps = append(group.Steps, ref)
		}
		out = append(out, group)
	}
	return out
}

func (w workflow) busiest(moves map[string]int, line func(n int) string) []sdui.StepRef {
	most := 0
	for _, n := range moves {
		most = max(most, n)
	}
	var out []sdui.StepRef
	for _, id := range append(slices.Clone(w.Main), w.Side...) {
		if most > 1 && moves[id] == most && len(out) < maxBusiestStep {
			out = append(out, sdui.StepRef{ID: id, Detail: line(most)})
		}
	}
	return out
}

func (w workflow) overview(gates map[string]string, onlyYou, onlyTitle string, vacant map[string]bool) []sdui.StepGroup {
	path := countNoun(len(w.Main), "step")
	if n := len(w.Side); n > 0 {
		path += fmt.Sprintf(", %d more beside it", n)
	}
	out := []sdui.StepGroup{{Title: "Main path", Note: path}}
	all := append(slices.Clone(w.Main), w.Side...)
	var deciders, empty []sdui.StepRef
	same := true
	for _, id := range all {
		if words, ok := gates[id]; ok {
			deciders = append(deciders, sdui.StepRef{ID: id, Note: words})
			same = same && words == onlyYou
		}
		if vacant[id] {
			empty = append(empty, sdui.StepRef{ID: id})
		}
	}
	if len(deciders) > 0 {
		title := "Who decides"
		if same {
			title = onlyTitle
			for i := range deciders {
				deciders[i].Note = ""
			}
		}
		out = append(out, sdui.StepGroup{Title: title, Steps: deciders})
	}
	if len(empty) > 0 {
		out = append(out, sdui.StepGroup{Kind: sdui.GroupVacant, Title: "Nobody does it yet", Steps: empty})
	}
	most := w.busiest(w.In, func(n int) string { return countNoun(n, "step") + " can send a card back here" })
	most = append(most, w.busiest(w.Out, func(n int) string { return "can send a card back to " + countNoun(n, "step") })...)
	if len(most) > 0 {
		out = append(out, sdui.StepGroup{Title: "Where cards go back most", Steps: most})
	}
	return out
}

func (w workflow) summary(gates []string, youDecide string) string {
	line := countNoun(len(w.Main), "step") + " on the main path"
	if n := len(w.Side); n > 0 {
		line += fmt.Sprintf(", %d beside it", n)
	}
	line += "."
	switch {
	case len(gates) == 0:
	case len(gates) > maxPathGates:
		line += " " + youDecide + " at " + countNoun(len(gates), "step") + "."
	default:
		line += " " + youDecide + " at " + w.places(gates) + "."
	}
	return line
}
