package asking

import (
	"maps"
	"slices"
	"time"
)

const (
	pageEnd    = "end"
	pagePutOff = "putOff"
)

type Pass struct {
	Open     bool     `json:"open,omitempty"`
	From     string   `json:"from,omitempty"`
	Current  string   `json:"current,omitempty"`
	Known    []string `json:"known,omitempty"`
	Later    []string `json:"later,omitempty"`
	Seen     Marks    `json:"seen,omitempty"`
	Answered int      `json:"answered,omitempty"`
	Last     string   `json:"last,omitempty"`
	Items    bool     `json:"items,omitempty"`
	Form     string   `json:"form,omitempty"`
	Back     string   `json:"back,omitempty"`
	More     int      `json:"more,omitempty"`
	Whole    bool     `json:"whole,omitempty"`
	Note     string   `json:"note,omitempty"`
	Rev      int      `json:"rev,omitempty"`
	Pick     string   `json:"pick,omitempty"`
	Err      string   `json:"err,omitempty"`
	Gone     bool     `json:"gone,omitempty"`
	Shown    Shown    `json:"shown,omitzero"`

	turn int
}

type Draft struct {
	Step  string
	Level int
	Note  string
	Rev   int
}

type Marks map[string]time.Time

type Shown struct {
	Kind    string   `json:"kind,omitempty"`
	Session string   `json:"session,omitempty"`
	Request string   `json:"request,omitempty"`
	Card    string   `json:"card,omitempty"`
	Icon    string   `json:"icon,omitempty"`
	Place   string   `json:"place,omitempty"`
	Crumb   string   `json:"crumb,omitempty"`
	Opens   string   `json:"opens,omitempty"`
	Fields  []string `json:"fields,omitempty"`
}

type Result struct {
	Done      string
	Mark      time.Time
	Later     bool
	Stay      bool
	Elsewhere bool
	Err       string
}

func (p *Pass) Page() string {
	switch {
	case p.Current != "":
		return p.Current
	case len(p.Later) > 0:
		return pagePutOff
	}
	return pageEnd
}

func (p *Pass) clone() Pass {
	c := *p
	c.Known, c.Later, c.Seen = slices.Clone(p.Known), slices.Clone(p.Later), maps.Clone(p.Seen)
	return c
}

func (p *Pass) settle(steps, items []string, marks Marks, busy string) {
	if p.Items && p.Current == "" && (len(steps) > 0 || len(items) == 0) {
		p.Items = false
	}
	keys := steps
	if p.Items {
		keys = items
	}
	gone := func(key string) bool { return !slices.Contains(keys, key) }
	p.Known = slices.DeleteFunc(p.Known, gone)
	for _, key := range keys {
		if !slices.Contains(p.Known, key) {
			p.Known = append(p.Known, key)
		}
	}
	p.Later = slices.DeleteFunc(p.Later, func(key string) bool { return gone(key) || marks[key].After(p.Seen[key]) })
	maps.DeleteFunc(p.Seen, func(key string, _ time.Time) bool { return !slices.Contains(p.Later, key) })
	if p.Current != "" {
		p.Gone = gone(p.Current) && busy != p.Current
		return
	}
	p.Gone = false
	if i := slices.IndexFunc(p.Known, func(key string) bool { return !slices.Contains(p.Later, key) }); i >= 0 {
		p.moveTo(p.Known[i])
		return
	}
	if p.Items {
		p.Items = false
		p.settle(steps, items, marks, busy)
	}
}

func (p *Pass) moveTo(key string) {
	if key == "" {
		p.turn++
	}
	p.Current, p.Whole, p.Gone, p.Shown = key, false, false, Shown{}
	p.fill("", Draft{})
}

func (p *Pass) fill(form string, d Draft) {
	p.Form, p.Back, p.More, p.Note, p.Rev, p.Pick, p.Err = form, d.Step, d.Level, d.Note, d.Rev, "", ""
}

func (p *Pass) putOff(key string, mark time.Time) {
	if !mark.IsZero() {
		if p.Seen == nil {
			p.Seen = Marks{}
		}
		p.Seen[key] = mark
	}
	p.Later = append(slices.DeleteFunc(p.Later, func(k string) bool { return k == key }), key)
	p.moveTo("")
}

func (p *Pass) finish(key string, r Result) {
	switch {
	case r.Elsewhere:
		p.Gone, p.Err = true, ""
	case r.Err != "":
		p.Err = r.Err
	case r.Stay:
		p.Err = ""
	case r.Later:
		p.Last = r.Done
		p.putOff(key, r.Mark)
	default:
		p.Answered++
		p.Last = r.Done
		p.Known = slices.DeleteFunc(p.Known, func(k string) bool { return k == key })
		p.moveTo("")
	}
}
