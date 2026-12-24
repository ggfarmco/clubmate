package dayretro

import (
	"context"
	"maps"
	"slices"
	"time"

	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/memoryapi"
)

const (
	readPart = "read"

	fullInputTries = 1
)

type Crew struct {
	Team   Team
	Agents []string
}

type TidyInput struct {
	Lists []TidyList
	Own   map[string][]memoryapi.Note
	Plan  []TidyItem
}

type TidyList struct {
	Role   string
	Agents []string
	Size   int
	Rows   []TidyLesson
	User   map[string][]string
}

type TidyLesson struct {
	Note   string
	Text   string
	Source string
	At     time.Time
	Agents []string
	Drift  map[string]string
	Fixed  bool
}

type tidyRead struct {
	At    time.Time         `json:"at"`
	Own   bool              `json:"own,omitempty"`
	Notes map[string]string `json:"notes"`
}

type memory struct {
	team  Team
	notes map[string][]memoryapi.Note
	rows  []lessonRow
}

type lessonRow struct {
	memoryapi.Note
	role   string
	key    string
	own    bool
	fixed  bool
	copies map[string]string
	known  map[string]string
	drift  map[string]string
}

func (m *Module) ReadTidy(ctx context.Context, ws, day string, crew Crew, notes Notes) (TidyInput, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return TidyInput{}, ErrNoDay
	}
	before, _, err := m.tidyRead(ctx, ws, day)
	if err != nil {
		return TidyInput{}, err
	}
	read := tidyRead{At: m.now(), Own: d.Runs[JobTidy].Tries <= fullInputTries, Notes: map[string]string{}}
	cur, err := notes.Read(ctx, ws, crew.Agents)
	if err != nil {
		return TidyInput{}, err
	}
	plan, err := m.tidyPlan(ctx, ws, d)
	if err != nil {
		return TidyInput{}, err
	}
	mem := memoryOf(crew.Team, cur, m.Days(ws))
	for _, r := range mem.rows {
		if r.own && !read.Own {
			continue
		}
		planned := slices.ContainsFunc(plan, func(it TidyItem) bool { return it.Note == r.ID || it.Into == r.ID })
		for agent, id := range r.copies {
			read.Notes[id] = noteMark(mem.note(agent, id))
			if old, known := before.Notes[id]; planned && known {
				read.Notes[id] = old
			}
		}
	}
	for _, it := range plan {
		if old, known := before.Notes[it.Note]; known {
			read.Notes[it.Note] = old
		}
	}
	if err := m.h.StorageSet(ctx, tidyKey(ws, day)+readPart, read); err != nil {
		return TidyInput{}, err
	}
	return mem.input(plan, read.Own), nil
}

func (m *Module) tidyRead(ctx context.Context, ws, day string) (tidyRead, bool, error) {
	var read tidyRead
	ok, err := m.h.StorageGet(ctx, tidyKey(ws, day)+readPart, &read)
	return read, ok, err
}

func (m *Module) tidyPlan(ctx context.Context, ws string, d Day) ([]TidyItem, error) {
	if d.Tidy == nil {
		return nil, nil
	}
	items, err := m.Plan(ctx, ws, d.ID, d.Tidy.Parts)
	return lastItems(items), err
}

