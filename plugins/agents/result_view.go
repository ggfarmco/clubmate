package main

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/internal/transcript"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actResultShow = "resultShow"
	actResultHide = "resultHide"
	actResultMore = "resultMore"
	actResultLine = "resultLine"
	actResultFold = "resultFold"

	foldShortcut = "opt+cmd+r"
	resultPrefix = "result/"
	resultMore   = resultPrefix + "more"

	resultPageNode = "result"
	resultTitle    = "Result"

	quoteRunes    = 600
	shortCommit   = 9
	landingsShown = 3
	earlierShown  = 3
	subjectLines  = 2
	phoneLines    = 3

	landedIcon  = "arrow.triangle.merge"
	editedIcon  = "doc.text"
	passedIcon  = "checkmark.circle"
	missingIcon = "minus.circle"
	failedIcon  = "xmark.circle"

	showTranscript = "Show transcript"
	hideTranscript = "Hide transcript"
	checkTitle     = agentsapi.CheckTitle
	notDoneTitle   = "Not done"
	namedNothing   = "The agent named nothing"
	quoteTitle     = "From the agent’s last message"
	restInside     = "The rest is in the transcript"
	earlierTitle   = "Earlier in this session"
	noScreenshots  = "No screenshots"
	gateTestsText  = "Land tests run after Approve · it lands only if they pass"

	gapTight = 4
	gapFact  = 8
	gapRow   = 12
	gapFacts = 22
	gapLabel = 24
	gapBlock = 16
	gapPage  = 20
	gapPhone = 15
)

var conventionalRe = regexp.MustCompile(`^[a-z]+(\([^)]*\))?!?: +`)

type resultView struct {
	Session string
	Result  transcript.Result
	Earlier []transcript.Result
	Quote   string
	Rest    bool
	More    bool
	Gate    bool
	Phone   bool
}

type fact struct {
	icon   string
	tone   string
	text   string
	strong bool
	detail string
}

type resultPart struct {
	body []sdui.Node
	last []sdui.Node
}

func (sc screen) folded() bool {
	return sc.Fold && sc.Code == nil && sc.Sending == nil && sc.Result.Folded
}

func resultPage(sc screen) sdui.Node {
	rec := sc.View.Session
	v, _ := sc.Result.view(rec.ID)
	v.More = sc.Expanded[resultMore]
	body := v.nodes()
	if sc.Live != nil {
		body = liveNodes(v)
	}
	show := sdui.WithDetail(foldButton(v.id("show"), showTranscript, "chevron.right", actResultShow), plural(sc.Result.Turns, "1 turn", strconv.Itoa(sc.Result.Turns)+" turns"))
	nodes := append([]sdui.Node{show, sdui.StyledText(cmp.Or(rec.Title, "New session"), sdui.StyleHeading)}, body...)
	if len(sc.Open.Items) > 0 {
		for _, en := range sc.View.Entries {
			if en.Kind != entryOpenItems || en.ID != sc.Open.Entry {
				continue
			}
			if card, ok := openEntryNode(sc, en); ok {
				nodes = append(nodes, card)
			}
		}
	}
	if sc.Held != nil {
		nodes = append(nodes, heldNode(rec.ID, *sc.Held))
	}
	if card, ok := reposCard(sc); ok {
		nodes = append(nodes, card)
	}
	if n, ok := v.earlier(); ok {
		nodes = append(nodes, n)
	}
	if n, ok := v.shots(); ok {
		nodes = append(nodes, n)
	}
	list := sdui.WithTop(sdui.Transcript(rec.ID+"/"+resultPageNode, nodes...))
	if sc.Live != nil {
		list.Props["foldShortcut"] = foldShortcut
		return list
	}
	page := sdui.WithFold(list, actResultFold, foldShortcut)
	if sc.Anchor == openKeysID(rec.ID) || sc.Anchor == reposKeysID(rec.ID) {
		return sdui.WithAnchorRev(sdui.WithAnchor(page, sc.Anchor), sc.AnchorRev)
	}
	return sdui.WithAnchorRev(sdui.WithAnchor(page, show.ID), sc.FoldRev)
}

