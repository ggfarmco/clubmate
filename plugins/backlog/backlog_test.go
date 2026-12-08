package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/rpc"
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
	ClaimedBy       string `json:"claimedBy"`
	ClaimedFrom     string `json:"claimedFrom"`
	LastClaimedBy   string `json:"lastClaimedBy"`
	Note            string `json:"note"`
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

func TestAddAndListOrder(t *testing.T) {
	e := newEnv(t)
	low := e.add("low one", map[string]any{"priority": "low"})
	high := e.add("high one", map[string]any{"priority": "high"})
	normal := e.add("normal", nil)
	assert.Equal(t, "todo", normal.Status)
	var list struct {
		Tasks []task `json:"tasks"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"status": "open"}}, &list))
	var ids []int
	for _, tk := range list.Tasks {
		ids = append(ids, tk.ID)
	}
	assert.Equal(t, []int{high.ID, normal.ID, low.ID}, ids)

	assert.Equal(t, "idea", e.must(e.agent("agt_a", "backlog.add", map[string]any{"title": "agent task"})).Status)
	assert.Equal(t, "todo", e.must(e.agent("agt_a", "backlog.add", map[string]any{"title": "x", "status": "todo"})).Status)
	_, err := e.user("backlog.add", map[string]any{"title": "a\nb"})
	assert.Error(t, err)
	_, err = e.user("backlog.add", map[string]any{"title": "  "})
	assert.Error(t, err)
}

func TestClaimIsExclusive(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	claimed := e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	assert.Equal(t, "in_progress", claimed.Status)
	assert.Equal(t, "agt_a", claimed.ClaimedBy)
	assert.Equal(t, "todo", e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).ClaimedFrom)
	_, err := e.agent("agt_b", "backlog.claim", map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, "in progress by agt_a")
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))

	fresh := e.add("race", nil)
	var wins atomic.Int32
	var wg sync.WaitGroup
	for i := 1; i <= 8; i++ {
		wg.Go(func() {
			if _, err := e.agent(fmt.Sprintf("agt_%d", i), "backlog.claim", map[string]any{"id": fresh.ID}); err == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	assert.EqualValues(t, 1, wins.Load())
}

func TestAgentGetsShortWriteReply(t *testing.T) {
	e := newEnv(t)
	mic := e.add("Mic", map[string]any{"description": "body"})
	var short map[string]any
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.update", "workspaceId": e.p, "args": map[string]any{"id": mic.ID, "note": "n"}, "agent": true, "caller": "agt_x"}, &short))
	assert.ElementsMatch(t, []string{"id", "title", "status", "priority", "cursor"}, slices.Collect(maps.Keys(short)))
	full := e.must(e.user("backlog.update", map[string]any{"id": mic.ID, "note": "m"}))
	assert.Equal(t, "body", full.Description)
	got := e.must(e.agent("agt_x", "backlog.get", map[string]any{"id": mic.ID}))
	assert.Equal(t, "body", got.Description)
}

func TestAgentListGetsRowsUnlessFull(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	e.add("Mic", map[string]any{"description": "body"})
	list := func(agent bool, caller string, args map[string]any) map[string]any {
		var res struct {
			Tasks []map[string]any `json:"tasks"`
		}
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": args, "agent": agent, "caller": caller}, &res))
		require.Len(t, res.Tasks, 1)
		return res.Tasks[0]
	}
	rowKeys := []string{"id", "title", "status", "priority", "updatedAt"}
	assert.ElementsMatch(t, rowKeys, slices.Collect(maps.Keys(list(true, "agt_live", map[string]any{}))))
	assert.ElementsMatch(t, rowKeys, slices.Collect(maps.Keys(list(false, "agt_live", map[string]any{}))))
	assert.Equal(t, "body", list(true, "agt_live", map[string]any{"full": true})["description"])
	assert.Equal(t, "body", list(false, "", map[string]any{})["description"])
}

func TestOwnerRequiredWithoutCaller(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	_, err := e.run("backlog.claim", "", true, map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, "pass owner")
	got := e.must(e.run("backlog.claim", "", true, map[string]any{"id": tk.ID, "owner": "term-1"}))
	assert.Equal(t, "term-1", got.ClaimedBy)
}

func TestReservedOwnerWithoutCaller(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	for _, owner := range []string{"user", "agent", "agt_x"} {
		_, err := e.run("backlog.claim", "", true, map[string]any{"id": tk.ID, "owner": owner})
		assert.ErrorContains(t, err, "reserved", owner)
	}
}

func TestReleaseAndDonePermissions(t *testing.T) {
	e := newEnv(t)
	tk := e.must(e.agent("agt_a", "backlog.add", map[string]any{"title": "idea"}))
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	_, err := e.agent("agt_b", "backlog.release", map[string]any{"id": tk.ID})
	assert.Error(t, err)
	released := e.must(e.user("backlog.release", map[string]any{"id": tk.ID}))
	assert.Equal(t, "idea", released.Status)
	assert.Equal(t, "agt_a", released.LastClaimedBy)
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	e.must(e.agent("agt_a", "backlog.done", map[string]any{"id": tk.ID, "note": "merged abc"}))
	done := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "done", done.Status)
	assert.Equal(t, "merged abc", done.Note)
	assert.Empty(t, done.ClaimedBy)
}

func TestUpdateCannotStartWork(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	_, err := e.user("backlog.update", map[string]any{"id": tk.ID, "status": "in_progress"})
	assert.Error(t, err)

	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	renamed := e.must(e.agent("agt_b", "backlog.update", map[string]any{"id": tk.ID, "title": "renamed"}))
	assert.Equal(t, "renamed", renamed.Title)
	_, err = e.agent("agt_b", "backlog.update", map[string]any{"id": tk.ID, "status": "not_now"})
	assert.Error(t, err)

	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": tk.ID, "status": "todo"}))
	moved := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "todo", moved.Status)
	assert.Empty(t, moved.ClaimedBy)
	assert.Equal(t, "agt_a", moved.LastClaimedBy)
}

func TestCloseAsWontDo(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "note": "half done"}))
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	_, err := e.agent("agt_b", "backlog.close", map[string]any{"id": tk.ID, "reason": "obsolete"})
	assert.Error(t, err, "someone else's claim")
	_, err = e.agent("agt_a", "backlog.close", map[string]any{"id": tk.ID, "reason": " "})
	assert.ErrorContains(t, err, "reason must not be empty")
	_, err = e.agent("agt_a", "backlog.update", map[string]any{"id": tk.ID, "status": "wont_do"})
	assert.Error(t, err)

	e.must(e.agent("agt_a", "backlog.close", map[string]any{"id": tk.ID, "reason": "superseded by #2"}))
	closed := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "wont_do", closed.Status)
	assert.Equal(t, "half done\n\nWon't do: superseded by #2", closed.Note)
	assert.Empty(t, closed.ClaimedBy)
	assert.Equal(t, []string{"user created", "agt_a claimed", "user won't do"}, e.owners(tk.ID))
	assert.Empty(t, e.listIDs(map[string]any{}))
	assert.Equal(t, []int{tk.ID}, e.listIDs(map[string]any{"status": "wont_do"}))
	_, err = e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID})
	assert.Error(t, err)

	reopened := e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "status": "todo"}))
	assert.Equal(t, "todo", reopened.Status)
}

func TestWontDoFromTheTaskPane(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("Old idea", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "closeOpen", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `"id":"reasonText"`)

	e.h.Event(t, e.p, "backlog.main", "reasonText", "close", "")
	e.slotHas("backlog.main", `"error":"Reason must not be empty"`)
	e.h.Event(t, e.p, "backlog.main", "reasonText", "close", "covered by #9")
	e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		_, open := nodeByID(n, "reasonText")
		_, button := nodeByID(n, "closeOpen")
		return !open && !button
	})
	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "wont_do", got.Status)
	assert.Equal(t, "Won't do: covered by #9", got.Note)
}

func TestReasonClosesOnlyTheTaskItsFormIsDrawnFor(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	s, x := e.add("S", nil), e.add("X", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "closeOpen", strconv.Itoa(s.ID))
	e.h.Event(t, e.p, "backlog.main", "reasonText", "close", "")
	e.slotHas("backlog.main", `"error":"Reason must not be empty"`)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "closeOpen", strconv.Itoa(x.ID))
	e.must(e.user("backlog.reveal", map[string]any{"id": s.ID}))
	e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		_, shown := nodeByID(n, "task-"+strconv.Itoa(s.ID))
		_, form := nodeByID(n, "reasonText")
		return shown && !form
	})

	e.h.Event(t, e.p, "backlog.main", "reasonText", "close", "dup")

	testutil.Never(t, func() bool { return len(e.listIDs(map[string]any{"status": "wont_do"})) > 0 }, 300*time.Millisecond)
}

func TestClosingAClosedTaskChangesNothing(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	e.must(e.user("backlog.close", map[string]any{"id": tk.ID, "reason": "first"}))

	again := e.must(e.user("backlog.close", map[string]any{"id": tk.ID, "reason": "second"}))

	assert.Equal(t, "Won't do: first", again.Note)
	closedEvents := func(events []bus.Event) int {
		n := 0
		for _, ev := range events {
			if strings.Contains(string(ev.Payload), `"kind":"closed"`) {
				n++
			}
		}
		return n
	}
	testutil.WaitEvents(t, e.h.Bus, "backlog.changed", func(events []bus.Event) bool { return closedEvents(events) >= 1 })
	testutil.Never(t, func() bool {
		events, err := e.h.Bus.Read(t.Context(), "backlog.changed", 0, 1000)
		require.NoError(t, err)
		return closedEvents(events) != 1
	}, 300*time.Millisecond)
}

func TestWorkspaceDeletedDropsTasks(t *testing.T) {
	e := newEnv(t)
	e.add("one", nil)
	e.add("two", nil)
	keys, err := e.h.KV.List(t.Context(), "backlog", "")
	require.NoError(t, err)
	require.NotEmpty(t, keys)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "workspace.delete", map[string]string{"id": e.p}, nil))
	testutil.Eventually(t, func() bool {
		keys, err := e.h.KV.List(t.Context(), "backlog", "")
		if err != nil {
			return false
		}
		for _, k := range keys {
			if strings.Contains(k, e.p) {
				return false
			}
		}
		return true
	}, 5*time.Second)
}

func TestStaleClaimIsTakenOver(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	stale := e.add("stale", nil)
	e.must(e.agent("agt_dead", "backlog.claim", map[string]any{"id": stale.ID}))
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": stale.ID}))
	taken := e.must(e.user("backlog.get", map[string]any{"id": stale.ID}))
	assert.Equal(t, "agt_live", taken.ClaimedBy)
	assert.Equal(t, "agt_dead", taken.LastClaimedBy)

	held := e.add("held", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": held.ID}))
	_, err := e.agent("agt_dead", "backlog.claim", map[string]any{"id": held.ID})
	assert.ErrorContains(t, err, "in progress by agt_live")
}

func TestAncestorReleasesChildClaim(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("child work", nil)
	e.must(e.agent("agt_child", "backlog.claim", map[string]any{"id": tk.ID}))
	_, err := e.agent("agt_live", "backlog.release", map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, "ancestor")
	assert.Equal(t, "todo", e.must(e.agent("agt_parent", "backlog.release", map[string]any{"id": tk.ID})).Status)
}

func TestClaimsLiveWithoutAgentsPlugin(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	_, err := e.agent("agt_b", "backlog.claim", map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, "in progress by agt_a")
}

func TestAddFromSidebar(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "new", "add", map[string]any{"title": "From UI"})
	e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"label":"From UI"`)
	})
	e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"id":"edit"`)
	})

	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": 1}))
	e.h.Event(t, e.p, "backlog.sidebar", "new", "add", map[string]any{"title": "Second"})
	e.h.Event(t, e.p, "backlog.main", "edit", "save.1", map[string]any{"title": "Renamed", "description": "more", "status": "todo", "priority": "high"})
	got := e.must(e.user("backlog.get", map[string]any{"id": 1}))
	assert.Equal(t, "Renamed", got.Title)
	assert.Equal(t, "high", got.Priority)
	assert.Equal(t, "agt_a", got.ClaimedBy)
}

func TestListQuery(t *testing.T) {
	e := newEnv(t)
	mic := e.add("Mic", nil)
	e.add("Other", nil)
	e.must(e.user("backlog.done", map[string]any{"id": mic.ID}))
	list := func(args map[string]any) []task {
		var res struct {
			Tasks []task `json:"tasks"`
		}
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": args}, &res))
		return res.Tasks
	}
	got := list(map[string]any{"query": "MIC"})
	require.Len(t, got, 1)
	assert.Equal(t, mic.ID, got[0].ID)
	assert.Empty(t, list(map[string]any{"query": "mic", "status": "open"}))
}

func TestListSlimDropsDescription(t *testing.T) {
	e := newEnv(t)
	mic := e.add("Mic", map[string]any{"description": "body"})
	e.must(e.user("backlog.update", map[string]any{"id": mic.ID, "note": "n"}))
	list := func(args map[string]any) map[string]any {
		var res struct {
			Tasks []map[string]any `json:"tasks"`
		}
		require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": args}, &res))
		require.Len(t, res.Tasks, 1)
		return res.Tasks[0]
	}
	slim := list(map[string]any{"slim": true})
	assert.Equal(t, "Mic", slim["title"])
	assert.NotContains(t, slim, "description")
	assert.Equal(t, "n", slim["note"])
	assert.Equal(t, "body", list(map[string]any{})["description"])
}

func TestTags(t *testing.T) {
	e := newEnv(t)
	voice := e.add("Mic", map[string]any{"tags": []string{" Voice ", "#phone", "voice"}})
	assert.Equal(t, []string{"voice", "phone"}, voice.Tags)
	e.add("Other", nil)
	var list struct {
		Tasks []task `json:"tasks"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"tag": "voice"}}, &list))
	require.Len(t, list.Tasks, 1)
	assert.Equal(t, voice.ID, list.Tasks[0].ID)

	assert.Equal(t, []string{"voice", "phone"}, e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": voice.ID, "note": "x"})).Tags)
	_, err := e.agent("agt_a", "backlog.update", map[string]any{"id": voice.ID, "tags": []string{"two words"}})
	assert.ErrorContains(t, err, "one word")
	assert.Empty(t, e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": voice.ID, "tags": []string{}})).Tags)

	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")
	e.h.Event(t, e.p, "backlog.main", "edit", "save.1", map[string]any{"title": "Mic", "tagsText": "ui, Mac  ui"})
	e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"id":"tag:mac"`)
	})
	assert.Equal(t, []string{"ui", "mac"}, e.must(e.user("backlog.get", map[string]any{"id": 1})).Tags)
}

func TestTagMenuPicksATag(t *testing.T) {
	e := newEnv(t)
	e.add("Many", map[string]any{"tags": []string{"a", "b", "c", "d"}})
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "tagMenu", "filter", "c")
	e.slotHas("backlog.sidebar", `"selected":"tag:c"`)
	e.h.Event(t, e.p, "backlog.sidebar", "tagMenu", "filter", "")
	e.slotHas("backlog.sidebar", `"selected":"tag:c"`)
}

func nodeByID(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := nodeByID(c, id); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func (e env) saveAction(note string) string {
	e.t.Helper()
	var action string
	e.h.WaitSlot(e.t, e.p, "backlog.main", func(n sdui.Node) bool {
		form, ok := nodeByID(n, "edit")
		if !ok {
			return false
		}
		field, ok := nodeByID(form, "note")
		value, _ := field.Props["value"].(string)
		action, _ = form.Props["action"].(string)
		return ok && value == note
	})
	return action
}

func TestNoteFromTheForm(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.add("Task", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")
	before := e.saveAction("")
	note := func() string { return e.must(e.user("backlog.get", map[string]any{"id": 1})).Note }

	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": 1, "note": "from the agent"}))
	after := e.saveAction("from the agent")
	require.NotEqual(t, before, after, "a note changed elsewhere gets a new version")
	e.h.Event(t, e.p, "backlog.main", "edit", before, map[string]any{"title": "Task", "note": "", "priority": "high"})
	assert.Equal(t, "from the agent", note(), "a form still holding the note from before keeps the agent's")
	assert.Equal(t, "high", e.must(e.user("backlog.get", map[string]any{"id": 1})).Priority)

	for _, text := range []string{"", "a", "ab", "a", ""} {
		e.h.Event(t, e.p, "backlog.main", "edit", after, map[string]any{"title": "Task", "note": text})
		assert.Equal(t, text, note(), "the user's own edit is saved, clearing the agent's note too")
	}
	assert.Equal(t, after, e.saveAction(""), "the user's own saves keep the version")
}

func TestNewTaskFieldOpensAndCloses(t *testing.T) {
	e := newEnv(t)
	e.add("Task", nil)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "newTask", "newOpen", nil)
	e.slotHas("backlog.sidebar", `"id":"new"`)
	e.h.Event(t, e.p, "backlog.sidebar", "new", "add", map[string]any{"title": "Second"})
	e.slotHas("backlog.sidebar", `"label":"Second"`)
	e.slotHas("backlog.sidebar", `"id":"new"`)
	e.h.Event(t, e.p, "backlog.sidebar", "newClose", "newClose", nil)
	e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && !strings.Contains(string(raw), `"id":"new"`)
	})
}

func TestEmptyTitleIsAFieldError(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.add("Keep me", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")

	e.h.Event(t, e.p, "backlog.main", "edit", "save.1", map[string]any{"title": " ", "priority": "high"})

	e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"error":"Title must not be empty"`)
	})
	got := e.must(e.user("backlog.get", map[string]any{"id": 1}))
	assert.Equal(t, "Keep me", got.Title)
}

