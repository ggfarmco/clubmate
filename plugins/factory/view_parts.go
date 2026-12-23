package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actionPartOpen = "partOpen"
	actionPartAct  = "partAct"
	actionLeaveAsk = "leaveAsk"
	actionLeaveOut = "leaveOut"
	actionTryAgain = "tryAgain"

	partActOpen  = "open"
	partActRetry = "retry"
	partActLeave = "leave"
	partActGoOn  = "goon"

	formLeaveOut = "leaveOut"

	partsSuffix  = "/parts"
	finishedRow  = "done"
	finishedPart = "done"
	plannedPart  = "plan"

	partsFoot = "Lines of code without tests, docs and generated files."

	partKeyHints = "T thread · @ mention · E edit · W leave the part out · F moves only · R open review · O open in Agents · ⌘N new card or idea · Esc back"
	partsHints   = "J K part · ↩ open the part or the finished parts · ⌘↩ try the picked stuck part again · "
)

var partPageKeys = []string{"f", "t", "shift+2", "e", "r", "o", "cmd+n", "cmd+[", "esc"}

type partSpot struct {
	Card Card
	From string
}

type partsView struct {
	node  sdui.Node
	picks []string
	rows  map[string]Card
	kinds map[string]string
	at    string
	open  bool
	plan  bool
}

func partOrder(parts []Card, hot func(Card) bool) []partSpot {
	in := map[string]Card{}
	for _, p := range parts {
		in[p.ID] = p
	}
	above := func(p Card) (Card, bool) {
		var best Card
		for _, id := range p.Part.After {
			if d, ok := in[id]; ok && d.Part.N > best.part() {
				best = d
			}
		}
		return best, best.Part != nil
	}
	root := func(p Card) string {
		for {
			up, ok := above(p)
			if !ok {
				return p.ID
			}
			p = up
		}
	}
	hotRoots := map[string]bool{}
	for _, p := range parts {
		if hot(p) {
			hotRoots[root(p)] = true
		}
	}
	sorted := slices.SortedStableFunc(slices.Values(parts), func(x, y Card) int {
		if hx, hy := hotRoots[root(x)], hotRoots[root(y)]; hx != hy {
			if hx {
				return -1
			}
			return 1
		}
		return cmp.Compare(x.Part.N, y.Part.N)
	})
	var out []partSpot
	var walk func(from string)
	walk = func(from string) {
		for _, p := range sorted {
			if up, _ := above(p); up.ID == from {
				out = append(out, partSpot{Card: p, From: from})
				walk(p.ID)
			}
		}
	}
	walk("")
	return out
}

func partRange(parts []Card) string {
	type span struct{ from, to Card }
	var spans []span
	for _, p := range slices.SortedFunc(slices.Values(parts), func(x, y Card) int { return cmp.Compare(x.Part.N, y.Part.N) }) {
		if n := len(spans); n > 0 && spans[n-1].to.Part.N == p.Part.N-1 {
			spans[n-1].to = p
			continue
		}
		spans = append(spans, span{p, p})
	}
	var words []string
	for _, s := range spans {
		switch s.to.Part.N - s.from.Part.N {
		case 0:
			words = append(words, cardNo(s.from))
		case 1:
			words = append(words, cardNo(s.from), cardNo(s.to))
		default:
			words = append(words, cardNo(s.from)+"–"+cardNo(s.to))
		}
	}
	return texts.And(words)
}

func partsSummary(words []partWord) string {
	n := map[string]int{}
	total := 0
	notStarted := false
	for _, w := range words {
		if w.Kind == wordLeft {
			continue
		}
		total++
		n[w.Kind]++
		notStarted = notStarted || w.Text == partNotStarted
	}
	var out []string
	add := func(kind, one, many string) {
		switch n[kind] {
		case 0:
		case 1:
			out = append(out, "1 "+one)
		default:
			out = append(out, strconv.Itoa(n[kind])+" "+many)
		}
	}
	add(wordAsk, "asks you", "ask you")
	add(wordBad, "stuck", "stuck")
	add(wordStop, "stopped", "stopped")
	add(wordWork, "at work", "at work")
	if notStarted {
		add(wordWait, "not started", "not started")
	} else {
		add(wordWait, "waits", "wait")
	}
	switch {
	case total == 0:
		out = append(out, "all parts left out")
	case n[wordDone] == total:
		out = append(out, fmt.Sprintf("All %d done", total))
	default:
		out = append(out, fmt.Sprintf("%d of %d done", n[wordDone], total))
	}
	return strings.Join(out, keySeparator)
}

