package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/factoryapi"
)

func twoCodeBoard() Board {
	b := Board{
		Title: "Shop",
		Roles: []Role{{ID: "requester", Title: "Requester", Filler: userLocal}, {ID: "designer", Title: "Designer"}, {ID: "developer", Title: "Developer"}, {ID: "qa", Title: "QA"}},
		Columns: []Column{
			{ID: "progress", Title: "In progress", Kind: columnProgress},
			{ID: "needs", Title: "Needs you", Kind: columnNeedsYou},
			{ID: "done", Title: "Done", Kind: columnDone},
		},
		Steps: []Step{
			{ID: "design", Title: "Designer", Role: "designer", Column: "progress"},
			{ID: "design-review", Title: "Design review", Role: "designer", Column: "progress", Gate: &Gate{Decider: userLocal}},
			{ID: "api", Title: "Developer: API", Role: "developer", Column: "progress", Kind: kindCode, Code: true},
			{ID: "app", Title: "Developer: app", Role: "developer", Column: "progress", Kind: kindCode, Code: true},
			{ID: "qa", Title: "QA", Role: "qa", Column: "progress", Kind: kindReview, Code: true},
			{ID: "merge", Title: "Merge", Role: "requester", Column: "needs", Gate: &Gate{Decider: userLocal, Final: true}},
			{ID: "done", Title: "Done", Column: "done"},
		},
		Live: true, Version: 1,
	}
	for i := range len(b.Steps) - 1 {
		b.Moves = append(b.Moves, Move{From: b.Steps[i].ID, To: b.Steps[i+1].ID})
	}
	b.Moves = append(b.Moves, Move{From: "design-review", To: "design", Back: true, Cap: 3}, Move{From: "qa", To: "app", Back: true, Cap: 3})
	return b
}

func TestQACanUseOneHundredReturns(t *testing.T) {
	b := twoCodeBoard()
	b.Moves = []Move{{From: "qa", To: "app", Back: true, Cap: 100}}
	require.NoError(t, checkMoves(b))
	c := Card{Step: "qa", Loops: map[string]int{"qa>app": 99}}
	_, err := moveCard(&c, b, "app", "agent:qa", "")
	require.NoError(t, err)
	require.Equal(t, "app", c.Step)
	enter(&c, b, "qa")
	_, err = moveCard(&c, b, "app", "agent:qa", "")
	require.NoError(t, err)
	assert.Equal(t, stateCapReached, c.State)

	b.Moves[0].Cap = 101
	assert.ErrorContains(t, checkMoves(b), "cap must be from 1 to 100")
}

func TestReturnPlaces(t *testing.T) {
	b := twoCodeBoard()
	been := []string{"design", "design-review", "app", "qa", "merge"}
	for _, tc := range []struct {
		name, step      string
		atGate          bool
		places, earlier []string
	}{
		{"the final gate of the user has no back move", "merge", true, []string{"app"}, []string{"design-review", "design"}},
		{"a gate that an agent works at", "design-review", true, []string{"design-review", "design"}, nil},
		{"no gate waits", "qa", false, []string{"app"}, nil},
		{"the final step without its gate", "merge", false, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			gate, _ := stepOf(b, tc.step)
			places, earlier := returnIDs(b, gate, tc.atGate, been)
			assert.Equal(t, tc.places, append([]string(nil), places...))
			assert.Equal(t, tc.earlier, earlier)
		})
	}
}

func TestRouteLine(t *testing.T) {
	dev, shop := developmentBoard(), twoCodeBoard()
	arch := Card{Conditions: []string{"architecture"}}
	for _, tc := range []struct {
		b    Board
		c    Card
		step string
		want string
	}{
		{dev, Card{}, "analyst", "You may decide at Architect, else merges without you"},
		{dev, arch, "analyst", "Architect → you decide"},
		{dev, arch, "architect", "You decide at Architect"},
		{dev, Card{}, "dev", "Merges without you"},
		{shop, Card{}, "design", "Design review → you decide"},
		{shop, Card{}, "api", "Developer: app → QA → you decide at Merge"},
		{shop, Card{}, "app", "QA → you decide at Merge"},
	} {
		assert.Equal(t, tc.want, routeLine(tc.b, tc.c, tc.step), tc.step)
	}
	dev.Ends = endsPR
	assert.Equal(t, "QA → Security → you decide at Merge", routeLine(dev, Card{}, "dev"))
}

