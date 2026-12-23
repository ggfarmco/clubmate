package turntimes

import (
	"bytes"
	"encoding/json"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/plugins/agents/internal/limits"
	"clubmate/plugins/internal/agentsapi"
)

const (
	KindLimitStop = "limit_stop"
	KindLimitOver = "limit_over"

	WhyCancelled = "cancelled"
	WhyUnplanned = "unplanned"
	WhyClosed    = "closed"

	kindClosed   = "session/close"
	noticePlans  = LimitNotice + "; continuing at "
	noticeMargin = 90 * time.Second
)

var (
	stopMark   = []byte(`"stop":`)
	updateMark = []byte(`"kind":"session/update"`)
	noticeMark = []byte(`"sessionUpdate":"notice"`)
)

type LimitStop struct {
	Turn  int       `json:"turn"`
	At    time.Time `json:"at"`
	Name  string    `json:"name,omitempty"`
	Reset time.Time `json:"reset,omitzero"`
	Next  time.Time `json:"next,omitzero"`
}

type LimitOver struct {
	Turn int    `json:"turn"`
	Why  string `json:"why"`
}

type Stop struct {
	ID        string    `json:"stop"`
	Workspace string    `json:"ws"`
	Session   string    `json:"sid,omitempty"`
	Turn      int       `json:"turn,omitempty"`
	Hidden    bool      `json:"hidden,omitempty"`
	Card      string    `json:"card,omitempty"`
	Number    int       `json:"number,omitempty"`
	Part      int       `json:"part,omitempty"`
	Title     string    `json:"title,omitempty"`
	Agent     string    `json:"agent"`
	Model     string    `json:"model,omitempty"`
	Name      string    `json:"name,omitempty"`
	From      time.Time `json:"from"`
	Reset     time.Time `json:"reset,omitzero"`
	Next      time.Time `json:"next,omitzero"`
	End       time.Time `json:"end,omitzero"`
	Why       string    `json:"why,omitempty"`
}

type StopEvent struct {
	At    time.Time
	Turn  int
	Why   string
	Opens *Stop
}

type StopBook struct {
	open    *Stop
	changed []Stop
}

type StopReader struct {
	StopBook
	notes   stopNotes
	running bool
	failed  *head
}

type stopNotes struct {
	agent string
	turn  int
	at    time.Time
}

func NewStopBook(open Stop, has bool) *StopBook {
	var b StopBook
	if has {
		b.open = &open
	}
	return &b
}

func (b *StopBook) Take(events ...StopEvent) {
	for _, e := range events {
		switch {
		case e.Opens != nil:
			b.opens(*e.Opens)
		case b.open == nil || e.At.Before(b.open.From):
		case e.Why == WhyCancelled || e.Why == WhyUnplanned:
			b.over(e)
		default:
			b.ends(e.At, e.Why)
		}
	}
}

func (b *StopBook) Changed() []Stop {
	return b.changed
}

func NewStopReader(agent string) *StopReader {
	return &StopReader{notes: stopNotes{agent: agent}}
}

func (r *StopReader) Take(line []byte, _ int64) {
	if bytes.Contains(line, updateMark) && !bytes.Contains(line, noticeMark) {
		return
	}
	h, ok := parse(line)
	if !ok {
		return
	}
	var b struct {
		Error   string `json:"error"`
		Title   string `json:"title"`
		Steered bool   `json:"steered"`
	}
	if json.Unmarshal(h.Payload, &b) != nil {
		return
	}
	switch h.Kind {
	case "turn_end":
		r.running, r.failed = false, nil
		if b.Error != "" {
			r.failed = &h
		}
	case "session/update":
		r.notice(b.Title)
	default:
		r.StopBook.Take(r.notes.take(h, b.Steered && r.running)...)
		if h.Kind != KindLimitOver {
			r.failed = nil
		}
		r.running = r.running || h.Kind == "session/prompt"
	}
}

