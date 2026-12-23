package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/shortcuttest"
)

func asJSON(t *testing.T, v any) json.RawMessage {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return raw
}

func (e *peopleEnv) says(id, text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool {
		e.a.prepare(e.t.Context(), testWS, id)
		return strings.Contains(treeJSON(e.t, e.tree(id, true)), text) && strings.Contains(treeJSON(e.t, e.tree(id, false)), text)
	}, waitFor)
}

func (e *peopleEnv) press(id, button, action string, value any) {
	e.t.Helper()
	require.NotEmpty(e.t, findNodes(e.tree(id, true), func(n sdui.Node) bool { return n.ID == button && n.Props["disabled"] == nil }), "no live button %s", button)
	raw := asJSON(e.t, value)
	_, err := e.a.uiEvent(e.t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(id), NodeID: button, Action: action, Value: raw})
	require.NoError(e.t, err)
}

func (e *peopleEnv) dead(on bool) {
	e.link.mu.Lock()
	defer e.link.mu.Unlock()
	e.link.refuse = func(string) bool { return on }
}

func (e *peopleEnv) hostLink() string {
	link, err := e.srv.HostLink(e.t.Context())
	require.NoError(e.t, err)
	return strings.Replace(link, "https://boards.example.com", e.web.URL, 1)
}

func sideRow(a *app, id string) (sdui.Item, bool) {
	items, _ := a.homeTree(testWS).Props["items"].([]sdui.Item)
	for _, it := range items {
		if it.ID == id {
			return it, true
		}
	}
	return sdui.Item{}, false
}

func TestEveryPageKindIsKnownEverywhere(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	board := scope{boards: map[string]bool{e.b.ID: true}}
	for id, want := range map[string]struct{ name, back, mark string }{
		pageLink:           {"Open a team link", "", pageLink},
		movePage(boardNew): {"Move a board", "", movePage(boardNew)},
		movePage(e.b.ID):   {"Move to a server", boardPage(e.b.ID), boardPage(e.b.ID)},
		serverPage(e.b.ID): {serverTitle(e.web.URL), boardPage(e.b.ID), boardPage(e.b.ID)},
	} {
		assert.True(t, pageIDForm.MatchString(id), id)
		assert.True(t, e.a.pageExists(testWS, id), id)
		assert.True(t, board.covers(id), id)
		assert.Equal(t, want.name, e.a.pageName(testWS, id), id)
		assert.Equal(t, want.back, e.a.defaultBack(testWS, id), id)
		assert.Equal(t, want.back == "", isPlace(id), id)
		assert.Equal(t, want.back != "", isDetail(id), id)
		e.a.arrive(testWS, id)
		assert.Equal(t, want.mark, e.a.sidebarMark(testWS), id)
		assert.NotEmpty(t, e.a.keyLine(testWS, id), id)
		for _, mac := range []bool{true, false} {
			assert.False(t, hasText(e.tree(id, mac), textGone), id)
		}
	}
	assert.False(t, e.a.pageExists(testWS, movePage("fb_none")))
	assert.False(t, e.a.pageExists(testWS, serverPage("fb_none")))
}

func TestOneStatusLineTheWorstFirst(t *testing.T) {
	all := statusFacts{Removed: true, TooOld: true, Stopped: true, NoServer: true, OwnerOff: true, Uploading: true}
	var got []string
	for _, off := range []*bool{&all.Removed, &all.TooOld, &all.Stopped, &all.NoServer, &all.OwnerOff, &all.Uploading} {
		got = append(got, all.worst())
		*off = false
	}
	assert.Equal(t, []string{statusRemoved, statusTooOld, statusStopped, statusNoServer, statusOwnerOff, statusUploading}, got)
	assert.Empty(t, all.worst())
}

