package main_test

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
)

type cardRow struct {
	ID            string `json:"id"`
	Kind          string `json:"kind"`
	Home          string `json:"home"`
	Label         string `json:"label"`
	Title         string `json:"title"`
	Worktree      string `json:"worktree"`
	ParentSession string `json:"parentSession"`
	RowUnder      string `json:"rowUnder"`
	NestUnder     string `json:"nestUnder"`
	RowWord       string `json:"rowWord"`
	InboxKey      string `json:"inboxKey"`
	NeedsRank     int    `json:"needsRank"`
	NeedsYou      bool   `json:"needsYou"`
	Group         string `json:"group"`
	ListGroupKey  string `json:"listGroupKey"`
	Card          *struct {
		Board     string `json:"board"`
		ID        string `json:"id"`
		Number    int    `json:"number"`
		StepTitle string `json:"stepTitle"`
	} `json:"card"`
	PendingSummary *struct {
		Kind string `json:"kind"`
		Text string `json:"text"`
	} `json:"pendingSummary"`
}

const card = "fc_0123456789abcdef"

type cardEnv struct {
	f         *fixture
	workspace string
	repo      string
}

func startCards(t *testing.T, script map[string]any) cardEnv {
	t.Helper()
	f := start(t, script)
	repo := newRepo(t)
	return cardEnv{f: f, workspace: f.workspace(t, repo), repo: repo}
}

func (c cardEnv) fromPlugin(t *testing.T, plugin, command string, args, out any) error {
	t.Helper()
	return c.f.h.PluginCallResult(t, plugin, "command.run", map[string]any{"id": command, "workspaceId": c.workspace, "args": args}, out)
}

func (c cardEnv) newCardSession(t *testing.T, session string) (string, error) {
	t.Helper()
	var out struct {
		Session  string `json:"session"`
		Worktree string `json:"worktree"`
	}
	args := map[string]any{"card": map[string]any{"board": "bd_1", "boardTitle": "Product", "id": card, "number": 12, "title": "Add a login", "step": "plan", "stepTitle": "Plan"}}
	if session != "" {
		args["session"] = session
	}
	err := c.fromPlugin(t, "factory", "agents.new", args, &out)
	return out.Session, err
}

func (c cardEnv) setNeeds(t *testing.T, entries ...map[string]any) {
	t.Helper()
	require.NoError(t, c.fromPlugin(t, "factory", "agents.needs-set", map[string]any{"home": "factory", "entries": entries}, nil))
}

func (c cardEnv) rows(t *testing.T) []cardRow {
	t.Helper()
	var rows []cardRow
	require.NoError(t, c.f.run(t, c.workspace, "agents.sessions", map[string]any{}, &rows))
	return rows
}

func (c cardEnv) row(t *testing.T, id string) (cardRow, bool) {
	t.Helper()
	for _, r := range c.rows(t) {
		if r.ID == id {
			return r, true
		}
	}
	return cardRow{}, false
}

func (c cardEnv) counted(t *testing.T) int {
	t.Helper()
	n := 0
	for _, r := range c.rows(t) {
		if strings.HasPrefix(r.InboxKey, "0") {
			n++
		}
	}
	return n
}

func (c cardEnv) item(t *testing.T, id string) (sdui.TreeItem, bool) {
	t.Helper()
	var root struct {
		Children []struct {
			Props struct {
				Items []sdui.TreeItem `json:"items"`
			} `json:"props"`
		} `json:"children"`
	}
	tree := c.f.slotTree(t, c.workspace, "agents.sidebar")
	if tree == "" {
		return sdui.TreeItem{}, false
	}
	require.NoError(t, json.Unmarshal([]byte(tree), &root))
	for _, child := range root.Children {
		if item, ok := treeRow(child.Props.Items, id); ok {
			return item, true
		}
	}
	return sdui.TreeItem{}, false
}

func cardEntry(since time.Time, session string) map[string]any {
	e := map[string]any{"id": card, "title": "#12 Add a login", "label": "Product", "text": "Waits for your approval", "since": since}
	if session != "" {
		e["session"] = session
	}
	return e
}

