package main_test

import (
	"encoding/json"
	"errors"
	"fmt"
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

func TestAFormOpenedFromTheRowBelongsToItsTask(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	s, x := e.add("S", nil), e.add("X", nil)
	open := func(id int, want bool) {
		e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
			_, shown := nodeByID(n, "task-"+strconv.Itoa(id))
			b, ok := nodeByID(n, "wont-do")
			return shown && ok && (b.Props["open"] == true) == want
		})
	}
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "openWay.wont-do", strconv.Itoa(s.ID))
	open(s.ID, true)
	e.must(e.user("backlog.reveal", map[string]any{"id": x.ID}))
	open(x.ID, false)
	e.must(e.user("backlog.reveal", map[string]any{"id": s.ID}))
	open(s.ID, false)

	e.must(e.user("backlog.reveal", map[string]any{"id": x.ID}))
	e.h.Event(t, e.p, "backlog.main", "wont-do-"+strconv.Itoa(s.ID), "wont-do."+strconv.Itoa(s.ID), map[string]any{"reasonText": "dup"})

	testutil.Eventually(t, func() bool { return slices.Equal(e.listIDs(map[string]any{"status": "wont_do"}), []int{s.ID}) }, 10*time.Second)
}

func TestClosingAClosedTaskChangesNothing(t *testing.T) {
	e := newEnv(t)
	tk := e.add("work", nil)
	e.must(e.user("backlog.close", map[string]any{"id": tk.ID, "reason": "first"}))

	again := e.must(e.user("backlog.close", map[string]any{"id": tk.ID, "reason": "second"}))

	assert.Equal(t, "Won't do: first", again.Note)
	shipped := e.add("shipped", nil)
	e.must(e.user("backlog.done", map[string]any{"id": shipped.ID}))
	_, err := e.user("backlog.close", map[string]any{"id": shipped.ID, "reason": "late"})
	assert.ErrorContains(t, err, "is done")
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
	pid := backlogPID(e)
	require.NotZero(t, pid)

	require.NoError(t, e.h.Sup.Restart("backlog"))

	testutil.Eventually(t, func() bool {
		now := backlogPID(e)
		if now == 0 || now == pid {
			return false
		}
		_, err := e.user("backlog.get", map[string]any{"id": claimed.ID})
		return err == nil
	}, 15*time.Second)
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

func TestAncestorReleasesChildClaim(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	tk := e.add("child work", nil)
	e.must(e.agent("agt_child", "backlog.claim", map[string]any{"id": tk.ID}))
	_, err := e.agent("agt_live", "backlog.release", map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, "ancestor")
	assert.Equal(t, "todo", e.must(e.agent("agt_parent", "backlog.release", map[string]any{"id": tk.ID})).Status)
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
		return (ok || note == "") && value == note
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

func TestAgentUIEventsDontChangeTasks(t *testing.T) {
	e := newEnv(t, testutil.EchoPluginDirAs(t, agentsManifest))
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	other := e.add("Other", nil)
	tk := e.add("Work", map[string]any{"links": []map[string]any{{"kind": "relates", "task": other.ID}}, "attachments": []map[string]string{{"kind": "url", "ref": "https://example.com"}}})
	e.must(e.agent("agt_live", "backlog.claim", map[string]any{"id": tk.ID}))
	e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
	e.slotHas("backlog.main", `"id":"take-back"`)

	type uiEvent struct {
		slot, node, action string
		value              any
	}
	id := strconv.Itoa(tk.ID)
	events := []uiEvent{
		{"backlog.sidebar", "tasks", "status.not-now", strconv.Itoa(tk.ID)},
		{"backlog.sidebar", "tasks", "priority.high", strconv.Itoa(tk.ID)},
		{"backlog.main", "edit", "save." + strconv.Itoa(tk.ID), map[string]string{"title": "Changed"}},
		{"backlog.sidebar", "new", "add", map[string]string{"title": "Agent task"}},
		{"backlog.main", "linkText", "link", "relates #" + strconv.Itoa(other.ID)},
		{"backlog.main", "attachText", "attach", "https://example.org"},
		{"backlog.main", "links", "unlink", strconv.Itoa(other.ID)},
		{"backlog.main", "attachments", "detach", "0"},
		{"backlog.main", "attachments", "select", "0"},
		{"backlog.main", "send", "pickBoard." + id, "fb_1"},
	}
	for _, way := range []string{"start", "discuss", "send", "open-discussion", "end-discussion", "work-here", "keep", "open-card", "return", "open-session", "take-back", "release", "done", "wont-do", "delete"} {
		events = append(events, uiEvent{"backlog.main", way, way + "." + id, map[string]string{"reasonText": "obsolete"}}, uiEvent{"backlog.sidebar", "tasks", way, id}, uiEvent{"backlog.sidebar", "tasks", "openWay." + way, id})
	}
	for _, ev := range events {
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