func TestShowSessionRevealsTheClaimer(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.add("Task", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": 1}))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")
	e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), `"label":"Open agt_live"`)
	})

	e.h.Event(t, e.p, "backlog.main", "open", "reveal", nil)

	e.waitEchoed("agents.reveal", `"session":"agt_live"`)
}

func TestMainRendersWhenTheSidebarPushFails(t *testing.T) {
	e := newEnv(t)
	t.Cleanup(e.h.Store.OnRender("backlog.sidebar", func() error { return errors.New("sidebar fault") }))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.add("First", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")
	e.slotHas("backlog.main", `"title":"First"`)
	testutil.Eventually(t, func() bool {
		data, err := os.ReadFile(e.h.Dirs.PluginLog("backlog"))
		return err == nil && strings.Contains(string(data), "sidebar fault")
	}, 10*time.Second)
}

func TestDescriptionRendersAsDocument(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.add("Table", map[string]any{"description": "| a | b |\n|---|---|\n| 1 | 2 |"})
	assert.Contains(t, e.must(e.user("backlog.get", map[string]any{"id": 1})).DescriptionHTML, "<table>")
	assert.Empty(t, e.must(e.agent("agt_a", "backlog.get", map[string]any{"id": 1})).DescriptionHTML)

	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", "1")
	slotHas := func(text string) {
		e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
			raw, err := json.Marshal(n)
			return err == nil && strings.Contains(string(raw), text)
		})
	}
	slotHas(`\u003ctable\u003e`)
	e.must(e.user("backlog.update", map[string]any{"id": 1, "description": "**bold**"}))
	slotHas(`\u003cstrong\u003ebold`)
	e.h.Event(t, e.p, "backlog.main", "describe", "describe", nil)
	slotHas(`"label":"Done editing"`)
}

