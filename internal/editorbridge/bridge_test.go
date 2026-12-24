package editorbridge_test

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

type editorPipes struct {
	io.Reader
	io.WriteCloser
}

func TestAnEditorStaysConnectedThroughARestartOfThePlugin(t *testing.T) {
	h := testutil.NewPluginHarness(t, testutil.BuildPluginDir(t, "clubmate/plugins/editors", "plugins/editors/plugin.json"))
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	core := h.Client(t)
	unsaved := filepath.Join(repo, "draft.go")
	editor := startBridge(t, h, func(req *jsonrpc2.Request) any { return map[string][]string{"paths": {unsaved}} })
	var opened struct {
		Protocol int    `json:"protocol"`
		Nrev     string `json:"nrev"`
	}
	hello := map[string]any{"protocol": 1, "editor": map[string]string{"name": "Pad"}, "roots": []string{"/nowhere"}, "capabilities": []string{contract.EditorCanUnsaved}}
	require.ErrorContains(t, editor.Call(t.Context(), "initialize", hello, &opened), "Open this folder in Clubmate first")
	hello["roots"] = []string{repo}
	require.NoError(t, editor.Call(t.Context(), "initialize", hello, &opened))
	assert.Equal(t, contract.EditorProtocol, opened.Protocol)
	guard := func() error {
		return core.Call(t.Context(), "command.run", map[string]any{"id": "editors.guard-switch", "workspaceId": p.ID, "args": map[string]string{"root": repo}}, nil)
	}
	require.ErrorContains(t, guard(), "Pad: draft.go")

	require.NoError(t, core.Call(t.Context(), "plugin.restart", map[string]string{"id": "editors"}, nil))

	testutil.Eventually(t, func() bool { return guard() != nil }, 15*time.Second)
	require.ErrorContains(t, guard(), "Pad: draft.go")
	require.NoError(t, editor.Close())
	testutil.Eventually(t, func() bool { return guard() == nil }, 5*time.Second)
}

func startBridge(t *testing.T, h *testutil.PluginHarness, answer func(*jsonrpc2.Request) any) *jsonrpc2.Conn {
	t.Helper()
	cmd := exec.Command(testutil.BuildBinary(t, "clubmate/cmd/clubmate"), "editor")
	cmd.Env = append(os.Environ(), "CLUBMATE_STATE_DIR="+h.Dirs.State, "CLUBMATE_RUNTIME_DIR="+h.Dirs.Runtime)
	cmd.Stderr = os.Stderr
	in, err := cmd.StdinPipe()
	require.NoError(t, err)
	out, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	t.Cleanup(func() { assert.NoError(t, cmd.Wait()) })
	stream := jsonrpc2.NewBufferedStream(editorPipes{Reader: out, WriteCloser: in}, jsonrpc2.VSCodeObjectCodec{})
	handle := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		return answer(req), nil
	})
	conn := jsonrpc2.NewConn(context.Background(), stream, handle)
	t.Cleanup(func() { conn.Close() })
	return conn
}
