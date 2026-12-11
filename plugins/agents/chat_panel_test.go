package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/pluginsdk"
)

func TestPanelHideClickIsIgnored(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), reviews: newReviewBoard()}

	assert.NoError(t, a.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: wikiChatSlot, NodeID: chatHideNode, Action: "click"}))
}
