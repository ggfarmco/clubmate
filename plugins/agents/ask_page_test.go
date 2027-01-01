package main_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/rpc"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
)

// guest signs in on a device of this person. Kolya and Vasya of startPeople see the sessions, a guest of letIn sees no session.
func (p *askPeople) guest(t *testing.T, person string) *testutil.ScreenClient {
	t.Helper()
	p.h.Client(t)
	p.guests.Store(true)
	device := "phone-" + person
	conn, err := rpc.Dial(t.Context(), p.h.Dirs.CoreSocket())
	require.NoError(t, err)
	t.Cleanup(func() { conn.Close() })
	line := p.host.Bind(t, device, nil)
	raw, _, err := p.h.KV.Get(t.Context(), "@people", "device."+device)
	require.NoError(t, err)
	var d contract.DeviceBinding
	require.NoError(t, json.Unmarshal(raw, &d))
	d.Person = person
	raw, err = json.Marshal(d)
	require.NoError(t, err)
	require.NoError(t, p.h.KV.Set(t.Context(), "@people", "device."+device, raw))
	var ticket contract.GrantResult
	require.NoError(t, p.host.Pipe.Call(t.Context(), contract.MethodGrant, testutil.Grant(contract.GrantParams{Device: device, Admission: line, Person: person}), &ticket))
	require.NoError(t, conn.Call(t.Context(), contract.MethodSignIn, contract.SignInParams{App: contract.ClientApp{Protocol: contract.ClientProtocol}, Ticket: ticket.Ticket}, nil))
	return testutil.NewScreenClient(conn)
}

