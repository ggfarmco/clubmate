package main

import (
	"cmp"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"clubmate/plugins/internal/plural"
)

const (
	firstCompare = 10
	weekDays     = 7
	mostWeeks    = 13
	rareDays     = 14
	rangeWeeks   = 6

	freezes  = "hang"
	inputs   = "input"
	loaded   = "session.switch.kept"
	withData = "session.switch.content"
)

type macRow struct {
	Label string
	Macs  int
	Ratio float64
}

type macReport struct {
	Now, Before [2]string
	Rows        []macRow
}

type report struct {
	days       []useDay
	states     map[string]actionState
	starts     []startRow
	macs       *macReport
	macsUnread bool
	level      int
	out        []string
}

type found struct {
	named
	finding
	back bool
}

func newReport(days []useDay, states map[string]actionState, macs *macReport) *report {
	return &report{days: days, states: states, starts: startRows(days), macs: macs, level: mainLevel(days)}
}

func mainLevel(days []useDay) int {
	s := newSeries(inputs, days)
	if level := s.level(len(days), baseBefore, median); level >= 0 {
		return level
	}
	best, most := 0, 0.0
	for level := range loadWords {
		if h := merge(days, inputs, level, ""); h.N() > most {
			best, most = level, h.N()
		}
	}
	return best
}

func (r *report) page() string {
	r.out = []string{"# Speed"}
	r.top()
	r.appStart()
	for _, f := range r.found() {
		r.own(f)
	}
	r.actions()
	r.screens()
	r.weeks()
	r.waits()
	r.otherMacs()
	r.slowest()
	r.heading("When Clubmate names a change")
	r.add("A change must reach 20% and 10 ms and be at least five times the usual variation on this Mac. App starts use two groups of 30 instead.")
	r.add("The last three days of use can include time before a fix. After 30 days, a change leaves the summary and stays in History. Only measured improvements count as a recovery.")
	return strings.Join(r.out, "\n\n") + "\n"
}

func (r *report) add(paragraphs ...string) {
	r.out = append(r.out, paragraphs...)
}

func (r *report) heading(text string) {
	r.add("## " + text)
}

func (r *report) found() []found {
	var slow, fast, back []found
	for _, name := range followed() {
		s := r.states[name.Action]
		switch {
		case s.Open != nil && s.Open.Slow:
			slow = append(slow, found{named: name, finding: *s.Open})
		case s.Open != nil:
			fast = append(fast, found{named: name, finding: *s.Open})
		case s.Past != nil:
			back = append(back, found{named: name, finding: *s.Past, back: true})
		}
	}
	return slices.Concat(slow, fast, back)
}

func (r *report) now() []useDay {
	return r.days[max(0, len(r.days)-nowDays):]
}

func (r *report) before() []useDay {
	n := len(r.days)
	return r.days[n-firstCompare : n-nowDays]
}

func (r *report) compares() bool {
	return len(r.days) >= firstCompare
}

func (r *report) against() string {
	return span(spanOf(r.now())) + " against " + span(spanOf(r.before()))
}

func (r *report) top() {
	n := len(r.days)
	sofar := bold(plural.Count(n, "1 day", "%d days") + " of use so far.")
	here := r.compares()
	switch {
	case !here:
		r.add(sofar + " The first comparison needs 10 days. A trend needs at least 31 days.")
		return
	case n < firstReport:
		r.add(sofar+" You can compare the times below. A trend needs at least 31 days of use.", r.against()+", on this Mac "+loadWords[r.level]+".")
		return
	}
	all := r.found()
	for _, f := range all {
		r.add(r.sentence(f))
	}
	starts := 0
	for _, s := range r.starts {
		if v := s.verdict(); v != "" {
			starts++
			r.add(fmt.Sprintf("**The app %s %s %s.** %s → %s across the last 30 %s.", s.Part, map[string]string{windowPart: "opened", loadedPart: "appeared"}[s.Part], v, roughly(s.Before), roughly(s.Now), startWords[s.Kind]))
		}
	}
	switch {
	case len(all) == 0 && starts == 0:
		r.add(bold("No clear change in speed."), r.against()+", on this Mac "+loadWords[r.level]+".")
	case len(all) == 0:
		r.add("Medians on this Mac.")
	case starts == 0 && !slices.ContainsFunc(all, func(f found) bool { return f.Quantile == median }):
		r.add("Measured on this Mac " + loadWords[r.level] + ".")
	default:
		r.add("Medians on this Mac " + loadWords[r.level] + "." + r.coverage(all))
	}
}

