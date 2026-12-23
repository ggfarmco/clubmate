package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"clubmate/pkg/docrender"
	"clubmate/pkg/sdui"
	"clubmate/pkg/texts"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/internal/askdoc"
	"clubmate/plugins/internal/agentsapi"
)

const (
	actElicitAskDoc     = "elicitationAskDoc"
	actElicitAskAgain   = "elicitationAskAgain"
	actElicitAnswerHere = "elicitationAnswerHere"

	actionAskDoc     = "askdoc"
	actionAskAgain   = "askagain"
	actionAnswerHere = "answerhere"

	kindElicitationPress  = "elicitation/askdoc"
	kindElicitationBounce = "elicitation/bounced"
	kindElicitationReopen = "elicitation/reopened"

	askRuleVersion = 1
	askIDLimit     = 32
	askDocGlyph    = "doc.text"
	askDocKey      = "opt+d"
	askAgainNode   = "askagain"
	answerHereNode = "answerhere"
	askedRunning   = "accent"
	askCountToken  = "{n}"

	askedWriting = "writing"
	askedLanded  = "doc"
	askedNone    = "nodoc"
	askedHere    = "here"
	askedClosed  = "closed"

	askBounceText   = "[Clubmate] You sent a question card again, but the user wants an ask doc. Call agents_ask_doc now with the same questions."
	askDocSteerText = "[Clubmate] The user wants these questions as an ask doc (agents_ask_doc), not a card. Ask them again there, with the evidence (diff, numbers, reasons per option). Give each answered question the id shown for it."
	askHereNotSent  = "Your card answers did not reach the agent"
)

var (
	errAskDocHere   = errors.New("this session cannot ask in a doc")
	errAskDocForm   = errors.New("only a question card can be asked in a doc")
	errAskDocNotNow = errors.New("this question is not waiting for a doc")
)

type askDocAction struct {
	ID           string `json:"id"`
	Label        string `json:"label"`
	Glyph        string `json:"glyph"`
	Key          string `json:"key"`
	Help         string `json:"help"`
	HelpAnswered string `json:"helpAnswered"`
	HelpMany     string `json:"helpAnsweredMany"`
}

type cardPick struct {
	Key    string   `json:"key"`
	Title  string   `json:"title,omitempty"`
	Labels []string `json:"labels,omitempty"`
	Values []string `json:"values,omitempty"`
	Other  string   `json:"other,omitempty"`
}

type elicitationPress struct {
	Request   string     `json:"request"`
	Questions int        `json:"questions"`
	Picks     []cardPick `json:"picks,omitempty"`
	TextRunes int        `json:"textRunes"`
	Described int        `json:"described"`
	Evidence  bool       `json:"evidence"`
	Again     bool       `json:"again,omitempty"`
	Began     bool       `json:"began,omitempty"`
	Rule      int        `json:"rule"`
	At        time.Time  `json:"-"`
	Turn      int        `json:"-"`
	Bounced   bool       `json:"-"`
	Over      bool       `json:"-"`
}

type cardAsk struct {
	presses  []elicitationPress
	reopened string
	sending  bool
}

func (en *entry) pressed() cardAsk {
	if en.asked == nil {
		return cardAsk{}
	}
	return *en.asked
}

func (en *entry) alterPressed(change func(*cardAsk)) {
	next := en.pressed()
	change(&next)
	en.asked = &next
}

type elicitationBounce struct {
	Request string `json:"request"`
}

type elicitationReopen struct {
	ID          string       `json:"id"`
	From        string       `json:"from"`
	Elicitation *elicitation `json:"elicitation"`
}

type askedDocMark struct {
	Line       string `json:"line"`
	State      string `json:"state"`
	Waiting    string `json:"waiting,omitempty"`
	Since      int64  `json:"since,omitempty"`
	Missing    string `json:"missing,omitempty"`
	AskAgain   string `json:"askAgain,omitempty"`
	AnswerHere string `json:"answerHere,omitempty"`
	Doc        string `json:"doc,omitempty"`
	Answered   int    `json:"answered"`
}

