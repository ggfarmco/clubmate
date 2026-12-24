package dayretro

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strconv"
	"time"

	"clubmate/plugins/factory/internal/council"
	"clubmate/plugins/internal/memoryapi"
)

const (
	opTidy = ":tidy"

	applyLimit = 15 * time.Second
	firstPause = 10 * time.Minute
	mostPause  = 2 * time.Hour
	mostApply  = 10
	ideaTries  = 3

	whyNoMemory = "the memory did not take the changes: "
)

type tidyMeta struct {
	Items   int             `json:"items"`
	Sizes   map[string]Size `json:"sizes"`
	Lessons []Lesson        `json:"lessons,omitempty"`
	Ideas   []Idea          `json:"ideas,omitempty"`
	Left    []string        `json:"left,omitempty"`
	Own     int             `json:"own,omitempty"`
}

func (m *Module) ApplyTidy(ctx context.Context, ws, day string, crew Crew, notes Notes, tasks Backlog) (Day, error) {
	d, ok := m.Day(ws, day)
	if !ok {
		return Day{}, ErrNoDay
	}
	if m.TidyStep(d) != TidyApply {
		return d, nil
	}
	meta, err := m.applyTidy(ctx, ws, d, crew, notes, tasks)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return Day{}, err
		}
		keep, cancel := context.WithTimeout(context.WithoutCancel(ctx), keepTimeout)
		defer cancel()
		return Day{}, errors.Join(err, m.applyLater(keep, ws, d, err))
	}
	return m.change(ctx, ws, day, d.Place(), func(d *Day) error {
		if m.TidyStep(*d) != TidyApply {
			return errNoChange
		}
		var applied []TidyItem
		if _, err := m.h.StorageGet(ctx, tidyKey(ws, day)+strconv.Itoa(d.Tidy.Parts), &applied); err != nil {
			return err
		}
		if err := m.PutPlan(ctx, ws, day, 0, applied); err != nil {
			return err
		}
		d.Tidy.State, d.Tidy.RetryAt, d.Tidy.Parts = TidyApplied, nil, 1
		d.Tidy.Items, d.Tidy.Sizes, d.Tidy.Left, d.Tidy.Own = meta.Items, meta.Sizes, meta.Left, meta.Own
		d.Lessons, d.Ideas = append(d.Lessons, meta.Lessons...), append(d.Ideas, meta.Ideas...)
		d.enter(StageDone, m.now())
		return nil
	})
}

func (m *Module) applyTidy(ctx context.Context, ws string, d Day, crew Crew, notes Notes, tasks Backlog) (tidyMeta, error) {
	read, _, err := m.tidyRead(ctx, ws, d.ID)
	if err != nil {
		return tidyMeta{}, err
	}
	plan, err := m.tidyPlan(ctx, ws, d)
	if err != nil {
		return tidyMeta{}, err
	}
	cur, err := notes.Read(ctx, ws, crew.Agents)
	if err != nil {
		return tidyMeta{}, err
	}
	ideas, err := m.tidyIdeas(ctx, ws, d, memoryOf(crew.Team, cur, m.Days(ws)), plan, read, tasks)
	if err != nil {
		return tidyMeta{}, err
	}
	raw, err := notes.Change(ctx, ws, crew.Agents, opPrefix+d.ID+opTidy, applyLimit, func(cur map[string][]memoryapi.Note) (string, error) {
		out := memoryOf(crew.Team, cur, m.Days(ws)).tidied(d, plan, read)
		if err := m.keepTidied(ctx, ws, d, out); err != nil {
			return "", err
		}
		maps.Copy(cur, out.Notes)
		meta, err := json.Marshal(tidyMeta{Items: len(out.Items), Sizes: out.Sizes, Lessons: out.Lessons, Ideas: ideas, Left: out.Left, Own: out.Own})
		return string(meta), err
	})
	if err != nil {
		return tidyMeta{}, err
	}
	var meta tidyMeta
	if err := json.Unmarshal([]byte(raw), &meta); err != nil {
		return tidyMeta{}, fmt.Errorf("%w: %w", errOldLessons, err)
	}
	return meta, nil
}

func (m *Module) keepTidied(ctx context.Context, ws string, d Day, out tidied) error {
	if err := m.PutPlan(ctx, ws, d.ID, d.Tidy.Parts, out.Items); err != nil {
		return err
	}
	for agent := range out.Notes {
		if err := m.PutImages(ctx, ws, d.ID, agent, out.Images[agent]); err != nil {
			return err
		}
	}
	return nil
}

func (m *Module) tidyIdeas(ctx context.Context, ws string, d Day, mem memory, plan []TidyItem, read tidyRead, tasks Backlog) ([]Idea, error) {
	var out []Idea
	for _, it := range mem.standing(plan, read) {
		if it.Do != DoIdea {
			continue
		}
		idea := Idea{Topic: it.Note, Text: it.Text}
		if r, _ := mem.row(it.Note); idea.Text == "" {
			idea.Text = r.Text
		}
		task, err := addIdea(ctx, ws, d, idea, nil, tasks)
		if err != nil && d.Tidy.Tries < ideaTries {
			return nil, fmt.Errorf("idea of %s: %w", it.Note, err)
		}
		if err != nil {
			idea.Why = whyNoIdea + err.Error()
		}
		idea.Task = task
		out = append(out, idea)
	}
	return out, nil
}

func (m *Module) applyLater(ctx context.Context, ws string, d Day, cause error) error {
	_, err := m.change(ctx, ws, d.ID, d.Place(), func(d *Day) error {
		if d.tidyJob().State != council.SeatIn {
			return errNoChange
		}
		d.Tidy.Tries++
		if d.Tidy.Tries >= mostApply {
			d.failTidy(whyNoMemory + cause.Error())
			d.enter(StageDone, m.now())
			return nil
		}
		at := m.now().Add(min(firstPause<<(d.Tidy.Tries-1), mostPause))
		d.Tidy.RetryAt = &at
		return nil
	})
	return err
}
