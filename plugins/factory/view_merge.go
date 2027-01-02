package main

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
)

const (
	formMerge = "merge"
	formRule  = "rule"

	actionMergeOpen  = "mergeOpen"
	actionMergeWho   = "mergeWho"
	actionMergeAfter = "mergeAfter"
	actionRuleAdd    = "ruleAdd"

	choiceAddRule    = "addRule"
	choiceRulePrefix = "rule:"

	tagNotOn       = "not on yet"
	mergeIcon      = "arrow.triangle.merge"
	mergeLabel     = "Merge settings"
	textChanged    = "These settings changed while the form was open. This is how they are now."
	textRulePath   = "A folder ends with /. An asterisk stands for any part of a name. Leave it empty if an agent should mark the card."
	errTextRule    = "Write a path inside the project, without .."
	headingAnswer  = "If you do not answer"
	headingAlways  = "Cards that always wait for you"
	switchOnChange = "Switch the change on"
)

const defaultMergeAfter = int64(time.Hour / time.Second)

var mergeTimes = []int64{15 * 60, 30 * 60, 60 * 60, 2 * 60 * 60, 4 * 60 * 60, 8 * 60 * 60, 24 * 60 * 60}

type mergeDraft struct {
	Base, Now mergeSettings
	Off       []RiskRule
	Changed   bool
	Suggested bool
	NameErr   string
	PathErr   string
	Name      string
	Path      string
	Rule      string
}

type mergeAt struct {
	Step  Step
	Name  string
	Yours bool
}

func (a *app) mergeAtOf(b Board) (mergeAt, bool) {
	s, ok := finalStep(b)
	return mergeAt{Step: s, Name: stepNames(b, routeOrder(b))[s.ID], Yours: ok && s.Gate.Decider == userLocal}, ok
}

// mergeVoice speaks to the one whose answer a card waits for at the last gate, which can be the person of its role.
func (a *app) mergeVoice(ws string, b Board, m mergeAt) *app {
	if !m.Yours {
		return a
	}
	return a.forGate(ws, b, m.Step)
}

func (m mergeAt) free() bool { return m.Step.Gate.Decider == "" }

func mergeFormPage(board string) string { return howtoPage(board) + "?" + queryForm + "=" + formMerge }

func rulePage(board string) string { return howtoPage(board) + "?" + queryForm + "=" + formRule }

func merging(f pageForm) bool { return f.Kind == formMerge || f.Kind == formRule }

func newMergeForm(b Board) pageForm {
	d := mergeDraft{Base: mergeOf(b), Now: mergeOf(b)}
	if p := suggested(b); p != nil {
		d.Now.Ends, d.Suggested = p.Ends, true
	}
	return pageForm{Kind: formMerge, Merge: d}
}

func (a *app) mergeFormOf(ws, id, ref string, b Board, mac bool) pageForm {
	if a.watches() {
		return pageForm{}
	}
	f := a.form(ws, id)
	if f.Kind == "" && !mac {
		_, q := pageQuery(ref)
		switch kind := q.Get(queryForm); kind {
		case formMerge, formRule:
			f = newMergeForm(b)
			f.Kind = kind
		}
	}
	if merging(f) && (!f.Merge.Base.equal(mergeOf(b)) || f.Merge.Suggested != (suggested(b) != nil)) {
		kind, rule := f.Kind, f.Merge.Rule
		f = newMergeForm(b)
		f.Kind, f.Merge.Rule, f.Merge.Changed = kind, rule, true
	}
	return f
}

func (d mergeDraft) next(m mergeAt) mergeSettings {
	if d.Now.Ends == endsPR {
		next := d.Base
		next.Ends = endsPR
		return next.clean()
	}
	next := d.Now
	if next.To != "" || !m.Yours {
		next.Risk = slices.DeleteFunc(slices.Clone(next.Risk), func(r RiskRule) bool { return slices.Contains(d.Off, r) })
	}
	return next.clean()
}

func (d mergeDraft) ready(m mergeAt) bool {
	return !d.Changed && (d.Suggested || !d.next(m).equal(d.Base.clean()))
}

