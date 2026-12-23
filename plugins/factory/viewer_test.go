package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/id"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type watchEnv struct {
	*peopleEnv
	card  Card
	theKV *memKV
	state string
	their *screenEnv
}

func newWatchEnv(t *testing.T, dirs ...string) *watchEnv {
	e := &watchEnv{peopleEnv: newPeopleEnv(t), theKV: newMemKV(), state: t.TempDir()}
	e.card = e.pullEnv.card(e.b, "architect", "Paint the door", e.clk.now())
	e.a.docDirs = func(context.Context, string) []string { return dirs }
	e.share(e.b)
	e.opens2()
	return e
}

func (e *watchEnv) opens2() {
	host, ui := &fakeHost{pages: map[string]string{}, dots: map[string]int{}}, &fakeUI{trees: map[string]sdui.Node{}}
	mine := os.Getenv("CLUBMATE_PLUGIN_STATE_DIR")
	e.t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", e.state)
	a := e.openWith(e.theKV, "mac-2", newFakeExecutor(), host, ui)
	e.t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", mine)
	e.their = &screenEnv{pullEnv: &pullEnv{t: e.t, kv: e.theKV, host: host, a: a}, ui: ui}
}

func (e *watchEnv) user(id string, args any) (any, error) {
	raw, err := json.Marshal(args)
	require.NoError(e.t, err)
	return e.their.a.command(e.t.Context(), nil, pluginsdk.CommandRun{ID: id, WorkspaceID: testWS, Args: raw})
}

func (e *watchEnv) asks() string {
	e.t.Helper()
	made, err := e.a.invite(e.t.Context(), testWS, e.b.ID)
	require.NoError(e.t, err)
	out, err := e.user(cmdid.FactoryTeamJoin, teamConnectArgs{Link: made.Link, Name: "Anna"})
	require.NoError(e.t, err)
	require.Equal(e.t, map[string]string{"board": e.b.ID, "state": boardwire.MemberWaiting}, out)
	join := e.their.a.links.of(e.b.ID).status().Join
	testutil.Eventually(e.t, func() bool { _, _, ok := e.a.joinByNeed(testWS, joinNeed(join)); return ok }, waitFor)
	return join
}

func (e *watchEnv) joins() {
	e.t.Helper()
	join := e.asks()
	team, err := e.their.a.teams.server(e.t.Context(), e.web.URL)
	require.NoError(e.t, err)
	require.NoError(e.t, e.a.joinAnswer(e.t.Context(), testWS, e.b.ID, join, boardwire.DeviceCode(team.Public), true))
	guest := boardwire.KindPerson + "/" + e.their.a.links.of(e.b.ID).status().Person
	testutil.Eventually(e.t, func() bool { return e.there(e.b.ID)[guest] != "" && e.same(e.b.ID) }, waitFor)
	e.sees(cardPage(e.card.ID), "Paint the door")
}

func (e *watchEnv) page(id string, mac bool) sdui.Node {
	n := e.their.a.pageTreeFor(e.t.Context(), testWS, id, mac)
	require.NoError(e.t, internalsdui.Validate(n.ForSlot()))
	return n
}

func (e *watchEnv) sees(id, text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return strings.Contains(treeJSON(e.t, e.page(id, true)), text) }, waitFor)
}

func (e *watchEnv) files() []string {
	found, err := filepath.Glob(filepath.Join(e.state, sharedDir, "*", e.b.ID, "*"))
	require.NoError(e.t, err)
	return found
}

func TestAPersonSeesTheBoardOnlyAfterTheOwnerLetsThemIn(t *testing.T) {
	e := newWatchEnv(t)
	join := e.asks()
	page := boardPage(e.b.ID)
	assert.True(t, hasText(e.page(page, true), textStaysHere))
	assert.Empty(t, e.files())

	team, err := e.their.a.teams.server(t.Context(), e.web.URL)
	require.NoError(t, err)
	require.NoError(t, e.a.joinAnswer(t.Context(), testWS, e.b.ID, join, boardwire.DeviceCode(team.Public), true))
	e.sees(page, "Paint the door")
	e.sees(page, "Nori’s board · you watch")
	e.post(e.card.ID, "The colour is blue")
	e.sees(cardPage(e.card.ID), "The colour is blue")

	require.NoError(t, e.a.personRemove(t.Context(), testWS, e.b.ID, team.Person))
	e.sees(page, textNotOnBoard)
	assert.True(t, hasText(e.page(cardPage(e.card.ID), true), textGone))
	testutil.Eventually(t, func() bool { return len(e.files()) == 0 }, waitFor)
	_, err = e.user(cmdid.FactoryTeamLeave, forgetArgs{Board: e.b.ID})
	require.NoError(t, err)
	assert.True(t, hasText(e.page(page, true), textGone))
}

