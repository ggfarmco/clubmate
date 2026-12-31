package plugin

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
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
	"clubmate/pkg/contract"
	pubsdui "clubmate/pkg/sdui"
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
	offlineRules  = []string{"", pubsdui.OfflineQueue, pubsdui.OfflineRefuse, pubsdui.OfflineRead}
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
	Shortcuts []Shortcut        `json:"shortcuts"`
	Screens   []sdui.ScreenDef  `json:"screens,omitempty"`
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
			defs = append(defs, sdui.ScreenRoute{ScreenDef: sc, Plugin: m.ID, Scope: cmp.Or(sc.Scope, section.Scope)})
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
		if err := m.validateAccess(fmt.Sprintf("command %q", c.ID), accessOf{c.Right, c.Needs, c.Repeat, c.Doing, c.On, argNames(c.Args)}); err != nil {
			return err
		}
		if len(c.From) > 0 && access.OpenToPeople(c.Right) {
			return invalid(m.Dir, "command %q names the plugins that call it, so its right is %q", c.ID, contract.RightOwner)
		}
		for _, id := range c.From {
			if !idPattern.MatchString(id) || id == m.ID {
				return invalid(m.Dir, "command %q has invalid caller %q in from", c.ID, id)
			}
		}
	}
	if err := m.validateAliases(commandIDs); err != nil {
		return err
	}
	if err := m.validateScreens(); err != nil {
		return err
	}
	return m.validateShortcuts()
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
		_, name := m.screenSection(sc.ID)
		if sc.Scope != "" {
			if err := m.validateAppScreen(sc); err != nil {
				return err
			}
		} else if !slotPattern.MatchString(name) || slices.Contains(fixedSlots, name) {
			return invalid(m.Dir, "screen id %q must be <section>.<name> with a section of this plugin and a name that is not a slot", sc.ID)
		}
		if err := m.validateAccess(fmt.Sprintf("screen %q", sc.ID), accessOf{right: sc.Right, needs: sc.Needs, doing: sc.Doing, on: sc.On, params: sc.Params}); err != nil {
			return err
		}
		if sc.On != nil && sc.On.Kind == contract.OnFilter && !sc.PerPerson {
			return invalid(m.Dir, "screen %q filters what each person sees, so it needs perPerson", sc.ID)
		}
		for _, name := range slices.Sorted(maps.Keys(sc.Actions)) {
			a := sc.Actions[name]
			if err := m.validateAccess(fmt.Sprintf("action %q of screen %q", name, sc.ID), accessOf{a.Right, a.Needs, a.Repeat, a.Doing, cmp.Or(a.On, sc.On), sc.Params}); err != nil {
				return err
			}
			if err := m.validateOffline(sc, name, a); err != nil {
				return err
			}
		}
		if _, dup := parents[sc.ID]; dup {
			return invalid(m.Dir, "duplicate screen id %q", sc.ID)
		}
		parents[sc.ID] = sc.Parent
		if !slices.Contains(presentations, sc.Presentation) {
			return invalid(m.Dir, "screen %q has invalid presentation %q", sc.ID, sc.Presentation)
		}
		for i, p := range sc.Params {
			if !paramName.MatchString(p) || slices.Contains(sc.Params[:i], p) {
				return invalid(m.Dir, "screen %q has invalid param %q", sc.ID, p)
			}
		}
		if err := m.validateBehaviour(sc); err != nil {
			return err
		}
	}
	scopes := map[string]string{}
	for _, def := range ScreenDefs([]Manifest{m}) {
		scopes[def.ID] = cmp.Or(def.Scope, sdui.ScopeWorkspace)
	}
	for _, sc := range m.Contributes.Screens {
		for _, ref := range []string{sc.Parent, sc.DetailOf, sc.OfflineIndex} {
			if _, ok := parents[ref]; ref != "" && (!ok || ref == sc.ID) {
				return invalid(m.Dir, "screen %q names %q, which is not another screen of this plugin", sc.ID, ref)
			}
			if ref != "" && scopes[ref] != scopes[sc.ID] {
				return invalid(m.Dir, "screen %q names %q, which has another scope", sc.ID, ref)
			}
		}
		for up, steps := sc.Parent, 0; up != ""; up, steps = parents[up], steps+1 {
			if steps >= len(parents) {
				return invalid(m.Dir, "the parents of screen %q form a loop", sc.ID)
			}
		}
	}
	return nil
}