func builtLines(p Card) int {
	size := p.Part.Size
	switch {
	case size == nil:
		return 0
	case size.Landed != nil:
		return *size.Landed
	}
	return size.Lines
}

func overWords(p Card) string {
	n := builtLines(p)
	if n <= maxPartLines {
		return ""
	}
	text := thousands(n-maxPartLines) + " over the limit of " + thousands(maxPartLines) + " lines."
	size := p.Part.Size
	switch {
	case size.Over != "":
		return text + " " + size.Over
	case n > size.Lines:
		return text + " Fixes during its landing added " + thousands(n-size.Lines) + "."
	}
	return text
}

func linesText(n int) string {
	if n == 0 {
		return ""
	}
	return thousands(n)
}

func openParts(parts []Card) []Card {
	return slices.DeleteFunc(slices.Clone(parts), partClosed)
}

func wayOut(parent, part Card, parts []Card) string {
	open := openParts(parts)
	var on []string
	for _, p := range open {
		if slices.Contains(p.Part.After, part.ID) {
			on = append(on, cardNo(p))
		}
	}
	if len(on) == 0 {
		return fmt.Sprintf("The other parts go on. #%s is finished only when this one is done or left out.", cardNo(parent))
	}
	verb, rest := "build", "the "+strconv.Itoa(len(open))+" open parts"
	if len(on) == 1 {
		verb = "builds"
	}
	if len(open) == 2 {
		rest = "both"
	}
	return fmt.Sprintf("%s %s on it, so it cannot be left out. If it stays stuck, move #%s back to the plan: one developer then builds %s.", texts.And(on), verb, cardNo(parent), rest)
}

func leaveWords(parent, part Card) (title, message string) {
	return fmt.Sprintf("Leave out %s “%s”?", cardNo(part), part.Title), fmt.Sprintf("#%s goes on without it. The branch of %s and its work are kept.", cardNo(parent), cardNo(part))
}

func blockedWhy(p Card) string {
	why := p.Why
	if p.State == stateCapReached {
		why = cmp.Or(why, markCapReached)
	}
	return capital(cmp.Or(why, "no reason given"))
}