func resultParts(sc screen) map[int]resultPart {
	ended := sc.Result.ended()
	parts := make(map[int]resultPart, len(ended))
	for i, r := range ended {
		v := resultView{Session: sc.View.Session.ID, Result: r}
		current := sc.Result.Last && i == len(ended)-1
		if sc.Live != nil {
			parts[r.Turn] = resultPart{body: []sdui.Node{liveResult(sc, v, current)}}
			continue
		}
		key := resultPrefix + strconv.Itoa(r.Turn)
		var part resultPart
		switch {
		case current:
			v.More = sc.Expanded[resultMore]
			part.body = append([]sdui.Node{resultHead(v, sc.Fold && sc.Code == nil && sc.Result.Foldable)}, v.nodes()...)
		case sc.Expanded[key]:
			part.body = append([]sdui.Node{v.line(true)}, v.opened()...)
		default:
			part.body = []sdui.Node{v.line(false)}
		}
		if n, ok := v.shots(); ok && (current || sc.Expanded[key]) {
			part.last = []sdui.Node{n}
		}
		parts[r.Turn] = part
	}
	return parts
}

func resultHead(v resultView, folds bool) sdui.Node {
	row := []sdui.Node{sdui.StrongText(resultTitle), sdui.Divider()}
	if folds {
		row = append(row, foldButton(v.id("hide"), hideTranscript, "", actResultHide))
	}
	return sdui.WithInset(sdui.WithGap(sdui.HStack(row...), gapRow), sdui.InsetRule)
}

func foldButton(id, label, icon, action string) sdui.Node {
	return sdui.WithKeyCap(sdui.WithHint(ghost(id, label, icon, action), foldShortcut))
}

func (v resultView) line(open bool) sdui.Node {
	subject, place := v.summary()
	icon := "chevron.right"
	if open {
		icon, place = "chevron.down", ""
	}
	row := []sdui.Node{sdui.Icon(icon), sdui.StrongText(resultTitle), sdui.WithLines(sdui.Text(subject), 1)}
	if place != "" {
		row = append(row, sdui.MutedText(place))
	}
	return sdui.WithRowAction(v.Session+"/"+resultPrefix+strconv.Itoa(v.Result.Turn), actResultLine, sdui.WithGap(sdui.HStack(row...), gapFact))
}

func (v resultView) summary() (subject, place string) {
	r := v.Result
	if len(r.Landings) == 1 {
		place = landedFact(r.Landings[0]).text
		subject = landedSubject(r.Landings[0])
	}
	if subject == "" && r.Words != nil {
		subject = r.Words.Changed
	}
	if subject != "" {
		return subject, place
	}
	if facts := v.facts(true); len(facts) > 0 {
		return facts[0].text, ""
	}
	return "", ""
}

func (v resultView) opened() []sdui.Node {
	nodes := []sdui.Node{factsRow(v.facts(true))}
	if v.Result.Words != nil {
		nodes = v.nodes()
	}
	for i := range nodes {
		nodes[i] = sdui.WithInset(sdui.VStack(nodes[i]), sdui.InsetIcon)
	}
	return nodes
}

func (v resultView) nodes() []sdui.Node {
	var out []sdui.Node
	if w := v.Result.Words; w != nil {
		out = append(out, sdui.StyledText(w.Changed, sdui.StyleLead))
		if facts := v.facts(true); len(facts) > 0 {
			out = append(out, factsRow(facts))
		}
		return append(out, wordsBlock(w))
	}
	if n, ok := v.changes(); ok {
		out = append(out, n)
	}
	if v.Quote != "" {
		out = append(out, v.quote())
	}
	return out
}

func (v resultView) shots() (sdui.Node, bool) {
	if v.Result.Words == nil || len(v.Result.Words.Shots) == 0 {
		return sdui.Node{}, false
	}
	return sdui.Shots(v.id("shots"), v.Session, v.Result.Words.Shots), true
}