func (e env) slotHas(slot, text string) {
	e.h.WaitSlot(e.t, e.p, slot, func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), text)
	})
}

func echoedIn(events []bus.Event, id, text string) bool {
	return slices.ContainsFunc(events, func(ev bus.Event) bool {
		return strings.Contains(string(ev.Payload), `"id":"`+id+`"`) && strings.Contains(string(ev.Payload), text)
	})
}

func countIn(events []bus.Event, id string) int {
	n := 0
	for _, ev := range events {
		if strings.Contains(string(ev.Payload), `"id":"`+id+`"`) {
			n++
		}
	}
	return n
}

func (e env) waitEchoed(id string, texts ...string) {
	e.t.Helper()
	testutil.WaitEvents(e.t, e.h.Bus, "echo.command", func(events []bus.Event) bool {
		return !slices.ContainsFunc(texts, func(text string) bool { return !echoedIn(events, id, text) })
	})
}

func (e env) neverEcho(cond func([]bus.Event) bool) {
	e.t.Helper()
	testutil.Never(e.t, func() bool {
		events, err := e.h.Bus.Read(e.t.Context(), "echo.command", 0, 1000)
		require.NoError(e.t, err)
		return cond(events)
	}, 300*time.Millisecond)
}

func (e env) neverEchoed(id, text string) {
	e.t.Helper()
	e.neverEcho(func(events []bus.Event) bool { return echoedIn(events, id, text) })
}

