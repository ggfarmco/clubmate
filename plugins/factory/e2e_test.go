package main_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/plugin"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const flowWait = 30 * time.Second

type flowRow struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Home     string `json:"home"`
	Status   string `json:"status"`
	Worktree string `json:"worktree"`
	NeedsYou bool   `json:"needsYou"`
	Card     *struct {
		ID   string `json:"id"`
		Step string `json:"step"`
	} `json:"card"`
}

type flowCard struct {
	ID           string         `json:"id"`
	Step         string         `json:"step"`
	State        string         `json:"state"`
	Loops        map[string]int `json:"loops"`
	OutsideWakes int            `json:"outsideWakes"`
	Marks        struct {
		DecidedForYou bool `json:"decidedForYou"`
	} `json:"marks"`
	Landing *struct {
		Asked  bool   `json:"asked"`
		Commit string `json:"commit"`
	} `json:"landing"`
}

type flowEntry struct {
	By         string `json:"by"`
	Kind       string `json:"kind"`
	From       string `json:"from"`
	To         string `json:"to"`
	Step       string `json:"step"`
	Text       string `json:"text"`
	Back       bool   `json:"back"`
	ByFallback bool   `json:"byFallback"`
}

type flowCardReply struct {
	Card     flowCard    `json:"card"`
	Timeline []flowEntry `json:"timeline"`
	Requests []struct {
		ID      string `json:"id"`
		Kind    string `json:"kind"`
		Verdict *struct {
			Kind string `json:"kind"`
		} `json:"verdict"`
	} `json:"requests"`
}

type flow struct {
	t       *testing.T
	h       *testutil.PluginHarness
	ws      string
	repo    string
	fakeLog string
	seen    map[string]bool
}

