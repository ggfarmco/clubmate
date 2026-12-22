package main

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/cmdid"
)

func (ta *testApp) apply(args applyArgs) (applyOut, error) {
	var out applyOut
	err := ta.runVia(cmdid.MemoryApply, viaFactory, args, &out)
	return out, err
}

func putOp(agent string, n Note) noteOp {
	return noteOp{Agent: agent, Op: opPut, Note: n}
}

func TestApplyIsAtomicAndKeepsCap(t *testing.T) {
	a := newTestApp(t)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	var ops []noteOp
	for i := range maxNotes {
		ops = append(ops, putOp("fa_dev", Note{ID: fmt.Sprintf("fn_%03d", i), Text: fmt.Sprintf("note %d", i), At: at}))
	}
	for part := range slices.Chunk(ops, 25) {
		_, err := a.apply(applyArgs{Ops: part})
		require.NoError(t, err)
	}

	_, err := a.apply(applyArgs{Ops: []noteOp{
		{Agent: "fa_dev", Op: opRemove, Note: Note{ID: "fn_000"}},
		putOp("fa_dev", Note{ID: "fn_new1", Text: "one more", At: at}),
		putOp("fa_dev", Note{ID: "fn_new2", Text: "and one more", At: at}),
	}})
	require.ErrorIs(t, err, errMemoryFull)
	var out notesOut
	require.NoError(t, a.runVia(cmdid.MemoryNotes, viaFactory, notesArgs{Agents: []string{"fa_dev"}}, &out))
	assert.Len(t, out.Notes["fa_dev"], maxNotes)
	assert.Equal(t, "fn_000", out.Notes["fa_dev"][0].ID)
	assert.ErrorIs(t, a.runVia(cmdid.MemoryApply, viaAgents, applyArgs{}, nil), errPluginOnly)
}

func TestApplyWithOneOpIDRunsOnceAndKeepsEveryField(t *testing.T) {
	a := newTestApp(t)
	note := Note{ID: "fn_a", Text: "updated fact", Source: "retro #1", Run: "fs_1", At: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), New: true, Prev: "old fact", PrevSource: "you", PrevRun: "fs_0"}
	first, err := a.apply(applyArgs{OpID: "fs_1", Ops: []noteOp{putOp("fa_dev", note)}, Meta: `{"changed":1}`})
	require.NoError(t, err)
	again, err := a.apply(applyArgs{OpID: "fs_1", Ops: []noteOp{putOp("fa_dev", Note{ID: "fn_b", Text: "twice"})}, Meta: `{"changed":2}`})
	require.NoError(t, err)
	assert.Equal(t, first, again)

	a = a.restart()
	var out notesOut
	require.NoError(t, a.runVia(cmdid.MemoryNotes, viaFactory, notesArgs{Agents: []string{"fa_dev"}, OpID: "fs_1"}, &out))
	require.Len(t, out.Notes["fa_dev"], 1)
	got := out.Notes["fa_dev"][0]
	assert.True(t, note.At.Equal(got.At))
	got.At = note.At
	assert.Equal(t, note, got)
	require.NotNil(t, out.Applied)
	assert.JSONEq(t, `{"changed":1}`, out.Applied.Meta)
}