func (e env) echoedTimes(id string, n int) {
	e.t.Helper()
	testutil.WaitEvents(e.t, e.h.Bus, "echo.command", func(events []bus.Event) bool { return countIn(events, id) >= n })
	e.neverEcho(func(events []bus.Event) bool { return countIn(events, id) != n })
}

func (e env) owners(id int) []string {
	var out []string
	for _, m := range e.must(e.user("backlog.get", map[string]any{"id": id})).Owners {
		out = append(out, m.Owner+" "+m.Why)
	}
	return out
}

func TestLinksStaySymmetric(t *testing.T) {
	e := newEnv(t)
	a, b, c := e.add("A", nil), e.add("B", nil), e.add("C", nil)
	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": a.ID, "links": []map[string]any{{"kind": "blocks", "task": b.ID}, {"kind": "relates", "task": c.ID}}}))
	got := e.must(e.user("backlog.get", map[string]any{"id": b.ID}))
	require.Len(t, got.Links, 1)
	assert.Equal(t, "blocked_by", got.Links[0].Kind)
	assert.Equal(t, "A", got.Links[0].Title)
	assert.Equal(t, "todo", got.Links[0].Status)
	assert.Equal(t, "relates", e.must(e.user("backlog.get", map[string]any{"id": c.ID})).Links[0].Kind)

	e.must(e.user("backlog.update", map[string]any{"id": b.ID, "links": []map[string]any{}}))
	assert.Len(t, e.must(e.user("backlog.get", map[string]any{"id": a.ID})).Links, 1)

	_, err := e.user("backlog.update", map[string]any{"id": a.ID, "links": []map[string]any{{"kind": "blocks", "task": 99}}})
	assert.ErrorContains(t, err, "#99")
	_, err = e.user("backlog.update", map[string]any{"id": a.ID, "links": []map[string]any{{"kind": "blocks", "task": a.ID}}})
	assert.ErrorContains(t, err, "itself")

	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "delete", strconv.Itoa(c.ID))
	testutil.Eventually(t, func() bool {
		return len(e.must(e.user("backlog.get", map[string]any{"id": a.ID})).Links) == 0
	}, 10*time.Second)
}

