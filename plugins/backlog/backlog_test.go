package main_test

import (
	"encoding/json"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

type task struct {
	ID          int      `json:"id"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Status      string   `json:"status"`
	Priority    string   `json:"priority"`
	Tags        []string `json:"tags"`
	Links       []struct {
		Kind   string `json:"kind"`
		Task   int    `json:"task"`
		Title  string `json:"title"`
		Status string `json:"status"`
	} `json:"links"`
	Attachments []map[string]string `json:"attachments"`
	Owners      []struct {
		Owner   string `json:"owner"`
		Why     string `json:"why"`
		Failure string `json:"failure"`
	} `json:"owners"`
	ClaimedBy     string `json:"claimedBy"`
	ClaimedFrom   string `json:"claimedFrom"`
	LastClaimedBy string `json:"lastClaimedBy"`
	Note          string `json:"note"`
	Card          string `json:"card"`
	Board         *struct {
		Card  string `json:"card"`
		State string `json:"state"`
	} `json:"board"`
	Session    string `json:"session"`
	Next       string `json:"next"`
	Discussion *struct {
		Session  string    `json:"session"`
		Agent    string    `json:"agent"`
		Updated  time.Time `json:"updated"`
		NeedsYou bool      `json:"needsYou"`
	} `json:"discussion"`
	DescriptionHTML string `json:"descriptionHtml"`
	Primary         *struct {
		Action  string `json:"action"`
		Label   string `json:"label"`
		Summary string `json:"summary"`
		Session string `json:"session"`
		Start   *struct {
			Modes  []sdui.Option `json:"modes"`
			Where  []sdui.Option `json:"where"`
			Prompt string        `json:"prompt"`
			Owns   string        `json:"owns"`
		} `json:"start"`
	} `json:"primary"`
	OwnerState string      `json:"ownerState"`
	LastOwner  ownerLine   `json:"lastOwner"`
	History    []ownerLine `json:"history"`
}

type ownerLine struct {
	Who     string `json:"who"`
	What    string `json:"what"`
	Tone    string `json:"tone"`
	Session string `json:"session"`
}

type env struct {
	h *testutil.PluginHarness
	p string
	t *testing.T
}

const agentsManifest = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true},{"id":"agents.reveal","title":"Reveal","hidden":true},{"id":"agents.new","title":"New","hidden":true},{"id":"agents.models","title":"Models","hidden":true}]},"echoResults":{"agents.models":{"agents":[{"agent":"claude","label":"Claude","state":"ready","isDefault":true,"models":[],"efforts":[],"modes":[]},{"agent":"codex","label":"Codex","state":"ready","models":[{"value":"gpt-a","label":"6 Astra"}],"efforts":[{"value":"high","label":"High"}],"modes":[{"value":"auto","label":"Auto review"}]}]},"agents.reveal":null,"agents.new":{"session":"agt_new"},"agents.sessions":[{"id":"agt_dead","status":"closed"},{"id":"agt_live","status":"running","turns":3},{"id":"agt_failed","status":"error","failure":{"word":"exit 1","badge":"Stopped · exit 1","line":"Claude exited with status 1."}},{"id":"agt_parent","status":"running"},{"id":"agt_child","status":"running","parentSession":"agt_parent"}]}}`

func newEnv(t *testing.T, extra ...string) env {
	dirs := append([]string{testutil.BuildPluginDir(t, "clubmate/plugins/backlog", "plugins/backlog/plugin.json")}, extra...)
	h := testutil.NewPluginHarness(t, dirs...)
	testutil.WaitEvents(t, h.Bus, "backlog.ready", func(events []bus.Event) bool { return len(events) > 0 })
	e := env{h: h, p: h.CreateWorkspace(t, "demo").ID, t: t}
	if len(extra) > 0 {
		testutil.Eventually(t, func() bool {
			return h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "agents.sessions", "workspaceId": e.p, "args": map[string]any{}}, nil) == nil
		}, 10*time.Second)
	}
	return e
}

