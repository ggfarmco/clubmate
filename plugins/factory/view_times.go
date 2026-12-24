package main

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

const (
	timeSuffix      = "/time"
	pathsSuffix     = "/paths"
	removedSteps    = "removed/steps"
	removedLabel    = "Removed steps"
	labelNotSplit   = "Not recorded separately"
	textNothingKept = "Work and waiting weren’t recorded separately."

	dateLayout    = "2 Jan"
	secondsLayout = "15:04:05"

	pathCards      = 4
	pathVisits     = 300
	stepVisits     = 100
	leastShare     = 0.001
	maxDatelessDay = 24 * time.Hour
)

type kindWords struct {
	kind  string
	label string
	split string
}

func (w waiter) waited() string { return "Waited for " + string(w) }

func (w waiter) words() []kindWords {
	return []kindWords{
		{kind: partWork, label: "Work", split: "work"},
		{kind: partWaited, label: w.waited(), split: "waited for " + string(w)},
		{kind: partPull, label: labelTime, split: "pull request open"},
		{kind: partLimit, label: agentsapi.LimitWaited, split: lowerFirst(agentsapi.LimitWaited)},
		{kind: partCard, label: labelCardWait, split: "waited for another card"},
		{kind: partBlocked, label: wordStuck, split: "stuck"},
		{kind: partQueued, label: "In line", split: "in line"},
		{kind: partUnknown, label: labelNotSplit, split: "not recorded separately"},
		{kind: partLanding, label: "Landing", split: "landing"},
	}
}

const partLanding = "landing"

func (a *app) timesOf(ws string, b Board, c Card) cardTime {
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	parts := a.partsTime(ws, b, c)
	tm := cardTimes(b, c, a.store.log(ws, c.ID), entries, a.store.requestsOf(ws, c.ID), a.now()).withParts(parts)
	if c.Split != nil && c.Split.Done {
		tm.Note = partsNote(tm.Took, partsWork(parts))
	}
	return tm
}

func (w waiter) timeBar(id string, tm cardTime) (sdui.Node, bool) {
	if len(tm.Visits) == 0 {
		return sdui.Node{}, false
	}
	first, last := tm.Visits[0], tm.Visits[len(tm.Visits)-1]
	return sdui.Timebar(id+timeSuffix, totalWords(tm), datedSpan(first.From, last.To, last.Open), barSegments(tm), w.barRows(tm)), true
}

func barSegments(tm cardTime) []sdui.TimeSegment {
	var all time.Duration
	for _, v := range tm.Visits {
		all += v.To.Sub(v.From)
	}
	if all <= 0 {
		return nil
	}
	var out []sdui.TimeSegment
	var at time.Duration
	for _, v := range tm.Visits {
		for _, p := range v.Parts {
			from := at
			at += p.To.Sub(p.From)
			out = addSegment(out, segmentOf(p.Kind, share(float64(from)/float64(all)), share(float64(at)/float64(all))))
		}
	}
	return out
}

func segmentOf(kind string, from, to float64) sdui.TimeSegment {
	s := sdui.TimeSegment{From: from, To: to, Shape: shapeOf(kind)}
	if kind == partLimit {
		s.Kind = sdui.KindLimit
	}
	return s
}

func addSegment(out []sdui.TimeSegment, s sdui.TimeSegment) []sdui.TimeSegment {
	small := func(s sdui.TimeSegment) bool { return s.Kind == "" && s.To-s.From < leastShare }
	n := len(out)
	switch {
	case n > 0 && (small(s) || out[n-1].Shape == s.Shape && out[n-1].Kind == s.Kind):
		out[n-1].To = s.To
	case n == 1 && small(out[0]):
		s.From = out[0].From
		out[0] = s
	default:
		out = append(out, s)
	}
	return out
}

func shapeOf(kind string) string {
	switch kind {
	case partWaited:
		return sdui.ShapeWaited
	case partWork:
		return sdui.ShapeWork
	case partUnknown:
		return sdui.ShapeUnknown
	}
	return sdui.ShapePause
}

