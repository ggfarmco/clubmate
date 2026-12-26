package plugin

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"clubmate/internal/access"
	"clubmate/internal/rpc"
	"clubmate/internal/schema"
	"clubmate/internal/sdui"
)

const (
	ProtocolVersion = 1
	ManifestFile    = "plugin.json"

	maxCommandTimeout = 1800
)

var (
	ErrInvalidManifest = errors.New("invalid plugin manifest")

	idPattern   = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}$`)
	slotPattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	nounPattern = regexp.MustCompile(`^[a-z][a-z0-9]*(-[a-z0-9]+)*(\.[a-z][a-z0-9]*(-[a-z0-9]+)*)?$`)
	aliasPrefix = regexp.MustCompile(`^[a-z][a-z0-9-]{1,31}\.`)
	paramName   = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,31}$`)
	fixedSlots  = []string{"sidebar", "main", "status", "settings", "chat"}

	reservedIDs   = []string{"core", "session", "workspace", "process", "ui", "diagnostics"}
	presentations = []string{"", sdui.PresentRoot, sdui.PresentPush, sdui.PresentSheet, sdui.PresentCover, sdui.PresentPopover, sdui.PresentSettings, sdui.PresentStatus}
	legacyModes   = []string{"", sdui.LegacyAlways, sdui.LegacyWatched}
)

type Manifest struct {
	ID               string      `json:"id"`
	Name             string      `json:"name"`
	Version          string      `json:"version"`
	Icon             string      `json:"icon,omitempty"`
	Protocol         int         `json:"protocol"`
	Command          []string    `json:"command"`
	EnabledByDefault *bool       `json:"enabledByDefault,omitempty"`
	Contributes      Contributes `json:"contributes"`
	Dir              string      `json:"-"`
}

type Contributes struct {
	Sections  []sdui.SectionDef `json:"sections"`
	Commands  []rpc.CommandDef  `json:"commands"`
	Views     []View            `json:"views"`
	Shortcuts []Shortcut        `json:"shortcuts"`
	Screens   []sdui.ScreenDef  `json:"screens,omitempty"`

	ViewerSlots []string `json:"viewerSlots,omitempty"`
}

type View struct {
	Slot string `json:"slot"`
}

type Shortcut struct {
	Keys   string `json:"keys"`
	Action string `json:"action"`
	When   string `json:"when,omitempty"`
}

func Load(dir string) (Manifest, error) {
	dir, err := filepath.Abs(dir)
	if err != nil {
		return Manifest{}, fmt.Errorf("resolve %s: %w", dir, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, ManifestFile))
	if err != nil {
		return Manifest{}, fmt.Errorf("read manifest: %w", err)
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return Manifest{}, invalid(dir, "decode: %v", err)
	}
	m.Dir = dir
	if err := m.validate(); err != nil {
		return Manifest{}, err
	}
	return m, nil
}

func SectionDefs(manifests []Manifest) []sdui.Section {
	var defs []sdui.Section
	for _, m := range manifests {
		for _, s := range m.Contributes.Sections {
			defs = append(defs, sdui.Section{SectionDef: s, Plugin: m.ID})
		}
	}
	return defs
}

func ScreenDefs(manifests []Manifest) []sdui.ScreenRoute {
	var defs []sdui.ScreenRoute
	for _, m := range manifests {
		for _, sc := range m.Contributes.Screens {
			section, _ := m.screenSection(sc.ID)
			defs = append(defs, sdui.ScreenRoute{ScreenDef: sc, Plugin: m.ID, Scope: section.Scope})
		}
	}
	return defs
}

func ViewerSlots(manifests []Manifest) []string {
	var slots []string
	for _, m := range manifests {
		slots = append(slots, m.Contributes.ViewerSlots...)
	}
	return slots
}

func ViewDefs(manifests []Manifest, logger *slog.Logger) []sdui.ViewDef {
	sections, listed := map[string]bool{}, map[string]bool{}
	for _, m := range manifests {
		for _, s := range m.Contributes.Sections {
			sections[s.ID] = true
			for _, name := range s.Slots {
				listed[s.ID+"."+name] = true
			}
		}
	}
	claimed := map[string]string{}
	var defs []sdui.ViewDef
	for _, m := range manifests {
		for _, v := range m.Contributes.Views {
			section, _ := sdui.SlotSection(v.Slot)
			if _, settings := sdui.SettingsPlugin(v.Slot); !settings && !sections[section] && !listed[v.Slot] {
				logger.Warn("view ignored: no section has this slot", "plugin", m.ID, "slot", v.Slot)
				continue
			}
			if first, ok := claimed[v.Slot]; ok {
				logger.Warn("view ignored: slot already claimed", "plugin", m.ID, "slot", v.Slot, "owner", first)
				continue
			}
			claimed[v.Slot] = m.ID
			defs = append(defs, sdui.ViewDef{Slot: v.Slot, Plugin: m.ID})
		}
	}
	return defs
}

