package main_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const talkHeld = "is in a discussion with Claude: open it, or end it first"

type talkEnv struct {
	env
	manifest string
}

func newTalkEnv(t *testing.T) talkEnv {
	manifest := strings.Replace(agentsManifest, `{"id":"agents.new",`, `{"id":"agents.discussion-set","title":"Set","hidden":true},{"id":"agents.discussion-end","title":"End","hidden":true},{"id":"agents.new",`, 1)
	manifest = strings.Replace(manifest, `"agents.reveal":null,`, `"agents.reveal":null,"agents.discussion-set":null,"agents.discussion-end":{"rules":"Finish rules."},`, 1)
	dir := testutil.EchoPluginDirAs(t, manifest)
	e := talkEnv{env: newEnv(t, dir), manifest: filepath.Join(dir, "agents", "plugin.json")}
	e.sessions(map[string]any{"id": "agt_new", "status": "idle"})
	return e
}

func (e talkEnv) agents(edit func(map[string]any)) {
	e.t.Helper()
	raw, err := os.ReadFile(e.manifest)
	require.NoError(e.t, err)
	var m map[string]any
	require.NoError(e.t, json.Unmarshal(raw, &m))
	edit(m)
	raw, err = json.Marshal(m)
	require.NoError(e.t, err)
	next := e.manifest + ".next"
	require.NoError(e.t, os.WriteFile(next, raw, 0o600))
	require.NoError(e.t, os.Rename(next, e.manifest))
}

func (e talkEnv) sessions(rows ...map[string]any) {
	e.t.Helper()
	rows = append(rows, map[string]any{"id": "agt_live", "status": "idle"})
	e.agents(func(m map[string]any) { m["echoResults"].(map[string]any)["agents.sessions"] = rows })
	e.publish("agents.changed", map[string]string{"workspace": e.p, "session": "agt_live", "kind": "status", "status": "idle"})
}

func (e talkEnv) publish(topic string, payload any) {
	e.t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(e.t, err)
	_, err = e.h.Bus.Publish(e.t.Context(), topic, "test", raw)
	require.NoError(e.t, err)
}

func (e talkEnv) discussed(extra map[string]any) task {
	e.t.Helper()
	tk := e.add("work", extra)
	e.must(e.user("backlog.discuss", map[string]any{"id": tk.ID}))
	got := e.get(tk.ID)
	require.NotNil(e.t, got.Discussion)
	return got
}

func (e talkEnv) ends() int {
	return countIn(testutil.WaitEvents(e.t, e.h.Bus, "echo.command", func([]bus.Event) bool { return true }), "agents.discussion-end")
}

func TestDiscussFirst(t *testing.T) {
	e := newTalkEnv(t)
	other := e.add("Other", nil)
	tk := e.add("Work", map[string]any{"description": "Не терять слова.", "links": []map[string]any{{"kind": "relates", "task": other.ID}}, "attachments": []map[string]string{{"kind": "url", "ref": "https://example.com/spec"}}})

	started := e.must(e.user("backlog.discuss", map[string]any{"id": tk.ID, "prompt": "Начни с риска."}))

	assert.Equal(t, "agt_new", started.Session)
	e.waitEchoed("agents.new", `"discuss":{"task":2,"title":"Work"}`, `"prompt":"Начни с риска.\n\nBacklog task #2: Work`, "Не терять слова.", "relates to #1", "https://example.com/spec", "Change no files")
	e.neverEchoed("agents.new", "You own backlog task")
	got := e.get(tk.ID)
	assert.Equal(t, "todo", got.Status)
	assert.Equal(t, "Claude", got.Discussion.Agent)
	assert.Equal(t, "agt_new", got.Discussion.Session)
	_, err := e.user("backlog.discuss", map[string]any{"id": tk.ID})
	assert.ErrorContains(t, err, talkHeld)
	var list struct {
		Tasks []struct {
			ID         int  `json:"id"`
			Discussion bool `json:"discussion"`
		} `json:"tasks"`
	}
	require.NoError(t, e.h.Client(t).Call(t.Context(), "command.run", map[string]any{"id": "backlog.list", "workspaceId": e.p, "agent": true, "caller": "agt_live", "args": map[string]any{"status": "todo"}}, &list))
	require.Len(t, list.Tasks, 2)
	assert.False(t, list.Tasks[0].Discussion)
	assert.True(t, list.Tasks[1].Discussion)
}

