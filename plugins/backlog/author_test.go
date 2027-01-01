package main_test

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func TestATaskAndAPageOfAGuestNameTheGuest(t *testing.T) {
	t.Setenv("CLUBMATE_WIKI_DIR", t.TempDir())
	e := newEnv(t, testutil.BuildPluginDir(t, "clubmate/plugins/wiki", "plugins/wiki/plugin.json"), testutil.EchoPluginDirAs(t, agentsManifest))
	raw, err := json.Marshal(contract.Person{ID: "prs_v", Name: "Vasya", Handle: "vasya", State: contract.PersonActive})
	require.NoError(t, err)
	repo := filepath.Join(t.TempDir(), "demo")
	require.NoError(t, exec.Command("git", "init", "-q", repo).Run())
	ws, err := e.h.Svc.CreateWorkspace(t.Context(), "team", []string{repo})
	require.NoError(t, err)
	e.p = ws.ID
	require.NoError(t, e.h.KV.Set(t.Context(), "@people", "person.prs_v", raw))
	host := testutil.AdmitHost(t, e.h)
	preset := contract.Presets()[2]
	owner := contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Local: true}
	require.NoError(t, host.Pipe.Call(t.Context(), contract.MethodPeopleGrant, contract.GrantSet{PeopleAct: contract.PeopleAct{By: &owner, Operation: "operation-1"}, Grant: contract.Grant{Person: "prs_v", Workspace: e.p, Preset: preset.Name, Rights: preset.Rights}}, nil))
	guest := contract.Subject{Person: "prs_v", Kind: contract.KindApp, Rights: preset.Rights}

	conn, ok := e.h.Sup.Conn("backlog")
	require.True(t, ok)
	ask := func(by contract.Subject, id string, args map[string]any) (out task) {
		require.NoError(t, conn.Call(t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.p, "args": args, "by": by}, &out))
		return out
	}
	id := ask(guest, "backlog.add", map[string]any{"title": "By the guest"}).ID
	require.Equal(t, "person:prs_v", ask(owner, "backlog.get", map[string]any{"id": id}).Owners[0].Owner)
	who := func(by contract.Subject) string {
		return ask(by, "backlog.get", map[string]any{"id": id}).History[0].Who
	}
	testutil.Eventually(t, func() bool { return who(owner) == "Vasya" }, 10*time.Second)
	require.Equal(t, "you", who(guest))

	testutil.Eventually(t, func() bool { _, ok := e.h.Sup.Conn("wiki"); return ok }, 10*time.Second)
	wiki, _ := e.h.Sup.Conn("wiki")
	write := map[string]any{"id": "wiki.write", "workspaceId": e.p, "args": map[string]any{"page": "a.md", "content": "# A page\n", "summary": "made"}, "by": guest}
	require.NoError(t, wiki.Call(t.Context(), "command.run", write, nil))
	draw := func(by contract.Subject, route string, params sdui.Params) string {
		var out json.RawMessage
		open := struct {
			sdui.ViewOpen
			By contract.Subject `json:"by"`
		}{sdui.ViewOpen{ScreenAt: sdui.ScreenAt{Workspace: e.p, Route: route, Params: params, Person: by.Person}, View: by.Person + route, For: sdui.View{Env: testutil.PhoneEnv, Rights: by.Rights}}, by}
		require.NoError(t, wiki.Call(t.Context(), sdui.MethodViewOpen, open, &out))
		return string(out)
	}
	page := sdui.Params{"page": "demo/a.md"}
	testutil.Eventually(t, func() bool { return strings.Contains(draw(owner, "wiki.page", page), "by Vasya") }, 10*time.Second)
	require.Contains(t, draw(guest, "wiki.page", page), "by you")
	require.Contains(t, draw(owner, "wiki.history", page), "Vasya · ")
	require.Contains(t, draw(guest, "wiki.history", page), "you · ")
	draw(owner, "wiki.list", nil)
	require.NoError(t, wiki.Call(t.Context(), "command.run", write, nil))
	require.Contains(t, draw(owner, "wiki.list", nil), "Vasya · ", "the page is new to the owner")
	require.NotContains(t, draw(guest, "wiki.list", nil), "New to you")
}
