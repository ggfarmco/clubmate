package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/docrender"
)

const askFixturePath = "../../client/ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures/askdoc-state.json"

func prDoc() docrender.AskDoc {
	return docrender.AskDoc{
		Title: "PR #212 · Retry on 429",
		Blocks: []docrender.AskBlock{
			{ID: "h1", Kind: "heading", Quote: "What the PR does"},
			{ID: "b4", Kind: "excerpt", Label: "sync/client.go:40"},
			{ID: "b5", Kind: "figure", Label: "Figure 1"},
			{ID: "b7", Kind: "question"},
			{ID: "b10", Kind: "remark", Quote: "The author skipped the changelog and that is fine for now."},
			{ID: "b12", Kind: "question"},
			{ID: "b13", Kind: "question"},
			{ID: "b14", Kind: "p", Quote: "0.8 polls less often"},
			{ID: "b15", Kind: "figure", Label: "Figure 2"},
			{ID: "b16", Kind: "question"},
			{ID: "b17", Kind: "question"},
		},
		Questions: []docrender.AskQuestion{
			{ID: "approve", Number: 1, Header: "Approve", Text: "Approve #212?", Kind: askSingle, About: "f1", Block: "b7", Options: []docrender.AskOption{
				{Label: "Approve and merge", Description: "Squash-merge once these answers are in", Recommended: true},
				{Label: "Request changes", Description: "Send mira-o your comments and the cap"},
				{Label: "Close", Description: "Out of scope, as #180 was"},
			}},
			{ID: "backoff", Number: 2, Header: "Backoff cap", Text: "The wait has no ceiling. Cap it?", Kind: askSingle, Block: "b12", Options: []docrender.AskOption{
				{Label: "Cap at 30 s", Description: "A longer Retry-After fails the sync", Recommended: true},
				{Label: "No cap", Description: "As the PR does it"},
			}},
			{ID: "changelog", Number: 3, Header: "Changelog", Text: "Which changelog section?", Kind: askSingle, Block: "b13", Options: []docrender.AskOption{
				{Label: "Fixed", Description: "It is a bug fix", Recommended: true},
				{Label: "Changed", Description: "It changes the default"},
			}},
			{ID: "backport", Number: 4, Header: "Backport", Text: "Which lines get #212?", Kind: askMulti, About: "f2", Block: "b16", Options: []docrender.AskOption{
				{Label: "0.9.4", Description: "Thursday's release", Recommended: true},
				{Label: "0.8 LTS", Description: "For users who stay on 0.8"},
			}},
			{ID: "release-note", Number: 5, Header: "Release note", Text: "One sentence for the release notes.", Kind: askFree, Block: "b17"},
		},
		Figures: []docrender.AskFigure{
			{ID: "f1", Number: 1, Label: "Figure 1", Kind: "diagram", Block: "b5"},
			{ID: "f2", Number: 2, Label: "Figure 2", Kind: "chart", Block: "b15"},
		},
		Excerpts: []docrender.AskExcerpt{{ID: "x1", Block: "b4", Path: "sync/client.go", Ref: "HEAD", Commit: "3f9c2e1aa0", From: 40, To: 62}},
	}
}

func prState() *askDocState {
	d := &askDocState{Request: "ask-3", Title: "PR #212 · Retry on 429", Doc: prDoc(), At: time.Date(2026, 12, 1, 9, 14, 0, 0, time.Local), State: askWaiting, Rev: 1, Answers: map[string]askAnswer{}}
	for _, ev := range []askEvent{
		{Op: opPick, Q: "approve", Value: "1"},
		{Op: opOther, Q: "backoff", Text: "Cap at 30 s, but keep the jitter"},
		{Op: opPick, Q: "changelog", Value: "1"},
		{Op: opNote, Q: "backport", Text: "these two, but 0.8 needs its own PR"},
		{Op: opComment, B: "b4", Text: "time.Sleep ignores ctx: a cancelled sync sleeps through the wait."},
		{Op: opComment, B: "b15", Text: "0.8 polls 7 times less often, so its low count says little."},
		{Op: opComment, B: "b10", Text: "Yes, add it after the merge, under Fixed."},
	} {
		if err := d.change(ev); err != nil {
			panic(err)
		}
	}
	return d
}