func TestDiscussionWrites(t *testing.T) {
	const own, other = "agt_new", "agt_live"
	e := newTalkEnv(t)
	for _, tt := range []struct {
		name    string
		caller  string
		command string
		args    map[string]any
		refused string
		status  string
		talk    bool
	}{
		{"start by the user", "", "backlog.start", nil, talkHeld, "todo", true},
		{"claim by the user", "", "backlog.claim", nil, talkHeld, "todo", true},
		{"claim by another agent", other, "backlog.claim", nil, talkHeld, "todo", true},
		{"release by the user", "", "backlog.release", nil, "", "todo", false},
		{"take back by the user", "", "backlog.takeback", nil, "", "todo", false},
		{"keep by the user", "", "backlog.keep", nil, "", "todo", false},
		{"release by another agent", other, "backlog.release", nil, talkHeld, "todo", true},
		{"idea by the user", "", "backlog.update", map[string]any{"status": "idea"}, "", "idea", true},
		{"not now by the user", "", "backlog.update", map[string]any{"status": "not_now"}, "", "not_now", false},
		{"status by its agent", own, "backlog.update", map[string]any{"status": "idea"}, "the user moves it", "todo", true},
		{"status by another agent", other, "backlog.update", map[string]any{"status": "done"}, talkHeld, "todo", true},
		{"note by another agent", other, "backlog.update", map[string]any{"note": "seen"}, "", "todo", true},
		{"description by its agent", own, "backlog.update", map[string]any{"description": "mine"}, "pass agreed", "todo", true},
		{"agreed by the user", "", "backlog.update", map[string]any{"agreed": "text"}, "agreed is only for", "todo", true},
		{"agreed by another agent", other, "backlog.update", map[string]any{"agreed": "text"}, "agreed is only for", "todo", true},
		{"done by the user", "", "backlog.done", nil, "", "done", false},
		{"done by its agent", own, "backlog.done", nil, "the user moves it", "todo", true},
		{"close by the user", "", "backlog.close", map[string]any{"reason": "no"}, "", "wont_do", false},
		{"close by another agent", other, "backlog.close", map[string]any{"reason": "no"}, talkHeld, "todo", true},
		{"talk by an agent", other, "backlog.discuss", nil, "unknown command", "todo", true},
		{"work here by its agent", own, "backlog.work-here", nil, "unknown command", "todo", true},
		{"keep by its agent", own, "backlog.keep", nil, "unknown command", "todo", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tk, before := e.discussed(nil), e.ends()
			args := map[string]any{"id": tk.ID}
			for k, v := range tt.args {
				args[k] = v
			}

			_, err := e.run(tt.command, tt.caller, tt.caller != "", args)

			if tt.refused != "" {
				require.ErrorContains(t, err, tt.refused)
			} else {
				require.NoError(t, err)
			}
			got := e.get(tk.ID)
			assert.Equal(t, tt.status, got.Status)
			assert.Equal(t, tt.talk, got.Discussion != nil)
			if ended := e.ends() - before; tt.talk {
				assert.Zero(t, ended)
			} else {
				assert.Equal(t, 1, ended, "the chat closes with the discussion")
			}
		})
	}
}

