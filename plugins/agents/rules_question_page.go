package main

import (
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"

	"clubmate/plugins/agents/internal/asking"
	"clubmate/plugins/agents/internal/docthreads"
)

const (
	inputTouch    = "touch"
	passageOnMac  = "Answer on your Mac."
	passageOldMac = "No reply field there? Update Clubmate on this Mac."

	askFormTitle    = "Ask a person"
	askFormNode     = "ask"
	askFormText     = "text"
	askFormLines    = 4
	askFormNobody   = "No one available"
	askFormWhole    = "Whole document"
	askFormNoDoc    = "No document attached"
	askFormQuote    = "'{0} sees only this quote.'"
	askFormQuestion = "'{0} sees only your question.'"
	askFormReads    = "'{0} can read it until they answer or you take the question back.'"

	stateAskTo     = "to"
	stateAskName   = "toName"
	stateAskHandle = "toHandle"
	stateAskPick   = "picking"
	stateAskDoc    = "withDoc"

	questionAdvice  = "Your answer is advice. It approves nothing."
	questionDocGone = "The document is no longer available."
	questionQuoted  = "Quoted message"
	questionIconDoc = "doc.text"
)

func setAll(sets ...any) sdui.Action {
	steps := make([]sdui.Action, 0, len(sets)/2)
	for i := 0; i < len(sets); i += 2 {
		steps = append(steps, sdui.Action{Do: sdui.DoSet, State: sets[i].(string), Value: sets[i+1]})
	}
	return sdui.Seq(steps...)
}

func bound(n sdui.Node, prop, expr string) sdui.Node {
	n.Bind = map[string]sdui.Expr{prop: sdui.Expr(expr)}
	return n
}

func quoted(text string) sdui.Node {
	return sdui.WithInset(sdui.VStack(sdui.Text(text)), sdui.InsetQuote)
}

// screen is the form. Whom the person picked and what they typed stays in the client until it is sent.
func (s askSource) screen() sdui.Screen {
	to := func(field, def string) sdui.StateDef { return sdui.StateDef{Type: field, Default: def} }
	state := map[string]sdui.StateDef{
		stateAskTo: to("string", ""), stateAskName: to("string", ""), stateAskHandle: to("string", ""),
		stateAskPick: {Type: "bool", Default: len(s.People) != 1}, stateAskDoc: {Type: "bool", Default: s.Doc != ""},
	}
	if len(s.People) == 1 {
		only := personItem(s.People[0].ID, s.People[0].Name, s.People[0].Handle, "")
		state[stateAskTo], state[stateAskName], state[stateAskHandle] = to("string", only.ID), to("string", only.Label), to("string", only.Detail)
	}
	rows := []sdui.Node{backlogapi.FormTitle("person", askFormTitle), sdui.WithLines(sdui.MutedText(s.Title), 1)}
	rows = append(rows, s.addressee()...)
	if s.Quote != "" {
		rows = append(rows, quoted(s.Quote))
	}
	rows = append(rows, s.document()...)
	rows = append(rows, sdui.WithLimit(sdui.WithLines(sdui.WithFieldLabel(sdui.TextField(askFormText, "", "Your question"), "Question"), askFormLines), asking.MaxText))
	foot := backlogapi.Footer(askFormNode, agentsapi.AskSend, sdui.VariantPrimary)
	foot.Children[1] = bound(sdui.WithShortcut(foot.Children[1], flowSendKey), "disabled", stateAskTo+" == ''")
	send := sdui.Event(actQuestionSend)
	send.Offline, send.Title, send.Cant = sdui.OfflineRefuse, askFormTitle, "send this question"
	send.Value = map[string]any{stateAskTo: sdui.X(stateAskTo), stateAskDoc: sdui.X(stateAskDoc)}
	form := sdui.WithNeedsAny(sdui.Form(askFormNode, append(rows, foot)...), []string{askFormText})
	return sdui.Screen{Tree: sdui.WithOn(form, sdui.OnSubmit, send), State: state, Meta: sdui.ScreenMeta{Title: askFormTitle}}
}

func personItem(id, name, handle, about string) sdui.Item {
	item := sdui.Item{ID: id, Label: name, Detail: "@" + handle, Caption: about, Icon: "person"}
	if name == "" {
		item.Label, item.Detail = item.Detail, ""
	}
	return item
}

