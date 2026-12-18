package claudehooks_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/hooks/claudehooks"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, []byte(content), 0o644))
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	return string(data)
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	require.NoError(t, err)
	return string(data)
}

func idOf(t *testing.T, path, text string) string {
	t.Helper()
	res, err := claudehooks.Load(claudehooks.Paths{ConfigDir: filepath.Dir(path)})
	require.NoError(t, err)
	for _, h := range res.Hooks {
		if h.Text == text {
			return h.ID
		}
	}
	t.Fatalf("no hook %q in %s", text, path)
	return ""
}

func TestPluginDirsFromInstalledList(t *testing.T) {
	t.Parallel()
	cfg := t.TempDir()
	write(t, filepath.Join(cfg, "settings.json"), `{"enabledPlugins":{"b@m":true,"a@m":true,"off@m":false,"old@m":true,"missing@m":true}}`)
	write(t, filepath.Join(cfg, "plugins", "installed_plugins.json"), `{"version":2,"plugins":{
		"a@m":[{"scope":"project","installPath":"/p/a-project"},{"scope":"user","installPath":"/p/a"}],
		"b@m":[{"scope":"local","installPath":"/p/b"}],
		"off@m":[{"scope":"user","installPath":"/p/off"}],
		"old@m":{"version":"1","installPath":"/p/old"}}}`)

	assert.Equal(t, []claudehooks.PluginDir{{Name: "a@m", Dir: "/p/a"}, {Name: "b@m", Dir: "/p/b"}, {Name: "old@m", Dir: "/p/old"}}, claudehooks.PluginDirs(cfg))
}

func TestLoadAllSources(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	cfg, project, plug := filepath.Join(root, "cfg"), filepath.Join(root, "project"), filepath.Join(root, "plug")
	managed := filepath.Join(root, "managed-settings.json")
	write(t, filepath.Join(cfg, "settings.json"), `{"hooks":{
		"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"guard","timeout":7}]}],
		"Stop":[{"hooks":[{"type":"prompt","prompt":"check","model":"m"},{"type":"http","url":"https://h/x"},{"type":"mcp_tool","server":"s","tool":"t"}]}]}}`)
	write(t, filepath.Join(project, ".claude", "settings.json"), `{"hooks":{
		"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"guard","timeout":7}]}],
		"UserPromptSubmit":[{"matcher":"*","hooks":[{"type":"command","command":"ctx"}]}]}}`)
	write(t, filepath.Join(project, ".claude", "settings.local.json"), `{"disableAllHooks":true,"hooks":{"FutureEvent":[{"hooks":[{"type":"command","command":"later"}]}]}}`)
	write(t, managed, `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"audit"}]}]}}`)
	write(t, filepath.Join(root, "managed-settings.d", "10-more.json"), `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"audit2"}]}]}}`)
	write(t, filepath.Join(root, "managed-settings.d", "notes.txt"), `not json`)
	write(t, filepath.Join(plug, "hooks", "hooks.json"), `{"description":"d","hooks":{"SessionStart":[{"matcher":"startup","hooks":[{"type":"command","command":"hello"}]}]}}`)

	res, err := claudehooks.Load(claudehooks.Paths{ConfigDir: cfg, Project: project, Managed: managed, Plugins: []claudehooks.PluginDir{{Name: "p@m", Dir: plug}}})

	require.NoError(t, err)
	counts := map[claudehooks.Source]int{}
	byText := map[string]claudehooks.Hook{}
	ids := map[string]bool{}
	for _, h := range res.Hooks {
		counts[h.Source]++
		byText[h.Text] = h
		ids[h.ID] = true
	}
	assert.Equal(t, map[claudehooks.Source]int{"user": 4, "project": 2, "local": 1, "managed": 2, "plugin": 1}, counts)
	assert.Len(t, ids, len(res.Hooks))
	assert.Equal(t, map[claudehooks.Source]bool{"local": true}, res.Disabled)
	guards := 0
	for _, h := range res.Hooks {
		if h.Text == "guard" {
			guards++
			assert.Equal(t, map[claudehooks.Source]claudehooks.Source{"user": "", "project": "user"}[h.Source], h.SameAs)
		} else {
			assert.Empty(t, h.SameAs)
		}
	}
	assert.Equal(t, 2, guards)
	var guard claudehooks.Hook
	for _, h := range res.Hooks {
		if h.Text == "guard" {
			guard = h
			break
		}
	}
	assert.Equal(t, claudehooks.Hook{ID: guard.ID, Event: "PreToolUse", Matcher: "Bash", Kind: "command", Text: "guard", Timeout: 7, Source: "user",
		Path: filepath.Join(cfg, "settings.json"), Editable: true, On: true, Raw: guard.Raw}, guard)
	assert.JSONEq(t, `{"type":"command","command":"guard","timeout":7}`, string(guard.Raw))
	assert.Equal(t, "", byText["ctx"].Matcher)
	assert.Equal(t, "prompt", byText["check"].Kind)
	assert.False(t, byText["https://h/x"].Editable)
	assert.Equal(t, "mcp_tool", byText["s/t"].Kind)
	assert.Equal(t, "FutureEvent", byText["later"].Event)
	assert.False(t, byText["audit2"].Editable)
	assert.Equal(t, "startup", byText["hello"].Matcher)
}