func TestIdeaGoesToMainThroughTheBoard(t *testing.T) {
	f := newFlow(t)
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	var devi struct {
		ID string `json:"id"`
	}
	for name, role := range map[string]string{"Ana": "Analyst", "Archie": "Architect", "Devi": "Developer", "Quinn": "QA", "Sam": "Security"} {
		made := devi
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, &made))
		if role == "Developer" {
			devi = made
		}
	}
	testutil.Eventually(t, func() bool {
		return f.user("factory.memory-note", map[string]any{"agent": devi.ID, "text": "Keep login.go small."}, nil) == nil
	}, flowWait)
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	orchestrator := f.outsideSession()
	trigger := map[string]any{"name": "Card done", "on": "factory.card.done", "command": "agents.hub-post", "args": `{"channel":"workspace","text":"card {{payload.card}} landed as {{payload.commit}}"}`}
	require.NoError(t, f.as(orchestrator, "triggers.add", trigger, nil))

	var idea cardView
	require.NoError(t, f.user("factory.idea", map[string]any{"text": "Add a login page", "board": b.ID, "talk": true}, &idea))
	card := idea.ID
	analyst := f.nextSession(card, "analyst")
	require.NoError(t, f.as(analyst.ID, "factory.card-write", map[string]any{"card": card, "text": "A login page with a password field.", "conditions": []string{"architecture"}}, nil))
	f.stepDone(analyst.ID, card, "architect", "The card is ready.")

	architect := f.nextSession(card, "architect")
	f.stepDone(architect.ID, card, "dev", "Keep the session in a cookie.")
	f.waitCard(card, func(c flowCard) bool { return c.State == "waitsForApproval" })
	f.waitOnlyCardNeedsYou(card)

	readyBefore := f.events("agents.ready")
	require.NoError(t, f.h.Sup.Restart("agents"))
	f.waitMore("agents.ready", readyBefore)
	f.waitOnlyCardNeedsYou(card)

	require.NoError(t, f.user("factory.away", map[string]any{"on": true}, nil))
	decider := f.nextSession(card, "architect")
	gate := f.openGate(card)
	require.NoError(t, f.as(decider.ID, "factory.verdict", map[string]any{"request": gate, "verdict": "approve", "notes": "The plan is sound."}, nil))

	dev := f.nextSession(card, "dev")
	require.NotEmpty(t, dev.Worktree)
	testutil.Eventually(t, func() bool {
		raw, err := os.ReadFile(f.fakeLog)
		return err == nil && strings.Contains(string(raw), "## Your memory\\n- Keep login.go small.")
	}, flowWait)
	require.NoError(t, f.as(dev.ID, "factory.memory-note", map[string]any{"agent": devi.ID, "text": "The form needs an error text."}, nil))
	f.commit(dev.Worktree, "login.go", "package login\n")
	f.stepDone(dev.ID, card, "qa", "The login page is in login.go.")
	qa := f.nextSession(card, "qa")
	f.stepDone(qa.ID, card, "dev", "The form shows no error text.")
	f.waitCard(card, func(c flowCard) bool { return c.Step == "dev" && c.State == "working" })

	require.NoError(t, f.as(orchestrator, "factory.thread-post", map[string]any{"card": card, "text": "@Developer check the logout link too."}, nil))
	f.waitCard(card, func(c flowCard) bool { return c.OutsideWakes == 1 })
	testutil.Eventually(t, func() bool { return f.prompts("check the logout link too") == 1 }, flowWait)

	f.commit(dev.Worktree, "login.go", "package login\n\nconst errorText = \"wrong password\"\n")
	f.stepDone(dev.ID, card, "qa", "The form shows an error text now.")
	f.waitCard(card, func(c flowCard) bool { return c.Step == "qa" && c.State == "working" })
	f.stepDone(qa.ID, card, "security", "The error text shows.")

	factoryBefore := f.events("factory.ready")
	require.NoError(t, f.h.Sup.Restart("factory"))
	f.waitMore("factory.ready", factoryBefore)

	security := f.nextSession(card, "security")
	f.stepDone(security.ID, card, "merge", "No findings.")
	f.waitCard(card, func(c flowCard) bool { return c.Landing != nil && c.Landing.Asked })
	require.NoError(t, f.as(security.ID, "git.land", map[string]any{"path": security.Worktree, "message": "feat: add a login page"}, nil))
	done := f.waitCard(card, func(c flowCard) bool { return c.State == "done" })
	require.NotNil(t, done.Landing)
	commit := done.Landing.Commit
	require.NotEmpty(t, commit)

	f.waitHub(orchestrator, "card "+card+" landed as "+commit)
	testutil.Eventually(t, func() bool { return f.sessionsPerStep(card)["retro"] == 1 }, flowWait)

	require.NoError(t, f.user("factory.away", map[string]any{"on": false}, nil))
	posted := testutil.WaitEvents(t, f.h.Bus, "notify.posted", func(events []bus.Event) bool { return len(fromFactory(events)) > 0 })

	var reply flowCardReply
	require.NoError(t, f.user("factory.card", map[string]any{"card": card}, &reply))
	assert.Equal(t, []string{
		"move analyst→architect",
		"verdict approve at architect by model:fable",
		"move architect→dev",
		"move dev→qa",
		"move qa→dev back",
		"move dev→qa",
		"move qa→security",
		"move security→merge",
		"mark landed " + commit[:9],
		"move merge→done",
	}, routeOf(reply.Timeline))
	assert.True(t, reply.Card.Marks.DecidedForYou)

	assert.Equal(t, map[string]int{"analyst": 1, "architect": 2, "dev": 1, "qa": 1, "security": 1, "retro": 1}, f.sessionsPerStep(card))

	cardSessions := f.cardSessions(card)
	for _, ev := range posted {
		var p struct {
			Session string `json:"session"`
		}
		require.NoError(t, json.Unmarshal(ev.Payload, &p))
		assert.NotContains(t, cardSessions, p.Session, "a card session posted %s", ev.Payload)
	}
	factoryPosts := fromFactory(posted)
	require.Len(t, factoryPosts, 1)
	var row struct {
		Message string `json:"message"`
		Open    struct {
			Section string `json:"section"`
			Page    string `json:"page"`
		} `json:"open"`
	}
	require.NoError(t, json.Unmarshal(factoryPosts[0].Payload, &row))
	assert.Equal(t, "While you were away: 1 settled, 1 landed", row.Message)
	assert.Equal(t, "factory", row.Open.Section)
	assert.Equal(t, "morning", row.Open.Page)

	var morning struct {
		Settled []struct {
			Card string `json:"card"`
		} `json:"settled"`
		Landed []struct {
			Card   string `json:"card"`
			Commit string `json:"commit"`
		} `json:"landed"`
	}
	require.NoError(t, f.user("factory.morning", map[string]any{}, &morning))
	require.Len(t, morning.Settled, 1)
	assert.Equal(t, card, morning.Settled[0].Card)
	require.Len(t, morning.Landed, 1)
	assert.Equal(t, card, morning.Landed[0].Card)

	f.waitPage("card:"+card, "2 visits")
	f.waitPage("journal:"+b.ID, "sent it back")
}

