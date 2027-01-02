package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

// Cards were once built in parts inside the card. Nothing builds them now: this file reads what is stored about them.

const (
	actionPartOpen = "partOpen"

	partsSuffix  = "/parts"
	finishedRow  = "done"
	finishedPart = "done"

	partsFoot = "Lines of code without tests, docs and generated files."

	partNotes      = 1000
	retroPartPosts = 3
)

const (
	wordDone = "done"
	wordWait = "wait"
	wordStop = "stop"
	wordLeft = "drop"

	partNotStarted = "Not started"
)

// isPart says that a command names a part as its card.
func (s *store) isPart(cmd pluginsdk.CommandRun) bool {
	var at struct {
		Card any `json:"card"`
	}
	if json.Unmarshal(cmd.Args, &at) != nil {
		return false
	}
	id, _ := at.Card.(string)
	c, ok := s.card(cmd.WorkspaceID, id)
	return ok && c.Part != nil
}

type partRow struct {
	ID     string   `json:"id"`
	Number string   `json:"number"`
	Title  string   `json:"title"`
	State  string   `json:"state"`
	Step   string   `json:"step"`
	Word   string   `json:"word"`
	Lines  int      `json:"lines"`
	Size   int      `json:"size,omitempty"`
	Landed int      `json:"landed,omitempty"`
	Over   string   `json:"over,omitempty"`
	Why    string   `json:"why,omitempty"`
	After  []string `json:"after,omitempty"`
	Commit string   `json:"commit,omitempty"`
}

func (a *app) partRows(ws string, parent Card) []partRow {
	var out []partRow
	for _, p := range a.store.partsOf(ws, parent.ID) {
		row := partRow{
			ID: p.ID, Number: cardNo(p), Title: p.Title, State: p.State, Step: p.Step, Word: a.wordOf(ws, parent, p).Text,
			Lines: p.Part.Lines, Why: cmp.Or(p.Why, p.Part.Why), After: p.Part.After,
		}
		if size := p.Part.Size; size != nil {
			row.Size, row.Over = size.Lines, size.Over
			if size.Landed != nil {
				row.Landed = *size.Landed
			}
		}
		if p.Landing != nil {
			row.Commit = p.Landing.Commit
		}
		out = append(out, row)
	}
	return out
}

type partWord struct{ Kind, Text string }

// wordOf says how a part of this card ended.
func (a *app) wordOf(ws string, parent, part Card) partWord {
	p := part.Part
	switch {
	case p.over() && p.Left.By == "":
		return partWord{wordLeft, "Built with the rest of #" + cardNo(parent)}
	case p.over():
		return partWord{wordLeft, "Left out" + keySeparator + a.whoName(ws, p.Left.By) + ", " + clockOrDate(p.Left.At, a.now())}
	case part.State == stateDone:
		return partWord{wordDone, "Done, in the branch of #" + cardNo(parent)}
	case p.Started.IsZero():
		return partWord{wordWait, partNotStarted}
	}
	return partWord{wordStop, "Stopped"}
}

func (a *app) partsTime(ws string, b Board, c Card) []cardTime {
	if c.Split == nil {
		return nil
	}
	var out []cardTime
	derived := partBoard(b, c)
	for _, p := range a.store.partsOf(ws, c.ID) {
		out = append(out, cardTimes(derived, p, a.store.log(ws, p.ID), nil, a.store.requestsOf(ws, p.ID), a.now()))
	}
	return out
}

func (t cardTime) withParts(parts []cardTime) cardTime {
	if len(parts) == 0 {
		return t
	}
	for i := range t.Visits {
		var out []timePart
		for _, p := range t.Visits[i].Parts {
			if p.Kind != partParts {
				out = append(out, p)
				continue
			}
			t.Took += p.To.Sub(p.From)
			for _, span := range partsSpan(p.From, p.To, parts) {
				span.Step = p.Step
				out = append(out, span)
			}
		}
		t.Visits[i].Parts = joinParts(out)
	}
	return t
}