func (a *app) mergeSentence(ws string, b Board, m mergeAt) (line, more string) {
	a = a.mergeVoice(ws, b, m)
	s := mergeOf(b)
	if s.Ends == endsPR {
		return a.endsSentence(ws, b, m)
	}
	if len(s.Risk) > 0 {
		labels := make([]string, 0, len(s.Risk))
		for _, r := range s.Risk {
			if !slices.Contains(labels, r.Label) {
				labels = append(labels, r.Label)
			}
		}
		more = "Always wait for " + a.whom() + ": " + strings.Join(labels, ", ") + "."
	}
	at := "At " + m.Name + ", "
	switch {
	case m.free():
		return at + "nobody has to approve. A card merges when its checks pass.", more
	case !m.Yours:
		line = at + a.shortName(ws, m.Step.Gate.Decider) + " decides. A card does not wait for " + a.whom() + "."
	case s.To == "":
		line, more = at+a.voice("only you decide. A card there waits until you answer.", "only %[1]s decides. A card there waits until %[1]s answers."), ""
	default:
		line = at + a.shortName(ws, s.To) + " decides if " + a.noAnswer() + " for " + waitText(time.Duration(s.After)*time.Second) + "."
		if more == "" {
			more = "Every card at " + m.Name + " can merge without " + a.whom() + "."
		}
	}
	if when := m.Step.Gate.When; len(when) > 0 {
		line += " This is only for cards with " + strings.Join(when, " or ") + " changes; the others merge when their checks pass."
	}
	return line, more
}

func (a *app) mergeForm(ws, id string, b Board, f pageForm, mac bool) sdui.Node {
	m, ok := a.mergeAtOf(b)
	if !ok {
		return sdui.Empty(textGone)
	}
	d := f.Merge
	var body []sdui.Node
	if d.Changed {
		body = append(body, sdui.WithTone(sdui.Text(textChanged), toneWarning))
	}
	if p := suggested(b); p != nil && d.Suggested {
		body = append(body, sdui.VStack(sdui.Text("Nothing changes until you apply."), sdui.MutedText("Suggested: "+a.endsLabel(ws, b, p.Ends)+". "+a.suggestFrom(ws, *p)+".")))
	}
	body = append(body, a.mergeEnds(ws, id, b, m, d, mac)...)
	if d.Now.Ends != endsPR {
		body = append(body, a.mergeWho(ws, id, b, m, d))
	}
	if d.Now.Ends == endsPR {
		body = append(body, savedNodes(m, d)...)
	} else if d.Now.To != "" || !m.Yours {
		body = append(body, a.mergeRules(id, m, d, f.Kind == formRule))
	} else if n := len(d.Now.Risk); n > 0 {
		body = append(body, sdui.MutedText("Your "+countNoun(n, "rule")+oneOrMany(n, " stays", " stay")+" saved."))
	}
	foot := a.mergeFoot(ws, id, b, m, d, mac)
	if f.Kind == formRule {
		foot = ruleForm(id, d, mac)
	}
	if !mac {
		if f.Kind == formRule {
			return sdui.VStack(sdui.Header("Add a rule", sdui.HeaderProps{Meta: m.Name + keySeparator + b.Title, Large: true}), sdui.Scroll(foot))
		}
		header := sdui.Header(m.Name, sdui.HeaderProps{Meta: b.Title, Large: true})
		scroll := sdui.WithInset(sdui.WithGap(sdui.VStack(body...), sectionGap), sdui.InsetPage)
		return sdui.VStack(sdui.Scroll(sdui.VStack(header, scroll)), sdui.Divider(), sdui.WithInset(foot, sdui.InsetPage))
	}
	head := sdui.HStack(sdui.StrongText(m.Name), sdui.Spacer(), closeFormButton(id))
	if f.Kind != formRule {
		foot = sdui.WithGap(sdui.VStack(sdui.Divider(), foot), 2*formGap)
	}
	return sdui.WithInset(sdui.WithGap(sdui.VStack(head, sdui.FitScroll(sdui.WithGap(sdui.VStack(body...), sectionGap)), foot), 2*formGap), sdui.InsetPage)
}