func TestALinkIsReadWithoutACallAndConnectsOnlyWhenPressed(t *testing.T) {
	e := newPeopleEnv(t)
	host := e.hostLink()
	e.s.show(pageLink)
	joins := e.link.count(boardwire.PathJoin)

	_, err := e.s.event(pageLink, actionLinkText, "https://boards.example.com/wiki")
	require.NoError(t, err)
	e.says(pageLink, textNotALink)
	e.press(pageLink, pageLink+"/clear", actionLinkClear, nil)
	_, err = e.s.event(pageLink, actionLinkText, host)
	require.NoError(t, err)
	e.says(pageLink, serverTitle(e.web.URL)+" is your team server.")
	shortcuttest.RequireDeclared(t, e.tree(pageLink, true), e.tree(movePage(e.b.ID), true))
	assert.Equal(t, joins, e.link.count(boardwire.PathJoin))

	e.press(pageLink, pageLink+"/form/go", actionLinkGo, map[string]string{pageLink + "/form/name": "Nori"})
	testutil.Eventually(t, func() bool { return e.s.last() == viewSlot(movePage(boardNew)) }, waitFor)
	e.says(movePage(boardNew), e.b.Title)
	_, err = e.a.store.addBoard(t.Context(), testWS, developmentBoard())
	require.NoError(t, err)
	_, err = e.s.event(movePage(boardNew), actionKey, "down")
	require.NoError(t, err)
	_, err = e.s.event(movePage(boardNew), actionKey, "return")
	require.NoError(t, err)
	assert.Equal(t, viewSlot(moveStops(e.a.boardsHere(testWS))[1]), e.s.last())

	_, err = e.s.event(pageLink, actionLinkText, host)
	require.NoError(t, err)
	e.press(pageLink, pageLink+"/form/go", actionLinkGo, map[string]string{pageLink + "/form/name": "Nori"})
	e.says(pageLink, "This link was already used.")
}

func TestAPhoneGoesOnFromTheLinkInPlace(t *testing.T) {
	e := newPeopleEnv(t)
	host := e.hostLink()
	_, err := e.s.phoneEvent(pageLink, actionLinkText, host)
	require.NoError(t, err)
	_, err = e.s.phoneEvent(pageLink, actionLinkGo, map[string]string{pageLink + "/form/name": "Nori"})
	require.NoError(t, err)
	e.shows(pageLink, false, "Which board?")
	out, err := e.s.phoneEvent(pageLink, actionOpen, movePage(e.b.ID))
	require.NoError(t, err)
	assert.Equal(t, openPage(movePage(e.b.ID)), out)
}

func TestABoardMovesFromItsPageAndComesBack(t *testing.T) {
	e := newPeopleEnv(t)
	c := e.card(e.b, "architect", "Paint the door", e.clk.now())
	e.post(c.ID, "The colour is blue")
	move, server := movePage(e.b.ID), serverPage(e.b.ID)
	row, ok := sideRow(e.a, movePage(boardNew))
	require.True(t, ok)
	assert.Equal(t, "Move a board here…", row.Label)

	e.says(move, "1 card with its thread and history, and no documents")
	release := e.link.hold(boardwire.MethodBoardOpen)
	e.press(move, move+"/form/go", actionMoveBoard, map[string]any{})
	e.says(move, "1 of 1 card is on the server.")
	release()
	e.says(move, e.b.Title+" is on "+serverTitle(e.web.URL))
	e.says(move, "The same as on this Mac.")
	e.says(server, "Everything, last at ")
	_, ok = sideRow(e.a, movePage(boardNew))
	assert.False(t, ok)

	e.press(server, server+"/return", actionTakeBack, nil)
	testutil.Eventually(t, func() bool { _, ok := e.a.store.share(testWS, e.b.ID); return !ok }, waitFor)
	e.says(server, e.b.Title+" is only on this Mac.")
}

func TestADeadServerCanBeLeftAlone(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	page := serverPage(e.b.ID)
	e.dead(true)
	e.says(page, " does not answer since ")
	e.says(boardPage(e.b.ID), "Agents go on working.")
	e.press(page, page+"/alone", actionTakeAlone, nil)
	testutil.Eventually(t, func() bool { _, ok := e.a.store.share(testWS, e.b.ID); return !ok }, waitFor)
}

func TestAnIgnoredFolderIsOpenedOnlyByTheUser(t *testing.T) {
	repo := filepath.Join(t.TempDir(), "app")
	require.NoError(t, os.MkdirAll(repo, 0o755))
	gitIn(t, repo, "init", "-q")
	writeFile(t, filepath.Join(repo, ".gitignore"), "build/\n")
	paths := []string{writeFile(t, filepath.Join(repo, "build", "design", "card-1", "final.md"), "# Final"), writeFile(t, filepath.Join(repo, "docs", "plan.md"), "# Plan")}

	e := newPeopleEnv(t)
	e.a.docDirs = func(context.Context, string) []string { return []string{repo} }
	c, _ := e.a.waitAtGate(t, e.b)
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error {
		c.Attachments = []Attachment{{Path: paths[0], Title: "Final"}, {Path: paths[1], Title: "Plan"}}
		return nil
	})
	require.NoError(t, err)
	move, gate := movePage(e.b.ID), gatePage(e.b.ID, c.Step, c.ID)
	e.says(move, "Also 1 document from app/build/design")
	e.press(move, move+"/form/go", actionMoveBoard, map[string]any{})
	e.live(e.b.ID)
	e.a.prepare(t.Context(), testWS, gate)
	e.says(gate, "docs/plan.md · on the board")
	e.says(gate, "Only on this Mac, in app/build/design")

	e.press(gate, gate+"/share/"+e.b.ID+"/app/build/design", actionFolder, nil)
	e.says(gate, "build/design/card-1/final.md · on the board")
	page := serverPage(e.b.ID)
	e.press(page, page+"/stop/"+e.b.ID+"/app/build/design", actionFolder, nil)
	testutil.Eventually(t, func() bool { sh, _ := e.a.store.share(testWS, e.b.ID); return len(sh.Folders) == 0 }, waitFor)
}