func TestAClosedRequestAndABoardTakenBackSayIt(t *testing.T) {
	e := newWatchEnv(t)
	join := e.asks()
	page := boardPage(e.b.ID)
	require.NoError(t, e.a.joinAnswer(t.Context(), testWS, e.b.ID, join, "", false))
	e.sees(page, "This request is closed")

	e.joins()
	require.NoError(t, e.a.shareReturn(t.Context(), testWS, e.b.ID))
	e.sees(page, "Nori took this board back at ")
}

func TestAViewerWithoutAServerShowsTheLastState(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	testutil.Eventually(t, func() bool { return len(e.files()) == 1 }, waitFor)
	e.their.a.stopWork()
	e.link.mu.Lock()
	e.link.refuse = func(string) bool { return true }
	e.link.mu.Unlock()

	e.opens2()
	page := boardPage(e.b.ID)
	e.sees(page, "Paint the door")
	e.sees(page, "No connection to 127.0.0.1:")
	assert.Contains(t, treeJSON(t, e.page(page, false)), "This is the board as it was at ")
	_, err := e.user(cmdid.FactoryTeamLeave, forgetArgs{Board: e.b.ID})
	require.Error(t, err)
	e.sees(page, "Paint the door")

	e.link.mu.Lock()
	e.link.refuse = nil
	e.link.mu.Unlock()
	testutil.Eventually(t, func() bool { return !strings.Contains(treeJSON(t, e.page(page, true)), "No connection") }, waitFor)
}

func TestAViewerSaysAtOnceThatTheServerWentAway(t *testing.T) {
	e := newWatchEnv(t)
	e.their.a.links.pace.poll = time.Hour
	e.joins()
	e.post(e.card.ID, "The stream is on")
	e.sees(cardPage(e.card.ID), "The stream is on")
	e.link.mu.Lock()
	e.link.refuse = func(string) bool { return true }
	e.link.mu.Unlock()
	e.web.CloseClientConnections()
	e.sees(boardPage(e.b.ID), "No connection to 127.0.0.1:")
}

func TestAViewerRunsNoCommand(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	for range 2 {
		v := e.their.a.links.of(e.b.ID).viewer()
		require.NotNil(t, v)
		for _, all := range []map[string]commandFunc{commands, teamCommands} {
			for name := range all {
				_, err := v.command(t.Context(), nil, pluginsdk.CommandRun{ID: name, WorkspaceID: testWS, Args: json.RawMessage(`{}`)})
				assert.ErrorIs(t, err, errWatchOnly, name)
			}
		}
		require.ErrorIs(t, v.store.guard(t.Context(), testWS, e.b.ID), errWatchOnly)
		_, err := v.store.mutateCard(t.Context(), testWS, e.card.ID, func(c *Card) error { c.Title = "x"; return nil })
		require.ErrorIs(t, err, errWatchOnly)
		_, err = v.tl.append(t.Context(), testWS, e.card.ID, Entry{Kind: entryPost, By: userLocal, Text: "x"})
		require.ErrorIs(t, err, errWatchOnly)
		testutil.Eventually(t, func() bool { return len(e.files()) == 1 }, waitFor)
		e.their.a.stopWork()
		e.opens2()
		e.sees(cardPage(e.card.ID), "Paint the door")
	}
}

func TestAnAgentSeesNoSharedBoard(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	before := e.there(e.b.ID)
	args, err := json.Marshal(map[string]any{"board": e.b.ID, "card": e.card.ID, "step": "architect", "text": "hello", "title": "New", "to": "dev", "next": "dev", "notes": "done", "why": "x", "kind": "approve"})
	require.NoError(t, err)
	for name := range commands {
		if name == cmdid.FactoryImport || name == cmdid.FactoryBoardNew || name == cmdid.FactoryAgentWrite {
			continue
		}
		for _, agent := range []bool{true, false} {
			out, err := e.their.a.command(t.Context(), nil, pluginsdk.CommandRun{ID: name, WorkspaceID: testWS, Args: args, Agent: agent, Caller: map[bool]string{true: "agt_1"}[agent]})
			raw, _ := json.Marshal(out)
			text := string(raw)
			if err != nil {
				text += err.Error()
			}
			assert.NotContains(t, text, e.card.Title, name)
			assert.NotContains(t, text, `"`+e.b.ID+`"`, name)
		}
	}
	assert.Equal(t, before, e.there(e.b.ID))
	assert.Empty(t, e.their.a.store.boards(testWS))
}

