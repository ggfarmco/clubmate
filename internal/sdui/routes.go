package sdui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

const (
	PresentRoot     = "root"
	PresentPush     = "push"
	PresentSheet    = "sheet"
	PresentCover    = "cover"
	PresentPopover  = "popover"
	PresentSettings = "settings"
	PresentStatus   = "status"

	maxParamBytes = 8 << 10
	maxRowBytes   = 256
)

var ErrScreenParams = errors.New("invalid screen params")

type ScreenDef struct {
	ID           string   `json:"id"`
	Params       []string `json:"params,omitempty"`
	Parent       string   `json:"parent,omitempty"`
	DetailOf     string   `json:"detailOf,omitempty"`
	Presentation string   `json:"presentation,omitempty"`
	Scope        string   `json:"scope,omitempty"`
	PerPerson    bool     `json:"perPerson,omitempty"`
	Native       string   `json:"native,omitempty"`
	Right        string   `json:"right,omitempty"`
	Needs        []string `json:"needs,omitempty"`
	OfflineIndex string   `json:"offlineIndex,omitempty"`
	Doing        string   `json:"doing,omitempty"`

	// Behaves is what a client does with the screen beyond drawing its tree.
	Behaves *sdui.ScreenBehaviour `json:"behaves,omitempty"`

	On *contract.On `json:"on,omitempty"`

	Actions map[string]ActionDef `json:"actions,omitempty"`
}

type ActionDef struct {
	Right   string   `json:"right,omitempty"`
	Needs   []string `json:"needs,omitempty"`
	Repeat  string   `json:"repeat,omitempty"`
	Offline string   `json:"offline,omitempty"`
	Secret  bool     `json:"secret,omitempty"`

	// An action with no Right or On takes that of its screen: see ScreenRoute.Action.
	Doing string       `json:"doing,omitempty"`
	On    *contract.On `json:"on,omitempty"`
}

type ScreenRoute struct {
	ScreenDef
	Plugin string `json:"plugin"`
	Scope  string `json:"scope"`
}

// Action gives an action with the right and the place that it takes from its screen when it names none.
func (r ScreenRoute) Action(name string) (ActionDef, bool) {
	act, named := r.Actions[name]
	act.Right, act.On = cmp.Or(act.Right, r.Right), cmp.Or(act.On, r.On)
	return act, named
}

type Routes struct {
	list []ScreenRoute
	byID map[string]ScreenRoute
}

func NewRoutes(defs []ScreenRoute) *Routes {
	r := &Routes{list: make([]ScreenRoute, 0, len(defs)), byID: make(map[string]ScreenRoute, len(defs))}
	for _, d := range defs {
		if _, dup := r.byID[d.ID]; dup {
			continue
		}
		d.Presentation = cmp.Or(d.Presentation, PresentPush)
		d.Scope = cmp.Or(d.Scope, ScopeWorkspace)
		r.byID[d.ID] = d
		r.list = append(r.list, d)
	}
	slices.SortFunc(r.list, func(a, b ScreenRoute) int { return strings.Compare(a.ID, b.ID) })
	return r
}

func (r *Routes) Def(route string) (ScreenRoute, bool) {
	d, ok := r.byID[route]
	return d, ok
}

// Root is the page that a section opens with: <section>.<page> with the presentation root.
func (r *Routes) Root(section string) (ScreenRoute, bool) {
	for _, d := range r.list {
		if i := strings.LastIndexByte(d.ID, '.'); i > 0 && d.ID[:i] == section && d.Presentation == PresentRoot {
			return d, true
		}
	}
	return ScreenRoute{}, false
}

func (r *Routes) Owner(route string) (string, bool) {
	d, ok := r.byID[route]
	return d.Plugin, ok
}

func (r *Routes) Scope(route string) (string, bool) {
	d, ok := r.byID[route]
	return d.Scope, ok
}

func (r *Routes) Known(route string) bool {
	_, ok := r.byID[route]
	return ok
}

func (r *Routes) List() []ScreenRoute {
	return slices.Clone(r.list)
}

func (d ScreenDef) CheckParams(p sdui.Params) error {
	for name, value := range p {
		if !slices.Contains(d.Params, name) {
			return fmt.Errorf("%w: screen %q declares no param %q", ErrScreenParams, d.ID, name)
		}
		if len(value) > maxParamBytes {
			return fmt.Errorf("%w: param %q is longer than %d bytes", ErrScreenParams, name, maxParamBytes)
		}
	}
	return nil
}
