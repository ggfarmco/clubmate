package main

import (
	"cmp"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
)

const (
	changeAdd  = "add"
	changeDrop = "drop"
	changeSet  = "set"

	maxSourceWords = 160

	spaceColumn      = "column:"
	spaceRole        = "role:"
	spaceGate        = "gate:"
	sourceStepPrefix = "step:"

	textNone = "none"
)

type boardChange struct {
	Kind   string
	Key    string
	Label  string
	Detail string
	Source string
	Text   *textChange

	merge   mergePart
	council bool
}

type mergePart int

const (
	mergeNone mergePart = iota
	mergeDecides
	mergeKeeps
	branchesLand
	branchesNames
)

var nameMarks = strings.NewReplacer("·", "-", "→", "-", "“", "'", "”", "'")

type namer func(Address) string

type changeLog struct {
	old, next changeSide
	name      namer
	out       []boardChange
}

type changeSide struct {
	Board

	steps map[string]string
}

type itemDiff[T any] struct {
	noun  string
	space string
	key   func(T) string
	text  func(changeSide, T) string
	title func(changeSide, string) string
	words func(T) string
	each  func(was, now T)
}

func boardChanges(old, next Board, name namer) []boardChange {
	l := &changeLog{old: sideOf(old), next: sideOf(next), name: name}
	diffItems(l, old.Steps, next.Steps, itemDiff[Step]{noun: "Step", key: stepKey, text: l.stepText, title: changeSide.step, words: func(s Step) string { return s.Instructions }, each: l.step})
	diffItems(l, old.Moves, next.Moves, itemDiff[Move]{noun: "Move", key: moveKey, text: l.moveText, each: l.move})
	l.mainMoves()
	diffItems(l, old.Roles, next.Roles, itemDiff[Role]{noun: "Role", space: spaceRole, key: roleKey, text: l.roleText, title: changeSide.role, words: func(r Role) string { return r.Instructions }, each: l.role})
	diffItems(l, old.Columns, next.Columns, itemDiff[Column]{noun: "Column", space: spaceColumn, key: columnKey, text: l.columnText, title: changeSide.column, each: l.column})
	l.settings()
	l.sources()
	return l.out
}

func (a *app) namesOf(ws string) namer {
	return a.namesFor(ws, "you")
}

func (a *app) agentNamesOf(ws string) namer {
	return a.namesFor(ws, "the user")
}

func (a *app) namesFor(ws, user string) namer {
	return func(addr Address) string {
		if addr == userLocal {
			return user
		}
		return inQuotes(a.whoName(ws, addr))
	}
}

func inQuotes(s string) string {
	return "“" + clip(plainName(s), maxSourceWords) + "”"
}

func plainName(s string) string {
	return nameMarks.Replace(oneLine(s))
}

func sameSetup(a, b Board) bool {
	return len(boardChanges(a, b, func(addr Address) string { return string(addr) })) == 0
}

func changeTexts(changes []boardChange) []string {
	out := make([]string, 0, len(changes))
	for _, c := range changes {
		out = append(out, strings.Join(strings.Fields(c.Label+": "+c.Detail), " "))
	}
	return out
}

func askLines(changes []boardChange) []string {
	var out []string
	for i, text := range changeTexts(changes) {
		out = append(out, text)
		if t := changes[i].Text; t != nil {
			out = append(out, t.lines()...)
		}
	}
	return out
}

func applyPending(b *Board, next Board) {
	next = next.clone()
	b.Columns, b.Steps, b.Moves, b.Roles = next.Columns, next.Steps, next.Moves, next.Roles
	b.Source, b.Automation, b.OutsideWakeCap = next.Source, next.Automation, next.OutsideWakeCap
	b.Risk, b.Base, b.BranchName = next.Risk, next.Base, next.BranchName
}

