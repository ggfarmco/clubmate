package main

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/factoryapi"
)

func cardReviewOf(t *testing.T) (*app, *fakeHost, *review) {
	t.Helper()
	a, h, r := sendTestReview(t)
	r.Card = &editorapi.ReviewCard{ID: "fc_1", Board: "fb_1", BackSteps: []editorapi.BackStep{{ID: "dev", Title: "Developer"}, {ID: "analyst", Title: "Analyst"}}}
	return a, h, r
}

func TestCardReviewSendOffersSendBackAndPost(t *testing.T) {
	a, h, _ := cardReviewOf(t)

	sendFromNvim(t, a, h)

	got := texts(sheetNode(t, h))
	assert.Contains(t, got, "Send back to Developer with 1 comment")
	assert.Contains(t, got, "Send back to Analyst with 1 comment")
	assert.Contains(t, got, "Post to the thread, wake nobody")
	assert.NotContains(t, got, "Newest")
	assert.NotContains(t, got, "Opener")
	assert.Zero(t, h.sessionQueries)
}

func TestCardReviewSendPassesTheChoiceToTheFactory(t *testing.T) {
	a, h, r := cardReviewOf(t)
	sendFromNvim(t, a, h)
	sheet := sheetNode(t, h)

	uiEvent(t, a, h, sheet.ID+"/back/dev", "sendCard", map[string]string{})

	require.Len(t, h.cardSent, 1)
	assert.Equal(t, factoryapi.SendReviewArgs{Card: "fc_1", Mode: "sendBack", Step: "dev", Comments: []factoryapi.ReviewComment{{File: "a.go", Line: 3, Text: "Say why."}}}, h.cardSent[0])
	assert.Empty(t, h.sent)
	assert.Equal(t, 1, r.Sent)
	assert.Equal(t, "empty", h.view("ws").Type)
}

func TestCardReviewSendRefusesAStepTheCardDoesNotOffer(t *testing.T) {
	a, h, _ := cardReviewOf(t)
	sendFromNvim(t, a, h)
	sheet := sheetNode(t, h)

	err := a.reviewUIEvent(t.Context(), h, uiEventOf(sheet.ID+"/back/security", "sendCard"))

	require.ErrorIs(t, err, errNotRecipient)
	assert.Empty(t, h.cardSent)
}

func TestCardReviewSurvivesARestart(t *testing.T) {
	a, h, r := cardReviewOf(t)
	a.persistReview(t.Context(), h, r)

	restored := newReview("ws", "/repo", r.Key, 1, r.nv, r.readComments)
	a.restoreReview(t.Context(), h, restored)

	assert.Equal(t, r.Card, restored.Card)
}
