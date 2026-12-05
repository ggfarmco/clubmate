package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const askSource = `<title>PR #212 · Retry on 429</title>
<h2>What the PR does</h2>
<p>When GitHub answers 429, the sync client waits and retries instead of failing.</p>
<cm-ask id="approve" header="Approve">
  Approve #212?
  <cm-option recommended label="Approve and merge">Squash-merge once these answers are in</cm-option>
  <cm-option label="Close">Out of scope</cm-option>
</cm-ask>
<cm-remark>The author skipped the changelog.</cm-remark>
<p>0.9.4 ships Thursday.</p>
<cm-ask id="backport" header="Backport" multi>
  Which lines get #212?
  <cm-option recommended label="0.9.4">Thursday</cm-option>
  <cm-option label="0.8 LTS">LTS line</cm-option>
</cm-ask>
<p>One sentence for the notes.</p>
<cm-ask id="release-note" header="Release note" text>
  One sentence for the release notes.
</cm-ask>
`

type askResult struct {
	Request  string   `json:"request"`
	Status   string   `json:"status"`
	Next     string   `json:"next"`
	Warnings []string `json:"warnings"`
	Replaced []string `json:"replaced"`
}

type askRead struct {
	Title string `json:"title"`
	HTML  string `json:"html"`
	State struct {
		State     string `json:"state"`
		ReadOnly  bool   `json:"readOnly"`
		Questions []struct {
			ID       string `json:"id"`
			Answered bool   `json:"answered"`
			Skipped  bool   `json:"skipped"`
			Note     string `json:"note"`
			Mark     string `json:"mark"`
			Options  []struct {
				Picked bool `json:"picked"`
			} `json:"options"`
		} `json:"questions"`
		Blocks map[string]struct {
			Comment *struct {
				ID   string `json:"id"`
				Text string `json:"text"`
			} `json:"comment"`
		} `json:"blocks"`
		DocNote struct {
			Text string `json:"text"`
		} `json:"docNote"`
		Footer *struct {
			Left string `json:"left"`
			Send struct {
				Ready bool `json:"ready"`
			} `json:"send"`
		} `json:"footer"`
	} `json:"state"`
}

func startAsk(t *testing.T) (*fixture, string, string) {
	t.Helper()
	f := start(t, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	return f, workspace, f.doneSession(t, workspace)
}

func (f *fixture) askDoc(t *testing.T, workspace, session, source string) (askResult, error) {
	t.Helper()
	return f.askDocAt(t, workspace, session, "ask.html", source)
}

func (f *fixture) askDocAt(t *testing.T, workspace, session, name, source string) (askResult, error) {
	t.Helper()
	file := filepath.Join(f.session(t, workspace, session).Worktree, name)
	write(t, file, source)
	var out askResult
	err := f.runFrom(t, workspace, session, "agents.ask-doc", map[string]any{"path": file}, &out)
	return out, err
}

func (f *fixture) askEvent(t *testing.T, workspace, session, request string, event map[string]any) error {
	t.Helper()
	raw, err := json.Marshal(event)
	require.NoError(t, err)
	return f.run(t, workspace, "agents.ask-doc-event", map[string]any{"session": session, "request": request, "event": string(raw)}, nil)
}

func (f *fixture) askRead(t *testing.T, workspace, session, request string) askRead {
	t.Helper()
	var out askRead
	require.NoError(t, f.run(t, workspace, "agents.ask-doc", map[string]any{"session": session, "request": request}, &out))
	return out
}

func TestAskDocThatGrowsPastTheLimitWhenReadSaysTheSize(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)

	_, err := f.askDoc(t, workspace, session, "<title>x</title>"+strings.Repeat("\xff", 3<<19))

	require.ErrorContains(t, err, "the limit is 4194304")
}

func TestAskDocIsPendingAndNeedsYou(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)

	res, err := f.askDoc(t, workspace, session, askSource)

	require.NoError(t, err)
	assert.Equal(t, "pending", res.Status)
	assert.Equal(t, "ask-1", res.Request)
	assert.NotEmpty(t, res.Next)
	rec := f.session(t, workspace, session)
	assert.True(t, rec.NeedsYou)
	assert.Equal(t, []string{"ask-1"}, rec.Pending)
	assert.Equal(t, "3 questions", rec.AskDocLine)
	require.NotNil(t, rec.PendingSummary)
	assert.Equal(t, "askDoc", rec.PendingSummary.Kind)
	assert.Equal(t, "3 questions · PR #212 · Retry on 429", rec.PendingSummary.Text)
	assert.Equal(t, "PR #212 · Retry on 429", f.askRead(t, workspace, session, "ask-1").Title)
}