func TestAStoppedBoardSaysWhereItRunsAndCanBeTaken(t *testing.T) {
	e := newPeopleEnv(t)
	_, err := e.a.store.addCard(t.Context(), testWS, Card{Board: e.b.ID, Title: "Mine", Step: "qa", State: stateBlocked, Requester: userLocal})
	require.NoError(t, err)
	e.share(e.b)
	first, page := e.a, boardPage(e.b.ID)
	e.a = e.open(e.kv.copy(), "mac-2", newFakeExecutor())
	e.says(page, "This board runs on MacBook mac-1")
	e.press(page, page+"/status/take", actionTake, nil)
	testutil.Eventually(t, func() bool { state, _ := e.a.engineState(testWS, e.b.ID); return state == engineRuns }, waitFor)

	e.a = first
	e.says(page, e.b.Title+" runs on another Mac now")
	e.press(page, page+"/status/forget", actionForget, nil)
	testutil.Eventually(t, func() bool { _, ok := sideRow(e.a, page); return !ok }, waitFor)
	assert.Empty(t, e.a.myIdeas(testWS))

	e.says(pageLink, "Removed from this Mac")
	e.press(pageLink, pageLink+removedShow+e.b.ID, actionForget, nil)
	testutil.Eventually(t, func() bool { _, ok := sideRow(e.a, page); return ok }, waitFor)
	assert.Len(t, e.a.myIdeas(testWS), 1)
}

func TestABoardThatRunsElsewhereOffersNoDecision(t *testing.T) {
	e := newPeopleEnv(t)
	c := e.a.testCard(t, e.b, "merge", stateWaitsForApproval)
	_, _, err := e.a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
		put(Request{Step: "merge", Kind: requestGate, To: userLocal, Decider: userLocal, Created: e.clk.now()})
		return nil
	})
	require.NoError(t, err)
	e.share(e.b)
	gate := gatePage(e.b.ID, "merge", c.ID)
	require.Contains(t, actionsOf(e.tree(gate, true)), actionApprove)
	e.a.stopEngine(t.Context(), testWS, e.b.ID, stopMoved)

	for _, page := range []string{gate, boardPage(e.b.ID), cardPage(c.ID), teamPage(e.b.ID)} {
		e.says(page, " runs on another Mac")
		for _, action := range actionsOf(e.tree(page, true)) {
			if key, ok := strings.CutPrefix(action, "key:"); ok {
				assert.Contains(t, watchedKeys, key, page)
			} else {
				assert.Contains(t, append([]string{actionTake, actionForget}, watchedActions...), action, page)
			}
		}
	}
	e.s.do(gate, actionKey, "a")
	assert.Equal(t, stateWaitsForApproval, e.cardNow(c.ID).State)
	assert.Equal(t, "Esc back", e.a.keyLine(testWS, gate))
	assert.NotContains(t, e.a.keyLine(testWS, teamPage(e.b.ID)), "open")
	assert.NotContains(t, treeJSON(t, e.tree(boardPage(e.b.ID), true)), "from automation")
}

func TestALineUnderTheHeaderKeepsTheFieldUnderIt(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	page := teamPage(e.b.ID)
	under := func(n sdui.Node) (ids []string) {
		withHeader(n, func(children []sdui.Node, i int) []sdui.Node {
			for _, c := range children[i+1:] {
				if c.Type != "tabs" && c.ID != "" {
					ids = append(ids, c.ID)
				}
			}
			return children
		})
		return ids
	}
	before := under(e.tree(page, true))
	require.NotEmpty(t, before)

	e.dead(true)
	e.says(page, " does not answer since ")
	assert.Equal(t, before, under(e.tree(page, true)))
}

