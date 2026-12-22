package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/plugins/internal/secretsapi"
)

func TestOpenOfferOfAnotherEditorMovesToItsPage(t *testing.T) {
	rec := record{ID: "agt_1", Worktree: "/repo"}
	card := offerCard{Tool: contract.OfferOpen, args: contract.OfferArgs{Root: "/repo", Path: "/repo/a.go", Section: "editor-vscode", Slot: "editor-vscode.main"}}

	assert.Equal(t, &offerMove{Kind: movePlace, Section: "editor-vscode", Slot: "editor-vscode.main"}, moveFor(rec, card))

	card.args.Section, card.args.Slot = "", ""
	assert.Equal(t, &offerMove{Kind: moveScratch, Root: "/repo", Session: "agt_1"}, moveFor(rec, card))
}

func TestSecretOfferOpensTheSheetThenTheSettings(t *testing.T) {
	card := offerCard{Tool: contract.OfferSecret, args: contract.OfferArgs{Plugin: "secrets", Request: "req_1"}}
	gone := ""
	a := &app{host: scriptedHost(t, func(string, string) any {
		return secretsapi.RequestOpened{Gone: gone}
	})}

	reason, err := a.replayOffer(t.Context(), "ws_1", card)
	require.NoError(t, err)
	assert.Empty(t, reason)
	assert.Equal(t, &offerMove{Kind: moveSettings, Plugin: "secrets"}, moveFor(record{ID: "agt_1"}, card))

	gone = "GH_TOKEN is stored already."
	reason, err = a.replayOffer(t.Context(), "ws_1", card)
	require.NoError(t, err)
	assert.Equal(t, gone, reason)
}
