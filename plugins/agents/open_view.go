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
	actOpenDraft   = "openDraft"
	actOpenSend    = "openSend"
	actOpenSendAll = "openSendAll"
	actOpenLater   = "openLater"
	actOpenBacklog = "openBacklog"
	actOpenNoAll   = "openNoAll"
	actOpenMove    = "openMove"
	actOpenShow    = "openShow"
	actOpenKey     = "openKey"
	actOpenConvert = "openConvert"
	actOpenSession = "openSession"
	actOpenReveal  = "openReveal"

	openQueueNode = "openQueue"
	openKeysNode  = "keys"
	openBadgeNode = "badge"

	openTitle      = "Open after this turn"
	openNote       = "answer any time; nothing waits"
	openSendNote   = "Send starts a turn with your answers"
	openSendShort  = "starts a turn"
	openNightNote  = "Undo happens at once, with no turn"
	openBacklogKey = "b"
	openAsideKey   = "a"
	openAsideHints = "1–4 pick · A ask aside · L later · ⌘↩ send"
	openArmedHints = "1–4 ask aside about · ⎋ cancel"
	nextHeader     = "Next"
	nextQuestion   = "Next — tick what you want me to do"
	nextNote       = "any, or none"
	openIcon       = "checkmark.circle"
	openGap        = 8
	queueGap       = 0
	openTone       = "warning"
	mayAskDetail   = "may have left a question"
	mayAskNote     = "Its last message may have left a question."
	mayAskIcon     = "questionmark.circle"
	convertLabel   = "Turn into items"
	queueHints     = "j/k item · 1–4 pick · x tick · o other · L later · B backlog · ⌫ no · ⌘↩ send all answered · ↩ open session"
	noneOpen       = "Nothing open"
	withAnswers    = " — your answers go with it"

	closedFromMessage = "%s closed from your message: %s"
)

var (
	openSessionKeys = []string{"j", "k", "up", "down", "1", "2", "3", "4", "x", "o", openAsideKey, "l", openBacklogKey, "delete", "shift+delete", "cmd+return"}
	openQueueKeys   = append(slices.Clone(openSessionKeys), "return")
)

type openCardData struct {
	Items    []openItem
	Resolved []openItem
	Numbers  map[string]int
	Overflow []int
	Later    bool
	Entry    string
	Turn     int
	Night    bool
	Agent    string
	Asides   optionAsides
}

type openQueueCard struct {
	Rec    record
	Branch string
	Data   openCardData
	Draft  openDraft
	Cursor string
}

type openQueueScreen struct {
	Cards []openQueueCard
	Now   time.Time
}