func (a *app) partsNode(ws, id string, b Board, c Card, q url.Values, mac bool) (partsView, bool) {
	if c.Split == nil {
		return partsView{}, false
	}
	parts := a.store.partsOf(ws, c.ID)
	if len(parts) == 0 {
		if len(c.Split.Plan) == 0 || c.Split.Done || closed(c.State) {
			return partsView{}, false
		}
		return a.plannedParts(ws, id, b, c, q, mac), true
	}
	code, _ := developerStep(b)
	words := map[string]partWord{}
	all := make([]partWord, 0, len(parts))
	for _, p := range parts {
		words[p.ID] = a.wordOf(ws, c, p, a.now())
		all = append(all, words[p.ID])
	}
	var done, left []Card
	for _, p := range parts {
		switch {
		case p.Part.over():
			left = append(left, p)
		case p.State == stateDone:
			done = append(done, p)
		}
	}
	v := partsView{rows: map[string]Card{}, kinds: map[string]string{finishedRow: finishedPart}, open: q.Get(finishedPart) != ""}
	props := sdui.PartsProps{
		Title: "Parts", Summary: partsSummary(all), Columns: []string{"Lines planned", "written", "Lines written", "plan"},
		Open: actionPartOpen, Act: actionPartAct,
		Folded: c.Split.Done && c.Step != code.ID,
	}
	switch {
	case props.Folded:
		props.Summary = foldedSummary(done)
	case c.assembled(b):
		props.Summary = fmt.Sprintf("All %d done", len(done))
		if cl, ok := a.store.claim(ws, c.ID); ok {
			props.Summary += keySeparator + a.whoName(ws, cl.Agent) + " puts them together"
		}
	case c.State != stateParts && !c.Split.Done && !closed(c.State) && c.Step != code.ID && len(openParts(parts)) > 0:
		props.Note = a.movedAway(ws, b, c, code.ID, parts)
		props.Acts = []sdui.PartAct{{ID: partActGoOn, Label: "Go on with the parts"}}
	}
	lines := partOrder(openParts(parts), func(p Card) bool { return words[p.ID].Kind == wordAsk || words[p.ID].Kind == wordBad })
	for _, l := range lines {
		v.picks = append(v.picks, l.Card.ID)
	}
	finished := partOrder(done, func(Card) bool { return false })
	if len(done) > 0 {
		v.picks = append(v.picks, finishedRow)
		if v.open {
			for _, l := range finished {
				v.picks = append(v.picks, l.Card.ID)
			}
		}
	}
	for _, p := range left {
		v.picks = append(v.picks, p.ID)
	}
	closedParts := map[string]bool{}
	for _, p := range parts {
		v.rows[p.ID], v.kinds[p.ID] = p, words[p.ID].Kind
		closedParts[p.ID] = p.State == stateDone && !p.Part.over()
	}
	if a.form(ws, id).Kind == formReview {
		v.picks = nil
	}
	if mac && !props.Folded {
		v.at = partStop(v.picks, a.cursor(ws, cardPage(c.ID)), closedParts)
		props.Selected = v.at
	}
	key := func(row, combo string) string {
		if row == v.at {
			return combo
		}
		return ""
	}
	row := func(l partSpot) sdui.PartRow {
		p := l.Card
		return sdui.PartRow{
			ID: p.ID, Kind: sdui.PartRowPart, Number: cardNo(p), Title: p.Title, State: words[p.ID].Text, Tone: words[p.ID].Kind,
			Planned: linesText(p.Part.Lines), Written: linesText(builtLines(p)), From: l.From, Over: builtLines(p) > maxPartLines,
		}
	}
	for _, l := range lines {
		r := row(l)
		switch words[l.Card.ID].Kind {
		case wordAsk:
			r.Detail = l.Card.Ask
			r.Acts = []sdui.PartAct{{ID: partActOpen, Label: "Answer", Key: key(r.ID, "↩")}}
		case wordBad:
			r.Detail, r.Way = blockedWhy(l.Card), wayOut(c, l.Card, parts)
			r.Acts = []sdui.PartAct{{ID: partActRetry, Label: "Try again", Icon: "arrow.clockwise", Key: key(r.ID, "⌘↩")}}
			if a.mayLeaveOut(ws, l.Card) == nil {
				title, message := leaveWords(c, l.Card)
				r.Acts = append(r.Acts, sdui.PartAct{ID: partActLeave, Label: "Leave out…", Confirm: title, Message: message})
			}
		}
		props.Rows = append(props.Rows, r)
	}
	if len(done) > 0 {
		r := sdui.PartRow{ID: finishedRow, Kind: sdui.PartRowFinished, Title: partRange(done), State: "Done, in the branch of #" + cardNo(c), Tone: sdui.PartDone, Opened: v.open}
		planned, written := 0, 0
		var over []string
		for _, l := range finished {
			planned, written = planned+l.Card.Part.Lines, written+builtLines(l.Card)
			why := overWords(l.Card)
			if why != "" {
				r.Over = true
				over = append(over, cardNo(l.Card)+" is "+why)
			}
			if v.open {
				nested := row(l)
				nested.State, nested.Detail = "", why
				r.Rows = append(r.Rows, nested)
			}
		}
		r.Planned, r.Written = linesText(planned), linesText(written)
		if v.open {
			props.Foot = partsFoot
		} else {
			r.Detail = strings.Join(over, "\n")
		}
		props.Rows = append(props.Rows, r)
	}
	for _, p := range left {
		r := row(partSpot{Card: p})
		r.Kind, r.Planned, r.Written, r.Over = sdui.PartRowLeft, "", "", false
		props.Rows = append(props.Rows, r)
	}
	if props.Folded {
		v.picks = nil
	}
	v.node = sdui.Parts(id+partsSuffix, props)
	return v, true
}