func savedNodes(m mergeAt, d mergeDraft) []sdui.Node {
	n := len(d.Base.Risk)
	switch {
	case !m.Yours || d.Base.To == "" && n == 0:
		return nil
	case n == 0:
		return []sdui.Node{sdui.MutedText("Who decides for you stays saved for merging.")}
	}
	return []sdui.Node{sdui.MutedText("Who decides for you and your " + countNoun(n, "rule") + " stay saved for merging.")}
}

func (a *app) mergeWho(ws, id string, b Board, m mergeAt, d mergeDraft) sdui.Node {
	switch {
	case m.free():
		return sdui.MutedText("This board has no merge gate: a card merges by itself when its checks pass.")
	case !m.Yours:
		return sdui.MutedText("At " + m.Name + ", " + a.shortName(ws, m.Step.Gate.Decider) + " decides. A card does not wait for you.")
	}
	who := sdui.WithAction(sdui.Select(id+"/form/who", a.whoOptions(ws, d.Base.To, d.Now.To), string(d.Now.To)), actionMergeWho)
	a = a.mergeVoice(ws, b, m)
	rows := []sdui.Node{sdui.StrongText("If " + a.noAnswer()), labeled("Who decides", who)}
	if d.Now.To == "" {
		return section(append(rows, sdui.MutedText("Every card at "+m.Name+" waits for "+a.whom()+"."))...)
	}
	after := sdui.WithAction(sdui.Select(id+"/form/after", afterOptions(d), strconv.FormatInt(d.Now.After, 10)), actionMergeAfter)
	note := a.shortName(ws, d.Now.To) + " approves the card or sends it back, and reads the summary and the start of the diff, not all of it."
	return section(append(rows, labeled("After", after), sdui.MutedText(note))...)
}

func (a *app) whoOptions(ws string, kept ...Address) []sdui.Option {
	out := []sdui.Option{{Label: "Nobody"}}
	for _, addr := range a.modelChoices(ws) {
		if i := slices.IndexFunc(kept, func(k Address) bool { return sameModel(k, addr) }); i >= 0 {
			addr = kept[i]
		}
		runtime, _ := modelOf(addr)
		out = append(out, sdui.Option{Value: string(addr), Label: a.shortName(ws, addr) + runtimeSuffix(runtime)})
	}
	for _, ag := range a.store.agents(ws) {
		out = append(out, sdui.Option{Value: string(ag.address()), Label: ag.Name + " · agent"})
	}
	for _, addr := range kept {
		if !slices.ContainsFunc(out, func(o sdui.Option) bool { return o.Value == string(addr) }) {
			out = append(out, sdui.Option{Value: string(addr), Label: a.shortName(ws, addr)})
		}
	}
	return out
}

func sameModel(a, b Address) bool {
	runtime, model := modelOf(a)
	other, name := modelOf(b)
	return model != "" && runtime == other && model == name
}

func afterOptions(d mergeDraft) []sdui.Option {
	times := slices.Clone(mergeTimes)
	for _, s := range []int64{d.Base.After, d.Now.After} {
		if s > 0 && !slices.Contains(times, s) {
			times = append(times, s)
		}
	}
	slices.Sort(times)
	out := make([]sdui.Option, 0, len(times))
	for _, s := range times {
		out = append(out, sdui.Option{Value: strconv.FormatInt(s, 10), Label: waitText(time.Duration(s) * time.Second)})
	}
	return out
}

func (a *app) mergeRules(id string, m mergeAt, d mergeDraft, adding bool) sdui.Node {
	nodes := []sdui.Node{sdui.StrongText(headingAlways)}
	if len(d.Now.Risk) == 0 && !adding {
		text := "None. Every card at " + m.Name + " can merge without you."
		nodes = append(nodes, sdui.MutedText(text))
	}
	items := make([]sdui.Item, 0, len(d.Now.Risk)+1)
	for _, r := range d.Now.Risk {
		about := r.Path
		if about == "" {
			about = "when an agent marks the card"
		}
		on := !slices.Contains(d.Off, r)
		switch {
		case !on:
			about += " · off when you apply"
		case !slices.Contains(d.Base.Risk, r):
			about += " · new"
		}
		items = append(items, choiceRow(ruleChoice(r), r.Label, about, on, true))
	}
	if !adding {
		items = append(items, plainChoice(choiceAddRule, "Add a rule", "plus"))
	}
	if len(items) > 0 {
		nodes = append(nodes, choiceList(id+"/form/rules", items))
	}
	return section(nodes...)
}