func TestAskDocUnreadableExcerptSaysWhy(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)

	res, err := f.askDoc(t, workspace, session, strings.Replace(askSource, "<p>0.9.4 ships Thursday.</p>", `<cm-code src="nope.go" lines="1-3"></cm-code>`, 1))

	require.NoError(t, err)
	require.Len(t, res.Warnings, 1)
	assert.Contains(t, res.Warnings[0], "(The file is not in this commit.)")
}

func TestAskDocRefusalListsEveryProblem(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)

	_, err := f.askDoc(t, workspace, session, `<p>Context.</p>
<cm-ask id="a" header="One">Q?<cm-option label="x">d</cm-option><cm-option label="y">d</cm-option></cm-ask>
<cm-ask id="a">Q?<cm-option label="x">d</cm-option></cm-ask>`)

	require.Error(t, err)
	assert.Contains(t, err.Error(), "header")
	assert.GreaterOrEqual(t, strings.Count(err.Error(), "\n- "), 2)
	assert.False(t, f.session(t, workspace, session).NeedsYou)
}

func TestAskDocSurvivesARestartHalfAnswered(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "pick", "q": "approve", "value": "1"}))
	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "comment", "b": "b3", "text": "yes, after the merge"}))

	f.restartPlugin(t, workspace)

	rec := f.session(t, workspace, session)
	assert.True(t, rec.NeedsYou)
	assert.Equal(t, []string{"ask-1"}, rec.AskDocs)
	read := f.askRead(t, workspace, session, res.Request)
	assert.True(t, read.State.Questions[0].Options[0].Picked)
	assert.False(t, read.State.Questions[1].Answered)
	assert.Equal(t, "yes, after the merge", read.State.Blocks["b3"].Comment.Text)
}

func TestAskDocSendIsRefusedWhileOpenThenStartsOneTurn(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	ev := func(e map[string]any) { require.NoError(t, f.askEvent(t, workspace, session, res.Request, e)) }
	ev(map[string]any{"op": "pick", "q": "approve", "value": "1"})

	err = f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "send"})

	require.ErrorContains(t, err, "Backport, Release note")
	ev(map[string]any{"op": "pick", "q": "backport", "value": "1"})
	ev(map[string]any{"op": "note", "q": "backport", "text": "0.8 needs its own PR"})
	ev(map[string]any{"op": "text", "q": "release-note", "text": "Retries on 429."})
	ev(map[string]any{"op": "docNote", "text": "Merge after mira-o."})
	ev(map[string]any{"op": "send"})
	got := f.waitPromptWith(t, "Answers to")
	assert.Equal(t, strings.Join([]string{
		`[Clubmate] Answers to "PR #212 · Retry on 429" (ask-1):`,
		`- approve: Approve and merge`,
		`- backport: 0.9.4`,
		`  note: "0.8 needs its own PR"`,
		`- release-note: "Retries on 429."`,
		`Note for the doc: "Merge after mira-o."`,
	}, "\n"), got)
	rec := f.session(t, workspace, session)
	assert.Empty(t, rec.AskDocs)
	assert.True(t, f.askRead(t, workspace, session, res.Request).State.ReadOnly)
}

func TestAskDocDismissNeedsAReasonAndSendsIt(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	require.Error(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "dismiss", "reason": " "}))
	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "dismiss", "reason": "wrong direction"}))

	assert.Contains(t, f.waitPromptWith(t, "dismissed your ask doc"), `Reason: "wrong direction"`)
	assert.False(t, f.session(t, workspace, session).NeedsYou)
	assert.Nil(t, f.askRead(t, workspace, session, res.Request).State.Footer)
}

func TestAskDocEventRefusesAnAgentCaller(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	raw := `{"op":"pick","q":"approve","value":"1"}`

	err = f.runFrom(t, workspace, session, "agents.ask-doc-event", map[string]any{"session": session, "request": res.Request, "event": raw}, nil)

	require.Error(t, err)
	assert.False(t, f.askRead(t, workspace, session, res.Request).State.Questions[0].Answered)
}

func TestAskDocAsideSendsBackIntoTheDoc(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	f.waitRecord(t, workspace, session, "canAside", func(r record) bool { return r.CanAside })
	aside := f.aside(t, workspace, session, "askDoc", res.Request, "askQ", "backport", "option", "2")
	f.forkOf(t, workspace, aside.Session)
	assert.Equal(t, 2, f.asideTranscript(t, workspace, aside.Session).AsidePanel.Question)

	require.NoError(t, f.run(t, workspace, "agents.aside-send", map[string]any{"session": aside.Session, "to": "answer", "text": "0.8 needs its own PR"}, nil))

	q := f.askRead(t, workspace, session, res.Request).State.Questions[1]
	assert.True(t, q.Options[1].Picked)
	assert.Equal(t, "0.8 needs its own PR", q.Note)
	assert.Empty(t, f.calls(t, "elicitation_response"))
}

