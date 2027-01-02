package main

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/contract"
	"clubmate/pkg/texts"
	"clubmate/plugins/internal/agentsapi"
)

type waitingRow struct {
	ID             string                     `json:"id"`
	Kind           string                     `json:"kind,omitempty"`
	Title          string                     `json:"title"`
	Status         string                     `json:"status"`
	Label          string                     `json:"label,omitempty"`
	Home           string                     `json:"home,omitempty"`
	Settings       string                     `json:"settings,omitempty"`
	Card           *agentsapi.Card            `json:"card,omitempty"`
	Run            *agentsapi.Run             `json:"run,omitempty"`
	RowDetail      string                     `json:"rowDetail,omitempty"`
	RowUnder       string                     `json:"rowUnder,omitempty"`
	Pending        []string                   `json:"pending,omitempty"`
	PendingSummary *pendingSummary            `json:"pendingSummary,omitempty"`
	NeedsYou       bool                       `json:"needsYou"`
	NeedsYouSince  *time.Time                 `json:"needsYouSince,omitempty"`
	Target         *contract.NotificationOpen `json:"target,omitempty"`
	// Answer is the page over the list where the user answers a card. Without it the card opens at Target.
	Answer         *contract.NotificationOpen `json:"answer,omitempty"`
	NeedsKey       string                     `json:"needsKey"`
	NeedWords      string                     `json:"needWords,omitempty"`
	NeedTitleFirst bool                       `json:"needTitleFirst,omitempty"`
	NeedBranch     string                     `json:"needBranch,omitempty"`
	NeedSession    string                     `json:"needSession,omitempty"`
	NeedDeadline   *waitingDeadline           `json:"needDeadline,omitempty"`
	NeedCard       *needCard                  `json:"needCard,omitempty"`
	Talk           *agentsapi.NeedTalk        `json:"talk,omitempty"`
	// OwnPage: the decision flow does not show this row, so a client opens its own page.
	OwnPage bool `json:"ownPage,omitempty"`
	// Place is the page of a question to a person.
	Place *contract.Place `json:"place,omitempty"`
	// Passage is the conversation about a document where the person answers. A Mac opens it at once.
	Passage string `json:"passage,omitempty"`
}

type waitingDeadline struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

// needCard is what the iPhone and the iPad show on the card of one request. An empty field is not known and is not shown.
type needCard struct {
	Question string           `json:"question,omitempty"`
	Command  string           `json:"command,omitempty"`
	Icon     string           `json:"icon"`
	Who      string           `json:"who,omitempty"`
	Since    *time.Time       `json:"since,omitempty"`
	Deadline *waitingDeadline `json:"deadline,omitempty"`
	Word     string           `json:"word,omitempty"`
}

type liveWaits struct {
	pending         []string
	asks            bool
	summary, askDoc *pendingSummary
	askWait         *agentsapi.AskWait
	askedPeople     []agentsapi.PersonAsk
}

func (s *session) liveWaits(rec record) liveWaits {
	live := liveWaits{pending: s.pending(), asks: s.asks(), summary: s.permissionSummary()}
	if rec.askDocWaits() && live.summary == nil {
		live.askDoc = askDocSummary(s.askRejected(), s.askWaiting())
	}
	if rec.askMayWait() {
		live.askWait = s.askWait()
	}
	return live
}

func fillWaiting(info *sessionInfo, live liveWaits) {
	rec := *info.record
	info.Pending, info.Asks, info.PendingSummary = live.pending, live.asks, live.summary
	if rec.connectWaits() {
		info.Pending = append(info.Pending, rec.connectIDs()...)
		info.PendingSummary = rec.connectSummary()
	}
	for _, ask := range rec.openAsks() {
		info.Pending = append(info.Pending, ask.Entry)
	}
	if rec.askDocWaits() {
		info.Pending = append(info.Pending, rec.AskDocs...)
		if info.PendingSummary == nil {
			info.PendingSummary = live.askDoc
		}
	}
	info.AskWait, info.AskedPeople = live.askWait, live.askedPeople
	if w := info.AskWait; w != nil && w.State == agentsapi.AskWaitNone && info.PendingSummary == nil {
		info.PendingSummary = &pendingSummary{Kind: pendingAskDoc, Text: askNoDocWord, Lead: askSummaryLead, Subject: askNoDocWord, At: w.Since, OnMac: true}
	}
	if rec.taskWaits() {
		info.Pending = append(info.Pending, rec.Task.requests()...)
		if info.PendingSummary == nil {
			info.PendingSummary = rec.taskPending(info.Asks)
		}
	}
	if rec.gateWaits() {
		info.CardRequests = rec.gateRequests()
		info.Pending = append(info.Pending, info.CardRequests...)
		if info.PendingSummary == nil {
			info.PendingSummary = rec.gatePending()
		}
	}
	if info.PendingSummary == nil && info.Asks && rec.Question != "" {
		info.PendingSummary = &pendingSummary{Kind: pendingQuestion, Text: rec.Question, At: cmp.Or(rec.QuestionAt, rec.UpdatedAt), ageless: rec.QuestionAt.IsZero()}
	}
	info.PendingSummary = cmp.Or(info.PendingSummary, rec.handoffPending())
	if info.NeedsYou {
		since := info.UpdatedAt
		switch {
		case info.PendingSummary != nil:
			since = info.PendingSummary.At
		case info.browserWaits():
			since = cmp.Or(rec.BrowserSince, since)
		}
		info.NeedsYouSince = &since
	}
}