func memoryOf(team Team, notes map[string][]memoryapi.Note, newestFirst []Day) memory {
	mem := memory{team: maps.Clone(team), notes: notes}
	if mem.team == nil {
		mem.team = Team{}
	}
	home := map[string]string{}
	for _, role := range slices.Backward(slices.Sorted(maps.Keys(team))) {
		for _, agent := range team[role] {
			home[agent] = role
		}
	}
	agents := slices.Sorted(maps.Keys(notes))
	for _, agent := range agents {
		if home[agent] == "" {
			home[agent], mem.team[agent] = agent, []string{agent}
		}
	}
	fixed := broughtBack(newestFirst)
	taken := map[string]bool{}
	for _, l := range Lessons(newestFirst) {
		r := lessonRow{role: l.Role, key: l.Key, copies: l.Copies(notes), known: l.Notes}
		if len(r.copies) == 0 {
			continue
		}
		for agent, id := range r.copies {
			if n := mem.note(agent, id); n.Source == SourceSelf {
				delete(r.copies, agent)
			}
			taken[id] = true
		}
		if _, stands := mem.team[r.role]; !stands && len(r.copies) > 0 {
			holders := slices.Sorted(maps.Keys(r.copies))
			i := slices.IndexFunc(holders, func(agent string) bool { return len(team[home[agent]]) > 0 })
			r.role = home[holders[max(i, 0)]]
		}
		mem.add(r, fixed)
	}
	first := !slices.ContainsFunc(newestFirst, func(d Day) bool { return d.Tidy.Stands() })
	same := map[string]int{}
	for _, agent := range agents {
		for _, n := range RankNotes(notes[agent]) {
			if n.Source == SourceUser || taken[n.ID] {
				continue
			}
			r := lessonRow{role: home[agent], own: n.Source == SourceSelf, copies: map[string]string{agent: n.ID}}
			if !r.own && first {
				mark := r.role + "\x00" + n.Text
				i, known := same[mark]
				if known && mem.rows[i].copies[agent] == "" {
					mem.rows[i].copies[agent] = n.ID
					mem.rows[i].fixed = mem.rows[i].fixed || fixed[n.ID]
					continue
				}
				same[mark] = len(mem.rows)
			}
			mem.add(r, fixed)
		}
	}
	return mem
}

func (mem *memory) add(r lessonRow, fixed map[string]bool) {
	if len(r.copies) == 0 {
		return
	}
	for _, agent := range slices.Sorted(maps.Keys(r.copies)) {
		n := mem.note(agent, r.copies[agent])
		r.fixed = r.fixed || fixed[n.ID]
		if r.ID == "" {
			r.Note = n
			continue
		}
		if n.Text != r.Text {
			if r.drift == nil {
				r.drift = map[string]string{}
			}
			r.drift[agent] = n.Text
		}
	}
	mem.rows = append(mem.rows, r)
}

func (mem memory) note(agent, id string) memoryapi.Note {
	i := slices.IndexFunc(mem.notes[agent], func(n memoryapi.Note) bool { return n.ID == id })
	if i < 0 {
		return memoryapi.Note{}
	}
	return mem.notes[agent][i]
}

func (mem memory) row(id string) (lessonRow, bool) {
	i := slices.IndexFunc(mem.rows, func(r lessonRow) bool { return id != "" && r.ID == id })
	if i < 0 {
		return lessonRow{}, false
	}
	return mem.rows[i], true
}

func (mem memory) input(plan []TidyItem, own bool) TidyInput {
	in := TidyInput{Plan: plan}
	for _, role := range slices.Sorted(maps.Keys(mem.team)) {
		list := TidyList{Role: role, Agents: slices.Sorted(slices.Values(mem.team[role])), User: map[string][]string{}}
		for _, r := range mem.rows {
			if r.own || r.role != role {
				continue
			}
			list.Size += len([]rune(r.Text))
			list.Rows = append(list.Rows, TidyLesson{Note: r.ID, Text: r.Text, Source: r.Source, At: r.At, Agents: slices.Sorted(maps.Keys(r.copies)), Drift: r.drift, Fixed: r.fixed})
		}
		for _, agent := range list.Agents {
			for _, n := range mem.notes[agent] {
				if n.Source == SourceUser {
					list.User[agent] = append(list.User[agent], n.Text)
				}
			}
		}
		in.Lists = append(in.Lists, list)
	}
	if !own {
		return in
	}
	in.Own = map[string][]memoryapi.Note{}
	for _, r := range mem.rows {
		if r.own {
			for agent := range r.copies {
				in.Own[agent] = append(in.Own[agent], r.Note)
			}
		}
	}
	return in
}

func broughtBack(all []Day) map[string]bool {
	out := map[string]bool{}
	for _, d := range all {
		if d.Tidy != nil {
			for note := range d.Tidy.Back {
				out[note] = true
			}
		}
	}
	return out
}

func noteMark(n memoryapi.Note) string {
	return hashOf(longHash, n.Source, n.Text)
}

func lastItems(items []TidyItem) []TidyItem {
	var out []TidyItem
	for i, it := range items {
		if !slices.ContainsFunc(items[i+1:], func(later TidyItem) bool { return later.Note == it.Note }) {
			out = append(out, it)
		}
	}
	return out
}

func (d Day) tidyJob() council.Seat { return d.Runs[JobTidy] }