func (r *report) coverage(all []found) string {
	subject, least, most := "Session times", mostNowDays, 0
	for _, f := range all {
		if f.Quantile != median {
			continue
		}
		if !strings.HasPrefix(f.Action, "session.") {
			subject = "Times"
		}
		k := len(r.between(f.Window))
		least, most = min(least, k), max(most, k)
	}
	switch {
	case most == 0 || most >= len(numberWords):
		return ""
	case least == most:
		return " " + subject + " cover " + numberWords[most] + " days of use."
	}
	return " " + subject + " cover " + numberWords[least] + " to " + numberWords[most] + " days of use."
}

func (r *report) sentence(f found) string {
	var text string
	switch {
	case f.Quantile == tail && f.back:
		text = fmt.Sprintf("**The slowest %s returned to normal.** On %s, 1 in 20 took over %s, close to the %s of %s.", f.Slowest, span(f.Window), ms(f.Now), ms(f.Before), span(f.Since))
	case f.Quantile == tail:
		verb, from := "took longer", "up"
		if !f.Slow {
			verb, from = "took less time", "down"
		}
		text = fmt.Sprintf("**The slowest %s %s.** On %s, 1 in 20 took over %s, %s from %s on %s. The median stayed at %s.", f.Slowest, verb, span(f.Window), ms(f.Now), from, ms(f.Before), span(f.Since), r.medians(f))
	case f.back:
		text = bold(f.Subject + " returned to normal.")
		if slow, ok := r.whileSlow(f); ok {
			text += " " + ms(slow.median) + " → " + ms(f.Now) + " (" + span(f.Window) + ")."
		} else {
			text += " " + ms(f.Now) + " (" + span(f.Window) + ")."
		}
		if v, _, ok := r.recovery(f); ok {
			text += fmt.Sprintf(" First seen back at %s in %s on %s.", ms(v.median), v.version, date(v.days[0]))
		}
	default:
		word := "faster"
		if f.Slow {
			word = "slower"
		}
		text = fmt.Sprintf("**%s was %s.** %s → %s (%s).", f.Subject, word, ms(f.Before), ms(f.Now), span(f.Window))
		if v, _, ok := r.step(f); ok {
			text += " First seen in " + v.version + " on " + date(v.days[0]) + "."
		} else {
			text += " First seen on " + date(f.From) + "."
		}
	}
	if f.Level != r.level {
		text += " Measured " + loadWords[f.Level] + "."
	}
	return text
}

func (r *report) medians(f found) string {
	least, most := math.Inf(1), 0.0
	for i, k := len(r.days), 0; i >= weekDays && k < rangeWeeks; i, k = i-weekDays, k+1 {
		h := merge(r.days[i-weekDays:i], f.Action, f.Level, "")
		if h.N() >= enough[median] {
			v := math.Round(h.Quantile(quantiles[median]))
			least, most = min(least, v), max(most, v)
		}
	}
	switch {
	case most == 0:
		return "—"
	case least == most || most >= 1000:
		return ms(most)
	}
	return tight(fmt.Sprintf("%.0f–%.0f ms", least, most))
}

type versionRow struct {
	version string
	days    [2]string
	median  float64
	uses    float64
}

func (r *report) index(day string) int {
	return slices.IndexFunc(r.days, func(d useDay) bool { return d.Day == day })
}

func (r *report) between(w [2]string) []useDay {
	from, to := r.index(w[0]), r.index(w[1])
	if from < 0 || to < from {
		return nil
	}
	return r.days[from : to+1]
}