func askDocActionOf(el *elicitation) *askDocAction {
	questions := 0
	for _, f := range el.Fields {
		if isChoice(f) {
			questions++
		}
	}
	if questions == 0 {
		return nil
	}
	l := el.labels()
	help := cmp.Or(l.AskDocHelp, labelsEnglish.AskDocHelp)
	if questions == 1 {
		help = cmp.Or(l.AskDocHelpOne, labelsEnglish.AskDocHelpOne)
	}
	return &askDocAction{
		ID:           "askdoc",
		Label:        cmp.Or(l.AskDoc, labelsEnglish.AskDoc),
		Glyph:        askDocGlyph,
		Key:          askDocKey,
		Help:         strings.ReplaceAll(help, askCountToken, strconv.Itoa(questions)),
		HelpAnswered: cmp.Or(l.AskDocHelpAnswered, labelsEnglish.AskDocHelpAnswered),
		HelpMany:     cmp.Or(l.AskDocHelpAnsweredMany, labelsEnglish.AskDocHelpAnsweredMany),
	}
}

func cardPicks(el elicitation, content map[string]any) []cardPick {
	var picks []cardPick
	for _, f := range el.Fields {
		if !isChoice(f) {
			continue
		}
		pick := cardPick{Key: f.Key, Title: f.Title}
		if v, ok, err := fieldValue(f, content[f.Key]); err == nil && ok {
			switch x := v.(type) {
			case string:
				pick.Values = []string{x}
			case []string:
				pick.Values = x
			}
		}
		for _, v := range pick.Values {
			pick.Labels = append(pick.Labels, optionLabel(f, v))
		}
		if other, ok := content[f.Key+customSuffix].(string); ok {
			pick.Other = strings.TrimSpace(other)
		}
		if len(pick.Values) > 0 || pick.Other != "" {
			picks = append(picks, pick)
		}
	}
	return picks
}

func (p cardPick) text() string {
	parts := slices.Clone(p.Labels)
	if p.Other != "" {
		parts = append(parts, "Other: "+strconv.Quote(p.Other))
	}
	return strings.Join(parts, ", ")
}

func askDocSteer(picks []cardPick) string {
	if len(picks) == 0 {
		return askDocSteerText
	}
	lines := make([]string, 0, len(picks))
	for _, p := range picks {
		lines = append(lines, fmt.Sprintf("id %s (%s) = %s", docIDOf(p.Key), cmp.Or(p.Title, p.Key), p.text()))
	}
	return askDocSteerText + " Already answered on the card, they are pre-filled in the doc: " + strings.Join(lines, "; ") + "."
}

func hereAnswerPrompt(el elicitation, content map[string]any) string {
	lines := []string{fmt.Sprintf("[Clubmate] The user answered your question card %q here, not in a doc:", texts.FirstLine(el.Message))}
	picks := cardPicks(el, content)
	for _, f := range el.Fields {
		if i := slices.IndexFunc(picks, func(p cardPick) bool { return p.Key == f.Key }); i >= 0 {
			lines = append(lines, fmt.Sprintf("- %s (%s): %s", f.Key, cmp.Or(f.Title, f.Key), picks[i].text()))
			continue
		}
		if isChoice(f) || isCustom(el.Fields, f) {
			continue
		}
		if v, ok, err := fieldValue(f, content[f.Key]); err == nil && ok {
			lines = append(lines, fmt.Sprintf("- %s (%s): %v", f.Key, cmp.Or(f.Title, f.Key), v))
		}
	}
	return strings.Join(lines, "\n")
}

func (a *app) askInDoc(s *session, id string, content map[string]any) error {
	if rec := s.snapshot(); rec.Night != "" || rec.ParentSession != "" {
		return errAskDocHere
	}
	s.mu.Lock()
	s.loadLocked()
	i, found := s.index[key(entryElicitation, id)]
	if !found || s.entries[i].Elicitation == nil {
		s.mu.Unlock()
		return errNotAnElicitation
	}
	el := s.entries[i].Elicitation
	if el.Mode != acp.ElicitationForm || el.AskDoc == nil {
		s.mu.Unlock()
		return errAskDocForm
	}
	if err := s.respondLocked(id, acp.ElicitationResponse{Action: acp.ElicitationDecline}); err != nil {
		s.mu.Unlock()
		return err
	}
	p := s.newPress(id, *el, cardPicks(*el, content))
	s.recordLocked(actorUser, kindElicitationPress, p)
	s.mu.Unlock()
	s.changed(changeUpdate, true)
	a.steerText(s, askDocSteer(p.Picks))
	return nil
}

