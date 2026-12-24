package dayretro

import (
	"context"
	"maps"
	"slices"
	"time"

	"clubmate/pkg/id"
	"clubmate/plugins/factory/internal/council"
)

const (
	MostAtOnce = 6

	councilPrefix = "fk"
	limitAfter    = time.Hour
	limitCap      = 12 * time.Hour
)

type Speaker struct {
	ID   string
	Name string
}

func NewCouncil(f Facts, more []string, team Team, agents []Speaker) council.Council {
	facts := slices.Clone(more)
	for _, c := range f.Cards {
		facts = append(facts, c.Number)
	}
	for _, s := range f.Signals {
		facts = append(facts, s.ID)
	}
	roles := append(slices.Sorted(maps.Keys(team)), RoleBacklog)
	out := council.Council{ID: id.New(councilPrefix), Talk: council.NewTalk(facts, roles, MostNoteChars)}
	for _, ag := range agents {
		if !slices.ContainsFunc(f.Cards, func(c CardDay) bool { return c.workedOn(ag.ID) }) {
			continue
		}
		s := council.NewSeat(ag.ID, ag.Name)
		for _, role := range slices.Sorted(maps.Keys(team)) {
			if slices.Contains(team[role], ag.ID) {
				s.Roles = append(s.Roles, role)
			}
		}
		out.Seats = append(out.Seats, s)
	}
	return out
}

func TalkLimit(c council.Council) council.LimitRule {
	here := len(c.Seats)
	if c.Talk != nil && c.Talk.Phase != council.PhaseAlone {
		here = 0
		for _, s := range c.Seats {
			if s.Spoke {
				here++
			}
		}
	}
	return council.LimitRule{After: limitAfter, Cap: limitCap, Need: (here + 1) / 2}
}

func HasPlace(c council.Council, now time.Time) bool {
	busy := 0
	for _, s := range c.Seats {
		if s.State == council.SeatWorking && !s.LimitedAt(now) {
			busy++
		}
	}
	return busy < MostAtOnce
}

func HomeBoard(agent string, cards []CardDay, boardOf func(card string) string) string {
	cost := map[string]float64{}
	for _, c := range cards {
		if c.workedOn(agent) {
			cost[boardOf(c.ID)] += c.costOf(agent)
		}
	}
	best := ""
	for _, board := range slices.Sorted(maps.Keys(cost)) {
		if best == "" || cost[board] > cost[best] {
			best = board
		}
	}
	return best
}

func (d Day) TalkTopics() []council.Topic {
	out := make([]council.Topic, 0, len(d.Topics))
	for _, t := range d.Topics {
		topic := council.Topic{ID: t.ID, Title: t.Title, Text: t.Cause, Points: slices.Clone(t.Points)}
		if t.Listed {
			topic.State = council.TopicListed
		}
		out = append(out, topic)
	}
	return out
}

func (m *Module) Council(ref council.Ref) (council.Council, bool) {
	d, ok := m.Day(ref.Workspace, ref.ID)
	if !ok || !d.holds(ref) {
		return council.Council{}, false
	}
	return *d.Council, true
}

func (m *Module) EditCouncil(ctx context.Context, ref council.Ref, fn func(c *council.Council) error) error {
	d, err := m.editCouncil(ctx, ref, fn)
	if err != nil {
		return err
	}
	m.changed(ref.Workspace, d)
	return nil
}

func (m *Module) editCouncil(ctx context.Context, ref council.Ref, fn func(c *council.Council) error) (Day, error) {
	defer m.lock(ref.Workspace)()
	if err := m.loadLocked(ctx, ref.Workspace); err != nil {
		return Day{}, err
	}
	d, ok := m.Day(ref.Workspace, ref.ID)
	if !ok || !d.holds(ref) || !d.Talks() {
		return Day{}, council.ErrOver
	}
	if err := fn(d.Council); err != nil {
		return Day{}, err
	}
	return d, m.putLocked(ctx, ref.Workspace, d)
}

func (d Day) holds(ref council.Ref) bool {
	return d.Council != nil && d.Council.ID == ref.Council
}