func shapeOf(v any, path string, out map[string]bool) {
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			p := path + "." + k
			if path == "$.blocks" || path == "$.figures" || path == "$.excerpts" {
				p = path + ".*"
			}
			shapeOf(child, p, out)
		}
	case []any:
		for _, child := range x {
			shapeOf(child, path+"[]", out)
		}
		out[path+"[]"] = true
	default:
		out[path] = true
	}
}

func shapeKeys(t *testing.T, raw []byte) map[string]bool {
	t.Helper()
	var v any
	require.NoError(t, json.Unmarshal(raw, &v))
	out := map[string]bool{}
	shapeOf(v, "$", out)
	return out
}

func TestAskStateHasTheFixtureKeys(t *testing.T) {
	t.Parallel()
	want, err := os.ReadFile(askFixturePath)
	require.NoError(t, err)
	c := askViewCtx{
		Asides: []askAside{
			{ID: "agt_aside1", State: asideOpen, Anchor: asideAnchor{AskDoc: "ask-3", AskQ: "backport", Option: "0.8 LTS"}},
			{ID: "agt_aside2", State: asideSent, Anchor: asideAnchor{AskDoc: "ask-3", Block: "b14"}},
		},
	}
	got, err := json.Marshal(askStateOf(prState(), c))
	require.NoError(t, err)

	wantKeys, gotKeys := shapeKeys(t, want), shapeKeys(t, got)

	for k := range wantKeys {
		assert.True(t, gotKeys[k], "missing key %s", k)
	}
	for k := range gotKeys {
		assert.True(t, wantKeys[k], "extra key %s", k)
	}
}

func TestAskRefusesWhatDoesNotFit(t *testing.T) {
	t.Parallel()
	d := &askDocState{Doc: prDoc(), State: askWaiting, Answers: map[string]askAnswer{}}

	assert.ErrorIs(t, d.change(askEvent{Op: opText, Q: "approve", Text: "x"}), errAskKind)
	assert.ErrorIs(t, d.change(askEvent{Op: opNone, Q: "approve"}), errAskKind)
	assert.ErrorIs(t, d.change(askEvent{Op: opPick, Q: "approve", Value: "9"}), errAskOption)
	assert.ErrorIs(t, d.change(askEvent{Op: opComment, B: "b7", Text: "x"}), errAskBlock)
	assert.ErrorIs(t, d.change(askEvent{Op: opPick, Q: "nope", Value: "1"}), errAskQuestion)
	d.State = askAnswered
	assert.ErrorIs(t, d.change(askEvent{Op: opPick, Q: "approve", Value: "1"}), errAskClosed)
}

