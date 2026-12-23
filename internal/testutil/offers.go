package testutil

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/pkg/contract"
)

func EchoCalls[T any](t *testing.T, h *PluginHarness, id string, n int) []T {
	t.Helper()
	var out []T
	WaitEvents(t, h.Bus, "echo.command", func(events []bus.Event) bool {
		out = nil
		for _, ev := range events {
			var call struct {
				ID   string `json:"id"`
				Args T      `json:"args"`
			}
			require.NoError(t, json.Unmarshal(ev.Payload, &call))
			if call.ID == id {
				out = append(out, call.Args)
			}
		}
		return len(out) >= n
	})
	return out
}

func Offers(t *testing.T, h *PluginHarness, n int) []contract.OfferRequest {
	t.Helper()
	return EchoCalls[contract.OfferRequest](t, h, contract.CommandAgentsOffer, n)
}