func (a *app) plannedParts(ws, id string, b Board, c Card, q url.Values, mac bool) partsView {
	v := partsView{rows: map[string]Card{}, kinds: map[string]string{}, plan: true}
	plans := map[string]PlanPart{}
	parts := make([]Card, 0, len(c.Split.Plan))
	ids := map[string]string{}
	for i, p := range c.Split.Plan {
		ids[p.Key] = agentsapi.PartID(c.ID, i+1)
		plans[ids[p.Key]] = p
	}
	for i, p := range c.Split.Plan {
		var after []string
		for _, key := range p.After {
			after = append(after, ids[key])
		}
		parts = append(parts, Card{ID: ids[p.Key], Number: c.Number, Title: p.Title, Part: &Part{Parent: c.ID, N: i + 1, After: after, Lines: p.Lines}})
	}
	numbers := map[string]string{}
	for _, p := range parts {
		numbers[p.ID], v.kinds[p.ID] = cardNo(p), plannedPart
	}
	props := sdui.PartsProps{
		Title: "Parts", Summary: fmt.Sprintf("%d planned · %d at a time", len(parts), partsAtOnce), Columns: []string{"Lines planned", "", "Lines planned", ""},
		Open: actionPartOpen, Act: actionPartAct,
	}
	if code, ok := developerStep(b); ok && c.Step != code.ID {
		order := routeOrder(b)
		if i := slices.Index(order, code.ID); i > 0 {
			before, _ := stepOf(b, order[i-1])
			props.Note = fmt.Sprintf("They start by themselves after “%s”. To change them, write to @%s below.", cmp.Or(before.Title, roleTitle(b, before)), roleTitle(b, code))
		}
	}
	lines := partOrder(parts, func(Card) bool { return false })
	for _, l := range lines {
		v.picks = append(v.picks, l.Card.ID)
	}
	if mac {
		v.at = partStop(v.picks, a.cursor(ws, cardPage(c.ID)), nil)
		props.Selected = v.at
	}
	for _, l := range lines {
		r := sdui.PartRow{ID: l.Card.ID, Kind: sdui.PartRowPart, Number: cardNo(l.Card), Title: l.Card.Title, State: "Goes first", Tone: sdui.PartWait, Planned: linesText(l.Card.Part.Lines), From: l.From}
		if len(l.Card.Part.After) > 0 {
			var after []string
			for _, id := range l.Card.Part.After {
				after = append(after, numbers[id])
			}
			r.State = "After " + texts.And(after)
		}
		if q.Get(plannedPart) == r.ID {
			r.Detail = clip(plans[r.ID].Text, partNotes/6)
		}
		props.Rows = append(props.Rows, r)
	}
	v.node = sdui.Parts(id+partsSuffix, props)
	return v
}

func foldedSummary(done []Card) string {
	lines, over := 0, 0
	for _, p := range done {
		lines += builtLines(p)
		if builtLines(p) > maxPartLines {
			over++
		}
	}
	text := fmt.Sprintf("%d done", len(done))
	if lines > 0 {
		text += keySeparator + thousands(lines) + " lines"
	}
	if over > 0 {
		text += keySeparator + countNoun(over, "part") + " over " + thousands(maxPartLines)
	}
	return text
}

func (a *app) movedAway(ws string, b Board, c Card, code string, parts []Card) string {
	at := c.Updated
	if log := a.store.log(ws, c.ID); len(log) > 0 {
		at = log[len(log)-1].At
		for _, s := range slices.Backward(log) {
			if s.Step != c.Step {
				break
			}
			at = s.At
		}
	}
	step, _ := stepOf(b, c.Step)
	moved := fmt.Sprintf("You moved the card to %s at %s.", cmp.Or(step.Title, roleTitle(b, step)), clockOrDate(at, a.now()))
	open := len(openParts(parts))
	order := routeOrder(b)
	if slices.Index(order, c.Step) > slices.Index(order, code) {
		return fmt.Sprintf("%s It goes on without %d of its %d parts.", moved, open, wholeParts(parts))
	}
	rest := fmt.Sprintf("the %d open parts", open)
	if open == 1 {
		rest = "the open part"
	}
	return fmt.Sprintf("%s When the plan step ends, one developer builds %s in one go.", moved, rest)
}

func wholeParts(parts []Card) int {
	n := 0
	for _, p := range parts {
		if !p.Part.over() {
			n++
		}
	}
	return n
}