func (a *app) inParts(ws string, b Board, c Card) (note, step string) {
	code, ok := developerStep(b)
	if c.Split == nil || !ok {
		return "", ""
	}
	n := wholeParts(a.store.partsOf(ws, c.ID))
	if n == 0 {
		return "", ""
	}
	return "in " + countNoun(n, "part"), code.ID
}

func partsSpan(from, to time.Time, parts []cardTime) []timePart {
	order := []string{partWork, partWaited, partLimit, partBlocked, partCard, partQueued}
	cuts := []time.Time{from, to}
	var spans []timePart
	for _, t := range parts {
		for _, v := range t.Visits {
			for _, p := range v.Parts {
				p.From, p.To = later(p.From.Truncate(time.Minute), from), earlier(p.To.Truncate(time.Minute), to)
				if p.To.After(p.From) {
					spans = append(spans, p)
					cuts = append(cuts, p.From, p.To)
				}
			}
		}
	}
	slices.SortFunc(cuts, time.Time.Compare)
	var out []timePart
	for i := 1; i < len(cuts); i++ {
		at, end := cuts[i-1], cuts[i]
		if !end.After(at) {
			continue
		}
		rank := len(order) - 1
		for _, p := range spans {
			if k := slices.Index(order, p.Kind); k >= 0 && k < rank && !p.From.After(at) && !p.To.Before(end) {
				rank = k
			}
		}
		out = append(out, timePart{Kind: order[rank], From: at, To: end})
	}
	return joinParts(out)
}

func partsWork(parts []cardTime) time.Duration {
	var d time.Duration
	for _, t := range parts {
		d += t.sums()[partWork]
	}
	return d
}

func (a *app) spendSessions(ws string, b Board, c Card) []spendSession {
	out := a.store.spending(ws, c.ID).Sessions
	code, ok := developerStep(b)
	if c.Split == nil || !ok {
		return out
	}
	seen := map[string]bool{}
	for _, s := range out {
		seen[s.Session] = true
	}
	for _, p := range a.store.partsOf(ws, c.ID) {
		for _, s := range a.store.spending(ws, p.ID).Sessions {
			if seen[s.Session] {
				continue
			}
			seen[s.Session] = true
			s.Step, s.Group = code.ID, groupCode
			out = append(out, s)
		}
	}
	return out
}

func partsNote(took, work time.Duration) string {
	if took < time.Minute || work <= took {
		return ""
	}
	return fmt.Sprintf("The parts took %s. One after another they would add up to %s.", awayDuration(took), awayDuration(work))
}

func (a *app) retroParts(ws string, c Card) string {
	if c.Split == nil {
		return ""
	}
	var p strings.Builder
	p.WriteString("## Its parts\nThe card was built in parts at the same time; each landed in the card's branch.\n")
	var grew []string
	for _, part := range a.store.partsOf(ws, c.ID) {
		returns := 0
		for _, n := range part.Loops {
			returns += n
		}
		fmt.Fprintf(&p, "- %s · planned %s lines · sent back %s", partLine(part), texts.Thousands(part.Part.Lines), countNoun(returns, "time"))
		if size := part.Part.Size; size != nil && size.Landed != nil {
			fmt.Fprintf(&p, " · landed with %s lines", texts.Thousands(*size.Landed))
			if size.Lines <= maxCardLines && *size.Landed > maxCardLines {
				grew = append(grew, cardNo(part))
			}
		}
		p.WriteByte('\n')
		var posts []Entry
		for _, e := range a.tl.list(ws, part.ID, 0, a.tl.count(ws, part.ID)) {
			if e.Kind == entryPost {
				posts = append(posts, e)
			}
		}
		for _, e := range posts[max(0, len(posts)-retroPartPosts):] {
			fmt.Fprintf(&p, "  - %s\n", clip(entryLine(e), partNotes))
		}
	}
	if len(grew) > 0 {
		fmt.Fprintf(&p, "%s passed the limit of %s lines only while landing. Find out why, and say if the plan or the review could have seen it.\n", texts.And(grew), texts.Thousands(maxCardLines))
	}
	p.WriteString("Look at the cut too: was the longest chain short, did a part wait for no reason, did two parts touch one file, were the estimates right.\n")
	return p.String()
}

