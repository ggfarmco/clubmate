package contract_test

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestTheClientMessagesAreTheOnesSwiftReads(t *testing.T) {
	raw, err := os.ReadFile("testdata/client/messages.json")
	require.NoError(t, err)
	var kept map[string]json.RawMessage
	require.NoError(t, json.Unmarshal(raw, &kept))
	types := map[string]any{
		"client.sign-in":       &contract.SignInParams{},
		"client.sign-in reply": &contract.SignInResult{},
		"nav":                  &contract.Place{},
		"ui.open":              &contract.ScreenOpen{},
		"ui.open reply":        &contract.ScreenOpened{},
		"ui.frame":             &contract.ScreenFrame{},
		"ui.rows":              &contract.RowsParams{},
		"ui.rows reply":        &contract.RowsResult{},
		"ui.read":              &contract.ReadParams{},
		"ui.read reply":        &contract.ReadResult{},
		"ui.blob":              &contract.BlobParams{},
		"ui.blob reply":        &contract.BlobResult{},
		"ui.blob.put":          &contract.BlobPutParams{},
		"ui.blob.put reply":    &contract.BlobPutResult{},
		"ui.act":               &contract.ScreenAct{},
		"ui.act reply":         &contract.ScreenActed{},
		"ui.act refused":       &contract.ScreenActed{},
	}
	require.Len(t, types, len(kept))
	for name, into := range types {
		require.NoError(t, json.Unmarshal(kept[name], into), name)
		again, err := json.Marshal(into)
		require.NoError(t, err)
		assert.JSONEq(t, string(kept[name]), string(again), name)
	}
}

func TestRemoteBaseLineAdmission(t *testing.T) {
	require.Equal(t, "ui.confirm", contract.CapUIConfirm)
	raw, err := json.Marshal(contract.LineAdmission{MachineGeneration: "m", DeviceGeneration: "d", Operation: "o"})
	require.NoError(t, err)
	require.JSONEq(t, `{"machineGeneration":"m","deviceGeneration":"d","operation":"o"}`, string(raw))
}