func TestAgreedKeepsTheUsersText(t *testing.T) {
	e := newTalkEnv(t)
	const mine = "  Мой текст, с пробелами  \n\n---\n"
	heading := "**Agreed on " + time.Now().Format("2 Jan 2006") + "**\n\n"
	tk := e.discussed(map[string]any{"description": mine})
	agree := func(text string) error {
		_, err := e.agent("agt_new", "backlog.update", map[string]any{"id": tk.ID, "agreed": text})
		return err
	}

	require.NoError(t, agree("Первый итог"))
	assert.Equal(t, heading+"Первый итог\n\n---\n\n"+mine, e.get(tk.ID).Description)
	e.waitEchoed("agents.discussion-set", `"session":"agt_new"`, `"id":"work-here"`, `"id":"keep"`)
	e.neverEchoed("agents.discussion-set", `"id":"send"`)

	require.NoError(t, agree("Второй итог"))
	assert.Equal(t, heading+"Второй итог\n\n---\n\n"+mine, e.get(tk.ID).Description, "a second result replaces the first")

	edited := "Сверху от меня\n\n" + heading + "Второй итог\n\n---\n\n" + mine
	e.must(e.user("backlog.update", map[string]any{"id": tk.ID, "description": edited}))
	require.NoError(t, agree("Третий итог"))
	assert.Equal(t, heading+"Третий итог\n\n---\n\n"+edited, e.get(tk.ID).Description, "text the user changed is not replaced")

	before := e.get(tk.ID).Description
	require.ErrorContains(t, agree(strings.Repeat("я", 16<<10)), "bytes shorter")
	assert.Equal(t, before, e.get(tk.ID).Description)
}

func TestAgreedAndTheOpenEditor(t *testing.T) {
	e := newTalkEnv(t)
	require.NoError(t, e.h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": e.p}, nil))
	heading := "**Agreed on " + time.Now().Format("2 Jan 2006") + "**\n\nИтог\n\n---\n\n"
	for _, tt := range []struct {
		name  string
		drawn bool
		saves []string
		want  string
	}{
		{"a save on its way changes nothing", false, []string{"Старый текст"}, heading + "Старый текст"},
		{"typing that did not see the result keeps both", false, []string{"Старый новый текст"}, heading + "Старый новый текст"},
		{"typing goes on after the page drew the result", true, []string{"Старый текст!", "Старый текст!", "Старый текст!!"}, heading + "Старый текст!!"},
		{"the user corrects the result", true, []string{strings.Replace(heading, "Итог", "Итоги", 1) + "Старый текст"}, strings.Replace(heading, "Итог", "Итоги", 1) + "Старый текст"},
		{"the user deletes the result", true, []string{"Старый текст"}, "Старый текст"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tk := e.discussed(map[string]any{"description": "Старый текст"})
			e.h.Event(t, e.p, "backlog.sidebar", "tasks", "select", strconv.Itoa(tk.ID))
			e.h.Event(t, e.p, "backlog.main", "describe", "describe", nil)
			action := func(description string) string {
				var out string
				e.h.WaitSlot(t, e.p, "backlog.main", func(n sdui.Node) bool {
					form, ok := nodeByID(n, "edit")
					field, found := nodeByID(form, "description")
					value, _ := field.Props["value"].(string)
					out, _ = form.Props["action"].(string)
					return ok && found && value == description && strings.HasPrefix(out, "save."+strconv.Itoa(tk.ID)+".")
				})
				return out
			}
			save := action("Старый текст")

			e.must(e.agent("agt_new", "backlog.update", map[string]any{"id": tk.ID, "agreed": "Итог"}))
			if tt.drawn {
				save = action(heading + "Старый текст")
			}
			for _, text := range tt.saves {
				e.h.Event(t, e.p, "backlog.main", "edit", save, map[string]any{"title": "work", "description": text})
			}

			assert.Equal(t, tt.want, e.get(tk.ID).Description)
			e.h.Event(t, e.p, "backlog.main", "describe", "describe", nil)
		})
	}
}