func TestCostOfACardOutlivesItsSessionsAndLogs(t *testing.T) {
	f := newFlowOn(t, `{"resume":true,"prompt":[{"update":{"sessionUpdate":"usage_update","used":10,"size":100,"cost":{"amount":1.5,"currency":"USD"}}}]}`, "CLUBMATE_FACTORY_SPEND_SETTLE=10ms")
	var b boardView
	require.NoError(t, f.user("factory.board-new", map[string]any{"template": "development", "title": "Dev", "repo": f.repo}, &b))
	for name, role := range map[string]string{"Ana": "Analyst", "Archie": "Architect", "Devi": "Developer"} {
		require.NoError(t, f.user("factory.agent-write", map[string]any{"name": name, "roles": []string{role}}, nil))
	}
	require.NoError(t, f.user("factory.board-on", map[string]any{"board": b.ID}, nil))
	var idea cardView
	require.NoError(t, f.user("factory.idea", map[string]any{"text": "Add a login page", "board": b.ID, "talk": true}, &idea))
	page := "card:" + idea.ID
	f.nextSession(idea.ID, "analyst")
	stored := func() (raw string) {
		keys, err := f.h.KV.List(t.Context(), "factory", "spend/")
		require.NoError(t, err)
		for _, key := range keys {
			value, _, err := f.h.KV.Get(t.Context(), "factory", key)
			require.NoError(t, err)
			raw += string(value)
		}
		return raw
	}
	testutil.Eventually(t, func() bool { return strings.Contains(stored(), `"usd":1.5`) }, flowWait)
	f.waitPage(page, "$1.5 at API rates")
	require.NoError(t, f.user("factory.board-off", map[string]any{"board": b.ID}, nil))

	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", false))
	sessions, err := f.h.KV.List(t.Context(), "agents", "session/")
	require.NoError(t, err)
	require.NotEmpty(t, sessions)
	for _, key := range sessions {
		require.NoError(t, f.h.KV.Delete(t.Context(), "agents", key))
	}
	logs := 0
	require.NoError(t, filepath.WalkDir(f.h.Dirs.State, func(path string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(path) != ".jsonl" {
			return err
		}
		logs++
		return os.Remove(path)
	}))
	require.NotZero(t, logs)
	agentsBefore, factoryBefore := f.events("agents.ready"), f.events("factory.ready")
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "factory", true))
	f.waitMore("agents.ready", agentsBefore)
	f.waitMore("factory.ready", factoryBefore)

	testutil.Eventually(t, func() bool { return strings.Contains(stored(), `"gone":true`) }, flowWait)
	f.waitPage(page, "$1.5 at API rates")
}

func newFlow(t *testing.T) *flow {
	t.Helper()
	return newFlowOn(t, `{"resume":true,"prompt":[]}`)
}

