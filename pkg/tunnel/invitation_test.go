package tunnel

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestRemoteBaseInnerProof(t *testing.T) {
	for _, wire := range []string{`{"key":"AQI=","sign":"AwQ="}`, `{"key":"AQI=","sign":"AwQ=","relayTicket":"cmk_original"}`} {
		var p StreamOpen
		require.NoError(t, json.Unmarshal([]byte(wire), &p))
		raw, err := json.Marshal(p)
		require.NoError(t, err)
		require.JSONEq(t, wire, string(raw))
	}
}
