package main

import (
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/boardwire"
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
