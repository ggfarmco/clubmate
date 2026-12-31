package plugin_test

import (
	"encoding/json"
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
	"clubmate/pkg/contract"
)

func writeManifest(t *testing.T, dir, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, "run"), []byte("#!/bin/sh\n"), 0o700))
	require.NoError(t, os.WriteFile(filepath.Join(dir, "plugin.json"), []byte(body), 0o600))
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

const agentTextBudget = 2000

func TestAgentCommandTextFitsBudget(t *testing.T) {
	for _, c := range bundledAgentCommands(t) {
		assert.LessOrEqual(t, agentText(c), agentTextBudget, "%s: the description and argument texts agents see are %d bytes; keep them short and move the rest to details", c.ID, agentText(c))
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
			if !p.AgentHidden {
				size += propText(p)
			}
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

// farAccess names all that a paired device may do. A new line there opens something to each phone of the user, so it is a decision and not a side effect.
const farAccess = "testdata/far-access.txt"

func TestWhatAnotherDeviceMayCall(t *testing.T) {
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	var open []string
	for _, path := range paths {
		m := loadBundled(t, path)
		for _, c := range m.Contributes.Commands {
			assert.NotEmpty(t, c.Right, "command %s names no right", c.ID)
			if !slices.Contains(c.Needs, contract.NeedsLocal) {
				open = append(open, "command "+c.ID)
			}
		}
		for _, sc := range m.Contributes.Screens {
			assert.NotEmpty(t, sc.Right, "screen %s names no right", sc.ID)
			for name, action := range sc.Actions {
				assert.NotEmpty(t, action.Right, "action %s.%s names no right", sc.ID, name)
			}
			if slices.Contains(sc.Needs, contract.NeedsLocal) {
				continue
			}
			open = append(open, "screen "+sc.ID)
			for name, a := range sc.Actions {
				if !slices.Contains(a.Needs, contract.NeedsLocal) {
					open = append(open, "action "+sc.ID+" "+name)
				}
			}
		}
	}
	sameLines(t, farAccess, open)
}

// readerAccess names all that a right to look opens and that is not known to only read. A line there says that the entry moves, marks or copies, or names the device that asks, and changes nothing that others see or that an agent reads.
const readerAccess = "testdata/reader-access.txt"

func TestARightToLookChangesNothing(t *testing.T) {
	looks := []string{contract.RightNone, contract.RightMember, contract.RightWorkSee, contract.RightBoardWatch}
	paths, err := filepath.Glob("../../plugins/*/plugin.json")
	require.NoError(t, err)
	var open []string
	for _, path := range paths {
		m := loadBundled(t, path)
		for _, c := range m.Contributes.Commands {
			if !c.ReadOnly && slices.Contains(looks, c.Right) {
				open = append(open, "command "+c.ID+" "+c.Right)
			}
		}
		for _, sc := range m.Contributes.Screens {
			for name, a := range sc.Actions {
				if slices.Contains(looks, a.Right) {
					open = append(open, "action "+sc.ID+" "+name+" "+a.Right)
				}
			}
		}
	}
	sameLines(t, readerAccess, open)
}

func sameLines(t *testing.T, path string, got []string) {
	t.Helper()
	slices.Sort(got)
	want, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, strings.Split(strings.TrimSpace(string(want)), "\n"), got)
}
