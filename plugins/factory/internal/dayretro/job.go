package dayretro

import (
	"context"
	"errors"
	"reflect"
	"time"

	"clubmate/pkg/id"
	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/agentsapi"
)

const (
	keepTimeout = 25 * time.Second

	whyJobNoStart = "the session did not start: "
	whyJobSilent  = "it ended its turn without an answer"
)

var ErrJobOver = errors.New("this work is over, stop here")

func (d Day) StartsJob() (job string, ok bool) {
	job = d.stageJob()
	s, taken := d.Runs[job]
	return job, job != "" && (!taken || s.State == council.SeatWaiting || s.State == council.SeatWorking && !s.Started)
}

func (m *Module) StartJob(ctx context.Context, ws, day, job string, who council.Work, at Sessions) error {
	d, err := m.takeJob(ctx, ws, day, job, who)
	if err != nil {
		return err
	}
	s := d.Runs[job]
	if d.stageJob() != job || s.State != council.SeatWorking || s.Started {
		return nil
	}
	failed := at.Start(ctx, ws, d, job, s)
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepTimeout)
	defer cancel()
	err = m.changeJob(keep, ws, s.Run, func(cur council.Seat) council.Seat {
		if failed != nil {
			return cur.NotStarted(false, whyJobNoStart+failed.Error())
		}
		cur.Fails = 0
		cur, _ = cur.Next(council.SeatEvent{Kind: council.EventStarted})
		return cur
	})
	return errors.Join(failed, err)
}

func (m *Module) HoldJob(ctx context.Context, ws, day, job string, back *time.Time, limit *agentsapi.Limit) error {
	d, ok := m.Day(ws, day)
	if !ok {
		return ErrNoDay
	}
	_, err := m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		s, ok := d.Runs[job]
		if !ok {
			s = newJob(d.ID, job)
		}
		if d.stageJob() != job || !s.Hold(council.Hold{Limited: true, Back: back, Limit: limit}) {
			return errNoChange
		}
		d.setJob(job, s)
		return nil
	})
	return err
}

func (m *Module) JobEvent(ctx context.Context, ws, run string, ev council.SeatEvent) (ask string, err error) {
	if ev.Kind == council.EventTurnEnded || ev.Kind == council.EventStill {
		ev.Why = whyJobSilent
	}
	err = m.changeJob(ctx, ws, run, func(s council.Seat) council.Seat {
		s, ask = s.Next(ev)
		return s
	})
	return ask, err
}

func (m *Module) RemindJob(ctx context.Context, ws, run, ask string, at Sessions) error {
	d, job, ok := m.JobOfRun(ws, run)
	s := d.Runs[job]
	if !ok || d.stageJob() != job || s.State != council.SeatWorking || !s.Started {
		return nil
	}
	failed := at.Remind(ctx, ws, d, job, s, ask)
	keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepTimeout)
	defer cancel()
	err := m.changeJob(keep, ws, run, func(cur council.Seat) council.Seat {
		if failed != nil {
			cur, _ = cur.Next(council.SeatEvent{Kind: council.EventGone, Why: failed.Error()})
			return cur
		}
		return cur.Asked(ask)
	})
	return errors.Join(failed, err)
}

func (m *Module) EndJob(ctx context.Context, ws, run string, fn func(d *Day) error) (Day, error) {
	d, job, ok := m.JobOfRun(ws, run)
	if !ok {
		return Day{}, ErrJobOver
	}
	return m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
		s := d.Runs[job]
		if d.stageJob() != job || s.Run != run || s.State != council.SeatWorking {
			return ErrJobOver
		}
		s.Answered("")
		d.setJob(job, s)
		return fn(d)
	})
}

func (m *Module) takeJob(ctx context.Context, ws, day, job string, who council.Work) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	return m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		s, ok := d.Runs[job]
		if !ok {
			s = newJob(d.ID, job)
		}
		if d.stageJob() != job || s.State != council.SeatWaiting {
			return errNoChange
		}
		who.Card, who.Step, who.Run = d.ID, job, id.New("fs")
		s.Take(who, m.now())
		d.setJob(job, s)
		return nil
	})
}

func (m *Module) changeJob(ctx context.Context, ws, run string, fn func(s council.Seat) council.Seat) error {
	d, job, ok := m.JobOfRun(ws, run)
	if !ok {
		return nil
	}
	_, err := m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
		s := d.Runs[job]
		if d.stageJob() != job || s.Run != run || s.State != council.SeatWorking {
			return errNoChange
		}
		next := fn(s.Clone())
		if reflect.DeepEqual(s, next) {
			return errNoChange
		}
		d.setJob(job, next)
		return nil
	})
	return err
}

func (d *Day) setJob(job string, s council.Seat) {
	if d.Runs == nil {
		d.Runs = map[string]council.Seat{}
	}
	d.Runs[job] = s
}

func (d Day) stageJob() string {
	switch d.Stage {
	case StageList:
		return JobList
	case StageTidy:
		return JobTidy
	}
	return ""
}

func newJob(day, job string) council.Seat {
	return council.Seat{Role: job, Work: council.Work{Card: day, Step: job}, State: council.SeatWaiting}
}
