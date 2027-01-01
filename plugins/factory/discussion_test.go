package main

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/backlogapi"
)

type rowHost struct {
	*memKV
	mu   sync.Mutex
	rows []agentsapi.Session
	args map[string]any
}

func (h *rowHost) RunCommand(_ context.Context, id, _ string, args, out any) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	switch id {
	case cmdid.AgentsNew:
		h.args = args.(map[string]any)
	case cmdid.AgentsSessions:
		raw, _ := json.Marshal(h.rows)
		return json.Unmarshal(raw, out)
	}
	return nil
}

func (h *rowHost) RunCommandFor(ctx context.Context, _, id, ws string, args, out any) error {
	return h.RunCommand(ctx, id, ws, args, out)
}

func TestTalkAgentIsNoStepAgent(t *testing.T) {
	h := &rowHost{memKV: newMemKV()}
	x := newLocalExecutor(h, time.Now)
	t.Cleanup(x.close)
	x.idleGrace = 0
	_, err := x.StartStep(t.Context(), StepStart{Workspace: testWS, Card: "fc_1", Run: "fs_talk", Talk: &agentsapi.CardDiscussion{Request: "fr_1"}})
	require.NoError(t, err)
	assert.NotContains(t, h.args, "card")
	at := time.Now()
	row := func(s agentsapi.Session) agentsapi.Session { s.ID = sessionOf("fs_talk"); return s }
	for _, tt := range []struct {
		row   agentsapi.Session
		state string
	}{
		{row(agentsapi.Session{Status: statusWaiting, Pending: []string{"ask"}, PendingSummary: &agentsapi.Pending{Kind: pendingQuestion, Text: "Which one?"}}), agentsapi.TalkAsks},
		{row(agentsapi.Session{Status: statusRunning, Turns: 1}), agentsapi.TalkWorking},
		{row(agentsapi.Session{Status: statusIdle, Turns: 1}), agentsapi.TalkIdle},
		{row(agentsapi.Session{Status: statusError, Failure: &agentsapi.Failure{Line: "stopped"}}), agentsapi.TalkError},
		{row(agentsapi.Session{Status: statusIdle, LimitWait: &agentsapi.LimitWait{At: at.Add(time.Hour)}}), agentsapi.TalkLimit},
		{row(agentsapi.Session{Status: agentsapi.StatusClosed}), ""},
	} {
		h.mu.Lock()
		h.rows = []agentsapi.Session{tt.row}
		h.mu.Unlock()
		x.refresh(t.Context(), tt.row.ID)
		x.failed(t.Context(), agentsapi.Turn{Session: tt.row.ID, Status: tt.row.Status})
		select {
		case ev := <-x.Events():
			assert.Equal(t, execTalk, ev.Kind)
		case <-time.After(testutil.Timeout(waitFor)):
			t.Fatal("no event")
		}
		now, _ := x.Talk("fs_talk")
		assert.Equal(t, tt.state == "", now.Ended)
		if tt.state != "" {
			assert.Equal(t, tt.state, now.State)
		}
	}
	x.queueMu.Lock()
	assert.Empty(t, x.queue)
	x.queueMu.Unlock()

	e := newTalkEnv(t)
	done := stepDoneArgs{Card: e.c.ID, Next: "dev", Notes: "Done", briefArgs: briefArgs{Now: "The step is done."}}
	_, err = stepDoneCommand(e.a, t.Context(), e.talker(), done)
	require.Error(t, err)
	_, err = verdictCommand(e.a, t.Context(), e.talker(), verdictArgs{Request: e.r.ID, Verdict: verdictApprove, Notes: "ok"})
	require.Error(t, err)
	post := threadPostArgs{Card: e.c.ID, Text: "hi"}
	_, err = threadPostCommand(e.a, t.Context(), e.talker(), post)
	require.ErrorIs(t, err, errTalkPost)
	assert.True(t, e.gate(e.c).discussed())
}

type talkEnv struct {
	*askEnv
	c   Card
	r   Request
	run string
}

func newTalkEnv(t *testing.T) *talkEnv {
	e := newAskEnv(t)
	c, _ := e.atGate()
	e.clk.advance(time.Hour - askLeft)
	out := &talkEnv{askEnv: e, c: c}
	out.open()
	return out
}

func (e *talkEnv) open() {
	e.t.Helper()
	args := discussArgs{Card: e.c.ID}
	out, err := discussCommand(e.a, e.t.Context(), userCmd(args), args)
	require.NoError(e.t, err)
	e.run, e.r = out.(discussReply).Run, e.gate(e.c)
}

func (e *talkEnv) talker() pluginsdk.CommandRun {
	cmd := agentCmd(nil)
	cmd.Caller = e.by(e.run)
	return cmd
}

func (e *talkEnv) note(text, next string) error {
	args := discussResultArgs{Note: text, Next: next}
	_, err := discussResultCommand(e.a, e.t.Context(), e.talker(), args)
	return err
}

func (e *talkEnv) press(cmd pluginsdk.CommandRun, args discussionAnswerArgs) error {
	args.Card, args.Request = e.c.ID, e.r.ID
	if args.Session == "" {
		args.Session = e.by(e.run)
	}
	_, err := discussionAnswerCommand(e.a, e.t.Context(), cmd, args)
	return err
}

func TestDiscussionAnswerRefusals(t *testing.T) {
	approve := discussionAnswerArgs{Way: agentsapi.WayApprove, Rev: 1}
	for name, tt := range map[string]struct {
		cmd   func(e *talkEnv) pluginsdk.CommandRun
		prep  func(e *talkEnv)
		press discussionAnswerArgs
		final bool
		want  error
	}{
		"an agent":            {cmd: (*talkEnv).talker, press: approve, want: errUserTalk},
		"another session":     {press: discussionAnswerArgs{Way: agentsapi.WayApprove, Rev: 1, Session: "agt_other"}, want: errTalkClosed},
		"an older note":       {prep: func(e *talkEnv) { require.NoError(e.t, e.note("Two", nextApprove)) }, press: approve},
		"a step out of reach": {press: discussionAnswerArgs{Way: backlogapi.WayReturn, Rev: 1, Step: "qa"}},
		"a merge that ends another way than shown": {final: true, press: approve, want: errTalkEnds},
		"decided on the gate page": {prep: func(e *talkEnv) {
			e.answer(gateAnswerArgs{Card: e.c.ID, Verdict: verdictApprove})
		}, press: approve},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTalkEnv(t)
			require.NoError(t, e.note("One", nextApprove))
			if tt.final {
				_, err := e.a.store.mutateBoard(t.Context(), testWS, e.b.ID, Editor{By: userLocal}, func(b *Board) error {
					b.Steps[1].Gate.Final, b.Steps[5].Gate = true, nil
					return nil
				})
				require.NoError(t, err)
			}
			cmd := userCmd(nil)
			if tt.cmd != nil {
				cmd = tt.cmd(e)
			}
			if tt.prep != nil {
				tt.prep(e)
			}
			card, before := e.now(e.c), e.request()
			err := e.press(cmd, tt.press)
			require.Error(t, err)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
			}
			assert.Equal(t, before, e.request())
			assert.Equal(t, card.Step, e.now(e.c).Step)
		})
	}
	t.Run("no note yet", func(t *testing.T) {
		e := newTalkEnv(t)
		require.ErrorIs(t, e.press(userCmd(nil), discussionAnswerArgs{Way: agentsapi.WayApprove}), errTalkNoNote)
	})
}

func (e *talkEnv) request() Request {
	r, _ := e.a.store.request(testWS, e.r.ID)
	return r
}
