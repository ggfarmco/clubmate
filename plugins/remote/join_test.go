package main

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/kv"
	"clubmate/internal/rpc"
	"clubmate/pkg/contract"
	"clubmate/pkg/tunnel"
)

// guest is a device of another person. It makes its own secrets before it asks.
type guest struct {
	*phone
	operation string
}

func newGuest(id string) *guest {
	g := &guest{phone: newPhone(id), operation: uuid.NewString()}
	g.token, g.ticket = newSecret(tokenPrefix), newSecret(ticketPrefix)
	return g
}

func (h *liveHost) post(to route, path string, body func(channel) any) (int, joinResponse, string) {
	h.t.Helper()
	ch := to(h.t, "")
	raw, err := json.Marshal(body(ch))
	require.NoError(h.t, err)
	status, reply := ch.ask(h.t, http.MethodPost, path, "", raw)
	var out struct {
		joinResponse
		Error apiError `json:"error"`
	}
	require.NoError(h.t, json.Unmarshal(reply, &out), string(reply))
	return status, out.joinResponse, out.Error.Code
}

func (h *liveHost) join(g *guest, link url.Values) (int, joinResponse, string) {
	h.t.Helper()
	return h.post(h.direct(), tunnel.InviteJoinPath, func(ch channel) any {
		return joinRequest{Code: link.Get("c"), Operation: g.operation, Device: deviceInfo{ID: g.id, Name: "Pad of " + g.id, Model: "iPad"}, TokenHash: hashToken(g.token), TicketHash: hashToken(g.ticket), Key: g.public(), Sign: ch.noise().Sign(g.key, g.id)}
	})
}

func (g *guest) public() ed25519.PublicKey { return g.key.Public().(ed25519.PublicKey) }

func (h *liveHost) standing(g *guest, request string) (int, joinResponse, string) {
	h.t.Helper()
	return h.post(h.direct(), tunnel.RequestStatusPath, func(ch channel) any {
		return statusRequest{Request: request, Device: g.id, Key: g.public(), Sign: ch.noise().Sign(g.key, g.id)}
	})
}

func (h *liveHost) look(link url.Values) (int, lookResponse, string) {
	h.t.Helper()
	ch := h.direct()(h.t, "")
	raw, _ := json.Marshal(lookRequest{Code: link.Get("c")})
	status, reply := ch.ask(h.t, http.MethodPost, tunnel.InviteLookPath, "", raw)
	var out struct {
		lookResponse
		Error apiError `json:"error"`
	}
	require.NoError(h.t, json.Unmarshal(reply, &out))
	return status, out.lookResponse, out.Error.Code
}

func ownerActs() contract.PeopleAct {
	return contract.PeopleAct{By: &ownerHereSubject, Operation: uuid.NewString()}
}

func (h *liveHost) waiting(ws string) contract.InviteList {
	h.t.Helper()
	var out contract.InviteList
	require.NoError(h.t, h.g.host.Call(h.t.Context(), contract.MethodInviteList, contract.InviteListParams{By: &ownerHereSubject, Workspace: ws}, &out))
	return out
}

func (h *liveHost) answer(ws string, allow bool) error {
	h.t.Helper()
	list := h.waiting(ws)
	require.Len(h.t, list.Requests, 1)
	r := list.Requests[0]
	return h.g.app().answerJoin(h.t.Context(), contract.RequestAnswer{PeopleAct: ownerActs(), ID: r.Request.ID, Allow: allow, Seen: r.Seen})
}

// restartCore puts a new core on the same storage, as after a restart of Clubmate.
func (h *liveHost) restartCore() {
	h.t.Helper()
	h.stop()
	store, err := kv.Open(h.core.KVPath)
	require.NoError(h.t, err)
	h.t.Cleanup(func() { store.Close() })
	computer, err := core.OpenComputer(context.Background(), store)
	require.NoError(h.t, err)
	h.core.KV = store
	h.core.Srv = rpc.NewServer(h.core.Svc, h.core.Bus, rpc.WithKV(store), rpc.WithDirs(h.core.Dirs), rpc.WithComputer(computer), rpc.WithPluginPIDs(func() []int { return []int{os.Getpid()} }))
	require.NoError(h.t, os.Remove(h.core.Dirs.CoreSocket()))
	l, err := net.Listen("unix", h.core.Dirs.CoreSocket())
	require.NoError(h.t, err)
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func(s *rpc.Server) { done <- s.Serve(ctx, l) }(h.core.Srv)
	h.t.Cleanup(func() { stop(); <-done })
	h.start()
}

// An invitation, its request and the access outlive a restart between every two steps, and the device signs in only after Allow. Its line ends with the access.
func TestAPersonJoinsAcrossRestarts(t *testing.T) {
	h := newLiveHost(t)
	ws := h.core.CreateWorkspace(t, "shop")
	h.start()
	// Clubmate, and then only this plugin.
	restart := func() { h.restartCore(); h.stop(); h.start() }
	out, err := h.g.app().invitePerson(t.Context(), ownerActs(), contract.Invite{For: contract.Person{Name: "Ann", Handle: "ann"}, Access: contract.Grant{Workspace: ws.ID, Boards: contract.Boards{Of: map[string][]string{"open": {contract.RightBoardWatch}, "hidden": nil}}}})
	require.NoError(t, err)
	u, _ := url.Parse(out.Link)
	link := u.Query()
	g := newGuest("pad")
	restart()
	status, shown, _ := h.look(link)
	require.Equal(t, 200, status)
	require.Equal(t, "shop", shown.Workspace)
	require.NotEmpty(t, shown.From)
	require.Equal(t, map[string][]string{"open": {contract.RightBoardWatch}}, shown.Boards.Of, "the link names no board that is closed to the person")
	restart()
	status, asked, _ := h.join(g, link)
	require.Equal(t, 200, status)
	require.Equal(t, contract.RequestWaiting, asked.State)
	restart()
	status, again, _ := h.join(g, link)
	require.Equal(t, 200, status)
	require.Equal(t, asked.Request, again.Request)
	_, code := g.signIn(t, h.direct(), "")
	require.Equal(t, 401, code, "no access before Allow")
	restart()
	status, now, _ := h.standing(g, asked.Request)
	require.Equal(t, 200, status)
	require.Equal(t, contract.RequestWaiting, now.State)
	require.NoError(t, h.answer(ws.ID, true))
	restart()
	status, now, _ = h.standing(g, asked.Request)
	require.Equal(t, 200, status)
	require.Equal(t, contract.RequestAllowed, now.State)
	require.NotNil(t, now.Admission)
	restart()
	line, code := g.signIn(t, h.direct(), "")
	require.Equal(t, 200, code)
	require.NotNil(t, line)
	d, _ := h.g.app().srv.devices.byID(g.id)
	require.NoError(t, h.g.host.Call(t.Context(), contract.MethodPeopleRemove, contract.PersonRemove{PeopleAct: ownerActs(), Person: d.Person}, nil))
	line.closed(t)
	require.NotContains(t, h.logs.text(), tokenPrefix)
}