func newFlowOn(t *testing.T, script string, env ...string) *flow {
	t.Helper()
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	path := filepath.Join(t.TempDir(), "script.json")
	require.NoError(t, os.WriteFile(path, []byte(script), 0o600))
	f := &flow{t: t, fakeLog: filepath.Join(t.TempDir(), "fake.jsonl"), seen: map[string]bool{}}
	h := testutil.NewHarness(t, plugin.WithEnv(append([]string{
		"CLUBMATE_AGENTS_COMMAND=" + testutil.BuildBinary(t, "clubmate/plugins/agents/internal/fakeagent"),
		"FAKEAGENT_SCRIPT=" + path,
		"FAKEAGENT_LOG=" + f.fakeLog,
		"CLUBMATE_TEST_MODE=1",
		"CLUBMATE_AGENTS_END_HOLD=0s",
		"CLUBMATE_AGENTS_SLOTS_DEFAULT=off",
	}, env...)...))
	h.Start(t,
		testutil.BuildPluginDir(t, "clubmate/plugins/factory", "plugins/factory/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/agents", "plugins/agents/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/git", "plugins/git/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/memory", "plugins/memory/plugin.json"),
		testutil.BuildPluginDir(t, "clubmate/plugins/triggers", "plugins/triggers/plugin.json"),
	)
	f.h = h
	f.waitMore("agents.ready", 0)
	f.waitMore("factory.ready", 0)
	f.repo = scratchRepo(t)
	p, err := h.Svc.CreateWorkspace(t.Context(), "demo", []string{f.repo})
	require.NoError(t, err)
	f.ws = p.ID
	require.NoError(t, h.Client(t).Call(t.Context(), "ui.subscribe", map[string]string{"workspaceId": f.ws}, nil))
	testutil.Eventually(t, func() bool { return f.user("agents.sessions", map[string]any{}, nil) == nil }, flowWait)
	return f
}

func scratchRepo(t *testing.T) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(repo, "README.md"), []byte("demo\n"), 0o600))
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"commit", "-qm", "init"}} {
		runGitIn(t, repo, args...)
	}
	return repo
}

func runGitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(t, err, string(out))
}

