package main

import (
	"cmp"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/texts"
	"clubmate/plugins/factory/internal/dossier"
	"clubmate/plugins/internal/agentsapi"
)

const (
	samePress = 5 * time.Second

	mostDecisions = 4
	mostOwn       = 3
	mostDocuments = 3
	handedOver    = 5 * time.Second

	fateApproved  = "approved"
	fateSentBack  = "sentBack"
	fateReviewed  = "reviewed"
	fateAtOpen    = "atOpen"
	fateAtVerdict = "atVerdict"

	boardChanged = "the board changed"
	answerLost   = "The text of the answer was not saved."
	answerHidden = "The answer is private."

	iconDecided = "text.bubble"
)

var documentWords = map[string]string{dossier.KindDesign: "Design", dossier.KindPlan: "Plan", dossier.KindSpec: "Architecture"}

type decidedFacts struct {
	Board    Board
	Requests []Request
	Entries  []Entry
	Dossier  dossier.Dossier
	Now      time.Time
	You      string
	ForYou   string
	Who      func(Address) string
	Private  bool
}

type decidedRow struct {
	ID       string
	At       time.Time
	When     string
	Badge    string
	Icon     string
	Who      string
	Did      string
	Detail   string
	Words    string
	Note     bool
	Mine     bool
	ForYou   bool
	Replaced string
	By       string
	Full     string
	Question string
	Answer   string
	Why      string
	Rejected []dossier.Rejected
	Papers   []documentRow
	Entry    string
	Decision string
	gate     string
	yes      bool
	asks     bool
	told     string
}

type documentRow struct {
	Version dossier.Version
	Label   string
	Caption string
	Came    string
	Fate    string
	Words   string
	Loose   bool
	Newest  bool
}

type documentRows struct {
	Short []documentRow
	All   []documentRow
	More  string
}

type versionFate struct {
	Kind  string
	By    Address
	At    time.Time
	Words string
}

type versionSpot struct {
	doc dossier.Document
	n   int
}

func (s versionSpot) version() dossier.Version { return s.doc.Versions[s.n] }

func (r decidedRow) label() string { return r.Who + " " + r.Did }

func (r decidedRow) current() bool { return r.Replaced == "" }

func (f decidedFacts) when(at time.Time) string { return whenWords(at, !sameDay(at, f.Now)) }

func (f decidedFacts) who(by Address) string {
	if isUserAddress(by) {
		return f.You
	}
	return upperFirst(cmp.Or(f.Who(by), "an agent"))
}

func (f decidedFacts) spots() map[string]versionSpot {
	out := map[string]versionSpot{}
	for _, d := range f.Dossier.Documents {
		for n, v := range d.Versions {
			out[v.ID] = versionSpot{doc: d, n: n}
		}
	}
	return out
}

func decidedRows(f decidedFacts) []decidedRow {
	var rows []decidedRow
	spots := f.spots()
	for _, r := range f.Requests {
		switch {
		case r.Kind == requestGate && decidesGate(r.Verdict):
			rows = append(rows, f.gateRow(r, spots))
		case r.Kind == requestQuestion:
			if row, ok := f.answerRow(r); ok {
				rows = append(rows, row)
			}
		}
	}
	for i, e := range f.Entries {
		if row, ok := f.entryRow(i, e); ok {
			rows = append(rows, row)
		}
	}
	for _, d := range f.Dossier.Decisions {
		rows = append(rows, decidedRow{
			ID: d.ID, At: d.At, Icon: iconDecided, Who: f.who(Address(d.By)), Did: "decided", Words: d.What, Full: d.What,
			Why: d.Why, Rejected: d.Rejected, Entry: f.postOfRun(d), Decision: d.ID,
		})
	}
	f.replace(rows)
	for i := range rows {
		rows[i].When = f.when(rows[i].At)
		if rows[i].ForYou {
			rows[i].Badge = f.ForYou
		}
	}
	slices.SortStableFunc(rows, func(x, y decidedRow) int { return y.At.Compare(x.At) })
	return rows
}

