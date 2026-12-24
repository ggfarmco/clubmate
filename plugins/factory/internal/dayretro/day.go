package dayretro

import (
	"context"

	"clubmate/plugins/factory/internal/council"
)

const (
	StepSeats    = "seats"
	StepTalk     = "talk"
	StepEndAlone = "endAlone"
	StepByPoint  = "byPoint"
	StepTopics   = "topics"
	StepEndTalk  = "endTalk"
	StepWrite    = "write"
)

func (d Day) Step() string {
	talk := d.talk()
	switch d.Stage {
	case StageAlone:
		switch {
		case talk == nil:
			return StepSeats
		case talk.Phase == council.PhaseAlone:
			return StepTalk
		}
		return StepEndAlone
	case StageList:
		if d.ListFailed() {
			return StepByPoint
		}
	case StageTalk:
		switch {
		case talk == nil || talk.Phase == council.PhaseDone:
			return StepEndTalk
		case talk.Phase == council.PhaseTopics:
			return StepTopics
		}
		return StepTalk
	case StageWrite:
		return StepWrite
	}
	return ""
}

func (d Day) Talks() bool {
	return d.Stage == StageAlone || d.Stage == StageTalk
}

func (m *Module) Seat(ctx context.Context, ws, day string, c council.Council) (Day, error) {
	return m.change(ctx, ws, day, At{Stage: StageAlone}, func(d *Day) error {
		if d.Council != nil {
			return errNoChange
		}
		c = c.Clone()
		c.Opened = m.now()
		d.Council = &c
		return nil
	})
}

func (m *Module) EndTalk(ctx context.Context, ws, day string) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	return m.change(ctx, ws, day, At{Stage: StageTalk, Round: d.Round()}, func(d *Day) error {
		if d.Step() != StepEndTalk {
			return errNoChange
		}
		d.enter(StageWrite, m.now())
		return nil
	})
}

func (d Day) talk() *council.Talk {
	if d.Council == nil {
		return nil
	}
	return d.Council.Talk
}