func (s askSource) addressee() []sdui.Node {
	if len(s.People) == 0 {
		return []sdui.Node{sdui.MutedText(askFormNobody)}
	}
	items := make([]sdui.Item, 0, len(s.People))
	for _, m := range s.People {
		items = append(items, personItem(m.ID, m.Name, m.Handle, m.About))
	}
	change := sdui.WithOn(sdui.WithVariant(sdui.Button(askFormNode+"/change", "Change", ""), sdui.VariantGhost), sdui.OnTap, setAll(stateAskPick, true))
	picked := sdui.WithGap(sdui.HStack(sdui.StyledText("To", sdui.StyleCaption), bound(sdui.StrongText(""), "text", stateAskName), bound(sdui.WithTone(sdui.Text(""), "accent"), "text", stateAskHandle), sdui.Spacer(), change), askIconGap)
	list := sdui.List(askFormNode+"/people", items, "").WithFilter("Find a person", 2)
	list = sdui.WithOn(list, sdui.OnSelect, setAll(stateAskTo, sdui.X("item.id"), stateAskName, sdui.X("item.label"), stateAskHandle, sdui.X("coalesce(item.detail, '')"), stateAskPick, false))
	return []sdui.Node{showIf(picked, "!"+stateAskPick), showIf(list, stateAskPick)}
}

// document says what else the person gets. Remove takes the document away and leaves the quote.
func (s askSource) document() []sdui.Node {
	sees := func(words, when string) sdui.Node {
		return showIf(bound(sdui.MutedText(""), "text", "format("+words+", "+stateAskName+")"), stateAskTo+" != ''"+when)
	}
	only := askFormQuote
	if s.Quote == "" {
		only = askFormQuestion
	}
	if s.Doc == "" {
		return []sdui.Node{sees(only, ""), showIf(sdui.MutedText(askFormNoDoc), stateAskTo+" == ''")}
	}
	drop := sdui.WithOn(sdui.WithVariant(sdui.Button(askFormNode+"/drop", "Remove", ""), sdui.VariantSecondary), sdui.OnTap, setAll(stateAskDoc, false))
	row := sdui.WithGap(sdui.HStack(sdui.Icon(questionIconDoc), sdui.VStack(sdui.WithLines(sdui.StrongText(s.DocTitle), 1), sdui.MutedText(askFormWhole)), sdui.Spacer(), drop), askIconGap)
	return []sdui.Node{
		showIf(row, stateAskDoc), sees(askFormReads, " && "+stateAskDoc),
		sees(only, " && !"+stateAskDoc), showIf(sdui.MutedText(askFormNoDoc), stateAskTo+" == '' && !"+stateAskDoc),
	}
}

// questionPage is one question on the screen of the person who was asked, or of the one who asked.
type questionPage struct {
	agentsapi.Question
	// Asked has the words of a question of a thread, which keeps them itself.
	Asked     docthreads.Asked
	Reader    string
	Name      string
	Asker     string
	Place     askPlace
	Workspace string
	Now       time.Time
}

func answerField(question string) string { return question + "/answer" }

func (v questionPage) asked() bool { return v.Reader == v.To }

func (v questionPage) crumb() string {
	words := v.Place.words()
	switch {
	case v.Place.Card.Number != 0:
		return words
	case v.Place.Session != "":
		return words + placeSeparator + v.Workspace
	case v.Quote != "" && v.Doc == "":
		words = questionQuoted
	}
	return strings.Join(nonEmpty(v.Workspace, words), placeSeparator)
}

func (v questionPage) button(action, label, variant string) sdui.Node {
	return sdui.WithVariant(sdui.WithAction(sdui.Button(v.ID+"/"+action, label, ""), action), variant)
}