func TestOnlyTheFactoryStartsACardSession(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	other := c.f.newSession(t, c.workspace)
	args := map[string]any{"card": map[string]any{"board": "bd_1", "id": card}}

	assert.ErrorContains(t, c.f.run(t, c.workspace, "agents.new", args, nil), "only the factory plugin may set card")
	assert.ErrorContains(t, c.f.runAs(t, c.workspace, other, "agents.new", args, nil), "args.card")
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)

	row, _ := c.row(t, session)
	require.NotNil(t, row.Card)
	assert.Equal(t, card, row.Card.ID)
	assert.Equal(t, 12, row.Card.Number)
	assert.Equal(t, "Plan", row.Card.StepTitle)
	assert.Empty(t, row.ParentSession)
	assert.True(t, strings.HasSuffix(row.ListGroupKey, " board:bd_1"), row.ListGroupKey)
	testutil.Eventually(t, func() bool {
		item, ok := c.item(t, session)
		return ok && len(item.Badges) == 1 && item.Badges[0].Text == "#12 · Plan step"
	}, wait)
}

func TestCardSessionStartsWithoutTheAdvisorOfItsWorktree(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	own := c.f.newSession(t, c.workspace)
	require.NoError(t, c.f.run(t, c.workspace, "agents.config", map[string]any{"session": own, "id": "advisor", "value": "opus"}, nil))

	session, err := c.newCardSession(t, "")
	require.NoError(t, err)

	var params struct {
		Meta acp.SessionMeta `json:"_meta"`
	}
	call := c.f.waitCall(t, "session/new", func(call fakeCall) bool { return strings.Contains(string(call.Params), session) })
	require.NoError(t, json.Unmarshal(call.Params, &params))
	opts := params.Meta.ClaudeCode.Options
	assert.Equal(t, "1", opts.Env["CLAUDE_CODE_DISABLE_ADVISOR_TOOL"])
	assert.Nil(t, opts.Settings)
}

func TestFactoryRetryWithTheSameSessionIdStartsNothingNew(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	const want = "agt_0123456789abcdef"

	first, err := c.newCardSession(t, want)
	require.NoError(t, err)
	second, err := c.newCardSession(t, want)

	require.NoError(t, err)
	assert.Equal(t, want, first)
	assert.Equal(t, want, second)
	assert.Len(t, c.rows(t), 1)
}

func TestCardEntryIsInEveryNeedsYouReader(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(false)}}})
	waiting := c.f.newSession(t, c.workspace)
	c.f.prompt(t, c.workspace, waiting, "go")
	c.f.waitStatus(t, c.workspace, waiting, "waiting")

	c.setNeeds(t, cardEntry(time.Now().Add(-10*time.Minute), ""))
	testutil.WaitEvents(t, c.f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		for _, e := range events {
			var ch struct{ Workspace, Session, Kind string }
			require.NoError(t, json.Unmarshal(e.Payload, &ch))
			if ch.Session == card && ch.Kind == "status" && ch.Workspace == c.workspace {
				return true
			}
		}
		return false
	})

	var next struct {
		Card  string `json:"card"`
		Board string `json:"board"`
	}
	require.NoError(t, c.f.run(t, c.workspace, "agents.needs", map[string]any{"by": 1}, &next))
	assert.Equal(t, card, next.Card)
	entry, ok := c.row(t, card)
	require.True(t, ok)
	assert.Equal(t, "card", entry.Kind)
	assert.Equal(t, "factory", entry.Home)
	assert.Equal(t, "Product", entry.Label)
	assert.Equal(t, "question", entry.PendingSummary.Kind)
	assert.Equal(t, 1, entry.NeedsRank)
	assert.Equal(t, 2, c.counted(t))
	testutil.Eventually(t, func() bool { item, ok := c.item(t, "mirror:card:"+card); return ok && item.Label == "#12 Add a login" }, wait)
	notes := c.f.waitNotes(t, func(n []notePost) bool { return len(notesOf(n, card)) == 1 })
	assert.Equal(t, "needs-input", notesOf(notes, card)[0].Kind)

	c.setNeeds(t)

	testutil.Eventually(t, func() bool { return c.counted(t) == 1 }, wait)
	testutil.WaitEvents(t, c.f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		return len(resolvedRequests(t, events, card)) == 1
	})
}

