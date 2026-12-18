package claudehooks

import (
	"encoding/json"
)

type Stored struct {
	Path       string          `json:"path"`
	Event      string          `json:"event"`
	Matcher    string          `json:"matcher"`
	GroupIndex int             `json:"groupIndex"`
	HookIndex  int             `json:"hookIndex"`
	Raw        json.RawMessage `json:"raw"`
	Text       string          `json:"text"`
	EventIndex int             `json:"eventIndex,omitempty"`
	Level      string          `json:"level,omitempty"`
	Shape      string          `json:"shape,omitempty"`
	Lead       string          `json:"lead,omitempty"`
	Whole      string          `json:"whole,omitempty"`
	Tail       string          `json:"tail,omitempty"`
}

func TurnOff(path, id string) (Stored, error) {
	var st Stored
	err := modify(path, func(d *doc) ([]byte, error) {
		l, ok := d.find(path, id)
		if !ok {
			return nil, ErrNotFound
		}
		out, c := d.cutHook(l)
		st = Stored{
			Path: path, Event: l.event, Matcher: normMatcher(l.rawMatch),
			GroupIndex: l.groupIdx, HookIndex: l.hookIdx, EventIndex: l.eventIdx,
			Raw: json.RawMessage(d.text(l.hook)), Text: d.text(l.hook),
			Level: c.level, Shape: c.cut.shape, Lead: c.cut.lead, Tail: c.cut.tail,
		}
		if c.level != levelHook {
			st.Whole = c.cut.body
		}
		return out, nil
	})
	return st, err
}

func TurnOn(s Stored) error {
	text := s.Text
	if text == "" {
		text = string(s.Raw)
	}
	return modify(s.Path, func(d *doc) ([]byte, error) {
		hint := func(text string) *cutInfo {
			return &cutInfo{shape: s.Shape, lead: s.Lead, body: text, tail: s.Tail}
		}
		hooks := d.root.get("hooks")
		if hooks != nil && hooks.kind == '{' {
			groups := hooks.get(s.Event)
			switch {
			case s.Level == levelEvent && groups == nil && s.Whole != "":
				return d.insert(hooks, s.EventIndex, s.Whole, hint(s.Whole)), nil
			case s.Level == levelGroup && groups != nil && groups.kind == '[' && s.Whole != "":
				return d.insert(groups, s.GroupIndex, s.Whole, hint(s.Whole)), nil
			case s.Level == levelHook && groups != nil && groups.kind == '[' && s.GroupIndex < groups.count():
				g := groups.elems[s.GroupIndex]
				arr := g.get("hooks")
				raw, _ := d.str(g.get("matcher"))
				if g.kind == '{' && arr != nil && arr.kind == '[' && normMatcher(raw) == s.Matcher {
					return d.insert(arr, s.HookIndex, text, hint(text)), nil
				}
			}
		}
		return d.addHook(s.Event, s.Matcher, json.RawMessage(text), nil)
	})
}