func (f *flow) user(id string, args map[string]any, out any) error {
	return f.h.Client(f.t).Call(f.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": f.ws, "args": args}, out)
}

func (f *flow) as(session, id string, args map[string]any, out any) error {
	return f.h.Client(f.t).Call(f.t.Context(), "command.run", map[string]any{"id": id, "workspaceId": f.ws, "args": args, "agent": true, "caller": session}, out)
}

func (f *flow) events(topic string) int {
	return len(testutil.WaitEvents(f.t, f.h.Bus, topic, func([]bus.Event) bool { return true }))
}

func (f *flow) waitMore(topic string, before int) {
	f.t.Helper()
	testutil.WaitEvents(f.t, f.h.Bus, topic, func(events []bus.Event) bool { return len(events) > before })
}

func (f *flow) rows() []flowRow {
	var rows []flowRow
	require.NoError(f.t, f.user("agents.sessions", map[string]any{}, &rows))
	return rows
}

func (f *flow) outsideSession() string {
	var out struct {
		Session string `json:"session"`
	}
	require.NoError(f.t, f.user("agents.new", map[string]any{"title": "Orchestrator"}, &out))
	require.NotEmpty(f.t, out.Session)
	return out.Session
}

func (f *flow) nextSession(card, step string) flowRow {
	f.t.Helper()
	var got flowRow
	testutil.Eventually(f.t, func() bool {
		for _, r := range f.rows() {
			if r.Card != nil && r.Kind != "card" && r.Card.ID == card && r.Card.Step == step && !f.seen[r.ID] {
				got = r
				return true
			}
		}
		return false
	}, flowWait)
	f.seen[got.ID] = true
	return got
}

func (f *flow) stepDone(session, card, next, notes string) {
	f.t.Helper()
	require.NoError(f.t, f.as(session, "factory.step-done", map[string]any{"card": card, "next": next, "notes": notes}, nil))
}

func (f *flow) cardReply(card string) flowCardReply {
	var reply flowCardReply
	require.NoError(f.t, f.user("factory.card", map[string]any{"card": card}, &reply))
	return reply
}

func (f *flow) waitCard(card string, cond func(flowCard) bool) flowCard {
	f.t.Helper()
	var got flowCard
	testutil.Eventually(f.t, func() bool {
		got = f.cardReply(card).Card
		return cond(got)
	}, flowWait)
	return got
}

func (f *flow) openGate(card string) string {
	f.t.Helper()
	for _, r := range f.cardReply(card).Requests {
		if r.Kind == "gate" && r.Verdict == nil {
			return r.ID
		}
	}
	require.FailNow(f.t, "the card has no open gate")
	return ""
}

func (f *flow) waitOnlyCardNeedsYou(card string) {
	f.t.Helper()
	testutil.Eventually(f.t, func() bool {
		var needs []flowRow
		for _, r := range f.rows() {
			if r.NeedsYou {
				needs = append(needs, r)
			}
		}
		return len(needs) == 1 && needs[0].ID == card && needs[0].Kind == "card" && needs[0].Home == "factory"
	}, flowWait)
}

func (f *flow) commit(worktree, file, text string) {
	f.t.Helper()
	require.NoError(f.t, os.WriteFile(filepath.Join(worktree, file), []byte(text), 0o600))
	runGitIn(f.t, worktree, "add", ".")
	runGitIn(f.t, worktree, "commit", "-qm", "work on "+file)
}

func (f *flow) prompts(text string) int {
	raw, err := os.ReadFile(f.fakeLog)
	if err != nil {
		return 0
	}
	n := 0
	for line := range strings.Lines(string(raw)) {
		var rec struct {
			Method string `json:"method"`
			Params struct {
				Prompt []struct {
					Text string `json:"text"`
				} `json:"prompt"`
			} `json:"params"`
		}
		if json.Unmarshal([]byte(line), &rec) != nil || rec.Method != "session/prompt" {
			continue
		}
		if slices.ContainsFunc(rec.Params.Prompt, func(p struct {
			Text string `json:"text"`
		}) bool {
			return strings.Contains(p.Text, text)
		}) {
			n++
		}
	}
	return n
}

func (f *flow) waitHub(session, text string) {
	f.t.Helper()
	testutil.Eventually(f.t, func() bool {
		var out []struct {
			Text string `json:"text"`
		}
		if f.as(session, "agents.hub-read", map[string]any{"channel": "workspace"}, &out) != nil {
			return false
		}
		return slices.ContainsFunc(out, func(m struct {
			Text string `json:"text"`
		}) bool {
			return strings.Contains(m.Text, text)
		})
	}, flowWait)
}

func (f *flow) cardSessions(card string) []string {
	var out []string
	for _, r := range f.rows() {
		if r.Card != nil && r.Kind != "card" && r.Card.ID == card {
			out = append(out, r.ID)
		}
	}
	return out
}

func (f *flow) sessionsPerStep(card string) map[string]int {
	out := map[string]int{}
	for _, r := range f.rows() {
		if r.Card != nil && r.Kind != "card" && r.Card.ID == card {
			out[r.Card.Step]++
		}
	}
	return out
}

func (f *flow) waitPage(page, text string) {
	f.t.Helper()
	require.NoError(f.t, f.user("factory.reveal", map[string]any{"page": page}, nil))
	f.h.WaitSlotWithin(f.t, f.ws, "factory.view/page/"+page, flowWait, func(n sdui.Node) bool {
		raw, err := json.Marshal(n)
		return err == nil && strings.Contains(string(raw), text)
	})
}

func fromFactory(events []bus.Event) []bus.Event {
	var out []bus.Event
	for _, ev := range events {
		if ev.Source == "plugin:factory" {
			out = append(out, ev)
		}
	}
	return out
}

func routeOf(entries []flowEntry) []string {
	var out []string
	for _, e := range entries {
		switch {
		case e.Kind == "move" && e.Back:
			out = append(out, "move "+e.From+"→"+e.To+" back")
		case e.Kind == "move":
			out = append(out, "move "+e.From+"→"+e.To)
		case e.Kind == "verdict":
			out = append(out, "verdict "+e.Text+" at "+e.Step+" by "+e.By)
		case e.Kind == "mark" && strings.HasPrefix(e.Text, "landed "):
			out = append(out, "mark "+e.Text)
		}
	}
	return out
}
