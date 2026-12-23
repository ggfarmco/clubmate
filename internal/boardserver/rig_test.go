package boardserver

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/pkg/boardwire"
)

const (
	boardA  = "fb_aaaaaaaaaaaaaaaa"
	boardB  = "fb_bbbbbbbbbbbbbbbb"
	address = "https://boards.example.com"
	patient = 30 * time.Second
)

type rig struct {
	t      *testing.T
	dir    string
	later  atomic.Int64
	server *Server
	web    *httptest.Server
}

type mac struct {
	*rig
	boardwire.JoinReply
	key    []byte
	board  string
	engine int64
	rev    boardwire.Revision
}

func newRig(t *testing.T) *rig {
	r := &rig{t: t, dir: t.TempDir()}
	r.start()
	t.Cleanup(r.stop)
	return r
}

func (r *rig) start() {
	server, err := Open(Config{Dir: r.dir, URL: address, Now: func() time.Time { return time.Now().Add(time.Duration(r.later.Load())) }})
	require.NoError(r.t, err)
	r.server, r.web = server, httptest.NewServer(server.Handler())
}

func (r *rig) stop() {
	require.NoError(r.t, r.server.Close())
	r.web.Close()
}

func (r *rig) wait(d time.Duration) { r.later.Add(int64(d)) }

func (r *rig) send(ctx context.Context, verb, path, token string, body io.Reader) *http.Response {
	req, err := http.NewRequestWithContext(ctx, verb, r.web.URL+path, body)
	require.NoError(r.t, err)
	req.Header.Set(boardwire.ProtocolHeader, strconv.Itoa(boardwire.Protocol))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	require.NoError(r.t, err)
	return res
}

func (r *rig) ask(verb, path, token string, in, out any) *boardwire.Error {
	raw, err := json.Marshal(in)
	require.NoError(r.t, err)
	return r.askRaw(verb, path, token, raw, out)
}

func (r *rig) askRaw(verb, path, token string, body []byte, out any) *boardwire.Error {
	ctx, cancel := context.WithTimeout(r.t.Context(), patient)
	defer cancel()
	res := r.send(ctx, verb, path, token, bytes.NewReader(body))
	defer res.Body.Close()
	var reply boardwire.Reply
	require.NoError(r.t, json.NewDecoder(res.Body).Decode(&reply))
	if reply.Error == nil && out != nil {
		require.NoError(r.t, json.Unmarshal(reply.Result, out))
	}
	return reply.Error
}

func (r *rig) join(code, name, token string, key []byte, host bool) (boardwire.JoinReply, *boardwire.Error) {
	var out boardwire.JoinReply
	failed := r.ask(http.MethodPost, boardwire.PathJoin, token, boardwire.JoinArgs{Code: code, Host: host, Name: name, Kind: boardwire.DeviceMac, Device: name + "'s Mac", Key: key}, &out)
	return out, failed
}

func (r *rig) owner(name, board string) *mac {
	link, err := r.server.HostLink(r.t.Context())
	require.NoError(r.t, err)
	inv, err := boardwire.ParseInvite(link)
	require.NoError(r.t, err)
	require.True(r.t, inv.Host)
	m := &mac{rig: r, key: newKey(r.t), board: board}
	var failed *boardwire.Error
	m.JoinReply, failed = r.join(inv.Code, name, "", m.key, true)
	require.Nil(r.t, failed)
	m.create()
	return m
}

func (m *mac) create() {
	var made boardwire.CreateReply
	m.must(boardwire.MethodBoardCreate, nil, &made)
	m.engine, m.rev = made.Engine, boardwire.Revision{}
}

func (m *mac) call(method string, args, out any) *boardwire.Error {
	call := boardwire.Call{Method: method, Board: m.board}
	if args != nil {
		raw, err := json.Marshal(args)
		require.NoError(m.t, err)
		call.Args = raw
	}
	return m.ask(http.MethodPost, boardwire.PathRPC, m.Token, call, out)
}

func (m *mac) must(method string, args, out any) {
	m.t.Helper()
	require.Nil(m.t, m.call(method, args, out))
}

func (m *mac) me() boardwire.EngineArgs { return boardwire.EngineArgs{Engine: m.engine} }

func (m *mac) open() { m.must(boardwire.MethodBoardOpen, m.me(), nil) }

func (m *mac) invite() boardwire.InviteNewReply {
	var out boardwire.InviteNewReply
	m.must(boardwire.MethodInviteNew, boardwire.InviteNewArgs{Engine: m.engine, Level: boardwire.LevelWatches}, &out)
	return out
}

func (m *mac) waiting(name string) *mac {
	guest := &mac{rig: m.rig, key: newKey(m.t), board: m.board}
	var failed *boardwire.Error
	guest.JoinReply, failed = m.join(m.invite().Code, name, "", guest.key, false)
	require.Nil(m.t, failed)
	return guest
}