func (t *transcriptState) newPress(id string, el elicitation, picks []cardPick) elicitationPress {
	p := elicitationPress{Request: id, Picks: picks, Rule: askRuleVersion, Evidence: t.evidence()}
	texts := []string{el.Message}
	for _, f := range el.Fields {
		if !isChoice(f) {
			continue
		}
		p.Questions++
		texts = append(texts, f.Title, f.Description)
		for _, o := range f.Options {
			texts = append(texts, o.Description)
			if o.Description != "" {
				p.Described++
			}
		}
	}
	for _, text := range texts {
		p.TextRunes += utf8.RuneCountInString(text)
	}
	return p
}

func (t *transcriptState) evidence() bool {
	return slices.ContainsFunc(t.entries, func(en *entry) bool {
		if en.Turn != t.turn {
			return false
		}
		return en.Kind == entryAgent && strings.Contains(en.Text, "```") || en.Kind == entryTool && toolField(*en, "kind") == "edit"
	})
}

func (a *app) askAgain(s *session, id string) error {
	s.mu.Lock()
	s.loadLocked()
	en, m := s.pressEntryLocked(id)
	if m == nil || m.State != askedNone || en.pressed().sending {
		s.mu.Unlock()
		return errAskDocNotNow
	}
	presses := en.pressed().presses
	p := presses[len(presses)-1]
	p.Again = true
	before := s.turn
	en.alterPressed(func(c *cardAsk) { c.sending = true })
	s.mu.Unlock()
	err := a.submit(s, &promptArgs{Text: askDocSteer(p.Picks), Queued: true, User: true})
	s.mu.Lock()
	if sent, _ := s.pressEntryLocked(id); sent != nil {
		sent.alterPressed(func(c *cardAsk) { c.sending = false })
	}
	if err == nil {
		p.Began = s.turn > before
		s.recordLocked(actorUser, kindElicitationPress, p)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	s.changed(changeStatus, true)
	return nil
}

func (a *app) answerHere(s *session, id string) error {
	s.mu.Lock()
	s.loadLocked()
	en, m := s.pressEntryLocked(id)
	if m == nil || m.State != askedNone || en.pressed().sending || s.rec.closed() {
		s.mu.Unlock()
		return errAskDocNotNow
	}
	presses := en.pressed().presses
	p := presses[len(presses)-1]
	el := *en.Elicitation
	el.AskDoc = nil
	newID := entryElicitation + "-" + strconv.Itoa(s.nextID+1)
	perm := s.openHereLocked(newID, el, p.Picks)
	s.rec.HereCards = append(slices.Clip(s.rec.HereCards), newID)
	s.recordLocked(actorUser, kindElicitationReopen, elicitationReopen{ID: newID, From: id, Elicitation: &el})
	s.settleLocked()
	waiting := s.turnLocked()
	s.mu.Unlock()
	s.turned(waiting)
	s.changed(changeStatus, true)
	go a.awaitHere(s, newID, perm, el)
	return nil
}

func (a *app) awaitHere(s *session, id string, perm *pendingPermission, el elicitation) {
	out := acp.ElicitationResponse{Action: acp.ElicitationCancel}
	select {
	case out = <-perm.elicit:
	case <-perm.reply:
	}
	s.mu.Lock()
	s.rec.HereCards = slices.DeleteFunc(slices.Clone(s.rec.HereCards), func(open string) bool { return open == id })
	s.mu.Unlock()
	s.closeElicitation(id, out)
	if out.Action == acp.ElicitationAccept {
		if err := a.submit(s, &promptArgs{Text: hereAnswerPrompt(el, out.Content), Queued: true, User: true}); err != nil {
			logError("send the card answers", err)
			s.notice(askHereNotSent, err.Error())
		}
	}
}

func (s *session) openHereLocked(id string, el elicitation, picks []cardPick) *pendingPermission {
	perm := &pendingPermission{at: time.Now().UTC(), reply: make(chan acp.PermissionOutcome, 1), elicit: make(chan acp.ElicitationResponse, 1)}
	s.perms[id] = perm
	if s.prefills == nil {
		s.prefills = map[string]map[int]elicitPrefill{}
	}
	s.prefills[id] = prefillsOf(el, picks)
	return perm
}

func (a *app) restoreHere(s *session) (waitsAlone bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	if !s.loaded {
		return false
	}
	var open []string
	for _, en := range s.entries {
		asked := en.pressed()
		if !slices.Contains(s.rec.HereCards, asked.reopened) {
			continue
		}
		i, ok := s.index[key(entryElicitation, asked.reopened)]
		if !ok || s.entries[i].Response != nil {
			continue
		}
		el := *s.entries[i].Elicitation
		perm := s.openHereLocked(asked.reopened, el, asked.presses[len(asked.presses)-1].Picks)
		open = append(open, asked.reopened)
		go a.awaitHere(s, asked.reopened, perm, el)
	}
	s.rec.HereCards = open
	if len(open) == 0 {
		return false
	}
	return s.restoreWaitingLocked()
}

func prefillsOf(el elicitation, picks []cardPick) map[int]elicitPrefill {
	out := map[int]elicitPrefill{}
	for _, p := range picks {
		i := slices.IndexFunc(el.Fields, func(f elicitField) bool { return f.Key == p.Key })
		if i < 0 {
			continue
		}
		pf := elicitPrefill{Note: p.Other}
		if el.Fields[i].Type == fieldMulti {
			pf.Values = p.Values
		}
		if len(p.Values) > 0 {
			pf.Value = p.Values[0]
		}
		out[i] = pf
	}
	return out
}

func (s *session) pressEntryLocked(id string) (*entry, *askedDocMark) {
	i, ok := s.index[key(entryElicitation, id)]
	if !ok || len(s.entries[i].pressed().presses) == 0 {
		return nil, nil
	}
	return s.entries[i], s.askedMarkLocked(s.entries[i])
}

func (t *transcriptState) lastPress() (*entry, *elicitationPress) {
	var found *entry
	var last *elicitationPress
	for _, en := range t.entries {
		presses := en.pressed().presses
		if len(presses) > 0 && (last == nil || presses[len(presses)-1].At.After(last.At)) {
			found, last = en, &presses[len(presses)-1]
		}
	}
	return found, last
}

func (t *transcriptState) docAfter(p elicitationPress) *askDocState {
	for _, d := range t.askDocs {
		if d.ChangeOf == "" && d.At.After(p.At) && p.inWindow(d.Turn) {
			return d
		}
	}
	return nil
}

func (s *session) askedMarkLocked(en *entry) *askedDocMark {
	asked := en.pressed()
	if len(asked.presses) == 0 || en.Elicitation == nil {
		return nil
	}
	p := asked.presses[len(asked.presses)-1]
	l := en.Elicitation.labels()
	m := &askedDocMark{Answered: len(p.Picks), Line: askedLine(texts.FirstLine(en.Elicitation.Message), l, len(p.Picks))}
	facts := s.askedFacts(en, p)
	facts.Here = asked.reopened != "" && s.perms[asked.reopened] != nil
	facts.Working = s.workingLocked()
	m.State, _ = askedOf(facts)
	switch m.State {
	case askedLanded:
		m.Doc = s.docAfter(p).Request
	case askedHere:
		m.Waiting = cmp.Or(l.AnsweringHere, labelsEnglish.AnsweringHere)
	case askedWriting:
		m.Waiting, m.Since = cmp.Or(l.Writing, labelsEnglish.Writing), p.At.UnixMilli()
	case askedNone:
		m.Missing = cmp.Or(l.NoDoc, labelsEnglish.NoDoc)
		m.AskAgain = cmp.Or(l.AskAgain, labelsEnglish.AskAgain)
		m.AnswerHere = cmp.Or(l.AnswerHere, labelsEnglish.AnswerHere)
	}
	return m
}

func (t *transcriptState) askedFacts(en *entry, p elicitationPress) askedFacts {
	last, _ := t.lastPress()
	return askedFacts{
		Press:    p,
		Turn:     t.turn,
		Doc:      t.docAfter(p) != nil,
		AnyDoc:   slices.ContainsFunc(t.askDocs, func(d *askDocState) bool { return d.ChangeOf == "" && d.At.After(p.At) }),
		Reopened: en.pressed().reopened != "",
		Latest:   last == en,
	}
}

func askWaitWords(el elicitation, p elicitationPress) agentsapi.AskWaitWords {
	l := el.labels()
	w := agentsapi.AskWaitWords{
		Open:       askCardOpen,
		Missing:    cmp.Or(l.NoDoc, labelsEnglish.NoDoc),
		AskAgain:   cmp.Or(l.AskAgain, labelsEnglish.AskAgain),
		AnswerHere: cmp.Or(l.AnswerHere, labelsEnglish.AnswerHere),
		Line:       askedLine(agentsapi.AskWordsOf(l.Send).Questions(p.Questions), l, len(p.Picks)),
	}
	if len(p.Picks) > 0 {
		w.Saved = cmp.Or(l.Saved, labelsEnglish.Saved)
	}
	return w
}

func askedLine(what string, l elicitLabels, answers int) string {
	line := cmp.Or(l.Asked, labelsEnglish.Asked) + " · " + what
	if answers == 0 {
		return line
	}
	return line + " · " + strings.ReplaceAll(answersGoWord(l, answers), askCountToken, strconv.Itoa(answers))
}

func answersGoWord(l elicitLabels, n int) string {
	one, few, many := cmp.Or(l.AnswersGoOne, labelsEnglish.AnswersGoOne), cmp.Or(l.AnswersGoFew, labelsEnglish.AnswersGoFew), cmp.Or(l.AnswersGoMany, labelsEnglish.AnswersGoMany)
	switch {
	case n%10 == 1 && n%100 != 11:
		return one
	case n%10 >= 2 && n%10 <= 4 && (n%100 < 12 || n%100 > 14):
		return few
	}
	return many
}

func sameAsked(a, b *askedDocMark) bool {
	if a == nil || b == nil {
		return a == b
	}
	return *a == *b
}

func (s *session) bounceCard() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.loadLocked()
	en, p := s.activePress()
	if p == nil || p.Bounced {
		return false
	}
	s.recordLocked(actorClubmate, kindElicitationBounce, elicitationBounce{Request: en.ID})
	return true
}