func (v questionPage) tree() sdui.Node {
	if v.InThread() {
		mac, phone := v.threadPage(sdui.InputPointer), v.threadPage(inputTouch)
		return sdui.Form(v.ID, mac, phone)
	}
	head := sdui.DecisionProps{Page: true, Key: v.ID + "/" + v.State, Title: flowTitle, Back: flowBackWord, Crumb: v.crumb()}
	if v.Place.target(v.Question) != nil {
		head.Open = &sdui.DecisionLink{ID: v.ID + flowPageNode, Label: "Open", Action: actQuestionOpen, Key: flowOpenKey}
	}
	var body, actions []sdui.Node
	switch {
	case v.Open() && v.asked():
		head.Place, head.Icon, head.Tone, head.Heading, head.Typing = agentsapi.AskedTitle(v.Asker), flowIconAsk, toneWarning, v.Text, true
		head.Later = &sdui.DecisionLink{ID: v.ID + flowPageNode, Label: "Later", Action: actQuestionLater, Key: flowLaterKey}
		body = v.shown()
		head.NeedsAny = []string{answerField(v.ID)}
		send := sdui.WithForm(sdui.WithSending(sdui.WithShortcut(v.button(actQuestionSend, agentsapi.AskSend, sdui.VariantPrimary), flowSendKey), "Sending"))
		actions = []sdui.Node{flowForm(
			sdui.WithLimit(sdui.WithLines(sdui.TextField(answerField(v.ID), "", agentsapi.AskAnswer), flowNoteLines), asking.MaxAnswer),
			sdui.MutedText(questionAdvice), send)}
	case v.Open():
		head.Place, head.Icon, head.Heading = agentsapi.PersonLine(v.Question, v.Now), flowIconLater, v.Text
		body = v.shown()
		actions = []sdui.Node{v.button(actQuestionBack, agentsapi.PersonTakeBack, sdui.VariantSecondary)}
	default:
		head.Place, head.Icon, head.Crumb = head.Crumb, flowIconDone, ""
		head.Heading = agentsapi.PersonEnd(v.Question, v.Reader, v.Name, v.Asker, v.Now)
		body = v.ended()
		if v.Unread && !v.asked() {
			next := v.button(actQuestionNext, agentsapi.AskNext, sdui.VariantPrimary)
			head.Enter, actions = next.ID, []sdui.Node{sdui.WithHint(next, flowNextKey)}
		}
	}
	form := sdui.WithAction(sdui.Form(v.ID, sdui.Decision(v.ID+flowPageNode, head, sdui.VStack(body...), sdui.HStack(actions...), sdui.HStack())), actQuestionSend)
	if len(head.NeedsAny) > 0 {
		// The Mac reads it on the form, the phone on the decision.
		form = sdui.WithNeedsAny(form, head.NeedsAny)
	}
	return form
}

// threadPage is a question of a thread. Its answer is given beside the passage, which only a Mac shows.
func (v questionPage) threadPage(input string) sdui.Node {
	id := v.ID + flowPageNode
	if input == inputTouch {
		id += "/" + input
	}
	head := sdui.DecisionProps{Page: true, Key: v.ID + "/" + v.State, Title: flowTitle, Back: flowBackWord, Crumb: strings.Join(nonEmpty(v.Workspace, askPlace{Doc: v.Asked.File}.words()), placeSeparator), Place: agentsapi.AskedTitle(v.Asker), Icon: flowIconDone, Heading: v.Asked.Text}
	if v.Asked.Waits {
		head.Icon, head.Tone = flowIconAsk, toneWarning
		head.Later = &sdui.DecisionLink{ID: v.ID + flowPageNode, Label: "Later", Action: actQuestionLater, Key: flowLaterKey}
	}
	actions := []sdui.Node{}
	if input == inputTouch {
		actions = append(actions, sdui.MutedText(passageOnMac))
	} else {
		head.Open = &sdui.DecisionLink{ID: v.ID + flowPageNode, Label: "Open", Action: actQuestionOpen, Key: flowOpenKey}
		if v.Asked.Waits {
			actions = append(actions, sdui.MutedText(passageOldMac))
		}
	}
	n := sdui.Decision(id, head, sdui.VStack(quoted(v.Asked.Passage)), sdui.HStack(actions...), sdui.HStack())
	n.When = &sdui.When{Input: input}
	return n
}

// shown is the quote and the row that opens the one document of the question.
func (v questionPage) shown() []sdui.Node {
	var out []sdui.Node
	if v.Quote != "" {
		out = append(out, quoted(v.Quote))
	}
	if v.Doc != "" {
		row := sdui.WithAction(sdui.Button(v.ID+"/"+actOpenDoc, askPlace{Doc: v.Doc}.words(), questionIconDoc), actOpenDoc)
		out = append(out, sdui.VStack(sdui.WithFill(sdui.WithDetail(row, agentsapi.PersonAccess(v.Question, v.Reader)))))
	}
	return out
}

// ended keeps the words of the question and no way to the document.
func (v questionPage) ended() []sdui.Node {
	out := []sdui.Node{sdui.MutedText(v.Text)}
	if v.Quote != "" {
		out = append(out, quoted(v.Quote))
	}
	if v.Answers() {
		out = append(out, sdui.Text(v.Answer))
	}
	if v.Doc != "" && v.asked() {
		out = append(out, sdui.MutedText(questionDocGone))
	}
	return out
}

// target is the page of the place, when this person may read it.
func (p askPlace) target(q agentsapi.Question) *sdui.NavTarget {
	switch {
	case p.Card.Number != 0:
		return &sdui.NavTarget{Route: cmdid.FactoryCard, Params: sdui.Params{"card": q.About.Card}}
	case p.Session != "":
		return &sdui.NavTarget{Route: routeSession, Params: sdui.Params{paramSession: q.About.Session}}
	case p.Reads && q.About.Card == "" && q.About.Doc != "":
		return &sdui.NavTarget{Route: "docs.doc", Params: sdui.Params{"path": q.About.Doc}}
	}
	return nil
}
