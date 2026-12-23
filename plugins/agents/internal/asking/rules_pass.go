package asking

import "slices"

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
	Answered int      `json:"answered,omitempty"`
	Last     string   `json:"last,omitempty"`
	Items    bool     `json:"items,omitempty"`
	Form     string   `json:"form,omitempty"`
	Back     string   `json:"back,omitempty"`
	Err      string   `json:"err,omitempty"`
	Gone     bool     `json:"gone,omitempty"`
	Shown    Shown    `json:"shown,omitzero"`

	turn int
}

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
	c.Known, c.Later = slices.Clone(p.Known), slices.Clone(p.Later)
	return c
}

func (p *Pass) settle(steps, items []string, busy string) {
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
	p.Later = slices.DeleteFunc(p.Later, gone)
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
		p.settle(steps, items, busy)
	}
}

func (p *Pass) moveTo(key string) {
	if key == "" {
		p.turn++
	}
	p.Current, p.Form, p.Back, p.Err, p.Gone, p.Shown = key, "", "", "", false, Shown{}
}

func (p *Pass) putOff(key string) {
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
		p.putOff(key)
	default:
		p.Answered++
		p.Last = r.Done
		p.Known = slices.DeleteFunc(p.Known, func(k string) bool { return k == key })
		p.moveTo("")
	}
}