func TestSaveKeepsOtherBytes(t *testing.T) {
	t.Parallel()
	hook := func(kind, text string, timeout int, event, matcher string) claudehooks.Hook {
		return claudehooks.Hook{Event: event, Matcher: matcher, Kind: kind, Text: text, Timeout: timeout}
	}
	cases := []struct {
		name string
		do   func(path string) error
	}{
		{"add_hooks_absent", func(path string) error {
			return claudehooks.Save(path, hook("command", "echo hi", 5, "PreToolUse", "Bash"), "")
		}},
		{"add_crlf_no_final_newline", func(path string) error {
			return claudehooks.Save(path, hook("command", "second", 0, "PreToolUse", "Bash"), "")
		}},
		{"edit", func(path string) error {
			return claudehooks.Save(path, hook("command", "fmt --fast", 20, "PostToolUse", "Edit|Write"), idOf(t, path, "fmt"))
		}},
		{"delete_sole", func(path string) error {
			return claudehooks.Delete(path, idOf(t, path, "bye"))
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			path := filepath.Join(dir, "settings.json")
			write(t, path, fixture(t, c.name+".in.json"))

			require.NoError(t, c.do(path))

			assert.Equal(t, fixture(t, c.name+".golden.json"), read(t, path))
		})
	}
}

func TestSaveEditMovesHookOutOfSharedGroup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.json")
	write(t, path, `{"hooks":{"PostToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"a"},{"type":"command","command":"b","async":true}]}]}}`)

	require.NoError(t, claudehooks.Save(path, claudehooks.Hook{Event: "PostToolUse", Matcher: "Write", Kind: "command", Text: "b"}, idOf(t, path, "b")))

	assert.JSONEq(t, `{"hooks":{"PostToolUse":[
		{"matcher":"Edit","hooks":[{"type":"command","command":"a"}]},
		{"matcher":"Write","hooks":[{"type":"command","command":"b","async":true}]}]}}`, read(t, path))
}

func TestSaveCreatesMissingFileAndFollowsSymlink(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	fresh := filepath.Join(dir, ".claude", "settings.local.json")
	require.NoError(t, claudehooks.Save(fresh, claudehooks.Hook{Event: "Stop", Kind: "prompt", Text: "done?"}, ""))
	assert.Equal(t, "{\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"prompt\",\n            \"prompt\": \"done?\"\n          }\n        ]\n      }\n    ]\n  }\n}\n", read(t, fresh))

	target := filepath.Join(dir, "dotfiles", "settings.json")
	write(t, target, "{}")
	link := filepath.Join(dir, "settings.json")
	require.NoError(t, os.Symlink(target, link))
	require.NoError(t, claudehooks.Save(link, claudehooks.Hook{Event: "Stop", Kind: "command", Text: "x"}, ""))

	info, err := os.Lstat(link)
	require.NoError(t, err)
	assert.NotZero(t, info.Mode()&os.ModeSymlink)
	assert.Contains(t, read(t, target), `"command": "x"`)
}

