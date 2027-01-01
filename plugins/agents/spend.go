package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/copyspend"
	"clubmate/plugins/internal/agentsapi"
)

var workMarks = [][]byte{
	[]byte(`"` + kindPrompt + `"`),
	[]byte(`"` + harness.UpdateAgentMessageChunk + `"`),
	[]byte(`"` + harness.UpdateAgentThoughtChunk + `"`),
	[]byte(`"` + harness.UpdateToolCall + `"`),
}

type spendLog struct {
	mu     sync.Mutex
	read   int64
	meter  costMeter
	pieces []agentsapi.SpendPiece
	open   time.Time
}

func (l *spendLog) upTo(path string, size int64) ([]agentsapi.SpendPiece, time.Time, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if size < l.read {
		l.read, l.meter, l.pieces, l.open = 0, costMeter{}, nil, time.Time{}
	}
	if size > l.read {
		if err := l.readOn(path); err != nil {
			return nil, time.Time{}, err
		}
	}
	return slices.Clone(l.pieces), l.open, nil
}

func (l *spendLog) readOn(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	if _, err := f.Seek(l.read, io.SeekStart); err != nil {
		return err
	}
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		l.read += int64(len(line))
		l.take(line)
	}
}

func (l *spendLog) take(line []byte) {
	costly := bytes.Contains(line, []byte(`"cost"`))
	work := l.open.IsZero() && slices.ContainsFunc(workMarks, func(mark []byte) bool { return bytes.Contains(line, mark) })
	if !costly && !work {
		return
	}
	var e envelope
	if json.Unmarshal(line, &e) != nil || e.AgentSession != "" {
		return
	}
	if e.Kind == kindPrompt {
		l.begin(e.TS)
		return
	}
	var u struct {
		SessionUpdate string        `json:"sessionUpdate"`
		Cost          *harness.Cost `json:"cost"`
	}
	if e.Kind != kindUpdate || json.Unmarshal(e.Payload, &u) != nil {
		return
	}
	switch {
	case slices.Contains(cycleKinds, u.SessionUpdate):
		l.begin(e.TS)
	case u.SessionUpdate == harness.UpdateUsage && u.Cost != nil:
		from := l.open
		l.open = time.Time{}
		if from.IsZero() {
			from = e.TS
		}
		if usd := l.meter.add(u.Cost.Amount); usd > 0 {
			l.pieces = append(l.pieces, agentsapi.SpendPiece{From: from, At: e.TS, USD: usd})
		}
	}
}

func (l *spendLog) begin(at time.Time) {
	if l.open.IsZero() {
		l.open = at
	}
}

func (s *session) keepCost(closed bool) {
	if closed {
		s.log.Close()
	} else {
		s.log.Flush()
	}
	s.changed(changeUsage, false)
}

func (a *app) spendCommand(ctx context.Context, cmd pluginsdk.CommandRun, args agentsapi.SpendArgs) (any, error) {
	out := agentsapi.Spend{Sessions: []agentsapi.SpendSession{}, Weeks: a.usage.Weeks(time.Now())}
	have := make(map[string]int64, len(args.Have))
	for _, h := range args.Have {
		have[h.Session] = h.Rev
	}
	copies, err := a.copySpend.Of(ctx, cmd.WorkspaceID)
	if err != nil {
		return nil, err
	}
	for _, row := range cardTree(a.list(cmd.WorkspaceID)) {
		s := a.session(row.Session)
		if s == nil {
			continue
		}
		if err := s.spendInto(&row, have[row.Session], copies[row.Session]); err != nil {
			logError("read the spend of a session", err)
			row.Missing = true
		}
		out.Sessions = append(out.Sessions, row)
	}
	return out, nil
}

// spendInto adds what the copies of the session spent on questions about its documents. Rev grows with the log and with each write of the
// copies, since one piece can grow while the log of a closed author stands.
func (s *session) spendInto(row *agentsapi.SpendSession, have int64, copies copyspend.Record) error {
	size := s.log.Rev()
	row.Rev = size
	if size >= 0 {
		row.Rev += copies.Writes
	}
	row.Missing = row.Rev <= 0
	if row.Missing {
		return nil
	}
	if have == row.Rev {
		row.Same = true
		return nil
	}
	pieces, open, err := s.spent.upTo(s.log.Path(), size)
	if err != nil {
		return err
	}
	for _, p := range copies.Pieces {
		pieces = append(pieces, agentsapi.SpendPiece{From: p.From, At: p.At, USD: p.USD})
	}
	slices.SortStableFunc(pieces, func(a, b agentsapi.SpendPiece) int { return a.At.Compare(b.At) })
	row.Pieces, row.Open = pieces, open
	return nil
}

func spendCard(rec record) (card, step string) {
	if talk := rec.cardTalk(); talk != nil {
		return talk.Card.ID, agentsapi.TalkStep(talk.Card.Step)
	}
	if rec.Card == nil {
		return "", ""
	}
	return rec.Card.ID, rec.Card.Step
}

func cardTree(recs []record) []agentsapi.SpendSession {
	under := map[string][]record{}
	kinds := map[string]string{}
	var queue []record
	rows := map[string]agentsapi.SpendSession{}
	place := func(rec record, row agentsapi.SpendSession) {
		if _, placed := rows[rec.ID]; placed {
			return
		}
		row.Session, row.Agent, row.Reports = rec.ID, rec.Agent, agent.Can(agentOf(rec)).Usage
		row.CreatedAt, row.Closed = rec.CreatedAt, rec.closed()
		if rec.Prompts != nil {
			row.Build = rec.Prompts.Clubmate
		}
		rows[rec.ID] = row
		queue = append(queue, rec)
	}
	here, roots := map[string]bool{}, map[string]bool{}
	for _, rec := range recs {
		here[rec.ID] = rec.ImportedFrom == ""
		card, _ := spendCard(rec)
		roots[rec.ID] = here[rec.ID] && card != ""
	}
	for _, rec := range recs {
		if !here[rec.ID] {
			continue
		}
		switch parent := spendParent(rec); {
		case here[rec.HandoffFrom]:
			kinds[rec.ID] = agentsapi.SpendHandoff
			under[rec.HandoffFrom] = append(under[rec.HandoffFrom], rec)
		case parent == "":
		case rec.ParentSession != "":
			kinds[rec.ID] = agentsapi.SpendChild
			under[parent] = append(under[parent], rec)
		default:
			kinds[rec.ID] = agentsapi.SpendGate
			under[parent] = append(under[parent], rec)
		}
		if roots[rec.ID] && !roots[rec.HandoffFrom] {
			card, step := spendCard(rec)
			place(rec, agentsapi.SpendSession{Card: card, Step: step})
		}
	}
	out := make([]agentsapi.SpendSession, 0, len(rows))
	for i := 0; i < len(queue); i++ {
		at := rows[queue[i].ID]
		out = append(out, at)
		for _, rec := range under[at.Session] {
			place(rec, agentsapi.SpendSession{Card: at.Card, Step: at.Step, Parent: at.Session, Under: kinds[rec.ID]})
		}
	}
	return out
}