func (s *session) applyElicitationPress(e envelope) {
	var p elicitationPress
	if json.Unmarshal(e.Payload, &p) != nil {
		return
	}
	p.At, p.Turn = e.TS, e.Turn
	if i, ok := s.index[key(entryElicitation, p.Request)]; ok {
		s.entries[i].alterPressed(func(c *cardAsk) { c.presses = append(c.presses, p) })
		s.touch(s.entries[i])
	}
	s.rec.awaitDoc(s.waitingPress())
}

func (s *session) applyElicitationBounce(e envelope) {
	var b elicitationBounce
	if json.Unmarshal(e.Payload, &b) != nil {
		return
	}
	if i, ok := s.index[key(entryElicitation, b.Request)]; ok {
		if presses := s.entries[i].pressed().presses; len(presses) > 0 {
			presses[len(presses)-1].Bounced = true
		}
	}
}

func (s *session) applyElicitationReopen(e envelope) {
	var p elicitationReopen
	if json.Unmarshal(e.Payload, &p) != nil || p.Elicitation == nil {
		return
	}
	s.nextID++
	s.upsert(entryElicitation, p.ID, e.Turn).Elicitation = p.Elicitation
	if i, ok := s.index[key(entryElicitation, p.From)]; ok {
		s.entries[i].alterPressed(func(c *cardAsk) { c.reopened = p.ID })
		s.touch(s.entries[i])
	}
	s.rec.awaitDoc(s.waitingPress())
}