func actionsOf(n sdui.Node) []string {
	var out []string
	for _, x := range findNodes(n, func(sdui.Node) bool { return true }) {
		if action, _ := x.Props["action"].(string); action != "" {
			out = append(out, action)
		}
		for event := range x.On {
			out = append(out, "on:"+event)
		}
		for bind := range x.Bind {
			out = append(out, "bind:"+bind)
		}
		items, _ := x.Props["items"].([]sdui.Item)
		for _, it := range items {
			if it.Shortcut != "" {
				out = append(out, "shortcut:"+it.Shortcut)
			}
			for _, m := range it.Menu {
				out = append(out, m.Action)
			}
		}
		keys, _ := x.Props["keys"].([]string)
		for _, k := range keys {
			out = append(out, "key:"+k)
		}
		if x.Fallback != nil {
			out = append(out, actionsOf(*x.Fallback)...)
		}
	}
	return out
}

func TestPrunedPagesHoldOnlyListedActions(t *testing.T) {
	e := newWordsEnv(t)
	var ok []string
	ok = append(ok, watchedActions...)
	for _, k := range watchedKeys {
		ok = append(ok, "key:"+k)
	}
	refused := map[string]bool{}
	for _, page := range e.pages() {
		for _, mac := range []bool{true, false} {
			for _, action := range actionsOf(e.tree(e.view, page, mac)) {
				assert.Contains(t, ok, action, page)
			}
			for _, action := range actionsOf(e.owner.pageTreeFor(t.Context(), testWS, page, mac)) {
				if slices.Contains(ok, action) || strings.Contains(action, ":") || refused[action] {
					continue
				}
				refused[action] = true
				_, err := e.view.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Action: action, Value: json.RawMessage(`"x"`)}, page, mac)
				assert.ErrorIs(t, err, errWatchOnly, action)
			}
		}
	}
	assert.NotEmpty(t, refused)
	for _, page := range e.pages() {
		text := string(asJSON(t, e.tree(e.view, page, true)))
		for _, cost := range []string{textNoUsage, textNoRecord, atRates, `"period"`} {
			assert.NotContains(t, text, cost, "%s: what a card costs stays with its owner", page)
		}
	}
	_, err := e.view.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Action: actionKey, Value: json.RawMessage(`"n"`)}, boardPage(e.b.ID), true)
	require.NoError(t, err)
}

func TestTheTeamPageOfAWatcherKeepsEachRoleAndItsAgents(t *testing.T) {
	e := newWordsEnv(t)
	page := teamPage(e.b.ID)
	for _, mac := range []bool{true, false} {
		owner, theirs := e.tree(e.owner, page, mac), e.tree(e.view, page, mac)
		rows := listItems(t, theirs, page+"/roles")
		for _, it := range listItems(t, owner, page+"/roles") {
			if it.Section || it.Grid == nil || it.Grid.Column == 2 {
				continue
			}
			i := slices.IndexFunc(rows, func(r sdui.Item) bool {
				return r.ID == strings.ReplaceAll(it.ID, string(userLocal), "person:"+testOwner)
			})
			if !assert.GreaterOrEqual(t, i, 0, it.ID) {
				continue
			}
			assert.Equal(t, it.Grid.Change != "", rows[i].Grid.Change != "", "%s stays the head of its group", it.ID)
			assert.Equal(t, it.Grid.Still, rows[i].Grid.Still, it.ID)
			assert.True(t, rows[i].Grid.Still || rows[i].Grid.Plain, it.ID)
		}
		assert.False(t, slices.ContainsFunc(rows, func(r sdui.Item) bool { return r.Grid != nil && r.Grid.Column == 2 }))
	}
}

