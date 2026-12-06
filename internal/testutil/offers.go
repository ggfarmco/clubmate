package testutil

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/bus"
	"clubmate/pkg/contract"
)

const offerAgents = `{"id":"agents","name":"Agents","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"agents","title":"Agents","icon":"sparkles","order":25}],"commands":[{"id":"agents.sessions","title":"Sessions","hidden":true,"agent":true},{"id":"agents.offer","title":"Offer","hidden":true},{"id":"agents.offer-end","title":"End offer","hidden":true}]},"echoResults":{"agents.sessions":[{"id":"agt_0123456789abcdef","title":"Coder"}],"agents.offer":{"offer":"of-1"},"agents.offer-end":null}}`

func OfferAgentsDir(t *testing.T) string {
	t.Helper()
	return EchoPluginDirAs(t, offerAgents)
}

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
