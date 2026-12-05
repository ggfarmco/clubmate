package main_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const askLongHold = "CLUBMATE_ASKDOC_HOLD_MS=3600000"

type askHoldView struct {
	Entries []struct {
		Kind   string `json:"kind"`
		AskDoc *struct {
			Request string `json:"request"`
			Record  *struct {
				State   string `json:"state"`
				Head    string `json:"head"`
				Actions []struct {
					Op string `json:"op"`
				} `json:"actions"`
			} `json:"record"`
		} `json:"askDoc"`
	} `json:"entries"`
	AskBar  *struct{} `json:"askBar"`
	AskDock *struct {
		Kind  string `json:"kind"`
		Line  string `json:"line"`
		Short string `json:"short"`
		Next  *struct {
			Line string `json:"line"`
		} `json:"next"`
	} `json:"askDock"`
	AskComposer *struct {
		Send    string `json:"send"`
		Chip    string `json:"chip"`
		Caption string `json:"caption"`
	} `json:"askComposer"`
	AskDraft *struct {
		Text string `json:"text"`
	} `json:"askDraft"`
	AskNotice *struct {
		Text string `json:"text"`
	} `json:"askNotice"`
}

func startAskEnv(t *testing.T, env ...string) (*fixture, string, string) {
	t.Helper()
	f := startEnv(t, env, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	return f, workspace, f.doneSession(t, workspace)
}

func (f *fixture) askAnswerAll(t *testing.T, workspace, session string) string {
	t.Helper()
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)
	for _, e := range []map[string]any{
		{"op": "pick", "q": "approve", "value": "1"},
		{"op": "pick", "q": "backport", "value": "1"},
		{"op": "pick", "q": "backport", "value": "2"},
		{"op": "text", "q": "release-note", "text": "Retries on 429."},
	} {
		require.NoError(t, f.askEvent(t, workspace, session, res.Request, e))
	}
	return res.Request
}

func (f *fixture) askView(t *testing.T, workspace, session string) askHoldView {
	t.Helper()
	var v askHoldView
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &v))
	return v
}

func (v askHoldView) record(request string) (state, head string, ops []string) {
	for _, en := range v.Entries {
		if en.AskDoc == nil || en.AskDoc.Request != request || en.AskDoc.Record == nil {
			continue
		}
		for _, a := range en.AskDoc.Record.Actions {
			ops = append(ops, a.Op)
		}
		return en.AskDoc.Record.State, en.AskDoc.Record.Head, ops
	}
	return "", "", nil
}

func TestAskDocSendHoldsThenDeliversAfterTheHold(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAskEnv(t, "CLUBMATE_ASKDOC_HOLD_MS="+strconv.FormatInt(testutil.Timeout(2*time.Second).Milliseconds(), 10))
	request := f.askAnswerAll(t, workspace, session)

	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))

	rec := f.session(t, workspace, session)
	assert.NotEmpty(t, rec.AskHoldUntil)
	assert.Equal(t, "sending %d s", rec.AskHoldWord)
	assert.False(t, rec.NeedsYou)
	f.waitPromptWith(t, "Answers to")
	f.waitRecord(t, workspace, session, "hold ended", func(r record) bool { return r.AskHoldUntil == "" })
	state, _, ops := f.askView(t, workspace, session).record(request)
	assert.Equal(t, "answered", state)
	assert.Equal(t, []string{"change"}, ops)
}

