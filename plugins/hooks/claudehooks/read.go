package claudehooks

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	ManagedPath   = "/Library/Application Support/ClaudeCode/managed-settings.json"
	settingsFile  = "settings.json"
	localFile     = "settings.local.json"
	pluginHooks   = "hooks/hooks.json"
	installedFile = "plugins/installed_plugins.json"
)

type PluginDir struct {
	Name string
	Dir  string
}

type Paths struct {
	ConfigDir string
	Project   string
	Managed   string
	Plugins   []PluginDir
}

type Hook struct {
	ID       string          `json:"id"`
	Event    string          `json:"event"`
	Matcher  string          `json:"matcher"`
	Kind     string          `json:"kind"`
	Text     string          `json:"text"`
	Timeout  int             `json:"timeout,omitempty"`
	Source   Source          `json:"source"`
	Path     string          `json:"path"`
	Editable bool            `json:"editable"`
	On       bool            `json:"on"`
	SameAs   Source          `json:"sameAs,omitempty"`
	Raw      json.RawMessage `json:"raw,omitempty"`
}

type Result struct {
	Hooks    []Hook
	Disabled map[Source]bool
}

func ConfigDir() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude")
}

func ProjectPath(project string, src Source) string {
	switch src {
	case SourceProject:
		return filepath.Join(project, ".claude", settingsFile)
	case SourceLocal:
		return filepath.Join(project, ".claude", localFile)
	}
	return ""
}

func UserPath(configDir string) string {
	return filepath.Join(configDir, settingsFile)
}

type sourceFile struct {
	src      Source
	path     string
	editable bool
}

func (p Paths) files() []sourceFile {
	var out []sourceFile
	if p.ConfigDir != "" {
		out = append(out, sourceFile{SourceUser, UserPath(p.ConfigDir), true})
	}
	if p.Project != "" {
		out = append(out,
			sourceFile{SourceProject, ProjectPath(p.Project, SourceProject), true},
			sourceFile{SourceLocal, ProjectPath(p.Project, SourceLocal), true})
	}
	if p.Managed != "" {
		out = append(out, sourceFile{SourceManaged, p.Managed, false})
		for _, path := range managedDropIns(p.Managed) {
			out = append(out, sourceFile{SourceManaged, path, false})
		}
	}
	for _, pl := range p.Plugins {
		out = append(out, sourceFile{SourcePlugin, filepath.Join(pl.Dir, pluginHooks), false})
	}
	return out
}

func managedDropIns(managed string) []string {
	dir := strings.TrimSuffix(managed, ".json") + ".d"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if !e.IsDir() && !strings.HasPrefix(e.Name(), ".") && filepath.Ext(e.Name()) == ".json" {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func Load(p Paths) (Result, error) {
	res := Result{Disabled: map[Source]bool{}}
	var errs []error
	for _, f := range p.files() {
		data, err := os.ReadFile(f.path)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		d, err := parseDoc(data)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.path, err))
			continue
		}
		if v := d.root.get("disableAllHooks"); v != nil && d.text(v) == "true" {
			res.Disabled[f.src] = true
		}
		d.walk(func(l loc) {
			res.Hooks = append(res.Hooks, d.hook(f, l))
		})
	}
	markDuplicates(res.Hooks)
	return res, errors.Join(errs...)
}

func markDuplicates(hooks []Hook) {
	type key struct{ event, matcher, kind, text string }
	first := map[key]Source{}
	for i := range hooks {
		h := &hooks[i]
		k := key{h.Event, h.Matcher, h.Kind, h.Text}
		if src, ok := first[k]; ok {
			h.SameAs = src
			continue
		}
		first[k] = h.Source
	}
}

type loc struct {
	hooks    *node
	event    string
	eventIdx int
	groups   *node
	groupIdx int
	group    *node
	hookArr  *node
	hookIdx  int
	hook     *node
	rawMatch string
	hasMatch bool
}

func (d *doc) walk(fn func(loc)) {
	hooks := d.root.get("hooks")
	if hooks == nil || hooks.kind != '{' {
		return
	}
	for ei, em := range hooks.members {
		if em.val.kind != '[' {
			continue
		}
		for gi, g := range em.val.elems {
			if g.kind != '{' {
				continue
			}
			arr := g.get("hooks")
			if arr == nil || arr.kind != '[' {
				continue
			}
			raw, has := d.str(g.get("matcher"))
			for hi, h := range arr.elems {
				if h.kind != '{' {
					continue
				}
				fn(loc{hooks: hooks, event: em.key, eventIdx: ei, groups: em.val, groupIdx: gi, group: g,
					hookArr: arr, hookIdx: hi, hook: h, rawMatch: raw, hasMatch: has})
			}
		}
	}
}

func normMatcher(m string) string {
	if m == "*" {
		return ""
	}
	return m
}

func hookID(path string, l loc) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%s\x00%s\x00%s\x00%d\x00%d", path, l.event, normMatcher(l.rawMatch), l.groupIdx, l.hookIdx))
	return hex.EncodeToString(sum[:8])
}

type rawHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
	Prompt  string `json:"prompt"`
	URL     string `json:"url"`
	Server  string `json:"server"`
	Tool    string `json:"tool"`
	Timeout int    `json:"timeout"`
}

func (d *doc) hook(f sourceFile, l loc) Hook {
	var r rawHook
	_ = json.Unmarshal(d.data[l.hook.start:l.hook.end], &r)
	h := Hook{
		ID:       hookID(f.path, l),
		Event:    l.event,
		Matcher:  normMatcher(l.rawMatch),
		Kind:     r.Type,
		Timeout:  r.Timeout,
		Source:   f.src,
		Path:     f.path,
		Editable: f.editable && Editable(r.Type),
		On:       true,
		Raw:      json.RawMessage(d.data[l.hook.start:l.hook.end]),
	}
	switch r.Type {
	case KindPrompt, KindAgent:
		h.Text = r.Prompt
	case KindHTTP:
		h.Text = r.URL
	case KindMCPTool:
		h.Text = r.Server + "/" + r.Tool
	default:
		h.Text = r.Command
	}
	return h
}

type installed struct {
	Plugins map[string]json.RawMessage `json:"plugins"`
}

type install struct {
	Scope       string `json:"scope"`
	InstallPath string `json:"installPath"`
}

func PluginDirs(configDir string) []PluginDir {
	var enabled struct {
		EnabledPlugins map[string]bool `json:"enabledPlugins"`
	}
	data, err := os.ReadFile(UserPath(configDir))
	if err != nil || json.Unmarshal(data, &enabled) != nil {
		return nil
	}
	data, err = os.ReadFile(filepath.Join(configDir, installedFile))
	if err != nil {
		return nil
	}
	var list installed
	if json.Unmarshal(data, &list) != nil {
		return nil
	}
	var out []PluginDir
	for id, on := range enabled.EnabledPlugins {
		if !on {
			continue
		}
		if dir := installPath(list.Plugins[id]); dir != "" {
			out = append(out, PluginDir{Name: id, Dir: dir})
		}
	}
	slices.SortFunc(out, func(a, b PluginDir) int { return strings.Compare(a.Name, b.Name) })
	return out
}

func installPath(raw json.RawMessage) string {
	var many []install
	if json.Unmarshal(raw, &many) != nil {
		var one install
		if json.Unmarshal(raw, &one) != nil {
			return ""
		}
		many = []install{one}
	}
	for _, in := range many {
		if in.Scope == "user" && in.InstallPath != "" {
			return in.InstallPath
		}
	}
	for _, in := range many {
		if in.InstallPath != "" {
			return in.InstallPath
		}
	}
	return ""
}