func (r *report) versions(days []useDay, f found) []versionRow {
	var rows []versionRow
	for _, d := range days {
		var names []string
		for _, row := range d.rows[f.Action] {
			if row.Level == f.Level && !slices.Contains(names, row.Version) {
				names = append(names, row.Version)
			}
		}
		slices.SortFunc(names, compareVersions)
		for _, name := range names {
			if i := slices.IndexFunc(rows, func(v versionRow) bool { return v.version == name }); i >= 0 {
				rows[i].days[1] = d.Day
				continue
			}
			rows = append(rows, versionRow{version: name, days: [2]string{d.Day, d.Day}})
		}
	}
	return slices.DeleteFunc(slices.Collect(func(yield func(versionRow) bool) {
		for _, v := range rows {
			h := merge(days, f.Action, f.Level, v.version)
			v.uses, v.median = h.N(), h.Quantile(quantiles[median])
			if !yield(v) {
				return
			}
		}
	}), func(v versionRow) bool { return v.uses < enough[median] })
}

func (r *report) step(f found) (at, before versionRow, ok bool) {
	end := r.index(f.Found)
	if end < 0 {
		return versionRow{}, versionRow{}, false
	}
	start := max(0, end+1-firstCompare)
	if since := r.index(f.Since[0]); f.Base == baseBefore && since >= 0 {
		start = min(start, since)
	}
	rows := r.versions(r.days[start:end+1], f)
	best := leastRatio
	for i := 1; i < len(rows); i++ {
		ratio := rows[i].median / rows[i-1].median
		if !f.Slow {
			ratio = 1 / ratio
		}
		if ratio >= best {
			best, at, before, ok = ratio, rows[i], rows[i-1], true
		}
	}
	return at, before, ok
}

func (r *report) recovery(f found) (at versionRow, last string, ok bool) {
	start := r.index(f.Found)
	if start < 0 {
		return versionRow{}, "", false
	}
	for _, v := range r.versions(r.days[start:], f) {
		if v.median < f.Before*leastRatio {
			return v, last, last != ""
		}
		last = v.version
	}
	return versionRow{}, "", false
}

func (r *report) whileSlow(f found) (versionRow, bool) {
	from := f.From
	if v, _, ok := r.step(f); ok {
		from = v.days[0]
	}
	until := f.Back
	if v, _, ok := r.recovery(f); ok {
		until = v.days[0]
	}
	first, end := r.index(from), r.index(until)
	if first < 0 || end <= first {
		return versionRow{}, false
	}
	days := r.days[first:end]
	h := merge(days, f.Action, f.Level, "")
	return versionRow{days: spanOf(days), median: h.Quantile(quantiles[median]), uses: h.N()}, h.N() > 0
}

func (r *report) own(f found) {
	r.heading(f.Heading)
	if f.Quantile == tail {
		r.ownTail(f)
		return
	}
	at, before, stepped := r.step(f)
	back, last, recovered := r.recovery(f)
	recovered = recovered && f.back
	switch {
	case recovered && stepped && last != at.version:
		r.add(fmt.Sprintf("%s took longer in versions %s through %s. The cause is unknown.", cmp.Or(f.Acts, "It"), at.version, last))
	case recovered && stepped:
		r.add(fmt.Sprintf("%s took longer in version %s. The cause is unknown.", cmp.Or(f.Acts, "It"), last))
	case stepped && f.Slow:
		r.add("The first jump appears in " + at.version + ". The cause is unknown.")
	case stepped:
		r.add("The first drop appears in " + at.version + ". The cause is unknown.")
	default:
		r.add("No single version is clear enough to name. The cause is unknown.")
	}
	rows := [][]string{r.period("Now", f, f.Window, f.Now)}
	if f.back {
		if recovered {
			rows = append(rows, back.cells(true))
		}
		if slow, ok := r.whileSlow(f); ok {
			slow.version = "While slow"
			rows = append(rows, slow.cells(false))
		}
	} else if stepped {
		rows = append(rows, at.cells(true), before.cells(false))
	}
	if r.between(f.Since) != nil {
		rows = append(rows, r.period("Before", f, f.Since, f.Before))
	}
	r.add(table([]string{"Version", "Dates", "Median", "Uses"}, rows))
}

