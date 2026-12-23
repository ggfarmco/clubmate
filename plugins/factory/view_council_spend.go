package main

import (
	"slices"
	"strings"
	"time"

	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

const (
	labelVote    = "Vote"
	mostPartRows = 8
)

type seatSpend struct {
	Role string
	Name string
	amount
	From time.Time
	Took time.Duration
}

type councilSpend struct {
	Seats    []seatSpend
	Opinions amount
	Votes    amount
	Lead     amount
	Asked    time.Duration
	Voted    time.Duration
}

func voteMark(e Entry) bool {
	return councilMark(e) && (strings.HasPrefix(e.Text, headVoted) || strings.HasPrefix(e.Text, headVote))
}

func (a *app) councilSpendOf(ws string, b Board, c Card, step Step, visit timeVisit, whole amount) (councilSpend, bool) {
	seats := map[string]string{}
	for _, p := range a.store.pastRuns(ws, c.ID) {
		if p.Seat != "" && p.Step == step.ID {
			seats[sessionOf(p.Run)] = p.Seat
		}
	}
	entries := a.tl.list(ws, c.ID, 0, a.tl.count(ws, c.ID))
	in := func(at time.Time) bool { return !at.Before(visit.From) && !at.After(visit.To) }
	asks := map[string]time.Time{}
	for _, r := range a.store.requestsOf(ws, c.ID) {
		if r.Kind == requestGate && r.Step == step.ID && in(r.Created) && (asks[step.ID].IsZero() || r.Created.Before(asks[step.ID])) {
			asks[step.ID] = r.Created
		}
	}
	return councilCost(b, a.spendSessions(ws, b, c), seats, entries, asks[step.ID], in, whole)
}

func councilCost(b Board, sessions []spendSession, seats map[string]string, entries []Entry, voteFrom time.Time, in func(time.Time) bool, whole amount) (councilSpend, bool) {
	byID := map[string]spendSession{}
	for _, s := range sessions {
		byID[s.Session] = s
	}
	seatRole := func(s spendSession) string {
		for range len(sessions) {
			if role := seats[s.Session]; role != "" {
				return role
			}
			parent, ok := byID[s.Parent]
			if !ok {
				return ""
			}
			s = parent
		}
		return ""
	}
	out := councilSpend{}
	at := func(role string) *seatSpend {
		if i := slices.IndexFunc(out.Seats, func(s seatSpend) bool { return s.Role == role }); i >= 0 {
			return &out.Seats[i]
		}
		name := role
		if r, ok := roleOf(b, role); ok {
			name = r.Title
		}
		out.Seats = append(out.Seats, seatSpend{Role: role, Name: name})
		return &out.Seats[len(out.Seats)-1]
	}
	var first, opinionsEnd, votesEnd time.Time
	for _, e := range entries {
		switch {
		case !councilMark(e) || !in(e.At):
		case voteMark(e):
			votesEnd = later(votesEnd, e.At)
		default:
			opinionsEnd = later(opinionsEnd, e.At)
		}
	}
	if opinionsEnd.IsZero() && votesEnd.IsZero() {
		return out, false
	}
	vote := func(p agentsapi.SpendPiece) bool { return !voteFrom.IsZero() && !p.From.Before(voteFrom) }
	for _, s := range sessions {
		role := seatRole(s)
		if role == "" {
			continue
		}
		if s.CreatedAt.Before(opinionsEnd) {
			seat := at(role)
			if seat.From.IsZero() || s.CreatedAt.Before(seat.From) {
				seat.From = s.CreatedAt
			}
			if first.IsZero() || s.CreatedAt.Before(first) {
				first = s.CreatedAt
			}
		}
		for _, p := range s.Pieces {
			switch {
			case !in(p.From) && !in(p.At):
			case vote(p):
				out.Votes.USD += p.USD
			default:
				at(role).USD += p.USD
				out.Opinions.USD += p.USD
			}
		}
	}
	for _, e := range entries {
		if e.Kind == entryOpinion && in(e.At) {
			if seat := at(e.Role); !seat.From.IsZero() && e.At.After(seat.From) {
				seat.Took = e.At.Sub(seat.From)
			}
		}
	}
	if !first.IsZero() {
		out.Asked = max(opinionsEnd.Sub(first), 0)
	}
	if !votesEnd.IsZero() && !voteFrom.IsZero() {
		out.Voted = max(votesEnd.Sub(voteFrom), 0)
	}
	out.Lead.USD = max(whole.USD-out.Opinions.USD-out.Votes.USD, 0)
	shareOut(whole, []*amount{&out.Opinions, &out.Votes, &out.Lead})
	parts := make([]*amount, 0, len(out.Seats))
	for i := range out.Seats {
		parts = append(parts, &out.Seats[i].amount)
	}
	shareOut(out.Opinions, parts)
	return out, len(out.Seats) > 0
}

func (v spendView) councilLines(step *sdui.RouteStep, k councilSpend, lead string, work time.Duration) {
	var out []sdui.TimeLine
	if len(k.Seats) > 0 && k.Asked > 0 {
		out = append(out, v.line(countNoun(len(k.Seats), "expert")+", all at once", k.Asked, k.Opinions))
	}
	out = append(out, v.line(lead, max(work-k.Asked-k.Voted, 0), k.Lead))
	if k.Voted > 0 {
		out = append(out, v.line(labelVote, k.Voted, k.Votes))
	}
	step.Parts = append(out, step.Parts...)
	if len(step.Parts) > mostPartRows {
		step.Parts = step.Parts[:mostPartRows]
	}
	if step.Count != "" || k.Asked == 0 {
		return
	}
	step.Count = countNoun(len(k.Seats), "expert")
	for _, s := range k.Seats {
		line := sdui.TimeVisit{Span: s.Name, Value: "no opinion"}
		if s.Took > 0 {
			line.Value = awayDuration(s.Took)
		}
		if s.USD > 0 {
			line.Spend, line.Share = s.money(), v.shareOf(s.amount)
		}
		step.Visits = append(step.Visits, line)
	}
}