func TestAskReplayRestoresAnswersAndCloses(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	s := newSession(record{ID: "agt_1", Workspace: "w", Status: statusDone}, newEventLog(path), true, func(string, bool) {})
	s.mu.Lock()
	s.recordLocked(s.actor(), kindAskDoc, askDocPayload{Request: "ask-1", Title: "PR", Doc: prDoc()})
	s.recordLocked(actorUser, kindAskPicked, askPicked{Request: "ask-1", Event: askEvent{Op: opPick, Q: "approve", Value: "2"}})
	s.mu.Unlock()
	s.log.close()

	again := newSession(record{ID: "agt_1", Workspace: "w", Status: statusDone}, newEventLog(path), false, func(string, bool) {})
	d, err := again.askSnapshot("ask-1")

	require.NoError(t, err)
	assert.Equal(t, []string{"2"}, d.Answers["approve"].Picks)
	assert.Equal(t, []string{"ask-1"}, again.snapshot().AskDocs)
	assert.Equal(t, "5 questions", again.snapshot().AskDocLine)
	assert.True(t, again.snapshot().askDocWaits())

	again.mu.Lock()
	again.recordLocked(actorUser, kindAskClosed, askClosed{Request: "ask-1", State: askDismissed, Reason: "no"})
	again.mu.Unlock()
	assert.Empty(t, again.snapshot().AskDocs)
	assert.False(t, again.snapshot().askDocWaits())

	again.mu.Lock()
	again.recordLocked(actorUser, kindAskClosed, askClosed{Request: "ask-1", State: askWaiting})
	again.mu.Unlock()
	assert.Equal(t, []string{"ask-1"}, again.snapshot().AskDocs)

	again.mu.Lock()
	again.recordLocked(actorUser, kindAskClosed, askClosed{Request: "ask-1", State: askAnswered, Prompt: "p"})
	again.recordLocked(actorUser, kindAskClosed, askClosed{Request: "ask-1", State: askCancelled})
	again.mu.Unlock()
	d, err = again.askSnapshot("ask-1")
	require.NoError(t, err)
	assert.Equal(t, askCancelled, d.State)
	assert.Empty(t, again.snapshot().AskDocs)
}

func TestAskRefCacheDropsExpiredEntriesOnWrite(t *testing.T) {
	t.Parallel()
	c := &askRefCache{
		at: map[string]time.Time{"old": time.Now().Add(-2 * askRefTTL)},
		by: map[string]string{"old": "abc"},
	}

	c.resolve(t.Context(), t.TempDir(), "HEAD")

	assert.NotContains(t, c.at, "old")
	assert.NotContains(t, c.by, "old")
	assert.Len(t, c.at, 1)
}

func TestAskExcerptReaderStopsWithItsContext(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	_, err := askExcerptReader(ctx, unitRepo(t))("a.go", "HEAD", 1, 1)

	assert.ErrorIs(t, err, context.Canceled)
}

func TestAskHandOverFillsOnlyOpenQuestionsOfTheNewerDoc(t *testing.T) {
	from := prState()
	into := &askDocState{Request: "ask-4", Doc: prDoc(), State: askWaiting, Rev: 1, Answers: map[string]askAnswer{}}
	require.NoError(t, into.change(askEvent{Op: opPick, Q: "approve", Value: "2"}))

	for _, ev := range carryAsk([]*askDocState{from}, into.Doc).events(into) {
		require.NoError(t, into.change(ev))
	}

	assert.Equal(t, []string{"2"}, into.Answers["approve"].Picks)
	for _, q := range []string{"backoff", "changelog", "backport"} {
		assert.Equal(t, from.Answers[q], into.Answers[q], q)
	}
	assert.Equal(t, from.liveComments(), into.liveComments())
}

func TestAskAllowedFollowsLinksAndKeepsFilesNotWrittenYet(t *testing.T) {
	worktree, outside := t.TempDir(), t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(outside, "secret.html"), []byte("<p>x</p>"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(worktree, "board.html"), []byte("<p>x</p>"), 0o600))
	require.NoError(t, os.Symlink(filepath.Join(outside, "secret.html"), filepath.Join(worktree, "link.html")))

	require.NoError(t, os.Symlink(filepath.Join(outside, "gone.html"), filepath.Join(worktree, "dangling.html")))
	allowed := askAllowed(askRealRoots(nil, worktree))

	assert.True(t, allowed(filepath.Join(worktree, "board.html")))
	assert.True(t, allowed(filepath.Join(worktree, "later", "notes.html")))
	assert.False(t, allowed(filepath.Join(worktree, "link.html")))
	assert.False(t, allowed(filepath.Join(worktree, "dangling.html")))
}

func TestAskRearmLeavesAtLeastTwoSeconds(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 44, 0, 0, time.UTC)

	assert.Equal(t, now.Add(2*time.Second), askRearmAt(now.Add(-time.Minute), now))
	assert.Equal(t, now.Add(4*time.Second), askRearmAt(now.Add(4*time.Second), now))
}