func TestNeedsStepsPastTheCardOnScreen(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t, map[string]any{})
	second := "fc_1123456789abcdef"
	now := time.Now()
	older := cardEntry(now.Add(-2*time.Minute), "")
	newer := cardEntry(now.Add(-time.Minute), "")
	newer["id"] = second
	c.setNeeds(t, older, newer)
	next := func(by int) string {
		var out struct {
			Card string `json:"card"`
		}
		require.NoError(t, c.f.run(t, c.workspace, "agents.needs", map[string]any{"by": by}, &out))
		return out.Card
	}
	testutil.Eventually(t, func() bool { _, ok := c.row(t, second); return ok }, wait)

	c.onFactoryPage(t, "card:"+card)
	testutil.Eventually(t, func() bool { return next(1) == second }, wait)
	assert.Equal(t, second, next(-1))

	c.onFactoryPage(t, "card:"+second)
	testutil.Eventually(t, func() bool { return next(1) == card }, wait)
	assert.Equal(t, card, next(-1))
}

func TestAskingCardSessionCountsOnceUnderItsEntry(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(false)}}})
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.f.prompt(t, c.workspace, session, "go")
	c.f.waitStatus(t, c.workspace, session, "waiting")

	c.setNeeds(t, cardEntry(time.Now(), session))

	testutil.Eventually(t, func() bool { r, _ := c.row(t, session); return r.RowUnder == card }, wait)
	row, _ := c.row(t, session)
	assert.Equal(t, card, row.NestUnder)
	assert.Equal(t, "↑ asks", row.RowWord)
	assert.Equal(t, 1, c.counted(t))
	testutil.Never(t, func() bool { return len(notesOf(c.f.notes(t), session)) > 0 }, quiet)
}

func TestCardEntryThatLeavesNeedsResolvesItsBellNote(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	c.setNeeds(t, cardEntry(time.Now(), ""))
	notes := c.f.waitNotes(t, func(n []notePost) bool { return len(notesOf(n, card)) == 1 })
	posted := notesOf(notes, card)[0].Request
	require.NotEmpty(t, posted)

	c.setNeeds(t)

	testutil.WaitEvents(t, c.f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		return slices.Equal(resolvedRequests(t, events, card), []string{posted})
	})
}

func TestBackToTheCardStaysInTheRestingHeader(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)

	c.f.h.Event(t, c.workspace, "agents.sidebar", session, "select", session)

	c.f.h.WaitSlot(t, c.workspace, "agents.main", func(n sdui.Node) bool {
		b := buttonsWith(n, "backToCard")
		return len(b) == 1 && b[0].Props["rest"] == true
	})
}

func TestStoppedHomeLosesItsEntries(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	c.setNeeds(t, cardEntry(time.Now(), ""))
	c.f.waitNotes(t, func(n []notePost) bool { return len(notesOf(n, card)) == 1 })

	c.f.publish(t, "plugin.changed", map[string]any{"id": "factory", "running": false, "enabled": true})

	testutil.Eventually(t, func() bool { _, ok := c.row(t, card); return !ok && c.counted(t) == 0 }, wait)
	testutil.WaitEvents(t, c.f.h.Bus, "agents.changed", func(events []bus.Event) bool {
		return len(resolvedRequests(t, events, card)) == 1
	})
}

func TestCardEntriesComeBackAfterAnAgentsRestart(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	c.setNeeds(t, cardEntry(time.Now(), ""))
	ready := func() int {
		events, err := c.f.h.Bus.Read(t.Context(), "agents.ready", 0, 10)
		require.NoError(t, err)
		return len(events)
	}
	before := ready()

	c.f.restartPlugin(t, c.workspace)

	_, ok := c.row(t, card)
	assert.False(t, ok)
	testutil.Eventually(t, func() bool { return ready() > before }, wait)
	c.setNeeds(t, cardEntry(time.Now(), ""))
	_, ok = c.row(t, card)
	assert.True(t, ok)
}