func TestAttachmentsValidated(t *testing.T) {
	e := newEnv(t)
	tk := e.add("Files", map[string]any{"attachments": []map[string]any{{"kind": "file", "ref": "design/system/check/fix-list.md"}, {"kind": "url", "ref": "https://example.com/a", "title": "Spec"}}})
	assert.Equal(t, []map[string]string{{"kind": "file", "ref": "design/system/check/fix-list.md"}, {"kind": "url", "ref": "https://example.com/a", "title": "Spec"}}, tk.Attachments)
	for _, bad := range []map[string]any{{"kind": "file", "ref": "/etc/passwd"}, {"kind": "file", "ref": "../x"}, {"kind": "url", "ref": "ftp://x"}} {
		_, err := e.user("backlog.update", map[string]any{"id": tk.ID, "attachments": []map[string]any{bad}})
		assert.Error(t, err, bad)
	}
}

func TestOwnerMovesAreRecorded(t *testing.T) {
	e := newEnv(t)
	tk := e.add("Work", nil)
	e.must(e.agent("agt_a", "backlog.claim", map[string]any{"id": tk.ID}))
	e.must(e.agent("agt_a", "backlog.release", map[string]any{"id": tk.ID}))
	e.must(e.user("backlog.claim", map[string]any{"id": tk.ID}))
	e.must(e.user("backlog.done", map[string]any{"id": tk.ID}))
	assert.Equal(t, []string{"user created", "agt_a claimed", "user released"}, e.owners(tk.ID))
}

func TestStartAgentHandsTheTaskToASession(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	dep := e.add("Record missed runs", nil)
	tk := e.add("Show missed runs", map[string]any{"description": "Builds on #1.", "links": []map[string]any{{"kind": "blocked_by", "task": dep.ID}}, "attachments": []map[string]any{{"kind": "file", "ref": "design/system/check/fix-list.md"}}})
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `"text":"description, 1 link, 1 file"`)

	e.h.Event(t, e.p, "backlog.main", "start", "start", nil)

	e.waitEchoed("agents.new", `Builds on #1.`, `blocked by #1 Record missed runs (todo)`, `file design/system/check/fix-list.md`)
	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "in_progress", got.Status)
	assert.Equal(t, "agt_new", got.ClaimedBy)
	assert.Equal(t, []string{"user created", "agt_new started"}, e.owners(tk.ID))
}

func TestDoubleStartAgentStartsOneSession(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, strings.Replace(agentsManifest, `"echoResults"`, `"echoDelays":{"agents.new":500},"echoResults"`, 1)))
	tk := e.add("Work", nil)
	errs := make([]error, 2)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() { _, errs[i] = e.user("backlog.start", map[string]any{"id": tk.ID}) })
	}
	wg.Wait()

	e.echoedTimes("agents.new", 1)
	failed := slices.IndexFunc(errs, func(err error) bool { return err != nil })
	require.GreaterOrEqual(t, failed, 0)
	assert.ErrorContains(t, errs[failed], "already getting an agent")
	e.must(e.user("backlog.start", map[string]any{"id": tk.ID}))
	e.echoedTimes("agents.new", 2)
}

func TestUserActionsRefuseASessionOfThisCore(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	press := func(caller string) error {
		return e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.p, "slot": "backlog.main", "nodeId": "new", "action": "add", "value": map[string]any{"title": "From " + caller}, "caller": caller}, nil)
	}

	assert.ErrorContains(t, press("agt_live"), `"add" is the user's`)

	assert.NoError(t, press("agt_of_another_core"))
}

func TestUserActionsRefuseACallerTheyCannotCheck(t *testing.T) {
	e := newEnv(t)

	err := e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.p, "slot": "backlog.main", "nodeId": "new", "action": "add", "value": map[string]any{"title": "Unchecked"}, "caller": "agt_live"}, nil)

	assert.ErrorContains(t, err, `"add" is the user's`)
}

func TestStartAgentOptions(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("Fix the flaky switcher test", map[string]any{"description": "Fails on CI."})
	_, err := e.user("backlog.start", map[string]any{"id": tk.ID, "mode": "yolo"})
	assert.ErrorContains(t, err, `unknown mode "yolo"`)
	err = e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.p, "slot": "backlog.main", "nodeId": "start-1", "action": "start", "value": map[string]any{"mode": "bypassPermissions"}, "agent": true}, nil)
	assert.ErrorContains(t, err, `"start" is the user's`)
	err = e.h.Client(t).Call(t.Context(), "ui.event", map[string]any{"workspaceId": e.p, "slot": "backlog.sidebar", "nodeId": "tasks", "action": "start.x", "value": "1", "agent": true}, nil)
	assert.ErrorContains(t, err, `"start.x" is the user's`)

	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.h.Event(t, e.p, "backlog.main", "start-edit", "editPrompt", nil)
	e.slotHas("backlog.main", `"id":"prompt"`)
	e.h.Event(t, e.p, "backlog.main", "start-1", "start", map[string]any{"agent": "claude", "mode": "plan", "where": "worktree", "prompt": "Only the CI part."})

	e.waitEchoed("agents.new", `"firstMode":"plan"`, `"branch":"backlog/1-fix-the-flaky-switcher-test"`, `Only the CI part.\n\nYou own backlog task #1.`)
	e.neverEchoed("agents.new", "Fails on CI.")
}

func TestBacklogStartAgentModel(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("Port the switcher", nil)

	_, err := e.user("backlog.start", map[string]any{"id": tk.ID, "agent": "codex", "mode": "plan"})
	assert.ErrorContains(t, err, `unknown mode "plan" for Codex`)
	_, err = e.user("backlog.start", map[string]any{"id": tk.ID, "agent": "codex", "model": "gpt-a", "effort": "high", "mode": "auto"})
	require.NoError(t, err)

	e.waitEchoed("agents.new", `"agent":"codex"`, `"model":"gpt-a"`, `"effort":"high"`, `"firstMode":"auto"`)
}

