package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
)

func TestInstructionsStayWhenAnAgentWritesTheBoardWithoutThem(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	_, err := instructionsSetCommand(e.a, t.Context(), pluginsdk.CommandRun{By: testutil.Owner, WorkspaceID: testWS}, instructionsSetArgs{Board: b.ID, Role: "developer", roleTexts: roleTexts{Text: new("Role."), Steps: []stepText{{"dev", "Step."}}}})
	require.NoError(t, err)
	now, _ := e.a.store.board(testWS, b.ID)

	var args boardWriteArgs
	require.NoError(t, json.Unmarshal([]byte(`{"roles":[{"id":"requester"},{"id":"analyst"},{"id":"architect"},{"id":"developer"},{"id":"qa","instructions":"Only text."},{"id":"security"}]}`), &args))
	args.Board, args.Edit = b.ID, &now.Edit
	_, err = boardWriteCommand(e.a, t.Context(), agentCmd(nil), args)
	require.NoError(t, err)
	on, _, err := e.a.switchOn(t.Context(), testWS, b.ID, Editor{By: userLocal}, nil, "")
	require.NoError(t, err)

	developer, _ := roleOf(on, "developer")
	assert.Equal(t, "Role.", developer.Instructions)
	dev, _ := stepOf(on, "dev")
	assert.Equal(t, "Step.", dev.Instructions)
	qa, _ := roleOf(on, "qa")
	assert.Equal(t, "Only text.", qa.Instructions)
}
