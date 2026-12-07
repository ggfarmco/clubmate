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
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Icon    string   `json:"icon"`
	Order   int      `json:"order"`
	Scope   string   `json:"scope"`
	AutoNew bool     `json:"autoNew"`
	First   bool     `json:"opensFirst,omitempty"`
	Slots   []string `json:"slots,omitempty"`
	Host    string   `json:"host,omitempty"`
	Rail    *bool    `json:"rail,omitempty"`
	Sidebar *bool    `json:"sidebar,omitempty"`
	Views   bool     `json:"views,omitempty"`
	Suggest bool     `json:"suggest,omitempty"`
}

type Section struct {
	SectionDef
	Plugin string `json:"plugin"`
}

type ViewDef struct {
	Slot   string
	Plugin string
}

type Sections struct {
	list   []Section
	owners map[string]string
	scopes map[string]string
	views  map[string]string
	extra  map[string]string
	perAct map[string]bool
}

func NewSections(defs []Section, views ...ViewDef) *Sections {
	s := &Sections{list: []Section{}, owners: map[string]string{}, scopes: map[string]string{}, views: map[string]string{}, extra: map[string]string{}, perAct: map[string]bool{}}
	for _, v := range views {
		s.views[v.Slot] = v.Plugin
	}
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
		s.scopes[d.ID] = d.Scope
		s.perAct[d.ID] = d.Views
		for _, name := range d.Slots {
			s.extra[d.ID+"."+name] = d.ID
		}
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

func (s *Sections) SlotOwner(slot string) (string, bool) {
	if plugin, ok := s.views[slot]; ok {
		return plugin, true
	}
	section, ok := s.SlotSection(slot)
	if !ok {
		return "", false
	}
	return s.Owner(section)
}

func (s *Sections) SlotScope(slot string) (string, bool) {
	if s.isSettings(slot) {
		return ScopeApp, true
	}
	section, ok := s.SlotSection(slot)
	if !ok {
		return "", false
	}
	scope, ok := s.scopes[section]
	return scope, ok
}

func (s *Sections) SlotSection(slot string) (string, bool) {
	if section, ok := s.extra[slot]; ok {
		return section, true
	}
	if section, ok := ViewSection(slot); ok && s.perAct[section] {
		return section, true
	}
	return SlotSection(slot)
}

func (s *Sections) OwnsView(section, slot string) bool {
	owner, ok := ViewSection(slot)
	return ok && owner == section && s.perAct[section]
}

func (s *Sections) Suggesting() []Section {
	return slices.DeleteFunc(s.List(), func(sec Section) bool { return !sec.Suggest })
}

func ViewSection(slot string) (string, bool) {
	section, local, ok := strings.Cut(slot, ViewInfix)
	if !ok || section == "" || local == "" || strings.Contains(section, "/") {
		return "", false
	}
	return section, true
}

func (s *Sections) Known(slot string) bool {
	if _, ok := s.SlotSection(slot); ok {
		return true
	}
	return s.isSettings(slot)
}

func (s *Sections) isSettings(slot string) bool {
	plugin, ok := SettingsPlugin(slot)
	return ok && s.views[slot] == plugin
}

func SettingsPlugin(slot string) (string, bool) {
	plugin, ok := strings.CutSuffix(slot, SettingsSuffix)
	if !ok || plugin == "" {
		return "", false
	}
	return plugin, true
}

func SlotSection(slot string) (string, bool) {
	for _, suffix := range []string{".sidebar", ".main", ".status", ".chat"} {
		if section, ok := strings.CutSuffix(slot, suffix); ok && section != "" {
			return section, true
		}
	}
	return "", false
}
