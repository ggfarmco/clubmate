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
	NeedsKey       string                     `json:"needsKey"`
	NeedWords      string                     `json:"needWords,omitempty"`
	NeedTitleFirst bool                       `json:"needTitleFirst,omitempty"`
	NeedDeadline   *waitingDeadline           `json:"needDeadline,omitempty"`
}

type waitingDeadline struct {
	At time.Time `json:"at"`
	By string    `json:"by"`
}

type liveWaits struct {
	pending         []string
	asks            bool
	summary, askDoc *pendingSummary
	askWait         *agentsapi.AskWait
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
	info.AskWait = live.askWait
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
		info.PendingSummary = &pendingSummary{Kind: pendingQuestion, Text: rec.Question, At: rec.UpdatedAt}
	}
	if info.NeedsYou {
		since := info.UpdatedAt
		if info.PendingSummary != nil {
			since = info.PendingSummary.At
		}
		info.NeedsYouSince = &since
	}
}

func waitingRows(infos []sessionInfo, live func(record) liveWaits) []waitingRow {
	var out []waitingRow
	for _, info := range infos {
		if !info.waits() || info.underCard {
			continue
		}
		if info.Kind == "" {
			fillWaiting(&info, live(*info.record))
		}
		out = append(out, waitingRowOf(info))
	}
	slices.SortStableFunc(out, func(x, y waitingRow) int {
		return cmp.Or(x.NeedsYouSince.Compare(*y.NeedsYouSince), cmp.Compare(x.ID, y.ID))
	})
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
	}
	switch info.Kind {
	case kindGate:
		row.Target = &contract.NotificationOpen{Section: gatesSection, Page: info.ID}
	case kindCard:
		e := info.entry
		row.NeedTitleFirst = agentsapi.NeedTitleFirst(e.Kind)
		if e.Page != "" {
			row.Target = &contract.NotificationOpen{Section: info.Home, Page: e.Page}
		}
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
	switch {
	case info.Kind == kindGate:
		return info.RowDetail
	case info.Kind == kindCard && info.entry.Question != "":
		return agentsapi.WithReply(info.entry.Reply, info.entry.Question)
	case info.Kind == kindCard:
		return texts.Headline(cardWords(info.entry.Text), info.Title, 0)
	case info.PendingSummary == nil && info.browserWaits():
		return upperFirst(handoffRowWord)
	case info.PendingSummary == nil:
		return ""
	}
	p := info.PendingSummary
	switch {
	case p.Kind == entryPermission && p.Text != "" && p.Tool == toolExecute:
		return "Run " + p.Text + "?"
	case p.Kind == entryPermission && p.Text != "":
		return strings.TrimSuffix(p.Text, "?") + "?"
	case p.Kind == pendingQuestion && info.Kind == "":
		return texts.Headline(p.Text, info.Title, 0)
	}
	return p.Text
}
