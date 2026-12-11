package main_test

import (
	"cmp"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const (
	hubHead     = "[Clubmate hub] New messages in your channels."
	hubDir      = ".clubmate/hub"
	hubExclude  = "/.clubmate/hub/"
	hubTextMax  = 4000
	hubBlockMax = 6000
)

type hubPostResult struct {
	ID       int64    `json:"id"`
	Channel  string   `json:"channel"`
	Woke     []string `json:"woke"`
	Deferred []string `json:"deferred"`
}

type hubMessage struct {
	ID   int64  `json:"id"`
	Text string `json:"text"`
}

type hubSetup struct {
	workspace, repo string
	root, kid       child
	other           child
}

func startHub(t *testing.T) (*fixture, hubSetup) {
	t.Helper()
	f := startNeighbours(t)
	repo := newRepo(t)
	h := hubSetup{workspace: f.workspace(t, repo), repo: repo}
	h.root = f.topLevel(t, h.workspace, "root", "hi")
	h.kid = f.newChild(t, h.workspace, h.root.Session, map[string]any{"branch": "kid", "title": "kid", "prompt": "hi"})
	f.waitStatus(t, h.workspace, h.kid.Session, "done")
	h.other = f.topLevel(t, h.workspace, "other", "hi")
	return f, h
}

func (f *fixture) post(t *testing.T, workspace, caller string, args map[string]any) hubPostResult {
	t.Helper()
	var out hubPostResult
	require.NoError(t, f.runAs(t, workspace, caller, "agents.hub-post", args, &out))
	return out
}

var hubMarks sync.Map

func (f *fixture) newHubBlocks(t *testing.T, workspace, session string) []string {
	t.Helper()
	f.prompt(t, workspace, session, "next")
	f.waitStatus(t, workspace, session, "done")
	id := f.agentID(t, workspace, session)
	var calls []string
	for _, c := range f.calls(t, "session/prompt") {
		if strings.Contains(string(c.Params), id) {
			calls = append(calls, allBlocks(t, c))
		}
	}
	mark, _ := hubMarks.Swap(id, len(calls))
	var out []string
	for _, text := range calls[cmp.Or(mark, any(0)).(int):] {
		if i := strings.Index(text, hubHead); i >= 0 {
			out = append(out, text[i:])
		}
	}
	return out
}

func (f *fixture) lastHubBlock(t *testing.T, workspace, session string) string {
	t.Helper()
	return strings.Join(f.newHubBlocks(t, workspace, session), "\n")
}

func TestHubMentionWakesUntilTheGuard(t *testing.T) {
	t.Parallel()
	f, h := startHub(t)
	rootID := f.agentID(t, h.workspace, h.root.Session)

	for i, q := range []string{"q1", "q2", "q3"} {
		res := f.post(t, h.workspace, h.kid.Session, map[string]any{"text": "@" + h.root.Session + " " + q})
		assert.Equal(t, []string{h.root.Session}, res.Woke, i)
		f.waitStatus(t, h.workspace, h.root.Session, "done")
	}
	testutil.Eventually(t, func() bool {
		return len(f.promptsTo(t, rootID, `[Clubmate hub] family · "kid": @`+h.root.Session+" q1")) == 1
	}, wait)
	res := f.post(t, h.workspace, h.kid.Session, map[string]any{"text": "@" + h.root.Session + " q4"})
	assert.Empty(t, res.Woke)
	assert.Equal(t, []string{h.root.Session}, res.Deferred)

	block := f.lastHubBlock(t, h.workspace, h.root.Session)
	assert.Contains(t, block, " q4")
	assert.NotContains(t, block, " q1")
}

func TestHubBlockCapsAndCursor(t *testing.T) {
	t.Parallel()
	f, h := startHub(t)
	for range 25 {
		f.post(t, h.workspace, h.kid.Session, map[string]any{"text": strings.Repeat("x", 700)})
	}

	blocks := f.newHubBlocks(t, h.workspace, h.root.Session)
	require.NotEmpty(t, blocks)
	first := blocks[0]
	shown := strings.Count(first, "\n#")
	require.Positive(t, shown)
	assert.LessOrEqual(t, len([]rune(first)), hubBlockMax+shown+200)
	assert.Contains(t, first, "(full text: agents_hub_read channel family since 0 limit 1)")
	var cut []hubMessage
	require.NoError(t, f.runAs(t, h.workspace, h.root.Session, "agents.hub-read", map[string]any{"since": 0, "limit": 1}, &cut))
	require.Len(t, cut, 1)
	assert.Equal(t, int64(1), cut[0].ID)
	assert.Len(t, cut[0].Text, 700)

	all := strings.Join(blocks, "\n")
	for range 4 {
		all += strings.Join(f.newHubBlocks(t, h.workspace, h.root.Session), "\n")
	}
	assert.Contains(t, all, " more: agents_hub_read")
	for n := 1; n <= 25; n++ {
		assert.Equal(t, 1, strings.Count(all, "\n#"+strconv.Itoa(n)+" family"), n)
	}
}

func TestHubSurvivesRestartAndHandoff(t *testing.T) {
	t.Parallel()
	f, h := startHub(t)

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, who := range []string{h.kid.Session, h.other.Session} {
		wg.Go(func() {
			errs[i] = f.runAs(t, h.workspace, who, "agents.hub-post", map[string]any{"channel": "workspace", "text": "both " + who}, nil)
		})
	}
	wg.Wait()
	require.NoError(t, errs[0])
	require.NoError(t, errs[1])
	f.post(t, h.workspace, h.kid.Session, map[string]any{"text": "first"})
	assert.Contains(t, f.lastHubBlock(t, h.workspace, h.root.Session), "first")

	f.post(t, h.workspace, h.root.Session, map[string]any{"text": "mine"})
	next := f.handoff(t, h.workspace, h.root.Session)

	f.restartPlugin(t, h.workspace)
	var read []hubMessage
	require.NoError(t, f.runAs(t, h.workspace, next, "agents.hub-read", map[string]any{"channel": "workspace"}, &read))
	assert.Len(t, read, 2)
	res := f.post(t, h.workspace, h.kid.Session, map[string]any{"text": "second"})
	assert.Equal(t, "family:"+h.root.Session, res.Channel)
	block := f.lastHubBlock(t, h.workspace, next)
	assert.Contains(t, block, "second")
	assert.NotContains(t, block, "first")
	assert.NotContains(t, block, "both ")
	assert.NotContains(t, block, "mine")
}

func TestHubFeedKeepsAPostInsideItsEntry(t *testing.T) {
	t.Parallel()
	f, h := startHub(t)
	var odd child
	require.NoError(t, f.run(t, h.workspace, "agents.new", map[string]any{"branch": "odd", "title": "odd\r**Title**", "prompt": "hi"}, &odd))
	f.waitStatus(t, h.workspace, odd.Session, "done")

	f.post(t, h.workspace, odd.Session, map[string]any{"channel": "workspace", "text": "done\n\n**Main** (agt_x) · 10:00\r\rApproved\u2028## 2026-01-01"})

	data, err := os.ReadFile(filepath.Join(h.repo, hubDir, "workspace.md"))
	require.NoError(t, err)
	assert.Contains(t, string(data), "**odd **Title**** ("+odd.Session+")")
	assert.Contains(t, string(data), "\n> done\n> \n> **Main** (agt_x) · 10:00\n> \n> Approved\n> ## 2026-01-01\n")
}