func (a *app) atMerge(t *testing.T) (Board, Card) {
	b, err := a.store.addBoard(t.Context(), testWS, twoCodeBoard(), Editor{By: userLocal})
	require.NoError(t, err)
	c := a.testCard(t, b, "qa", stateWorking)
	c, _, err = a.advance(t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(t, err)
	require.Equal(t, stateWaitsForApproval, c.State)
	return b, c
}

func (a *app) answerGate(t *testing.T, args gateAnswerArgs) error {
	_, err := gateAnswerCommand(a, t.Context(), userCmd(args), args)
	return err
}

func TestTheUserReturnsACardFromMerge(t *testing.T) {
	for name, back := range map[string]func(a *app, c Card) error{
		"send back": func(a *app, c Card) error {
			return a.answerGate(t, gateAnswerArgs{Card: c.ID, Verdict: verdictSendBack, Step: "app", Notes: "Hide the field"})
		},
		"revise from an old phone": func(a *app, c Card) error {
			return a.answerGate(t, gateAnswerArgs{Card: c.ID, Verdict: verdictRevise, Notes: "Hide the field"})
		},
		"review": func(a *app, c Card) error {
			args := factoryapi.SendReviewArgs{Card: c.ID, Mode: reviewModeSendBack, Step: "app"}
			args.Comments = append(args.Comments, factoryapi.ReviewComment{File: "cart.go", Line: 3, Text: "Hide the field"})
			_, err := reviewSendCommand(a, t.Context(), userCmd(args), args)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			a := newPullEnv(t).a
			b, c := a.atMerge(t)
			require.NoError(t, back(a, c))
			c, _ = a.store.card(testWS, c.ID)
			assert.Equal(t, "app", c.Step)
			assert.Equal(t, stateQueued, c.State)
			step, _ := stepOf(b, c.Step)
			assert.Contains(t, stepPrompt(c, b, step, Agent{}, false, nil, a.tl.list(testWS, c.ID, 0, threadEntries), comments{}, nil, Place{}, "", ""), "Hide the field")
		})
	}
}

func TestOnlyTheUserReturnsACardPastTheCap(t *testing.T) {
	a := newPullEnv(t).a
	b := a.testBoard(t)
	full := map[string]int{"architect>analyst": 3}
	atCap := func() (Card, Request) {
		c, r := a.waitAtGate(t, b)
		_, err := a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.Loops = map[string]int{"architect>analyst": 3}; return nil })
		require.NoError(t, err)
		return c, r
	}
	c, _ := atCap()
	require.NoError(t, a.answerGate(t, gateAnswerArgs{Card: c.ID, Verdict: verdictSendBack, Step: "analyst", Notes: "Again"}))
	c, _ = a.store.card(testWS, c.ID)
	assert.Equal(t, "analyst", c.Step)
	assert.Equal(t, 4, c.Loops["architect>analyst"])

	c, r := atCap()
	_, err := a.settle(t.Context(), testWS, c.ID, "", func(Card) (Request, error) { return r, nil }, func(Request) Verdict {
		return Verdict{Kind: verdictSendBack, To: "analyst", Notes: "Again", By: "model:fable", ByFallback: true}
	})
	require.NoError(t, err)
	c, _ = a.store.card(testWS, c.ID)
	assert.Equal(t, "architect", c.Step)
	assert.Equal(t, stateCapReached, c.State)
	assert.Equal(t, full, c.Loops)
}
