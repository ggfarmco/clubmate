package main

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/sdui"
)

const (
	actOpenSend    = "openSend"
	actOpenSendAll = "openSendAll"
	actOpenLater   = "openLater"
	actOpenBacklog = "openBacklog"
	actOpenNoAll   = "openNoAll"
	actOpenKey     = "openKey"
	actOpenConvert = "openConvert"
	actOpenSession = "openSession"
	actOpenReveal  = "openReveal"

	openQueueNode = "openQueue"
	openKeysNode  = "keys"
	openBadgeNode = "badge"

	openQueueTitle = "Open"
	openTitle      = "Open after this turn"
	openNote       = "Answer any time. Nothing is waiting."
	openSendNote   = "Send starts a turn with your answers"
	openNightNote  = "Undo happens at once, with no turn"
	openBacklogKey = "b"
	openAsideKey   = "a"
	openAsideHints = "1–4 pick · A ask aside · L later · ⌘↩ send"
	nextHeader     = "Next"
	nextQuestion   = "Tick what you want me to do"
	nextNote       = "any, or none"
	openIcon       = "checkmark.circle"
	openGap        = 8
	openTone       = "warning"
	mayAskDetail   = "may have left a question"
	mayAskNote     = "Its last message may have left a question."
	mayAskIcon     = "questionmark.circle"
	convertLabel   = "Turn into items"
	queueHints     = "j/k item · 1–4 pick · x tick · o other · L later · B backlog · ⌫ no · ⌘↩ send all answered · ↩ open session"
	noneOpen       = "Nothing open"
	withAnswers    = " with your answers"

	closedFromMessage = "%s closed from your message: %s"
)

var (
	openSessionKeys = []string{"j", "k", "up", "down", "1", "2", "3", "4", "x", "o", openAsideKey, "l", openBacklogKey, "delete", "shift+delete", "cmd+return"}
	openQueueKeys   = append(slices.Clone(openSessionKeys), "return")
)

type openCardData struct {
	Returned []sdui.Returned
	Items    []openItem
	Resolved []openItem
	Numbers  map[string]int
	Overflow []int
	Later    bool
	Entry    string
	Entries  []string
	Turn     int
	Night    bool
	Agent    string
	Asides   optionAsides
}

type openQueueCard struct {
	Rec    record
	Branch string
	Data   openCardData
}

type openQueueScreen struct {
	Cards []openQueueCard
	Now   time.Time
}

func (s *session) openCard() openCardData {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	data := openCardData{Returned: returnedFields(s.rec, openFormNode(s.rec.ID)), Numbers: map[string]int{}, Night: s.rec.Night != "", Agent: agentLabel(s.rec.Agent)}
	numbers := openNumbers(s.opens)
	for _, en := range s.opens {
		held := numbers[en]
		if held == nil {
			continue
		}
		data.Entry, data.Turn, data.Later = en.ID, en.Turn, en.Later
		data.Entries = append(data.Entries, en.ID)
		data.Overflow = append(data.Overflow, en.Overflow...)
		for i, it := range en.Items {
			data.Numbers[it.ID] = held[i]
			switch it.State {
			case itemOpen:
				data.Items = append(data.Items, it)
			case itemHanded:
			default:
				data.Resolved = append(data.Resolved, it)
			}
		}
	}
	return data
}

func openEntryNode(sc screen, en *entry) (sdui.Node, bool) {
	rec := sc.View.Session
	switch {
	case en.ID == sc.Open.Entry && rec.Status == statusWaiting:
		line := resolvedLine(sc.Open.Resolved, sc.Open.Agent)
		return sdui.MutedText(line), line != ""
	case en.ID == sc.Open.Entry && sc.Open.Later:
		state := openStateName(rec.ID)
		return sdui.VStack(showIf(openFolded(rec, sc.Open), "!"+state), showIf(openCard(rec.ID, rec.OpenCount, sc.Open), state)), true
	case en.ID == sc.Open.Entry:
		return openCard(rec.ID, rec.OpenCount, sc.Open), true
	case hasOpen(en):
		return sdui.Node{}, false
	}
	return sdui.MutedText(en.Line), en.Line != ""
}

func openBadge(count int) sdui.HeaderBadge {
	return sdui.HeaderBadge{Text: openLabel(count), Tone: openTone, Outline: true}
}

func headerOpenBadge(rec record) sdui.HeaderBadge {
	badge := openBadge(rec.OpenCount)
	if rec.Status != statusWaiting {
		badge.ID, badge.Action = openFormNode(rec.ID)+"/"+openBadgeNode, actOpenReveal
	}
	return badge
}

func openKeysID(sid string) string {
	return openFormNode(sid) + "/" + openKeysNode
}

func openLabel(count int) string {
	return strconv.Itoa(count) + " open"
}

func openCountNode(count int) sdui.Node {
	return sdui.WithOutline(sdui.Badge(openLabel(count), openTone))
}

func openGlyph() sdui.Node {
	return sdui.WithTone(sdui.Icon(openIcon), "success")
}