func (m Manifest) validateBehaviour(sc sdui.ScreenDef) error {
	b := sc.Behaves
	if b == nil {
		return nil
	}
	if word := b.Unknown(); word != "" {
		return invalid(m.Dir, "screen %q behaves as %q, which no client knows", sc.ID, word)
	}
	for _, p := range b.Params() {
		if !slices.Contains(sc.Params, p) {
			return invalid(m.Dir, "screen %q behaves with the param %q, which it does not declare", sc.ID, p)
		}
	}
	return nil
}

// validateAppScreen looks at a screen that belongs to no section. Only one of the whole app can be the settings.
func (m Manifest) validateAppScreen(sc sdui.ScreenDef) error {
	if sc.Scope != sdui.ScopeApp && sc.Scope != sdui.ScopeWorkspace {
		return invalid(m.Dir, "screen %q has invalid scope %q: name app or workspace, or leave it out for the scope of the section", sc.ID, sc.Scope)
	}
	name, own := strings.CutPrefix(sc.ID, m.ID+".")
	settings := name == sdui.PresentSettings
	if !own || !slotPattern.MatchString(name) || slices.Contains(fixedSlots, name) && !settings {
		return invalid(m.Dir, "screen id %q of scope %s must be %s.<name> with a name that is not a slot", sc.ID, sc.Scope, m.ID)
	}
	if settings != (sc.Presentation == sdui.PresentSettings) || settings && sc.Scope != sdui.ScopeApp {
		return invalid(m.Dir, "screen %q: the name settings and the presentation settings go together", sc.ID)
	}
	return nil
}

func (m Manifest) validateOffline(sc sdui.ScreenDef, name string, a sdui.ActionDef) error {
	switch {
	case !slices.Contains(offlineRules, a.Offline):
		return invalid(m.Dir, "action %q of screen %q has unknown offline %q", name, sc.ID, a.Offline)
	case a.Offline == pubsdui.OfflineQueue && a.Repeat == "":
		return invalid(m.Dir, "action %q of screen %q waits offline, so it needs repeat", name, sc.ID)
	case a.Secret && (a.Offline == pubsdui.OfflineQueue || a.Repeat != ""):
		return invalid(m.Dir, "action %q of screen %q is secret, so it takes no offline queue and no repeat", name, sc.ID)
	}
	return nil
}

// accessOf is what a command, a screen or an action asks of a person. Params are the names that on may point to.
type accessOf struct {
	right  string
	needs  []string
	repeat string
	doing  string
	on     *contract.On
	params []string
}

func argNames(args *schema.Object) []string {
	if args == nil {
		return nil
	}
	return slices.Collect(maps.Keys(args.Properties))
}

func (m Manifest) validateAccess(what string, a accessOf) error {
	if !access.KnownRight(a.right) {
		return invalid(m.Dir, "%s has unknown right %q", what, a.right)
	}
	for _, need := range a.needs {
		if !access.KnownNeed(need) {
			return invalid(m.Dir, "%s has unknown need %q", what, need)
		}
	}
	switch {
	case !access.KnownRepeat(a.repeat):
		return invalid(m.Dir, "%s has unknown repeat %q", what, a.repeat)
	case slices.Contains(a.needs, contract.NeedsTeamKey) && a.doing == "":
		return invalid(m.Dir, "%s needs the team key, so it says in doing what a person may not do without it", what)
	case access.OfBoard(a.right) && a.on == nil:
		return invalid(m.Dir, "%s has the right %q, so it says in on which board it acts on", what, a.right)
	case a.on != nil && a.on.Named() && !slices.Contains(a.params, a.on.Param):
		return invalid(m.Dir, "%s names %q in on, which is none of its params", what, a.on.Param)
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
