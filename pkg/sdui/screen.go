package sdui

import (
	"maps"
	"net/url"
	"slices"
	"strings"
)

const (
	ScopeScreen = "screen"
	ScopeKept   = "kept"
)

type Screen struct {
	Tree  Node                `json:"tree"`
	State map[string]StateDef `json:"state,omitempty"`
	Meta  ScreenMeta          `json:"meta"`
}

type StateDef struct {
	Type    string `json:"type"`
	Default any    `json:"default,omitempty"`
	Scope   string `json:"scope,omitempty"`
}

type ScreenMeta struct {
	Title        string `json:"title,omitempty"`
	DefaultParam string `json:"defaultParam,omitempty"`
}

type Params map[string]string

func ParamsKey(p Params) string {
	var b strings.Builder
	for i, k := range slices.Sorted(maps.Keys(p)) {
		if i > 0 {
			b.WriteByte('&')
		}
		b.WriteString(url.QueryEscape(k))
		b.WriteByte('=')
		b.WriteString(url.QueryEscape(p[k]))
	}
	return b.String()
}

type Caps struct {
	Nodes map[string]int `json:"nodes,omitempty"`
	Expr  int            `json:"expr,omitempty"`
	Fns   map[string]int `json:"fns,omitempty"`
}

type ScreenLifecycle struct {
	WorkspaceID string `json:"workspaceId"`
	Route       string `json:"route"`
	Params      Params `json:"params,omitempty"`
	Viewer      string `json:"viewer,omitempty"`
	Gen         int64  `json:"gen"`
}