func openStateName(sid string) string { return "open" + flowHash(sid) }

func openFolded(rec record, data openCardData) sdui.Node {
	show := sdui.WithVariant(onTap(sdui.Button(rec.ID+"/"+openNode+"/show", "Show", ""), setState(openStateName(rec.ID), true)), "ghost")
	return sdui.HStack(openGlyph(), sdui.MutedText("Later"), openCountNode(rec.OpenCount), sdui.MutedText(openSplit(data.Items)), sdui.Spacer(), show)
}

func openSplit(items []openItem) string {
	offers := len(offerItems(items))
	switch decisions := len(items) - offers; {
	case decisions == 0:
		return counted(offers, "offer")
	case offers == 0:
		return counted(decisions, "decision")
	default:
		return counted(decisions, "decision") + " · " + counted(offers, "offer")
	}
}

func counted(n int, word string) string {
	return strconv.Itoa(n) + " " + plural(n, word, word+"s")
}

func openCard(sid string, count int, data openCardData) sdui.Node {
	head := sdui.WithGap(sdui.HStack(openGlyph(), sdui.StrongText(openTitle), openCountNode(count), sdui.Spacer(), sdui.MutedText(openSplit(data.Items))), openGap)
	rows := openRows(sid, data)
	if line := resolvedLine(data.Resolved, data.Agent); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	if line := overflowLine(data.Overflow); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	rows = append(rows, openFooter(sid, data))
	form := sdui.Form(openFormNode(sid), sdui.MutedText(openNote), sdui.WithRows(askingCard("", "", head, rows...)))
	keys := openSessionKeys
	if data.Night {
		keys = slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return key == openBacklogKey })
	}
	form = sdui.GiveBack(form, data.Returned)
	n := sdui.WithAction(sdui.Keys(openKeysID(sid), keys, form), actOpenKey)
	if data.Asides.ask {
		n = sdui.WithHints(n, openAsideHints)
	}
	return n
}

func openRows(sid string, data openCardData) []sdui.Node {
	var rows []sdui.Node
	for _, it := range data.Items {
		if it.Kind != itemOffer {
			rows = append(rows, decisionChoice(sid, it, data.Numbers[it.ID], data.Asides))
		}
	}
	if offers := offerItems(data.Items); len(offers) > 0 {
		rows = append(rows, offersChoice(sid, offers, data.Numbers[offers[0].ID], len(rows) == 0))
	}
	return rows
}

func decisionChoice(sid string, it openItem, number int, asides optionAsides) sdui.Node {
	style := "radio"
	if it.MultiSelect {
		style = "check"
	}
	options := make([]sdui.ChoiceOption, 0, len(it.Options))
	for i, o := range it.Options {
		options = append(options, sdui.ChoiceOption{Value: o.Label, Label: o.Label, Description: o.Description, Hint: strconv.Itoa(i + 1)})
	}
	other := &sdui.ChoiceOther{ID: openOtherID(sid, it.ID), Label: formLabels.Other, Placeholder: formLabels.Answer, Hint: "o"}
	p := sdui.ChoiceProps{
		Style: style, Title: it.Header, Text: it.Question, Quote: it.Quote, Number: number,
		Options: options, Other: other,
	}
	asides.apply(&p, func(value string) string { return openAsideMark(it.ID, value) })
	return sdui.Choice(openItemNode(sid, it.ID), p)
}

func offersChoice(sid string, offers []openItem, number int, first bool) sdui.Node {
	options := make([]sdui.ChoiceOption, 0, len(offers))

	for i, it := range offers {
		options = append(options, sdui.ChoiceOption{Value: it.ID, Label: it.Label, Description: it.Description, Hint: strconv.Itoa(i + 1)})

	}
	return sdui.Choice(openItemNode(sid, openNextNode), sdui.ChoiceProps{
		Style: "check", Title: nextHeader, Text: nextQuestion, Note: nextNote, Summary: counted(len(offers), "offer"), Number: number,
		Open: first, Options: options,
	})
}

func openButtons(sid string, data openCardData, backlogLabel, noLabel string) (send, later, backlog, no sdui.Node) {
	id := openFormNode(sid)
	ids := make([]string, 0, len(data.Items))
	for _, it := range data.Items {
		ids = append(ids, it.ID)
	}
	button := func(part, label, action, key string) sdui.Node {
		event := sdui.Event(action)
		event.Value = map[string]any{"items": ids}
		return sdui.WithHint(sdui.WithVariant(onTap(sdui.Button(id+part, label, ""), event), sdui.VariantGhost), key)
	}
	send = sdui.WithHint(sdui.WithVariant(sdui.WithForm(sdui.WithAction(sdui.Button(id+"/send", "Send answers", ""), actOpenSend)), sdui.VariantPrimary), flowSendKey)
	return send, button("/later", "Later", actOpenLater, "l"), button("/backlog", backlogLabel, actOpenBacklog, openBacklogKey), button("/no", noLabel, actOpenNoAll, "shift+delete")
}

