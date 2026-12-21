package sdui

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	ShapeWaited  = "waited"
	ShapeWork    = "work"
	ShapePause   = "pause"
	ShapeUnknown = "unknown"
	ShapeBack    = "back"
)

var (
	TimeShapes   = []string{ShapeWaited, ShapeWork, ShapePause, ShapeUnknown}
	LegendShapes = []string{ShapeWaited, ShapeWork, ShapePause, ShapeUnknown, ShapeBack}
)

type TimeSegment struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Shape string  `json:"shape"`
}

type TimeRow struct {
	Shape  string `json:"shape"`
	Label  string `json:"label"`
	Value  string `json:"value,omitempty"`
	Detail string `json:"detail,omitempty"`
}

type TimeLine struct {
	Label string `json:"label"`
	Value string `json:"value,omitempty"`
}

type TimeVisit struct {
	Span  string `json:"span"`
	Value string `json:"value,omitempty"`
	Split string `json:"split,omitempty"`
}

func Timebar(id, title, span string, segments []TimeSegment, rows []TimeRow) Node {
	items := make([]Item, 0, len(rows)+1)
	items = append(items, Item{ID: "total", Label: title, Detail: span})
	for _, r := range rows {
		label := r.Label
		if r.Value != "" {
			label = r.Value + " " + lowerFirst(r.Label)
		}
		items = append(items, Item{ID: r.Shape, Label: label, Detail: r.Detail})
	}
	return withRows("timebar", id, map[string]any{"title": title, "span": span, "segments": nonNil(segments), "rows": nonNil(rows)}, items)
}

func withRows(typ, id string, props map[string]any, items []Item) Node {
	list := List(id+"/rows", items, "")
	return Node{Type: typ, ID: id, Props: props, Fallback: &list}
}

func lowerFirst(text string) string {
	r, n := utf8.DecodeRuneInString(text)
	return strings.Replace(text, text[:n], string(unicode.ToLower(r)), 1)
}
