package dayretro

import (
	"context"

	"clubmate/plugins/factory/internal/council"
)

const (
	aloneRound = 0

	whyNoList = "Nobody merged the problems, so each point and the history of each card stand by themselves: "
)

func (m *Module) Points(ctx context.Context, ws string, d Day) ([]council.Point, error) {
	if d.Council == nil {
		return nil, nil
	}
	said, err := m.texts.Round(ctx, ws, *d.Council, aloneRound)
	if err != nil {
		return nil, err
	}
	var out []council.Point
	for _, s := range d.Council.Seats {
		out = append(out, said[s.Role].Points...)
	}
	return out, nil
}

func (m *Module) EndAlone(ctx context.Context, ws, day string, f Facts) (Day, error) {
	return m.change(ctx, ws, day, At{Stage: StageAlone}, func(d *Day) error {
		next := StageList
		if f.Empty() {
			next = StageTidy
		}
		d.enter(next, m.now())
		return nil
	})
}

func (m *Module) EndList(ctx context.Context, ws, run string, f Facts, given []Topic) (Day, error) {
	topics, err := f.CheckTopics(given)
	if err != nil {
		return Day{}, err
	}
	return m.EndJob(ctx, ws, run, func(d *Day) error {
		m.listed(d, topics)
		return nil
	})
}

func (m *Module) ListByPoint(ctx context.Context, ws, day string, f Facts) (Day, error) {
	return m.change(ctx, ws, day, At{Stage: StageList}, func(d *Day) error {
		if !d.ListFailed() {
			return errNoChange
		}
		d.Why = whyNoList + d.Runs[JobList].Why
		m.listed(d, f.EachPoint())
		return nil
	})
}

func (d Day) ListFailed() bool {
	return d.Stage == StageList && d.Unmerged()
}

func (d Day) Unmerged() bool {
	return d.Runs[JobList].State == council.SeatMissing
}

func (m *Module) listed(d *Day, topics []Topic) {
	d.Topics = topics
	next := StageTalk
	if len(topics) == 0 {
		next = StageTidy
	}
	d.enter(next, m.now())
}