func settle(before Board, b *Board, by Editor) bool {
	bare := func(b *Board) {
		if p := b.Pending; p != nil {
			p.Edit, p.Edited, p.PendingBy, p.OnAsk = 0, nil, nil, ""
		}
	}
	was := before.clone()
	bare(&was)
	bare(b)
	if b.Pending != nil && sameSetup(*b, *b.Pending) {
		b.Pending = nil
	}
	if b.Pending == nil {
		b.PendingBy = nil
	}
	b.ID, b.Edit, b.Edited = before.ID, before.Edit, before.Edited
	if reflect.DeepEqual(was, *b) {
		*b = before.clone()
		return false
	}
	b.Edit, b.Edited = before.Edit+1, &by
	if b.Pending != nil {
		b.Pending.Edit = b.Edit
	}
	return true
}

func withAuthor(b Board, by Editor) []Editor {
	out := slices.Clone(b.PendingBy)
	if b.Pending != nil && len(out) == 0 {
		out = append(out, Editor{By: authorUnknown})
	}
	if i := slices.IndexFunc(out, func(e Editor) bool { return e.By == by.By }); i >= 0 {
		out[i] = by
		return out
	}
	return append(out, by)
}

func sideOf(b Board) changeSide {
	return changeSide{Board: b, steps: stepNames(b, routeOrder(b))}
}

func (s changeSide) step(id string) string {
	return cmp.Or(plainName(s.steps[id]), id, textNone)
}

func (s changeSide) role(id string) string {
	r, _ := roleOf(s.Board, id)
	return cmp.Or(plainName(r.Title), id, textNone)
}

func (s changeSide) column(id string) string {
	for _, c := range s.Columns {
		if c.ID == id {
			return cmp.Or(plainName(c.Title), id)
		}
	}
	return cmp.Or(id, textNone)
}

func (s changeSide) roles(ids []string) string {
	names := make([]string, 0, len(ids))
	for _, id := range ids {
		names = append(names, s.role(id))
	}
	return cmp.Or(strings.Join(names, ", "), "nobody")
}

func (s changeSide) voteText(m *Committee) string {
	if m == nil {
		return "no vote"
	}
	who := "the experts"
	if len(m.Roles) > 0 {
		who = s.roles(m.Roles)
	}
	return "a vote of " + who + ", " + cmp.Or(ruleWords[m.Rule], m.Rule)
}

func columnKey(c Column) string { return c.ID }

func stepKey(s Step) string { return s.ID }

func moveKey(m Move) string { return m.From + ">" + m.To }

func roleKey(r Role) string { return r.ID }

func diffItems[T any](l *changeLog, old, next []T, d itemDiff[T]) {
	was := map[string]T{}
	for _, item := range old {
		was[d.key(item)] = item
	}
	var kept, order []string
	for _, item := range next {
		id := d.key(item)
		before, ok := was[id]
		if !ok {
			l.out = append(l.out, boardChange{Kind: changeAdd, Key: d.space + id, Label: d.noun + " added", Detail: d.text(l.next, item), Source: sourceKey(d.space + id), Text: addedText(d, item)})
			continue
		}
		delete(was, id)
		kept = append(kept, id)
		d.each(before, item)
	}
	for _, item := range old {
		id := d.key(item)
		if _, gone := was[id]; gone {
			l.out = append(l.out, boardChange{Kind: changeDrop, Key: d.space + id, Label: d.noun + " removed", Detail: d.text(l.old, item)})
			continue
		}
		order = append(order, id)
	}
	if d.title == nil {
		return
	}
	first := len(old) > 0 && len(next) > 0 && d.key(old[0]) != d.key(next[0])
	if !slices.Equal(kept, order) {
		names := func(s changeSide, ids []string) string {
			out := make([]string, 0, len(ids))
			for _, id := range ids {
				out = append(out, d.title(s, id))
			}
			return strings.Join(out, ", ")
		}
		l.set(d.noun+" order", d.noun+" order", names(l.old, order), names(l.next, kept))
	} else if first {
		l.set("first "+d.noun, "First "+strings.ToLower(d.noun), d.title(l.old, d.key(old[0])), d.title(l.next, d.key(next[0])))
	}
}

func addedText[T any](d itemDiff[T], item T) *textChange {
	if d.words == nil || d.words(item) == "" {
		return nil
	}
	return &textChange{Now: d.words(item)}
}

