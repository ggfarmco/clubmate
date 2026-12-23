package sdui

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"clubmate/pkg/lists"
)

const (
	ShapeWaited  = "waited"
	ShapeWork    = "work"
	ShapePause   = "pause"
	ShapeUnknown = "unknown"
	ShapeBack    = "back"
)

const (
	TimebarValues = "values"
	TimebarParts  = "parts"
)

const KindLimit = "limit"

var (
	TimeShapes   = []string{ShapeWaited, ShapeWork, ShapePause, ShapeUnknown}
	LegendShapes = []string{ShapeWaited, ShapeWork, ShapePause, ShapeUnknown, ShapeBack}
	TimeKinds    = []string{KindLimit}
)

type TimeSegment struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Shape string  `json:"shape"`
	Kind  string  `json:"kind,omitempty"`
}

type TimeRow struct {
	Shape  string  `json:"shape"`
	Kind   string  `json:"kind,omitempty"`
	Label  string  `json:"label"`
	Value  string  `json:"value,omitempty"`
	Detail string  `json:"detail,omitempty"`
	Bar    float64 `json:"bar,omitempty"`
	Amount string  `json:"amount,omitempty"`
	Was    string  `json:"was,omitempty"`
}

type TimeLine struct {
	Label string `json:"label"`
	Value string `json:"value,omitempty"`
	Spend string `json:"spend,omitempty"`
	Share string `json:"share,omitempty"`
}

type TimeVisit struct {
	Span  string `json:"span"`
	Value string `json:"value,omitempty"`
	Split string `json:"split,omitempty"`
	Spend string `json:"spend,omitempty"`
	Share string `json:"share,omitempty"`
	Times string `json:"times,omitempty"`
	StepSessions
}

type TimebarProps struct {
	Title    string
	Span     string
	Note     string
	Segments []TimeSegment
	Rows     []TimeRow
	Foot     *TimeLine
	Style    string
	Heads    []string
}

func Timebar(id, title, span string, segments []TimeSegment, rows []TimeRow) Node {
	return TimebarOf(id, TimebarProps{Title: title, Span: span, Segments: segments, Rows: rows})
}

func TimebarOf(id string, p TimebarProps) Node {
	props := map[string]any{"title": p.Title, "span": p.Span, "segments": lists.NonNil(p.Segments), "rows": lists.NonNil(p.Rows)}
	if p.Note != "" {
		props["note"] = p.Note
	}
	if p.Foot != nil {
		props["foot"] = p.Foot
	}
	if p.Style != "" {
		props["style"] = p.Style
	}
	if len(p.Heads) > 0 {
		props["heads"] = p.Heads
	}
	return withRows("timebar", id, props, barItems("total", p))
}

func barItems(first string, p TimebarProps) []Item {
	items := make([]Item, 0, len(p.Rows)+2)
	items = append(items, Item{ID: first, Label: p.Title, Detail: p.Span, Caption: p.Note})
	for i, r := range p.Rows {
		if r.Bar > 0 || r.Was != "" || p.Style == TimebarValues {
			items = append(items, Item{ID: "bar/" + strconv.Itoa(i+1), Label: r.Label, Detail: joinRow(r.Value, r.Amount, r.Was)})
			continue
		}
		label := r.Label
		if r.Value != "" {
			label = r.Value + " " + lowerFirst(r.Label)
		}
		id := cmp.Or(r.Kind, r.Shape)
		if slices.ContainsFunc(p.Rows[:i], func(o TimeRow) bool { return o.Shape == r.Shape && o.Kind == r.Kind }) {
			id += "/" + strconv.Itoa(i+1)
		}
		detail, caption, _ := strings.Cut(r.Detail, "\n")
		items = append(items, Item{ID: id, Label: label, Detail: detail, Caption: caption})
	}
	if p.Foot != nil {
		items = append(items, Item{ID: "foot", Label: p.Foot.Label, Detail: p.Foot.Value})
	}
	return items
}

func dollars(spend string) string {
	if spend == "" {
		return ""
	}
	return "$" + spend
}

func withRows(typ, id string, props map[string]any, items []Item) Node {
	list := List(id+"/rows", items, "")
	return Node{Type: typ, ID: id, Props: props, Fallback: &list}
}

func lowerFirst(text string) string {
	r, n := utf8.DecodeRuneInString(text)
	return strings.Replace(text, text[:n], string(unicode.ToLower(r)), 1)
}
