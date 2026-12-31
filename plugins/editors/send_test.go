package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/reviews"
)

// Send in the panel of Neovim (gS) comes over the link of the editor: no person and no device are in it, and the sheet still opens in the app on this computer.
func TestSendInsideNeovimOpensTheSheet(t *testing.T) {
	top, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	tools, repo := filepath.Join(top, "tools"), filepath.Join(top, "repo")
	require.NoError(t, os.MkdirAll(tools, 0o700))
	require.NoError(t, exec.Command("git", "init", repo).Run())
	nrev := "#!/bin/sh\nif [ \"$1\" = list ]; then echo '[{\"id\":1,\"file\":\"a.go\",\"line_start\":1,\"line_end\":1,\"type\":\"warning\",\"text\":\"why\",\"status\":\"open\",\"updated_at\":\"t1\"}]'; else echo '{\"schema\":1,\"files\":[]}'; fi\n"
	require.NoError(t, os.WriteFile(filepath.Join(tools, "nrev"), []byte(nrev), 0o700))
	t.Setenv("CLUBMATE_RESOURCES", top)
	h := testutil.NewHarness(t)
	h.IsApp = func(pid int) bool { return pid == os.Getpid() }
	h.Start(t, testutil.BuildPluginDir(t, "clubmate/plugins/editors", "plugins/editors/plugin.json"))
	ws, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{repo})
	require.NoError(t, err)
	h.Client(t)
	app, err := rpc.Dial(t.Context(), h.Dirs.CoreSocket())
	require.NoError(t, err)
	defer app.Close()
	require.NoError(t, app.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Build: "test", Protocol: contract.ClientProtocol, Caps: []string{contract.CapNav}}}, nil))
	run := func(id string, args, out any) {
		t.Helper()
		require.NoError(t, app.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": ws.ID, "args": args}, out))
	}

	id := fmt.Sprintf("rv_%x", sha256.Sum256([]byte(repo+"\x00main\x00")))[:len("rv_")+8]
	var link contract.EditorLinkOpened
	run(cmdid.EditorsLinkOpen, contract.EditorLinkOpen{
		Instance: "one", Protocol: contract.EditorProtocol, Editor: contract.EditorInfo{Name: "Neovim"}, Roots: []string{repo}, Capabilities: []string{contract.EditorCanReview},
		Reviews: []contract.EditorReview{{ID: id, State: contract.EditorReviewOpen, Worktree: repo, BaseName: "main", Base: "HEAD"}},
	}, &link)
	press, err := json.Marshal(map[string]string{"id": id})
	require.NoError(t, err)
	run(cmdid.EditorsLinkNotify, contract.EditorLinkNotify{Link: link.Link, Method: contract.EditorReviewSend, Params: press}, nil)

	late := time.After(testutil.Timeout(10 * time.Second))
	for {
		select {
		case <-late:
			t.Fatal("no sheet was opened")
		case n := <-app.Notifications():
			if n.Method != contract.NotifyNav {
				continue
			}
			var at contract.Place
			require.NoError(t, json.Unmarshal(n.Params, &at))
			assert.Equal(t, []string{reviews.RouteSheet, id}, []string{at.Route, at.Params["review"]})
			return
		}
	}
}
