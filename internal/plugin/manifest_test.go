package plugin_test

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	"clubmate/internal/schema"
	"clubmate/internal/sdui"
)

func TestLoadRejectsCommandOutsideDir(t *testing.T) {
	dir := t.TempDir()
	writeManifest(t, dir, `{"id":"bad","name":"Bad","version":"0.1.0","protocol":1,"command":["../../bin/sh"]}`)
	_, err := plugin.Load(dir)
	assert.ErrorIs(t, err, plugin.ErrInvalidManifest)
}

func writeManifest(t *testing.T, dir, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(body), 0o600))
}

func TestLoadRejectsInvalidManifest(t *testing.T) {
	for name, body := range map[string]string{
		"invalidViewSlot":          `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"views":[{"slot":"alpha.footer"}]}}`,
		"invalidSectionScope":      `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta","scope":"global"}]}}`,
		"projectScope":             `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"commands":[{"id":"beta.go","title":"Go","scope":"project"}]}}`,
		"reservedID":               `{"id":"workspace","name":"W","version":"0.1.0","protocol":1,"command":["run"]}`,
		"invalidArgsSchema":        `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"commands":[{"id":"beta.go","title":"Go","args":{"properties":{"x":{"type":"object"}}}}]}}`,
		"selfHostedSection":        `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta","host":"beta"}]}}`,
		"commandTimeoutOutOfRange": `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"commands":[{"id":"beta.go","title":"Go","timeout":601}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
			writeManifest(t, dir, body)
			_, err := plugin.Load(dir)
			assert.ErrorIs(t, err, plugin.ErrInvalidManifest)
		})
	}
}

func TestManifestMetadataOptional(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
	writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","icon":"mic","protocol":1,"command":["run"],"contributes":{"commands":[{"id":"beta.go","title":"Go"}]}}`)
	m, err := plugin.Load(dir)
	require.NoError(t, err)
	assert.Equal(t, []rpc.CommandDef{{ID: "beta.go", Title: "Go"}}, m.Contributes.Commands)
	assert.Equal(t, "mic", m.Icon)
}

func TestLoadRejectsInvalidExtraSlot(t *testing.T) {
	for _, slot := range []string{"main", "settings", "chat"} {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
		writeManifest(t, dir, fmt.Sprintf(`{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta","slots":[%q]}]}}`, slot))
		_, err := plugin.Load(dir)
		assert.ErrorIs(t, err, plugin.ErrInvalidManifest, slot)
	}
}

func TestManifestAcceptsChatSlotClaim(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
	writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"views":[{"slot":"alpha.chat"}]}}`)
	m, err := plugin.Load(dir)
	require.NoError(t, err)
	alpha := plugin.Manifest{ID: "alpha", Contributes: plugin.Contributes{Sections: []sdui.SectionDef{{ID: "alpha"}}}}
	assert.Equal(t, []sdui.ViewDef{{Slot: "alpha.chat", Plugin: "beta"}}, plugin.ViewDefs([]plugin.Manifest{alpha, m}, slog.New(slog.DiscardHandler)))
}

func TestLoadSettingsSlotOnlyForOwnID(t *testing.T) {
	for slot, ok := range map[string]bool{"beta.settings": true, "alpha.settings": false} {
		dir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
		writeManifest(t, dir, fmt.Sprintf(`{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"views":[{"slot":%q}]}}`, slot))
		_, err := plugin.Load(dir)
		if ok {
			assert.NoError(t, err, slot)
		} else {
			assert.ErrorIs(t, err, plugin.ErrInvalidManifest, slot)
		}
	}
}

func TestLoadChecksCommandIDStyle(t *testing.T) {
	tests := []struct {
		id string
		ok bool
	}{
		{id: "beta.worktree-new", ok: true},
		{id: "beta.worktree.set", ok: true},
		{id: "beta.setPort"},
		{id: "beta.a.b.c"},
		{id: "beta.kill--orphans"},
		{id: "beta"},
	}
	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
			writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"commands":[{"id":"`+tt.id+`","title":"Go"}]}}`)
			_, err := plugin.Load(dir)
			if tt.ok {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, plugin.ErrInvalidManifest)
			assert.ErrorContains(t, err, `command id "`+tt.id+`" must be beta.<noun>[.<verb>] in kebab-case`)
		})
	}
}

func TestLoadChecksShortcuts(t *testing.T) {
	tests := []struct {
		name      string
		shortcuts string
		ok        bool
	}{
		{name: "valid", shortcuts: `[{"keys":"cmd+shift+n","action":"New task","when":"list focused"},{"keys":"p","action":"Pause"}]`, ok: true},
		{name: "bad combo", shortcuts: `[{"keys":"hyper+r","action":"Run"}]`},
		{name: "reserved bare key", shortcuts: `[{"keys":"return","action":"Open"}]`},
		{name: "no action", shortcuts: `[{"keys":"cmd+r","action":" "}]`},
		{name: "duplicate keys", shortcuts: `[{"keys":"cmd+r","action":"Run"},{"keys":"cmd+r","action":"Rerun"}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
			writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"shortcuts":`+tt.shortcuts+`}}`)
			m, err := plugin.Load(dir)
			if !tt.ok {
				assert.ErrorIs(t, err, plugin.ErrInvalidManifest)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, plugin.Shortcut{Keys: "cmd+shift+n", Action: "New task", When: "list focused"}, m.Contributes.Shortcuts[0])
		})
	}
}