func ruleChoice(r RiskRule) string {
	return choiceRulePrefix + r.Label + "|" + r.Path
}

func ruleForm(id string, d mergeDraft, mac bool) sdui.Node {
	name := sdui.TextField(id+"/"+d.ruleField("name"), d.Name, "payments")
	if d.NameErr != "" {
		name = sdui.WithError(name, d.NameErr)
	}
	path, hint := sdui.TextField(id+"/"+d.ruleField("path"), d.Path, "plugins/payments/"), []sdui.Node{sdui.MutedText(textRulePath)}
	if d.PathErr != "" {
		path, hint = sdui.WithError(path, d.PathErr), nil
	}
	add := sdui.WithForm(sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/add", "Add", ""), actionRuleAdd), sdui.VariantPrimary), "cmd+return"))
	return sdui.WithAction(sdui.Form(id+"/"+d.ruleField("form"),
		section(sdui.MutedText("Name"), name),
		section(append([]sdui.Node{sdui.MutedText("Files it changes (optional)"), path}, hint...)...),
		sdui.HStack(add, cancelButton(id, mac))), actionRuleAdd)
}

func (d mergeDraft) ruleField(name string) string {
	return "form/rule" + d.Rule + "/" + name
}

func cancelButton(id string, mac bool) sdui.Node {
	cancel := sdui.WithAction(sdui.Button(id+"/form/cancel", "Cancel", ""), actionCloseForm)
	if !mac {
		return cancel
	}
	return sdui.WithHint(cancel, sdui.KeyEsc)
}

func (a *app) mergeFoot(ws, id string, b Board, m mergeAt, d mergeDraft, mac bool) sdui.Node {
	apply := sdui.WithShortcut(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/form/apply", "Apply", ""), actionApply), sdui.VariantPrimary), "cmd+return")
	if isLive(screenWorkflow) {
		apply = applySettings(apply, b, pageForm{Kind: formMerge, Merge: d})
	}
	if !d.ready(m) {
		return sdui.HStack(sdui.WithDisabled(apply), cancelButton(id, mac))
	}
	text := strings.Join(append([]string{"Not applied yet."}, a.mergeEffect(ws, b, m, d)...), " ")
	return sdui.WithGap(sdui.VStack(sdui.Text(text), sdui.HStack(apply, cancelButton(id, mac))), formGap)
}

func (a *app) mergeEffect(ws string, b Board, m mergeAt, d mergeDraft) []string {
	next := d.next(m)
	var out []string
	switch {
	case next.Ends != d.Base.Ends:
		out = a.endsEffect(ws, b, m, d)
	case d.Suggested:
		out = append(out, textDropSuggest)
	}
	if next.Ends == endsPR {
		return out
	}
	if line := a.waitingSentence(ws, b, m, d.Base, next, "; ", "you apply"); line != "" && d.Base.Ends == next.Ends {
		out = append(out, line)
	}
	if off := slices.DeleteFunc(slices.Clone(d.Base.Risk), func(r RiskRule) bool { return slices.Contains(next.Risk, r) }); len(off) > 0 {
		if m.Yours {
			out = append(out, a.shortName(ws, next.To)+" may then decide on "+rulesText(off)+".")
		} else {
			out = append(out, upperFirst(rulesText(off))+" may then merge without you.")
		}
	}
	if n := len(slices.DeleteFunc(slices.Clone(next.Risk), func(r RiskRule) bool { return slices.Contains(d.Base.Risk, r) })); n > 0 {
		out = append(out, countNoun(n, "rule")+oneOrMany(n, " is new.", " are new."))
	}
	if m.free() && len(next.Risk) > 0 {
		out = append(out, "Other cards still merge by themselves.")
	}
	if b.Pending == nil {
		return out
	}
	then := mergeOf(*b.Pending).clean()
	switch {
	case then.equal(d.Base.clean()) || then.equal(next):
	case then.To != "" && then.To == next.To && slices.Equal(then.Risk, next.Risk):
		out = append(out, fmt.Sprintf("The change that waits to be switched on says %s. Applying sets %s there too.", secondsText(then.After), secondsText(next.After)))
	default:
		out = append(out, "The change that waits to be switched on has other merge settings. Applying sets these there too.")
	}
	return out
}

func (a *app) waitingSentence(ws string, b Board, m mergeAt, now, next mergeSettings, then, when string) string {
	if !m.Yours || now.To == next.To && now.After == next.After {
		return ""
	}
	var cards []Card
	for _, c := range a.store.cardsAll(ws, b.ID) {
		r, ok := a.waitingRequest(ws, c)
		if ok && c.Step == m.Step.ID && r.Kind == requestGate && r.Cut == nil && isHuman(r.To) && r.NoFallback == "" && !r.GivenBack && (next.To == "" || !a.keptFor(c, now, next)) {
			cards = append(cards, c)
		}
	}
	if len(cards) == 0 {
		return ""
	}
	since := a.needTimes(ws, cards)
	slices.SortFunc(cards, func(x, y Card) int { return since[x.ID].Compare(since[y.ID]) })
	numbers := make([]string, 0, len(cards))
	for _, c := range cards {
		numbers = append(numbers, "#"+strconv.Itoa(c.Number))
	}
	names, n, kept := texts.And(numbers), len(cards), ""
	if added := slices.DeleteFunc(slices.Clone(next.Risk), func(r RiskRule) bool { return slices.Contains(now.Risk, r) }); len(added) > 0 {
		kept = " " + keptText(added)
	}
	if next.To == "" {
		return names + oneOrMany(n, " stays", " stay") + " with you."
	}
	span, whose := secondsText(next.After)+" start", oneOrMany(n, "its ", "their ")
	if next.After == int64(time.Hour/time.Second) {
		span = "hour starts"
	}
	if strings.HasPrefix(then, ".") {
		whose = upperFirst(whose)
	}
	return names + oneOrMany(n, " waits", " wait") + " at " + m.Name + then + whose + span + " when " + when + "." + kept
}

func (a *app) keptFor(c Card, now, next mergeSettings) bool {
	if len(next.Risk) == 0 {
		return false
	}
	var marks []RiskMark
	if len(now.Risk) > 0 {
		if c.Risk == nil || c.Risk.Rules != rulesHash(now.Risk) || c.Risk.Err != "" {
			return true
		}
		for _, mark := range c.Risk.Marks {
			if slices.ContainsFunc(next.Risk, func(r RiskRule) bool {
				return r.Label == mark.Label && (mark.Path == "" || riskMatch(r.Path, mark.Path))
			}) {
				marks = append(marks, mark)
			}
		}
	}
	return len(withConditions(next.Risk, marks, c.Conditions)) > 0
}

func rulesText(rules []RiskRule) string {
	var paths, marks []string
	for _, r := range rules {
		if r.Path == "" {
			marks = append(marks, "“"+r.Label+"”")
		} else {
			paths = append(paths, r.Path)
		}
	}
	var parts []string
	if len(paths) > 0 {
		parts = append(parts, "cards that change "+texts.And(paths))
	}
	if len(marks) > 0 {
		parts = append(parts, "cards that an agent marks "+texts.And(marks))
	}
	return strings.Join(parts, " and ")
}

func secondsText(s int64) string {
	return waitText(time.Duration(s) * time.Second)
}

func upperFirst(s string) string {
	r, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(r)) + s[size:]
}

func mergeChanged(live, next Board) bool {
	was, ok := finalStep(live)
	will, still := finalStep(next)
	return ok && still && (was.Gate.Decider != will.Gate.Decider || !mergeOf(live).clean().equal(mergeOf(next).clean()))
}

func (a *app) mergeChange(ws string, live Board) (nodes []sdui.Node, shown map[mergePart]bool) {
	next := *live.Pending
	if !mergeChanged(live, next) {
		return nil, nil
	}
	shown = map[mergePart]bool{}
	was, _ := a.mergeAtOf(live)
	will, _ := a.mergeAtOf(next)
	now, then := mergeOf(live), mergeOf(next)
	var out []sdui.Node
	if x, y := a.decidesText(ws, live, was), a.decidesText(ws, next, will); x != y {
		shown[mergeDecides] = true
		out = append(out, nowThen(headingAnswer+" at "+was.Name, x, y))
	}
	if x, y := keepsText(was, now), keepsText(will, then); !slices.Equal(now.Risk, then.Risk) || x != y && (was.Yours || will.Yours) {
		if x == y {
			x, y = ruleList(now.Risk), ruleList(then.Risk)
		}
		shown[mergeKeeps] = x != y
		out = append(out, nowThen(headingAlways, x, y))
	}
	if live.Ends == endsPR && len(out) > 0 {
		return append(out, sdui.MutedText("It counts only when cards merge into "+baseOf(live)+" again.")), shown
	}
	if will.Yours {
		if line := a.waitingSentence(ws, live, was, now, then, ". ", "you switch this on"); line != "" {
			out = append(out, sdui.Text(line))
		}
	}
	return out, shown
}

func keptText(rules []RiskRule) string {
	var ways []string
	for _, r := range rules {
		if r.Path == "" {
			ways = append(ways, "that an agent marks “"+r.Label+"”")
		} else {
			ways = append(ways, "that changes "+r.Path)
		}
	}
	return "One " + strings.Join(ways, " or ") + " keeps waiting for you."
}

func nowThen(title, now, then string) sdui.Node {
	return nowThenOf(title, sdui.MutedText(now), sdui.Text(then))
}

func nowThenOf(title string, now, then sdui.Node) sdui.Node {
	row := func(when string, what sdui.Node) sdui.Node {
		return sdui.WithAlign(sdui.WithGap(sdui.HStack(sdui.MutedText(when), what), 2*formGap), "top")
	}
	return sdui.VStack(sdui.Text(title), row("Now\u00a0", now), row("Then", then))
}

func (a *app) decidesText(ws string, b Board, m mergeAt) string {
	s := mergeOf(b)
	switch {
	case m.free():
		return "nobody has to approve"
	case !m.Yours:
		return a.shortName(ws, m.Step.Gate.Decider) + " decides"
	case s.To == "":
		return "the card waits for " + a.mergeVoice(ws, b, m).whom()
	}
	return a.shortName(ws, s.To) + " decides after " + secondsText(s.After)
}

func keepsText(m mergeAt, s mergeSettings) string {
	if m.Yours && s.To == "" {
		return "every card"
	}
	return ruleList(s.Risk)
}

func ruleList(rules []RiskRule) string {
	if len(rules) == 0 {
		return "none"
	}
	return strings.ReplaceAll(rulesText(rules), "cards that", "those that")
}

func (a *app) openMerge(ctx context.Context, ws, id string, b Board, mac bool) (any, error) {
	if _, ok := a.mergeAtOf(b); !ok {
		return nil, nil
	}
	a.lookAtRepo(ws, b, nil)
	if !mac {
		page := mergeFormPage(b.ID)
		a.setForm(ws, page, newMergeForm(b))
		return openPage(page), nil
	}
	a.warmRuntimes(ctx, ws)
	a.setForm(ws, id, newMergeForm(b))
	return nil, a.focusNode(ctx, ws, id, endsNode)
}

func (a *app) mergeAct(ctx context.Context, ev pluginsdk.UIEvent, id, ref string, b Board, mac bool) (out any, handled bool, err error) {
	ws := ev.WorkspaceID
	action, value := ev.Action, ""
	switch action {
	case actionKey:
		if combo, _ := stringValue(ev.Value); combo != "esc" {
			return nil, false, nil
		}
		action = actionCloseForm
	case actionMergeWho:
		if value, err = choiceValue(ev.Value); err != nil {
			return nil, true, err
		}
	case actionMergeAfter, actionChoose:
		if value, err = stringValue(ev.Value); err != nil {
			return nil, true, err
		}
	case actionCloseForm, actionApply, actionRuleAdd:
	default:
		return nil, false, nil
	}
	if action == actionApply && ev.Route == screenWorkflow {
		if ev.Params[paramForm] != formMerge {
			return nil, true, errNoPage
		}
		f, err := submittedSettings(ev, b, formMerge)
		if err != nil {
			return nil, true, err
		}
		out, err = a.applyMergeForm(ctx, ev, id, b, f, mac)
		return out, true, err
	}
	f := a.mergeFormOf(ws, id, ref, b, mac)
	if !merging(f) {
		return nil, false, nil
	}
	d := f.Merge
	d.Changed = false
	switch action {
	case actionCloseForm:
		out, err = a.closeMerge(ctx, ws, id, b, f, mac)
		return out, true, err
	case actionApply:
		out, err = a.applyMergeForm(ctx, ev, id, b, f, mac)
		return out, true, err
	case actionRuleAdd:
		fields := fieldsValue(ev.Value)
		d, ok := d.withRule(fields[id+"/"+d.ruleField("name")], fields[id+"/"+d.ruleField("path")])
		if !ok {
			if ev.Route == screenWorkflow {
				return nil, true, fmt.Errorf("%s%s", invalidParams, strings.TrimSpace(d.NameErr+" "+d.PathErr))
			}
			a.setForm(ws, id, pageForm{Kind: formRule, Merge: d})
			return nil, true, nil
		}
		f.Merge = d
		out, err = a.closeMerge(ctx, ws, id, b, f, mac)
		return out, true, err
	case actionMergeWho:
		d.Now.To = Address(value)
		if d.Now.To != "" && d.Now.After == 0 {
			d.Now.After = defaultMergeAfter
		}
	case actionMergeAfter:
		after, err := strconv.ParseInt(value, 10, 64)
		if err != nil {
			return nil, true, err
		}
		d.Now.After = after
	case actionChoose:
		if value == choiceAddRule {
			d.Rule = strconv.FormatInt(a.now().UnixNano(), 36)
			if !mac && a.visit == nil {
				a.setForm(ws, id, pageForm{Kind: formMerge, Merge: d})
				a.setForm(ws, rulePage(b.ID), pageForm{Kind: formRule, Merge: d})
				return openPage(rulePage(b.ID)), true, nil
			}
			a.setForm(ws, id, pageForm{Kind: formRule, Merge: d})
			return nil, true, a.focusNode(ctx, ws, id, d.ruleField("name"))
		}
		if ends, ok := strings.CutPrefix(value, choiceEndsPrefix); ok {
			if d.Now.Ends, err = readEnds(&ends); err != nil {
				return nil, true, err
			}
			break
		}
		d = d.toggled(value)
	}
	a.setForm(ws, id, pageForm{Kind: formMerge, Merge: d})
	return nil, true, nil
}

func (d mergeDraft) toggled(choice string) mergeDraft {
	i := slices.IndexFunc(d.Now.Risk, func(r RiskRule) bool { return ruleChoice(r) == choice })
	if i < 0 {
		return d
	}
	r := d.Now.Risk[i]
	switch {
	case !slices.Contains(d.Base.Risk, r):
		d.Now.Risk = slices.Delete(slices.Clone(d.Now.Risk), i, i+1)
	case slices.Contains(d.Off, r):
		d.Off = slices.DeleteFunc(slices.Clone(d.Off), func(o RiskRule) bool { return o == r })
	default:
		d.Off = append(slices.Clone(d.Off), r)
	}
	return d
}

func (d mergeDraft) withRule(name, path string) (mergeDraft, bool) {
	r := cleanRisk([]RiskRule{{Label: name, Path: path}})[0]
	d.Name, d.Path, d.NameErr, d.PathErr = r.Label, r.Path, "", ""
	switch {
	case r.Label == "":
		d.NameErr = "Give the rule a name"
	case checkRisk([]RiskRule{{Label: r.Label}}) != nil:
		d.NameErr = fmt.Sprintf("Use at most %d characters", maxRiskLabel)
	case checkRiskPath(r.Path) != nil:
		d.PathErr = errTextRule
	case len(d.Now.Risk) >= maxRiskRules:
		d.NameErr = fmt.Sprintf("A board has at most %d rules", maxRiskRules)
	case slices.Contains(d.Now.Risk, r) && !slices.Contains(d.Off, r):
		d.NameErr = "This rule is there already"
	}
	if d.NameErr != "" || d.PathErr != "" {
		return d, false
	}
	d.Name, d.Path = "", ""
	if slices.Contains(d.Off, r) {
		return d.toggled(ruleChoice(r)), true
	}
	d.Now.Risk = append(slices.Clone(d.Now.Risk), r)
	return d, true
}

func (a *app) closeMerge(ctx context.Context, ws, id string, b Board, f pageForm, mac bool) (any, error) {
	d := f.Merge
	d.Name, d.Path, d.NameErr, d.PathErr = "", "", "", ""
	back := pageForm{Kind: formMerge, Merge: d}
	switch {
	case f.Kind == formRule && (mac || a.visit != nil):
		a.setForm(ws, id, back)
		return nil, a.focusNode(ctx, ws, id, "form/rules")
	case f.Kind == formRule:
		a.setForm(ws, mergeFormPage(b.ID), back)
		a.setForm(ws, id, pageForm{})
		return replacePage(mergeFormPage(b.ID)), nil
	}
	a.setForm(ws, id, pageForm{})
	if !mac {
		return replacePage(howtoPage(b.ID)), nil
	}
	return nil, a.focusKeys(ctx, ws, id)
}

func (a *app) applyMergeForm(ctx context.Context, ev pluginsdk.UIEvent, id string, b Board, f pageForm, mac bool) (any, error) {
	m, ok := a.mergeAtOf(b)
	if !ok || f.Kind != formMerge || !f.Merge.ready(m) {
		if ev.Route == screenWorkflow {
			return nil, errNoPage
		}
		return nil, nil
	}
	args := mergeSetArgs{Board: b.ID, mergeSettings: f.Merge.next(m)}
	args.expect(f.Merge.Base)
	if f.Merge.Suggested || args.mergeSettings.Ends != f.Merge.Base.Ends {
		args.Ends = new(endsWord(args.mergeSettings.Ends))
	}
	if _, err := a.run(ctx, ev, cmdid.FactoryMergeSet, args); err != nil {

		return nil, err
	}
	if ev.Route == screenWorkflow {
		return replacePage(howtoPage(b.ID)), nil
	}
	return a.closeMerge(ctx, ev.WorkspaceID, id, b, f, mac)
}

// The workflow owns the route. Apply carries the displayed settings, including
// the two ends that mergeSettings deliberately omits from command JSON.
type settingsChoice struct {
	Kind             string
	Merge            mergeDraft
	BaseEnd, NextEnd string
	Branch           branchPick
	Branches         branchesDraft
}

func settingsSeen(b Board, kind string) string {
	if kind == formBranches {
		return revisionOf(b.ID, kind, b.Base, b.BranchName)
	}
	return revisionOf(b.ID, kind, mergeOf(b), b.Ends, b.EndsProposed)
}

func applySettings(n sdui.Node, b Board, f pageForm) sdui.Node {
	choice := settingsChoice{Kind: f.Kind, Merge: f.Merge, BaseEnd: f.Merge.Base.Ends, NextEnd: f.Merge.Now.Ends, Branch: f.Branch, Branches: f.Branches}
	raw, _ := json.Marshal(choice)
	apply := titledEvent(actionApply, "Apply", "save these settings")
	apply.Offline = sdui.OfflineRefuse
	apply.Value = map[string]any{"settings": string(raw), "seen": settingsSeen(b, f.Kind)}
	on := sdui.OnTap
	if n.Type == "form" {
		on = sdui.OnSubmit
	}
	n.On = map[string]sdui.Action{on: apply}
	return n
}

func submittedSettings(ev pluginsdk.UIEvent, b Board, kind string) (pageForm, error) {
	var choice settingsChoice
	if ev.Params[paramBoard] != b.ID || json.Unmarshal([]byte(fieldsValue(ev.Value)["settings"]), &choice) != nil || choice.Kind != kind {
		return pageForm{}, errNoPage
	}
	if ev.Seen != settingsSeen(b, kind) {
		if kind == formMerge {
			return pageForm{}, errMergeStale
		}
		return pageForm{}, errBranchesStale
	}
	choice.Merge.Base.Ends, choice.Merge.Now.Ends = choice.BaseEnd, choice.NextEnd
	return pageForm{Kind: kind, Merge: choice.Merge, Branches: choice.Branches, Branch: choice.Branch}, nil
}