func (w waiter) barRows(tm cardTime) []sdui.TimeRow {
	sums := tm.sums()
	if len(sums) == 1 && sums[partUnknown] > 0 {
		return []sdui.TimeRow{{Shape: sdui.ShapeUnknown, Label: textNothingKept}}
	}
	var rows []sdui.TimeRow
	add := func(shape, label string, d time.Duration, detail string) {
		if d > 0 {
			rows = append(rows, sdui.TimeRow{Shape: shape, Label: label, Value: awayDuration(d), Detail: detail})
		}
	}
	add(sdui.ShapeWaited, w.waited(), sums[partWaited], "")
	add(sdui.ShapeWork, "Work", sums[partWork], tm.Note)
	if limit := tm.limitWords(true); limit.Label != "" {
		rows = append(rows, sdui.TimeRow{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: agentsapi.LimitWaited, Value: awayDuration(sums[partLimit]), Detail: limit.Value})
	}
	add(sdui.ShapePause, labelTime, sums[partPull], "")
	add(sdui.ShapePause, labelCardWait, sums[partCard], "")
	pauses := timeSums{partBlocked: sums[partBlocked], partQueued: sums[partQueued]}
	add(sdui.ShapePause, "Other pauses", pauses.total(), strings.Join(w.splitWords(pauses), keySeparator))
	since := ""
	if !tm.Recorded.IsZero() {
		since = "Separate records start at " + clockOrDate(tm.Recorded, tm.Visits[len(tm.Visits)-1].To) + "."
	}
	add(sdui.ShapeUnknown, labelNotSplit, sums[partUnknown], since)
	return rows
}

func (tm cardTime) limitWords(split bool) sdui.TimeLine {
	d, waits := tm.sums()[partLimit], partsIn(tm.Visits, partLimit)
	if d == 0 {
		return sdui.TimeLine{}
	}
	when, reset := countNoun(len(waits), "wait"), ""
	last := waits[len(waits)-1]
	open := tm.Visits[len(tm.Visits)-1].Open && last.To.Equal(tm.Visits[len(tm.Visits)-1].To)
	if len(waits) == 1 {
		when = clockSpan(last.From, last.To, tm.dated())
		if open {
			when = "since " + clockOrDate(last.From, last.To)
		}
	}
	switch before, after, known := splitLimits(waits); {
	case !split || !known:
	case open && len(waits) == 1 && last.Limit.Reset.After(last.To):
		reset = "\nresets at " + clockOrDate(last.Limit.Reset, last.To)
	default:
		reset = "\n" + agentsapi.SplitWords(before, after)
		if open {
			reset += " so far"
		}
	}
	return sdui.TimeLine{Label: awayDuration(d) + " " + lowerFirst(agentsapi.LimitWaited), Value: strings.TrimPrefix(texts.And(limitNames(waits))+keySeparator+when, keySeparator) + reset}
}

func splitLimits(waits []timePart) (before, after time.Duration, known bool) {
	for _, p := range waits {
		if p.Limit == nil {
			return 0, 0, false
		}
		b, a, ok := p.Limit.Split(p.From, p.To)
		if !ok {
			return 0, 0, false
		}
		before, after = before+b, after+a
	}
	return before, after, true
}

func limitNames(waits []timePart) []string {
	var out []string
	for _, p := range waits {
		if p.Limit != nil && !slices.Contains(out, p.Limit.Label()) {
			out = append(out, p.Limit.Label())
		}
	}
	return out
}

func waitedWords(v timeVisit, dated bool) string {
	waits, total := partsIn([]timeVisit{v}, partLimit), v.sums()[partLimit]
	if total == 0 {
		return ""
	}
	names := limitNames(waits)
	limit := strings.Join(strings.Fields("the "+texts.And(names)+" limit"), " ")
	if len(names) > 1 {
		limit += "s"
	}
	if len(waits) == 1 {
		return clockSpan(waits[0].From, waits[0].To, dated) + " waited for " + limit
	}
	return countNoun(len(waits), "wait") + " for " + limit + keySeparator + awayDuration(total)
}

func totalWords(tm cardTime) string {
	words := " in all"
	if tm.Visits[len(tm.Visits)-1].Open {
		words = " so far"
	}
	return awayDuration(tm.sums().total()) + words
}

func (w waiter) splitWords(sums timeSums) []string {
	var out []string
	for _, k := range w.words() {
		if d := sums[k.kind]; d > 0 {
			out = append(out, awayDuration(d)+" "+k.split)
		}
	}
	return out
}

func (w waiter) splitOf(sums timeSums) string {
	words := w.splitWords(sums)
	if len(words) < 2 {
		return ""
	}
	return strings.Join(words, keySeparator)
}