func (l *changeLog) set(key, label, was, now string) {
	l.out = append(l.out, boardChange{Kind: changeSet, Key: key, Label: label, Detail: was + " → " + now})
}

func (l *changeLog) field(same bool, noun, key, title, what, was, now string) {
	if !same {
		l.set(key, noun+" changed", title+", "+what+": "+was, now)
		l.out[len(l.out)-1].Source = sourceKey(key)
	}
}

func (l *changeLog) instructions(noun, key, title, was, now string) {
	if was != now {
		l.field(false, noun, key, title, "instructions", instructionsWord(was), instructionsWord(now))
		l.out[len(l.out)-1].Text = &textChange{Was: was, Now: now}
	}
}

func (l *changeLog) columnText(s changeSide, c Column) string {
	return s.column(c.ID) + keySeparator + "kind " + c.Kind
}

func (l *changeLog) column(was, now Column) {
	field := func(same bool, what, x, y string) {
		l.field(same, "Column", spaceColumn+was.ID, l.old.column(was.ID), what, x, y)
	}
	field(was.Title == now.Title, "title", plainName(was.Title), plainName(now.Title))
	field(was.Kind == now.Kind, "kind", was.Kind, now.Kind)
}

func (l *changeLog) stepText(s changeSide, step Step) string {
	parts := []string{s.step(step.ID), "role " + s.role(step.Role), "column " + s.column(step.Column)}
	if step.Kind != "" {
		parts = append(parts, "kind "+step.Kind)
	}
	if step.Code {
		parts = append(parts, "works on code")
	}
	if step.SameAgentAs != "" {
		parts = append(parts, "same agent as "+s.step(step.SameAgentAs))
	}
	if len(step.Experts) > 0 {
		parts = append(parts, "experts "+s.roles(step.Experts))
	}
	if step.Gate != nil {
		parts = append(parts, l.gateText(s, *step.Gate))
	}
	if step.Instructions != "" {
		parts = append(parts, "instructions of "+instructionsWord(step.Instructions))
	}
	return strings.Join(parts, keySeparator)
}

func (l *changeLog) step(was, now Step) {
	title := l.old.step(was.ID)
	field := func(same bool, what, x, y string) { l.field(same, "Step", was.ID, title, what, x, y) }
	field(was.Title == now.Title, "title", plainName(was.Title), plainName(now.Title))
	field(was.Role == now.Role, "role", l.old.role(was.Role), l.next.role(now.Role))
	field(was.Column == now.Column, "column", l.old.column(was.Column), l.next.column(now.Column))
	field(was.Kind == now.Kind, "kind", cmp.Or(was.Kind, textNone), cmp.Or(now.Kind, textNone))
	field(was.Code == now.Code, "works on code", yesNo(was.Code), yesNo(now.Code))
	field(was.SameAgentAs == now.SameAgentAs, "same agent as", l.old.step(was.SameAgentAs), l.next.step(now.SameAgentAs))
	l.instructions("Step", was.ID, title, was.Instructions, now.Instructions)
	field(slices.Equal(was.Experts, now.Experts), "experts", l.old.roles(was.Experts), l.next.roles(now.Experts))
	l.markCouncil(!slices.Equal(was.Experts, now.Experts))
	l.gate(was, now, title)
}

func (l *changeLog) gate(was, now Step, title string) {
	key := spaceGate + was.ID
	field := func(same bool, what, x, y string) { l.field(same, "Gate", key, title, what, x, y) }
	switch {
	case was.Gate == nil && now.Gate == nil:
		return
	case was.Gate == nil:
		l.out = append(l.out, boardChange{Kind: changeAdd, Key: key, Label: "Gate added", Detail: title + keySeparator + l.gateText(l.next, *now.Gate), Source: key})
		return
	case now.Gate == nil:
		l.out = append(l.out, boardChange{Kind: changeDrop, Key: key, Label: "Gate removed", Detail: title + keySeparator + l.gateText(l.old, *was.Gate)})
		return
	}
	x, y, merge := *was.Gate, *now.Gate, l.mergeStep(was.ID)
	field(x.Decider == y.Decider, "who decides", l.decider(x.Decider), l.decider(y.Decider))
	l.markMerge(merge && x.Decider != y.Decider, mergeDecides)
	field(slices.Equal(x.When, y.When), "applies to", whenCards(x.When), whenCards(y.When))
	same := x.Fallback == y.Fallback || x.Fallback != nil && y.Fallback != nil && *x.Fallback == *y.Fallback
	field(same, "with no answer", l.fallbackText(x.Fallback), l.fallbackText(y.Fallback))
	l.markMerge(merge && !same && x.Decider == userLocal && y.Decider == userLocal, mergeDecides)
	field(x.Final == y.Final, "final gate", yesNo(x.Final), yesNo(y.Final))
	field(x.Committee.equal(y.Committee), "vote of the experts", l.old.voteText(x.Committee), l.next.voteText(y.Committee))
	l.markCouncil(!x.Committee.equal(y.Committee))
}

