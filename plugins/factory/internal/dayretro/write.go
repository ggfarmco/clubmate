package dayretro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"clubmate/plugins/internal/memoryapi"
)

const (
	opPrefix  = "day:"
	opLessons = ":lessons"

	whyNoIdea = "the backlog did not take it: "
)

var errOldLessons = errors.New("the stored answer of the memory for these lessons is not readable")

type Writing struct {
	Team    Team
	Numbers map[string]string
	GiveUp  bool
}

func (m *Module) Write(ctx context.Context, ws, day string, w Writing, notes Notes, tasks Backlog) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	if d.Stage != StageWrite {
		return d, nil
	}
	lessons, ideas := d.decided(w.Team)
	lessons, err := m.writeLessons(ctx, ws, d, lessons, notes)
	if err != nil {
		return Day{}, fmt.Errorf("lessons: %w", err)
	}
	for i := range ideas {
		task, err := addIdea(ctx, ws, d, ideas[i], w.Numbers, tasks)
		if err != nil && !w.GiveUp {
			return Day{}, fmt.Errorf("idea of topic %s: %w", ideas[i].Topic, err)
		}
		if err != nil {
			ideas[i].Why = whyNoIdea + err.Error()
		}
		ideas[i].Task = task
	}
	return m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		d.Lessons, d.Ideas = lessons, ideas
		d.enter(StageTidy, m.now())
		return nil
	})
}

func (m *Module) writeLessons(ctx context.Context, ws string, d Day, lessons []Lesson, notes Notes) ([]Lesson, error) {
	agents := agentsOf(lessons)
	if len(agents) == 0 {
		return lessons, nil
	}
	meta, err := notes.Change(ctx, ws, agents, opPrefix+d.ID+opLessons, 0, func(cur map[string][]memoryapi.Note) (string, error) {
		written, err := json.Marshal(addLessons(cur, lessons, d.Source(), m.now()))
		return string(written), err
	})
	if err != nil {
		return nil, err
	}
	var written []Lesson
	if err := json.Unmarshal([]byte(meta), &written); err != nil {
		return nil, fmt.Errorf("%w: %w", errOldLessons, err)
	}
	return written, nil
}

func addIdea(ctx context.Context, ws string, d Day, i Idea, numbers map[string]string, tasks Backlog) (int, error) {
	if task, err := tasks.Find(ctx, ws, d.ideaMark(i)); err != nil || task > 0 {
		return task, err
	}
	title, text := d.ideaTask(i, numbers)
	return tasks.Add(ctx, ws, title, text)
}