func decidesGate(v *Verdict) bool {
	return v != nil && slices.Contains([]string{verdictApprove, verdictRevise, verdictSendBack}, v.Kind)
}

func (v Verdict) forUser() bool {
	kind, _, err := ParseAddress(string(v.By))
	return v.ByFallback || !isHuman(v.By) && (err != nil || kind != addrAgent)
}

func (f decidedFacts) gateRow(r Request, spots map[string]versionSpot) decidedRow {
	v := *r.Verdict
	s, _ := stepOf(f.Board, r.Step)
	row := decidedRow{
		ID: r.ID, At: v.At, Icon: "arrow.uturn.backward", Who: f.who(v.By), Detail: "at " + stepLabel(f.Board, r.Step),
		Words: excerptLines(plain(v.Notes)), Full: v.Notes, Mine: isHuman(v.By) && !v.ByFallback, ForYou: v.forUser(),
		Entry: f.verdictEntry(r), gate: r.Step,
	}
	changed := changedAtGate(r, spots)
	what := f.gateObject(r, s, spots, len(changed) > 0)
	switch v.Kind {
	case verdictApprove:
		row.Did, row.Icon, row.yes = "approved "+what, "checkmark.seal", true
		if isFinal(s) {
			row.Detail = ""
		}
		if len(changed) > 0 {
			row.Words = strings.TrimSpace(f.changeWords(changed, spots, v) + " " + row.Words)
		}
	case verdictRevise:
		row.Did = "asked for another pass"
	default:
		row.Did = "sent back " + what
	}
	if r.Discuss != nil && r.Discuss.Used {
		row.Detail = joinRow(row.Detail, "in a discussion")
	}
	if r.Docs == nil {
		return row
	}
	for _, id := range r.Docs.Versions {
		spot, ok := spots[id]
		if !ok {
			continue
		}
		if was, ok := changed[id]; ok {
			row.Papers = append(row.Papers, f.gatePaper(spots[was], versionFate{Kind: fateAtOpen}))
		}
		row.Papers = append(row.Papers, f.gatePaper(spot, gateFate(v, changed, id)))
	}
	return row
}

func gateFate(v Verdict, changed map[string]string, id string) versionFate {
	fate := versionFate{Kind: fateSentBack, By: v.By, At: v.At}
	if v.Kind == verdictApprove {
		fate.Kind = fateApproved
		if _, ok := changed[id]; ok {
			fate.Kind = fateAtVerdict
		}
	} else if isHuman(v.By) {
		fate.Words = strings.TrimSpace(v.Notes)
	}
	return fate
}

func changedAtGate(r Request, spots map[string]versionSpot) map[string]string {
	if r.Docs == nil || r.DocsAtOpen == nil {
		return nil
	}
	out := map[string]string{}
	for _, id := range r.Docs.Versions {
		now, ok := spots[id]
		if !ok || slices.Contains(r.DocsAtOpen.Versions, id) {
			continue
		}
		for _, old := range r.DocsAtOpen.Versions {
			if was, ok := spots[old]; ok && was.doc.ID == now.doc.ID && was.n < now.n {
				out[id] = old
			}
		}
	}
	return out
}

func (f decidedFacts) changeWords(changed map[string]string, spots map[string]versionSpot, v Verdict) string {
	var parts []string
	for _, id := range slices.Sorted(maps.Keys(changed)) {
		now, was := spots[id], spots[changed[id]]
		name := cmp.Or(documentWords[now.doc.Kind], "“"+now.doc.Name+"”")
		parts = append(parts, fmt.Sprintf("%s changed from v%d to v%d", name, was.n+1, now.n+1))
	}
	while := " while the review was open."
	if f.who(v.By) == "You" {
		while = " while you were deciding."
	}
	return texts.And(parts) + while
}