func (r *report) period(name string, f found, w [2]string, value float64) []string {
	h := merge(r.between(w), f.Action, f.Level, "")
	return versionRow{version: name, days: w, median: value, uses: h.N()}.cells(false)
}

func (v versionRow) cells(strong bool) []string {
	cells := []string{v.version, tight(span(v.days)), ms(v.median)}
	if strong {
		for i := range cells {
			cells[i] = bold(cells[i])
		}
	}
	return append(cells, count(v.uses))
}

func (r *report) ownTail(f found) {
	r.add("One in 20 " + cmp.Or(map[string]string{inputs: "clicks or keystrokes"}[f.Action], f.Slowest) + " took longer than the time in the third column.")
	blocks := [][]useDay{r.between(f.Window)}
	end := r.index(f.Since[1]) + 1
	for i := r.index(f.Window[0]); i > end; {
		from := max(end, i-weekDays)
		blocks = append(blocks, r.days[from:i])
		i = from
	}
	if since := r.between(f.Since); since != nil {
		blocks = append(blocks, since)
	}
	var rows [][]string
	for _, days := range blocks {
		h := merge(days, f.Action, f.Level, "")
		if h.N() < enough[tail] {
			continue
		}
		rows = append(rows, []string{tight(span(spanOf(days))), ms(h.Quantile(quantiles[median])), ms(h.Quantile(quantiles[tail])), count(h.N())})
	}
	r.add(table([]string{"Dates", "Median", "Slowest 5%", "Uses"}, rows))
}

var startWords = map[string]string{quickStart: "quick starts", firstStart: "starts after an update", fullStart: "full starts"}

func (r *report) appStart() {
	r.heading("App start")
	if len(r.starts) == 0 {
		r.add("No app start is recorded yet.")
		return
	}
	names := map[string]string{quickStart: "Quick", firstStart: "After update", fullStart: "Full"}
	var compared, few [][]string
	for _, s := range r.starts {
		label := names[s.Kind] + " · " + s.Part
		if !s.compared() {
			few = append(few, []string{label, roughly(s.Now), strconv.Itoa(s.Total) + " / " + strconv.Itoa(2*startGroup)})
			continue
		}
		now := roughly(s.Now)
		if s.verdict() != "" {
			now = bold(now)
		}
		compared = append(compared, []string{label, roughly(s.Before), now})
	}
	legend := "After update means the first launch of a version. A full start also launches the background service. Terminal and Neovim launches only record the window time."
	if len(compared) > 0 {
		r.add("The last 30 starts compared with the previous 30. On a quick start, Clubmate’s background service was already running.", table([]string{"Start", "Before", "Now"}, compared))
	} else {
		r.add("Clubmate compares the last 30 starts with the 30 before them, so each row needs 60.")
		legend = "Quick: Clubmate’s background service was already running. " + legend
	}
	if len(few) > 0 {
		if len(compared) > 0 {
			r.add("Each row below needs 60 starts for a comparison.")
		}
		r.add(table([]string{"Start", "Median", "Starts"}, few))
	}
	r.add(legend)
}

type measured struct {
	label               string
	days                int
	now, before         float64
	nowTail, beforeTail float64
	uses                float64
}