func partStop(stops []string, cursor string, finished map[string]bool) string {
	switch {
	case slices.Contains(stops, cursor):
		return cursor
	case finished[cursor] && slices.Contains(stops, finishedRow):
		return finishedRow
	case len(stops) > 0:
		return stops[0]
	}
	return ""
}

func (v partsView) keys(form string) []string {
	if len(v.picks) == 0 {
		return nil
	}
	keys := []string{"j", "k", "down", "up", "return"}
	if v.kinds[v.at] == wordBad && form == "" {
		keys = append(keys, "cmd+return")
	}
	return keys
}

func (v partsView) line() string {
	switch {
	case len(v.picks) == 0:
		return cardKeyLine
	case v.plan:
		return "j k part · ↩ open it · T thread · Esc back"
	case v.kinds[v.at] == wordBad:
		return "⌘↩ try again · ↩ open the part · j k part · S move · Esc back"
	case v.kinds[v.at] == wordAsk:
		return "↩ answer · j k part · T thread · S move · Esc back"
	case v.at == finishedRow && v.open:
		return "j k part · ↩ close the finished parts · T thread · S move · Esc back"
	case v.at == finishedRow:
		return "j k part · ↩ open the finished parts · T thread · S move · Esc back"
	}
	return "j k part · ↩ open it · T thread · S move · E edit · Esc back"
}

func (a *app) partKeyLine(ws string, part Card) string {
	parent, _ := a.parentOf(ws, part)
	switch {
	case !stuckPart(parent, part) && a.reviewable(ws, part):
		return "T thread · R review · Esc back"
	case !stuckPart(parent, part):
		return "T thread · Esc back"
	case a.mayLeaveOut(ws, part) == nil:
		return "⌘↩ try again · W leave out · Esc back"
	}
	return "⌘↩ try again · T thread · Esc back"
}

func (a *app) partsWords(ws string, b Board, c Card) *stateWords {
	if parent, ok := a.parentOf(ws, c); ok {
		if c.State == stateAsksYou {
			return nil
		}
		word := a.wordOf(ws, parent, c, a.now())
		tone := ""
		if word.Kind == wordBad {
			tone = toneDanger
		}
		return &stateWords{Plain: word.Text, Tone: tone}
	}
	if c.State != stateParts && !c.assembled(b) {
		return nil
	}
	s := a.swarmOf(ws, b, c)
	return &stateWords{Plain: s.Text, Tone: s.Tone}
}

func stuckPart(parent, part Card) bool {
	return parent.State == stateParts && (part.State == stateBlocked || part.State == stateCapReached)
}

func (a *app) partPageKeys(ws string, parent, part Card) []string {
	keys := slices.Clone(partPageKeys)
	if !stuckPart(parent, part) && a.mayLeaveOut(ws, part) == nil {
		keys = append(keys, "w")
	}
	return keys
}

func (a *app) stuckNode(ws, id string, parent, part Card, free bool) sdui.Node {
	again := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/part/again", "Try again", "arrow.clockwise"), actionTryAgain), sdui.VariantPrimary)
	leave := a.leaveButton(id+"/part/leave", parent, part)
	if free {
		again, leave = sdui.WithShortcut(again, "cmd+return"), sdui.WithYieldsToText(sdui.WithShortcut(leave, "w"))
	}
	children := []sdui.Node{sdui.StrongText(a.wordOf(ws, parent, part, a.now()).Text), sdui.Markdown(blockedWhy(part))}
	if a.mayLeaveOut(ws, part) == nil {
		return sdui.Card("danger", "exclamationmark.triangle", append(children, sdui.WithGap(sdui.HStack(again, leave), buttonGap))...)
	}
	return sdui.Card("danger", "exclamationmark.triangle", append(children, sdui.HStack(again), sdui.MutedText(wayOut(parent, part, a.store.partsOf(ws, parent.ID))))...)
}

func (a *app) leaveButton(id string, parent, part Card) sdui.Node {
	title, message := leaveWords(parent, part)
	return sdui.WithConfirmMessage(sdui.WithVariant(sdui.WithAction(sdui.Button(id, "Leave out…", ""), actionLeaveOut), sdui.VariantSecondary), title, message)
}