func waitingRows(infos []sessionInfo, live func(record) liveWaits, branch func(record) string) []waitingRow {
	var out []waitingRow
	recs := map[string]record{}
	infos = slices.DeleteFunc(slices.Clone(infos), func(info sessionInfo) bool { return !info.waits() })
	for i := range infos {
		if info := &infos[i]; info.Kind == "" {
			own := *info.record
			info.record = &own
			fillWaiting(info, live(own))
			recs[info.ID] = own
		}
	}
	steps := flowSteps(infos, "")
	for _, info := range infos {
		if info.underCard {
			continue
		}
		row := waitingRowOf(info)
		if _, ok := cardStepOf(steps, info.ID); ok && info.talkSession() == "" {
			row.Answer = &contract.NotificationOpen{Section: sectionID, Page: decideCard + info.ID}
		}
		out = append(out, row)
	}
	sortWaiting(out)
	names := make([]string, len(out))
	for i, row := range out {
		names[i] = row.Title
	}
	shared := sharedNames(names)
	for i, row := range out {
		if rec, ok := recs[row.ID]; ok && shared[row.Title] {
			out[i].NeedBranch = branch(rec)
		}
	}
	return out
}

func waitingRowOf(info sessionInfo) waitingRow {
	row := waitingRow{
		ID:             info.ID,
		Kind:           info.Kind,
		Title:          info.Title,
		Status:         info.Status,
		Label:          info.Label,
		Home:           info.Home,
		Settings:       info.Settings,
		Card:           info.Card,
		Run:            info.Run,
		RowDetail:      info.RowDetail,
		RowUnder:       info.RowUnder,
		Pending:        info.Pending,
		PendingSummary: info.PendingSummary,
		NeedsYou:       true,
		NeedsYouSince:  info.NeedsYouSince,
		NeedsKey:       waitingKey(info),
		NeedWords:      needWordsOf(info),
		NeedSession:    info.askedBy,
		NeedCard:       needCardOf(info),
	}
	switch info.Kind {
	case kindGate:
		row.Target = &contract.NotificationOpen{Section: gatesSection, Page: info.ID}
	case kindCard:
		e := info.entry
		row.NeedTitleFirst, row.Talk = agentsapi.NeedTitleFirst(e.Kind), e.Talk
		row.Target = needTarget(info.Home, *e)
		if e.Deadline != nil {
			row.NeedDeadline = &waitingDeadline{At: *e.Deadline, By: e.DeadlineBy}
		}
	}
	return row
}

func waitingKey(info sessionInfo) string {
	switch info.Kind {
	case kindRun:
		return runStep(info).Key
	case kindGate:
		return flowTrustLead + info.ID
	case kindCard:
		st, _ := cardStep(info, nil)
		return st.Key
	}
	return sessionSteps(info, "")[0].Key
}

func needWordsOf(info sessionInfo) string {
	return needWordsUnder(info, info.Title)
}

func needWordsUnder(info sessionInfo, title string) string {
	switch {
	case info.Kind == kindGate:
		return info.RowDetail
	case info.Kind == kindCard && info.entry.Question != "":
		return agentsapi.WithReply(info.entry.Reply, info.entry.Question)
	case info.Kind == kindCard:
		return texts.Headline(cardWords(info.entry.Text), title, 0)
	case info.PendingSummary == nil && info.browserWaits():
		return handoffRowWord
	case info.PendingSummary == nil:
		return ""
	}
	p := info.PendingSummary
	switch {
	case p.Kind == entryPermission && p.Text != "" && p.Tool == toolExecute:
		return "Run " + p.Text + "?"
	case p.Kind == entryPermission && p.Text != "":
		return strings.TrimSuffix(p.Text, "?") + "?"
	case p.first != "":
		return texts.Headline(p.first, title, p.more)
	case p.Kind == pendingQuestion && info.Kind == "":
		return texts.Headline(p.Text, title, 0)
	}
	return p.Text
}

func sharedNames(names []string) map[string]bool {
	seen, shared := map[string]bool{}, map[string]bool{}
	for _, name := range names {
		if seen[name] {
			shared[name] = true
		}
		seen[name] = true
	}
	return shared
}