func (m Manifest) DefaultEnabled() bool {
	return m.EnabledByDefault == nil || *m.EnabledByDefault
}

func (m Manifest) Executable() string {
	return filepath.Join(m.Dir, m.Command[0])
}

func (m Manifest) validate() error {
	if !idPattern.MatchString(m.ID) {
		return invalid(m.Dir, "id %q does not match %s", m.ID, idPattern)
	}
	if slices.Contains(reservedIDs, m.ID) {
		return invalid(m.Dir, "id %q is reserved", m.ID)
	}
	if m.Protocol != ProtocolVersion {
		return invalid(m.Dir, "protocol %d, want %d", m.Protocol, ProtocolVersion)
	}
	if err := m.validateCommand(); err != nil {
		return err
	}
	sectionIDs := make([]string, 0, len(m.Contributes.Sections))
	for _, s := range m.Contributes.Sections {
		sectionIDs = append(sectionIDs, s.ID)
	}
	if err := m.validateIDs("section", sectionIDs); err != nil {
		return err
	}
	for _, s := range m.Contributes.Sections {
		if s.Scope != "" && s.Scope != sdui.ScopeWorkspace && s.Scope != sdui.ScopeApp {
			return invalid(m.Dir, "section %q has invalid scope %q", s.ID, s.Scope)
		}
		if s.Host == s.ID {
			return invalid(m.Dir, "section %q has invalid host %q", s.ID, s.Host)
		}
		for i, name := range s.Slots {
			if !slotPattern.MatchString(name) || slices.Contains(fixedSlots, name) || slices.Contains(s.Slots[:i], name) {
				return invalid(m.Dir, "section %q has invalid slot %q", s.ID, name)
			}
		}
	}
	commandIDs := make([]string, 0, len(m.Contributes.Commands))
	for _, c := range m.Contributes.Commands {
		commandIDs = append(commandIDs, c.ID)
	}
	if err := m.validateIDs("command", commandIDs); err != nil {
		return err
	}
	for _, c := range m.Contributes.Commands {
		if name, ok := strings.CutPrefix(c.ID, m.ID+"."); !ok || !nounPattern.MatchString(name) {
			return invalid(m.Dir, "command id %q must be %s.<noun>[.<verb>] in kebab-case", c.ID, m.ID)
		}
		if err := schema.Check(c.Args); err != nil {
			return invalid(m.Dir, "command %q args: %v", c.ID, err)
		}
		if err := schema.Check(c.Result); err != nil {
			return invalid(m.Dir, "command %q result: %v", c.ID, err)
		}
		if c.Scope != "" && c.Scope != sdui.ScopeWorkspace && c.Scope != sdui.ScopeApp {
			return invalid(m.Dir, "command %q has invalid scope %q", c.ID, c.Scope)
		}
		if c.Timeout != 0 && (c.Timeout < 1 || c.Timeout > maxCommandTimeout) {
			return invalid(m.Dir, "command %q timeout %d, want 1..%d seconds", c.ID, c.Timeout, maxCommandTimeout)
		}
		if err := m.validateAccess(fmt.Sprintf("command %q", c.ID), c.Right, c.Needs, c.Repeat); err != nil {
			return err
		}
	}
	if err := m.validateAliases(commandIDs); err != nil {
		return err
	}
	for _, v := range m.Contributes.Views {
		if _, ok := sdui.SlotSection(v.Slot); ok || namesListedSlot(v.Slot) {
			continue
		}
		if owner, ok := sdui.SettingsPlugin(v.Slot); !ok || owner != m.ID {
			return invalid(m.Dir, "invalid view slot %q", v.Slot)
		}
	}
	if err := m.validateScreens(); err != nil {
		return err
	}
	if err := m.validateViewerSlots(); err != nil {
		return err
	}
	return m.validateShortcuts()
}

