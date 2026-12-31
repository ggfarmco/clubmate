package sdui

import (
	"cmp"
	"slices"
	"strings"
)

const (
	ScopeWorkspace = "workspace"
	ScopeApp       = "app"

	SettingsSuffix = ".settings"
	ViewInfix      = ".view/"
)

type SectionDef struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Icon    string `json:"icon"`
	Order   int    `json:"order"`
	Scope   string `json:"scope"`
	AutoNew bool   `json:"autoNew"`
	First   bool   `json:"opensFirst,omitempty"`
	Host    string `json:"host,omitempty"`
	Rail    *bool  `json:"rail,omitempty"`
	Sidebar *bool  `json:"sidebar,omitempty"`
	Phone   *bool  `json:"phone,omitempty"`
	Home    string `json:"home,omitempty"`
}

type Section struct {
	SectionDef
	Plugin string `json:"plugin"`
}

type Sections struct {
	list   []Section
	owners map[string]string
	scopes map[string]string
}

func NewSections(defs []Section) *Sections {
	s := &Sections{list: []Section{}, owners: map[string]string{}, scopes: map[string]string{}}
	for _, d := range defs {
		if _, dup := s.owners[d.ID]; dup {
			continue
		}
		s.owners[d.ID] = d.Plugin
		d.Scope = cmp.Or(d.Scope, ScopeWorkspace)
		if d.Rail != nil && *d.Rail {
			d.Rail = nil
		}
		if d.Sidebar != nil && *d.Sidebar {
			d.Sidebar = nil
		}
		if d.Phone != nil && *d.Phone && d.Rail == nil {
			d.Phone = nil
		}
		s.scopes[d.ID] = d.Scope
		s.list = append(s.list, d)
	}
	for i, sec := range s.list {
		if sec.Host != "" && (sec.Host == sec.ID || s.scopes[sec.Host] != sec.Scope) {
			s.list[i].Host = ""
		}
	}
	hosted := map[string]bool{}
	for _, sec := range s.list {
		hosted[sec.ID] = sec.Host != ""
	}
	for i, sec := range s.list {
		if hosted[sec.Host] {
			s.list[i].Host = ""
		}
	}
	slices.SortFunc(s.list, func(a, b Section) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), strings.Compare(a.ID, b.ID))
	})
	return s
}

func (s *Sections) List() []Section {
	return slices.Clone(s.list)
}

func (s *Sections) InRail(sectionID string) bool {
	i := slices.IndexFunc(s.list, func(sec Section) bool { return sec.ID == sectionID })
	return i >= 0 && s.list[i].Rail == nil
}

func (s *Sections) Owner(sectionID string) (string, bool) {
	plugin, ok := s.owners[sectionID]
	return plugin, ok
}

func (s *Sections) Scope(id string) (string, bool) { scope, ok := s.scopes[id]; return scope, ok }
