package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type personEnv struct {
	*askEnv
	people fakePeople
}

func newPersonEnv(t *testing.T) *personEnv {
	e := &personEnv{askEnv: newAskEnv(t), people: fakePeople{}}
	act := contract.Boards{All: []string{contract.RightBoardWatch, contract.RightBoardAct}}
	for _, name := range []string{"Vasya", "Mira"} {
		m := e.people.add("prs_"+strings.ToLower(name), act)
		m.Name, m.Handle = name, strings.ToLower(name)
		e.people[m.ID] = m
	}
	e.a.folks = e.people
	return e
}

func (e *personEnv) restart() {
	e.reload()
	e.a.folks = e.people
	e.a.poke(testWS)
}

func (e *personEnv) posts(c Card, by Address) []string {
	require.NoError(e.t, e.a.tl.load(e.t.Context(), testWS, c.ID))
	var out []string
	for _, x := range e.a.tl.list(testWS, c.ID, 0, 100) {
		if x.Kind == entryPost && x.By == by {
			out = append(out, x.Text)
		}
	}
	return out
}

// ends sets the end of a question at Agents. With lost no event comes.
func (e *personEnv) ends(id, state, answer string, lost bool) {
	var q agentsapi.Question
	e.fx.Set(func(f *fakeExecutor) {
		q = f.Questions[id]
		q.State, q.Answer, q.Ended = state, answer, time.Now()
		f.Questions[id] = q
	})
	if !lost {
		e.fx.Push(ExecEvent{Kind: execPerson, Workspace: testWS, Card: q.About.Card, Questions: []agentsapi.Question{q}})
	}
}

func (e *personEnv) works(c Card) string {
	e.a.poke(testWS)
	run := e.starts(len(e.fx.Started()) + 1)[len(e.fx.Started())-1].Run
	testutil.Eventually(e.t, func() bool { cl, _ := e.a.store.claim(testWS, c.ID); return cl.Started }, waitFor)
	return run
}

func (e *personEnv) words(c Card) stateWords { return e.a.stateWords(testWS, e.b, e.now(c)) }

func (e *personEnv) page(c Card) string {
	require.NoError(e.t, e.a.tl.load(e.t.Context(), testWS, c.ID))
	raw, err := json.Marshal(e.a.cardView(testWS, c.ID, true))
	require.NoError(e.t, err)
	return string(raw)
}

func TestAPersonAsksAPersonAndTheAnswerComesOnce(t *testing.T) {
	e := newPersonEnv(t)
	c := e.card(e.b, "architect", "Search", e.clk.now())
	run := e.works(c)

	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = errors.New("agents is starting") })
	e.post(c.ID, "@Vasya Do we refund?")
	r := e.a.store.personAsks(testWS, c.ID)[0]
	require.Empty(t, r.Person.State)
	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = nil })
	e.restart()
	testutil.Eventually(t, func() bool { return e.a.store.personAsks(testWS, c.ID)[0].Person.State == agentsapi.QuestionOpen }, waitFor)

	assert.Len(t, e.fx.Questions, 1)
	assert.Equal(t, "Do we refund?", e.fx.Questions[r.Person.Question].Text)
	assert.Equal(t, contract.PersonOwner, e.fx.Questions[r.Person.Question].From.Person)
	assert.Contains(t, e.page(c), "Waiting for @vasya since")
	assert.Contains(t, e.page(c), agentsapi.PersonTakeBack)
	e.fx.Set(func(f *fakeExecutor) { f.Resting[run] = true })
	assert.NotContains(t, e.words(c).line(), "Waits for", "a question of a person holds no step")

	e.a.stopWork()
	e.ends(r.Person.Question, agentsapi.QuestionAnswered, "Only the wrong item. approve", true)
	e.restart()
	testutil.Eventually(t, func() bool { return len(e.posts(c, personAddress("prs_vasya"))) == 1 }, waitFor)
	e.ends(r.Person.Question, agentsapi.QuestionClosed, "Only the wrong item. approve", false)
	e.restart()
	testutil.Never(t, func() bool { return len(e.posts(c, personAddress("prs_vasya"))) != 1 }, quietTime)
	assert.Contains(t, e.page(c), "@vasya replied at")
	assert.NotContains(t, e.page(c), agentsapi.PersonTakeBack)
	assert.Len(t, e.posts(c, userLocal), 1)
	assert.Equal(t, stateWorking, e.now(c).State)
	assert.Len(t, e.fx.Started(), 1)
	assert.Empty(t, e.fx.Delivered(), "an answer wakes nobody")
}