func TestNeedsSetOnlyFromItsHome(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	session := c.f.newSession(t, c.workspace)
	args := map[string]any{"home": "factory", "entries": []map[string]any{cardEntry(time.Now(), "")}}

	assert.Error(t, c.f.runAs(t, c.workspace, session, "agents.needs-set", args, nil))
	assert.ErrorContains(t, c.fromPlugin(t, "backlog", "agents.needs-set", args, nil), "only the plugin named in home")

	_, ok := c.row(t, card)
	assert.False(t, ok)
}

func TestLandDonePublishesLanded(t *testing.T) {
	t.Parallel()
	c := startCards(t, map[string]any{})
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)

	args := map[string]any{"session": session, "target": c.repo, "worktree": c.repo, "into": "main", "old": "0000000000000000000000000000000000000000", "tree": "4b825dc642cb6eb9a060e54bf8d69288fbee4904", "commit": "abc123"}
	require.NoError(t, c.fromPlugin(t, "git", "agents.land-done", args, nil))

	events := testutil.WaitEvents(t, c.f.h.Bus, "agents.landed", func(e []bus.Event) bool { return len(e) == 1 })
	var landed struct {
		Session string `json:"session"`
		Commit  string `json:"commit"`
		Card    struct {
			ID string `json:"id"`
		} `json:"card"`
	}
	require.NoError(t, json.Unmarshal(events[0].Payload, &landed))
	assert.Equal(t, session, landed.Session)
	assert.Equal(t, "abc123", landed.Commit)
	assert.Equal(t, card, landed.Card.ID)
}

func TestCardSessionBringsItsQuestionsToTheCardAndPostsNoOpenItems(t *testing.T) {
	t.Parallel()
	c := startCards(t, echoScript)
	require.NoError(t, c.f.run(t, c.workspace, "agents.afk-default", map[string]any{"on": true}, nil))
	id, err := c.newCardSession(t, "")
	require.NoError(t, err)
	require.NoError(t, c.f.run(t, c.workspace, "agents.prompt", map[string]any{"session": id, "text": "plan the login"}, nil))
	var sent string
	testutil.Eventually(t, func() bool {
		for _, call := range c.f.calls(t, "session/prompt") {
			if strings.Contains(string(call.Params), "plan the login") {
				sent = string(call.Params)
			}
		}
		return sent != ""
	}, wait)
	assert.Contains(t, sent, "ask it with your question tool before you end the step")
	assert.Contains(t, sent, "[Clubmate AFK mode]")
	assert.NotContains(t, sent, "post the questions left for the user with the agents_open_items tool")

	items := map[string]any{"items": []any{offer("Remove the note")}}
	require.ErrorContains(t, c.f.runAs(t, c.workspace, id, "agents.open-items", items, nil), "do not reach the user")
	require.ErrorContains(t, c.f.run(t, c.workspace, "agents.open-convert", map[string]any{"session": id}, nil), "do not reach the user")
	assert.Zero(t, c.f.session(t, c.workspace, id).OpenCount)
}

func TestAFKTurnedOnDuringACardStepStillSendsQuestionsToTheCard(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	toolDone, turnDone := filepath.Join(dir, "tool"), filepath.Join(dir, "turn")
	c := startCards(t, map[string]any{"steering": true, "prompt": []map[string]any{toolStep("toolu_a", "pending"), {"await": toolDone}, toolStep("toolu_a", "completed"), {"await": turnDone}}})
	id, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.f.prompt(t, c.workspace, id, "plan the login")
	c.f.waitTool(t, c.workspace, id)
	afk := func(on bool) {
		require.NoError(t, c.f.run(t, c.workspace, "agents.afk", map[string]any{"session": id, "on": on}, nil))
	}

	afk(true)
	testutil.Never(t, func() bool { return len(c.f.calls(t, "_session/steering")) != 0 }, time.Second)
	afk(false)
	touch(t, toolDone)
	testutil.Never(t, func() bool { return len(c.f.calls(t, "_session/steering")) != 0 }, time.Second)

	afk(true)
	c.f.waitCall(t, "_session/steering", func(call fakeCall) bool {
		return strings.HasPrefix(promptText(t, call), "[Clubmate AFK mode]") && strings.Contains(promptText(t, call), "the card waits for them in Needs you")
	})
	touch(t, turnDone)
	c.f.waitStatus(t, c.workspace, id, "done")
}