func (m Manifest) validateViewerSlots() error {
	for _, slot := range m.Contributes.ViewerSlots {
		section, name := m.screenSection(slot)
		view := slices.ContainsFunc(m.Contributes.Views, func(v View) bool { return v.Slot == slot })
		if !view && (section.ID == "" || (!slices.Contains(fixedSlots, name) && !slices.Contains(section.Slots, name))) {
			return invalid(m.Dir, "viewer slot %q is not a slot of this plugin", slot)
		}
	}
	return nil
}

func namesListedSlot(slot string) bool {
	section, name, ok := strings.Cut(slot, ".")
	return ok && idPattern.MatchString(section) && slotPattern.MatchString(name) && !slices.Contains(fixedSlots, name)
}

func (m Manifest) screenSection(screen string) (sdui.SectionDef, string) {
	at := strings.LastIndexByte(screen, '.')
	if at < 0 {
		return sdui.SectionDef{}, ""
	}
	i := slices.IndexFunc(m.Contributes.Sections, func(s sdui.SectionDef) bool { return s.ID == screen[:at] })
	if i < 0 {
		return sdui.SectionDef{}, ""
	}
	return m.Contributes.Sections[i], screen[at+1:]
}

func (m Manifest) validateScreens() error {
	parents := make(map[string]string, len(m.Contributes.Screens))
	for _, sc := range m.Contributes.Screens {
		section, name := m.screenSection(sc.ID)
		if !slotPattern.MatchString(name) || slices.Contains(fixedSlots, name) || sc.Legacy != nil && slices.Contains(section.Slots, name) {
			return invalid(m.Dir, "screen id %q must be <section>.<name> with a section of this plugin and a name that is not a slot", sc.ID)
		}
		if err := m.validateAccess(fmt.Sprintf("screen %q", sc.ID), sc.Right, sc.Needs, ""); err != nil {
			return err
		}
		for _, name := range slices.Sorted(maps.Keys(sc.Actions)) {
			a := sc.Actions[name]
			if err := m.validateAccess(fmt.Sprintf("action %q of screen %q", name, sc.ID), a.Right, a.Needs, a.Repeat); err != nil {
				return err
			}
		}
		if _, dup := parents[sc.ID]; dup {
			return invalid(m.Dir, "duplicate screen id %q", sc.ID)
		}
		parents[sc.ID] = sc.Parent
		if sc.Vary != "" && sc.Vary != sdui.VaryViewer {
			return invalid(m.Dir, "screen %q has invalid vary %q", sc.ID, sc.Vary)
		}
		if !slices.Contains(presentations, sc.Presentation) {
			return invalid(m.Dir, "screen %q has invalid presentation %q", sc.ID, sc.Presentation)
		}
		for i, p := range sc.Params {
			if !paramName.MatchString(p) || slices.Contains(sc.Params[:i], p) {
				return invalid(m.Dir, "screen %q has invalid param %q", sc.ID, p)
			}
		}
	}
	for _, sc := range m.Contributes.Screens {
		for _, ref := range []string{sc.Parent, sc.DetailOf, sc.OfflineIndex} {
			if _, ok := parents[ref]; ref != "" && (!ok || ref == sc.ID) {
				return invalid(m.Dir, "screen %q names %q, which is not another screen of this plugin", sc.ID, ref)
			}
		}
		for up, steps := sc.Parent, 0; up != ""; up, steps = parents[up], steps+1 {
			if steps >= len(parents) {
				return invalid(m.Dir, "the parents of screen %q form a loop", sc.ID)
			}
		}
	}
	return m.validateLegacy()
}

func (m Manifest) validateAccess(what, right string, needs []string, repeat string) error {
	if !access.KnownRight(right) {
		return invalid(m.Dir, "%s has unknown right %q", what, right)
	}
	for _, need := range needs {
		if !access.KnownNeed(need) {
			return invalid(m.Dir, "%s has unknown need %q", what, need)
		}
	}
	if !access.KnownRepeat(repeat) {
		return invalid(m.Dir, "%s has unknown repeat %q", what, repeat)
	}
	return nil
}