func openFooter(sid string, data openCardData) sdui.Node {
	send, later, backlog, no := openButtons(sid, data, "To backlog", "No to all")
	send = sdui.WithHelp(send, openSendNote)
	if data.Night {
		return sdui.WithGap(sdui.HStack(send, later, no, sdui.Spacer(), sdui.MutedText(openNightNote)), openGap)
	}
	return sdui.WithGap(sdui.HStack(send, later, backlog, no), openGap)
}

func overflowLine(tasks []int) string {
	if len(tasks) == 0 {
		return ""
	}
	return fmt.Sprintf("+%d more went to the backlog: %s", len(tasks), taskRefs(tasks))
}

func resolvedLine(items []openItem, agent string) string {
	var answers, told, no []string
	var offers []string
	var tasks []int
	for _, it := range items {
		switch {
		case it.State == itemAnswered && it.FromMessage:
			told = append(told, it.title()+answerArrow+it.Answer)
		case it.State == itemAnswered && it.Kind == itemOffer:
			offers = append(offers, it.Label)
		case it.State == itemAnswered:
			answers = append(answers, it.Header+answerArrow+it.Answer)
		case it.State == itemNo:
			no = append(no, it.title())
		case it.State == itemBacklog:
			tasks = append(tasks, it.Task)
		}
	}
	if len(offers) > 0 {
		answers = append(answers, doPrefix+strings.Join(offers, ", "))
	}
	parts := nonEmpty(strings.Join(answers, "; "))
	if len(told) > 0 {
		parts = append(parts, fmt.Sprintf(closedFromMessage, agent, strings.Join(told, "; ")))
	}
	if len(no) > 0 {
		parts = append(parts, "no: "+strings.Join(no, ", "))
	}
	if len(tasks) > 0 {
		parts = append(parts, "to backlog: "+taskRefs(tasks))
	}
	return strings.Join(parts, " · ")
}

func (q openQueueScreen) counts() (items, sessions int) {
	for _, c := range q.Cards {
		if c.Rec.OpenCount > 0 {
			items += c.Rec.OpenCount
			sessions++
		}
	}
	return items, sessions
}

func (q openQueueScreen) title() string {
	items, sessions := q.counts()
	if items == 0 {
		return openQueueTitle
	}
	return openQueueTitle + " · " + counted(items, "item") + " in " + counted(sessions, "session")
}

func openQueueView(q openQueueScreen) sdui.Node {
	if len(q.Cards) == 0 {
		return sdui.EmptyState(noneOpen, sdui.EmptyProps{})
	}
	var send []sdui.Node
	if items, _ := q.counts(); items > 0 {
		send = append(send, sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(openQueueNode+"/send", "Send answers", ""), actOpenSendAll), "primary"), "cmd+return"))
	}
	cards := make([]sdui.Node, 0, len(q.Cards)+1)
	for _, c := range q.Cards {
		cards = append(cards, queueCard(c, q.Now))
	}
	hints := sdui.MutedText(queueHints)
	hints.When = &sdui.When{Input: "pointer"}
	cards = append(cards, hints)
	body := sdui.VStack(sdui.WithInline(sdui.Header(q.title(), sdui.HeaderProps{}, send...)), sdui.Scroll(sdui.VStack(cards...)))
	keys := openQueueKeys
	n := sdui.WithAction(sdui.Keys(openQueueNode, keys, body), actOpenKey)
	return sdui.WithPaneFocus(n)
}

func queueCard(c openQueueCard, now time.Time) sdui.Node {
	sid := c.Rec.ID
	link := sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+openNode+"/session", "Open session", ""), actOpenSession), "ghost")
	where := strings.Join(nonEmpty(afkDetail(c.Rec), c.Branch, ago(c.Rec.UpdatedAt, now)), " · ")
	name := sdui.HStack(openGlyph(), sdui.StrongText(cmp.Or(c.Rec.Title, "New session")))
	var place []sdui.Node
	if c.Rec.OpenCount > 0 {
		place = append(place, openCountNode(c.Rec.OpenCount))
	}
	place = append(place, sdui.WithShort(sdui.MutedText(where), ago(c.Rec.UpdatedAt, now)), sdui.Spacer(), link)
	head := sdui.WithTwoRows(sdui.HStack(sdui.WithGap(name, openGap), sdui.WithGap(sdui.HStack(place...), openGap)))
	rows := openRows(sid, c.Data)
	if line := overflowLine(c.Data.Overflow); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	if c.Rec.OpenCount == 0 {
		convert := sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+openNode+"/convert", convertLabel, ""), actOpenConvert), "ghost")
		rows = append(rows, sdui.WithTwoRows(sdui.HStack(sdui.WithGap(sdui.HStack(sdui.Icon(mayAskIcon), sdui.MutedText(mayAskNote)), openGap), sdui.HStack(sdui.Spacer(), convert))))
	}
	return sdui.GiveBack(sdui.WithAccordion(sdui.Form(openFormNode(sid), sdui.WithRows(askingCard("", "", head, rows...)))), c.Data.Returned)
}
