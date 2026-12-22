package main

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/factoryapi"
)

type callRecord struct {
	id   string
	args json.RawMessage
}

type recordingHost struct{ calls []callRecord }

func (h *recordingHost) RunCommand(_ context.Context, id, _ string, args any, _ any) error {
	raw, err := json.Marshal(args)
	if err != nil {
		return err
	}
	h.calls = append(h.calls, callRecord{id: id, args: raw})
	return nil
}

func (h *recordingHost) SetNeedsYou(context.Context, string, string, int) error { return nil }

func (h *recordingHost) Call(context.Context, string, any, any) error { return nil }

func fromEditor(cmd pluginsdk.CommandRun) pluginsdk.CommandRun {
	cmd.Via = "editor-nvim"
	return cmd
}

func reviewComments(n int) []factoryapi.ReviewComment {
	out := make([]factoryapi.ReviewComment, n)
	for i := range out {
		out[i] = factoryapi.ReviewComment{File: "store.go", Line: 10 + i, Text: "Say why."}
	}
	return out
}

func TestReviewSendBackRecordsTheMove(t *testing.T) {
	a := newTestApp(t)
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	args := factoryapi.SendReviewArgs{Card: c.ID, Mode: reviewModeSendBack, Step: "dev", Comments: reviewComments(3)}

	out, err := reviewSendCommand(a, t.Context(), fromEditor(userCmd(args)), args)
	require.NoError(t, err)

	reply := out.(reviewSendReply)
	assert.True(t, reply.Moved)
	assert.Equal(t, entryPost, reply.Entry.Kind)
	assert.Contains(t, reply.Entry.Text, "store.go:12")
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, []any{"dev", stateQueued, 1}, []any{got.Step, got.State, got.Loops["qa>dev"]})
	entries := a.tl.list(testWS, c.ID, 0, 10)
	require.Len(t, entries, 2)
	assert.Equal(t, []any{entryPost, userLocal, "qa"}, []any{entries[0].Kind, entries[0].By, entries[0].Step})
	assert.Equal(t, []any{entryMove, "qa", "dev", true, "3 review comments"}, []any{entries[1].Kind, entries[1].From, entries[1].To, entries[1].Back, entries[1].Why})
}

func TestReviewSendBackAtAUserGateDecidesTheGate(t *testing.T) {
	a := newTestApp(t)
	c, r := a.waitAtGate(t, a.testBoard(t))
	args := factoryapi.SendReviewArgs{Card: c.ID, Mode: reviewModeSendBack, Step: "analyst", Comments: reviewComments(2)}

	out, err := reviewSendCommand(a, t.Context(), fromEditor(userCmd(args)), args)
	require.NoError(t, err)

	assert.True(t, out.(reviewSendReply).Moved)
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, []any{"analyst", stateQueued}, []any{got.Step, got.State})
	decided, _ := a.store.request(testWS, r.ID)
	require.NotNil(t, decided.Verdict)
	assert.Equal(t, verdictSendBack, decided.Verdict.Kind)
}

func TestReviewPostWakesNobody(t *testing.T) {
	a := newTestApp(t)
	exec := newFakeExecutor()
	a.exec = exec
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	args := factoryapi.SendReviewArgs{Card: c.ID, Mode: reviewModePost, Comments: reviewComments(2)}

	out, err := reviewSendCommand(a, t.Context(), fromEditor(userCmd(args)), args)
	require.NoError(t, err)

	assert.False(t, out.(reviewSendReply).Moved)
	got, _ := a.store.card(testWS, c.ID)
	assert.Equal(t, []any{"qa", stateWorking}, []any{got.Step, got.State})
	entries := a.tl.list(testWS, c.ID, 0, 10)
	require.Len(t, entries, 1)
	assert.Equal(t, entryPost, entries[0].Kind)
	assert.Empty(t, exec.Delivered())
	assert.Empty(t, exec.Started())
}

func TestReviewSendRefusesAnAgentAndABadStep(t *testing.T) {
	a := newTestApp(t)
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	args := factoryapi.SendReviewArgs{Card: c.ID, Mode: reviewModeSendBack, Step: "dev", Comments: reviewComments(1)}

	_, err := reviewSendCommand(a, t.Context(), agentCmd(args), args)
	require.ErrorIs(t, err, errUserOnlyReview)

	args.Step = "security"
	_, err = reviewSendCommand(a, t.Context(), fromEditor(userCmd(args)), args)
	require.EqualError(t, err, "the board has no back move qa → security")
	assert.Zero(t, a.tl.count(testWS, c.ID))
}

func TestReviewOpenWithoutAWorktree(t *testing.T) {
	a := newTestApp(t)
	host := &recordingHost{}
	a.host = host
	a.reviewTree = func(string) (string, bool) { return "", false }
	c := a.testCard(t, a.testBoard(t), "qa", stateWorking)
	args := reviewOpenArgs{Card: c.ID}

	_, err := reviewOpenCommand(a, t.Context(), userCmd(args), args)

	require.EqualError(t, err, "No worktree on this Mac")
	assert.Empty(t, host.calls)
}

func TestReviewOpenPassesTheCardAndItsBackSteps(t *testing.T) {
	a := newTestApp(t)
	host := &recordingHost{}
	a.host = host
	tree := t.TempDir()
	a.reviewTree = func(string) (string, bool) { return tree, true }
	b := a.testBoard(t)
	c := a.testCard(t, b, "qa", stateWorking)
	args := reviewOpenArgs{Card: c.ID}

	_, err := reviewOpenCommand(a, t.Context(), agentCmd(args), args)
	require.ErrorIs(t, err, errUserOnlyReview)
	_, err = reviewOpenCommand(a, t.Context(), userCmd(args), args)
	require.NoError(t, err)

	require.Len(t, host.calls, 1)
	assert.Equal(t, cmdid.EditorNvimDiffview, host.calls[0].id)
	assert.JSONEq(t, `{"cwd":"`+tree+`","base":"main","card":{"id":"`+c.ID+`","board":"`+b.ID+`","backSteps":[{"id":"dev","title":"Developer"},{"id":"analyst","title":"Analyst"}]}}`, string(host.calls[0].args))
}