func TestACardWaitsForThePeopleWhomItsAgentAsked(t *testing.T) {
	e := newPersonEnv(t)
	c := e.card(e.b, "architect", "Search", e.clk.now())
	run := e.works(c)
	ask := func(id, to, text string) agentsapi.Question {
		q := agentsapi.Question{Handle: strings.TrimPrefix(to, "prs_"), Question: contract.Question{
			ID: id, Workspace: testWS, From: contract.QuestionFrom{Session: e.by(run)}, To: to, Text: text, State: agentsapi.QuestionOpen, At: time.Now(), About: contract.QuestionAbout{Card: c.ID},
		}}
		e.fx.Set(func(f *fakeExecutor) { f.Questions[id] = q })
		return q
	}
	listed := func(qs ...agentsapi.Question) {
		e.fx.Push(ExecEvent{Kind: execPeople, Workspace: testWS, Card: c.ID, Run: run, Questions: qs})
	}
	one, two := ask("qst_1", "prs_vasya", "Do we refund?"), ask("qst_2", "prs_mira", "Which tax?")
	listed(one, two)
	listed(one, two)
	testutil.Eventually(t, func() bool { return len(e.a.store.personAsks(testWS, c.ID)) == 2 }, waitFor)
	assert.NotContains(t, e.words(c).line(), "Waits for", "the turn goes on")
	e.fx.Set(func(f *fakeExecutor) { f.Resting[run] = true })
	assert.Equal(t, stateWords{Reason: "Waits for Vasya and Mira"}, e.words(c))
	assert.Equal(t, 2, strings.Count(e.page(c), `"Take back"`))

	e.restart()
	e.fx.Push(ExecEvent{Kind: execAsks, Workspace: testWS, Card: c.ID, Run: run, Request: "req_1", Text: "Which name?"})
	testutil.Eventually(t, func() bool { return e.now(c).State == stateAsksYou }, waitFor)
	assert.NotContains(t, e.words(c).line(), "Waits for", "the question to the owner comes first")
	assert.Equal(t, 2, strings.Count(e.page(c), `"Take back"`))
	e.fx.Push(ExecEvent{Kind: execAnswered, Workspace: testWS, Card: c.ID, Run: run})
	testutil.Eventually(t, func() bool { return e.words(c).Reason == "Waits for Vasya and Mira" }, waitFor)

	mine := slices.IndexFunc(e.a.store.personAsks(testWS, c.ID), func(r Request) bool { return r.Person.Question == two.ID })
	request := e.a.store.personAsks(testWS, c.ID)[mine].ID
	assert.ErrorIs(t, e.a.takeBackAsk(e.as(e.people["prs_vasya"]), testWS, c.ID, request), errNotYourAsk)
	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = errors.New("agents is starting") })
	require.NoError(t, e.a.takeBackAsk(t.Context(), testWS, c.ID, request))
	e.a.stopWork()
	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = nil })
	e.restart()
	testutil.Eventually(t, func() bool { return e.words(c).Reason == "Waits for Vasya" }, waitFor)

	e.endStep(run, c.ID, "dev", "The plan is ready")
	assert.NotContains(t, e.words(c).line(), "Vasya", "the step is over")
	assert.Contains(t, e.page(c), "Waiting for @vasya since", "the thread still has the question")
	e.ends(one.ID, agentsapi.QuestionAnswered, "Yes", false)
	testutil.Eventually(t, func() bool { return len(e.posts(c, personAddress("prs_vasya"))) == 1 }, waitFor)
	assert.Len(t, e.fx.Started(), 1)
}

