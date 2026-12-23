package main

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
)

type guest struct {
	*boardClient
	got  boardwire.JoinReply
	code string
}

func (e *teamEnv) invited(board, name string) guest {
	e.t.Helper()
	made, err := e.a.invite(e.t.Context(), testWS, board)
	require.NoError(e.t, err)
	return e.opens(made.Link, name)
}

func (e *teamEnv) opens(link, name string) guest {
	e.t.Helper()
	inv, err := boardwire.ParseInvite(link)
	require.NoError(e.t, err)
	pub, _, err := ed25519.GenerateKey(nil)
	require.NoError(e.t, err)
	client, err := newBoardClient(e.web.URL, nil)
	require.NoError(e.t, err)
	got, err := client.join(e.t.Context(), boardwire.JoinArgs{Code: inv.Code, Name: name, Kind: boardwire.DeviceMac, Device: "MacBook Air", Key: pub})
	require.NoError(e.t, err)
	client, err = newBoardClient(e.web.URL, []byte(got.Token))
	require.NoError(e.t, err)
	return guest{boardClient: client, got: got, code: boardwire.DeviceCode(pub)}
}

func (e *teamEnv) reads(g guest, board string) bool {
	var out boardwire.ChangesReply
	return g.call(e.t.Context(), boardwire.MethodChanges, board, boardwire.ChangesArgs{}, &out) == nil
}

func (e *teamEnv) letIn(board string, g guest) {
	e.t.Helper()
	require.NoError(e.t, e.a.joinAnswer(e.t.Context(), testWS, board, g.got.Join, g.code, true))
}

func (e *teamEnv) member(board, id string) person {
	sh, _ := e.a.store.share(testWS, board)
	p, _ := sh.person(id)
	return p
}

func TestAnAgentCannotTouchPeopleOrTheServer(t *testing.T) {
	a := newTestApp(t)
	for id := range teamCommands {
		for _, cmd := range []pluginsdk.CommandRun{{Agent: true}, {Caller: "agt_1"}, {Via: "agents"}} {
			cmd.ID, cmd.WorkspaceID, cmd.Args = id, testWS, json.RawMessage(`{}`)
			_, err := a.command(t.Context(), nil, cmd)
			assert.ErrorIs(t, err, errUserOnlyTeam, id)
		}
	}
}

func TestOnlyTheRightCodeLetsAPersonIn(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna, other := e.invited(b.ID, "Anna"), e.invited(b.ID, "Petr")

	require.ErrorIs(t, e.a.joinAnswer(t.Context(), testWS, b.ID, anna.got.Join, other.code, true), errWrongCode)
	assert.Empty(t, e.member(b.ID, anna.got.Person))
	assert.False(t, e.reads(anna, b.ID))

	e.letIn(b.ID, anna)
	assert.True(t, e.reads(anna, b.ID))
	assert.False(t, e.reads(other, b.ID))
	require.NoError(t, e.a.joinAnswer(t.Context(), testWS, b.ID, other.got.Join, "", false))
	require.ErrorIs(t, e.a.joinAnswer(t.Context(), testWS, b.ID, other.got.Join, other.code, true), errJoinClosed)
}

func TestAServerThatSwapsTheKeyLetsNobodyIn(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna := e.invited(b.ID, "Anna")
	e.link.lies(func(p *boardwire.PeopleReply) { p.Joins[0].Key = make([]byte, ed25519.PublicKeySize) })

	require.ErrorIs(t, e.a.joinAnswer(t.Context(), testWS, b.ID, anna.got.Join, anna.code, true), errWrongCode)
}

func TestAServerCannotMakeAPersonTheOwner(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna := e.invited(b.ID, "Anna")
	e.link.lies(func(p *boardwire.PeopleReply) {
		for i := range p.Joins {
			p.Joins[i].Level = boardwire.LevelOwner
		}
	})

	e.letIn(b.ID, anna)
	assert.Equal(t, boardwire.LevelWatches, e.member(b.ID, anna.got.Person).Level)
}

func TestAnInvitationCancelledDuringAReadStaysAway(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	e.invited(b.ID, "Anna")
	made, err := e.a.invite(t.Context(), testWS, b.ID)
	require.NoError(t, err)
	var once sync.Once
	e.link.lies(func(*boardwire.PeopleReply) {
		once.Do(func() { assert.NoError(t, e.a.inviteCancel(t.Context(), testWS, b.ID, made.ID)) })
	})

	client, sh, err := e.a.engineClient(t.Context(), testWS, b.ID)
	require.NoError(t, err)
	_, err = e.a.readPeople(t.Context(), client, testWS, b.ID, sh.Engine)
	require.NoError(t, err)

	got := e.a.people.of(testWS, b.ID)
	assert.Empty(t, got.Invites)
	assert.Len(t, got.Joins, 1)
}

func (l *brokenLink) lies(change func(*boardwire.PeopleReply)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	next := l.next
	l.next = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(&changePeople{ResponseWriter: w, change: change}, r)
	})
}

type changePeople struct {
	http.ResponseWriter
	change func(*boardwire.PeopleReply)
}

func (s *changePeople) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func (s *changePeople) Write(raw []byte) (int, error) {
	var reply boardwire.Reply
	var people boardwire.PeopleReply
	if json.Unmarshal(raw, &reply) == nil && json.Unmarshal(reply.Result, &people) == nil && len(people.Joins) > 0 {
		s.change(&people)
		reply.Result, _ = json.Marshal(people)
		raw, _ = json.Marshal(reply)
		s.Header().Del("Content-Length")
	}
	return s.ResponseWriter.Write(raw)
}