func (v resultView) earlier() (sdui.Node, bool) {
	var landed []transcript.ShownLanding
	for _, r := range slices.Backward(v.Earlier) {
		landed = append(landed, r.Landings...)
	}
	if len(landed) == 0 {
		return sdui.Node{}, false
	}
	title := sdui.StyledText(earlierTitle, sdui.StyleSecondary)
	if v.Phone {
		title = sdui.MutedText(earlierTitle)
	}
	rows := []sdui.Node{title}
	for _, l := range landed[:min(len(landed), earlierShown)] {
		rows = append(rows, sdui.WithGap(sdui.WithLabelled(sdui.HStack(v.earlierLabel(l), sdui.WithLines(sdui.StyledText(landedSubject(l), sdui.StyleSecondary), subjectLines))), gapRow))
	}
	if n := len(landed) - earlierShown; n > 0 {
		rows = append(rows, sdui.MutedText(strconv.Itoa(n)+" more"))
	}
	return sdui.WithGap(sdui.VStack(rows...), gapFact), true
}

func (v resultView) subjectLines() int {
	if v.Phone {
		return phoneLines
	}
	return subjectLines
}

func (v resultView) id(name string) string {
	return v.Session + "/" + resultPrefix + strconv.Itoa(v.Result.Turn) + "/" + name
}

func (v resultView) changes() (sdui.Node, bool) {
	r := v.Result
	rest := v.facts(false)
	switch {
	case len(r.Landings) == 1 && landedSubject(r.Landings[0]) != "":
		place := sdui.WithGap(sdui.WithLabelled(sdui.HStack(factNode(landedFact(r.Landings[0])), sdui.WithLines(sdui.StyledText(landedSubject(r.Landings[0]), sdui.StyleLead), v.subjectLines()))), gapRow)
		return sdui.WithGap(sdui.VStack(place, sdui.WithInset(factsRow(rest), sdui.InsetIcon)), gapFact), true
	case len(r.Landings) > 1:
		rows := []sdui.Node{factNode(landingsFact(r.Landings))}
		shown := r.Landings
		if !v.More {
			shown = shown[:min(len(shown), landingsShown)]
		}
		var subjects []sdui.Node
		for _, l := range shown {
			if s := landedSubject(l); s != "" {
				subjects = append(subjects, sdui.WithLines(sdui.StyledText(s, sdui.StyleLead), v.subjectLines()))
			}
		}
		if n := len(r.Landings) - len(shown); n > 0 && len(subjects) > 0 {
			subjects = append(subjects, ghost(v.id("more"), strconv.Itoa(n)+" more", "chevron.right", actResultMore))
		}
		if len(subjects) > 0 {
			rows = append(rows, sdui.WithInset(sdui.WithGap(sdui.VStack(subjects...), gapFact), sdui.InsetIcon))
		}
		return sdui.WithGap(sdui.VStack(append(rows, sdui.WithInset(factsRow(rest), sdui.InsetIcon))...), gapFact), true
	}
	all := v.facts(true)
	return factsRow(all), len(all) > 0
}

func (v resultView) facts(place bool) []fact {
	r := v.Result
	var out []fact
	if place {
		switch len(r.Landings) {
		case 0:
		case 1:
			out = append(out, landedFact(r.Landings[0]))
		default:
			out = append(out, landingsFact(r.Landings))
		}
	}
	switch {
	case r.Branch != nil:
		out = append(out, v.branchFact(r.Branch))
	case len(r.Landings) == 0 && r.Edited > 0:
		out = append(out, fact{icon: editedIcon, text: "At least " + plural(r.Edited, "1 file", strconv.Itoa(r.Edited)+" files") + " edited · no branch, no landing"})
	}
	if n := len(r.Files); n > 0 {
		added, removed := 0, 0
		for _, f := range r.Files {
			added, removed = added+f.Added, removed+f.Removed
		}
		out = append(out, fact{text: plural(n, "1 file", strconv.Itoa(n)+" files"), detail: "+" + strconv.Itoa(added) + " −" + strconv.Itoa(removed)})
	}
	if len(r.Landings) > 0 || r.Branch != nil || r.Edited > 0 {
		out = append(out, v.testsFact())
	}
	if r.UI && (r.Words == nil || len(r.Words.Shots) == 0) {
		out = append(out, fact{icon: missingIcon, text: noScreenshots})
	}
	return out
}

