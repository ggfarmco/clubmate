package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/pluginsdk"
)

const day = 24 * 3600

func (e *pullEnv) mergeSet(cmd func(any) pluginsdk.CommandRun, b string, m mergeSettings, expect *mergeSettings) error {
	args := mergeSetArgs{Board: b, mergeSettings: m}
	if expect != nil {
		args.expect(*expect)
	}
	_, err := mergeSetCommand(e.a, e.t.Context(), cmd(args), args)
	return err
}

func (e *pullEnv) boardNow(id string) Board {
	b, ok := e.a.store.board(testWS, id)
	require.True(e.t, ok)
	return b
}

func TestMergeSetIsOnlyForTheUser(t *testing.T) {
	want := mergeSettings{After: 7200, To: opusModel, Risk: secretsRule}
	for name, tt := range map[string]struct {
		pending func(*Board)
		want    mergeSettings
		final   string
	}{
		"the same final step": {func(*Board) {}, want, "merge"},
		"another final step": {func(p *Board) {
			for i := range p.Steps {
				switch p.Steps[i].ID {
				case "merge":
					p.Steps[i].Gate = nil
				case "security":
					p.Steps[i].Gate = &Gate{Decider: userLocal, Final: true}
				}
			}
		}, want, "security"},
		"no final step": {func(p *Board) {
			for i := range p.Steps {
				p.Steps[i].Gate = nil
			}
		}, mergeSettings{Risk: secretsRule}, ""},
		"an agent decides": {func(p *Board) {
			for i := range p.Steps {
				if p.Steps[i].ID == "merge" {
					p.Steps[i].Gate = &Gate{Decider: "model:fable", Final: true}
				}
			}
		}, mergeSettings{Risk: secretsRule}, "merge"},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newStillEnv(t)
			b := e.mergeGate(time.Hour, opusModel)
			_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
				p := b.clone()
				tt.pending(&p)
				b.Pending = &p
				return nil
			})
			require.NoError(t, err)
			before := e.boardNow(b.ID)

			require.ErrorIs(t, e.mergeSet(agentCmd, b.ID, want, nil), errUserOnlyMerge)
			assert.Equal(t, before, e.boardNow(b.ID))

			old := mergeOf(before)
			require.NoError(t, e.mergeSet(userCmd, b.ID, want, &old))
			got := e.boardNow(b.ID)
			assert.Equal(t, want, mergeOf(got))
			assert.Equal(t, before.Version, got.Version)
			assert.Equal(t, tt.want, mergeOf(*got.Pending))
			s, _ := finalStep(*got.Pending)
			assert.Equal(t, tt.final, s.ID)
		})
	}
}

func TestMergeSetRefuses(t *testing.T) {
	ok := mergeSettings{After: 3600, To: opusModel}
	gate := func(g *Gate) func(*Board) {
		return func(b *Board) {
			for i := range b.Steps {
				if b.Steps[i].ID == "merge" {
					b.Steps[i].Gate = g
				}
			}
		}
	}
	for name, tt := range map[string]struct {
		board  func(*Board)
		set    mergeSettings
		expect *mergeSettings
		want   error
	}{
		"59 seconds":       {set: mergeSettings{After: 59, To: opusModel}, want: errMergeAfter},
		"31 days":          {set: mergeSettings{After: 31 * day, To: opusModel}, want: errMergeAfter},
		"the user":         {set: mergeSettings{After: 3600, To: userLocal}, want: errMergeTo},
		"a role":           {set: mergeSettings{After: 3600, To: "role:qa"}, want: errMergeTo},
		"an unknown agent": {set: mergeSettings{After: 3600, To: "agent:fa_ghost"}, want: errAgentNotFound},
		"a stale form":     {set: ok, expect: &mergeSettings{After: 60, To: opusModel}, want: errMergeStale},
		"no final step":    {board: gate(nil), set: ok, want: errNoFinalGate},
		"a model decides":  {board: gate(&Gate{Decider: "model:fable", Final: true}), set: ok, want: errMergeDecider},
		"nobody decides":   {board: gate(&Gate{Final: true}), set: ok, want: errMergeDecider},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newStillEnv(t)
			b := e.mergeGate(2*time.Hour, "model:fable")
			if tt.board != nil {
				_, err := e.a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
					tt.board(b)
					return nil
				})
				require.NoError(t, err)
			}
			before := e.boardNow(b.ID)

			require.ErrorIs(t, e.mergeSet(userCmd, b.ID, tt.set, tt.expect), tt.want)
			assert.Equal(t, before, e.boardNow(b.ID))
		})
	}
}

func TestAnAgentProposesTheList(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(time.Hour, opusModel)
	write := boardWriteArgs{Board: b.ID, Risk: &secretsRule}
	_, err := boardWriteCommand(e.a, t.Context(), agentCmd(write), write)
	require.NoError(t, err)
	assert.Empty(t, e.boardNow(b.ID).Risk)

	on := boardArgs{Board: b.ID}
	_, err = boardOnCommand(e.a, t.Context(), agentCmd(on), on)
	require.ErrorIs(t, err, errUserOnlyBoardOn)
	_, err = boardOnCommand(e.a, t.Context(), userCmd(on), on)
	require.NoError(t, err)
	assert.Equal(t, secretsRule, e.boardNow(b.ID).Risk)

	bad := boardWriteArgs{Board: b.ID, Risk: &[]RiskRule{{Path: "../x", Label: "x"}}}
	_, err = boardWriteCommand(e.a, t.Context(), agentCmd(bad), bad)
	require.ErrorContains(t, err, "invalid_params: risk")
}

func TestCardWriteKeepsListLabels(t *testing.T) {
	e := newPullEnv(t)
	c, run := e.talkIdea("Dark mode")
	_, err := e.a.store.mutateBoard(t.Context(), testWS, c.Board, func(b *Board) error {
		b.Risk = []RiskRule{{Path: "plugins/secrets/", Label: "secrets"}, {Label: "auth"}}
		return nil
	})
	require.NoError(t, err)
	many := []string{"Secrets", "1", "2", "3", "4", "5", "6", "7", "8", "9"}
	_, err = e.cardWrite("agt_"+run, cardWriteArgs{Card: c.ID, Conditions: &many})
	require.NoError(t, err)

	_, err = e.cardWrite("agt_"+run, cardWriteArgs{Card: c.ID, Conditions: &[]string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}})
	require.NoError(t, err)

	got := e.cardNow(c.ID)
	assert.Equal(t, []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j", "secrets"}, got.Conditions)
}

func TestExportKeepsMergeSettings(t *testing.T) {
	e, _ := newStillEnv(t)
	b := e.mergeGate(2*time.Hour, opusModel)
	assert.NotContains(t, string(e.a.exportJSON(t, b.ID)), `"risk"`)
	bare := importArgs{JSON: string(e.a.exportJSON(t, b.ID)), Board: b.ID}
	e.setRisk(b, secretsRule)

	in := importArgs{JSON: string(e.a.exportJSON(t, b.ID))}
	out, err := importCommand(e.a, t.Context(), userCmd(in), in)
	require.NoError(t, err)
	assert.Equal(t, mergeSettings{After: 7200, To: opusModel, Risk: secretsRule}, mergeOf(out.(importReply).Board))

	out, err = importCommand(e.a, t.Context(), userCmd(bare), bare)
	require.NoError(t, err)
	assert.Empty(t, out.(importReply).Board.Pending.Risk)
}
