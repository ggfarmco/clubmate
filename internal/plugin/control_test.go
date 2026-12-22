package plugin_test

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
)

func TestDisabledPluginIsHiddenUntilEnabled(t *testing.T) {
	h := testutil.NewHarness(t)
	p := h.CreateWorkspace(t, "demo")
	editor := func(id, extra string) string {
		return fmt.Sprintf(`{"id":%q,"name":%q,"version":"0.1.0","protocol":1,"command":["echo"]%s,"contributes":{"sections":[{"id":%q,"title":%q}],"commands":[{"id":"%s.say","title":"Say","provides":["editor.open"]}]}}`, id, id, extra, id, id, id)
	}
	root := testutil.EchoPluginDirAs(t, editor("alpha", ""), editor("beta", `,"enabledByDefault":false`))
	h.Start(t, root)
	c := h.Client(t)
	state := func(id string) plugin.Status {
		i := slices.IndexFunc(h.Sup.Statuses(), func(st plugin.Status) bool { return st.ID == id })
		return h.Sup.Statuses()[i]
	}
	testutil.Eventually(t, func() bool { return state("alpha").State == plugin.StateRunning }, 5*time.Second)
	sections := func() []string {
		var list []internalsdui.Section
		require.NoError(t, c.Call(t.Context(), "ui.sections", struct{}{}, &list))
		var ids []string
		for _, s := range list {
			ids = append(ids, s.ID)
		}
		return ids
	}
	opener := func() string {
		var out struct {
			Plugin string `json:"plugin"`
		}
		require.NoError(t, c.Call(t.Context(), "command.run", map[string]any{"id": "editor.open", "workspaceId": p.ID}, &out))
		return out.Plugin
	}
	providers := func() rpc.CapabilityProviders {
		var out rpc.CapabilityProviders
		require.NoError(t, c.Call(t.Context(), "capability.providers", map[string]string{"name": "editor.open"}, &out))
		return out
	}

	beta := state("beta")
	assert.Equal(t, []any{plugin.StateDisabled, 0, false}, []any{beta.State, beta.PID, beta.Enabled})
	assert.Equal(t, []string{"alpha"}, sections())
	assert.ErrorIs(t, c.Call(t.Context(), "command.run", map[string]any{"id": "beta.say", "workspaceId": p.ID}, nil), rpc.ErrNotFound)
	assert.ErrorIs(t, c.Call(t.Context(), "plugin.restart", map[string]string{"id": "beta"}, nil), rpc.ErrPluginUnavailable)
	assert.ErrorIs(t, c.Call(t.Context(), "capability.set-default", map[string]string{"name": "editor.open", "plugin": "beta"}, nil), rpc.ErrPluginUnavailable)
	assert.Equal(t, rpc.CapabilityProviders{Default: "alpha", Providers: []rpc.CapabilityProvider{{Plugin: "alpha", Name: "alpha", Enabled: true}, {Plugin: "beta", Name: "beta"}}}, providers())

	require.NoError(t, c.Call(t.Context(), "plugin.set-enabled", map[string]any{"id": "beta", "enabled": true}, nil))
	testutil.Eventually(t, func() bool { return state("beta").State == plugin.StateRunning }, 5*time.Second)
	assert.Equal(t, []string{"alpha", "beta"}, sections())
	assert.Equal(t, "alpha", opener())
	require.NoError(t, c.Call(t.Context(), "capability.set-default", map[string]string{"name": "editor.open", "plugin": "beta"}, nil))
	assert.Equal(t, "beta", opener())
	assert.Equal(t, "beta", providers().Default)

	require.NoError(t, c.Call(t.Context(), "plugin.set-enabled", map[string]any{"id": "alpha", "enabled": false}, nil))
	alpha := state("alpha")
	assert.Equal(t, []any{plugin.StateDisabled, 0, false}, []any{alpha.State, alpha.PID, alpha.Enabled})
	assert.Equal(t, []string{"beta"}, sections())
	require.NoError(t, c.Call(t.Context(), "plugin.set-enabled", map[string]any{"id": "beta", "enabled": false}, nil))
	assert.ErrorIs(t, c.Call(t.Context(), "command.run", map[string]any{"id": "editor.open", "workspaceId": p.ID}, nil), rpc.ErrNotFound)

	manifests, errs := plugin.Discover([]string{root})
	require.Empty(t, errs)
	reloaded, err := plugin.NewControl(t.Context(), h.KV, manifests)
	require.NoError(t, err)
	assert.False(t, reloaded.StartEnabled(manifests[0]))
	assert.False(t, reloaded.StartEnabled(manifests[1]))
}

func TestEditorStateFollowsNeovimOnly(t *testing.T) {
	h := testutil.NewHarness(t)
	h.Start(t, testutil.EchoPluginDirAs(t, `{"id":"editor-nvim","name":"Neovim","version":"0.1.0","protocol":1,"command":["echo"],"enabledByDefault":false}`))
	c := h.Client(t)
	state := func() rpc.EditorState {
		var out rpc.EditorState
		require.NoError(t, c.Call(t.Context(), "editor.state", struct{}{}, &out))
		return out
	}
	settings := rpc.EditorCommand{ID: "settings", Title: "Open Settings › Code and terminal", Detail: "Settings"}

	off := state()
	assert.Equal(t, []any{[]string{}, "hidden", "Neovim is off: no editor page. Full diff and Open in editor are hidden; edit cards keep their inline diff."}, []any{off.Enabled, off.Review, off.Caption})
	assert.Equal(t, []rpc.EditorCommand{{ID: "nvim-on", Title: "Turn on Neovim", Detail: "Editors"}, settings}, off.Commands)

	require.NoError(t, c.Call(t.Context(), "plugin.set-enabled", map[string]any{"id": "editor-nvim", "enabled": true}, nil))
	on := state()
	assert.Equal(t, []any{[]string{"editor-nvim"}, "diffview"}, []any{on.Enabled, on.Review})
	assert.Equal(t, []rpc.EditorCommand{{ID: "nvim-off", Title: "Turn off Neovim", Detail: "Editors"}, settings}, on.Commands)
}
