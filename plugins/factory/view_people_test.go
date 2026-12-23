package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

type peopleEnv struct {
	*teamEnv
	s *screenEnv
	b Board
}

func newPeopleEnv(t *testing.T) *peopleEnv {
	e := newTeamEnv(t)
	return &peopleEnv{teamEnv: e, s: &screenEnv{pullEnv: e.pullEnv, ui: e.ui}, b: e.board()}
}

func (e *peopleEnv) tree(id string, mac bool) sdui.Node {
	n := e.a.pageTreeFor(e.t.Context(), testWS, id, mac)
	require.NoError(e.t, internalsdui.Validate(n.ForSlot()))
	return n
}

func (e *peopleEnv) shows(id string, mac bool, text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return hasText(e.tree(id, mac), text) }, waitFor)
}

func hasText(n sdui.Node, text string) bool {
	return len(findNodes(n, func(x sdui.Node) bool {
		return x.Props["text"] == text || x.Props["title"] == text || x.Props["label"] == text
	})) > 0
}

func (e *peopleEnv) row(id string) sdui.Item {
	e.t.Helper()
	page := teamPage(e.b.ID)
	for _, r := range listItems(e.t, e.tree(page, true), page+"/roles") {
		if r.ID == id {
			return r
		}
	}
	return sdui.Item{}
}

func (e *peopleEnv) joined(name string) (guest, string) {
	e.t.Helper()
	g := e.invited(e.b.ID, name)
	need := joinNeed(g.got.Join)
	testutil.Eventually(e.t, func() bool { _, _, ok := e.a.joinByNeed(testWS, need); return ok }, waitFor)
	return g, need
}

func TestAJoinIsOneNeedEverywhere(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	_, need := e.joined("Petr")
	page := joinPage(e.b.ID, need)

	rows := e.a.needRows(testWS, e.a.needList(testWS))
	require.Len(t, rows, 1)
	assert.Equal(t, []string{page, "Petr wants to join", "Check", "Watches · " + e.b.Title}, []string{rows[0].ID, rows[0].Label, rows[0].Detail, rows[0].Caption})
	testutil.Eventually(t, func() bool { n, _ := e.host.dot(testWS); return n == 1 }, waitFor)
	assert.Equal(t, 1, e.a.boardNeedCount(testWS, nil, e.b.ID))
	assert.True(t, hasText(e.tree(pageNeeds, true), "Petr wants to join"))
	for _, p := range []string{page, cardPage(need)} {
		for _, mac := range []bool{true, false} {
			assert.True(t, hasText(e.tree(p, mac), "Code from Petr"), p)
		}
	}
	_, err := revealCommand(e.a, t.Context(), pluginsdk.CommandRun{WorkspaceID: testWS}, revealArgs{Card: need})
	require.NoError(t, err)
	_, drawn := e.s.ui.tree(viewSlot(page))
	assert.True(t, drawn)
}

func TestTheJoinFormChecksTheCodeAndLetsThePersonIn(t *testing.T) {
	for name, at := range map[string]struct {
		mac  bool
		page func(e *peopleEnv, need string) string
	}{
		"mac":        {true, func(e *peopleEnv, need string) string { return joinPage(e.b.ID, need) }},
		"phone team": {false, func(e *peopleEnv, need string) string { return joinPage(e.b.ID, need) }},
		"phone push": {false, func(_ *peopleEnv, need string) string { return cardPage(need) }},
	} {
		t.Run(name, func(t *testing.T) {
			e := newPeopleEnv(t)
			e.share(e.b)
			g, need := e.joined("Petr")
			other, _ := e.joined("Anna")
			page := at.page(e, need)
			do := func(action string, value any) {
				send := e.s.phoneEvent
				if at.mac {
					send = e.s.event
				}
				_, err := send(page, action, value)
				require.NoError(t, err)
			}
			let := func() sdui.Node { return nodeByID(t, e.tree(page, at.mac), page+"/form/let") }

			assert.Equal(t, true, let().Props["disabled"])
			do(actionJoinCode, other.code)
			assert.Equal(t, true, let().Props["disabled"])
			e.shows(page, at.mac, "This is not the code of that Mac. Ask Petr to copy it again. If it still does not match, somebody else opened your link: refuse, and make a new one.")
			do(actionJoinCode, g.code)
			e.shows(page, at.mac, "The code matches the Mac that opened your link.")
			assert.Nil(t, let().Props["disabled"])
			do(actionJoinLet, nil)

			e.shows(page, at.mac, "Petr can read the board now.")
			assert.True(t, e.reads(g, e.b.ID))
			do(actionCloseForm, nil)
			e.a.setForm(testWS, page, pageForm{})
			assert.False(t, hasText(e.tree(cardPage(need), at.mac), "Code from Petr"))
			assert.Equal(t, "This request is closed", e.tree(cardPage(need), false).Props["text"])
		})
	}
}