func (w waiter) waitOrSplit(sums timeSums) string {
	if only := w.onlyKind(sums); only.kind == partWaited {
		return only.split
	}
	return w.splitOf(sums)
}

func withLandings(visits []timeVisit) timeSums {
	out := timeSums{}
	for _, v := range visits {
		for _, p := range v.Parts {
			kind := p.Kind
			if p.Landing {
				kind = partLanding
			}
			out[kind] += p.total()
		}
	}
	return out
}

func (w waiter) onlyKind(sums timeSums) kindWords {
	present := slices.DeleteFunc(w.words(), func(k kindWords) bool { _, ok := sums[k.kind]; return !ok })
	if long := slices.DeleteFunc(slices.Clone(present), func(k kindWords) bool { return sums[k.kind] == 0 }); len(long) > 0 {
		present = long
	}
	if len(present) != 1 {
		return kindWords{}
	}
	return present[0]
}

func clockOrDate(at, near time.Time) string {
	if sameDay(at, near) {
		return at.In(time.Local).Format(clockLayout)
	}
	return at.In(time.Local).Format(entryLayout)
}

func sameDay(at, near time.Time) bool {
	at, near = at.In(time.Local), near.In(time.Local)
	return at.YearDay() == near.YearDay() && at.Year() == near.Year()
}

func datedSpan(from, to time.Time, open bool) string {
	start := from.In(time.Local).Format(entryLayout)
	if open {
		return start + " – now " + to.In(time.Local).Format(clockLayout)
	}
	return start + " – " + clockOrDate(to, from)
}

func clockSpan(from, to time.Time, dated bool) string {
	from, to = from.In(time.Local), to.In(time.Local)
	switch {
	case dated:
		return from.Format(entryLayout) + " – " + clockOrDate(to, from)
	case minutesBetween(from, to) == 0:
		return from.Format(secondsLayout) + " – " + to.Format(secondsLayout)
	}
	return from.Format(clockLayout) + "–" + to.Format(clockLayout)
}

func (tm cardTime) dated() bool {
	n := len(tm.Visits)
	return n > 0 && tm.Visits[n-1].To.Sub(tm.Visits[0].From) > maxDatelessDay
}

func (w waiter) stepTime(tm cardTime, visits []timeVisit, step *sdui.RouteStep, whole bool) {
	if len(visits) == 0 {
		return
	}
	sums := withLandings(visits)
	step.Time = awayDuration(totalOf(visits))
	if len(visits) > 1 {
		step.Count = countNoun(len(visits), "visit")
		step.Visits = w.visitLines(visits, tm.dated())
	}
	if whole {
		step.Parts = w.partLines(tm, visits, sums)
		return
	}
	step.Split = w.waitOrSplit(sums)
}

func (w waiter) visitLines(visits []timeVisit, dated bool) []sdui.TimeVisit {
	out := make([]sdui.TimeVisit, 0, min(len(visits), stepVisits+1))
	if early := len(visits) - stepVisits; early > 0 {
		out = append(out, sdui.TimeVisit{Span: countNoun(early, "earlier visit"), Value: awayDuration(totalOf(visits[:early])), Split: w.waitOrSplit(withLandings(visits[:early]))})
		visits = visits[early:]
	}
	for _, v := range visits {
		sums := withLandings([]timeVisit{v})
		line := sdui.TimeVisit{Span: clockSpan(v.From, v.To, dated), Value: awayDuration(v.total()), Split: w.splitOf(sums)}
		if only := w.onlyKind(sums); only.kind != "" && only.kind != partUnknown {
			line.Span += keySeparator + only.split
		}
		out = append(out, line)
	}
	return out
}

func (w waiter) partLines(tm cardTime, visits []timeVisit, sums timeSums) []sdui.TimeLine {
	var out []sdui.TimeLine
	add := func(label string, d time.Duration) {
		if d > 0 {
			out = append(out, sdui.TimeLine{Label: label, Value: awayDuration(d)})
		}
	}
	waits := partsIn(visits, partWaited)
	last := visits[len(visits)-1]
	switch now := last.Parts[len(last.Parts)-1]; {
	case last.Open && now.Kind == partWaited:
		out = append(out, sdui.TimeLine{Label: "Since " + clockOrDate(now.From, now.To), Value: awayDuration(now.total())})
		add(w.waited()+" before", sums[partWaited]-now.total())
	case len(waits) == 1:
		add(w.waited()+keySeparator+clockSpan(waits[0].From, waits[0].To, tm.dated()), sums[partWaited])
	default:
		add(w.waited(), sums[partWaited])
	}
	for _, k := range w.words() {
		switch {
		case k.kind == partWaited:
		case k.kind == partUnknown && !tm.Recorded.IsZero():
			add(k.label+keySeparator+"until "+clockOrDate(tm.Recorded, last.To), sums[k.kind])
		default:
			add(k.label, sums[k.kind])
		}
	}
	if len(out) == 1 && len(waits) == 0 {
		return nil
	}
	return out
}