func (b *StopBook) opens(s Stop) {
	o := b.open
	if o != nil && o.ID != s.ID && o.From.Before(s.From) {
		b.ends(s.From, "")
	}
	switch {
	case s.End.IsZero():
		b.open = &s
	case o != nil && o.ID == s.ID:
		b.open = nil
	}
	b.put(s)
}

func (b *StopBook) over(e StopEvent) {
	switch {
	case b.open.Turn != e.Turn:
	case e.Why == WhyCancelled:
		b.ends(e.At, e.Why)
	default:
		b.plan(time.Time{})
	}
}

func (b *StopBook) plan(next time.Time) {
	b.open.Next = next
	b.put(*b.open)
}

func (b *StopBook) ends(at time.Time, why string) {
	s := *b.open
	s.End, s.Why = at, why
	b.open = nil
	b.put(s)
}

func (b *StopBook) put(s Stop) {
	if i := slices.IndexFunc(b.changed, func(c Stop) bool { return c.ID == s.ID }); i >= 0 {
		b.changed[i] = s
		return
	}
	b.changed = append(b.changed, s)
}

func (r *StopReader) notice(title string) {
	switch {
	case r.failed == nil:
	case strings.HasPrefix(title, LimitNotice):
		if r.open == nil || r.open.Turn != r.failed.Turn {
			return
		}
		var next time.Time
		if strings.HasPrefix(title, noticePlans) && !r.open.Reset.IsZero() {
			next = r.open.Reset.Add(noticeMargin)
		}
		r.plan(next)
	default:
		f := r.failed
		refusal, ok := limits.ReadRefusal(title, f.TS)
		if ok && !refusal.Money {
			r.StopBook.Take(StopEvent{Opens: r.notes.stop(*f, LimitStop{Turn: f.Turn, At: f.TS, Name: refusal.Name, Reset: refusal.Reset})})
		}
	}
}

func (n *stopNotes) take(h head, steer bool) []StopEvent {
	switch h.Kind {
	case "session/prompt":
		if steer {
			return nil
		}
		n.turn, n.at = h.Turn, h.TS
		return []StopEvent{{At: h.TS, Turn: h.Turn}}
	case kindClosed:
		return []StopEvent{{At: h.TS, Why: WhyClosed}}
	case KindLimitStop:
		var p LimitStop
		if json.Unmarshal(h.Payload, &p) != nil || p.At.IsZero() {
			return nil
		}
		return []StopEvent{{Opens: n.stop(h, p)}}
	case KindLimitOver:
		var p LimitOver
		if json.Unmarshal(h.Payload, &p) != nil {
			return nil
		}
		return []StopEvent{{At: h.TS, Turn: p.Turn, Why: p.Why}}
	}
	return nil
}

func (n *stopNotes) stop(h head, p LimitStop) *Stop {
	s := Stop{
		ID: h.Session + "@" + strconv.Itoa(p.Turn), Workspace: h.Workspace, Session: h.Session, Turn: p.Turn,
		Agent: n.agent, Name: p.Name, From: p.At, Reset: p.Reset, Next: p.Next,
	}
	if n.turn > p.Turn {
		s.End = n.at
	}
	return &s
}

func (s Stop) Limit() agentsapi.Limit {
	return agentsapi.Limit{Runtime: s.Agent, Name: s.Name, Reset: s.Reset}
}

func (s Stop) Lasts() bool {
	return s.End.IsZero()
}

func (s Stop) unit() stopUnit {
	if s.Card != "" {
		return stopUnit{id: s.Card, card: true}
	}
	return stopUnit{id: s.Session}
}

func (s Stop) after(old Stop) Stop {
	if s.End.IsZero() {
		s.End, s.Why = old.End, old.Why
	}
	if s.Model == "" {
		s.Model = old.Model
	}
	for _, at := range []*time.Time{&s.From, &s.Reset, &s.Next, &s.End} {
		*at = at.UTC().Truncate(time.Millisecond)
	}
	return s
}