func TestTwoMacsKeepTheirOwnHistory(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	board, card, team := boardPage(e.b.ID), cardPage(e.card.ID), teamPage(e.b.ID)
	open := func(s *screenEnv, from, to string) {
		_, err := s.event(from, actionOpen, to)
		require.NoError(t, err)
	}
	open(e.s, pageNeeds, board)
	open(e.s, board, team)
	open(e.their, pageNeeds, card)

	target, _ := e.a.back(testWS, team)
	assert.Equal(t, board, target)
	target, _ = e.their.a.back(testWS, card)
	assert.Equal(t, pageNeeds, target)
	_, drawn := e.their.ui.tree(viewSlot(team))
	assert.False(t, drawn)
}

func TestALinkOutlivesItsWorkspace(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	home := "ws_home"
	e.their.a.workspaces = func(context.Context) ([]contract.Workspace, error) {
		return []contract.Workspace{{ID: "ws_other"}, {ID: home, Home: true}}, nil
	}
	_, err := e.user(cmdid.FactoryTeamShow, teamShowArgs{Board: e.b.ID, Into: "ws_nope"})
	require.ErrorIs(t, err, errNoWorkspace)

	e.their.a.busEvent(t.Context(), nil, "", pluginsdk.Event{Topic: contract.TopicWorkspaceDeleted, Payload: json.RawMessage(`{"workspace":"` + testWS + `"}`)})

	assert.Contains(t, treeJSON(t, e.their.a.pageTree(t.Context(), home, cardPage(e.card.ID))), "Paint the door")
	assert.Equal(t, textGone, e.their.a.pageTree(t.Context(), testWS, cardPage(e.card.ID)).Props["text"])
	e.their.a.stopWork()
	e.opens2()
	testutil.Eventually(t, func() bool { w := e.their.a.links.of(e.b.ID); return w != nil && w.status().Workspace == home }, waitFor)
}

func TestTheGatePageOfAWatcherShowsItsDocuments(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitIn(t, dir, "init", "-q")
	e := newWatchEnv(t, dir)
	plan := writeFile(t, filepath.Join(dir, "plan.md"), "# The plan of the door")
	c := e.a.testCard(t, e.b, "merge", stateWaitsForApproval)
	_, _, err = e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
		put(Request{Step: "merge", Kind: requestGate, To: userLocal, Decider: userLocal, Created: e.clk.now()})
		return nil
	})
	require.NoError(t, err)
	_, err = e.a.tl.append(t.Context(), testWS, c.ID, Entry{Kind: entryPost, By: "agent:fa_1", Step: "merge", Text: "See `" + plan + "`"})
	require.NoError(t, err)
	e.joins()

	e.sees(gatePage(e.b.ID, "merge", c.ID), "The plan of the door")
}

func TestTheKeyLineNamesTheDocumentKeyOnlyWhenOneOpens(t *testing.T) {
	line := func(docs ...shownDoc) string { return pageKeyLine("Esc back", docsNode("gate", docs), "gate") }
	locked := shownDoc{Path: noPaperPrefix + "0", Title: "a", Closed: true}
	assert.Equal(t, "Esc back", line(locked))
	assert.Equal(t, "V open document · Esc back", line(locked, shownDoc{Path: "b", Title: "b"}))
}

func TestTwoDocumentsKeepTheirOwnImages(t *testing.T) {
	dirs := make([]string, 2)
	for i := range dirs {
		dir, err := filepath.EvalSymlinks(t.TempDir())
		require.NoError(t, err)
		gitIn(t, dir, "init", "-q")
		dirs[i] = dir
	}
	e := newWatchEnv(t, dirs...)
	paint := func(i int, colour string) string {
		writeFile(t, filepath.Join(dirs[i], "img", "a.png"), "\x89PNG\r\n\x1a\n"+colour)
		return writeFile(t, filepath.Join(dirs[i], "plan.md"), "# Plan "+strconv.Itoa(i)+"\n\n![door](img/a.png)\n")
	}
	one, two := paint(0, "red"), paint(1, "blue")
	step := func(n string, path string) {
		_, err := e.a.tl.append(t.Context(), testWS, e.card.ID, Entry{Kind: entryPost, By: "agent:fa_1", Step: n, Text: "See `" + path + "`"})
		require.NoError(t, err)
	}
	step("architect", one)
	step("analyst", two)
	e.joins()
	papers := func() map[string]string {
		out := map[string]string{}
		v := e.their.a.links.of(e.b.ID).viewer()
		for key, docs := range v.guest.docs {
			for _, d := range docs {
				if d.Tree != "" {
					out[strings.TrimPrefix(key, e.card.ID+"/")] = d.Tree
				}
			}
		}
		return out
	}
	testutil.Eventually(t, func() bool { return len(papers()) == 2 }, waitFor)
	first := papers()
	require.NotEqual(t, first["architect"], first["analyst"])
	image := func(tree string) string {
		_, err := e.their.event(cardPage(e.card.ID), actionOpenDoc, tree)
		require.NoError(t, err)
		sent := e.their.host.sentTo(cmdid.DocsOpen)
		args := sent[len(sent)-1].Args.(map[string]string)
		assert.Equal(t, "Nori’s board", args["from"])
		raw, err := os.ReadFile(filepath.Join(filepath.Dir(args["path"]), "img", "a.png"))
		require.NoError(t, err)
		return string(raw[8:])
	}
	assert.Equal(t, "red", image(first["architect"]))
	assert.Equal(t, "blue", image(first["analyst"]))

	paint(0, "green")
	e.post(e.card.ID, "The door is green now")
	testutil.Eventually(t, func() bool { return papers()["architect"] != first["architect"] }, waitFor)
	assert.Equal(t, "green", image(papers()["architect"]))
	assert.NoDirExists(t, filepath.Join(e.state, sharedDir, serverHash(e.web.URL), e.b.ID, first["architect"]))
}

