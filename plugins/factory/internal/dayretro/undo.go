package dayretro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"clubmate/plugins/internal/memoryapi"
)

const opUndo = ":undo"

var (
	ErrNoTidy    = errors.New("this daily retro has no cleanup that can be taken back")
	ErrTidyGone  = errors.New("the lessons from before this cleanup are deleted after 60 days, so it can no longer be taken back")
	ErrTidyRuns  = errors.New("a cleanup runs now: take this one back when it ends")
	ErrTidyFirst = errors.New("a later cleanup stands: take that one back first")
	ErrDayRuns   = errors.New("a daily retro runs now: start the cleanup when it ends")
)

type Undone struct {
	Back int        `json:"back"`
	Kept []KeptNote `json:"kept"`
}

type KeptNote struct {
	Note  string `json:"note"`
	Agent string `json:"agent"`
}

func (m *Module) UndoTidy(ctx context.Context, ws, day string, crew Crew, notes Notes) (Undone, error) {
	d, err := m.tidiedDay(ws, day)
	if err != nil {
		return Undone{}, err
	}
	if _, later := UndoFirst(m.Days(ws), day); later {
		return Undone{}, ErrTidyFirst
	}
	if TidyRuns(m.Days(ws)) {
		return Undone{}, ErrTidyRuns
	}
	agents, list, err := m.imagesOf(ctx, ws, d, crew)
	if err != nil {
		return Undone{}, err
	}
	raw, err := notes.Change(ctx, ws, agents, opPrefix+day+opUndo, applyLimit, func(cur map[string][]memoryapi.Note) (string, error) {
		out := Undone{}
		for _, agent := range agents {
			u := undoAll(cur[agent], list[agent], d.Tidy.Back)
			cur[agent] = u.notes
			out.add(agent, u)
		}
		meta, err := json.Marshal(out)
		return string(meta), err
	})
	if err != nil {
		return Undone{}, err
	}
	var out Undone
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		return Undone{}, fmt.Errorf("%w: %w", errOldLessons, err)
	}
	_, err = m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		if !d.Tidy.Stands() {
			return errNoChange
		}
		at := m.now()
		d.Tidy.Undone = &at
		for _, k := range out.Kept {
			d.Tidy.Kept = append(d.Tidy.Kept, k.Note)
		}
		d.Lessons = slices.DeleteFunc(d.Lessons, func(l Lesson) bool { return l.Topic == "" })
		return nil
	})
	return out, err
}

func (m *Module) BringBack(ctx context.Context, ws, day string, ids []string, crew Crew, notes Notes) (Undone, error) {
	d, err := m.tidiedDay(ws, day)
	if err != nil {
		return Undone{}, err
	}
	agents, list, err := m.imagesOf(ctx, ws, d, crew)
	if err != nil {
		return Undone{}, err
	}
	var unknown []string
	for _, id := range ids {
		had := func(img Image) bool { return img.Note == id && img.Before != nil }
		if !slices.ContainsFunc(agents, func(agent string) bool { return slices.ContainsFunc(list[agent], had) }) {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		return Undone{}, fmt.Errorf("invalid_params: this cleanup took or changed no note %s", strings.Join(unknown, ", "))
	}
	agents = slices.DeleteFunc(agents, func(agent string) bool {
		return !slices.ContainsFunc(list[agent], func(img Image) bool { return slices.Contains(ids, img.Note) })
	})
	now := m.now().Truncate(time.Millisecond)
	var back []string
	out := Undone{}
	if _, err := notes.Change(ctx, ws, agents, "", applyLimit, func(cur map[string][]memoryapi.Note) (string, error) {
		for _, agent := range agents {
			u := undoSome(cur[agent], list[agent], ids, now)
			cur[agent], back = u.notes, append(back, u.back...)
			out.add(agent, u)
		}
		return "", nil
	}); err != nil {
		return Undone{}, err
	}
	if len(back) == 0 {
		return out, nil
	}
	_, err = m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		if d.Tidy.Back == nil {
			d.Tidy.Back = map[string]time.Time{}
		}
		for _, id := range back {
			d.Tidy.Back[id] = now
		}
		return nil
	})
	return out, err
}

func (out *Undone) add(agent string, u undone) {
	out.Back += len(u.back)
	for _, note := range u.kept {
		out.Kept = append(out.Kept, KeptNote{Note: note, Agent: agent})
	}
}

func (m *Module) tidiedDay(ws, day string) (Day, error) {
	d, ok := m.Day(ws, day)
	switch {
	case !ok:
		return Day{}, ErrNoDay
	case !d.Tidy.Stands():
		return Day{}, ErrNoTidy
	case d.Dropped:
		return Day{}, ErrTidyGone
	}
	return d, nil
}

func (m *Module) imagesOf(ctx context.Context, ws string, d Day, crew Crew) ([]string, map[string][]Image, error) {
	list := map[string][]Image{}
	for agent := range d.Tidy.Sizes {
		if !slices.Contains(crew.Agents, agent) {
			continue
		}
		images, err := m.Images(ctx, ws, d.ID, agent)
		if err != nil {
			return nil, nil, err
		}
		if len(images) > 0 {
			list[agent] = images
		}
	}
	return slices.Sorted(maps.Keys(list)), list, nil
}