func TestAWaitingPersonSendsTheCodeAndAnEndedBoardLeavesTheList(t *testing.T) {
	e := newWatchEnv(t)
	join := e.asks()
	page := boardPage(e.b.ID)
	row, _ := sideRow(e.their.a, page)
	assert.Equal(t, []string{"New board", "waits for the owner"}, []string{row.Label, row.Caption})
	team, err := e.their.a.teams.server(t.Context(), e.web.URL)
	require.NoError(t, err)
	code := boardwire.DeviceCode(team.Public)
	e.sees(page, code)
	shortcuttest.RequireDeclared(t, e.page(page, true))
	e.dead(true)
	e.sees(page, "does not answer. The request stays there.")
	e.dead(false)
	testutil.Eventually(t, func() bool { return !strings.Contains(treeJSON(t, e.page(page, true)), "does not answer") }, waitFor)

	require.NoError(t, e.a.joinAnswer(t.Context(), testWS, e.b.ID, join, code, true))
	testutil.Eventually(t, func() bool { row, _ := sideRow(e.their.a, page); return row.Caption == "Nori’s board" }, waitFor)
	require.NoError(t, e.a.personRemove(t.Context(), testWS, e.b.ID, team.Person))
	e.sees(page, "You are no longer on this board.")
	assert.True(t, e.their.published(page), "the Mac goes to another page when this one is not in the list")
	_, err = e.their.event(page, actionLeave, nil)
	require.NoError(t, err)
	_, ok := sideRow(e.their.a, page)
	assert.False(t, ok)
	assert.Equal(t, viewSlot(pageNeeds), e.their.last())
}

func TestAWatcherSeesThatTheOwnersMacIsAway(t *testing.T) {
	e := newWatchEnv(t)
	e.joins()
	w := e.their.a.links.of(e.b.ID)
	w.mu.Lock()
	w.away, w.link.LastSeen = true, e.clk.now().Add(-time.Hour)
	w.mu.Unlock()
	assert.Contains(t, treeJSON(t, e.their.a.pageTree(t.Context(), testWS, boardPage(e.b.ID))), "Nori’s Mac is offline since ")
}

func TestATeamLinkFromOutsideOnlyFillsTheField(t *testing.T) {
	e := newPeopleEnv(t)
	run := func(caller string) error {
		_, err := e.a.command(t.Context(), nil, pluginsdk.CommandRun{ID: cmdid.FactoryTeamLink, WorkspaceID: testWS, Caller: caller, Args: asJSON(t, map[string]string{"link": "clubmate://board?server=https%3A%2F%2Fboards.example.com#q3Vt8mZr1LxYw6Kd0sNfPA"})})
		return err
	}
	require.Error(t, run("agt_1"))
	joins := e.link.count(boardwire.PathJoin)
	require.NoError(t, run(""))
	assert.Equal(t, viewSlot(pageLink), e.s.last())
	e.says(pageLink, "An invitation to a board on boards.example.com.")
	assert.Equal(t, joins, e.link.count(boardwire.PathJoin))
}

func TestFoldersOfTwoReposAreNeverOneChoice(t *testing.T) {
	top := t.TempDir()
	reasons := map[string]string{}
	for _, repo := range []string{"a/app", "b/app", "site"} {
		dir := filepath.Join(top, repo)
		require.NoError(t, os.MkdirAll(dir, 0o755))
		gitIn(t, dir, "init", "-q")
		reasons[writeFile(t, filepath.Join(dir, "build", "design", "x.md"), "# X")] = notIgnored
	}
	folders := ignoredFolders(reasons)
	require.Len(t, folders, 3)
	labels := []string{folders[0].Label, folders[1].Label, folders[2].Label}
	assert.ElementsMatch(t, []string{filepath.Join(top, "a/app/build/design"), filepath.Join(top, "b/app/build/design"), "site/build/design"}, labels)
}

func TestOnlyTheUserTypesALink(t *testing.T) {
	e := newPeopleEnv(t)
	for _, ev := range []pluginsdk.UIEvent{{Agent: true}, {Caller: "agt_1"}} {
		ev.WorkspaceID, ev.Slot, ev.Action, ev.Value = testWS, viewSlot(pageLink), actionLinkText, asJSON(t, "https://boards.example.com/join#q3Vt8mZr1LxYw6Kd0sNfPA")
		_, err := e.a.uiEvent(t.Context(), nil, ev)
		require.ErrorIs(t, err, errUserOnlyTeam)
	}
	assert.Empty(t, e.a.form(testWS, pageLink).Code)
}
