package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExportImportRoundTrip(t *testing.T) {
	a := newTestApp(t)
	args := boardNewArgs{Template: templateDevelopment, Title: "Development"}
	created, err := boardNewCommand(a, t.Context(), userCmd(args), args)
	require.NoError(t, err)
	b := created.(Board)
	golden, err := os.ReadFile("testdata/development.json")
	require.NoError(t, err)

	assert.JSONEq(t, string(golden), string(a.exportJSON(t, b.ID)))

	in := importArgs{JSON: string(golden)}
	reply, err := importCommand(a, t.Context(), userCmd(in), in)
	require.NoError(t, err)
	got := reply.(importReply)
	want := developmentBoard()
	assert.False(t, got.Board.Live)
	assert.Equal(t, want.Columns, got.Board.Columns)
	assert.Equal(t, want.Steps, got.Board.Steps)
	assert.Equal(t, want.Moves, got.Board.Moves)
	assert.Equal(t, want.Roles, got.Board.Roles)
	assert.Equal(t, want.Automation, got.Board.Automation)
	assert.Equal(t, want.OutsideWakeCap, got.Board.OutsideWakeCap)
	assert.Empty(t, got.UnknownAgents)
}

func TestImportMapsAgentNamesAndLeavesUnknownOnesUnfilled(t *testing.T) {
	kv := newMemKV()
	require.NoError(t, kv.StorageSet(t.Context(), "agent/"+testWS+"/fa_1", map[string]string{"id": "fa_1", "name": "Dev Bot"}))
	a := newTestAppOn(t, kv, time.Now)
	b := a.testBoard(t)
	_, err := a.store.mutateBoard(t.Context(), testWS, b.ID, func(b *Board) error {
		for i := range b.Roles {
			switch b.Roles[i].ID {
			case "developer":
				b.Roles[i].Filler = "agent:fa_1"
			case "analyst":
				b.Roles[i].Filler = "model:codex/gpt-5.5"
			}
		}
		b.Source = map[string]Source{"Idea": {Kind: sourceWords, Words: "ship it"}}
		b.Automation.PerDay = 5
		b.OutsideWakeCap = 2
		return nil
	})
	require.NoError(t, err)

	var file boardFile
	require.NoError(t, json.Unmarshal(a.exportJSON(t, b.ID), &file))
	fillers := map[string]string{}
	for _, r := range file.Board.Roles {
		fillers[r.ID] = r.Filler
	}
	assert.Equal(t, "agent:Dev Bot", fillers["developer"])
	assert.Equal(t, "model:codex/gpt-5.5", fillers["analyst"])

	for i := range file.Board.Roles {
		if file.Board.Roles[i].ID == "qa" {
			file.Board.Roles[i].Filler = "agent:Ghost"
		}
	}
	raw, err := json.Marshal(file)
	require.NoError(t, err)
	in := importArgs{JSON: string(raw)}
	reply, err := importCommand(a, t.Context(), userCmd(in), in)
	require.NoError(t, err)
	got := reply.(importReply)

	roles := map[string]Address{}
	for _, r := range got.Board.Roles {
		roles[r.ID] = r.Filler
	}
	assert.Equal(t, Address("agent:fa_1"), roles["developer"])
	assert.Equal(t, Address("model:codex/gpt-5.5"), roles["analyst"])
	assert.Empty(t, roles["qa"])
	assert.Equal(t, []string{"Ghost"}, got.UnknownAgents)
	assert.Equal(t, map[string]Source{"Idea": {Kind: sourceWords, Words: "ship it"}}, got.Board.Source)
	assert.Equal(t, Automation{On: true, PerDay: 5}, got.Board.Automation)
	assert.Equal(t, 2, got.Board.OutsideWakeCap)
}

func TestImportRefusesAMoveToAnUnknownStep(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	var file boardFile
	require.NoError(t, json.Unmarshal(a.exportJSON(t, b.ID), &file))
	file.Board.Moves = append(file.Board.Moves, Move{From: "dev", To: "nowhere"})
	raw, err := json.Marshal(file)
	require.NoError(t, err)

	in := importArgs{JSON: string(raw)}
	_, err = importCommand(a, t.Context(), userCmd(in), in)

	require.ErrorContains(t, err, "move dev → nowhere names a step the board does not have")
	assert.Len(t, a.store.boards(testWS), 1)
}

func TestImportOnALiveBoardIsPending(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	on := boardArgs{Board: b.ID}
	_, err := boardOnCommand(a, t.Context(), userCmd(on), on)
	require.NoError(t, err)
	var file boardFile
	require.NoError(t, json.Unmarshal(a.exportJSON(t, b.ID), &file))
	file.Board.Automation.PerDay = 7
	raw, err := json.Marshal(file)
	require.NoError(t, err)

	in := importArgs{JSON: string(raw), Board: b.ID}
	_, err = importCommand(a, t.Context(), userCmd(in), in)
	require.NoError(t, err)

	stored, _ := a.store.board(testWS, b.ID)
	assert.True(t, stored.Live)
	assert.Equal(t, 1, stored.Version)
	assert.Equal(t, defaultAutomationPerDay, stored.Automation.PerDay)
	require.NotNil(t, stored.Pending)
	assert.Equal(t, 7, stored.Pending.Automation.PerDay)
}