func (r *report) measure(name named) measured {
	n := len(r.days)
	m := measured{label: name.Label}
	for _, w := range [][2]int{{nowDays, beforeDays}, {rareDays, rareDays}} {
		if n < w[0]+w[1] {
			continue
		}
		now := merge(r.days[n-w[0]:], name.Action, r.level, "")
		before := merge(r.days[n-w[0]-w[1]:n-w[0]], name.Action, r.level, "")
		if now.N() < enough[median] || before.N() < enough[median] {
			continue
		}
		m.days, m.uses = w[0], now.N()
		m.now, m.before = now.Quantile(quantiles[median]), before.Quantile(quantiles[median])
		if now.N() >= enough[tail] && before.N() >= enough[tail] {
			m.nowTail, m.beforeTail = now.Quantile(quantiles[tail]), before.Quantile(quantiles[tail])
		}
		return m
	}
	all := merge(r.days, name.Action, anyLevel, "")
	if m.uses = all.N(); m.uses >= enough[median] {
		m.now = all.Quantile(quantiles[median])
	}
	return m
}

func (r *report) measureAll(names []named) []measured {
	hidden := map[string]bool{}
	for _, f := range r.found() {
		hidden[f.Action] = f.Quantile == median
	}
	var out []measured
	for _, name := range names {
		if hidden[name.Action] {
			continue
		}
		if m := r.measure(name); m.now > 0 {
			out = append(out, m)
		}
	}
	return out
}

func (r *report) tables(head, rare string, rows []measured) {
	n := len(r.days)
	total := map[bool]string{true: "Too few recent samples to compare. Totals for " + strconv.Itoa(n) + " days:", false: "All " + strconv.Itoa(n) + " days:"}[r.compares()]
	switch n {
	case 1:
		total = "One day:"
	case 2:
		total = "Both days:"
	}
	captions := map[int]string{0: total}
	if r.compares() {
		captions[nowDays] = r.against() + ":"
	}
	if n >= 2*rareDays {
		captions[rareDays] = rare + ", " + span(spanOf(r.days[n-rareDays:])) + " against " + span(spanOf(r.days[n-2*rareDays:n-rareDays])) + ":"
	}
	for _, days := range []int{nowDays, rareDays, 0} {
		var cells [][]string
		for _, m := range rows {
			switch {
			case m.days != days:
			case days == 0:
				cells = append(cells, []string{rowLabel(m.label), ms(m.now), count(m.uses)})
			default:
				cells = append(cells, []string{rowLabel(m.label), ms(m.before), ms(m.now), count(m.uses)})
			}
		}
		if len(cells) == 0 {
			continue
		}
		columns := []string{head, "Before", "Now", "Uses"}
		if days == 0 {
			columns = []string{head, "Median", "Uses"}
		}
		r.add(captions[days], table(columns, cells))
	}
}

func (r *report) actions() {
	r.heading("Sessions and input")
	rows := r.measureAll(actionNames)
	legend := "Loaded means the data was ready. Frame measures time until the screen appears. Content measures time until the data arrives."
	if r.compares() {
		legend += " Uses shows the count for the later period."
	}
	if slices.ContainsFunc(rows, func(m measured) bool { return strings.HasPrefix(m.label, "Session jump") }) {
		legend += " Session jump: a session opened with a shortcut; its time includes the answer of Clubmate’s background service."
	}
	r.add(legend)
	r.tables("Action", "Less frequent actions", rows)
}

func (r *report) screens() {
	rows := r.measureAll(screenNames)
	if len(rows) == 0 {
		return
	}
	r.heading("Screens")
	r.tables("Screen", "Less frequent screens", rows)
}

func (r *report) weeks() {
	if len(r.days) < 2*weekDays {
		return
	}
	of := func(days []useDay, action string, level int, least float64) float64 {
		h := merge(days, action, level, "")
		if h.N() < least {
			return 0
		}
		return h.Quantile(quantiles[median])
	}
	var rows [][]string
	few := false
	for i := len(r.days); i >= weekDays && len(rows) < mostWeeks; i -= weekDays {
		week := r.days[i-weekDays : i]
		first, second := of(week, loaded, r.level, enough[median]), of(week, withData, r.level, enough[median])
		few = few || first == 0 || second == 0
		rows = append(rows, []string{date(week[weekDays-1].Day), roughly(of(week, startAction(loadedPart, firstStart), anyLevel, 1)), ms(first), ms(second)})
	}
	r.heading("Week by week")
	dash := "A dash means no such start."
	if few {
		dash = "A dash means no such start, or fewer than 50 switches."
	}
	r.add("Medians of whole weeks. App start: from launch to content, first start after an update. Loaded and Content: session switches. "+dash, table([]string{"Week to", "App start", "Loaded", "Content"}, rows))
}