func TestAnAnswerThatTheServerMissesReachesItLater(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna, petr := e.invited(b.ID, "Anna"), e.invited(b.ID, "Petr")
	e.letIn(b.ID, anna)
	e.link.mu.Lock()
	e.link.refuse = func(method string) bool {
		return method == boardwire.MethodPersonRemove || method == boardwire.MethodJoinConfirm
	}
	e.link.mu.Unlock()

	require.ErrorIs(t, e.a.personRemove(t.Context(), testWS, b.ID, anna.got.Person), errNoAnswerSaved)
	require.ErrorIs(t, e.a.joinAnswer(t.Context(), testWS, b.ID, petr.got.Join, petr.code, true), errNoAnswerSaved)
	assert.True(t, e.reads(anna, b.ID))
	assert.False(t, e.reads(petr, b.ID))
	e.reopen("mac-1")

	e.link.mu.Lock()
	e.link.refuse = nil
	e.link.mu.Unlock()
	testutil.Eventually(t, func() bool { return !e.reads(anna, b.ID) && e.reads(petr, b.ID) }, waitFor)
	testutil.Eventually(t, func() bool {
		return !e.member(b.ID, anna.got.Person).Unsent && !e.member(b.ID, petr.got.Person).Unsent
	}, waitFor)
}

func TestAJoinComesFromTheServerByItselfWithACleanName(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	e.invited(b.ID, "Anna\n\u202e"+strings.Repeat("x", 200))

	var needs []Need
	testutil.Eventually(t, func() bool { needs = e.a.needList(testWS); return len(needs) == 1 }, waitFor)
	assert.Equal(t, "Anna "+strings.Repeat("x", boardwire.MaxName-5)+" wants to join", needs[0].Title)
	assert.Regexp(t, `^fc_[0-9a-f]{16}$`, needs[0].ID)
}

func TestTwoPeopleWithOneNameAreToldApart(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	one, two := e.invited(b.ID, "Anna"), e.invited(b.ID, "anna")
	e.letIn(b.ID, one)
	assert.Equal(t, "Anna", e.a.whoName(testWS, Address("person:"+one.got.Person)))
	e.letIn(b.ID, two)

	assert.Equal(t, "Anna "+one.code[10:], e.a.whoName(testWS, Address("person:"+one.got.Person)))
	assert.Equal(t, "a removed person", e.a.whoName(testWS, "person:nobody"))
}

func TestTakeOverFromAnOldCopyKeepsThePeople(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	gone := e.invited(b.ID, "Petr")
	e.letIn(b.ID, gone)
	old := e.kv.copy()
	anna := e.invited(b.ID, "Anna")
	e.letIn(b.ID, anna)
	require.NoError(t, e.a.personRemove(t.Context(), testWS, b.ID, gone.got.Person))
	e.live(b.ID)
	e.a.stopWork()

	e.kv = old
	e.a = e.open(old, "mac-2", newFakeExecutor())
	testutil.Eventually(t, func() bool { return e.a.stoppedHere(testWS, b.ID) }, waitFor)
	require.NoError(t, e.a.engineTake(t.Context(), testWS, b.ID))
	e.live(b.ID)

	testutil.Eventually(t, func() bool { return e.member(b.ID, anna.got.Person).State == boardwire.MemberIn }, waitFor)
	assert.Equal(t, boardwire.MemberRemoved, e.member(b.ID, gone.got.Person).State)
	assert.True(t, e.reads(anna, b.ID))
	assert.False(t, e.reads(gone, b.ID))
}

func TestABoardThatStayedOnTheServerCanBeReplaced(t *testing.T) {
	e := newTeamEnv(t)
	b := e.board()
	e.share(b)
	anna := e.invited(b.ID, "Anna")
	e.letIn(b.ID, anna)
	require.NoError(t, e.a.shareReturnAlone(t.Context(), testWS, b.ID))
	testutil.Eventually(t, func() bool { return e.a.feedOf(testWS, b.ID) == nil }, waitFor)

	require.NoError(t, e.a.shareStart(t.Context(), testWS, b.ID, e.team, nil))
	testutil.Eventually(t, func() bool { return e.a.feedStatus(testWS, b.ID).Code == boardwire.CodeNoAccess }, waitFor)
	require.NoError(t, e.a.shareReplace(t.Context(), testWS, b.ID))

	e.live(b.ID)
	assert.False(t, e.reads(anna, b.ID))
}

func TestConnectingAServerTwiceKeepsThePerson(t *testing.T) {
	e := newTeamEnv(t)
	connect := func() teamServer {
		link, err := e.srv.HostLink(t.Context())
		require.NoError(t, err)
		link = strings.Replace(link, "https://boards.example.com", e.web.URL, 1)
		_, err = e.a.command(t.Context(), nil, pluginsdk.CommandRun{ID: cmdid.FactoryTeamConnect, WorkspaceID: testWS, Args: json.RawMessage(`{"link":"` + link + `","name":"Nori"}`)})
		require.NoError(t, err)
		team, err := e.a.teams.server(t.Context(), e.team.URL)
		require.NoError(t, err)
		return team
	}
	require.NoError(t, e.a.teams.keys(e.team.URL).Remove(t.Context()))
	e.a.teams.forget(e.team.URL)
	first := connect()

	assert.Equal(t, first.Person, connect().Person)
	assert.True(t, first.Host)
}