func TestSaveRefusesBrokenFile(t *testing.T) {
	t.Parallel()
	for name, content := range map[string]string{"truncated": `{"hooks": {`, "array": `[]`, "comment": "{\n// c\n}"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "settings.json")
			write(t, path, content)
			h := claudehooks.Hook{Event: "Stop", Kind: "command", Text: "x"}

			assert.Error(t, claudehooks.Save(path, h, ""))
			assert.Error(t, claudehooks.Delete(path, "id"))
			_, err := claudehooks.TurnOff(path, "id")
			assert.Error(t, err)
			assert.Error(t, claudehooks.TurnOn(claudehooks.Stored{Path: path, Event: "Stop", Raw: json.RawMessage(`{"type":"command","command":"x"}`)}))

			assert.Equal(t, content, read(t, path))
		})
	}
}

func TestSaveRefusesToEditOtherKinds(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "settings.json")
	content := `{"hooks":{"Stop":[{"hooks":[{"type":"http","url":"https://h"}]}]}}`
	write(t, path, content)

	err := claudehooks.Save(path, claudehooks.Hook{Event: "Stop", Kind: "command", Text: "x"}, idOf(t, path, "https://h"))

	assert.ErrorIs(t, err, claudehooks.ErrNotEdit)
	assert.Equal(t, content, read(t, path))
}

func TestTurnOffOnRoundTrip(t *testing.T) {
	t.Parallel()
	files := map[string]string{
		"middle": fixture(t, "edit.in.json"),
		"last":   `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"one"},{"type":"command","command":"two"}]}]}}`,
		"sole":   fixture(t, "delete_sole.in.json"),
		"group":  "{\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t{\"hooks\": [{\"type\": \"command\", \"command\": \"one\"}]},\n\t\t\t{\"matcher\": \"x\", \"hooks\": [{\"type\": \"command\", \"command\": \"two\"}]}\n\t\t]\n\t}\n}",
	}
	texts := map[string][]string{"middle": {"fmt", "lint"}, "last": {"one", "two"}, "sole": {"bye"}, "group": {"one", "two"}}
	for name, content := range files {
		for _, text := range texts[name] {
			t.Run(name+"/"+text, func(t *testing.T) {
				t.Parallel()
				path := filepath.Join(t.TempDir(), "settings.json")
				write(t, path, content)

				stored, err := claudehooks.TurnOff(path, idOf(t, path, text))
				require.NoError(t, err)
				assert.NotContains(t, read(t, path), `"command": "`+text+`"`)
				persisted, err := json.Marshal(stored)
				require.NoError(t, err)
				var back claudehooks.Stored
				require.NoError(t, json.Unmarshal(persisted, &back))
				require.NoError(t, claudehooks.TurnOn(back))

				assert.Equal(t, content, read(t, path))
			})
		}
	}
}

func TestTurnOnAfterGroupRemoved(t *testing.T) {
	t.Parallel()
	original := `{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"a"}]},{"matcher":"Edit","hooks":[{"type":"command","command":"b"},{"type":"command","command":"c"}]}]}}`
	cases := map[string]struct{ edited, want string }{
		"group gone, event kept": {
			`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"a"}]}]}}`,
			`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"a"}]},{"matcher":"Edit","hooks":[{"type":"command","command":"b"}]}]}}`,
		},
		"event gone": {
			`{"hooks":{}}`,
			`{"hooks":{"PreToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"b"}]}]}}`,
		},
		"hooks key gone": {
			`{"model":"x"}`,
			`{"model":"x","hooks":{"PreToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"b"}]}]}}`,
		},
		"same matcher in another place": {
			`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[]},{"matcher":"Other","hooks":[]},{"matcher":"Edit","hooks":[{"type":"command","command":"c"}]}]}}`,
			`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[]},{"matcher":"Other","hooks":[]},{"matcher":"Edit","hooks":[{"type":"command","command":"c"},{"type":"command","command":"b"}]}]}}`,
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			path := filepath.Join(t.TempDir(), "settings.json")
			write(t, path, original)
			stored, err := claudehooks.TurnOff(path, idOf(t, path, "b"))
			require.NoError(t, err)
			write(t, path, c.edited)

			require.NoError(t, claudehooks.TurnOn(stored))

			assert.JSONEq(t, c.want, read(t, path))
		})
	}
}