func TestInviteGivesALinkAndCancelEndsIt(t *testing.T) {
	e := newPeopleEnv(t)
	page := teamPage(e.b.ID)
	e.s.do(page, actionKey, "p")
	assert.True(t, hasText(e.tree(page, true), "Connect a server…"))
	assert.Empty(t, e.row("people").ID)
	e.share(e.b)
	release := e.link.hold(boardwire.MethodInviteNew)
	defer release()

	e.s.do(page, actionInviteMake, nil)
	assert.Equal(t, "Asking…", nodeByID(t, e.tree(page, true), page+"/form/make").Props["loading"])
	e.s.do(page, actionInviteMake, nil)
	release()
	e.shows(page, true, "Send this link")

	assert.Equal(t, 1, e.link.count(boardwire.MethodInviteNew))
	link, _ := nodeByID(t, e.tree(page, true), page+"/form/copy").Props["copy"].(string)
	inv, err := boardwire.ParseInvite(link)
	require.NoError(t, err)
	id := e.a.people.of(testWS, e.b.ID).Invites[0].ID
	assert.Regexp(t, `^Not opened yet · ends \d+ \w+, \d\d:\d\d$`, e.row(rowInvite+id).Caption)
	e.s.do(page, actionInviteCancel, nil)
	e.shows(page, true, textLinkEnded)
	assert.Empty(t, e.row(rowInvite+id).ID)
	client, err := newBoardClient(e.web.URL, nil)
	require.NoError(t, err)
	_, err = client.join(t.Context(), boardwire.JoinArgs{Code: inv.Code, Name: "Petr", Kind: boardwire.DeviceMac, Device: "MacBook Air", Key: make([]byte, 32)})
	assert.ErrorIs(t, err, &boardwire.Error{Code: boardwire.CodeLinkCancelled})
}

func TestAPersonRemovedWhileTheServerIsAwayStaysInSight(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	g, _ := e.joined("Petr")
	e.letIn(e.b.ID, g)
	page, row := teamPage(e.b.ID), rowPerson+g.got.Person
	assert.Equal(t, "Watches", e.row(row).Grid.Detail)
	owner := e.row(rowPerson + e.team.Person)
	assert.Equal(t, []string{"Nori (you)", "Owner"}, []string{owner.Label, owner.Grid.Detail})
	e.link.mu.Lock()
	e.link.refuse = func(string) bool { return true }
	e.link.mu.Unlock()

	e.s.do(page, actionTeamRow, row)
	e.s.do(page, actionPersonRemove, nil)

	title := serverTitle(e.team.URL)
	e.shows(page, true, "This Mac takes nothing more from Petr. Petr can still read the board; that ends when "+title+" is back.")
	assert.Equal(t, "Can still read the board until "+title+" answers", e.row(row).Caption)
	e.link.mu.Lock()
	e.link.refuse = nil
	e.link.mu.Unlock()
	testutil.Eventually(t, func() bool { return e.row(row).ID == "" }, waitFor)
}

func TestALateAnswerDoesNotTouchTheFormThatIsOpenNow(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	page := teamPage(e.b.ID)
	e.s.do(page, actionInvite, nil)
	release := e.link.hold(boardwire.MethodInviteNew)
	defer release()
	e.s.do(page, actionInviteMake, nil)
	e.s.do(page, actionCloseForm, nil)
	e.s.do(page, actionNewAgent, nil)
	release()
	testutil.Eventually(t, func() bool { return len(e.a.people.of(testWS, e.b.ID).Invites) == 1 }, waitFor)

	e.a.stopWork()
	assert.Equal(t, formNewAgent, e.a.form(testWS, page).Kind)
}

func TestAnAgentCannotUseThePeopleForms(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	page := teamPage(e.b.ID)
	e.s.do(page, actionInvite, nil)
	_, err := e.a.uiEvent(t.Context(), nil, pluginsdk.UIEvent{WorkspaceID: testWS, Slot: viewSlot(page), Action: actionInviteMake, Value: json.RawMessage("null"), Agent: true})
	assert.ErrorIs(t, err, errUserOnlyTeam)
}

func TestMoreThanSixPeopleFoldIntoOneRow(t *testing.T) {
	e := newPeopleEnv(t)
	e.share(e.b)
	names := []string{"Vera", "Oleg", "Marta", "Kim", "Ilya", "Sam", "Jo"}
	_, err := e.a.store.mutateShare(t.Context(), testWS, e.b.ID, func(sh *boardShare) error {
		for _, name := range names {
			sh.putPerson(person{ID: "p_" + name, Name: name, Level: boardwire.LevelWatches, State: boardwire.MemberIn})
		}
		return nil
	})
	require.NoError(t, err)

	assert.Equal(t, []string{"Vera, Oleg, Marta, Kim and 3 more", "Watch"}, []string{e.row(rowMorePeople).Label, e.row(rowMorePeople).Grid.Detail})
	assert.Empty(t, e.row(rowPerson+"p_Vera").ID)
	e.s.do(teamPage(e.b.ID), actionTeamRow, rowMorePeople)
	assert.Equal(t, "Vera", e.row(rowPerson+"p_Vera").Label)
}