func (s *session) openCard() openCardData {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	data := openCardData{Numbers: map[string]int{}, Night: s.rec.Night != "", Agent: agentLabel(s.rec.Agent)}
	numbers := openNumbers(s.opens)
	for _, en := range s.opens {
		held := numbers[en]
		if held == nil {
			continue
		}
		data.Entry, data.Turn, data.Later = en.ID, en.Turn, en.Later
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
		return sdui.Node{}, false
	case en.ID == sc.Open.Entry && sc.Open.Later && !sc.Expanded[en.ID]:
		return openFolded(rec, sc.Open), true
	case en.ID == sc.Open.Entry:
		return openCard(rec.ID, rec.OpenCount, sc.Open, sc.OpenDraft), true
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

func openStrong(text string) sdui.Node {
	return sdui.Node{Type: "text", Props: map[string]any{"text": text, "style": "strong"}}
}

func openFolded(rec record, data openCardData) sdui.Node {
	show := sdui.WithVariant(sdui.WithAction(sdui.Button(rec.ID+"/"+openNode+"/show", "Show", ""), actOpenShow), "ghost")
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

func openCard(sid string, count int, data openCardData, d openDraft) sdui.Node {
	cursor := d.current(data.Items)
	head := sdui.WithGap(sdui.HStack(openGlyph(), openStrong(openTitle), openCountNode(count), sdui.WithShort(sdui.MutedText(openSplit(data.Items)+" · "+openNote), openSplit(data.Items))), openGap)
	rows := append([]sdui.Node{head}, openRows(sid, data, d, cursor)...)
	if line := resolvedLine(data.Resolved, data.Agent); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	if line := overflowLine(data.Overflow); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	rows = append(rows, openFooter(sid, d.args(sid, data.Items).picked() > 0, data.Night))
	form := sdui.WithAction(sdui.WithAutosave(sdui.Form(openFormNode(sid), sdui.WithRows(sdui.Card("", "", rows...)))), actOpenDraft)
	keys := openSessionKeys
	if data.Night {
		keys = slices.DeleteFunc(slices.Clone(keys), func(key string) bool { return key == openBacklogKey })
	}
	if d.armed {
		keys = append(slices.Clone(keys), "esc")
	}
	n := sdui.WithAction(sdui.Keys(openKeysID(sid), keys, form), actOpenKey)
	switch {
	case d.armed:
		n = sdui.WithHints(n, openArmedHints)
	case data.Asides.ask:
		n = sdui.WithHints(n, openAsideHints)
	}
	return n
}

func openRows(sid string, data openCardData, d openDraft, cursor string) []sdui.Node {
	var rows []sdui.Node
	for _, it := range data.Items {
		if it.Kind != itemOffer {
			rows = append(rows, decisionChoice(sid, it, data.Numbers[it.ID], d, cursor, data.Asides))
		}
	}
	if offers := offerItems(data.Items); len(offers) > 0 {
		rows = append(rows, offersChoice(sid, offers, data.Numbers[offers[0].ID], d, cursor))
	}
	return rows
}

func decisionChoice(sid string, it openItem, number int, d openDraft, cursor string, asides optionAsides) sdui.Node {
	ans := d.answers[it.ID]
	style := "radio"
	if it.MultiSelect {
		style = "check"
	}
	options := make([]sdui.ChoiceOption, 0, len(it.Options))
	for i, o := range it.Options {
		options = append(options, sdui.ChoiceOption{Value: o.Label, Label: o.Label, Description: o.Description, Hint: strconv.Itoa(i + 1), On: ans.Option == o.Label || slices.Contains(ans.Options, o.Label)})
	}
	other := &sdui.ChoiceOther{ID: openOtherID(sid, it.ID), Label: labelsEnglish.Other, Placeholder: labelsEnglish.Answer, Hint: "o", On: d.others[it.ID], Value: ans.Other}
	if it.ID == cursor {
		other.Focus = d.focus
	}
	p := sdui.ChoiceProps{
		Style: style, Title: it.Header, Text: it.Question, Quote: it.Quote, Number: number, Open: it.ID == cursor,
		OpenAction: actOpenMove, Options: options, Other: other,
	}
	asides.apply(&p, func(value string) string { return openAsideMark(it.ID, value) })
	return sdui.Choice(openItemNode(sid, it.ID), p)
}

func offersChoice(sid string, offers []openItem, number int, d openDraft, cursor string) sdui.Node {
	options := make([]sdui.ChoiceOption, 0, len(offers))
	shown := ""
	for i, it := range offers {
		options = append(options, sdui.ChoiceOption{Value: it.ID, Label: it.Label, Description: it.Description, Hint: strconv.Itoa(i + 1), On: d.offers[it.ID]})
		if it.ID == cursor {
			shown = it.ID
		}
	}
	return sdui.Choice(openItemNode(sid, openNextNode), sdui.ChoiceProps{
		Style: "check", Title: nextHeader, Text: nextQuestion, Note: nextNote, Summary: counted(len(offers), "offer"), Number: number,
		Open: shown != "", Cursor: shown, OpenAction: actOpenMove, Options: options,
	})
}

func openFooter(sid string, canSend, night bool) sdui.Node {
	id := openFormNode(sid)
	send := sdui.WithHint(sdui.WithVariant(sdui.WithForm(sdui.WithAction(sdui.Button(id+"/send", "Send answers", ""), actOpenSend)), "primary"), "cmd+return")
	if !canSend {
		send = sdui.WithDisabled(send)
	}
	later := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/later", "Later", ""), actOpenLater), "ghost"), "l")
	backlog := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/backlog", "To backlog", ""), actOpenBacklog), "ghost"), openBacklogKey)
	no := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/no", "No to all", ""), actOpenNoAll), "ghost"), "shift+delete")
	if night {
		return sdui.WithGap(sdui.HStack(send, later, no, sdui.Spacer(), sdui.MutedText(openNightNote)), openGap)
	}
	return sdui.WithGap(sdui.HStack(send, later, backlog, no, sdui.Spacer(), sdui.WithShort(sdui.MutedText(openSendNote), openSendShort)), openGap)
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

func openQueueView(q openQueueScreen) sdui.Node {
	items, answered, sessions, answeredIn := 0, 0, 0, 0
	for _, c := range q.Cards {
		if c.Rec.OpenCount > 0 {
			items += c.Rec.OpenCount
			sessions++
		}
		if n := c.Draft.args(c.Rec.ID, c.Data.Items).picked(); n > 0 {
			answered += n
			answeredIn++
		}
	}
	if len(q.Cards) == 0 {
		return sdui.EmptyState(noneOpen, sdui.EmptyProps{})
	}
	send := sdui.WithHint(sdui.WithVariant(sdui.WithAction(sdui.Button(openQueueNode+"/send", "Send answers", ""), actOpenSendAll), "primary"), "cmd+return")
	meta := ""
	if answered > 0 {
		send.Props["label"] = "Send " + counted(answered, "answer")
		meta = strconv.Itoa(answered) + " answered · to " + counted(answeredIn, "session")
	} else {
		send = sdui.WithDisabled(send)
	}
	title := "Open · " + counted(items, "item") + " in " + counted(sessions, "session")
	cards := make([]sdui.Node, 0, len(q.Cards)+1)
	for _, c := range q.Cards {
		cards = append(cards, queueCard(c, q.Now))
	}
	cards = append(cards, sdui.MutedText(queueHints))
	body := sdui.VStack(sdui.WithInline(sdui.Header(title, sdui.HeaderProps{Meta: meta}, send)), sdui.Scroll(sdui.WithGap(sdui.VStack(cards...), queueGap)))
	keys := openQueueKeys
	armed := slices.ContainsFunc(q.Cards, func(c openQueueCard) bool { return c.Draft.armed })
	if armed {
		keys = append(slices.Clone(keys), "esc")
	}
	n := sdui.WithAction(sdui.Keys(openQueueNode, keys, body), actOpenKey)
	if armed {
		n = sdui.WithHints(n, openArmedHints)
	}
	return sdui.WithPaneFocus(n)
}

func queueCard(c openQueueCard, now time.Time) sdui.Node {
	sid := c.Rec.ID
	link := sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+openNode+"/session", "Open session", ""), actOpenSession), "ghost")
	where := strings.Join(nonEmpty(afkDetail(c.Rec), c.Branch, ago(c.Rec.UpdatedAt, now)), " · ")
	head := []sdui.Node{openGlyph(), openStrong(cmp.Or(c.Rec.Title, "New session"))}
	if c.Rec.OpenCount > 0 {
		head = append(head, openCountNode(c.Rec.OpenCount))
	}
	head = append(head, sdui.WithShort(sdui.MutedText(where), ago(c.Rec.UpdatedAt, now)), sdui.Spacer(), link)
	rows := append([]sdui.Node{sdui.WithGap(sdui.HStack(head...), openGap)}, openRows(sid, c.Data, c.Draft, c.Cursor)...)
	if line := overflowLine(c.Data.Overflow); line != "" {
		rows = append(rows, sdui.MutedText(line))
	}
	if c.Rec.OpenCount == 0 {
		convert := sdui.WithVariant(sdui.WithAction(sdui.Button(sid+"/"+openNode+"/convert", convertLabel, ""), actOpenConvert), "ghost")
		rows = append(rows, sdui.WithGap(sdui.HStack(sdui.Icon(mayAskIcon), sdui.MutedText(mayAskNote), sdui.Spacer(), convert), openGap))
	}
	return sdui.WithAccordion(sdui.WithAction(sdui.WithAutosave(sdui.Form(openFormNode(sid), sdui.WithRows(sdui.Card("", "", rows...)))), actOpenDraft))
}