func leaveForm(id string, parent, part Card) sdui.Node {
	title, message := leaveWords(parent, part)
	yes := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/leave", "Leave out", ""), actionLeaveOut), sdui.VariantPrimary), "cmd+return"))
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	return sdui.Form(id+"/form", sdui.StrongText(title), sdui.MutedText(message), sdui.WithGap(sdui.HStack(yes, cancel), buttonGap))
}

func (a *app) partFacts(ws string, parent, part Card) []sdui.Node {
	fact := func(name string, body ...sdui.Node) sdui.Node {
		return sdui.WithGap(sdui.VStack(append([]sdui.Node{sdui.MutedText(name)}, body...)...), 2)
	}
	lines := thousands(part.Part.Lines) + " planned"
	if n := builtLines(part); n > 0 {
		lines = thousands(n) + " written, " + lines
	}
	size := []sdui.Node{sdui.Text(lines)}
	if why := cmp.Or(overWords(part), part.Part.Why); why != "" {
		size = append(size, sdui.MutedText(why))
	}
	out := []sdui.Node{fact("Lines", size...)}
	names := func(keep func(Card) bool) []sdui.Node {
		var rows []sdui.Node
		for _, p := range a.store.partsOf(ws, parent.ID) {
			if keep(p) {
				rows = append(rows, sdui.Text(cardNo(p)+" "+p.Title))
			}
		}
		return rows
	}
	if on := names(func(p Card) bool { return slices.Contains(part.Part.After, p.ID) }); len(on) > 0 {
		out = append(out, fact("Builds on", on...))
	}
	if by := names(func(p Card) bool { return slices.Contains(p.Part.After, part.ID) }); len(by) > 0 {
		out = append(out, fact("Needed by", by...))
	}
	if len(part.Part.Files) > 0 {
		out = append(out, fact("Files", sdui.Text(strings.Join(part.Part.Files, ", "))))
	}
	return out
}

func (a *app) stopWarning(ws string, b Board, c Card, to string) (sdui.Node, bool) {
	if c.State != stateParts {
		return sdui.Node{}, false
	}
	parts := a.store.partsOf(ws, c.ID)
	var work, rest []string
	started := false
	for _, p := range openParts(parts) {
		if a.partWorks(ws, p) {
			work = append(work, cardNo(p))
			continue
		}
		rest = append(rest, cardNo(p))
		started = started || !p.Part.Started.IsZero()
	}
	title := "No part is at work now."
	if len(work) > 0 {
		title = fmt.Sprintf("This stops %s at work: %s.", countNoun(len(work), "part"), texts.And(work))
	}
	var who []string
	switch len(work) {
	case 0:
	case 1:
		who = append(who, "this one")
	default:
		who = append(who, fmt.Sprintf("these %d", len(work)))
	}
	who = append(who, rest...)
	names := texts.And(who)
	if len(rest) > 0 && !started {
		names += ", which " + map[bool]string{true: "has", false: "have"}[len(rest) == 1] + " not started"
	}
	open, done := len(work)+len(rest), 0
	for _, p := range parts {
		if p.State == stateDone && !p.Part.over() {
			done++
		}
	}
	order := routeOrder(b)
	code, _ := developerStep(b)
	text := "Their branches and uncommitted work are kept"
	if slices.Index(order, to) > slices.Index(order, code.ID) {
		s, _ := stepOf(b, to)
		text += fmt.Sprintf(". %s gets the card without %d of its %d parts: %s.", stepName(b, s.ID), open, wholeParts(parts), names)
	} else {
		if done > 0 {
			text += fmt.Sprintf(", and the finished %s in the card", map[bool]string{true: "part stays", false: strconv.Itoa(done) + " parts stay"}[done == 1])
		}
		text += fmt.Sprintf(". When the plan step ends, one developer builds the other %d in one go: %s.", open, names)
	}
	return sdui.Card("", "stop.circle", sdui.StrongText(title), sdui.Text(text)), true
}

func toggled(id, key, value string) string {
	kind, ref := pageOf(id)
	base, q := pageQuery(ref)
	if q.Get(key) == value {
		q.Del(key)
	} else {
		q.Set(key, value)
	}
	if len(q) == 0 {
		return kind + ":" + base
	}
	return kind + ":" + base + "?" + q.Encode()
}