func (s *session) applyClose() {
	if _, p := s.lastPress(); p != nil {
		p.Over = true
	}
	s.rec.awaitDoc(nil)
}

func (s *session) pendingPressLocked() *elicitationPress {
	_, p := s.activePress()
	return p
}

func (t *transcriptState) activePress() (*entry, *elicitationPress) {
	en, p := t.lastPress()
	if p == nil || en.pressed().reopened != "" || !p.inWindow(t.turn) || t.docAfter(*p) != nil {
		return nil, nil
	}
	return en, p
}

func (p elicitationPress) inWindow(turn int) bool {
	return turn >= p.Turn && turn <= p.last()
}

func (p elicitationPress) last() int {
	if p.Again && !p.Began {
		return p.Turn + 1
	}
	return p.Turn
}

func (s *session) prefillAskDocLocked(request string, picks []cardPick) {
	_, d := s.askDocs.Find(request)
	if d == nil {
		return
	}
	for _, p := range picks {
		q, ok := askQuestionFor(d, p)
		if !ok {
			continue
		}
		for _, ev := range askPickEvents(q, p) {
			ev.Q, ev.Card = q.ID, true
			s.recordLocked(actorUser, kindAskPicked, askdoc.Picked{Request: request, Event: ev})
		}
	}
}