func (l *changeLog) mergeStep(id string) bool {
	was, ok := finalStep(l.old.Board)
	will, still := finalStep(l.next.Board)
	return ok && still && was.ID == id && will.ID == id
}

func (l *changeLog) markMerge(merge bool, part mergePart) {
	if merge {
		l.out[len(l.out)-1].merge = part
	}
}

func (l *changeLog) markCouncil(council bool) {
	if council {
		l.out[len(l.out)-1].council = true
	}
}

func (l *changeLog) gateText(s changeSide, g Gate) string {
	text := "gate for " + whenCards(g.When) + ", " + wordsNobodyApproves
	if g.Decider != "" {
		text = "gate for " + whenCards(g.When) + ", decided by " + l.name(g.Decider)
	}
	if g.Final {
		text = "final " + text
	}
	if g.Committee != nil {
		text += ", after " + s.voteText(g.Committee)
	}
	if g.Fallback != nil {
		text += ", with no answer by " + l.fallbackText(g.Fallback)
	}
	return text
}

func (l *changeLog) decider(a Address) string {
	if a == "" {
		return "nobody"
	}
	return l.name(a)
}

func (l *changeLog) fallbackText(f *Fallback) string {
	if f == nil {
		return "it waits"
	}
	return l.name(f.To) + " after " + waitText(f.After)
}

func (l *changeLog) moveName(s changeSide, m Move) string {
	return s.step(m.From) + " → " + s.step(m.To)
}

func (l *changeLog) moveText(s changeSide, m Move) string {
	parts := []string{l.moveName(s, m)}
	if m.Back {
		parts = append(parts, "back move")
	}
	if m.Cap > 0 {
		parts = append(parts, "at most "+strconv.Itoa(m.Cap)+" times")
	}
	return strings.Join(parts, keySeparator)
}

func (l *changeLog) move(was, now Move) {
	field := func(same bool, what, x, y string) {
		l.field(same, "Move", moveKey(was), l.moveName(l.old, was), what, x, y)
	}
	field(was.Back == now.Back, "back move", yesNo(was.Back), yesNo(now.Back))
	field(was.Cap == now.Cap, "cap", capText(was.Cap), capText(now.Cap))
}

func (l *changeLog) mainMoves() {
	for _, s := range l.next.Steps {
		was, had := mainNext(l.old.Board, s.ID)
		now, has := mainNext(l.next.Board, s.ID)
		if had && has && was != now {
			l.set("main:"+s.ID, "Main way on from "+l.next.step(s.ID), l.old.step(was), l.next.step(now))
		}
	}
}

func (l *changeLog) roleText(s changeSide, r Role) string {
	text := s.role(r.ID) + keySeparator + l.workersText(r)
	if r.Instructions != "" {
		text += keySeparator + "instructions of " + instructionsWord(r.Instructions)
	}
	return text
}

func (l *changeLog) role(was, now Role) {
	field := func(same bool, what, x, y string) {
		l.field(same, "Role", spaceRole+was.ID, l.old.role(was.ID), what, x, y)
	}
	field(was.Title == now.Title, "title", plainName(was.Title), plainName(now.Title))
	field(was.filledLike(now), "who has it", l.workersText(was), l.workersText(now))
	l.instructions("Role", spaceRole+was.ID, l.old.role(was.ID), was.Instructions, now.Instructions)
}