func TestImportByAnAgentIsOnlyForADraftAndAFolderFile(t *testing.T) {
	a := newTestApp(t)
	folder, elsewhere := t.TempDir(), t.TempDir()
	a.folders = func(context.Context, string) []string { return []string{folder} }
	draft, live := a.testBoard(t), a.testBoard(t)
	on := boardArgs{Board: live.ID}
	_, err := boardOnCommand(a, t.Context(), userCmd(on), on)
	require.NoError(t, err)
	golden, err := os.ReadFile("testdata/development.json")
	require.NoError(t, err)
	inside, outside := filepath.Join(folder, "board.json"), filepath.Join(elsewhere, "board.json")
	require.NoError(t, os.WriteFile(inside, golden, 0o644))
	require.NoError(t, os.WriteFile(outside, golden, 0o644))

	tests := []struct {
		name string
		in   importArgs
		want error
	}{
		{"no board", importArgs{Path: inside}, errAgentImport},
		{"live board", importArgs{Path: inside, Board: live.ID}, errAgentImportLive},
		{"file outside the folders", importArgs{Path: outside, Board: draft.ID}, errOutsideFolders},
		{"file in a folder", importArgs{Path: inside, Board: draft.ID}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := importCommand(a, t.Context(), agentCmd(tt.in), tt.in)
			if tt.want == nil {
				require.NoError(t, err)
				return
			}
			require.ErrorIs(t, err, tt.want)
		})
	}
}

func TestExportWritesInsideAWorkspaceFolderOnly(t *testing.T) {
	a := newTestApp(t)
	folder, elsewhere := t.TempDir(), t.TempDir()
	a.folders = func(context.Context, string) []string { return []string{folder} }
	b := a.testBoard(t)

	tests := []struct {
		name string
		path string
		want error
	}{
		{"relative to the folder", "board.json", nil},
		{"outside the folders", filepath.Join(elsewhere, "board.json"), errOutsideFolders},
		{"up out of the folder", "../board.json", errOutsideFolders},
		{"not a json file", "main.go", errExportName},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			args := exportArgs{Board: b.ID, Path: tt.path}
			_, err := exportCommand(a, t.Context(), agentCmd(args), args)
			if tt.want != nil {
				require.ErrorIs(t, err, tt.want)
				return
			}
			require.NoError(t, err)
			written, err := os.ReadFile(filepath.Join(folder, tt.path))
			require.NoError(t, err)
			assert.JSONEq(t, string(a.exportJSON(t, b.ID)), string(written))
		})
	}
	assert.NoFileExists(t, filepath.Join(elsewhere, "board.json"))
}

func TestExportOverwritesOnlyAnEarlierExport(t *testing.T) {
	a := newTestApp(t)
	folder := t.TempDir()
	a.folders = func(context.Context, string) []string { return []string{folder} }
	b := a.testBoard(t)
	settings := filepath.Join(folder, "settings.json")
	require.NoError(t, os.WriteFile(settings, []byte(`{"permissions":{"deny":["Bash"]}}`), 0o644))
	earlier := filepath.Join(folder, "board.json")
	require.NoError(t, os.WriteFile(earlier, []byte(`{"factory":1,"board":{"title":"old"}}`), 0o644))

	args := exportArgs{Board: b.ID, Path: "settings.json"}
	_, err := exportCommand(a, t.Context(), agentCmd(args), args)
	require.ErrorIs(t, err, errNotExport)
	kept, err := os.ReadFile(settings)
	require.NoError(t, err)
	assert.JSONEq(t, `{"permissions":{"deny":["Bash"]}}`, string(kept))

	args.Path = "board.json"
	_, err = exportCommand(a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	written, err := os.ReadFile(earlier)
	require.NoError(t, err)
	assert.JSONEq(t, string(a.exportJSON(t, b.ID)), string(written))
}

func TestExportNeverHoldsCards(t *testing.T) {
	a := newTestApp(t)
	b := a.testBoard(t)
	c, err := a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "Ship the secret", Step: "qa", State: stateWorking, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)

	raw := a.exportJSON(t, b.ID)

	var top map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &top))
	var board map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(top["board"], &board))
	assert.ElementsMatch(t, []string{"factory", "board"}, keysOf(top))
	assert.ElementsMatch(t, []string{"title", "columns", "steps", "moves", "gates", "roles", "sources", "automation", "outsideWakeCap"}, keysOf(board))
	assert.NotContains(t, string(raw), c.ID)
	assert.NotContains(t, string(raw), "Ship the secret")
}

func (a *app) exportJSON(t *testing.T, board string) []byte {
	t.Helper()
	args := exportArgs{Board: board}
	reply, err := exportCommand(a, t.Context(), agentCmd(args), args)
	require.NoError(t, err)
	raw, err := json.Marshal(reply)
	require.NoError(t, err)
	return raw
}

func keysOf(m map[string]json.RawMessage) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