func (r *report) waits() {
	r.heading("Freezes and waits")
	rate := func(days []useDay) string {
		hangs, all := merge(days, freezes, anyLevel, ""), merge(days, inputs, anyLevel, "")
		return fmt.Sprintf("%.1f", hangs.N()*1000/all.N())
	}
	left, late := 0, 0
	for _, d := range r.now() {
		for action := range d.rows {
			switch {
			case strings.HasSuffix(action, ".left"):
				left += d.count(action)
			case strings.HasSuffix(action, ".timeout"):
				late += d.count(action)
			}
		}
	}
	screens := cmp.Or(map[bool]string{true: "no screens"}[left == 0], plural.N(left, "screen"))
	now := rate(r.now())
	if r.compares() && now == rate(r.before()) {
		timeouts := cmp.Or(map[bool]string{true: "No screen"}[late == 0], plural.N(late, "screen"))
		r.add("Freezes of 250" + space + "ms or more stayed at " + now + " per 1,000 clicks and keystrokes over both periods. You left " + screens + " before they loaded. " + timeouts + " timed out at 60" + space + "s.")
		return
	}
	period := "last " + strconv.Itoa(len(r.now())) + " days"
	if len(r.now()) == 1 {
		period = "first day"
	}
	text := "In the " + period + " the app froze for 250 ms or longer " + now + " times per 1,000 clicks and keys"
	if r.compares() {
		text += ", in the 7 days before " + rate(r.before()) + " times"
	}
	text += ". You left " + screens + " before the content arrived. "
	if late == 0 {
		text += "No content took longer than 60 s."
	} else {
		text += plural.N(late, "screen") + " took longer than 60 s."
	}
	r.add(text)
}

func (r *report) otherMacs() {
	r.heading("Other Macs")
	if r.macsUnread {
		r.add("The data of other Macs could not be read.")
		return
	}
	if r.macs == nil || len(r.macs.Rows) == 0 {
		r.add("Fewer than 5 Macs send enough data to compare.")
		return
	}
	var rows [][]string
	for _, m := range r.macs.Rows {
		percent := int(math.Round((m.Ratio - 1) * 100))
		change := "no change"
		switch {
		case percent > 0:
			change = strconv.Itoa(percent) + "% longer"
		case percent < 0:
			change = strconv.Itoa(-percent) + "% shorter"
		}
		rows = append(rows, []string{m.Label, strconv.Itoa(m.Macs), change})
	}
	r.add("**Not verified.** Each Mac is compared with its own earlier times. The table shows the median change across at least 5 Macs. These results never trigger alerts.",
		span(r.macs.Now)+" compared with "+span(r.macs.Before)+":", table([]string{"Action", "Macs", "Time"}, rows))
}

func (r *report) slowest() {
	if !r.compares() {
		return
	}
	var rows [][]string
	for _, m := range slices.Concat(r.measureAll(actionNames), r.measureAll(screenNames)) {
		if m.days == nowDays && m.nowTail > 0 {
			rows = append(rows, []string{m.label, ms(m.beforeTail), ms(m.nowTail)})
		}
	}
	if len(rows) == 0 {
		return
	}
	r.heading("Slowest 5%")
	r.add("1 in 20 took longer than this. "+r.against()+":", table([]string{"Action", "Before", "Now"}, rows))
}

func compareVersions(a, b string) int {
	x, y := strings.Split(a, "."), strings.Split(b, ".")
	for i := range min(len(x), len(y)) {
		m, _ := strconv.Atoi(x[i])
		n, _ := strconv.Atoi(y[i])
		if c := cmp.Compare(m, n); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(x), len(y))
}