func (m Manifest) validateLegacy() error {
	bySlot := map[string]sdui.ScreenDef{}
	for _, sc := range m.Contributes.Screens {
		l := sc.Legacy
		if l == nil {
			continue
		}
		section, _ := m.screenSection(sc.ID)
		name, own := strings.CutPrefix(l.Slot, section.ID+".")
		if !own || name == "settings" || (!slices.Contains(fixedSlots, name) && !slices.Contains(section.Slots, name)) {
			return invalid(m.Dir, "screen %q legacy slot %q is not a slot of section %q", sc.ID, l.Slot, section.ID)
		}
		if _, dup := bySlot[l.Slot]; dup {
			return invalid(m.Dir, "two screens name the legacy slot %q", l.Slot)
		}
		bySlot[l.Slot] = sc
		if !slices.Contains(legacyModes, l.Mode) {
			return invalid(m.Dir, "screen %q legacy mode %q is not always or watched", sc.ID, l.Mode)
		}
		if l.Mode == sdui.LegacyWatched && section.Scope == sdui.ScopeApp {
			return invalid(m.Dir, "screen %q legacy mode watched needs a workspace section", sc.ID)
		}
		if (l.Param == "") != (l.From == "") || (l.Param != "" && !slices.Contains(sc.Params, l.Param)) {
			return invalid(m.Dir, "screen %q legacy takes a declared param together with from, or neither", sc.ID)
		}
		if l.AnyRow && l.From == "" {
			return invalid(m.Dir, "screen %q legacy anyRow needs param and from", sc.ID)
		}
	}
	detailed := map[string]bool{}
	for _, sc := range m.Contributes.Screens {
		if sc.Legacy == nil || sc.Legacy.From == "" {
			continue
		}
		list, ok := bySlot[sc.Legacy.From]
		if !ok || list.Legacy.From != "" || detailed[sc.Legacy.From] {
			return invalid(m.Dir, "screen %q legacy from %q must be the slot of a list screen with no other detail", sc.ID, sc.Legacy.From)
		}
		detailed[sc.Legacy.From] = true
		listSection, _ := m.screenSection(list.ID)
		section, _ := m.screenSection(sc.ID)
		if cmp.Or(list.Legacy.Mode, sdui.LegacyAlways) != cmp.Or(sc.Legacy.Mode, sdui.LegacyAlways) ||
			cmp.Or(listSection.Scope, sdui.ScopeWorkspace) != cmp.Or(section.Scope, sdui.ScopeWorkspace) {
			return invalid(m.Dir, "screen %q and its legacy list %q need the same mode and scope", sc.ID, list.ID)
		}
	}
	return nil
}

func (m Manifest) validateAliases(commandIDs []string) error {
	seen := map[string]bool{}
	for _, c := range m.Contributes.Commands {
		for _, alias := range c.Aliases {
			prefix := aliasPrefix.FindString(alias)
			if prefix == "" || !nounPattern.MatchString(alias[len(prefix):]) {
				return invalid(m.Dir, "command %q alias %q must be <plugin>.<noun>[.<verb>] in kebab-case", c.ID, alias)
			}
			if seen[alias] || slices.Contains(commandIDs, alias) {
				return invalid(m.Dir, "command %q alias %q is not unique", c.ID, alias)
			}
			seen[alias] = true
		}
	}
	return nil
}

func (m Manifest) validateShortcuts() error {
	seen := make(map[string]bool, len(m.Contributes.Shortcuts))
	for _, s := range m.Contributes.Shortcuts {
		if err := sdui.CheckShortcut(s.Keys); err != nil {
			return invalid(m.Dir, "shortcut %q: %v", s.Keys, err)
		}
		if strings.TrimSpace(s.Action) == "" {
			return invalid(m.Dir, "shortcut %q has no action", s.Keys)
		}
		if seen[s.Keys] {
			return invalid(m.Dir, "duplicate shortcut %q", s.Keys)
		}
		seen[s.Keys] = true
	}
	return nil
}

func (m Manifest) validateCommand() error {
	if len(m.Command) == 0 {
		return invalid(m.Dir, "command is empty")
	}
	if !filepath.IsLocal(m.Command[0]) {
		return invalid(m.Dir, "command %q must be a relative path inside the plugin dir", m.Command[0])
	}
	info, err := os.Stat(m.Executable())
	if err != nil {
		return invalid(m.Dir, "command %q: %v", m.Command[0], err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return invalid(m.Dir, "command %q is not an executable file", m.Command[0])
	}
	return nil
}

func (m Manifest) validateIDs(kind string, ids []string) error {
	seen := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != m.ID && !strings.HasPrefix(id, m.ID+".") {
			return invalid(m.Dir, "%s id %q must be %q or start with %q", kind, id, m.ID, m.ID+".")
		}
		if seen[id] {
			return invalid(m.Dir, "duplicate %s id %q", kind, id)
		}
		seen[id] = true
	}
	return nil
}

func invalid(dir, format string, args ...any) error {
	return fmt.Errorf("%s: %w: %s", dir, ErrInvalidManifest, fmt.Sprintf(format, args...))
}