func TestAHostileBoardHarmsOnlyItself(t *testing.T) {
	e := newWordsEnv(t)
	w := e.view.links.of(e.b.ID)
	lk := w.status().link
	v := w.viewer()
	at := e.owner.now()
	base := []boardwire.Body{v.wireBoard()}
	good := boardwire.Card{ID: id.New("fc"), Board: e.b.ID, Title: strings.Repeat("ж", 400), Step: "dev", State: stateQueued, Since: at.Add(1000 * time.Hour), Requester: "person:" + testOwner}
	bad := good
	bad.ID = "../../etc"

	got, err := newViewer(e.view, lk, append(slices.Clone(base), good, bad))
	require.NoError(t, err)
	cards := got.store.cards(testWS, e.b.ID)
	require.Len(t, cards, 1)
	assert.Len(t, []rune(cards[0].Title), maxTitle)
	assert.Equal(t, at, cards[0].Since)

	turned := good
	turned.Title = "\u202eA \u2066title\u0007 👩\u200d💻"
	got, err = newViewer(e.view, lk, append(slices.Clone(base), turned))
	require.NoError(t, err)
	assert.Equal(t, "A title 👩\u200d💻", got.store.cards(testWS, e.b.ID)[0].Title)

	many := slices.Clone(base)
	for range mostViewCards + 1 {
		c := good
		c.ID = id.New("fc")
		many = append(many, c)
	}
	_, err = newViewer(e.view, lk, many)
	require.ErrorIs(t, err, errBoardTooLarge)
	broken := v.wireBoard()
	broken.Steps[0].Column = "nowhere"
	_, err = newViewer(e.view, lk, []boardwire.Body{broken})
	require.ErrorIs(t, err, errBoardBroken)
	newer := v.wireBoard()
	newer.MinReader = boardwire.Protocol + 1
	_, err = newViewer(e.view, lk, []boardwire.Body{newer})
	require.ErrorIs(t, err, errBoardNewer)
}

func (a *app) wireBoard() boardwire.Board {
	for _, d := range a.guest.main.links.of(a.guest.board).bodies {
		if b, ok := d.body.(boardwire.Board); ok {
			b.Steps = slices.Clone(b.Steps)
			return b
		}
	}
	return boardwire.Board{}
}

func TestAViewerRefusesABoardThatGrowsInMemory(t *testing.T) {
	grown := func(count int, body string) map[string]boardwire.Record {
		out := map[string]boardwire.Record{}
		for i := range count {
			key := "docs/" + strconv.Itoa(i)
			out[key] = boardwire.Record{Key: key, Body: []byte(body)}
		}
		return out
	}
	items := func(n int) string { return `{"docs":[` + strings.Repeat("{},", n) + `{}]}` }

	assert.True(t, tooLarge(grown(1, items(1_000_000))), "one body with a million of empty items")
	assert.True(t, tooLarge(grown(400_000, "1")), "very many small records")
	assert.False(t, tooLarge(grown(5_000, `{"text":"`+strings.Repeat("Words, and more words. ", 40)+`"}`)), "a big honest board")
}
