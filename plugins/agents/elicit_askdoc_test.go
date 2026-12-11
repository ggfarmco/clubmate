package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

type pressedEntry struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	AskedDoc struct {
		Line       string `json:"line"`
		State      string `json:"state"`
		Waiting    string `json:"waiting"`
		Missing    string `json:"missing"`
		AskAgain   string `json:"askAgain"`
		AnswerHere string `json:"answerHere"`
		Doc        string `json:"doc"`
		Answered   int    `json:"answered"`
	} `json:"askedDoc"`
}

type pressedTranscript struct {
	Entries  []pressedEntry `json:"entries"`
	Prefills []struct {
		Elicitation string   `json:"elicitation"`
		Field       string   `json:"field"`
		Value       string   `json:"value"`
		Values      []string `json:"values"`
	} `json:"prefills"`
}

func (f *fixture) pressedCards(t *testing.T, workspace, session string) pressedTranscript {
	t.Helper()
	var out pressedTranscript
	require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
	var cards []pressedEntry
	for _, en := range out.Entries {
		if en.Kind == "elicitation" {
			cards = append(cards, en)
		}
	}
	out.Entries = cards
	return out
}

func (f *fixture) cardAction(t *testing.T, workspace, session, request, action string, answers ...map[string]string) error {
	t.Helper()
	params := map[string]any{"id": "agents.elicitation", "workspaceId": workspace, "args": map[string]any{"session": session, "request": request, "action": action, "answers": answers}}
	return f.h.PluginCall(t, "remote", "command.run", params)
}

func (f *fixture) waitAsked(t *testing.T, workspace, session, state string) pressedEntry {
	t.Helper()
	var got pressedEntry
	testutil.Eventually(t, func() bool {
		cards := f.pressedCards(t, workspace, session).Entries
		if len(cards) == 0 || cards[0].AskedDoc.State != state {
			return false
		}
		got = cards[0]
		return true
	}, wait)
	return got
}

func startPressed(t *testing.T, prompt ...map[string]any) (*fixture, string, string, string) {
	t.Helper()
	f := start(t, map[string]any{"steering": true, "prompt": prompt}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	return f, workspace, session, f.pressedCards(t, workspace, session).Entries[0].ID
}

func TestAskedPressSurvivesAPluginRestart(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"elicitation": askScript(true)})
	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc", map[string]string{"key": "question_0", "value": "Postgres"}))
	f.waitAsked(t, workspace, session, "nodoc")

	f.restartPlugin(t, workspace)

	asked := f.waitAsked(t, workspace, session, "nodoc")
	assert.Equal(t, "Asked for a doc · Which store? · 1 answer goes with it", asked.AskedDoc.Line)
}

func TestAnswerHereCardIsOpenAgainAfterAPluginRestart(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"steering": true, "resume": true, "prompt": []map[string]any{{"match": "go", "elicitation": askScript(true)}}}, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	request := f.pressedCards(t, workspace, session).Entries[0].ID
	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc", map[string]string{"key": "question_0", "value": "Postgres"}))
	f.waitAsked(t, workspace, session, "nodoc")
	require.NoError(t, f.cardAction(t, workspace, session, request, "answerhere"))
	here := f.pressedCards(t, workspace, session).Entries[1].ID
	prompts := len(f.calls(t, "session/prompt"))

	f.restartPlugin(t, workspace)

	assert.Equal(t, "waiting", f.session(t, workspace, session).Status)
	f.waitAsked(t, workspace, session, "here")
	cards := f.pressedCards(t, workspace, session)
	require.NotEmpty(t, cards.Prefills)
	assert.Equal(t, here, cards.Prefills[0].Elicitation)
	assert.Equal(t, []string{"Postgres"}, cards.Prefills[0].Values)
	testutil.Never(t, func() bool { return len(f.calls(t, "session/prompt")) > prompts }, quiet)

	require.NoError(t, f.cardAction(t, workspace, session, here, "accept", map[string]string{"key": "question_0", "value": "Postgres"}))

	got := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "answered your question card") })
	assert.Contains(t, promptText(t, got), "question_0 (Store): Postgres")
	f.waitStatus(t, workspace, session, "done")
	assert.Len(t, f.calls(t, "session/prompt"), prompts+1)
}

func TestAgentExitKeepsTheAnswerHereCardWaiting(t *testing.T) {
	t.Parallel()
	exit := filepath.Join(t.TempDir(), "exit")
	f := start(t, map[string]any{
		"steering": true,
		"resume":   true,
		"prompt":   []map[string]any{{"match": "go", "elicitation": askScript(true)}},
		"after":    []map[string]any{{"wait": exit}, {"exit": 1}},
	})
	workspace := f.workspace(t, newRepo(t))
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "go")
	f.waitStatus(t, workspace, session, "waiting")
	request := f.pressedCards(t, workspace, session).Entries[0].ID
	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc"))
	f.waitAsked(t, workspace, session, "nodoc")
	require.NoError(t, f.cardAction(t, workspace, session, request, "answerhere"))
	here := f.pressedCards(t, workspace, session).Entries[1].ID

	write(t, exit, "")

	testutil.Never(t, func() bool { return f.session(t, workspace, session).Status != "waiting" }, quiet)
	require.NoError(t, f.cardAction(t, workspace, session, here, "accept", map[string]string{"key": "question_0", "value": "Postgres"}))
	f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "answered your question card") })
	assert.Len(t, f.calls(t, "initialize"), 2)
}
