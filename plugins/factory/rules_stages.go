package main

import (
	"slices"

	"clubmate/pkg/sdui"
)

// sentBack says that an entry of the timeline put the card back into step: a move back to it, or another pass that stayed there.
func (e Entry) sentBack(step string) bool {
	switch e.Kind {
	case entryMove:
		return e.Back && e.To == step
	case entryVerdict:
		return e.Text == verdictRevise && e.Step == step && (e.To == "" || e.To == step)
	}
	return false
}

// boardStage is a column of the board with its steps.
type boardStage struct {
	Column
	steps []string
}

func (s boardStage) visited(visits []timeVisit) bool {
	return slices.ContainsFunc(visits, func(v timeVisit) bool { return slices.Contains(s.steps, v.Step) })
}

// round counts how often the card came into this stage: once, and again after each return. The first round has no number.
func (s boardStage) round(entries []Entry) int {
	n := 1
	for _, e := range entries {
		if slices.ContainsFunc(s.steps, e.sentBack) {
			n++
		}
	}
	if n == 1 {
		return 0
	}
	return n
}

// boardStages are the columns of the board that hold steps, in the order of the board. The last column is no stage: a card that is there is done.
func boardStages(b Board) []boardStage {
	var out []boardStage
	for _, col := range b.Columns {
		s := boardStage{Column: col}
		for _, step := range b.Steps {
			if step.Column == col.ID {
				s.steps = append(s.steps, step.ID)
			}
		}
		if len(s.steps) > 0 && col.Kind != columnDone {
			out = append(out, s)
		}
	}
	return out
}

func stagesOf(b Board, c Card, visits []timeVisit, entries []Entry) []sdui.Stage {
	stages := boardStages(b)
	now := slices.IndexFunc(stages, func(s boardStage) bool { return slices.Contains(s.steps, c.Step) })
	passed := now
	if closed(c.State) || now < 0 {
		now, passed = -1, 0
		if c.State == stateDone {
			passed = len(stages)
		}
	}
	out := make([]sdui.Stage, 0, len(stages))
	for i, s := range stages {
		stage := sdui.Stage{ID: s.ID, Title: columnTitle(s.Column), State: sdui.StageAhead}
		switch {
		case i == now:
			stage.State, stage.Round = sdui.StageNow, s.round(entries)
		case i < passed && len(visits) > 0 && !s.visited(visits):
			stage.State = sdui.StageSkipped
		case i < passed:
			stage.State = sdui.StagePassed
		}
		out = append(out, stage)
	}
	return out
}
