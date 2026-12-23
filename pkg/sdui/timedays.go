package sdui

import (
	"strconv"
	"strings"

	"clubmate/pkg/lists"
)

type TimeSpan struct {
	From float64 `json:"from"`
	To   float64 `json:"to"`
}

type TimeDay struct {
	Label     string     `json:"label"`
	Long      string     `json:"long,omitempty"`
	Main      bool       `json:"main,omitempty"`
	Title     string     `json:"title"`
	Work      string     `json:"work"`
	Stopped   string     `json:"stopped"`
	WorkSpans []TimeSpan `json:"workSpans,omitempty"`
	StopSpans []TimeSpan `json:"stopSpans,omitempty"`
}

type StopItem struct {
	ID       string       `json:"id"`
	Title    string       `json:"title"`
	Value    string       `json:"value"`
	Lines    []string     `json:"lines,omitempty"`
	Expanded bool         `json:"expanded,omitempty"`
	Note     string       `json:"note,omitempty"`
	Facts    []TimeLine   `json:"facts,omitempty"`
	Members  []StopMember `json:"members,omitempty"`
}

type StopMember struct {
	ID     string `json:"id"`
	Title  string `json:"title"`
	Detail string `json:"detail,omitempty"`
	Gone   bool   `json:"gone,omitempty"`
}

type StopMore struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Expanded bool   `json:"expanded,omitempty"`
}

type TimeDaysProps struct {
	Label     string
	Value     string
	Live      bool
	Lines     []string
	Hints     []string
	Month     string
	WorkLabel string
	Days      []TimeDay
	Stops     []StopItem
	More      *StopMore
	Open      string
	Table     *Node
}

func TimeDays(id string, p TimeDaysProps) Node {
	soFar := ""
	if p.Live {
		soFar = " so far"
	}
	props := map[string]any{
		"title": joinRow(p.Label, p.Value) + soFar, "stopLabel": p.Label, "workLabel": p.WorkLabel,
		"days": lists.NonNil(p.Days), "stops": lists.NonNil(p.Stops),
	}
	if len(p.Lines) > 0 {
		props["lines"] = p.Lines
	}
	if len(p.Hints) > 0 {
		props["hints"] = p.Hints
	}
	if p.Month != "" {
		props["month"] = p.Month
	}
	if p.Open != "" {
		props["open"] = p.Open
	}
	setPart(props, "more", p.More)

	label := p.Label
	if p.Value != "" {
		label = p.Value + " " + lowerFirst(p.Label)
	}
	total := Item{ID: "total", Label: label + soFar, Detail: joinRow(p.Lines...)}
	n := withRows("timedays", id, props, append([]Item{total}, stopItems(p.Stops, p.More)...))
	if p.Table != nil {
		n.Children = []Node{*p.Table}
	}
	return n
}

func stopItems(stops []StopItem, more *StopMore) []Item {
	items := make([]Item, 0, len(stops)+1)
	for i, s := range stops {
		item := Item{ID: "stop/" + strconv.Itoa(i+1), Label: joinRow(s.Title, s.Value)}
		if len(s.Lines) > 0 {
			item.Detail, item.Caption = s.Lines[0], strings.Join(s.Lines[1:], RowSeparator)
		}
		items = append(items, item)
	}
	if more != nil && !more.Expanded {
		items = append(items, Item{ID: "more", Label: more.Label})
	}
	return items
}
