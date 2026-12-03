package main_test

import (
	"context"
	"encoding/json"
	"net"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/sourcegraph/jsonrpc2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
)

const boardAsk = `<h2>Hero</h2><p>Three heroes.</p>
<figure><cm-board id="hero" src="board.html" width="1400" title="Hero A"></cm-board><figcaption>A</figcaption></figure>
<cm-ask id="hero-pick" header="Hero" about="hero">Which hero?
  <cm-option recommended label="A">calm</cm-option>
  <cm-option label="B">loud</cm-option>
</cm-ask>
`

type boardApp struct {
	mu    sync.Mutex
	calls []map[string]any
}

func (a *boardApp) got() []map[string]any {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]map[string]any(nil), a.calls...)
}

func (f *fixture) boardApp(t *testing.T, png []byte) *boardApp {
	t.Helper()
	return f.app(t, png, "board.render")
}

func (f *fixture) app(t *testing.T, png []byte, handle string) *boardApp {
	t.Helper()
	serverSide, clientSide := net.Pipe()
	server := f.h.Srv.ServeConn(context.Background(), jsonrpc2.NewPlainObjectStream(serverSide), rpc.Caller{})
	app := &boardApp{}
	handler := jsonrpc2.HandlerWithError(func(_ context.Context, _ *jsonrpc2.Conn, req *jsonrpc2.Request) (any, error) {
		if req.Method != "board.render" {
			return nil, nil
		}
		var call map[string]any
		if err := json.Unmarshal(*req.Params, &call); err != nil {
			return nil, err
		}
		app.mu.Lock()
		app.calls = append(app.calls, call)
		app.mu.Unlock()
		return map[string]any{"png": png, "width": 2520, "height": 1400}, nil
	})
	conn := jsonrpc2.NewConn(context.Background(), jsonrpc2.NewPlainObjectStream(clientSide), jsonrpc2.AsyncHandler(handler))
	t.Cleanup(func() {
		conn.Close()
		server.Close()
	})
	require.NoError(t, conn.Call(t.Context(), "client.register", map[string]any{"handles": []string{handle}}, nil))
	return app
}

func TestAskDocStoresABoardAsAPNGPicture(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	app := f.boardApp(t, []byte("\x89PNG\r\n\x1a\nboard"))
	dir := f.session(t, workspace, session).Worktree
	write(t, filepath.Join(dir, "board.html"), "<p>board</p>")

	res, err := f.askDoc(t, workspace, session, boardAsk)

	require.NoError(t, err)
	body := f.askRead(t, workspace, session, res.Request).HTML
	assert.Contains(t, body, `<img src="data:image/png;base64,iVBORw0KGgpib2FyZA==" alt="Hero A">`)
	assert.Contains(t, body, `data-kind="image"`)
	calls := app.got()
	require.Len(t, calls, 1)
	assert.Equal(t, 1400.0, calls[0]["width"])
	assert.Equal(t, workspace, calls[0]["workspaceId"])
	path, root := calls[0]["path"].(string), calls[0]["root"].(string)
	assert.True(t, strings.HasSuffix(path, "board.html"))
	assert.True(t, strings.HasPrefix(path, root), "%s is inside %s", path, root)
}

func TestAskDocRefusesABoardWhenNoAppCanDrawIt(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	write(t, filepath.Join(f.session(t, workspace, session).Worktree, "board.html"), "<p>board</p>")

	_, err := f.askDoc(t, workspace, session, boardAsk)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "no Clubmate app is running to draw the board")
	assert.False(t, f.session(t, workspace, session).NeedsYou)
}

func TestAskDocSaysTheRunningAppIsTooOldToDrawBoards(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	f.app(t, nil, "ui.confirm")
	write(t, filepath.Join(f.session(t, workspace, session).Worktree, "board.html"), "<p>board</p>")

	_, err := f.askDoc(t, workspace, session, boardAsk)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "too old to draw boards: update Clubmate")
}
