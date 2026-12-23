package main

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/secretsapi"
)

func TestAStoredSecretDoesNotReachTheServer(t *testing.T) {
	const value, later = "hunter2/Users/me/x9", "stored-later-77"
	e := newTeamEnv(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitIn(t, dir, "init", "-q")
	doc := writeFile(t, filepath.Join(dir, "plan.md"), "# "+value+"\nThe password is "+value)
	e.a.docDirs = func(context.Context, string) []string { return []string{dir} }
	b := e.a.testBoard(t)
	c := e.a.testCard(t, b, "dev", stateWorking)
	e.host.stores(value, errors.New("the Keychain is locked"))
	e.post(c.ID, "Use "+value+", not "+later)
	_, err = e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: "agent:fa_1", Step: "dev", Text: "see `" + doc + "`"})
	require.NoError(t, err)
	require.NoError(t, e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil))
	testutil.Eventually(t, func() bool { return e.a.feedStatus(testWS, b.ID).Error == errNoMask.Error() }, waitFor)
	require.Empty(t, e.there(b.ID), "nothing goes up while a stored value cannot be read")

	e.host.stores(value, nil)
	e.live(b.ID)
	assert.NotContains(t, e.serverText(b.ID), "hunter2")
	assert.Contains(t, e.serverText(b.ID), "Use ‹DB_PASS›, not "+later)

	e.host.stores(later, nil)
	e.a.busEvent(t.Context(), nil, "", pluginsdk.Event{Topic: secretsapi.TopicChanged, Payload: []byte(`{"values":1}`)})
	testutil.Eventually(t, func() bool { return !strings.Contains(e.serverText(b.ID), later) }, waitFor)
}

func (e *teamEnv) serverText(board string) string {
	sh, _ := e.a.store.share(testWS, board)
	client, err := e.a.teams.client(e.t.Context(), sh.Server, board)
	require.NoError(e.t, err)
	var got boardwire.ChangesReply
	require.NoError(e.t, client.call(e.t.Context(), boardwire.MethodChanges, board, boardwire.ChangesArgs{}, &got))
	require.False(e.t, got.More)
	var all strings.Builder
	for _, r := range got.Put {
		all.Write(r.Body)
	}
	files, err := filepath.Glob(filepath.Join(e.dir, "blobs", board, "*"))
	require.NoError(e.t, err)
	require.NotEmpty(e.t, files)
	for _, path := range files {
		raw, err := os.ReadFile(path)
		if errors.Is(err, fs.ErrNotExist) {
			return e.serverText(board)
		}
		require.NoError(e.t, err)
		all.Write(raw)
	}
	return all.String()
}