func (f decidedFacts) gateObject(r Request, s Step, spots map[string]versionSpot, changed bool) string {
	if isFinal(s) {
		return "the merge"
	}
	if r.Docs == nil || changed {
		return "the step"
	}
	var named, loose, gone []string
	for _, id := range r.Docs.Versions {
		spot, ok := spots[id]
		switch {
		case !ok:
		case spot.version().Named:
			named = append(named, f.shortName(spot))
		case spot.version().NoCopy != "":
			gone = append(gone, f.shortName(spot))
		default:
			loose = append(loose, f.shortName(spot))
		}
	}
	names := named
	if len(names) == 0 {
		names = slices.Concat(loose, gone)
	}
	switch len(names) {
	case 0:
		return "the step"
	case 1, 2:
		return texts.And(names)
	}
	return fmt.Sprintf("%s and %d more", names[0], len(names)-1)
}

func (f decidedFacts) shortName(s versionSpot) string {
	word := documentWords[s.doc.Kind]
	alike := 0
	for _, d := range f.Dossier.Documents {
		if d.Kind == s.doc.Kind {
			alike++
		}
	}
	name := word
	if word == "" || alike > 1 {
		name = "“" + s.doc.Name + "”"
	}
	if len(s.doc.Versions) > 1 {
		name += fmt.Sprintf(" v%d", s.n+1)
	}
	return name
}

func (f decidedFacts) answerRow(r Request) (decidedRow, bool) {
	v, a := r.Verdict, r.Answer
	row := decidedRow{ID: r.ID, Icon: "questionmark.bubble", Who: f.You, Did: "answered", Mine: true, Entry: r.ID, Question: r.askedText()}
	settled := v != nil && v.Kind == verdictAnswer
	byOther := settled && !isHuman(v.By)
	if settled && !byOther {
		row.Who = f.who(v.By)
	}
	if byOther {
		row.Who, row.Mine, row.ForYou = f.who(v.By), false, v.forUser()
	}
	switch {
	case a != nil && a.State == agentsapi.AskedAnswered:
		if a.By != "" {
			return decidedRow{}, false
		}
		row.At, row.Answer = a.At, strings.TrimSpace(a.Text)
		if byOther {
			row.Answer = cmp.Or(row.Answer, strings.TrimSpace(v.Notes))
		}
		if row.At.IsZero() && v != nil {
			row.At = v.At
		}
	case !settled || !byOther && (a != nil && a.State != agentsapi.AskedGone || a == nil && r.Ref != ""):
		return decidedRow{}, false
	default:
		a = &RequestAnswer{Text: v.Notes}
		row.At, row.Answer = v.At, strings.TrimSpace(v.Notes)
	}
	if len(a.Fields) > 1 {
		row.Did = fmt.Sprintf("answered %d questions", len(a.Fields))
	} else if r.Form != nil && len(r.Form.Fields) == 1 {
		row.Detail = r.Form.Fields[0].Title
	}
	switch len(a.Fields) {
	case 0:
	case 1:
		row.Detail = cmp.Or(a.Fields[0].Title, row.Detail)
		row.Answer = cmp.Or(fieldAnswer(a.Fields[0]), row.Answer)
	default:
		short, full := make([]string, 0, len(a.Fields)), make([]string, 0, len(a.Fields))
		for i, field := range a.Fields {
			title := cmp.Or(field.Title, field.Text, fmt.Sprintf("Question %d", i+1))
			short = append(short, title+": "+fieldAnswer(field))
			full = append(full, "**"+title+"**\n"+fieldAnswer(field))
		}
		row.told = excerptLines(strings.Join(short, keySeparator))
		if more := len(short) - 2; more > 0 {
			short = append(short[:2], countNoun(more, "more answer"))
		}
		row.Words, row.Answer = excerptLines(strings.Join(short, keySeparator)), strings.Join(full, "\n\n")
	}
	row.Words = cmp.Or(row.Words, excerptLines(plain(row.Answer)))
	if row.Detail == "" && len(a.Fields) < 2 {
		row.Detail, row.asks = clipWords(excerptLines(plain(row.Question)), shortWords), true
	}
	if row.Answer == "" {
		row.Words, row.Note = answerLost, true
		if f.Private {
			row.Words = answerHidden
		}
		row.Answer = row.Words
	}
	row.told = cmp.Or(row.told, excerptLines(plain(row.Answer)))
	return row, true
}

