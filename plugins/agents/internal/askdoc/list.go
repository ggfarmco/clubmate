package askdoc

import (
	"slices"
	"strconv"
	"time"
)

type List []*State

type Summary struct {
	Requests  []string
	Questions int
	Rejected  bool
	HoldUntil time.Time
}

func (l List) Find(request string) (int, *State) {
	i := slices.IndexFunc(l, func(d *State) bool { return d.Request == request })
	if i < 0 {
		return -1, nil
	}
	return i, l[i]
}

func (l List) NextRequest() string {
	return RequestPrefix + strconv.Itoa(len(l)+1)
}

func (l *List) Add(p Payload, at time.Time, turn int) bool {
	if _, found := l.Find(p.Request); found != nil {
		return false
	}
	d := &State{Request: p.Request, Title: p.Title, Path: p.Path, Doc: p.Doc, At: at, Turn: turn, Rev: 1, State: Waiting, Answers: map[string]Answer{}, ChangeOf: p.ChangeOf}
	d.Seed(p.Carry)
	if p.ChangeOf != "" && p.Carry != nil && len(p.Carry.From) > 0 {
		d.Base = p.Carry.From[0]
		if _, base := l.Find(d.Base); base != nil {
			d.NextNote = base.NextNote
		}
	}
	*l = append(*l, d)
	return true
}

func (l List) Pick(p Picked) bool {
	_, d := l.Find(p.Request)
	p.Event.Key = p.ID
	if d == nil || d.Applied[p.ID] || d.Change(p.Event) != nil {
		return false
	}
	d.remember(p.ID)
	return true
}

func (d *State) remember(id string) {
	if id == "" {
		return
	}
	if d.Applied == nil {
		d.Applied = make(map[string]bool)
	}
	d.Applied[id] = true
}

func (l List) Close(p Closed, at time.Time, turn int) (touched []string) {
	_, d := l.Find(p.Request)
	if d == nil || d.Applied[p.ID] || !d.ClosesTo(p.State) {
		return nil
	}
	d.remember(p.ID)
	switch p.State {
	case Waiting:
		d.AnswerID, d.Person = "", ""
		d.State, d.Prompt, d.Reason, d.ClosedAt, d.HoldUntil, d.Rejected = Waiting, "", "", time.Time{}, time.Time{}, false
	case Cancelled:
		d.State, d.Prompt, d.Reason, d.By, d.Other, d.Withdrawn, d.ClosedAt, d.HoldUntil = Cancelled, "", "", p.By, p.Other, p.Withdrawn, at, time.Time{}
	case Held:
		d.AnswerID, d.Person = p.ID, p.Person
		d.State, d.Prompt, d.HoldUntil, d.ClosedAt = Held, p.Prompt, p.HoldUntil, at
	case Rejected:
		d.State, d.Rejected, d.ClosedAt = Rejected, true, at
	case Answered:
		d.State, d.Prompt, d.ClosedAt, d.HoldUntil, d.SentTurn = Answered, p.Prompt, at, time.Time{}, turn
		if _, orig := l.Find(d.ChangeOf); orig != nil {
			orig.ChangedAt = at
			orig.Rev++
			touched = append(touched, orig.Request)
		}
	default:
		d.State, d.Prompt, d.Reason, d.ClosedAt = p.State, p.Prompt, p.Reason, at
	}
	d.Rev++
	return append(touched, p.Request)
}

func (l List) Summary() Summary {
	var s Summary
	for _, d := range l {
		switch {
		case d.Waits() && d.ChangeOf == "":
			s.Requests = append(s.Requests, d.Request)
			s.Questions += len(d.Doc.Questions)
		case d.State == Rejected:
			s.Requests = append(s.Requests, d.Request)
			s.Rejected = true
		case d.Held():
			s.HoldUntil = d.HoldUntil
		}
	}
	return s
}

func (l List) Clones() []*State {
	out := make([]*State, 0, len(l))
	for _, d := range l {
		out = append(out, d.Clone())
	}
	return out
}

func (l List) Waiting() []*State {
	var out []*State
	for _, d := range l {
		if d.Waits() {
			out = append(out, d)
		}
	}
	return out
}

func (l List) WaitingAt(path string) []*State {
	return slices.DeleteFunc(l.Waiting(), func(d *State) bool { return d.Path != path })
}

func (l List) Held() (string, bool) {
	for _, d := range l {
		if d.Held() {
			return d.Request, true
		}
	}
	return "", false
}

func (l List) Latest(d *State) *State {
	base := d
	for _, o := range l {
		if o.ChangeOf == d.Request && o.State == Answered {
			base = o
		}
	}
	return base
}

func (l List) Base(d *State) *State {
	if d.Base == "" {
		return nil
	}
	i := slices.IndexFunc(l, func(o *State) bool { return o.Request == d.Base })
	if i < 0 {
		return nil
	}
	return l[i]
}

func (l List) Changeable(d *State) bool {
	if d.State != Answered || d.ChangeOf != "" {
		return false
	}
	i := slices.IndexFunc(l, func(o *State) bool { return o.Request == d.Request })
	return i >= 0 && !slices.ContainsFunc(l[i+1:], func(o *State) bool { return o.ChangeOf != d.Request })
}