func (v resultView) branchFact(b *transcript.BranchWork) fact {
	name := " · " + b.Name
	if v.Gate {
		name = ""
	}
	switch b.Main {
	case transcript.MainYes:
		return fact{icon: landedIcon, tone: "success", text: "In main now" + name}
	case transcript.MainGone:
		return fact{icon: branchIcon, text: "Branch is gone, Clubmate did not land it" + name, strong: true}
	}
	return fact{icon: branchIcon, text: "Not in main yet" + name, strong: true}
}

func (v resultView) testsFact() fact {
	t := v.Result.Tests
	switch t.State {
	case transcript.TestsPassed:
		return fact{icon: passedIcon, tone: "success", text: strings.Join(nonEmpty("Land tests passed", t.Note), " · ")}
	case transcript.TestsFailed:
		return fact{icon: failedIcon, tone: "danger", text: "Land tests failed"}
	case transcript.TestsPartly:
		return fact{icon: missingIcon, text: "Land tests passed for " + plural(t.Passed, "1 landing", strconv.Itoa(t.Passed)+" landings") + ", not run for " + strconv.Itoa(t.Missing)}
	case transcript.TestsNone:
		return fact{icon: missingIcon, text: "No land tests in this repo"}
	}
	switch {
	case v.Gate:
		return fact{icon: missingIcon, text: gateTestsText}
	case t.State == transcript.TestsStale:
		return fact{icon: missingIcon, text: "Land tests not run since the last change · passed before it"}
	}
	return fact{icon: missingIcon, text: "Land tests not run in Clubmate"}
}

func (v resultView) quote() sdui.Node {
	rows := []sdui.Node{sdui.StyledText(quoteTitle, sdui.StyleCaption), sdui.Markdown(v.Quote)}
	if v.Rest {
		rows = append(rows, ghost(v.id("rest"), restInside, "chevron.right", actResultShow))
	}
	return sdui.WithInset(sdui.WithGap(sdui.VStack(rows...), gapFact), sdui.InsetQuote)
}

func landedFact(l transcript.ShownLanding) fact {
	f := fact{icon: landedIcon, tone: "success", text: "In " + l.Into + " " + shortSHA(l.Commit)}
	switch {
	case l.Default:
	case l.Main == transcript.MainYes:
		f.text += " · in main now"
	case l.Main == transcript.MainNo:
		f.text += " · not in main yet"
		f.tone, f.strong = "", true
	default:
		f.tone = ""
	}
	return f
}

func landedSubject(l transcript.ShownLanding) string {
	if l.Fact == nil {
		return ""
	}
	return plainSubject(l.Fact.Subject)
}

func landingsFact(landings []transcript.ShownLanding) fact {
	var into []string
	count := map[string]int{}
	open := false
	for _, l := range landings {
		into = appendNew(into, l.Into)
		count[l.Into]++
		open = open || !l.Default && l.Main != transcript.MainYes
	}
	f := fact{icon: landedIcon, tone: "success"}
	if open && len(into) == 1 {
		f.tone = ""
	}
	parts := make([]string, 0, len(into))
	for i, name := range into {
		if i == 0 {
			parts = append(parts, plural(count[name], "1 landing", strconv.Itoa(count[name])+" landings")+" in "+name)
			continue
		}
		parts = append(parts, strconv.Itoa(count[name])+" in "+name)
	}
	f.text = strings.Join(parts, ", ")
	return f
}

func wordsBlock(w *transcript.Words) sdui.Node {
	check := sdui.MutedText(namedNothing)
	if len(w.Check) > 0 {
		check = itemsBlock(w.Check, func(i int) string { return strconv.Itoa(i + 1) })
	}
	rows := []sdui.Node{labelled(sdui.StrongText(checkTitle), check)}
	if len(w.NotDone) > 0 {
		rows = append(rows, labelled(sdui.MutedText(notDoneTitle), itemsBlock(w.NotDone, func(int) string { return "–" })))
	}
	return sdui.WithGap(sdui.VStack(rows...), gapRow)
}