func (m *mac) confirm(guest *mac) {
	m.must(boardwire.MethodJoinConfirm, boardwire.JoinAnswerArgs{Engine: m.engine, Join: guest.Join, Key: guest.key}, nil)
}

func (m *mac) guest(name string) *mac {
	guest := m.waiting(name)
	m.confirm(guest)
	return guest
}

func (m *mac) remove(person string) {
	m.must(boardwire.MethodPersonRemove, boardwire.PersonRemoveArgs{Engine: m.engine, Person: person}, nil)
}

func (m *mac) take() *mac {
	var out boardwire.EngineTakeReply
	m.must(boardwire.MethodEngineTake, nil, &out)
	next := *m
	next.Token, next.Device, next.engine = out.Token, out.Device, out.Engine
	return &next
}

func (m *mac) next(put []boardwire.Record, remove ...string) boardwire.PublishArgs {
	n := m.rev.N + 1
	return boardwire.PublishArgs{Engine: m.engine, Follows: m.rev, Batch: boardwire.Revision{N: n, ID: "batch-" + strconv.FormatInt(n, 10)}, Put: put, Delete: remove}
}

func (m *mac) publish(put []boardwire.Record, remove ...string) {
	m.t.Helper()
	args := m.next(put, remove...)
	m.must(boardwire.MethodPublish, args, nil)
	m.rev = args.Batch
}

func (m *mac) post(n int, text string) boardwire.Record {
	return seal(m.t, boardwire.Entry{Board: m.board, Card: "fc_1", Position: n, ID: "fe_" + strconv.Itoa(n), By: "person:" + m.Person, Kind: "post", Text: text})
}

func (m *mac) changes(since int64) (boardwire.ChangesReply, *boardwire.Error) {
	var out boardwire.ChangesReply
	failed := m.call(boardwire.MethodChanges, boardwire.ChangesArgs{Since: since}, &out)
	return out, failed
}

func (m *mac) putFile(content string) (string, *boardwire.Error) {
	sum := sumOf(content)
	return sum, m.askRaw(http.MethodPut, boardwire.PathBlobs+m.board+"/"+sum, m.Token, []byte(content), nil)
}

func (m *mac) getFile(sum string) (string, *boardwire.Error) {
	ctx, cancel := context.WithTimeout(m.t.Context(), patient)
	defer cancel()
	res := m.send(ctx, http.MethodGet, boardwire.PathBlobs+m.board+"/"+sum, m.Token, nil)
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	require.NoError(m.t, err)
	if res.StatusCode == http.StatusOK {
		return string(raw), nil
	}
	var reply boardwire.Reply
	require.NoError(m.t, json.Unmarshal(raw, &reply))
	return "", reply.Error
}

func (m *mac) withFile(sum string) boardwire.Record {
	return seal(m.t, boardwire.StepDocs{Board: m.board, Card: "fc_1", Step: "designer", Docs: []boardwire.Doc{{Title: "Final", Kind: "md", SHA256: sum, Place: "final.md"}}})
}

func (m *mac) listen() func(done func(boardwire.Event) bool) bool {
	ctx, cancel := context.WithTimeout(m.t.Context(), patient)
	m.t.Cleanup(cancel)
	res := m.send(ctx, http.MethodGet, boardwire.PathEvents, m.Token, nil)
	require.Equal(m.t, http.StatusOK, res.StatusCode)
	m.t.Cleanup(func() { res.Body.Close() })
	lines := bufio.NewScanner(res.Body)
	return func(done func(boardwire.Event) bool) bool {
		for lines.Scan() {
			raw, ok := strings.CutPrefix(lines.Text(), "data: ")
			if !ok {
				continue
			}
			var e boardwire.Event
			require.NoError(m.t, json.Unmarshal([]byte(raw), &e))
			if done(e) {
				return true
			}
		}
		require.NotErrorIs(m.t, lines.Err(), context.DeadlineExceeded)
		return false
	}
}

func seal(t *testing.T, body boardwire.Body) boardwire.Record {
	rec, err := boardwire.Seal(body)
	require.NoError(t, err)
	return rec
}

func newKey(t *testing.T) []byte {
	key, _, err := ed25519.GenerateKey(nil)
	require.NoError(t, err)
	return key
}

func sumOf(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

func codeOf(failed *boardwire.Error) string {
	if failed == nil {
		return ""
	}
	return failed.Code
}

func texts(t *testing.T, out boardwire.ChangesReply) []string {
	var list []string
	for _, rec := range out.Put {
		require.NoError(t, rec.Check())
		body, err := rec.Decode()
		require.NoError(t, err)
		if e, ok := body.(boardwire.Entry); ok {
			list = append(list, e.Text)
		}
	}
	return list
}