func TestAGuestReadsOneQuestionAndItsDocumentUntilTheAnswer(t *testing.T) {
	t.Parallel()
	p := startPeople(t, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	p.letIn(t, p.host, "prs_g", p.ws)
	session := p.doneSession(t, p.ws)
	root := p.session(t, p.ws, session).Worktree
	doc, secret := filepath.Join(root, "refunds.md"), filepath.Join(root, "secret.md")
	write(t, doc, "# Refund plan\n\nFULLTEXT [other](secret.md) [web](https://example.com/x)\n")
	write(t, secret, "# Secret\n\nHIDDEN\n")
	outside := filepath.Join(t.TempDir(), "outside.md")
	write(t, outside, "# Outside\n\nHIDDEN\n")

	asker, guest, other := p.guest(t, "prs_v"), p.guest(t, "prs_g"), p.guest(t, "prs_k")
	form := func(c *testutil.ScreenClient, doc string) (*testutil.OpenScreen, error) {
		return c.Open(t.Context(), p.ws, "agents.ask-form", sdui.Params{"session": session, "quote": "Refund the item.", "doc": doc})
	}
	_, err := form(guest, doc)
	require.Error(t, err, "a person who reads no session asks about none")
	_, err = form(asker, outside)
	require.Error(t, err, "a file outside the workspace is no document of a question")
	sheet, err := form(asker, doc)
	require.NoError(t, err)
	require.NotContains(t, string(sheet.Tree()), "Vasya", "nobody asks themself")
	require.False(t, act(t, sheet, "ask", "send", map[string]any{"to": "prs_g", "text": " ", "withDoc": true}).OK)
	got := act(t, sheet, "ask", "send", map[string]any{"to": "prs_g", "text": "Do we refund shipping?", "withDoc": true})
	require.True(t, got.OK, got.Message)
	id := got.Nav.Replace.Params["question"]

	open := func(c *testutil.ScreenClient, route string, params sdui.Params) (*testutil.OpenScreen, error) {
		return c.Open(t.Context(), p.ws, route, params)
	}
	read := func(t *testing.T) (page, paper *testutil.OpenScreen) {
		t.Helper()
		page, err := open(guest, "agents.question", sdui.Params{"question": id})
		require.NoError(t, err)
		paper, err = open(guest, "docs.asked", sdui.Params{"question": id})
		require.NoError(t, err)
		return page, paper
	}
	page, paper := read(t)
	for _, words := range []string{"Vasya asks you", "Do we refund shipping?", "Refund the item.", "Read only until you answer"} {
		require.Contains(t, string(page.Tree()), words)
	}
	require.Contains(t, string(paper.Tree()), "FULLTEXT")
	for _, words := range []string{root, "secret.md", "example.com"} {
		require.NotContains(t, string(paper.Tree())+string(page.Tree()), words)
	}
	_, err = open(guest, "docs.asked", sdui.Params{"question": id, "path": secret})
	require.Error(t, err)
	for _, path := range []string{doc, secret} {
		_, err = open(guest, "docs.doc", sdui.Params{"path": path})
		require.Error(t, err)
	}
	require.Error(t, guest.Call(t.Context(), "command.run", map[string]any{"id": "agents.question-doc", "workspaceId": p.ws, "args": map[string]string{"question": id}}, nil), "only the docs plugin learns the path")
	_, err = open(guest, "agents.session", sdui.Params{"session": session})
	require.Error(t, err)
	_, err = open(other, "agents.question", sdui.Params{"question": id})
	require.Error(t, err)
	strange, err := open(other, "docs.asked", sdui.Params{"question": id})
	require.NoError(t, err)
	require.NotContains(t, string(strange.Tree()), "FULLTEXT")

	p.restartPlugin(t, p.ws)
	page, paper = read(t)
	require.Contains(t, string(paper.Tree()), "FULLTEXT")
	field := map[string]string{id + "/answer": " "}
	require.False(t, act(t, page, id, "send", field).OK)
	require.Equal(t, agentsapi.QuestionOpen, p.stored(t, id).State)
	field[id+"/answer"] = "Only for damaged goods."
	got = act(t, page, id, "send", field)
	require.True(t, got.OK, got.Message)
	paper.Wait(t, func(w *testutil.ScreenWindow) bool { return !strings.Contains(string(w.Tree()), "FULLTEXT") })

	p.restartPlugin(t, p.ws)
	page, paper = read(t)
	require.Contains(t, string(page.Tree()), "You replied at")
	require.NotContains(t, string(paper.Tree()), "FULLTEXT")
	require.Contains(t, string(paper.Tree()), "no longer available")
	outcome, err := open(asker, "agents.question", sdui.Params{"question": id})
	require.NoError(t, err)
	outcome.Wait(t, shows(`"next"`))
	require.Contains(t, string(outcome.Tree()), "Only for damaged goods.")
	require.True(t, p.stored(t, id).Unread)
	require.True(t, act(t, outcome, id+"/next", "next", nil).OK)
	require.False(t, p.stored(t, id).Unread)

	// Take back, with a plugin restart after it.
	ask := func(text string) string {
		sheet, err := form(asker, doc)
		require.NoError(t, err)
		got := act(t, sheet, "ask", "send", map[string]any{"to": "prs_g", "text": text, "withDoc": true})
		require.True(t, got.OK, got.Message)
		return got.Nav.Replace.Params["question"]
	}
	id = ask("First?")
	second := ask("Second?")
	page, paper = read(t)
	require.Contains(t, string(paper.Tree()), "FULLTEXT")
	later := act(t, page, id+"/page", "later", nil)
	require.True(t, later.OK, later.Message)
	require.Equal(t, second, later.Nav.Replace.Params["question"])
	mine, err := open(asker, "agents.question", sdui.Params{"question": id})
	require.NoError(t, err)
	require.False(t, act(t, page, id+"/takeBack", "takeBack", nil).OK, "only the asker takes it back")
	bell, err := guest.Open(t.Context(), "", "agents.inbox", nil)
	require.NoError(t, err)
	bell.Wait(t, func(w *testutil.ScreenWindow) bool { return strings.Contains(string(w.Tree()), "First?") })
	require.True(t, act(t, mine, id+"/takeBack", "takeBack", nil).OK)
	bell.Wait(t, func(w *testutil.ScreenWindow) bool {
		return !strings.Contains(string(w.Tree()), "First?") && strings.Contains(string(w.Tree()), "Second?")
	})
	paper.Wait(t, func(w *testutil.ScreenWindow) bool { return !strings.Contains(string(w.Tree()), "FULLTEXT") })
	page.Wait(t, func(w *testutil.ScreenWindow) bool {
		return strings.Contains(string(w.Tree()), "took this question back")
	})
	require.False(t, act(t, page, id, "send", map[string]string{id + "/answer": "late"}).OK)
	p.restartPlugin(t, p.ws)
	_, paper = read(t)
	require.NotContains(t, string(paper.Tree()), "FULLTEXT")

	// The person loses the access: the question is returned.
	id = second
	_, paper = read(t)
	require.Contains(t, string(paper.Tree()), "FULLTEXT")
	p.change(t, contract.MethodPeopleRemove, contract.PersonRemove{PeopleAct: p.act(), Person: "prs_g"})
	testutil.Eventually(t, func() bool { return p.stored(t, id).State == agentsapi.QuestionReturned }, 10*time.Second)
	_, err = open(guest, "docs.asked", sdui.Params{"question": id})
	require.Error(t, err)
	mine, err = open(asker, "agents.question", sdui.Params{"question": id})
	require.NoError(t, err)
	require.Contains(t, string(mine.Tree()), "is no longer here")
}