func TestATextAsksOnePersonOnTheBoard(t *testing.T) {
	e := newPersonEnv(t)
	c := e.card(e.b, "architect", "Search", e.clk.now())
	run := e.works(c)
	say := func(text string) error {
		args := threadPostArgs{Card: c.ID, Text: text}
		_, err := threadPostCommand(e.a, t.Context(), userCmd(args), args)
		return err
	}
	assert.ErrorContains(t, say("@vasya and @mira, look"), "@mira and @vasya")
	assert.ErrorContains(t, say("@vasya or @Architect?"), "@vasya and @Architect")
	require.NoError(t, say("write to team@vasya.dev"))
	assert.Empty(t, e.a.store.personAsks(testWS, c.ID))

	away := e.people["prs_mira"]
	away.Boards = contract.Boards{}
	e.people[away.ID] = away
	assert.ErrorContains(t, say("@mira look"), "no access to this board")

	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = errors.New("this person has no access here any more") })
	require.NoError(t, say("@vasya look"))
	assert.Contains(t, e.page(c), "@vasya is no longer here")
	e.fx.Set(func(f *fakeExecutor) { f.PersonErr = nil })

	e.says(run, c.ID, "@vasya Is the name final?")
	e.fx.Set(func(f *fakeExecutor) { f.Resting[run] = true })
	assert.Equal(t, "Waits for Vasya", e.words(c).Reason)

	e.a.folks = fakePeople{}
	require.NoError(t, say("@vasya again"))
	assert.Len(t, e.a.store.personAsks(testWS, c.ID), 2)
	assert.NotContains(t, e.page(c), `"kind":"person"`, "only the agents are left in the list")

	many := fakePeople{}
	for i := range 40 {
		m := many.add(fmt.Sprintf("prs_%d", i), contract.Boards{All: []string{contract.RightBoardWatch}})
		m.Handle = fmt.Sprintf("a-handle-of-24-letters%02d", i)
		many[m.ID] = m
		e.a.folks = many
		if i == 5 || i == 39 {
			readCardForm(t, e.a, screenCard, sdui.Params{paramCard: c.ID})
		}
	}
}

func TestTheOneWhoAskedTakesItBackOnEachPage(t *testing.T) {
	for _, route := range []string{screenCard, screenGate} {
		for _, who := range []string{"", "prs_vasya"} {
			for layout := range 2 {
				t.Run(fmt.Sprint(route, who, layout), func(t *testing.T) {
					e := newPersonEnv(t)
					c, _ := e.atGate()
					ctx, by := t.Context(), testutil.Owner
					if who != "" {
						ctx = e.as(e.people[who])
						by, _ = pluginsdk.SubjectFrom(ctx)
						require.NoError(t, e.calls(e.people[who], cmdid.FactoryThreadPost, map[string]any{"card": c.ID, "text": "@mira Which tax?"}))
					} else {
						e.post(c.ID, "@mira Which tax?")
					}
					testutil.Eventually(t, func() bool {
						asks := e.a.store.personAsks(testWS, c.ID)
						return len(asks) == 1 && asks[0].Person.State == agentsapi.QuestionOpen
					}, waitFor)
					require.NoError(t, e.a.tl.load(t.Context(), testWS, c.ID))
					p := sdui.Params{paramCard: c.ID}
					if route == screenGate {
						gate, ok := e.a.openGateOf(testWS, c)
						require.True(t, ok)
						p["request"] = gate.ID
					}
					backs := func(ctx context.Context) []sdui.Node {
						sc, err := e.a.cardScreen(ctx, pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: route, Params: p})
						require.NoError(t, err)
						return findNodes(sc.Tree.Children[layout], func(n sdui.Node) bool { return n.Props["action"] == actionPersonBack })
					}
					drawn := backs(ctx)
					require.Len(t, drawn, 1)
					assert.Empty(t, backs(e.as(e.people["prs_mira"])))
					press := pluginsdk.UIEvent{WorkspaceID: testWS, Route: route, Params: p, Action: actionPersonBack, NodeID: drawn[0].ID}
					_, err := e.a.cardPress(e.as(e.people["prs_mira"]), press)
					require.ErrorIs(t, err, errNotYourAsk)
					press.By = by
					_, err = e.a.cardPress(ctx, press)
					require.NoError(t, err)
					testutil.Eventually(t, func() bool {
						return e.a.store.personAsks(testWS, c.ID)[0].Person.State == agentsapi.QuestionWithdrawn
					}, waitFor)
					assert.Equal(t, cmp.Or(who, contract.PersonOwner), e.a.store.personAsks(testWS, c.ID)[0].Person.Back)
					assert.Empty(t, backs(ctx))
				})
			}
		}
	}
}
