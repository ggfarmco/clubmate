package main_test

import (
	"strings"
	"testing"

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

func startFactoryCards(t *testing.T, script map[string]any) cardEnv {
	t.Helper()
	f := start(t, script, testutil.EchoPluginDirAs(t, factoryManifest))
	repo := newRepo(t)
	return cardEnv{f: f, workspace: f.workspace(t, repo), repo: repo}
}

func hiddenColumn(n sdui.Node) bool {
	return n.Type == "empty" && n.Props["text"] == ""
}

func TestFactoryChatIsEmptyOutsideACardPage(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t, map[string]any{})
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.onFactoryPage(t, "card:"+card)
	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, chatting(session))

	c.onFactoryPage(t, "needs")

	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, hiddenColumn)
}

func TestFactoryChatSaysWhenTheCardHasNoSession(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t, map[string]any{})
	c.f.newSession(t, c.workspace)

	c.onFactoryPage(t, "card:fc_ffffffffffffffff")

	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, func(n sdui.Node) bool {
		return n.Type == "empty" && n.Props["text"] == "No session on this card yet"
	})
}

func TestFactoryChatIsHiddenForACardOfAnotherPerson(t *testing.T) {
	t.Parallel()
	shared := strings.Replace(factoryManifest, `"contributes":{`, `"echoResults":{"factory.runs-here":{"here":true,"known":false}},"contributes":{"commands":[{"id":"factory.runs-here","title":"Runs here","hidden":true}],`, 1)
	f := start(t, map[string]any{}, testutil.EchoPluginDirAs(t, shared))
	c := cardEnv{f: f, repo: newRepo(t)}
	c.workspace = f.workspace(t, c.repo)
	session, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.onFactoryPage(t, "card:"+card)
	f.h.WaitSlot(t, c.workspace, factoryChatSlot, chatting(session))

	c.onFactoryPage(t, "card:fc_ffffffffffffffff")

	f.h.WaitSlot(t, c.workspace, factoryChatSlot, hiddenColumn)
	testutil.Never(t, func() bool {
		_, hidden := f.h.SlotNode(t, c.workspace, factoryChatSlot, hiddenColumn)
		return !hidden
	}, quiet)
}

func TestFactoryChatShowsTheSessionThatAsksNotTheNewestOne(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t, map[string]any{"prompt": []map[string]any{{"match": "decide", "elicitation": askScript(false)}}})
	asking, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.f.prompt(t, c.workspace, asking, "decide")
	c.f.waitStatus(t, c.workspace, asking, "waiting")
	other, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.f.prompt(t, c.workspace, other, "go")
	c.f.waitStatus(t, c.workspace, other, "done")

	c.onFactoryPage(t, "card:"+card)

	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, chatting(asking))
}

func TestFactoryChatLeavesTheQuestionToItsCardOnlyWhenTheCardShowsIt(t *testing.T) {
	t.Parallel()
	c := startFactoryCards(t, map[string]any{"prompt": []map[string]any{{"match": "decide", "elicitation": askScript(false)}}})
	asking, err := c.newCardSession(t, "")
	require.NoError(t, err)
	c.f.prompt(t, c.workspace, asking, "decide")
	c.f.waitStatus(t, c.workspace, asking, "waiting")
	c.onFactoryPage(t, "card:"+card)
	form := func(n sdui.Node) bool { return len(cardsOf(n, "choice")) == 1 }
	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, form)

	entry := map[string]any{"id": card, "title": "#12 Add a login", "text": "Which store?", "session": asking, "request": "elicitation-1"}
	c.setNeeds(t, entry)
	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, func(n sdui.Node) bool {
		return !form(n) && strings.Contains(sheetText(n), "Claude asks you: answer on the card")
	})

	delete(entry, "request")
	c.setNeeds(t, entry)
	c.f.h.WaitSlot(t, c.workspace, factoryChatSlot, form)
}
