package sdui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/lists"
	"clubmate/pkg/texts"
)

const (
	StepDone    = "done"
	StepSkipped = "skipped"
	StepHere    = "here"
	StepWaits   = "waits"
	StepBlocked = "blocked"
	StepAhead   = "ahead"

	StepUnvisited = "unvisited"
)

var StepStates = []string{StepDone, StepSkipped, StepHere, StepWaits, StepBlocked, StepAhead, StepUnvisited}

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

	Time   string      `json:"time,omitempty"`
	Count  string      `json:"count,omitempty"`
	Split  string      `json:"split,omitempty"`
	Fold   string      `json:"fold,omitempty"`
	Parts  []TimeLine  `json:"parts,omitempty"`
	Visits []TimeVisit `json:"visits,omitempty"`

	Spend string     `json:"spend,omitempty"`
	Share string     `json:"share,omitempty"`
	Usage string     `json:"usage,omitempty"`
	Plain bool       `json:"plain,omitempty"`
	Tail  []TimeLine `json:"tail,omitempty"`
	Times string     `json:"times,omitempty"`

	Tag string `json:"tag,omitempty"`
	StepMarks
	StepSessions
}

type StepLink struct {
	Open     string `json:"open,omitempty"`
	Selected bool   `json:"selected,omitempty"`
	Help     string `json:"help,omitempty"`
}

type StepSession struct {
	Label string `json:"label"`
	StepLink
}

type StepSessions struct {
	StepLink
	Sessions []StepSession `json:"sessions,omitempty"`
}

func Route(id string, steps []RouteStep) Node {
	return withRows("route", id, map[string]any{"steps": lists.NonNil(steps)}, routeRows(steps))
}

func RouteTitled(id, title string, steps []RouteStep) Node {
	rows := append([]Item{{ID: "title", Label: title, Section: true}}, routeRows(steps)...)
	return withRows("route", id, map[string]any{"title": title, "steps": lists.NonNil(steps)}, rows)
}

func RouteTable(id, title string, columns []string, steps []RouteStep) Node {
	n := RouteTitled(id, title, steps)
	if len(columns) > 0 {
		n.Props["columns"] = columns
	}
	return n
}

func WithStepTimes(n Node, action string) Node {
	return withProp(n, "action", action)
}

func WithStepOpen(n Node, action string) Node {
	return withProp(n, "open", action)
}

func routeRows(steps []RouteStep) []Item {
	rows := make([]Item, 0, len(steps))
	for _, s := range steps {
		rows = append(rows, s.row())
		word := "Visit "
		if s.Plain {
			word = "Run "
		}
		for i, v := range s.Visits {
			rows = append(rows, Item{ID: s.ID + "/visit/" + strconv.Itoa(i+1), Label: word + strconv.Itoa(i+1) + RowSeparator + v.Span, Detail: joinRow(v.Value, dollars(v.Spend), v.Share, v.Split)})
		}
		for i, l := range s.Tail {
			rows = append(rows, l.item(s.ID+"/tail/"+strconv.Itoa(i+1)))
		}
		for i, l := range s.Parts {
			rows = append(rows, l.item(s.ID+"/part/"+strconv.Itoa(i+1)))
		}
	}
	return rows
}

func (l TimeLine) item(id string) Item {
	return Item{ID: id, Label: l.Label, Detail: joinRow(l.Value, dollars(l.Spend), l.Share)}
}

func (s RouteStep) row() Item {
	if s.Plain {
		return Item{ID: s.ID, Label: joinRow(s.Label, s.Count), Detail: joinRow(dollars(s.Spend), s.Share), Caption: joinRow(s.Split, s.Usage)}
	}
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
		row.Icon, row.Tone, word = "xmark.circle", "danger", "stuck"
	case StepUnvisited:
		row.Icon, row.Faint, word = "circle.dashed", true, "Not visited"
	default:
		row.Icon = "circle"
	}
	if s.Time != "" || s.Spend != "" {
		if s.State == StepDone {
			word = ""
		}
		row.Detail, row.Caption = joinRow(s.Time, dollars(s.Spend), s.Share, s.Count, cmp.Or(s.Note, word)), joinRow(s.Split, s.Usage, s.Back, s.Gate)
		return row
	}
	lines := slices.DeleteFunc([]string{cmp.Or(s.Note, word), s.Usage, s.Back, s.Gate}, func(line string) bool { return line == "" })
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
			rows[i].Caption = texts.OneLine(row.Excerpt, storeExcerptLen)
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