func partsIn(visits []timeVisit, kind string) []timePart {
	var out []timePart
	for _, v := range visits {
		for _, p := range v.Parts {
			if p.Kind == kind {
				out = append(out, p)
			}
		}
	}
	return out
}

func foldUnvisited(steps []sdui.RouteStep) {
	for i := 0; i < len(steps); {
		end := i
		for end < len(steps) && steps[end].State == sdui.StepUnvisited {
			end++
		}
		for j := i; end-i > 1 && j < end; j++ {
			steps[j].Fold = countNoun(end-i, "step") + " not visited"
		}
		i = max(end, i+1)
	}
}

func (a *app) cardPaths(ws, page string, b Board, f journalFilter, rows []journalRow) (sdui.Node, bool) {
	h := a.historyOf(ws, b, f)
	if !h.any {
		return sdui.Node{}, false
	}
	all := h.cards()
	picked := drawnCards(all, rows)
	var visits []timeVisit
	open, removed := false, false
	for _, d := range picked {
		visits = append(visits, d.tm.Visits...)
		open = open || d.tm.Visits[len(d.tm.Visits)-1].Open
	}
	for _, d := range all {
		_, spent := d.spend.removed(b)
		removed = removed || spent || len(d.tm.removed(b)) > 0
	}
	window := pathWindow
	if f.Card != "" {
		window = 0
	}
	steps, row := pathRows(b, removed)
	props := sdui.CardPathsProps{Title: "History", Count: countNoun(len(all), "card"), Steps: steps, Open: actionOpen}
	if len(picked) > 0 {
		axis := newPathAxis(visits, window)
		props.Ticks, props.Cuts = pathTicks(axis), pathCutsOf(axis, picked, steps, row)
		props.Caption = &sdui.TimeLine{Label: daySpan(axis.From, axis.To) + keySeparator + countNoun(len(picked), "card")}
		if len(picked) == 1 {
			props.Caption.Label = daySpan(axis.From, axis.To) + keySeparator + picked[0].tag
		}
		if open {
			props.Caption.Value = "as of " + axis.To.In(time.Local).Format(clockLayout)
		}
		lane, lanes := pathLanes(picked, row)
		for i, d := range picked {
			card := a.pathCard(ws, b, d, axis, steps, row)
			card.Lane, card.Lanes = lane[i], lanes[i]
			props.Cards = append(props.Cards, card)
		}
		props.Legend = a.pathLegend(props.Cards)
	}
	if !a.watches() {
		a.spendProps(ws, b, f, h, picked, row, &props)
	}
	return sdui.CardPaths(page+pathsSuffix, props), true
}

func (a *app) pathLegend(cards []sdui.PathCard) []sdui.PathKey {
	type look struct{ shape, kind string }
	shown := map[look]bool{}
	for _, card := range cards {
		for _, v := range card.Visits {
			back := look{shape: sdui.ShapeBack}
			shown[back] = shown[back] || v.Back
			for _, p := range v.Parts {
				shown[look{shape: p.Shape, kind: p.Kind}] = true
			}
		}
	}
	return slices.DeleteFunc([]sdui.PathKey{
		{Shape: sdui.ShapeWaited, Label: a.waiter().waited()},
		{Shape: sdui.ShapeWork, Label: "Work"},
		{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: agentsapi.LimitWaited},
		{Shape: sdui.ShapePause, Label: "Other pauses"},
		{Shape: sdui.ShapeUnknown, Label: "No breakdown"},
		{Shape: sdui.ShapeBack, Label: "Sent back"},
	}, func(k sdui.PathKey) bool { return !shown[look{shape: k.Shape, kind: k.Kind}] })
}

