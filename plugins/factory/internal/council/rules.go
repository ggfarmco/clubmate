package council

import (
	"cmp"
	"slices"
	"time"
)

const (
	WhyLate  = "still limited after 60 minutes"
	WhyLimit = "at its usage limit for too long"
)

type LimitRule struct {
	After time.Duration
	Cap   time.Duration
	Need  int
}

func NewSeat(role, title string) Seat {
	return Seat{Role: role, Title: title, State: SeatWaiting}
}

func (c Council) Open() bool { return !c.Closed && !c.Over }

func (c Council) Count(state string) int {
	n := 0
	for _, s := range c.Seats {
		if s.State == state {
			n++
		}
	}
	return n
}

func (c *Council) Find(role string) *Seat {
	return c.seat(func(s Seat) bool { return s.Role == role })
}

func (c *Council) ByRun(run string) *Seat {
	return c.seat(func(s Seat) bool { return run != "" && s.Run == run })
}

func (c *Council) Answer(run, word string) error {
	s := c.ByRun(run)
	switch {
	case s == nil:
		return ErrNotSeated
	case s.State == SeatIn:
		return ErrTwice
	case c.Open() && s.State == SeatWaiting:
		return ErrNotAsked
	case !c.Open() || s.State != SeatWorking && s.State != SeatMissing:
		return ErrOver
	}
	s.Answered(word)
	return nil
}

func (c *Council) speaks(run string, turn int) error {
	if err := c.Answer(run, ""); err != nil {
		return err
	}
	s := c.ByRun(run)
	s.Turn, s.Spoke = turn, true
	return nil
}

func (c *Council) Skip(role, why string) bool {
	s := c.Find(role)
	if s == nil || !s.Open() {
		return false
	}
	s.LeaveOut(why)
	s.ByUser, s.Limited, s.LimitBack = true, false, nil
	return true
}

func (s *Seat) LeaveOut(why string) {
	s.State, s.Why = SeatSkipped, why
}

func (c *Council) seat(is func(s Seat) bool) *Seat {
	if i := slices.IndexFunc(c.Seats, is); i >= 0 {
		return &c.Seats[i]
	}
	return nil
}

func (c Council) seatsOpen() bool {
	return slices.ContainsFunc(c.Seats, Seat.Open)
}

func (c *Council) expire(rule LimitRule, now time.Time) bool {
	at, gone := c.late(rule, now)
	changed := !SameTime(at, c.Deadline)
	c.Deadline = at
	for _, i := range gone {
		s := &c.Seats[i]
		s.State, s.Why, s.Fresh, changed = SeatMissing, rule.why(*s), true, true
	}
	return changed
}

func (c Council) late(rule LimitRule, now time.Time) (at *time.Time, gone []int) {
	if c.Count(SeatIn) < rule.Need {
		return nil, nil
	}
	var open []int
	for i, s := range c.Seats {
		switch {
		case !s.Open():
			continue
		case !rule.holds(s, now):
			return nil, nil
		}
		open = append(open, i)
	}
	for _, i := range open {
		until := rule.until(c, c.Seats[i], now)
		if !now.Before(until) {
			gone = append(gone, i)
		}
		if at == nil || until.After(*at) {
			at = &until
		}
	}
	return at, gone
}

func (r LimitRule) holds(s Seat, now time.Time) bool {
	if r.Cap > 0 {
		return s.Limited
	}
	return s.LimitedAt(now)
}

func (r LimitRule) until(c Council, s Seat, now time.Time) time.Time {
	if r.Cap == 0 {
		if c.Deadline != nil {
			return *c.Deadline
		}
		return now.Add(r.After)
	}
	last := c.since().Add(r.Cap)
	switch {
	case s.LimitBack == nil:
		return last
	case s.LimitBack.After(last):
		return c.since()
	}
	return s.LimitBack.Add(r.After)
}

func (r LimitRule) why(s Seat) string {
	if r.Cap > 0 {
		return cmp.Or(s.Why, WhyLimit)
	}
	return WhyLate
}

func (c Council) since() time.Time {
	if c.Talk != nil && !c.Talk.From.IsZero() {
		return c.Talk.From
	}
	return c.Opened
}

func (s *Seat) Answered(word string) {
	s.State, s.Word, s.Why, s.Started, s.Limited, s.LimitBack = SeatIn, word, "", true, false, nil
}

func (s *Seat) Take(w Work, now time.Time) {
	if w.Run != s.Run {
		s.Turn = 0
	}
	w.At, w.Tries, w.Started, w.Fails = now, s.Tries+1, false, 0
	s.Work = w
	s.State, s.Why, s.Limited, s.LimitBack, s.WaitsFor, s.Nudges, s.Idles = SeatWorking, "", false, nil, nil, 0, 0
}

func (s *Seat) Hold(h Hold) bool {
	if s.State != SeatWaiting {
		return false
	}
	was := s.Clone()
	s.WaitsFor = nil
	if h.Missing {
		s.Miss(h.Why)
		return true
	}
	s.Limited, s.LimitBack, s.Why, s.WaitsFor = h.Limited, CloneOf(h.Back), h.Why, CloneBusy(h.Busy)
	if h.Limited {
		s.Limit = CloneOf(h.Limit)
	}
	return s.Limited != was.Limited || s.Why != was.Why || !SameTime(s.LimitBack, was.LimitBack) || !SameLimit(s.Limit, was.Limit) || !SameBusy(s.WaitsFor, was.WaitsFor)
}

func (s *Seat) move() {
	s.Again()
	s.Tries--
}

func (s *Seat) recall() {
	s.State, s.Word, s.Why, s.Fault = SeatWaiting, "", "", ""
	s.Started, s.Tries, s.Fails, s.Nudges, s.Idles = false, 0, 0, 0, 0
}