func docIDOf(key string) string {
	id := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' {
			return r
		}
		return '-'
	}, strings.ToLower(key))
	return id[:min(len(id), askIDLimit)]
}

func askQuestionFor(d *askDocState, p cardPick) (docrender.AskQuestion, bool) {
	if q, ok := d.Question(docIDOf(p.Key)); ok {
		return q, true
	}
	i := slices.IndexFunc(d.Doc.Questions, func(q docrender.AskQuestion) bool {
		return p.Title != "" && (sameWords(q.Header, p.Title) || sameWords(q.Text, p.Title))
	})
	if i < 0 {
		return docrender.AskQuestion{}, false
	}
	return d.Doc.Questions[i], true
}

func sameWords(a, b string) bool {
	return strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}

func askPickEvents(q docrender.AskQuestion, p cardPick) []askdoc.Event {
	var out []askdoc.Event
	if q.Kind == askdoc.Free {
		return []askdoc.Event{{Op: askdoc.OpText, Text: strings.TrimSpace(strings.Join(p.Labels, ", ") + " " + p.Other)}}
	}
	other := p.Other
	for _, label := range p.Labels {
		i := slices.IndexFunc(q.Options, func(o docrender.AskOption) bool { return sameWords(o.Label, label) })
		switch {
		case i >= 0 && (q.Kind == askdoc.Multi || len(out) == 0):
			out = append(out, askdoc.Event{Op: askdoc.OpPick, Value: strconv.Itoa(i + 1)})
		case i < 0 && other == "":
			other = label
		}
	}
	if other != "" {
		ev := askdoc.Event{Op: askdoc.OpOther, Text: other}
		if q.Kind == askdoc.Single && len(out) > 0 {
			ev.Op, ev.Add = askdoc.OpNote, true
		}
		out = append(out, ev)
	}
	return out
}

func askedRecordNode(id string, m *askedDocMark, onCard bool) sdui.Node {
	nodes := []sdui.Node{sdui.MutedText(m.Line)}
	switch m.State {
	case askedWriting:
		nodes = append(nodes, sdui.WithTimer(sdui.MutedText(m.Waiting), askedRunning, m.Since))
	case askedHere:
		nodes = append(nodes, sdui.MutedText(m.Waiting))
	case askedNone:
		nodes = append(nodes, sdui.MutedText(m.Missing))
		if onCard {
			break
		}
		again := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/"+askAgainNode, m.AskAgain, ""), actElicitAskAgain), "secondary")
		here := sdui.WithVariant(sdui.WithAction(sdui.Button(id+"/"+answerHereNode, m.AnswerHere, ""), actElicitAnswerHere), "ghost")
		nodes = append(nodes, sdui.HStack(again, here))
	}
	return sdui.VStack(nodes...)
}