func TestWorkInTheDiscussion(t *testing.T) {
	e := newTalkEnv(t)

	byUser := e.discussed(map[string]any{"status": "idea"})
	assert.Equal(t, "agt_new", e.must(e.user("backlog.work-here", map[string]any{"id": byUser.ID})).Session)
	got := e.get(byUser.ID)
	assert.Equal(t, "in_progress", got.Status)
	assert.Equal(t, "agt_new", got.ClaimedBy)
	assert.Nil(t, got.Discussion)
	e.waitEchoed("agents.discussion-end", `"start":true`, "You own backlog task #1")
	assert.Equal(t, "idea", e.must(e.agent("agt_new", "backlog.release", map[string]any{"id": byUser.ID})).Status)

	byAgent := e.discussed(nil)
	_, err := e.agent("agt_new", "backlog.claim", map[string]any{"id": byAgent.ID})
	require.ErrorContains(t, err, "write the agreed result first")
	assert.NotNil(t, e.get(byAgent.ID).Discussion)
	e.must(e.agent("agt_new", "backlog.update", map[string]any{"id": byAgent.ID, "agreed": "Итог"}))
	reply := e.must(e.agent("agt_new", "backlog.claim", map[string]any{"id": byAgent.ID}))
	assert.Equal(t, "agt_new", reply.ClaimedBy)
	assert.Contains(t, reply.Next, "Edits are open now.")
	assert.Contains(t, reply.Next, "Finish rules.")
	e.waitEchoed("agents.discussion-end", `"prompt":""`)
}

func TestAgentLeavesTheDiscussion(t *testing.T) {
	e := newTalkEnv(t)
	tk := e.discussed(nil)
	row := map[string]any{"id": "agt_new", "status": "running", "discussion": map[string]any{"task": tk.ID}}
	e.sessions(row)

	e.must(e.agent("agt_new", "backlog.release", map[string]any{"id": tk.ID}))
	assert.Nil(t, e.get(tk.ID).Discussion)
	e.publish("agents.changed", map[string]string{"workspace": e.p, "session": "agt_new", "kind": "update"})
	e.neverEchoed("agents.discussion-end", "agt_new")

	row["status"] = "idle"
	e.sessions(row)
	e.publish("agents.changed", map[string]string{"workspace": e.p, "session": "agt_new", "kind": "status", "status": "idle"})
	e.waitEchoed("agents.discussion-end", `"session":"agt_new"`)
}

func TestDiscussionsAfterARestart(t *testing.T) {
	e := newTalkEnv(t)
	tk := e.discussed(nil)
	e.must(e.agent("agt_new", "backlog.update", map[string]any{"id": tk.ID, "agreed": "Итог"}))
	row := map[string]any{"id": "agt_new", "status": "idle", "needsYou": true, "discussion": map[string]any{"task": tk.ID, "updated": e.get(tk.ID).Discussion.Updated}}
	e.sessions(row)

	e.restartBacklog()
	testutil.Eventually(t, func() bool { return e.get(tk.ID).Discussion.NeedsYou }, 10*time.Second)

	e.agents(func(m map[string]any) {
		m["echoErrors"] = map[string]string{"agents.discussion-end": "agents are busy"}
	})
	_, err := e.user("backlog.work-here", map[string]any{"id": tk.ID})
	require.ErrorContains(t, err, "agents are busy")
	assert.Equal(t, "agt_new", e.get(tk.ID).ClaimedBy)
	e.agents(func(m map[string]any) { delete(m, "echoErrors") })
	before := e.ends()
	e.restartBacklog()
	testutil.WaitEvents(t, e.h.Bus, "echo.command", func(events []bus.Event) bool { return countIn(events, "agents.discussion-end") > before })

	next := e.discussed(nil)
	e.agents(func(m map[string]any) {
		m["echoResults"].(map[string]any)["agents.sessions"] = []map[string]any{{"id": "agt_new", "status": "closed"}}
	})
	e.restartBacklog()
	testutil.Eventually(t, func() bool { return e.get(next.ID).Discussion == nil }, 10*time.Second)
	assert.Equal(t, "todo", e.get(next.ID).Status)
}
