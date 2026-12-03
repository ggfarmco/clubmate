package main_test

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

const cardAskSource = `<title>Store and cache</title>
<h2>Which store</h2>
<p>The service needs a main store and a cache; both are open.</p>
<cm-ask id="question-0" header="Store" multi>
  Which store?
  <cm-option recommended label="Postgres">Relational</cm-option>
  <cm-option label="Redis">Fast</cm-option>
</cm-ask>
<p>The cache sits in front of the store.</p>
<cm-ask id="question-1" header="Cache">
  Which cache?
  <cm-option label="Postgres">Relational</cm-option>
  <cm-option label="Redis">Fast</cm-option>
</cm-ask>
`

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

func TestAskInDocWithNoAnswersDeclinesTheCardAndSteers(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"elicitation": askScript(true)}, map[string]any{"sleep": 3000})

	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc"))

	got := f.waitCall(t, "elicitation_response", func(fakeCall) bool { return true })
	assert.JSONEq(t, `{"action":"decline"}`, string(got.Params))
	steer := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "ask doc") })
	assert.NotContains(t, promptText(t, steer), "Already answered")
	asked := f.waitAsked(t, workspace, session, "writing")
	assert.Equal(t, "Asked for a doc · Which store?", asked.AskedDoc.Line)
	assert.Equal(t, "Claude is writing the doc", asked.AskedDoc.Waiting)
}

func TestAskInDocKeepsAnswersGivenAndPrefillsTheDoc(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"elicitation": askScript(true)}, map[string]any{"sleep": 3000})

	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc", map[string]string{"key": "question_0", "value": "Postgres"}))

	steer := f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "Already answered") })
	assert.Contains(t, promptText(t, steer), "id question-0 (Store) = Postgres")
	asked := f.waitAsked(t, workspace, session, "writing")
	assert.Equal(t, "Asked for a doc · Which store? · 1 answer goes with it", asked.AskedDoc.Line)

	file := filepath.Join(f.session(t, workspace, session).Worktree, "ask.html")
	write(t, file, cardAskSource)
	var doc askResult
	require.NoError(t, f.runFrom(t, workspace, session, "agents.ask-doc", map[string]any{"path": file}, &doc))

	read := f.askRead(t, workspace, session, doc.Request)
	require.Len(t, read.State.Questions, 2)
	assert.True(t, read.State.Questions[0].Answered)
	assert.True(t, read.State.Questions[0].Options[0].Picked)
	assert.Equal(t, "from the card", read.State.Questions[0].Mark)
	assert.False(t, read.State.Questions[1].Answered)
	assert.Equal(t, doc.Request, f.waitAsked(t, workspace, session, "doc").AskedDoc.Doc)

	require.NoError(t, f.askEvent(t, workspace, session, doc.Request, map[string]any{"op": "pick", "q": "question-0", "value": "2"}))
	assert.Equal(t, "changed", f.askRead(t, workspace, session, doc.Request).State.Questions[0].Mark)
}

func TestAskedCardIsSentBackOnceThenShownAsUsual(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"elicitation": askScript(true)}, map[string]any{"elicitation": askScript(true)}, map[string]any{"elicitation": askScript(true)})

	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc"))

	f.waitCall(t, "_session/steering", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "question card again") })
	f.waitStatus(t, workspace, session, "waiting")
	cards := f.pressedCards(t, workspace, session).Entries
	require.Len(t, cards, 2)
	assert.Len(t, f.calls(t, "elicitation_response"), 2)
}

func TestAskedWithNoDocShowsTheFallbackAndAnswerHereSendsOnePrompt(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"match": "go", "elicitation": askScript(true)}, map[string]any{"match": "[Clubmate] The user answered", "prefix": true, "elicitation": askScript(true)})

	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc", map[string]string{"key": "question_0", "value": "Postgres"}))

	asked := f.waitAsked(t, workspace, session, "nodoc")
	assert.Equal(t, "No doc came · Claude ended its turn without one", asked.AskedDoc.Missing)
	assert.Equal(t, "Ask again", asked.AskedDoc.AskAgain)
	assert.Equal(t, "Answer here", asked.AskedDoc.AnswerHere)

	require.NoError(t, f.cardAction(t, workspace, session, request, "answerhere"))

	var here pressedTranscript
	testutil.Eventually(t, func() bool {
		here = f.pressedCards(t, workspace, session)
		return len(here.Entries) == 2
	}, wait)
	assert.Equal(t, "question_0", here.Prefills[0].Field)
	assert.Equal(t, []string{"Postgres"}, here.Prefills[0].Values)
	require.NoError(t, f.cardAction(t, workspace, session, here.Entries[1].ID, "accept", map[string]string{"key": "question_0", "value": "Postgres"}, map[string]string{"key": "question_1", "value": "Redis"}))
	got := f.waitCall(t, "session/prompt", func(c fakeCall) bool { return strings.Contains(promptText(t, c), "answered your question card") })
	assert.Contains(t, promptText(t, got), "question_1 (Cache): Redis")

	testutil.Eventually(t, func() bool { return len(f.pressedCards(t, workspace, session).Entries) == 3 }, wait)
	testutil.Never(t, func() bool { return len(f.calls(t, "elicitation_response")) > 1 }, wait/10)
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

func TestAskAgainSendsTheAskDocRequestAsAPrompt(t *testing.T) {
	t.Parallel()
	f, workspace, session, request := startPressed(t, map[string]any{"elicitation": askScript(true)})
	require.NoError(t, f.cardAction(t, workspace, session, request, "askdoc"))
	f.waitAsked(t, workspace, session, "nodoc")

	require.NoError(t, f.cardAction(t, workspace, session, request, "askagain"))

	f.waitCall(t, "session/prompt", func(c fakeCall) bool {
		return strings.Contains(promptText(t, c), "wants these questions as an ask doc")
	})
}

func TestAskDocIsSentOnlyForATopLevelSessionsCard(t *testing.T) {
	t.Parallel()
	f := start(t, map[string]any{"prompt": []map[string]any{{"elicitation": askScript(true)}, {"sleep": 3000}}})
	workspace := f.workspace(t, newRepo(t))
	parent := f.newSession(t, workspace)
	f.prompt(t, workspace, parent, "go")
	kid := f.newChild(t, workspace, parent, map[string]any{"prompt": "go"}).Session
	f.waitStatus(t, workspace, parent, "waiting")
	f.waitStatus(t, workspace, kid, "waiting")

	askDoc := func(session string) map[string]any {
		var out struct {
			Entries []struct {
				Kind        string `json:"kind"`
				Elicitation struct {
					AskDoc map[string]any `json:"askDoc"`
				} `json:"elicitation"`
			} `json:"entries"`
		}
		require.NoError(t, f.run(t, workspace, "agents.transcript", map[string]any{"session": session}, &out))
		for _, en := range out.Entries {
			if en.Kind == "elicitation" {
				return en.Elicitation.AskDoc
			}
		}
		t.Fatalf("no card in %s", session)
		return nil
	}
	assert.Equal(t, "Ask in a doc", askDoc(parent)["label"])
	assert.Nil(t, askDoc(kid))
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