func itemsBlock(items []string, mark func(int) string) sdui.Node {
	rows := make([]sdui.Node, 0, len(items))
	for i, item := range items {
		rows = append(rows, sdui.WithGap(sdui.WithLabelled(sdui.HStack(sdui.MutedText(mark(i)), sdui.Text(item))), gapFact))
	}
	return sdui.WithGap(sdui.VStack(rows...), gapTight)
}

func labelled(label, content sdui.Node) sdui.Node {
	return sdui.WithGap(sdui.WithLabelled(sdui.HStack(label, content)), gapLabel)
}

func factsRow(facts []fact) sdui.Node {
	nodes := make([]sdui.Node, 0, len(facts))
	for _, f := range facts {
		nodes = append(nodes, factNode(f))
	}
	return sdui.WithGap(sdui.WithWrap(sdui.HStack(nodes...)), gapFacts)
}

func factNode(f fact) sdui.Node {
	var nodes []sdui.Node
	if f.icon != "" {
		icon := sdui.Icon(f.icon)
		if f.tone != "" {
			icon = sdui.WithTone(icon, f.tone)
		}
		nodes = append(nodes, icon)
	}
	text := sdui.StyledText(f.text, sdui.StyleSecondary)
	switch {
	case f.tone == "danger":
		text = sdui.WithTone(sdui.Text(f.text), f.tone)
	case f.strong:
		text = sdui.Text(f.text)
	}
	nodes = append(nodes, text)
	if f.detail != "" {
		nodes = append(nodes, sdui.MutedText(f.detail))
	}
	return sdui.WithGap(sdui.HStack(nodes...), gapFact)
}

func ghost(id, label, icon, action string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(id, label, icon), action), "ghost")
}

func plainSubject(subject string) string {
	subject = conventionalRe.ReplaceAllString(subject, "")
	subject, _, _ = strings.Cut(subject, " — ")
	r, n := utf8.DecodeRuneInString(subject)
	if n == 0 {
		return ""
	}
	return string(unicode.ToUpper(r)) + subject[n:]
}

func shortSHA(commit string) string {
	return commit[:min(len(commit), shortCommit)]
}

func quoteOf(text string) (string, bool) {
	text = strings.TrimSpace(text)
	if utf8.RuneCountInString(text) <= quoteRunes {
		return text, false
	}
	var kept []string
	size := 0
	for _, p := range paragraphs(text) {
		n := utf8.RuneCountInString(p) + 2
		if size+n > quoteRunes+2 {
			break
		}
		kept, size = append(kept, p), size+n
	}
	for len(kept) > 1 && introduces(kept[len(kept)-1]) {
		kept = kept[:len(kept)-1]
	}
	if len(kept) > 0 {
		return strings.Join(kept, "\n\n"), true
	}
	head := string([]rune(text)[:quoteRunes])
	if i := strings.LastIndexAny(head, " \n"); i > 0 {
		head = head[:i]
	}
	return strings.TrimRight(head, " \n") + "…", true
}

func introduces(paragraph string) bool {
	return strings.HasPrefix(paragraph, "#") || strings.HasSuffix(strings.TrimRight(paragraph, "*_ "), ":")
}

func paragraphs(text string) []string {
	var out []string
	var open []string
	fenced := false
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
		}
		if strings.TrimSpace(line) == "" && !fenced {
			if len(open) > 0 {
				out, open = append(out, strings.Join(open, "\n")), nil
			}
			continue
		}
		open = append(open, line)
	}
	if len(open) > 0 {
		out = append(out, strings.Join(open, "\n"))
	}
	return out
}

func lastWords(entries []*entry, turn int) string {
	for _, en := range slices.Backward(entries) {
		if en.Kind == entryAgent && en.Turn <= turn && strings.TrimSpace(en.Text) != "" {
			return en.Text
		}
	}
	return ""
}
