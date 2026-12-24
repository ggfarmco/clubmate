package dayretro

import (
	"context"
	"errors"
	"fmt"

	"clubmate/plugins/factory/internal/council"
)

const (
	TidyBegin = "begin"
	TidyApply = "apply"
	TidyFail  = "fail"

	mostRefusals = 5

	whyNoTidy  = "The cleanup did not finish, so no lesson changed: "
	whyRefused = "its plan was refused five times"
)

var ErrTidyOver = errors.New("the plan was refused five times, so this cleanup ends and no lesson changes. Stop here")

type TidyCall struct {
	Items  []TidyItem
	Finish bool
	Exists func(path string) bool
}

type TidyState struct {
	Items int
	Sizes map[string]Size
	Left  []string
}

func (m *Module) TidyStep(d Day) string {
	s := d.tidyJob()
	switch {
	case d.Stage != StageTidy:
		return ""
	case d.Tidy == nil:
		return TidyBegin
	case s.State == council.SeatMissing:
		return TidyFail
	case s.State == council.SeatIn && (d.Tidy.RetryAt == nil || !m.now().Before(*d.Tidy.RetryAt)):
		return TidyApply
	}
	return ""
}

func (m *Module) BeginTidy(ctx context.Context, ws, day string, crew Crew, notes Notes) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	cur, err := notes.Read(ctx, ws, crew.Agents)
	if err != nil {
		return Day{}, err
	}
	needed := TidyNeeded(crew, cur, m.Days(ws), d.ByUser && len(d.Cards) == 0)
	return m.change(ctx, ws, day, At{Stage: StageTidy, Round: d.Round()}, func(d *Day) error {
		if d.Tidy != nil {
			return errNoChange
		}
		d.Tidy = &Tidy{State: TidyPlanning}
		if !needed {
			d.Tidy.State = TidySkipped
			d.enter(StageDone, m.now())
		}
		return nil
	})
}

func (m *Module) FailTidy(ctx context.Context, ws, day string) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	return m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		if m.TidyStep(*d) != TidyFail {
			return errNoChange
		}
		d.failTidy(d.tidyJob().Why)
		d.enter(StageDone, m.now())
		return nil
	})
}

func (m *Module) PlanTidy(ctx context.Context, ws, run string, crew Crew, call TidyCall, notes Notes) (TidyState, error) {
	d, job, ok := m.JobOfRun(ws, run)
	if !ok || job != JobTidy || d.Stage != StageTidy || d.Tidy == nil || d.tidyJob().State != council.SeatWorking {
		return TidyState{}, ErrJobOver
	}
	read, _, err := m.tidyRead(ctx, ws, d.ID)
	if err != nil {
		return TidyState{}, err
	}
	cur, err := notes.Read(ctx, ws, crew.Agents)
	if err != nil {
		return TidyState{}, err
	}
	mem := memoryOf(crew.Team, cur, m.Days(ws))
	items, bad := mem.checkItems(call.Items, read, call.Exists)
	if len(bad) > 0 {
		return TidyState{}, council.Refusal(bad)
	}
	if d, err = m.storeItems(ctx, ws, run, d, items); err != nil {
		return TidyState{}, err
	}
	plan, err := m.tidyPlan(ctx, ws, d)
	if err != nil {
		return TidyState{}, err
	}
	out := mem.tidied(d, plan, read)
	state := TidyState{Items: len(plan), Sizes: out.Sizes, Left: out.Left}
	if !call.Finish {
		return state, nil
	}
	if len(out.faults) > 0 {
		return state, m.refuseTidy(ctx, ws, run, d, out.faults)
	}
	_, err = m.EndJob(ctx, ws, run, func(d *Day) error {
		d.Tidy.Tries, d.Tidy.Items = 0, len(plan)
		return nil
	})
	return state, err
}

func (m *Module) storeItems(ctx context.Context, ws, run string, d Day, items []TidyItem) (Day, error) {
	if len(items) == 0 {
		return d, nil
	}
	return m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
		if s := d.tidyJob(); s.Run != run || s.State != council.SeatWorking {
			return ErrJobOver
		}
		if err := m.PutPlan(ctx, ws, d.ID, d.Tidy.Parts, items); err != nil {
			return err
		}
		d.Tidy.Parts++
		return nil
	})
}

func (m *Module) refuseTidy(ctx context.Context, ws, run string, d Day, faults []string) error {
	d, err := m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
		s := d.tidyJob()
		if s.Run != run || s.State != council.SeatWorking {
			return ErrJobOver
		}
		d.Tidy.Tries++
		if d.Tidy.Tries < mostRefusals {
			return nil
		}
		s.Miss(whyRefused)
		d.setJob(JobTidy, s)
		return nil
	})
	switch {
	case err != nil:
		return err
	case d.Tidy.Tries >= mostRefusals:
		return ErrTidyOver
	}
	return fmt.Errorf("%w. Your items are stored. Send more items, or an item again to replace it, and finish again; tries left: %d", council.Refusal(faults), mostRefusals-d.Tidy.Tries)
}

func (d *Day) failTidy(why string) {
	d.Tidy.State, d.Tidy.RetryAt = TidyFailed, nil
	if d.Why != "" {
		d.Why += "\n"
	}
	d.Why += whyNoTidy + why
}
