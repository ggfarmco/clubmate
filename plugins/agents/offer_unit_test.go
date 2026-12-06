package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/contract"
)

func TestOpenOfferOfAnotherEditorMovesToItsPage(t *testing.T) {
	rec := record{ID: "agt_1", Worktree: "/repo"}
	card := offerCard{Tool: contract.OfferOpen, args: contract.OfferArgs{Root: "/repo", Path: "/repo/a.go", Section: "editor-vscode", Slot: "editor-vscode.main"}}

	assert.Equal(t, &offerMove{Kind: movePlace, Section: "editor-vscode", Slot: "editor-vscode.main"}, moveFor(rec, card))

	card.args.Section, card.args.Slot = "", ""
	assert.Equal(t, &offerMove{Kind: moveScratch, Root: "/repo", Session: "agt_1"}, moveFor(rec, card))
}