func clipWords(s string, n int) string {
	cut, clipped := strings.CutSuffix(clip(s, n), clippedEnd)
	if !clipped || cut+clippedEnd == s {
		return s
	}
	if i := strings.LastIndex(cut, " "); i > 0 && !strings.HasPrefix(s[len(cut):], " ") {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ") + clippedEnd
}

func fieldAnswer(f agentsapi.AskedField) string {
	values := slices.Clone(f.Values)
	if other := strings.TrimSpace(f.Other); other != "" {
		values = append(values, other)
	}
	return cmp.Or(strings.Join(values, ", "), "no answer")
}

func (r Request) askedText() string {
	type asked struct{ title, text string }
	var fields []asked
	if r.Form != nil {
		for _, f := range r.Form.Fields {
			fields = append(fields, asked{f.Title, cmp.Or(f.Text, f.Title)})
		}
	} else if r.Answer != nil {
		for _, f := range r.Answer.Fields {
			fields = append(fields, asked{f.Title, f.Text})
		}
	}
	parts := []string{}
	for _, f := range fields {
		if len(fields) > 1 && f.title != "" && f.text != "" && f.text != f.title {
			f.text = "**" + f.title + "**\n" + f.text
		}
		if f.text != "" {
			parts = append(parts, f.text)
		}
	}
	return cmp.Or(strings.Join(parts, "\n\n"), r.Ask)
}

func (f decidedFacts) entryRow(i int, e Entry) (decidedRow, bool) {
	row := decidedRow{ID: e.ID, At: e.At, Who: f.who(e.By), Words: excerptLines(plain(e.Why)), Full: e.Why, Mine: true, Entry: e.ID, Icon: iconRestart}
	if !isHuman(e.By) || f.losesYes(e) {
		return row, false
	}
	if e.Kind == entryMove {
		if e.Why == boardChanged || i > 0 && ownMove(f.Entries[i-1], e) {
			return row, false
		}
		row.Icon, row.Did = "arrow.right", "moved the card"
		row.Detail = stepLabel(f.Board, e.From) + " → " + stepLabel(f.Board, e.To)
		if e.Back {
			row.Icon, row.Did = "arrow.uturn.backward", "sent it back"
			if i > 0 && reviewedBefore(f.Entries[i-1], e) {
				row.Full = f.Entries[i-1].Text
				row.Words = excerptLines(plain(row.Full))
			}
		}
		if skipped := f.skippedAfter(i); skipped != "" {
			row.Note = row.Words == ""
			row.Words = joinRow(row.Words, skipped)
		}
		return row, true
	}
	if e.Kind != entryMark {
		return row, false
	}
	mark, reason, _ := strings.Cut(e.Text, ": ")
	switch mark {
	case markWontDo:
		row.Icon, row.Did = iconClose, "closed it as won't do"
		row.Full = cmp.Or(e.Why, reason)
		row.Words = excerptLines(plain(row.Full))
	case markKept:
		row.Did = markKept + " " + stepLabel(f.Board, e.Step)
	case markBroughtBack:
		row.Did = "brought it back"
	default:
		return row, false
	}
	return row, true
}

func (f decidedFacts) losesYes(e Entry) bool {
	if len(e.Cards) == 0 && !f.Private {
		return false
	}
	return e.Kind == entryMove && e.Back && strings.HasSuffix(e.Why, yesLost) || e.Kind == entryMark && strings.HasSuffix(e.Text, yesLost)
}

func reviewedBefore(post, move Entry) bool {
	return post.Kind == entryPost && post.By == move.By && post.Step == move.From && strings.HasPrefix(post.Text, reviewLead) && move.At.Sub(post.At).Abs() <= samePress
}

func ownMove(before, move Entry) bool {
	if before.By != move.By || move.At.Sub(before.At).Abs() > samePress {
		return false
	}
	return before.Kind == entryVerdict || before.Kind == entryMark && landingMark(before.Text)
}

func (f decidedFacts) skippedAfter(i int) string {
	var gates []string
	for _, e := range f.Entries[i+1:] {
		if e.Kind != entryMark || e.Text != markSkippedByHand || e.By != f.Entries[i].By {
			break
		}
		gates = append(gates, stepLabel(f.Board, e.Step))
	}
	if len(gates) == 0 {
		return ""
	}
	return texts.And(gates) + " " + markSkippedByHand
}

func (f decidedFacts) replace(rows []decidedRow) {
	replaced := func(old *decidedRow, by decidedRow, what string) {
		if old.Replaced != "" {
			return
		}
		old.Replaced = "replaced " + onWords(by.At, !sameDay(by.At, f.Now))
		old.By = by.Who + ", " + f.when(by.At) + keySeparator + what
	}
	for _, d := range f.Dossier.Decisions {
		by := slices.IndexFunc(rows, func(r decidedRow) bool { return r.Decision == d.ID })
		old := slices.IndexFunc(rows, func(r decidedRow) bool { return d.Replaces != "" && r.Decision == d.Replaces })
		if by >= 0 && old >= 0 {
			replaced(&rows[old], rows[by], d.What)
		}
	}
	for i := range rows {
		next := -1
		for j := range rows {
			after := rows[j].At.After(rows[i].At) && (next < 0 || rows[j].At.Before(rows[next].At))
			if !after {
				continue
			}
			again := rows[i].yes && rows[j].yes && rows[j].gate == rows[i].gate
			reopened := rows[i].Icon == iconClose && (rows[j].Did == "brought it back" || rows[j].Did == "moved the card")
			if again || reopened {
				next = j
			}
		}
		if next >= 0 {
			replaced(&rows[i], rows[next], rows[next].Did)
		}
	}
	last := func(step string, e Entry, fits func(decidedRow) bool) *decidedRow {
		at := -1
		for i, r := range rows {
			if r.gate == step && fits(r) && r.At.Before(e.At) && (at < 0 || r.At.After(rows[at].At)) {
				at = i
			}
		}
		if at < 0 {
			return nil
		}
		return &rows[at]
	}
	for _, e := range f.Entries {
		switch {
		case f.losesYes(e):
			if r := last(cmp.Or(e.From, e.Step), e, func(r decidedRow) bool { return r.yes }); r != nil {
				r.Replaced, r.By, r.Why = "no longer counts", "", cmp.Or(e.Why, e.Text)
			}
		case e.Kind == entryMark && e.Text == markGivenBack:
			if r := last(e.Step, e, func(r decidedRow) bool { return r.ForYou }); r != nil {
				r.Replaced = "taken back " + onWords(e.At, !sameDay(e.At, f.Now))
				r.By = f.who(e.By) + ", " + f.when(e.At) + keySeparator + "took it back"
			}
		}
	}
}

func (f decidedFacts) verdictEntry(r Request) string {
	id, gap := "", time.Duration(0)
	for _, e := range f.Entries {
		if e.Kind != entryVerdict || e.Step != r.Step || e.Text != r.Verdict.Kind || e.By != r.Verdict.By {
			continue
		}
		if g := e.At.Sub(r.Verdict.At).Abs(); id == "" || g < gap {
			id, gap = e.ID, g
		}
	}
	return id
}

func (f decidedFacts) postOfRun(d dossier.Decision) string {
	id, gap := "", time.Duration(0)
	for _, e := range f.Entries {
		if e.Kind != entryPost || e.Run == "" || e.Run != d.Run {
			continue
		}
		if g := e.At.Sub(d.At).Abs(); id == "" || g < gap {
			id, gap = e.ID, g
		}
	}
	return id
}

func shortDecisions(rows []decidedRow) []decidedRow {
	keep := map[string]bool{}
	pick := func(most int, fits func(decidedRow) bool) {
		for _, r := range rows {
			if len(keep) < most && r.current() && fits(r) {
				keep[r.ID] = true
			}
		}
	}
	pick(mostOwn, func(r decidedRow) bool { return r.Mine })
	pick(mostDecisions, func(decidedRow) bool { return true })
	return slices.DeleteFunc(slices.Clone(rows), func(r decidedRow) bool { return !keep[r.ID] })
}

func (f decidedFacts) fates() map[string]versionFate {
	type event struct {
		version string
		fate    versionFate
		weak    bool
	}
	var events []event
	spots := f.spots()
	for _, r := range f.Requests {
		if r.Kind != requestGate || r.Docs == nil || !decidesGate(r.Verdict) {
			continue
		}
		s, _ := stepOf(f.Board, r.Step)
		changed := changedAtGate(r, spots)
		for _, id := range r.Docs.Versions {
			events = append(events, event{version: id, fate: gateFate(*r.Verdict, changed, id), weak: isFinal(s)})
			if was, ok := changed[id]; ok {
				events = append(events, event{version: was, fate: versionFate{Kind: fateAtOpen, At: r.Verdict.At}, weak: true})
			}
		}
	}
	for i, e := range f.Entries {
		for _, id := range f.reviewed(i, e) {
			kind := fateReviewed
			if e.Back {
				kind = fateSentBack
			}
			events = append(events, event{version: id, fate: versionFate{Kind: kind, By: e.By, At: e.At}})
		}
	}
	slices.SortStableFunc(events, func(x, y event) int { return x.fate.At.Compare(y.fate.At) })
	out := map[string]versionFate{}
	for _, weak := range []bool{false, true} {
		for _, ev := range events {
			if _, had := out[ev.version]; ev.weak == weak && (!weak || !had) {
				out[ev.version] = ev.fate
			}
		}
	}
	return out
}

func (f decidedFacts) reviewed(i int, e Entry) []string {
	kind, _, err := ParseAddress(string(e.By))
	if e.Kind != entryMove || err != nil || kind != addrAgent || i > 0 && ownMove(f.Entries[i-1], e) {
		return nil
	}
	at := arrivalAt(f.Entries[:i], e.From)
	if at < 0 {
		return nil
	}
	came := f.Entries[at]
	if came.By == e.By || !slices.ContainsFunc(f.Board.Moves, func(m Move) bool { return m.Back && m.From == e.From && m.To == came.From }) {
		return nil
	}
	var out []string
	for _, d := range f.Dossier.Documents {
		for _, v := range slices.Backward(d.Versions) {
			if v.At.After(came.At.Add(handedOver)) {
				continue
			}
			if v.Named && v.Step == came.From && v.By == string(came.By) {
				out = append(out, v.ID)
			}
			break
		}
	}
	return out
}

func (f decidedFacts) fateWords(fate versionFate) string {
	by := ""
	if fate.By != "" && f.who(fate.By) != "You" {
		by = " by " + lowerThe(f.who(fate.By))
	}
	switch fate.Kind {
	case fateApproved:
		return "approved" + by
	case fateSentBack:
		return "sent back" + by
	case fateReviewed:
		return "reviewed" + by
	case fateAtOpen:
		return "when the review opened"
	case fateAtVerdict:
		return "at approval"
	}
	return ""
}

func lowerThe(who string) string {
	if rest, ok := strings.CutPrefix(who, "The "); ok {
		return "the " + rest
	}
	return who
}

func (f decidedFacts) gatePaper(s versionSpot, fate versionFate) documentRow {
	row := f.paper(s, fate)
	if !sameDay(fate.At, f.Now) {
		row.Fate = row.Came
	}
	return row
}

func (f decidedFacts) paper(s versionSpot, fate versionFate) documentRow {
	v := s.version()
	who, step := f.who(Address(v.By)), stepLabel(f.Board, v.Step)
	if v.By == "" {
		who = ""
	}
	made := who
	switch {
	case who == "":
		made = step
	case step != "" && step != who:
		made = who + " at " + step
	}
	came := f.fateWords(fate)
	timed := came
	if came != "" && fate.Kind != fateAtOpen {
		timed += " " + f.when(fate.At)
	}
	return documentRow{
		Version: v, Label: versionName(s), Caption: joinRow(f.folderOf(s.doc), made, f.when(v.At)), Came: came, Fate: timed, Words: fate.Words, Loose: !s.doc.Named(),
	}
}

func (f decidedFacts) folderOf(d dossier.Document) string {
	folder := func(d dossier.Document) string {
		newest, _ := d.Newest()
		if newest.Origin.Path == "" {
			return ""
		}
		return filepath.Base(filepath.Dir(newest.Origin.Path))
	}
	for _, other := range f.Dossier.Documents {
		if other.ID != d.ID && other.Kind == d.Kind && other.Name == d.Name && len(other.Versions) > 0 && folder(other) != folder(d) {
			return folder(d)
		}
	}
	return ""
}

func versionName(s versionSpot) string {
	word, number := documentWords[s.doc.Kind], ""
	if len(s.doc.Versions) > 1 {
		number = fmt.Sprintf("v%d", s.n+1)
	}
	if word == "" {
		return joinRow(number, s.doc.Name)
	}
	label := strings.TrimSpace(word + " " + number)
	if s.doc.Name == "" || strings.EqualFold(s.doc.Name, word) {
		return label
	}
	return joinRow(label, s.doc.Name)
}

func documentRowsOf(f decidedFacts) documentRows {
	docs := slices.DeleteFunc(slices.Clone(f.Dossier.Documents), func(d dossier.Document) bool { return len(d.Versions) == 0 })
	slices.SortStableFunc(docs, func(x, y dossier.Document) int {
		mine, _ := x.Newest()
		other, _ := y.Newest()
		return other.At.Compare(mine.At)
	})
	var named, loose []dossier.Document
	for _, kind := range []string{dossier.KindDesign, dossier.KindPlan, dossier.KindSpec} {
		if i := slices.IndexFunc(docs, func(d dossier.Document) bool { return d.Kind == kind && d.Named() }); i >= 0 {
			named = append(named, docs[i])
			docs = slices.Delete(docs, i, i+1)
		}
	}
	for _, d := range docs {
		if d.Named() {
			named = append(named, d)
		} else {
			loose = append(loose, d)
		}
	}
	fates := f.fates()
	var out documentRows
	old := 0
	for i, d := range slices.Concat(named, loose) {
		for n := len(d.Versions) - 1; n >= 0; n-- {
			row := f.paper(versionSpot{doc: d, n: n}, fates[d.Versions[n].ID])
			row.Newest = n == len(d.Versions)-1
			out.All = append(out.All, row)
			if row.Newest && i < mostDocuments {
				out.Short = append(out.Short, row)
			}
		}
		old += len(d.Versions) - 1
	}
	hidden := len(named) + len(loose) - len(out.Short)
	switch {
	case hidden > 0 && old > 0:
		out.More = "Show all files and versions"
	case hidden > 0:
		out.More = "Show " + countNoun(hidden, "more file")
	case old > 0:
		out.More = "Show " + countNoun(old, "earlier version")
	}
	return out
}
