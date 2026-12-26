package sdui

import (
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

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

	LegacyAlways  = "always"
	LegacyWatched = "watched"

	VaryViewer = "viewer"

	maxParamBytes = 1024
	maxRowBytes   = 256
)

var ErrScreenParams = errors.New("invalid screen params")

type ScreenDef struct {
	ID           string     `json:"id"`
	Params       []string   `json:"params,omitempty"`
	Parent       string     `json:"parent,omitempty"`
	DetailOf     string     `json:"detailOf,omitempty"`
	Presentation string     `json:"presentation,omitempty"`
	Native       string     `json:"native,omitempty"`
	Vary         string     `json:"vary,omitempty"`
	Legacy       *LegacyDef `json:"legacy,omitempty"`
	Right        string     `json:"right,omitempty"`
	Needs        []string   `json:"needs,omitempty"`
	OfflineIndex string     `json:"offlineIndex,omitempty"`

	Actions map[string]ActionDef `json:"actions,omitempty"`
}

type ActionDef struct {
	Right  string   `json:"right,omitempty"`
	Needs  []string `json:"needs,omitempty"`
	Repeat string   `json:"repeat,omitempty"`
}

type LegacyDef struct {
	Slot   string `json:"slot"`
	Param  string `json:"param,omitempty"`
	From   string `json:"from,omitempty"`
	Mode   string `json:"mode,omitempty"`
	AnyRow bool   `json:"anyRow,omitempty"`
}

type ScreenRoute struct {
	ScreenDef
	Plugin string `json:"plugin"`
	Scope  string `json:"scope"`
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

func (d ScreenDef) ViewerOf(viewer string) string {
	if d.Vary != VaryViewer {
		return ""
	}
	return viewer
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
