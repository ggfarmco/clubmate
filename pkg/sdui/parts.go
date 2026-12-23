package sdui

import (
	"cmp"

	"clubmate/pkg/lists"
)

const (
	PartRowPart     = "part"
	PartRowFinished = "finished"
	PartRowLeft     = "left"

	PartDone    = "done"
	PartWork    = "work"
	PartWait    = "wait"
	PartAsks    = "ask"
	PartBlocked = "bad"
	PartStopped = "stop"
	PartLeft    = "drop"
	PartAgrees  = "agree"
	PartRemarks = "remarks"
	PartAgainst = "against"
	PartQueued  = "queue"
	PartMissing = "missing"
)

var (
	PartRowKinds = []string{PartRowPart, PartRowFinished, PartRowLeft}
	PartTones    = []string{PartDone, PartWork, PartWait, PartAsks, PartBlocked, PartStopped, PartLeft, PartAgrees, PartRemarks, PartAgainst, PartQueued, PartMissing}
)

type PartsProps struct {
	Title, Summary, Note, Foot string
	Columns                    []string
	Selected                   string
	Folded                     bool
	StateRight                 bool
	Acts                       []PartAct
	Rows                       []PartRow
	Open, Act                  string
}

type PartRow struct {
	ID      string    `json:"id"`
	Kind    string    `json:"kind"`
	Number  string    `json:"number,omitempty"`
	Title   string    `json:"title"`
	State   string    `json:"state,omitempty"`
	Tone    string    `json:"tone,omitempty"`
	Planned string    `json:"planned,omitempty"`
	Written string    `json:"written,omitempty"`
	From    string    `json:"from,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Cut     int       `json:"cut,omitempty"`
	Change  string    `json:"change,omitempty"`
	Way     string    `json:"way,omitempty"`
	Over    bool      `json:"over,omitempty"`
	Opened  bool      `json:"opened,omitempty"`
	Acts    []PartAct `json:"acts,omitempty"`
	Rows    []PartRow `json:"rows,omitempty"`
}

type PartAct struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Confirm string `json:"confirm,omitempty"`
	Message string `json:"message,omitempty"`
	Variant string `json:"variant,omitempty"`
	Icon    string `json:"icon,omitempty"`
	Key     string `json:"key,omitempty"`
}

func Parts(id string, p PartsProps) Node {
	props := map[string]any{"title": p.Title, "rows": lists.NonNil(p.Rows)}
	for name, text := range map[string]string{"summary": p.Summary, "note": p.Note, "foot": p.Foot, "selected": p.Selected, "open": p.Open, "act": p.Act} {
		withOptional(props, name, text)
	}
	if p.Folded {
		props["folded"] = true
	}
	if p.StateRight {
		props["stateRight"] = true
	}
	if len(p.Columns) > 0 {
		props["columns"] = p.Columns
	}
	if len(p.Acts) > 0 {
		props["acts"] = p.Acts
	}
	items := []Item{{ID: "title", Label: joinRow(p.Title, p.Summary), Section: true}}
	if p.Note != "" {
		items = append(items, Item{ID: "note", Label: p.Note, Disabled: true})
	}
	for _, r := range p.Rows {
		items = append(items, r.item())
		for _, nested := range r.Rows {
			items = append(items, nested.item())
		}
	}
	n := withRows("parts", id, props, items)
	if p.Open != "" {
		n.Fallback.Props["action"] = p.Open
	}
	return n
}

func (r PartRow) item() Item {
	label := r.Title
	if r.Number != "" {
		label = r.Number + " " + r.Title
	}
	var lines []string
	if r.Planned != "" {
		lines = append(lines, "plan "+r.Planned+" lines")
	}
	if r.Written != "" {
		lines = append(lines, "written "+r.Written)
	}
	return Item{ID: r.ID, Label: label, Detail: r.State, Caption: cmp.Or(joinRow(lines...), r.Detail)}
}