func TestAskDocWaitingLetsAPromptReachClaude(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "pick", "q": "approve", "value": "1"}))

	f.prompt(t, workspace, session, "what if I don't answer?")

	sent := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return promptText(t, c) == "what if I don't answer?" })
	assert.Contains(t, string(sent.Params), "still waits for the user's answers")
	assert.Contains(t, string(sent.Params), "("+res.Request+")")
	state := f.askRead(t, workspace, session, res.Request).State
	assert.Empty(t, state.DocNote.Text)
	assert.Equal(t, "waiting", state.State)

	var v struct {
		Entries []struct {
			Kind   string `json:"kind"`
			AskDoc *struct {
				Card *struct {
					Count string `json:"count"`
				} `json:"card"`
			} `json:"askDoc"`
		} `json:"entries"`
		AskBar *struct {
			Line string `json:"line"`
		} `json:"askBar"`
	}
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &v))
	i := 0
	for ; i < len(v.Entries) && v.Entries[i].Kind != "askdoc"; i++ {
	}
	require.Less(t, i, len(v.Entries))
	assert.Equal(t, "1 of 3", v.Entries[i].AskDoc.Card.Count)
	assert.Equal(t, "1 of 3 answered", v.AskBar.Line)
}

func TestAskDocIsDeclinedWhileTheUserIsAway(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	require.NoError(t, f.runAs(t, workspace, session, "agents.afk", map[string]any{"on": true}, nil))

	res, err := f.askDoc(t, workspace, session, askSource)

	require.NoError(t, err)
	assert.Equal(t, "declined", res.Status)
	assert.Empty(t, res.Request)
	assert.False(t, f.session(t, workspace, session).NeedsYou)
}

func TestAskDocClosingTheSessionCancelsIt(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	require.NoError(t, f.run(t, workspace, "agents.close", map[string]any{"session": session}, nil))

	assert.Equal(t, "cancelled", f.askRead(t, workspace, session, res.Request).State.State)
	assert.Empty(t, f.session(t, workspace, session).AskDocs)
}

func TestAskDocRefusesAForeignAside(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	require.Error(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "asideOpen", "session": session}))
}

func TestAskDocAtAnotherPathReplacesTheWaitingOne(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	first, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	second, err := f.askDocAt(t, workspace, session, "other.html", askSource)
	require.NoError(t, err)
	f.restartPlugin(t, workspace)

	assert.Equal(t, []string{first.Request}, second.Replaced)
	assert.Equal(t, []string{second.Request}, f.session(t, workspace, session).AskDocs)
	assert.Equal(t, "cancelled", f.askRead(t, workspace, session, first.Request).State.State)
}

func TestAskDocSentAgainReplacesTheWaitingOneAndKeepsItsAnswers(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	first, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	ev := func(e map[string]any) { require.NoError(t, f.askEvent(t, workspace, session, first.Request, e)) }
	ev(map[string]any{"op": "pick", "q": "approve", "value": "1"})
	ev(map[string]any{"op": "pick", "q": "backport", "value": "2"})
	ev(map[string]any{"op": "comment", "b": "b3", "text": "yes, after the merge"})
	changed := strings.Replace(askSource, "<h2>What the PR does</h2>", "<h2>What the PR does</h2>\n<p>A new line above.</p>", 1)
	changed = strings.Replace(changed, `<cm-option label="0.8 LTS">LTS line</cm-option>`, `<cm-option label="0.7">Old line</cm-option>`, 1)

	second, err := f.askDoc(t, workspace, session, changed)
	require.NoError(t, err)
	f.restartPlugin(t, workspace)

	assert.Equal(t, []string{first.Request}, second.Replaced)
	assert.Equal(t, []string{second.Request}, f.session(t, workspace, session).AskDocs)
	assert.Equal(t, "cancelled", f.askRead(t, workspace, session, first.Request).State.State)
	read := f.askRead(t, workspace, session, second.Request)
	assert.True(t, read.State.Questions[0].Options[0].Picked)
	assert.False(t, read.State.Questions[1].Answered)
	var comments []string
	for id, b := range read.State.Blocks {
		if b.Comment != nil {
			comments = append(comments, id+": "+b.Comment.Text)
		}
	}
	assert.Equal(t, []string{"b4: yes, after the merge"}, comments)
}
