package council

import (
	"time"

	"clubmate/plugins/internal/agentsapi"
)

const (
	EventStarted   = "started"
	EventTurnEnded = "turnEnded"
	EventStill     = "still"
	EventGone      = "gone"
	EventLimit     = "limit"
	EventLimitOver = "limitOver"

	AskRemind = "remind"
	AskGoOn   = "goOn"

	WhyCrashed = "crashed twice"

	mostTries   = 2
	mostReminds = 1
	mostGoOns   = 2
	mostFails   = 3
)

type SeatEvent struct {
	Kind  string
	Why   string
	Turn  int
	Back  *time.Time
	Limit *agentsapi.Limit
}

func (s Seat) Next(ev SeatEvent) (next Seat, ask string) {
	if s.State != SeatWorking || ev.Turn > 0 && ev.Turn <= s.Turn {
		return s, ""
	}
	switch ev.Kind {
	case EventStarted:
		s.Started = true
	case EventLimit:
		s.Limited, s.LimitBack, s.Limit = true, ev.Back, ev.Limit
	case EventLimitOver:
		s.Limited, s.LimitBack = false, nil
	case EventGone:
		s.Crash(ev.Why)
	case EventTurnEnded:
		return s.askedAgain(AskRemind, s.Nudges < mostReminds, ev.Why)
	case EventStill:
		return s.askedAgain(AskGoOn, s.Idles < mostGoOns, ev.Why)
	}
	return s, ""
}

func (s Seat) askedAgain(ask string, more bool, why string) (Seat, string) {
	switch {
	case !s.Started:
		return s, ""
	case more:
		return s, ask
	}
	s.Miss(why)
	return s, ""
}

func (s Seat) Asked(ask string) Seat {
	switch ask {
	case AskRemind:
		s.Nudges++
	case AskGoOn:
		s.Idles++
	}
	return s
}

func (s Seat) NotStarted(gone bool, why string) Seat {
	s.Fails++
	switch {
	case s.Reuse && (gone || s.Fails >= mostFails):
		s.Again()
		s.Tries--
	case s.Fails >= mostFails:
		s.Miss(why)
	}
	return s
}

func (s Seat) Open() bool {
	return s.State == SeatWaiting || s.State == SeatWorking
}

func (s Seat) LimitedAt(now time.Time) bool {
	return s.Open() && s.Limited && (s.LimitBack == nil || s.LimitBack.After(now))
}

func (s *Seat) Again() {
	s.Work = Work{Card: s.Card, Step: s.Step, Tries: s.Tries}
	s.State, s.Fresh, s.Limited, s.LimitBack = SeatWaiting, true, false, nil
}

func (s *Seat) Crash(fault string) {
	s.Fault = fault
	if s.Tries >= mostTries {
		s.Miss(WhyCrashed)
		return
	}
	s.Again()
}

func (s *Seat) Miss(why string) {
	s.State, s.Why, s.Limited, s.LimitBack, s.WaitsFor = SeatMissing, why, false, nil, nil
}