func TestBundledShortcutsAreInDocs(t *testing.T) {
	doc, err := os.ReadFile("../../docs/shortcuts.md")
	require.NoError(t, err)
	documented := docKeys(string(doc))
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	for _, path := range paths {
		m := loadBundled(t, path)
		for _, s := range m.Contributes.Shortcuts {
			assert.True(t, documented[keyLabel(s.Keys)], "%s: %s (%s) is not in docs/shortcuts.md", m.ID, s.Keys, keyLabel(s.Keys))
		}
	}
}

const agentTextBudget = 2500

var agentTextOver = map[string]int{
	"agents.ask-doc":    4225,
	"agents.gates":      3003,
	"agents.new":        9538,
	"agents.outcomes":   4425,
	"agents.quiz":       2562,
	"agents.sessions":   8914,
	"agents.transcript": 2940,
	"git.land":          3231,
	"triggers.add":      2810,
}

func TestAgentCommandTextFitsBudget(t *testing.T) {
	for _, c := range bundledAgentCommands(t) {
		size := agentText(c)
		limit, over := agentTextOver[c.ID]
		if !over {
			assert.LessOrEqual(t, size, agentTextBudget, "%s: description and argument texts are %d bytes; keep the MCP text short and move the details to docs/", c.ID, size)
			continue
		}
		assert.LessOrEqual(t, size, limit, "%s: description and argument texts grew to %d bytes over its old size %d", c.ID, size, limit)
		assert.Greater(t, size, agentTextBudget, "%s is %d bytes, within the budget now: remove it from agentTextOver", c.ID, size)
	}
}

func TestAgentCommandsAreInDocs(t *testing.T) {
	paths, err := filepath.Glob("../../docs/*.md")
	require.NoError(t, err)
	var docs strings.Builder
	for _, path := range paths {
		raw, err := os.ReadFile(path)
		require.NoError(t, err)
		docs.Write(raw)
	}
	for _, c := range bundledAgentCommands(t) {
		tool := strings.NewReplacer(".", "_", "-", "_").Replace(c.ID)
		assert.True(t, namesCommand(docs.String(), c.ID) || namesCommand(docs.String(), tool), "%s (MCP tool %s) is an agent command that no docs/*.md names", c.ID, tool)
	}
}

func bundledAgentCommands(t *testing.T) []rpc.CommandDef {
	t.Helper()
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	var out []rpc.CommandDef
	for _, path := range paths {
		for _, c := range loadBundled(t, path).Contributes.Commands {
			if c.Agent {
				out = append(out, c)
			}
		}
	}
	return out
}

func agentText(c rpc.CommandDef) int {
	size := len(c.Description)
	if c.Args != nil {
		for _, p := range c.Args.Properties {
			size += propText(p)
		}
	}
	return size
}

func propText(p schema.Prop) int {
	size := len(p.Description)
	if p.Items != nil {
		size += propText(*p.Items)
	}
	for _, q := range p.Properties {
		size += propText(q)
	}
	return size
}

func namesCommand(doc, id string) bool {
	for i := 0; ; {
		j := strings.Index(doc[i:], id)
		if j < 0 {
			return false
		}
		end := i + j + len(id)
		if end == len(doc) || !strings.ContainsRune("abcdefghijklmnopqrstuvwxyz0123456789-_", rune(doc[end])) {
			return true
		}
		i = end
	}
}

func loadBundled(t *testing.T, path string) plugin.Manifest {
	t.Helper()
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	var m plugin.Manifest
	require.NoError(t, json.Unmarshal(raw, &m))
	dir := t.TempDir()
	require.NotEmpty(t, m.Command, path)
	require.NoError(t, os.WriteFile(filepath.Join(dir, m.Command[0]), []byte("#!/bin/sh\n"), 0o700))
	writeManifest(t, dir, string(raw))
	m, err = plugin.Load(dir)
	require.NoError(t, err)
	return m
}

func docKeys(doc string) map[string]bool {
	keys := map[string]bool{}
	for line := range strings.Lines(doc) {
		cells := strings.Split(line, "|")
		if !strings.HasPrefix(line, "|") || len(cells) < 3 {
			continue
		}
		for _, k := range strings.FieldsFunc(cells[1], func(r rune) bool { return strings.ContainsRune(" ,/()", r) }) {
			keys[k] = true
		}
	}
	return keys
}