func partLine(part Card) string {
	row := cardTitle(part)
	switch {
	case part.State == stateDone && part.Landing != nil && part.Landing.Commit != "":
		row += " · commit " + short(part.Landing.Commit)
	case part.State == stateDone:
		row += " · done"
	case part.Part.Left != nil && part.Part.Left.By != "" && part.Branch != "":
		return row + " · left out by the user, branch " + part.Branch
	case part.Part.Left != nil && part.Part.Left.By != "":
		return row + " · left out by the user"
	case part.Branch == "":
		return row + " · not started"
	default:
		return row + " · not in the branch; work may be in " + part.Branch
	}
	size := part.Part.Size
	if size == nil {
		return row
	}
	row += " · " + texts.Thousands(size.Lines) + " lines"
	if size.Over != "" {
		row += " · over the limit because: " + size.Over
	}
	return row
}

type partSpot struct {
	Card Card
	From string
}

type partsView struct {
	node  sdui.Node
	picks []string
	at    string
	open  bool
}

// partOrder puts each part under the last one that it builds on.
func partOrder(parts []Card) []partSpot {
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
	sorted := slices.SortedFunc(slices.Values(parts), func(x, y Card) int { return cmp.Compare(x.Part.N, y.Part.N) })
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
	for _, w := range words {
		if w.Kind == wordLeft {
			continue
		}
		total++
		n[w.Kind]++
	}
	var out []string
	add := func(kind, word string) {
		if n[kind] > 0 {
			out = append(out, strconv.Itoa(n[kind])+" "+word)
		}
	}
	add(wordStop, "stopped")
	add(wordWait, "not started")
	switch {
	case total == 0:
		out = append(out, "All parts left out")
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
	if n <= maxCardLines {
		return ""
	}
	text := texts.Thousands(n-maxCardLines) + " over the limit of " + texts.Thousands(maxCardLines) + " lines."
	size := p.Part.Size
	switch {
	case size.Over != "":
		return text + " " + size.Over
	case n > size.Lines:
		return text + " Fixes during its merge added " + texts.Thousands(n-size.Lines) + "."
	}
	return text
}

func linesText(n int) string {
	if n == 0 {
		return ""
	}
	return texts.Thousands(n)
}

func openParts(parts []Card) []Card {
	return slices.DeleteFunc(slices.Clone(parts), partClosed)
}

func (a *app) partsNode(ws, id string, b Board, c Card, q url.Values, mac bool) (partsView, bool) {
	if c.Split == nil {
		return partsView{}, false
	}
	parts := a.store.partsOf(ws, c.ID)
	if len(parts) == 0 {
		return partsView{}, false
	}
	code, _ := developerStep(b)
	words := map[string]partWord{}
	all := make([]partWord, 0, len(parts))
	for _, p := range parts {
		words[p.ID] = a.wordOf(ws, c, p)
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
	v := partsView{open: q.Get(finishedPart) != ""}
	props := sdui.PartsProps{
		Title: "Parts", Summary: partsSummary(all),
		Open:   actionPartOpen,
		Folded: c.Split.Done && c.Step != code.ID,
	}
	if props.Folded {
		props.Summary = foldedSummary(done)
	}
	lines := partOrder(openParts(parts))
	for _, l := range lines {
		v.picks = append(v.picks, l.Card.ID)
	}
	finished := partOrder(done)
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
		closedParts[p.ID] = p.State == stateDone && !p.Part.over()
	}
	if a.form(ws, id).Kind == formReview {
		v.picks = nil
	}
	if mac && !props.Folded {
		v.at = a.partAt(ws, c, v.picks, closedParts)
		props.Selected = v.at
	}
	row := func(l partSpot) sdui.PartRow {
		p := l.Card
		return sdui.PartRow{
			ID: p.ID, Kind: sdui.PartRowPart, Number: cardNo(p), Title: p.Title, State: words[p.ID].Text, Tone: words[p.ID].Kind,
			Planned: linesText(p.Part.Lines), Written: linesText(builtLines(p)), From: l.From, Over: builtLines(p) > maxCardLines,
		}
	}
	for _, l := range lines {
		props.Rows = append(props.Rows, row(l))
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
	props.Columns = partColumns(props.Rows)
	if props.Folded {
		v.picks = nil
	}
	v.node = sdui.Parts(id+partsSuffix, props)
	return v, true
}

// partColumns names only the columns that have a number: wide planned, wide written, the one of a narrow screen, and its word for planned.
func partColumns(rows []sdui.PartRow) []string {
	planned, written := false, false
	for _, r := range rows {
		planned, written = planned || r.Planned != "", written || r.Written != ""
	}
	switch {
	case planned && written:
		return []string{"Lines planned", "written", "Lines written", "plan"}
	case written:
		return []string{"", "Lines written"}
	case planned:
		return []string{"Lines planned"}
	}
	return nil
}

func foldedSummary(done []Card) string {
	lines, over := 0, 0
	for _, p := range done {
		lines += builtLines(p)
		if builtLines(p) > maxCardLines {
			over++
		}
	}
	text := fmt.Sprintf("%d done", len(done))
	if lines > 0 {
		text += keySeparator + texts.Thousands(lines) + " lines"
	}
	if over > 0 {
		text += keySeparator + countNoun(over, "part") + " over " + texts.Thousands(maxCardLines)
	}
	return text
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

func (a *app) partAt(ws string, c Card, picks []string, finished map[string]bool) string {
	at := a.cursor(ws, detailsPage(c.ID, ""))
	if blockStop(at) || at == "" && c.State == stateWaitsForApproval {
		return ""
	}
	return partStop(picks, at, finished)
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

func (v partsView) keyed() partsKeyFacts {
	return partsKeyFacts{Picks: len(v.picks) > 0, At: v.at != "", Finished: v.at == finishedRow, Opened: v.open}
}

// partsWords is the state of a part in the words of its card.
func (a *app) partsWords(ws string, c Card) *stateWords {
	parent, ok := a.store.parentOf(ws, c)
	if !ok {
		return nil
	}
	return &stateWords{Plain: a.wordOf(ws, parent, c).Text}
}

func (a *app) partFacts(ws string, parent, part Card) []sdui.Node {
	fact := func(name string, body ...sdui.Node) sdui.Node {
		return sdui.WithGap(sdui.VStack(append([]sdui.Node{sdui.MutedText(name)}, body...)...), 2)
	}
	lines := texts.Thousands(part.Part.Lines) + " planned"
	if n := builtLines(part); n > 0 {
		lines = texts.Thousands(n) + " written, " + lines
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

// openPart opens the page of a part, or opens and folds the finished parts on the page id.
func (a *app) openPart(ctx context.Context, ws, id string, c Card, row string, mac bool) (any, error) {
	if row == finishedRow {
		page := toggled(id, finishedPart, "1")
		a.openAnew(ws, page)
		return replacePage(page), nil
	}
	if p, ok := a.store.card(ws, row); !ok || p.Part == nil || p.Part.Parent != c.ID {
		return nil, errCardNotFound
	}
	return a.show(ctx, ws, cardPage(row), mac)
}

func (a *app) partsAct(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, mac bool) (any, error) {
	row, err := stringValue(ev.Value)
	if err != nil {
		return nil, err
	}
	if mac {
		a.moveCursor(ev.WorkspaceID, cursorPage(id), func(string) string { return row })
	}
	return a.openPart(ctx, ev.WorkspaceID, id, c, row, mac)
}

func (a *app) partsKey(ctx context.Context, ev pluginsdk.UIEvent, id string, c Card, q url.Values, combo string, mac bool) (out any, handled bool, err error) {
	if !mac || combo != gateKey {
		return nil, false, nil
	}
	ws := ev.WorkspaceID
	b, _ := a.store.board(ws, c.Board)
	v, ok := a.partsNode(ws, id, b, c, q, mac)
	if !ok || !slices.Contains(pressedCombos(partsActions(v.keyed())), combo) {
		return nil, false, nil
	}
	a.moveCursor(ws, cursorPage(id), func(string) string { return v.at })
	out, err = a.openPart(ctx, ws, id, c, v.at, mac)
	return out, true, err
}
