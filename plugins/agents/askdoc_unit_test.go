package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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

func TestAskFooterCountsWhatIsLeftWithoutNames(t *testing.T) {
	t.Parallel()
	f := askStateOf(prState(), askViewCtx{}).Footer
	require.NotNil(t, f)
	assert.Equal(t, "2 left", f.Left)
	assert.Equal(t, "↑ 2 left", f.LeftUrgent)
}

func TestAskChangeFooterSaysClaudeHasTheFirstAnswersAndSendsAfterTheTurn(t *testing.T) {
	t.Parallel()
	base := prState()
	copied := base.clone()
	copied.ChangeOf, copied.Base = base.Request, base.Request
	require.NoError(t, copied.change(askEvent{Op: opPick, Q: "backport", Value: "1"}))
	require.NoError(t, copied.change(askEvent{Op: opText, Q: "release-note", Text: "Retries."}))

	f := askStateOf(copied, askViewCtx{Base: base, MidTurn: true}).Footer

	assert.Equal(t, []string{"Claude already has your first answers", "Claude is mid-turn: sends after it", "Sends after Claude's turn"}, []string{f.Comments, f.Left, f.Short})
}

func TestAskPromptCarriesEveryAnswerWithIds(t *testing.T) {
	t.Parallel()
	d := prState()
	require.NoError(t, d.change(askEvent{Op: opPick, Q: "backport", Value: "1"}))
	require.NoError(t, d.change(askEvent{Op: opPick, Q: "backport", Value: "2"}))
	require.NoError(t, d.change(askEvent{Op: opText, Q: "release-note", Text: "Sync retries on 429 with backoff, capped at 30 s."}))
	require.NoError(t, d.change(askEvent{Op: opDocNote, Text: "Merge only after mira-o confirms the 30 s cap on the PR."}))
	require.NoError(t, d.change(askEvent{Op: opMermaidError, Fig: "f1", Message: "Parse error on line 3"}))

	got := askAnswerPrompt(d)

	assert.Equal(t, strings.Join([]string{
		`[Clubmate] Answers to "PR #212 · Retry on 429" (ask-3):`,
		`- approve: Approve and merge`,
		`- backoff: Other: "Cap at 30 s, but keep the jitter"`,
		`- changelog: Fixed`,
		`- backport: 0.9.4, 0.8 LTS`,
		`  note: "these two, but 0.8 needs its own PR"`,
		`- release-note: "Sync retries on 429 with backoff, capped at 30 s."`,
		`Comments:`,
		`- c1 on b4 (sync/client.go:40): "time.Sleep ignores ctx: a cancelled sync sleeps through the wait."`,
		`- c2 on b15 (Figure 2): "0.8 polls 7 times less often, so its low count says little."`,
		`- c3 reply to b10 (Claude's note "The author skipped the changelog and tha…"): "Yes, add it after the merge, under Fixed."`,
		`Diagram errors:`,
		`- f1 (Figure 1): Parse error on line 3`,
		`Note for the doc: "Merge only after mira-o confirms the 30 s cap on the PR."`,
	}, "\n"), got)
}

func TestAskPromptNamesNoneAndSkipped(t *testing.T) {
	t.Parallel()
	d := prState()
	require.NoError(t, d.change(askEvent{Op: opNone, Q: "backport"}))
	require.NoError(t, d.change(askEvent{Op: opSkipRest}))

	got := askAnswerPrompt(d)

	assert.Contains(t, got, "- backport: none of these (empty list)")
	assert.Contains(t, got, "- release-note: skipped, you decide")
}

func TestAskDismissPromptNamesTheReason(t *testing.T) {
	t.Parallel()

	got := askDismissPrompt(prState(), "wrong direction")

	assert.Equal(t, `[Clubmate] The user dismissed your ask doc "PR #212 · Retry on 429" (ask-3) and sent no answers. Reason: "wrong direction"`, got)
}

func TestAskAnswerRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		events []askEvent
		check  func(t *testing.T, d *askDocState)
	}{
		{"single pick replaces Other", []askEvent{{Op: opOther, Q: "approve", Text: "later"}, {Op: opPick, Q: "approve", Value: "2"}}, func(t *testing.T, d *askDocState) {
			assert.Equal(t, askAnswer{Picks: []string{"2"}}, d.Answers["approve"])
		}},
		{"single Other replaces the pick", []askEvent{{Op: opPick, Q: "approve", Value: "2"}, {Op: opOther, Q: "approve", Text: "later"}}, func(t *testing.T, d *askDocState) {
			assert.Equal(t, askAnswer{Other: "later"}, d.Answers["approve"])
		}},
		{"multi toggles", []askEvent{{Op: opPick, Q: "backport", Value: "1"}, {Op: opPick, Q: "backport", Value: "2"}, {Op: opPick, Q: "backport", Value: "1"}}, func(t *testing.T, d *askDocState) {
			assert.Equal(t, []string{"2"}, d.Answers["backport"].Picks)
		}},
		{"None clears the picks and a pick clears None", []askEvent{{Op: opPick, Q: "backport", Value: "1"}, {Op: opNone, Q: "backport"}, {Op: opPick, Q: "backport", Value: "2"}}, func(t *testing.T, d *askDocState) {
			assert.Equal(t, askAnswer{Picks: []string{"2"}}, d.Answers["backport"])
		}},
		{"skip the rest then a pick answers", []askEvent{{Op: opSkipRest}, {Op: opPick, Q: "approve", Value: "1"}}, func(t *testing.T, d *askDocState) {
			assert.True(t, d.answered(d.Doc.Questions[0]))
			assert.True(t, d.skipped(d.Doc.Questions[1]))
		}},
		{"an added text goes under the comment after a blank line", []askEvent{{Op: opComment, B: "b14", Text: "first"}, {Op: opComment, B: "b14", Text: "second", Add: true}}, func(t *testing.T, d *askDocState) {
			assert.Equal(t, "first\n\nsecond", d.Comments[0].Text)
		}},
		{"an empty text deletes the comment", []askEvent{{Op: opComment, B: "b14", Text: "first"}, {Op: opComment, B: "b14"}}, func(t *testing.T, d *askDocState) {
			assert.Empty(t, d.liveComments())
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := &askDocState{Doc: prDoc(), State: askWaiting, Answers: map[string]askAnswer{}}
			for _, ev := range tt.events {
				require.NoError(t, d.change(ev))
			}
			tt.check(t, d)
		})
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

func TestAskExcerptIsStaleOnlyWhileTheRefMoved(t *testing.T) {
	t.Parallel()
	d := prState()
	moved := askViewCtx{Stale: map[string]string{"x1": "9a8b7c6d5e"}}
	same := askViewCtx{Stale: map[string]string{"x1": "3f9c2e1aa0"}}

	assert.Equal(t, "PR updated since 3f9c2e1", *askStateOf(d, moved).Excerpts["x1"].Stale)
	assert.Nil(t, askStateOf(d, same).Excerpts["x1"].Stale)
}

func TestAskCardChainFiresOncePerTurnOnTheSecondCard(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1", Workspace: "w"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	card := func(id string, turn int) *entry {
		return &entry{Kind: entryElicitation, ID: id, Turn: turn, Elicitation: &elicitation{}}
	}
	s.turn = 4
	s.entries = []*entry{card("a", 4)}
	assert.False(t, s.cardChain())

	s.entries = append(s.entries, card("b", 4))
	assert.True(t, s.cardChain())
	assert.False(t, s.cardChain())

	s.turn, s.entries = 5, []*entry{card("c", 4), card("d", 5)}
	assert.True(t, s.cardChain())
}

func TestAskGitMissingMapsOnlyNotFound(t *testing.T) {
	notFound := exec.Command("sh", "-c", "exit 128").Run()
	other := exec.Command("sh", "-c", "exit 1").Run()

	assert.Equal(t, errAskNoFile, askGitMissing(notFound, errAskNoFile))
	assert.Equal(t, other, askGitMissing(other, errAskNoFile))
	assert.Equal(t, context.DeadlineExceeded, askGitMissing(context.DeadlineExceeded, errAskNoCommit))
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

func commitFile(t *testing.T, repo, content string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(repo, "a.go"), []byte(content), 0o600))
	for _, args := range [][]string{{"add", "."}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", content}} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		require.NoError(t, err, string(out))
	}
}

func TestAskExcerptReaderResolvesARefOncePerParse(t *testing.T) {
	t.Parallel()
	repo := unitRepo(t)
	commitFile(t, repo, "one\n")
	read := askExcerptReader(t.Context(), repo)
	first, err := read("a.go", "HEAD", 1, 1)
	require.NoError(t, err)
	commitFile(t, repo, "two\n")

	second, err := read("a.go", "HEAD", 1, 1)

	require.NoError(t, err)
	assert.Equal(t, first.Commit, second.Commit)
	assert.Equal(t, []string{"one"}, second.Lines)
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

func TestAskDocLabelsEachWaitingDocOfOneSession(t *testing.T) {
	docs := []*askDocState{
		{Request: "ask-1", Path: "/w/ask.html", State: askWaiting, Doc: prDoc()},
		{Request: "ask-2", Path: "/w/second.html", State: askWaiting, Doc: prDoc()},
	}
	many := askMany(docs)

	assert.Contains(t, askBarOf(docs[0], many).Line, "ask-1 · ask.html")
	assert.Contains(t, askCardOf(docs[1], many).Line, "ask-2 · second.html")
}

func TestAskRearmLeavesAtLeastTwoSeconds(t *testing.T) {
	now := time.Date(2026, 12, 5, 9, 44, 0, 0, time.UTC)

	assert.Equal(t, now.Add(2*time.Second), askRearmAt(now.Add(-time.Minute), now))
	assert.Equal(t, now.Add(4*time.Second), askRearmAt(now.Add(4*time.Second), now))
}