func (l *changeLog) workersText(r Role) string {
	switch {
	case r.Filler != "":
		return l.name(r.Filler)
	case r.Agents == nil:
		return "each agent with this role in its profile"
	case len(*r.Agents) == 0:
		return "nobody"
	}
	names := make([]string, 0, len(*r.Agents))
	for _, id := range *r.Agents {
		names = append(names, l.name(agentAddress(id)))
	}
	return strings.Join(names, ", ")
}

func (l *changeLog) settings() {
	x, y := l.old, l.next
	if x.Automation.On != y.Automation.On {
		l.set("automation", "Takes cards from automation", yesNo(x.Automation.On), yesNo(y.Automation.On))
	}
	if x.Automation.PerDay != y.Automation.PerDay {
		l.set("perDay", "Automation cards a day", strconv.Itoa(x.Automation.PerDay), strconv.Itoa(y.Automation.PerDay))
	}
	if x.OutsideWakeCap != y.OutsideWakeCap {
		l.set("outsideWakeCap", "Times an outside session wakes a card's agent", strconv.Itoa(x.OutsideWakeCap), strconv.Itoa(y.OutsideWakeCap))
	}
	if !slices.Equal(x.Risk, y.Risk) {
		l.set("risk", "Cards that wait only for the user at merge", ruleList(x.Risk), ruleList(y.Risk))
		_, was := finalStep(x.Board)
		_, will := finalStep(y.Board)
		l.markMerge(was && will, mergeKeeps)
	}
	if x.Base != y.Base {
		l.set("base", headingLandIn, baseText(x.Board), baseText(y.Board))
		l.markMerge(true, branchesLand)
	}
	if x.BranchName != y.BranchName {
		l.set("branchName", headingName, branchTemplate(x.Board), branchTemplate(y.Board))
		l.markMerge(true, branchesNames)
	}
}

func baseText(b Board) string {
	return cmp.Or(b.Base, "not set ("+defaultBase+")")
}

func (l *changeLog) sources() {
	keys := maps.Clone(l.old.Source)
	if keys == nil {
		keys = map[string]Source{}
	}
	maps.Copy(keys, l.next.Source)
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		was, had := l.old.Source[key]
		now, has := l.next.Source[key]
		if had == has && was == now || l.shownWith(key, had, has) {
			continue
		}
		l.set("source:"+key, "Where "+l.sourceTitle(key)+" comes from", sourceText(was, had), sourceText(now, has))
	}
}

func (l *changeLog) shownWith(key string, had, has bool) bool {
	item := strings.TrimPrefix(key, sourceStepPrefix)
	step := strings.TrimPrefix(item, spaceGate)
	return slices.ContainsFunc(l.out, func(c boardChange) bool {
		return (c.Key == item || c.Key == step) && (c.Kind == changeAdd && !had || c.Kind == changeDrop && !has)
	})
}

func (l *changeLog) sourceTitle(key string) string {
	s := l.next
	if from, to, ok := strings.Cut(key, ">"); ok {
		return "the move " + s.step(from) + " → " + s.step(to)
	}
	if id, ok := strings.CutPrefix(key, spaceGate); ok {
		return "the gate of " + s.step(id)
	}
	return "the step " + s.step(strings.TrimPrefix(key, sourceStepPrefix))
}

func sourceKey(key string) string {
	if strings.HasPrefix(key, spaceColumn) || strings.HasPrefix(key, spaceRole) {
		return ""
	}
	return key
}

func sourceText(s Source, ok bool) string {
	switch {
	case !ok:
		return textNone
	case s.Kind == sourceWords:
		return inQuotes(s.Words)
	}
	return "an assumption"
}

func whenCards(when []string) string {
	if len(when) == 0 {
		return "every card"
	}
	out := make([]string, 0, len(when))
	for _, w := range when {
		out = append(out, inQuotes(w))
	}
	return strings.Join(out, " or ") + " cards"
}

func capText(n int) string {
	if n == 0 {
		return textNone
	}
	return strconv.Itoa(n)
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}
