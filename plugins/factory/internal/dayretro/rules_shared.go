package dayretro

import (
	"maps"
	"slices"
	"time"

	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/memoryapi"
)

func Lessons(newestFirst []Day) []Lesson {
	var out []Lesson
	at := map[string]int{}
	for _, d := range newestFirst {
		for _, l := range d.Lessons {
			i, known := at[l.Key]
			if !known {
				at[l.Key] = len(out)
				l.Notes = maps.Clone(l.Notes)
				out = append(out, l)
				continue
			}
			for agent, note := range l.Notes {
				if _, newer := out[i].Notes[agent]; newer {
					continue
				}
				if out[i].Notes == nil {
					out[i].Notes = map[string]string{}
				}
				out[i].Notes[agent] = note
			}
		}
	}
	return out
}

func LessonOf(newestFirst []Day, agent, note string) (Lesson, bool) {
	return LessonIn(Lessons(newestFirst), agent, note)
}

func LessonIn(all []Lesson, agent, note string) (Lesson, bool) {
	i := slices.IndexFunc(all, func(l Lesson) bool { return note != "" && l.Notes[agent] == note })
	if i < 0 {
		return Lesson{}, false
	}
	return all[i], true
}

func (l Lesson) Copies(notes map[string][]memoryapi.Note) map[string]string {
	out := map[string]string{}
	for agent, note := range l.Notes {
		if slices.ContainsFunc(notes[agent], func(n memoryapi.Note) bool { return n.ID == note && n.Source != SourceUser }) {
			out[agent] = note
		}
	}
	return out
}

func TidyOff(all []Day) (since time.Time, off bool) {
	var on time.Time
	for _, d := range all {
		if d.ByUser && len(d.Cards) == 0 && d.At.After(on) {
			on = d.At
		}
	}
	for _, d := range all {
		if d.Tidy == nil || d.Tidy.Undone == nil || !d.Tidy.Undone.After(on) {
			continue
		}
		if !off || d.Tidy.Undone.Before(since) {
			since, off = *d.Tidy.Undone, true
		}
	}
	return since, off
}

func UndoFirst(newestFirst []Day, day string) (Day, bool) {
	for _, d := range newestFirst {
		if d.ID == day {
			break
		}
		if d.Tidy.Stands() {
			return d, true
		}
	}
	return Day{}, false
}

func TidyRuns(all []Day) bool {
	return slices.ContainsFunc(all, func(d Day) bool { return d.Open() && d.Stage == StageTidy })
}

func (t *Tidy) Stands() bool {
	return t != nil && t.State == TidyApplied && t.Undone == nil
}

func PriceByStage(d Day, pieces []agentsapi.SpendPiece) map[string]float64 {
	out := map[string]float64{}
	for _, p := range pieces {
		if stage := d.stageAt(p.From); stage != "" {
			out[stage] += p.USD
		}
	}
	return out
}

func (d Day) stageAt(at time.Time) string {
	stages := slices.DeleteFunc(slices.Collect(maps.Keys(d.Times)), func(stage string) bool { return stage == StageDone })
	slices.SortFunc(stages, func(x, y string) int { return d.Times[x].Compare(d.Times[y]) })
	stage := ""
	for _, next := range stages {
		if stage != "" && d.Times[next].After(at) {
			break
		}
		stage = next
	}
	return stage
}