func TestBacklogStartPopoverPicksAgentModelAndEffort(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("Port the switcher", nil)
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `"label":"Claude · Default ⌄"`)

	e.h.Event(t, e.p, "backlog.main", "start-1/agent/e/1", "agentDraft", `{"agent":"codex","model":"gpt-a","effort":"high"}`)
	e.slotHas("backlog.main", `"label":"Codex · 6 Astra · High ⌄"`)
	e.slotHas("backlog.main", `{"label":"Auto review","value":"auto"}`)
	e.h.Event(t, e.p, "backlog.main", "start-1", "start", map[string]any{"mode": "auto", "where": ""})

	e.waitEchoed("agents.new", `"agent":"codex"`, `"model":"gpt-a"`, `"effort":"high"`, `"firstMode":"auto"`)
}

func TestStartFromThePhoneStartsInTheBackground(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("Fix the flaky switcher test", nil)

	_ = e.h.PluginCall(t, "remote", "command.run", map[string]any{"id": "backlog.start", "workspaceId": e.p, "args": map[string]any{"id": tk.ID}})

	e.waitEchoed("agents.new", `"background":true`)
}

func TestPlainCmFromASessionCannotStartOrTakeBack(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	todo := e.add("Todo", nil)
	claimed := e.add("Claimed", nil)
	e.must(e.agent("agt_child", "backlog.claim", map[string]any{"id": claimed.ID}))

	_, err := e.run("backlog.start", "agt_live", false, map[string]any{"id": todo.ID, "mode": "bypassPermissions"})
	assert.ErrorContains(t, err, "unknown command")
	_, err = e.run("backlog.takeback", "agt_live", false, map[string]any{"id": claimed.ID})
	assert.ErrorContains(t, err, "unknown command")

	assert.Equal(t, "agt_child", e.must(e.user("backlog.get", map[string]any{"id": claimed.ID})).ClaimedBy)
	e.neverEchoed("agents.new", "Todo")

	e.must(e.run("backlog.start", "agt_of_another_workspace", false, map[string]any{"id": todo.ID}))
	e.waitEchoed("agents.new", `"caller":"agt_of_another_workspace"`)
}

func TestTakeBack(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("Work", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": tk.ID}))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))

	e.h.Event(t, e.p, "backlog.main", "takeback", "takeback", nil)

	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "in_progress", got.Status)
	assert.Equal(t, "user", got.ClaimedBy)
	assert.Equal(t, "agt_live", got.LastClaimedBy)
	assert.Equal(t, []string{"user created", "agt_live claimed", "user taken back"}, e.owners(tk.ID))

	e.h.Event(t, e.p, "backlog.main", "owners", "openMove", "agt_live")
	e.waitEchoed("agents.reveal", `"session":"agt_live"`)
}

func TestAgentUIEventsDontChangeTasks(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	other := e.add("Other", nil)
	tk := e.add("Work", map[string]any{"links": []map[string]any{{"kind": "relates", "task": other.ID}}, "attachments": []map[string]string{{"kind": "url", "ref": "https://example.com"}}})
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": tk.ID}))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `"id":"takeback"`)

	for _, ev := range []struct {
		slot, node, action string
		value              any
	}{
		{"backlog.main", "start", "start", nil},
		{"backlog.main", "takeback", "takeback", nil},
		{"backlog.main", "release", "release", nil},
		{"backlog.main", "done", "done", nil},
		{"backlog.sidebar", "tasks", "status.not-now", strconv.Itoa(tk.ID)},
		{"backlog.sidebar", "tasks", "priority.high", strconv.Itoa(tk.ID)},
		{"backlog.main", "edit", "save." + strconv.Itoa(tk.ID), map[string]string{"title": "Changed"}},
		{"backlog.sidebar", "new", "add", map[string]string{"title": "Agent task"}},
		{"backlog.main", "linkText", "link", "relates #" + strconv.Itoa(other.ID)},
		{"backlog.main", "attachText", "attach", "https://example.org"},
		{"backlog.main", "links", "unlink", strconv.Itoa(other.ID)},
		{"backlog.main", "attachments", "detach", "0"},
		{"backlog.main", "attachments", "select", "0"},
		{"backlog.main", "reasonText", "close", "obsolete"},
	} {
		params := map[string]any{"workspaceId": e.p, "slot": ev.slot, "nodeId": ev.node, "action": ev.action, "value": ev.value, "agent": true}
		assert.Error(t, e.h.Client(t).Call(t.Context(), "ui.event", params, nil), ev.action)
	}

	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	assert.Equal(t, "Work", got.Title)
	assert.Equal(t, "in_progress", got.Status)
	assert.Equal(t, "agt_live", got.ClaimedBy)
	assert.Equal(t, "normal", got.Priority)
	assert.Len(t, got.Links, 1)
	assert.Len(t, got.Attachments, 1)
	e.neverEchoed("agents.new", "Work")
	var list struct {
		Tasks []task `json:"tasks"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{}}, &list))
	assert.Len(t, list.Tasks, 2)
}

func TestPhoneStartsAndTakesBack(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("Work", map[string]any{"description": "Builds on #1."})
	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	require.NotNil(t, got.Primary)
	assert.Equal(t, "start", got.Primary.Action)
	assert.Equal(t, "description", got.Primary.Summary)
	require.NotNil(t, got.Primary.Start)
	assert.Equal(t, sdui.Option{Value: "", Label: "Last used"}, got.Primary.Start.Modes[0])
	assert.Equal(t, []sdui.Option{{Value: "", Label: "this worktree"}, {Value: "worktree", Label: "a new worktree · backlog/1-work"}}, got.Primary.Start.Where)
	assert.Contains(t, got.Primary.Start.Prompt, "Builds on #1.")
	assert.Equal(t, "The session owns #1 until it ends or you take it back.", got.Primary.Start.Owns)
	assert.Contains(t, got.DescriptionHTML, `href="clubmate-doc:/task/1"`)
	assert.Nil(t, e.must(e.agent("agt_live", "backlog.get", map[string]any{"id": tk.ID})).Primary)

	_, err := e.agent("agt_live", "backlog.start", map[string]any{"id": tk.ID})
	assert.Error(t, err)
	var started struct {
		Session string `json:"session"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.start", "workspaceId": e.p, "args": map[string]any{"id": tk.ID}}, &started))
	assert.Equal(t, "agt_new", started.Session)
	assert.Equal(t, "agt_new", e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).ClaimedBy)

	other := e.add("Other", nil)
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": other.ID}))
	got = e.must(e.user("backlog.get", map[string]any{"id": other.ID}))
	require.NotNil(t, got.Primary)
	assert.Equal(t, "reveal", got.Primary.Action)
	assert.Equal(t, "agt_live", got.Primary.Session)
	assert.Equal(t, "running · turn 3", got.OwnerState)

	assert.Equal(t, "user", e.must(e.user("backlog.takeback", map[string]any{"id": other.ID})).ClaimedBy)
	assert.Equal(t, "start", e.must(e.user("backlog.get", map[string]any{"id": other.ID})).Primary.Action)
}