func (a *app) openPart(ctx context.Context, ws, id string, v partsView, row string, mac bool) (any, error) {
	target := cardPage(row)
	switch kind, ok := v.kinds[row]; {
	case !ok:
		return nil, errCardNotFound
	case row == finishedRow:
		target = toggled(id, finishedPart, "1")
	case kind == plannedPart:
		target = toggled(id, plannedPart, row)
	default:
		return a.show(ctx, ws, target, mac)
	}
	if !mac {
		a.openAnew(ws, target)
		return replacePage(target), nil
	}
	return a.show(ctx, ws, target, mac)
}

func (a *app) partsAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q url.Values, mac bool) (any, error) {
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	v, ok := a.partsNode(ws, id, b, c, q, mac)
	if !ok {
		return nil, errCardNotFound
	}
	if ev.Action == actionPartOpen {
		row, err := stringValue(ev.Value)
		if err != nil {
			return nil, err
		}
		if mac {
			a.moveCursor(ws, cardPage(c.ID), func(string) string { return row })
		}
		page, _ := eventPage(ev)
		return a.openPart(ctx, ws, page, v, row, mac)
	}
	var press struct {
		Part string `json:"part"`
		Act  string `json:"act"`
	}
	if err := json.Unmarshal(ev.Value, &press); err != nil {
		return nil, fmt.Errorf("invalid_params: %w", err)
	}
	if press.Act == partActGoOn {
		return nil, a.goOn(ctx, ev, b, c)
	}
	p, ok := v.rows[press.Part]
	if !ok {
		return nil, errCardNotFound
	}
	switch press.Act {
	case partActOpen:
		return a.show(ctx, ws, cardPage(p.ID), mac)
	case partActRetry:
		return nil, a.tryAgain(ctx, ev, p)
	case partActLeave:
		return nil, a.leaveOut(ctx, ev, p)
	}
	return nil, fmt.Errorf("invalid_params: unknown act %q", press.Act)
}

func (a *app) goOn(ctx context.Context, ev pluginsdk.UIEvent, b Board, c Card) error {
	code, ok := developerStep(b)
	if !ok {
		return errors.New("the board has no code step")
	}
	return discard(a.run(ctx, ev, cmdid.FactoryMove, moveArgs{Card: c.ID, Step: code.ID}))
}

func (a *app) tryAgain(ctx context.Context, ev pluginsdk.UIEvent, p Card) error {
	return discard(a.run(ctx, ev, cmdid.FactoryBroken, brokenArgs{Card: p.ID, Act: actMoreRounds}))
}

func (a *app) leaveOut(ctx context.Context, ev pluginsdk.UIEvent, p Card) error {
	yes := true
	return discard(a.run(ctx, ev, cmdid.FactoryCardSet, cardSetArgs{Card: p.ID, WontDo: &yes}))
}

func (a *app) partsKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q url.Values, combo string, mac bool) (out any, handled bool, err error) {
	if !mac {
		return nil, false, nil
	}
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	v, ok := a.partsNode(ws, id, b, c, q, mac)
	if !ok || !slices.Contains(v.keys(a.form(ws, id).Kind), combo) {
		return nil, false, nil
	}
	switch combo {
	case "return":
		a.moveCursor(ws, cardPage(c.ID), func(string) string { return v.at })
		page, _ := eventPage(ev)
		out, err = a.openPart(ctx, ws, page, v, v.at, mac)
	case "cmd+return":
		err = a.tryAgain(ctx, ev, v.rows[v.at])
	default:
		step := 1
		if combo == "k" || combo == "up" {
			step = -1
		}
		done := map[string]bool{}
		for id, kind := range v.kinds {
			done[id] = kind == wordDone
		}
		a.moveCursor(ws, cardPage(c.ID), func(at string) string {
			i := slices.Index(v.picks, partStop(v.picks, at, done))
			return v.picks[min(max(i+step, 0), len(v.picks)-1)]
		})
	}
	return out, true, err
}

func partsNote(took, work time.Duration) string {
	if took < time.Minute || work <= took {
		return ""
	}
	return fmt.Sprintf("The parts took %s. One after another they would add up to %s.", awayDuration(took), awayDuration(work))
}