func pathRows(b Board, removed bool) ([]sdui.PathStep, func(string) int) {
	order := routeOrder(b)
	steps := make([]sdui.PathStep, 0, len(order)+1)
	for _, id := range order {
		s, _ := stepOf(b, id)
		label, _ := stepAndRole(b, s)
		steps = append(steps, sdui.PathStep{ID: id, Label: label})
	}
	if removed {
		steps = append(steps, sdui.PathStep{ID: removedSteps, Label: removedLabel})
	}
	return steps, func(step string) int {
		if i := slices.Index(order, step); i >= 0 {
			return i
		}
		return len(order)
	}
}

func pathLanes(picked []pathDraft, row func(string) int) (lane, lanes []int) {
	n := len(picked)
	meet := func(x, y pathDraft) bool {
		return slices.ContainsFunc(x.tm.Visits, func(v timeVisit) bool {
			return slices.ContainsFunc(y.tm.Visits, func(w timeVisit) bool {
				return row(v.Step) == row(w.Step) && v.From.Before(w.To) && w.From.Before(v.To)
			})
		})
	}
	lane, lanes = make([]int, n), make([]int, n)
	group := make([]int, n)
	for i := range n {
		group[i] = i
		taken := map[int]bool{}
		for j := range i {
			if !meet(picked[i], picked[j]) {
				continue
			}
			taken[lane[j]] = true
			old := group[j]
			for k := range i {
				if group[k] == old {
					group[k] = i
				}
			}
		}
		for taken[lane[i]] {
			lane[i]++
		}
	}
	for i := range n {
		for j := range n {
			if group[i] == group[j] {
				lanes[i] = max(lanes[i], lane[j]+1)
			}
		}
	}
	return lane, lanes
}

func pathTicks(x pathAxis) []sdui.PathTick {
	var out []sdui.PathTick
	add := func(at time.Time, main bool) {
		tick := sdui.PathTick{At: x.at(at), Label: at.In(time.Local).Format(clockLayout), Main: main}
		if !slices.ContainsFunc(out, func(t sdui.PathTick) bool { return t.At == tick.At }) {
			out = append(out, tick)
		}
	}
	add(x.From, true)
	add(x.To, true)
	for _, c := range x.Cuts {
		add(c.From, true)
		add(c.To, true)
	}
	for _, at := range x.hours() {
		add(at, false)
	}
	slices.SortFunc(out, func(a, b sdui.PathTick) int { return cmp.Compare(a.At, b.At) })
	return out
}

func pathCutsOf(x pathAxis, picked []pathDraft, steps []sdui.PathStep, row func(string) int) []sdui.PathCut {
	out := make([]sdui.PathCut, 0, len(x.Cuts))
	for _, c := range x.Cuts {
		at := map[int][]string{}
		for _, d := range picked {
			for _, v := range d.tm.Visits {
				if !v.From.After(c.From) && !v.To.Before(c.To) {
					at[row(v.Step)] = append(at[row(v.Step)], d.tag)
				}
			}
		}
		var notes []string
		for i, s := range steps {
			if tags := at[i]; len(tags) > 0 {
				notes = append(notes, texts.And(tags)+" at "+s.Label)
			}
		}
		out = append(out, sdui.PathCut{
			From: x.at(c.From), To: x.at(c.To), Value: awayDuration(minutesBetween(c.From, c.To)),
			Span: clockSpan(c.From, c.To, c.To.Sub(c.From) > maxDatelessDay), Note: strings.Join(notes, keySeparator),
		})
	}
	return out
}