func TestClosedSessionHandsTheTaskBack(t *testing.T) {
	e := newEnv(t)
	tk := e.add("Work", nil)
	e.must(e.agent("agt_gone", "backlog.claim", map[string]any{"id": tk.ID}))

	_, err := e.h.Bus.Publish(t.Context(), "agents.changed", "test", json.RawMessage(`{"workspace":"`+e.p+`","session":"agt_gone","kind":"status","status":"closed"}`))
	require.NoError(t, err)

	testutil.Eventually(t, func() bool {
		return e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Status == "todo"
	}, 10*time.Second)
	assert.Equal(t, []string{"user created", "agt_gone claimed", "user stopped"}, e.owners(tk.ID))
}

func TestFailedSessionLeavesItsExitCode(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("Work", nil)
	e.must(e.agent("agt_failed", "backlog.claim", map[string]any{"id": tk.ID}))
	publish := func(status string) {
		_, err := e.h.Bus.Publish(t.Context(), "agents.changed", "test", json.RawMessage(`{"workspace":"`+e.p+`","session":"agt_failed","kind":"status","status":"`+status+`"}`))
		require.NoError(t, err)
	}

	publish("error")
	testutil.Eventually(t, func() bool {
		owners := e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Owners
		return owners[len(owners)-1].Failure == "exit 1"
	}, 10*time.Second)
	assert.Equal(t, "failed · exit 1", e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).OwnerState)
	publish("running")
	testutil.Eventually(t, func() bool {
		owners := e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Owners
		return owners[len(owners)-1].Failure == ""
	}, 10*time.Second)
	publish("error")
	testutil.Eventually(t, func() bool {
		owners := e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Owners
		return owners[len(owners)-1].Failure == "exit 1"
	}, 10*time.Second)
	publish("closed")

	testutil.Eventually(t, func() bool {
		return e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Status == "todo"
	}, 10*time.Second)
	got := e.must(e.user("backlog.get", map[string]any{"id": tk.ID}))
	want := ownerLine{Who: "agt_failed", What: "stopped · exit 1", Tone: "danger", Session: "agt_failed"}
	assert.Equal(t, want, got.LastOwner)
	var raw struct {
		LastOwner map[string]any `json:"lastOwner"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.get", "workspaceId": e.p, "args": map[string]any{"id": tk.ID}}, &raw))
	assert.NotContains(t, raw.LastOwner, "at")
	assert.Equal(t, []ownerLine{{Who: "you", What: "created"}, {Who: "agt_failed", What: "claimed", Session: "agt_failed"}, {Who: "you", What: "stopped · exit 1", Tone: "danger"}}, got.History)
}

func TestLinksFromTheForm(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	dep := e.add("Dep", nil)
	tk := e.add("Main", map[string]any{"description": "See #1"})
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `href=\"clubmate-doc:/task/1\"`)

	e.h.Event(t, e.p, "backlog.main", "linkText", "link", "blocks #1")
	e.slotHas("backlog.main", `"label":"#1 Dep"`)
	e.h.Event(t, e.p, "backlog.main", "linkText", "link", "blocks nothing")
	e.slotHas("backlog.main", `"error":"Write a link as blocks #3, blocked by #5 or relates #7"`)
	e.h.Event(t, e.p, "backlog.main", "attachText", "attach", "design/a.md")
	e.slotHas("backlog.main", `"label":"design/a.md"`)

	e.h.Event(t, e.p, "backlog.main", "doc", "openDoc", "/task/1")
	e.slotHas("backlog.main", `"title":"Dep"`)
	assert.Equal(t, "blocked_by", e.must(e.user("backlog.get", map[string]any{"id": dep.ID})).Links[0].Kind)
}

type listPage struct {
	Tasks   []task `json:"tasks"`
	Removed []int  `json:"removed"`
	Order   []int  `json:"order"`
	Cursor  string `json:"cursor"`
	Delta   bool   `json:"delta"`
}

