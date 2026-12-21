package sdui

import (
	"cmp"
	"slices"
	"strings"
)

const (
	StepDone    = "done"
	StepSkipped = "skipped"
	StepHere    = "here"
	StepWaits   = "waits"
	StepBlocked = "blocked"
	StepAhead   = "ahead"
)

var StepStates = []string{StepDone, StepSkipped, StepHere, StepWaits, StepBlocked, StepAhead}

const (
	RowSeparator    = " · "
	storeExcerptLen = 200
)

type RouteStep struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	Role  string `json:"role,omitempty"`
	State string `json:"state"`
	Note  string `json:"note,omitempty"`
	Back  string `json:"back,omitempty"`
	Gate  string `json:"gate,omitempty"`
}

func Route(id string, steps []RouteStep) Node {
	rows := make([]Item, len(steps))
	for i, s := range steps {
		rows[i] = s.row()
	}
	list := List(id+"/rows", rows, "")
	return Node{Type: "route", ID: id, Props: map[string]any{"steps": nonNil(steps)}, Fallback: &list}
}

func (s RouteStep) row() Item {
	row := Item{ID: s.ID, Label: joinRow(s.Label, s.Role)}
	word := ""
	switch s.State {
	case StepDone:
		row.Icon, word = "checkmark.circle", "done"
	case StepSkipped:
		row.Icon, word = "arrow.uturn.right", "skipped"
	case StepHere:
		row.Icon, word = "play.circle", "here"
	case StepWaits:
		row.Icon, row.Tone, word = "bubble.left", "warning", "waits for you"
		if s.Gate != "" {
			row.Icon = "checkmark.shield"
		}
	case StepBlocked:
		row.Icon, row.Tone, word = "xmark.circle", "danger", "blocked"
	default:
		row.Icon = "circle"
	}
	lines := slices.DeleteFunc([]string{cmp.Or(s.Note, word), s.Back, s.Gate}, func(line string) bool { return line == "" })
	if len(lines) > 0 {
		row.Detail, row.Caption = lines[0], joinRow(lines[1:]...)
	}
	return row
}

func storeRows(items []Item) []Item {
	if !slices.ContainsFunc(items, func(i Item) bool { return i.Lead != "" || i.Excerpt != "" || len(i.Cells) > 0 }) {
		return items
	}
	rows := slices.Clone(items)
	for i, row := range rows {
		if row.Lead != "" {
			rows[i].Detail = joinRow(row.Lead, row.Detail)
		}
		if row.Excerpt != "" && row.Caption == "" {
			rows[i].Caption = oneLine(row.Excerpt, storeExcerptLen)
		}
		if len(row.Cells) > 0 && !row.Section && row.Detail == "" {
			rows[i].Detail = joinRow(row.Cells[0].Text, row.Cells[0].Detail)
			var rest []string
			for _, c := range row.Cells[1:] {
				rest = append(rest, c.Text, c.Detail)
			}
			rows[i].Caption = joinRow(rest...)
		}
	}
	return rows
}

func joinRow(parts ...string) string {
	return strings.Join(slices.DeleteFunc(slices.Clone(parts), func(p string) bool { return p == "" }), RowSeparator)
}

func oneLine(text string, limit int) string {
	line := []rune(strings.Join(strings.Fields(text), " "))
	if len(line) <= limit {
		return string(line)
	}
	return string(line[:limit-1]) + "…"
}