func (e env) run(id, caller string, agent bool, args map[string]any) (task, error) {
	var out task
	err := e.h.Client(e.t).Call(e.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": e.p, "args": args, "agent": agent, "caller": caller}, &out)
	return out, err
}

func (e env) user(id string, args map[string]any) (task, error) {
	return e.run(id, "", false, args)
}

func (e env) agent(caller, id string, args map[string]any) (task, error) {
	return e.run(id, caller, true, args)
}

func (e env) must(tk task, err error) task {
	require.NoError(e.t, err)
	return tk
}

func (e env) add(title string, extra map[string]any) task {
	args := map[string]any{"title": title}
	for k, v := range extra {
		args[k] = v
	}
	return e.must(e.user("backlog.add", args))
}

func TestTasksAndClaimsSurviveAPluginRestart(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	claimed := e.add("claimed", map[string]any{"tags": []string{"voice"}})
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": claimed.ID}))
	done := e.add("done", map[string]any{"links": []map[string]any{{"kind": "blocked_by", "task": claimed.ID}}})
	e.must(e.user("backlog.done", map[string]any{"id": done.ID, "note": "merged in abc123"}))
	kept := func(tk task) []any {
		return []any{tk.Title, tk.Status, tk.Tags, tk.Links, tk.ClaimedBy, tk.ClaimedFrom, tk.Note}
	}
	before := map[int][]any{}
	for _, id := range []int{claimed.ID, done.ID} {
		before[id] = kept(e.must(e.user("backlog.get", map[string]any{"id": id})))
	}
	restartBacklog(t, e, claimed.ID)
	for id, want := range before {
		assert.Equal(t, want, kept(e.must(e.user("backlog.get", map[string]any{"id": id}))))
	}
	_, err := e.agent("agt_parent", "backlog.claim", map[string]any{"id": claimed.ID})
	assert.ErrorContains(t, err, "in progress by agt_live")
}

func backlogPID(e env) int {
	for _, st := range e.h.Sup.Statuses() {
		if st.ID == "backlog" {
			return st.PID
		}
	}
	return 0
}

func TestUserActionsRefuseASessionOfThisCore(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	_, err := e.h.ScreenClient(t).Open(t.Context(), e.p, "backlog.new", nil)
	require.NoError(t, err)
	press := func(caller string) contract.ScreenActed {
		var got contract.ScreenActed
		require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.act", map[string]any{"workspace": e.p, "route": "backlog.new", "node": "new", "action": "add", "value": map[string]any{"title": "From " + caller}, "caller": caller}, &got))
		return got
	}

	assert.Contains(t, press("agt_live").Message, `"add" is the user's`)

	assert.True(t, press("agt_of_another_core").OK)
}

func TestTouchTaskNoteReplay(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("Offline note", nil)
	params := sdui.Params{"id": strconv.Itoa(tk.ID)}
	client := e.h.ScreenClient(t)
	client.Env = sdui.Env{Idiom: "phone", Width: "compact", Input: "touch"}
	sc, err := client.Open(t.Context(), e.p, "backlog.task", params)
	require.NoError(t, err)
	var submit sdui.Action
	sc.Look(func(w *testutil.ScreenWindow) {
		form, _ := w.Node("noting")
		submit = form.On[sdui.OnSubmit]
	})
	require.Equal(t, sdui.OfflineQueue, submit.Offline)
	args := submit.Value.(map[string]any)
	args["note"] = "offline"
	raw, err := json.Marshal(args)
	require.NoError(t, err)
	act := contract.ScreenAct{Workspace: e.p, Route: "backlog.task", Params: params, Node: "noting", Action: "note", Seen: args["seen"].(string), Value: raw, RequestID: "rq_0000000000000065"}
	send := func(want string) {
		t.Helper()
		var reply contract.ScreenActed
		require.NoError(t, client.Call(t.Context(), "ui.act", act, &reply))
		require.True(t, reply.OK, reply.Message)
		require.Equal(t, want, e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Note)
	}
	send("offline")
	e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "note": "newer"}))
	restartBacklog(t, e, tk.ID)
	send("newer")
}

func restartBacklog(t *testing.T, e env, id int) {
	t.Helper()
	pid := backlogPID(e)
	require.NotZero(t, pid)

	require.NoError(t, e.h.Sup.Restart("backlog"))

	testutil.Eventually(t, func() bool {
		now := backlogPID(e)
		if now == 0 || now == pid {
			return false
		}
		_, err := e.user("backlog.get", map[string]any{"id": id})
		return err == nil
	}, 15*time.Second)
}