func TestAskDocUndoKeepsAnswersAndMovesAQueuedPromptToTheDraft(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAskEnv(t, askLongHold)
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))
	assert.Equal(t, "Queue", f.askView(t, workspace, session).AskComposer.Send)
	f.prompt(t, workspace, session, "and tag 0.9.4 once it is merged")

	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "undo"}))

	read := f.askRead(t, workspace, session, request)
	assert.Equal(t, "waiting", read.State.State)
	assert.True(t, read.State.Questions[1].Options[1].Picked)
	v := f.askView(t, workspace, session)
	require.NotNil(t, v.AskDraft)
	assert.Equal(t, "and tag 0.9.4 once it is merged", v.AskDraft.Text)
	assert.Equal(t, "Send undone · nothing went to Claude", v.AskNotice.Text)
	assert.NotNil(t, v.AskBar)
	testutil.Never(t, func() bool {
		return slices.ContainsFunc(f.calls(t, "session/prompt"), func(c fakeCall) bool {
			text := promptText(t, c)
			return strings.Contains(text, "Answers to") || strings.Contains(text, "and tag")
		})
	}, testutil.Timeout(300*time.Millisecond))
}

func TestAskDocRejectedThenTheNextPromptCarriesTheReason(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	res, err := f.askDoc(t, workspace, session, askSource)
	require.NoError(t, err)

	require.NoError(t, f.askEvent(t, workspace, session, res.Request, map[string]any{"op": "reject"}))

	rec := f.session(t, workspace, session)
	assert.True(t, rec.NeedsYou)
	require.NotNil(t, rec.PendingSummary)
	assert.Equal(t, "write why", rec.PendingSummary.Text)
	v := f.askView(t, workspace, session)
	assert.Equal(t, "reason", v.AskDock.Kind)
	assert.Equal(t, "Send to Claude", v.AskComposer.Send)
	assert.Equal(t, "Sends with a line that you rejected the doc · × on the chip reopens it", v.AskComposer.Caption)
	f.prompt(t, workspace, session, "The cap is the wrong question.")
	assert.Equal(t, "[Clubmate] The user rejected your ask doc ‘PR #212 · Retry on 429’ (ask-1) and sent no answers. Their reason follows.\n\nThe cap is the wrong question.", f.waitPromptWith(t, "rejected your ask doc"))
	_, head, _ := f.askView(t, workspace, session).record(res.Request)
	assert.Equal(t, "✕ Not this approach · PR #212 · Retry on 429 · no answers sent · reason sent", head)
	assert.True(t, slices.ContainsFunc(f.transcript(t, workspace, session).Entries, func(en entry) bool {
		return en.Kind == "user" && en.Text == "The cap is the wrong question."
	}))
}

func TestAskDocChangeSendsOnlyTheDifference(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAsk(t)
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))
	f.waitPromptWith(t, "Answers to")

	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "change"}))
	require.NoError(t, f.askEvent(t, workspace, session, "ask-2", map[string]any{"op": "pick", "q": "backport", "value": "2"}))
	require.NoError(t, f.askEvent(t, workspace, session, "ask-2", map[string]any{"op": "note", "q": "backport", "text": "0.8 gets its own PR"}))
	require.NoError(t, f.askEvent(t, workspace, session, "ask-2", map[string]any{"op": "send"}))

	assert.Equal(t, strings.Join([]string{
		"[Clubmate] The user changed answers in ask doc ‘PR #212 · Retry on 429’ (ask-1) after you got them:",
		"2 Backport: 0.9.4, 0.8 LTS → 0.9.4",
		"Note on 2: 0.8 gets its own PR",
	}, "\n"), f.waitPromptWith(t, "changed answers"))
	_, head, _ := f.askView(t, workspace, session).record(request)
	assert.Contains(t, head, "· changed ")
}

func TestAskDocHeldSurvivesAPluginRestart(t *testing.T) {
	t.Parallel()
	f, workspace, session := startAskEnv(t, askLongHold)
	request := f.askAnswerAll(t, workspace, session)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "send"}))

	f.restartPlugin(t, workspace)

	assert.NotEmpty(t, f.session(t, workspace, session).AskHoldUntil)
	state, _, ops := f.askView(t, workspace, session).record(request)
	assert.Equal(t, "held", state)
	assert.Equal(t, []string{"undo"}, ops)
	require.NoError(t, f.askEvent(t, workspace, session, request, map[string]any{"op": "sendNow"}))
	f.waitPromptWith(t, "Answers to")
}
