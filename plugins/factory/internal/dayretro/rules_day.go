package dayretro

import (
	"slices"
	"time"

	"clubmate/plugins/internal/memoryapi"
)

const (
	StartsAt = 2 * time.Hour

	atLayout = "15:04"

	WhyNoCard    = "there is no card with this id"
	WhyPart      = "a part goes with its card"
	WhyNotDone   = "the card is not done"
	WhyWontDo    = "the card was closed as won't do"
	WhyElsewhere = "its board does not run on this Mac"
	WhyTaken     = "it is in a daily retro already"
)

type DoneCard struct {
	ID     string
	At     time.Time
	Done   bool
	WontDo bool
	Part   bool
	Here   bool
	Retro  bool
}

type LeftOut struct {
	Card string `json:"card"`
	Why  string `json:"why"`
}

func ParseStart(clock string) time.Duration {
	at, err := time.Parse(atLayout, clock)
	if err != nil {
		return StartsAt
	}
	return sinceMidnight(at)
}

func Past(now time.Time, start time.Duration) bool {
	return sinceMidnight(now.Local()) >= start
}

func Due(now time.Time, start time.Duration, checked string, all []Day) bool {
	today := now.Local().Format(DateLayout)
	return Past(now, start) && checked < today && !slices.ContainsFunc(all, func(d Day) bool { return !d.ByUser && d.Date >= today })
}

func TakenAtNight(cards []DoneCard, all []Day, from time.Time) []string {
	if from.IsZero() {
		return nil
	}
	taken := takenCards(all)
	var out []string
	for _, c := range cards {
		if c.whyNot(taken) == "" && !c.Retro && c.At.After(from) {
			out = append(out, c.ID)
		}
	}
	return out
}

func TakenByName(cards []DoneCard, all []Day, names []string) (take []string, left []LeftOut) {
	taken := takenCards(all)
	for i, name := range names {
		if slices.Contains(names[:i], name) {
			continue
		}
		why := WhyNoCard
		if at := slices.IndexFunc(cards, func(c DoneCard) bool { return c.ID == name }); at >= 0 {
			why = cards[at].whyNot(taken)
		}
		if why != "" {
			left = append(left, LeftOut{Card: name, Why: why})
			continue
		}
		take = append(take, name)
	}
	return take, left
}

func TidyNeeded(crew Crew, notes map[string][]memoryapi.Note, all []Day, asked bool) bool {
	if _, off := TidyOff(all); off {
		return false
	}
	mem := memoryOf(crew.Team, notes, all)
	if asked || len(mem.rows) == 0 {
		return len(mem.rows) > 0
	}
	since := lastTidied(all)
	for agent, list := range notes {
		if mem.fixedChars(agent) > PromptChars {
			continue
		}
		if slices.ContainsFunc(list, isLesson) && LessonChars(list) > PromptChars || slices.ContainsFunc(list, func(n memoryapi.Note) bool { return n.At.After(since) }) {
			return true
		}
	}
	return false
}

func (c DoneCard) whyNot(taken map[string]bool) string {
	switch {
	case c.Part:
		return WhyPart
	case c.WontDo:
		return WhyWontDo
	case !c.Done:
		return WhyNotDone
	case !c.Here:
		return WhyElsewhere
	case taken[c.ID]:
		return WhyTaken
	}
	return ""
}

func lastTidied(all []Day) time.Time {
	var last time.Time
	for _, d := range all {
		if d.Open() || d.Tidy == nil || d.Tidy.State != TidyApplied && d.Tidy.State != TidySkipped {
			continue
		}
		if at := d.Times[StageDone]; at.After(last) {
			last = at
		}
	}
	return last
}

func sinceMidnight(at time.Time) time.Duration {
	return time.Duration(at.Hour())*time.Hour + time.Duration(at.Minute())*time.Minute
}
