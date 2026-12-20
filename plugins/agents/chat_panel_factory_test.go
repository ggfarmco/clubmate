package main_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

const (
	factoryChatSlot = "factory.chat"
	factoryManifest = `{"id":"factory","name":"Factory","version":"0.1.0","protocol":1,"command":["echo"],"contributes":{"sections":[{"id":"factory","title":"Factory","icon":"square.grid.3x2","order":28,"views":true}]}}`
)

func (c cardEnv) onFactoryPage(t *testing.T, page string) {
	t.Helper()
	require.NoError(t, c.f.h.Client(t).Call(t.Context(), "ui.screen.set", map[string]any{"workspaceId": c.workspace, "views": []string{"factory:page/" + page}, "viewsKeys": "factory:page/" + page}, nil))
}

func startFactoryCards(t *testing.T) cardEnv {
	t.Helper()
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, factoryManifest))
	repo := newRepo(t)
	return cardEnv{f: f, workspace: f.workspace(t, repo), repo: repo}
}

func hiddenColumn(n sdui.Node) bool {
	return n.Type == "empty" && n.Props["text"] == ""
}

func TestFactoryChatShowsTheCardsSession(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t)
	c.f.newSession(t, c.workspace)
	older, err := c.newCardSession(t, "")
	require.NoError(t, err)
	newest, err := c.newCardSession(t, "")
	require.NoError(t, err)

	c.onFactoryPage(t, "card:"+card)

	tree := c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, chatting(newest))
	assert.NotEqual(t, older, newest)
	for _, b := range cardsOf(tree, "button") {
		assert.NotRegexp(t, "/(backcard|starter/)", b.ID, "a card session beside its card has no Back to the card and no starters")
	}
}

func TestFactoryChatIsEmptyOutsideACardPage(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t)
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.onFactoryPage(t, "card:"+card)
	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, chatting(session))

	c.onFactoryPage(t, "needs")

	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, hiddenColumn)
}

func TestFactoryChatSaysWhenTheCardHasNoSession(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t)
	c.f.newSession(t, c.workspace)

	c.onFactoryPage(t, "card:fc_ffffffffffffffff")

	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, func(n sdui.Node) bool {
		return n.Type == "empty" && n.Props["text"] == "No session on this card yet"
	})
}
