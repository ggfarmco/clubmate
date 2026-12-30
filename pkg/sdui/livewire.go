package sdui

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

const (
	MethodViewOpen   = "ui.screen.open"
	MethodViewClose  = "ui.screen.close"
	MethodViewFrame  = "ui.screen.frame"
	MethodViewRows   = "ui.screen.rows"
	MethodViewRead   = "ui.screen.read"
	MethodViewAction = "ui.screen.action"
	MethodViewBlob   = "ui.screen.blob"

	liveRows = "rows"
)

// ScreenAt names one screen. The core sets Person, only for a route that the manifest marks perPerson.
type ScreenAt struct {
	Workspace string `json:"workspace"`
	Route     string `json:"route"`
	Params    Params `json:"params,omitempty"`
	Person    string `json:"person,omitempty"`
}

type ViewOpen struct {
	ScreenAt
	View string      `json:"view"`
	For  View        `json:"for"`
	Have *ScreenHave `json:"have,omitempty"`
}

type ViewOpened struct {
	Epoch string          `json:"epoch"`
	Rev   int64           `json:"rev"`
	Reset json.RawMessage `json:"reset,omitempty"`
	Ops   []Op            `json:"ops,omitempty"`
	Marks *Marks          `json:"marks,omitempty"`
}

type ViewRef struct {
	View string `json:"view"`
}

type ViewFrame struct {
	View  string          `json:"view"`
	Epoch string          `json:"epoch"`
	Base  int64           `json:"base"`
	Rev   int64           `json:"rev"`
	Ops   json.RawMessage `json:"ops,omitempty"`
	Reset bool            `json:"reset,omitempty"`
	Marks json.RawMessage `json:"marks,omitempty"`
}

type RowsAsk struct {
	Before string   `json:"before,omitempty"`
	After  string   `json:"after,omitempty"`
	IDs    []string `json:"ids,omitempty"`
	Count  int      `json:"count,omitempty"`
}

type ViewRows struct {
	View string `json:"view"`
	List string `json:"list"`
	RowsAsk
	Have map[string]string `json:"have,omitempty"`
}

type RowsPage struct {
	Rev   int64             `json:"rev"`
	Rows  []json.RawMessage `json:"rows"`
	IDs   []string          `json:"ids,omitempty"`
	Marks map[string]string `json:"marks,omitempty"`
	Gone  []string          `json:"gone,omitempty"`
	Start bool              `json:"start,omitempty"`
	End   bool              `json:"end,omitempty"`
}

type ViewRead struct {
	ScreenAt
	For  View        `json:"for"`
	Have *ScreenHave `json:"have,omitempty"`
}

type ViewAnswer struct {
	Rev   int64           `json:"rev"`
	Same  bool            `json:"same,omitempty"`
	Ops   []Op            `json:"ops,omitempty"`
	Reset json.RawMessage `json:"reset,omitempty"`
	Large bool            `json:"large,omitempty"`
	Marks *Marks          `json:"marks,omitempty"`
}

type ViewAction struct {
	ScreenAt
	Node   string `json:"node"`
	Action string `json:"action"`
	Item   string `json:"item,omitempty"`
	Whole  bool   `json:"whole,omitempty"`
}

type ViewActionFound struct {
	Open   bool            `json:"open,omitempty"`
	Found  bool            `json:"found,omitempty"`
	Rights []string        `json:"rights,omitempty"`
	Tree   json.RawMessage `json:"tree,omitempty"`
}

type ViewBlob struct {
	View string `json:"view"`
	Ref  string `json:"ref"`
}

type ViewBlobFound struct {
	Path string `json:"path"`
	Type string `json:"type,omitempty"`
}

func AnyRoute(string) bool { return true }

func CompileRows(state map[string]StateDef, rows []Node, cache *ParseCache) (LiveScreen, error) {
	for _, row := range rows {
		if row.ID == "" {
			return LiveScreen{}, fmt.Errorf("%w: a row needs an id", ErrInvalidTree)
		}
	}
	raw, err := CompileScreen(Screen{Tree: Transcript(liveRows, rows...), State: state}, AnyRoute, cache)
	if err != nil {
		return LiveScreen{}, err
	}
	return ReadLive(raw)
}

func (sc LiveScreen) RowsFor(v View) []Row {
	list := sc.For(v, nil).lists[liveRows]
	if list == nil {
		return nil
	}
	rows := make([]Row, len(list.ids))
	for i := range rows {
		rows[i] = list.row(i)
	}
	return rows
}

func (k *Keyed) TailLists() []string {
	var out []string
	for i := range k.nodes {
		if k.above(int32(i)) != "" {
			out = append(out, k.nodes[i].id)
		}
	}
	return out
}

func (k *Keyed) Action(node, action string) (rights []string, found bool) {
	i, ok := k.byID[node]
	if !ok || !k.nodes[i].runs(action) {
		return nil, false
	}
	return k.Rights(node), true
}

func (k *Keyed) Rights(node string) (rights []string) {
	i, ok := k.byID[node]
	if !ok {
		return nil
	}
	for ; i >= 0; i = k.nodes[i].parent {
		var right string
		if raw := k.nodes[i].fields[fieldRight]; len(raw) > 0 && json.Unmarshal(raw, &right) == nil && !slices.Contains(rights, right) {
			rights = append(rights, right)
		}
	}
	return rights
}

func (n *keyedNode) runs(action string) bool {
	for _, own := range []map[string]json.RawMessage{n.fields, n.props} {
		for name, raw := range own {
			var v any
			if json.Unmarshal(raw, &v) == nil && namesAction(name, v, action) {
				return true
			}
		}
	}
	return false
}

// actionProps are the props that name an action with no "Action" at the end of their own name.
var actionProps = []string{"action", "open", "act", "cancel", "now", "sessionsNew"}

func namesAction(name string, v any, action string) bool {
	switch v := v.(type) {
	case string:
		return v == action && (slices.Contains(actionProps, name) || strings.HasSuffix(name, "Action"))
	case bool:
		// A tree row with action: true has no page of its own. Its press is a select.
		return v && name == "action" && action == "select"
	case map[string]any:
		for key, e := range v {
			if key != "fallback" && namesAction(key, e, action) {
				return true
			}
		}
	case []any:
		for _, e := range v {
			if namesAction("", e, action) {
				return true
			}
		}
	}
	return false
}