func (a *app) pathCard(ws string, b Board, d pathDraft, x pathAxis, steps []sdui.PathStep, row func(string) int) sdui.PathCard {
	target, w := a.cardTarget(ws, d.card.ID), a.waiter()
	last := d.tm.Visits[len(d.tm.Visits)-1]
	var details []string
	if last.Open {
		details = append(details, "in "+steps[row(last.Step)].Label)
	}
	if waited := d.tm.sums()[partWaited]; waited > 0 {
		details = append(details, awayDuration(waited)+" waited for "+string(w))
	}
	out := sdui.PathCard{ID: target, Tag: d.tag, Title: d.card.Title, Total: totalWords(d.tm), Activity: pageActivity(target), Longest: longestWords(d.tm, steps, row), Limit: d.tm.limitWords(false), Note: d.note(b), Side: a.cardSide(d, row, len(steps))}
	seen, count, backs := map[int]int{}, map[int]int{}, map[int]int{}
	total := map[int]time.Duration{}
	for _, v := range d.tm.Visits {
		count[row(v.Step)]++
		total[row(v.Step)] += v.total()
		if v.Back {
			backs[row(v.Step)]++
		}
	}
	costs := map[string]spendStep{}
	for _, s := range d.spend.Steps {
		costs[s.ID] = s
	}
	nth := map[string]int{}
	from := max(0, len(d.tm.Visits)-pathVisits)
	for i, v := range d.tm.Visits {
		at := row(v.Step)
		seen[at]++
		nth[v.Step]++
		if i < from || v.To.Before(x.From) {
			continue
		}
		visit := sdui.PathVisit{Row: at, From: x.at(v.From), To: x.at(v.To), Back: v.Back, Open: v.Open, Span: clockSpan(v.From, v.To, d.tm.dated()), Value: awayDuration(v.total())}
		visit.Title, visit.Waited = d.tag+" "+steps[at].Label, waitedWords(v, d.tm.dated())
		if count[at] > 1 {
			visit.Title += keySeparator + "visit " + strconv.Itoa(seen[at]) + " of " + strconv.Itoa(count[at])
		}
		sums := withLandings([]timeVisit{v})
		visit.Split = cmp.Or(w.splitOf(sums), w.onlyKind(sums).split)
		if w.onlyKind(v.sums()).kind == partUnknown {
			visit.Split = "no breakdown"
		}
		if spent := costs[v.Step].Visits; nth[v.Step] <= len(spent) && spent[nth[v.Step]-1].USD > 0 {
			visit.Spend, visit.Share = spent[nth[v.Step]-1].money(), d.spend.shareOf(spent[nth[v.Step]-1])
		}
		for _, p := range v.Parts {
			if p.To.Before(x.From) {
				continue
			}
			visit.Parts = addSegment(visit.Parts, segmentOf(p.Kind, x.at(p.From), x.at(p.To)))
		}
		out.Visits = append(out.Visits, visit)
	}
	switch {
	case len(out.Visits) == 0:
		details = append(details, "before this picture")
	case from > 0:
		details = append(details, "last "+strconv.Itoa(pathVisits)+" visits drawn")
	}
	out.Detail = strings.Join(details, keySeparator)
	for i := range steps {
		if count[i] == 0 {
			continue
		}
		sum := sdui.PathSum{Row: i, Value: awayDuration(total[i]), Detail: countNoun(count[i], "visit")}
		if n := backs[i]; n > 0 {
			sum.Detail += keySeparator + "sent back " + countNoun(n, "time")
		}
		if spent, ok := costs[steps[i].ID]; ok && spent.USD > 0 {
			sum.Spend, sum.Share = spent.money(), d.spend.shareOf(spent.amount)
			sum.Detail += keySeparator + "API rates in $"
			sum.Tail = d.spend.mergeParts(d.spend.tail(spent, d.tm.of(steps[i].ID)), spent)
		}
		out.Sums = append(out.Sums, sum)
	}
	if s, ok := stepOf(b, d.card.Step); ok && d.card.State == stateDone && len(out.Visits) > 0 && columnKind(b, s.Column) == columnDone {
		out.End = &sdui.PathEnd{Row: row(s.ID), At: x.at(last.To)}
	}
	return out
}

func longestWords(tm cardTime, steps []sdui.PathStep, row func(string) int) string {
	v := slices.MaxFunc(tm.Visits, func(x, y timeVisit) int { return cmp.Compare(x.total(), y.total()) })
	words := []string{steps[row(v.Step)].Label}
	if waits := partsIn([]timeVisit{v}, partWaited); len(waits) == 1 {
		words = append(words, clockSpan(waits[0].From, waits[0].To, tm.dated()))
		if landing := withLandings([]timeVisit{v})[partLanding]; landing > 0 {
			words = append(words, awayDuration(landing)+" landing")
		}
		return strings.Join(words, keySeparator)
	}
	return strings.Join(append(words, clockSpan(v.From, v.To, tm.dated()), awayDuration(v.total())), keySeparator)
}

func daySpan(from, to time.Time) string {
	from, to = from.In(time.Local), to.In(time.Local)
	switch {
	case from.Format(dateLayout) == to.Format(dateLayout):
		return to.Format(dateLayout)
	case from.Month() == to.Month():
		return strconv.Itoa(from.Day()) + "–" + to.Format(dateLayout)
	}
	return from.Format(dateLayout) + " – " + to.Format(dateLayout)
}
