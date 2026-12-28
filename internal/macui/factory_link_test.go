package macui_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/kv"
)

func TestFactoryLinkRecovery(t *testing.T) {
	in := start(t, "macui-link-form", "")
	require.NotEmpty(t, in.workspace)
	var b struct{ ID string }
	in.json(&b, "command", "run", "factory.board-new", "template=development", "title=Workshop", "repo="+in.repo)
	require.NotEmpty(t, b.ID)
	// Seed a removed board on this isolated Mac without a live team server.
	db, err := kv.Open(filepath.Join(in.dir, "state", "plugins.db"))
	require.NoError(t, err)
	require.NoError(t, db.Set(t.Context(), "factory", "share/"+in.workspace+"/"+b.ID, []byte(`{"forgotten":true}`)))
	require.NoError(t, db.Close())
	in.cm("plugin", "restart", "factory")
	in.focusPlugin("factory", "factory.sidebar")
	in.eventually("Open a team link", func() bool { return in.snapshot().main().has("link#link") })
	in.pointer("click", "link#link")
	again := "link/again/" + b.ID
	in.eventually("the form and recovery row share the sheet", func() bool {
		w := in.snapshot().kind("sheet")
		return w.has("link/link") && w.has(again)
	})
	in.pointer("click", again)
	in.eventually("restored board", func() bool {
		s := in.snapshot()
		return !s.kind("sheet").has(again) && s.main().find(func(e element) bool {
			return e.Label == "Workshop" && strings.HasSuffix(e.ID, "#"+b.ID)
		}) != nil
	})
}