func keyLabel(combo string) string {
	parts := strings.Split(combo, "+")
	mods, key := parts[:len(parts)-1], parts[len(parts)-1]
	names := map[string]string{"return": "↩", "tab": "⇥", "space": "Space", "delete": "⌫", "esc": "⎋", "left": "←", "right": "→", "down": "↓", "up": "↑"}
	label, named := names[key]
	if !named {
		label = strings.ToUpper(key)
	}
	const plain, shifted = "1234567890=-][';,/.`", `!@#$%^&*()+_}{":<?>~`
	if i := strings.Index(plain, key); !named && i >= 0 && slices.Contains(mods, "shift") {
		label = shifted[i : i+1]
	}
	var b strings.Builder
	for _, m := range []struct{ name, glyph string }{{"ctrl", "⌃"}, {"opt", "⌥"}, {"shift", "⇧"}, {"cmd", "⌘"}} {
		if slices.Contains(mods, m.name) {
			b.WriteString(m.glyph)
		}
	}
	return b.String() + label
}

func TestManifestAliases(t *testing.T) {
	tests := []struct {
		name    string
		aliases string
		ok      bool
	}{
		{name: "valid", aliases: `[{"id":"beta.graph-run","title":"Run","aliases":["graphs.run"]}]`, ok: true},
		{name: "own command id", aliases: `[{"id":"beta.graph-run","title":"Run","aliases":["beta.graph-list"]},{"id":"beta.graph-list","title":"List"}]`},
		{name: "repeated", aliases: `[{"id":"beta.graph-run","title":"Run","aliases":["graphs.run"]},{"id":"beta.graph-list","title":"List","aliases":["graphs.run"]}]`},
		{name: "no noun", aliases: `[{"id":"beta.graph-run","title":"Run","aliases":["graphs"]}]`},
		{name: "upper case", aliases: `[{"id":"beta.graph-run","title":"Run","aliases":["Graphs.Run"]}]`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
			writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"commands":`+tt.aliases+`}}`)
			m, err := plugin.Load(dir)
			if !tt.ok {
				assert.ErrorIs(t, err, plugin.ErrInvalidManifest)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, []string{"graphs.run"}, m.Contributes.Commands[0].Aliases)
		})
	}
}

func TestManifestRefusesAScreenOfAForeignSection(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
	load := func(screens string) error {
		writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta"}],"screens":`+screens+`}}`)
		_, err := plugin.Load(dir)
		return err
	}
	require.NoError(t, load(`[{"id":"beta.list"},{"id":"beta.job","params":["id"],"parent":"beta.list","detailOf":"beta.list"}]`))
	assert.ErrorIs(t, load(`[{"id":"alpha.list"}]`), plugin.ErrInvalidManifest)
	assert.ErrorIs(t, load(`[{"id":"beta.sidebar"}]`), plugin.ErrInvalidManifest)
	assert.ErrorIs(t, load(`[{"id":"beta.job","parent":"alpha.list"}]`), plugin.ErrInvalidManifest)
	writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta","slots":["extra"]}],"screens":[{"id":"beta.extra"}]}}`)
	_, err := plugin.Load(dir)
	assert.ErrorIs(t, err, plugin.ErrInvalidManifest)
}

func TestManifestRefusesABadLegacyScreen(t *testing.T) {
	dir := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
	load := func(screens string) error {
		writeManifest(t, dir, `{"id":"beta","name":"Beta","version":"0.1.0","protocol":1,"command":["run"],"contributes":{"sections":[{"id":"beta","title":"Beta"},{"id":"beta.more","title":"More"},{"id":"beta.app","title":"App","scope":"app"}],"screens":`+screens+`}}`)
		_, err := plugin.Load(dir)
		return err
	}
	list := `{"id":"beta.list","legacy":{"slot":"beta.sidebar"}}`
	job := func(legacy string) string {
		return `[` + list + `,{"id":"beta.job","params":["id"],"legacy":` + legacy + `}]`
	}
	require.NoError(t, load(job(`{"slot":"beta.main","param":"id","from":"beta.sidebar","mode":"always"}`)))
	require.NoError(t, load(`[{"id":"beta.app.list","legacy":{"slot":"beta.app.sidebar"}}]`))
	for _, bad := range []string{
		job(`{"slot":"beta.more.main","param":"id","from":"beta.sidebar"}`),
		job(`{"slot":"beta.sidebar","param":"id","from":"beta.sidebar"}`),
		job(`{"slot":"beta.main","param":"other","from":"beta.sidebar"}`),
		job(`{"slot":"beta.main","from":"beta.sidebar"}`),
		job(`{"slot":"beta.main","param":"id","from":"beta.status"}`),
		job(`{"slot":"beta.main","param":"id","from":"beta.sidebar","mode":"watched"}`),
		job(`{"slot":"beta.main","mode":"sometimes"}`),
		`[{"id":"beta.app.list","legacy":{"slot":"beta.app.sidebar","mode":"watched"}}]`,
	} {
		assert.ErrorIs(t, load(bad), plugin.ErrInvalidManifest, bad)
	}
}