func (e env) since(cursor string) listPage {
	var p listPage
	require.NoError(e.t, e.h.Client(e.t).Call(e.t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": map[string]any{"since": cursor}}, &p))
	return p
}

func (p listPage) ids() []int {
	out := []int{}
	for _, tk := range p.Tasks {
		out = append(out, tk.ID)
	}
	return out
}

func TestListSinceReturnsOnlyChanged(t *testing.T) {
	e := newEnv(t)
	low := e.add("low", map[string]any{"priority": "low"})
	high := e.add("high", map[string]any{"priority": "high"})
	shipped := e.add("shipped", nil)
	e.must(e.user("backlog.done", map[string]any{"id": shipped.ID}))
	full := e.since("")
	assert.False(t, full.Delta)
	assert.ElementsMatch(t, []int{low.ID, high.ID, shipped.ID}, full.ids())

	assert.Equal(t, []int{high.ID, low.ID, shipped.ID}, full.Order)
	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": high.ID, "note": "n"}))
	noted := e.since(full.Cursor)
	assert.Equal(t, []any{true, []int{high.ID}, []int(nil)}, []any{noted.Delta, noted.ids(), noted.Order})

	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": low.ID, "priority": "high"}))

	changed := e.since(noted.Cursor)
	assert.Equal(t, []any{[]int{low.ID}, []int{low.ID, high.ID, shipped.ID}}, []any{changed.ids(), changed.Order})
	assert.Empty(t, e.since(changed.Cursor).ids())
}

func TestWriteRefusedWhenTargetChanged(t *testing.T) {
	e := newEnv(t)
	tk := e.add("seven", nil)
	seen := e.since("").Cursor
	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": tk.ID, "note": "agent"}))

	_, err := e.user("backlog.update", map[string]any{"id": tk.ID, "note": "phone", "seen": seen})

	var remote *rpc.RemoteError
	require.ErrorAs(t, err, &remote)
	assert.Equal(t, contract.ReasonStale, contract.ReasonIn(&remote.Data), remote.Message)
	assert.Equal(t, "agent", e.must(e.user("backlog.get", map[string]any{"id": tk.ID})).Note)
}

func TestWriteAcceptedWhenOtherTaskChanged(t *testing.T) {
	e := newEnv(t)
	seven, nine := e.add("seven", nil), e.add("nine", nil)
	seen := e.since("").Cursor
	e.must(e.agent("agt_a", "backlog.update", map[string]any{"id": seven.ID, "note": "agent"}))

	e.must(e.user("backlog.done", map[string]any{"id": nine.ID, "seen": seen}))
}

func TestNextWriteWithTheReplyCursorIsAccepted(t *testing.T) {
	e := newEnv(t)
	tk := e.add("nine", nil)
	var first struct {
		Cursor string `json:"cursor"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.update", "workspaceId": e.p, "args": map[string]any{"id": tk.ID, "note": "one", "seen": e.since("").Cursor}}, &first))

	e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "note": "two", "seen": first.Cursor}))
}

func sduiNode(n sdui.Node, id string) (sdui.Node, bool) {
	if n.ID == id {
		return n, true
	}
	for _, c := range n.Children {
		if found, ok := sduiNode(c, id); ok {
			return found, true
		}
	}
	return sdui.Node{}, false
}

func (e env) listIDs(args map[string]any) []int {
	var res struct {
		Tasks []task `json:"tasks"`
	}
	require.NoError(e.t, e.h.Client(e.t).Call(e.t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "args": args}, &res))
	var ids []int
	for _, tk := range res.Tasks {
		ids = append(ids, tk.ID)
	}
	return ids
}

func TestListQueryPutsTheNumberFirst(t *testing.T) {
	e := newEnv(t)
	e.add("Follow up on 3", nil)
	e.add("Other", nil)
	e.add("Third", nil)
	assert.Equal(t, []int{3, 1}, e.listIDs(map[string]any{"query": "3"}))
	assert.Equal(t, []int{3}, e.listIDs(map[string]any{"query": "#3", "limit": 1}))
}

func TestNumberSearchSelectsTheTask(t *testing.T) {
	e := newEnv(t)
	e.add("Follow up on 2", nil)
	e.add("Two", nil)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "search", "search", "2")
	e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		tree, ok := sduiNode(n, "tasks")
		return ok && tree.Props["selected"] == "2"
	})
	e.slotHas("backlog.main", `"id":"task-2"`)
}

func TestRevealShowsHiddenTask(t *testing.T) {
	e := newEnv(t)
	e.add("Shown", map[string]any{"tags": []string{"x", "z"}})
	e.add("Hidden", map[string]any{"tags": []string{"y"}})
	e.add("Other", map[string]any{"tags": []string{"z"}})
	e.must(e.user("backlog.done", map[string]any{"id": 2}))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	e.h.Event(t, e.p, "backlog.sidebar", "tags", "filter", "tag:x")
	e.h.Event(t, e.p, "backlog.sidebar", "search", "search", "Shown")

	e.must(e.user("backlog.reveal", map[string]any{"id": 2}))
	e.h.WaitSlot(t, e.p, "backlog.sidebar", func(n sdui.Node) bool {
		tree, ok := sduiNode(n, "tasks")
		tabs, _ := sduiNode(n, "tags")
		search, _ := sduiNode(n, "search")
		raw, err := json.Marshal(tree)
		return ok && err == nil && tree.Props["selected"] == "2" && strings.Contains(string(raw), `"id":"2"`) && tabs.Props["selected"] == "all" && search.Props["value"] == nil
	})
	e.slotHas("backlog.main", `"id":"task-2"`)

	_, err := e.user("backlog.reveal", map[string]any{"id": 99})
	require.ErrorContains(t, err, "task not found")
}

func TestOpenTasksPublishedAsActivities(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	tk := e.add("ship it", map[string]any{"status": "todo"})
	id := "backlog:task/" + strconv.Itoa(tk.ID)
	e.h.WaitActivities(t, e.p, "backlog", 10*time.Second, func(l []contract.Activity) bool {
		a, ok := testutil.FindActivity(l, id)
		_, list := testutil.FindActivity(l, "backlog:list/todo")
		return ok && a.Title == "ship it" && a.Word == "task" && list
	})
	e.h.WaitRowActivity(t, e.p, "backlog.sidebar", id)

	e.must(e.user("backlog.done", map[string]any{"id": tk.ID}))

	e.h.WaitActivities(t, e.p, "backlog", 10*time.Second, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, id)
		return len(l) > 0 && !ok
	})
}

func TestOpenTasksPublishedAsActivitiesWithNoWindow(t *testing.T) {
	e := newEnv(t)

	tk := e.add("ship it", map[string]any{"status": "todo"})

	e.h.WaitActivities(t, e.p, "backlog", 10*time.Second, func(l []contract.Activity) bool {
		_, ok := testutil.FindActivity(l, "backlog:task/"+strconv.Itoa(tk.ID))
		return ok
	})
}
