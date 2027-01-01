package main_test

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"clubmate/internal/core"
	"clubmate/internal/plugin"
	"clubmate/internal/rpc"
	ui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/sdui"
)

func docFixture(t *testing.T) (*fixture, string, string, string) {
	f := startEnv(t, []string{"CLUBMATE_ASKDOC_HOLD_MS=3600000"}, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	ws := f.workspace(t, newRepo(t))
	sid := f.newSession(t, ws)
	f.waitStarted(t, ws, sid)
	return f, ws, sid, f.sendAskDoc(t, ws, sid)
}

func openQuestions(t *testing.T, c *testutil.ScreenClient, ws, sid, doc string) *testutil.OpenScreen {
	t.Helper()
	page, err := c.Open(t.Context(), ws, "agents.askdoc", sdui.Params{"session": sid, "doc": doc})
	require.NoError(t, err)
	require.Contains(t, string(page.Tree()), "Which store?")
	return page
}

func TestAskDocumentAcrossClients(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	mac, pad := f.h.ScreenClient(t), f.h.ScreenClient(t)
	mac.Env = sdui.Env{Idiom: "desktop", Width: "regular", Input: "pointer"}
	pad.Env = sdui.Env{Idiom: "pad", Width: "regular", Input: "touch"}
	decision, err := pad.Open(t.Context(), ws, "agents.decide", sdui.Params{"client": "phone"})
	require.NoError(t, err)
	require.Contains(t, string(decision.Tree()), `"askDoc":`)
	require.Contains(t, string(decision.Tree()), `"request":"`+doc+`"`)
	flow, _ := decisionScreen(t, f, ws)
	a := openQuestions(t, mac, ws, sid, doc)
	id := "ask:" + sid + "/" + doc
	press := func(page *testutil.OpenScreen, value map[string]string) contract.ScreenActed {
		t.Helper()
		got := act(t, page, id, "ask", value)
		require.True(t, got.OK, "%+v", got)
		return got
	}
	require.True(t, act(t, flow, id, "comment", `{"op":"comment","b":"b1","text":"decision note","previous":""}`).OK)
	require.False(t, act(t, flow, id, "note", `{"op":"send"}`).OK)
	press(a, map[string]string{"op": "pick", "q": "question-0", "value": "1"})
	b := openQuestions(t, pad, ws, sid, doc)
	require.Contains(t, string(b.Tree()), "1 of 2")
	press(b, map[string]string{"op": "pick", "q": "other", "value": "2"})
	a.Wait(t, shows("2 of 2"))
	chat := f.openChat(t, ws, sid)
	require.False(t, act(t, chat, sid+"/composer", "send", map[string]string{"text": ""}).OK)
	require.True(t, act(t, a, id, "ask", `{"op":"other","q":"question-0","text":"SQLite"}`).OK)
	require.True(t, press(b, map[string]string{"op": "send"}).Nav.Pop)
	decision.Wait(t, func(w *testutil.ScreenWindow) bool { return !shows(`"askDoc":`)(w) })
	require.False(t, act(t, a, id, "ask", map[string]string{"op": "send"}).OK)
	press(b, map[string]string{"op": "sendNow"})
	f.waitStatus(t, ws, sid, "done")
	calls := f.calls(t, "session/prompt")
	require.Len(t, calls, 1)
	sent, err := json.Marshal(calls)
	require.NoError(t, err)
	require.Contains(t, string(sent), "SQLite")
	require.Contains(t, string(sent), "decision note")
	require.NotContains(t, string(sent), "question-0: Postgres")
}

func TestAGuestAnswersADocumentAndOnlyTheOwnerChangesTheAnswers(t *testing.T) {
	t.Parallel()
	p := startPeople(t, testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	sid := p.newSession(t, p.ws)
	p.waitStarted(t, p.ws, sid)
	doc := p.sendAskDoc(t, p.ws, sid)
	press := func(c *testutil.ScreenClient, doc, op string) contract.ScreenActed {
		t.Helper()
		page, err := c.Open(t.Context(), p.ws, "agents.askdoc", sdui.Params{"session": sid, "doc": doc})
		require.NoError(t, err)
		return act(t, page, "ask:"+sid+"/"+doc, "ask", map[string]string{"op": op, "q": "question-0", "text": "Redis", "reason": "no"})
	}
	owner, guest := p.h.ScreenClient(t), p.guest(t, "prs_v")
	for _, op := range []string{"skipRest", "send"} {
		got := press(guest, doc, op)
		require.True(t, got.OK, "%s: %+v", op, got)
	}
	testutil.Eventually(t, func() bool { return p.prompts(t, "skipped, you decide") == 1 }, wait)
	p.waitStatus(t, p.ws, sid, "done")

	require.Contains(t, press(guest, doc, "change").Message, "team key")
	require.True(t, press(owner, doc, "change").OK)
	require.True(t, press(owner, "ask-2", "other").OK)
	for _, op := range []string{"send", "dismiss"} {
		require.Contains(t, press(guest, "ask-2", op).Message, "team key", op)
	}
	got := press(owner, "ask-2", "send")
	require.True(t, got.OK, "%+v", got)
	testutil.Eventually(t, func() bool { return p.prompts(t, "The user changed answers") == 1 }, wait)
}

func TestAskUndoBeforeTook(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	page := openQuestions(t, f.h.ScreenClient(t), ws, sid, doc)
	id := "ask:" + sid + "/" + doc
	send := func(op string) {
		got := act(t, page, id, "ask", map[string]string{"op": op})
		require.True(t, got.OK, "%+v", got)
	}
	send("skipRest")
	chat := f.openChat(t, ws, sid)
	gotSend := act(t, chat, id+"/dock", "askSend", nil)
	require.True(t, gotSend.OK, "%+v", gotSend)
	got := act(t, chat, sid+"/composer", "send", map[string]string{"text": "held line one"})
	require.True(t, got.OK, "%+v", got)
	require.NoError(t, chat.Close(t.Context()))
	send("undo")
	require.NoError(t, page.Close(t.Context()))
	f.restartPlugin(t, ws)
	chat = f.openChat(t, ws, sid)
	chat.Wait(t, shows(`"returned"`))
	var back struct{ Returned []sdui.Returned }
	chat.Look(func(w *testutil.ScreenWindow) {
		n, _ := w.Node(sid + "/composer")
		raw, _ := json.Marshal(n.Props)
		require.NoError(t, json.Unmarshal(raw, &back))
	})
	require.Len(t, back.Returned, 1)
	require.Equal(t, "held line one", back.Returned[0].Text)
	require.True(t, act(t, chat, sid+"/composer", "took", map[string]string{"id": back.Returned[0].ID}).OK)
	chat.Wait(t, func(w *testutil.ScreenWindow) bool { return !shows("held line one")(w) })
}

func TestDocumentCommentReplay(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	c := f.h.ScreenClient(t)
	page := openQuestions(t, c, ws, sid, doc)
	req := contract.ScreenAct{Workspace: ws, Route: "agents.askdoc", Params: page.Asked.Params, Node: "ask:" + sid + "/" + doc, Action: "comment", RequestID: "rq_1234567890abcdef", Value: json.RawMessage(`{"op":"comment","b":"b1","text":"write only once","previous":""}`)}
	// The first core stops after the plugin writes, before the reply
	// reaches the request journal. Restart the plugin as well, so no
	// in-memory receipt can suppress the second append.
	require.NoError(t, page.Close(t.Context()))
	h := f.h
	socket := testutil.ShortDirs(t).CoreSocket()
	for _, cut := range []bool{true, false} {
		computer, err := core.OpenComputer(t.Context(), h.KV)
		require.NoError(t, err)
		server := rpc.NewServer(h.Svc, h.Bus, rpc.WithKV(h.KV), rpc.WithDirs(h.Dirs), rpc.WithComputer(computer))
		ctx, stop := context.WithCancel(t.Context())
		defer stop()
		var router rpc.Router = plugin.NewRouter(h.Sup)
		if cut {
			router = lostDocReply{router, stop}
		}
		server.SetUI(ui.NewSections(nil), h.Routes, router)
		l, err := net.Listen("unix", socket)
		require.NoError(t, err)
		done := make(chan error, 1)
		go func() { done <- server.Serve(ctx, l) }()
		client, err := rpc.Dial(t.Context(), socket)
		require.NoError(t, err)
		require.NoError(t, client.SignIn(t.Context()))
		var got contract.ScreenActed
		err = client.Call(t.Context(), "ui.act", req, &got)
		client.Close()
		stop()
		require.NoError(t, <-done)
		if cut {
			require.Error(t, err)
			var finished bool
			require.NoError(t, h.KV.DB().QueryRow("SELECT done FROM requests WHERE id=?", req.RequestID).Scan(&finished))
			require.False(t, finished)
			f.restartPlugin(t, ws)
		} else {
			require.NoError(t, err)
			require.True(t, got.OK, "%+v", got)
		}
	}
	log, err := os.ReadFile(filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", sid+".jsonl"))
	require.NoError(t, err)
	require.Equal(t, 1, strings.Count(string(log), "write only once"))
	page = openQuestions(t, c, ws, sid, doc)
	require.Contains(t, string(page.Tree()), req.RequestID)
}

func TestSessionColumns(t *testing.T) {
	f := start(t, asideScript())
	ws := f.workspace(t, newRepo(t))
	sid := f.promptedParent(t, ws).ID
	child := f.aside(t, ws, sid, "quote", "hi").Session
	f.forkOf(t, ws, child)
	for _, tc := range []struct {
		route string
		p     sdui.Params
	}{
		{"agents.materials", sdui.Params{"session": sid}},
		{"agents.aside", sdui.Params{"session": sid, "aside": child}},
		{"agents.beside", sdui.Params{"owner": "wiki", "ref": "a"}},
		{"agents.beside", sdui.Params{"owner": "wiki", "ref": "a", "session": sid}},
		{"agents.beside", sdui.Params{"owner": "terminals", "ref": "b", "session": sid}},
	} {
		page, err := f.h.ScreenClient(t).Open(t.Context(), ws, tc.route, tc.p)
		require.NoError(t, err, tc.route)
		require.NoError(t, page.Close(t.Context()))
	}
}

func TestChatBesideATerminalKeepsItsWorktree(t *testing.T) {
	f := start(t, asideScript())
	ws := f.workspace(t, newRepo(t))
	first := f.promptedParent(t, ws)
	second := f.newSession(t, ws)
	params := sdui.Params{"owner": "terminals", "root": first.Worktree, "ref": first.Worktree, "session": first.ID}
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.beside", params)
	require.NoError(t, err)
	got := act(t, page, first.ID, "chatPick", second)
	require.True(t, got.OK, got.Message)
	require.NotNil(t, got.Nav)
	require.NotNil(t, got.Nav.Replace)
	params["session"] = second
	require.Equal(t, params, got.Nav.Replace.Params)
}

// A session that is over leaves the column beside a terminal or a page; a handoff takes the column to the successor.
func TestColumnOfASessionThatIsOver(t *testing.T) {
	f := start(t, asideScript())
	ws := f.workspace(t, newRepo(t))
	handOff := func(from string) string {
		var next struct{ Session string }
		require.NoError(t, f.run(t, ws, "agents.handoff", map[string]any{"session": from}, &next))
		f.waitStatus(t, ws, next.Session, "done")
		return next.Session
	}
	end := func(command, session string) {
		require.NoError(t, f.run(t, ws, command, map[string]any{"session": session}, nil))
	}
	open := f.promptedParent(t, ws)
	closed := f.promptedParent(t, ws).ID
	end("agents.close", closed)
	deleted := f.promptedParent(t, ws).ID
	end("agents.delete", deleted)
	handed := f.promptedParent(t, ws).ID
	last := handOff(handOff(handed))
	over := f.promptedParent(t, ws).ID
	end("agents.close", handOff(over))
	cut := f.promptedParent(t, ws).ID
	end("agents.delete", handOff(cut))
	check := func(t *testing.T) {
		for _, owner := range []string{"terminals", "wiki"} {
			for name, tc := range map[string]struct{ session, shows string }{
				"open":              {open.ID, open.ID},
				"closed":            {closed, ""},
				"deleted":           {deleted, ""},
				"handed off twice":  {handed, last},
				"successor closed":  {over, ""},
				"successor deleted": {cut, ""},
			} {
				p := sdui.Params{"owner": owner, "ref": "a", "session": tc.session}
				if owner == "terminals" {
					p["root"] = open.Worktree
				}
				page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.beside", p)
				require.NoError(t, err, "%s, %s", owner, name)
				tree := string(page.Tree())
				if tc.shows == "" {
					require.Contains(t, tree, `"chat/picker"`, "%s, %s", owner, name)
				} else {
					require.Contains(t, tree, tc.shows+"/composer", "%s, %s", owner, name)
				}
				require.NoError(t, page.Close(t.Context()))
			}
		}
	}
	check(t)
	f.restartPlugin(t, ws)
	check(t)
}

type lostDocReply struct {
	rpc.Router
	stop context.CancelFunc
}

func (r lostDocReply) UIEvent(ctx context.Context, id string, ev json.RawMessage) (json.RawMessage, error) {
	out, err := r.Router.UIEvent(ctx, id, ev)
	if err != nil {
		return out, err
	}
	r.stop()
	return nil, rpc.OutcomeUnknown(io.ErrUnexpectedEOF)
}

func TestDiscussionColumn(t *testing.T) {
	f := start(t, discussScript())
	ws := f.workspace(t, newRepo(t))
	sid := f.discuss(t, ws, nil)
	f.waitStarted(t, ws, sid)
	ways := []map[string]any{{"id": "work-here", "label": "Start work here"}}
	require.NoError(t, f.backlogRun(t, ws, "agents.discussion-set", map[string]any{"session": sid, "updated": time.Now().UTC(), "ways": ways}, nil))
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.discuss", sdui.Params{"session": sid, "item": "7"})
	require.NoError(t, err)
	require.Contains(t, string(page.Tree()), "Start work here")
}

func TestAsideReturnsToItsParentOnly(t *testing.T) {
	f := start(t, asideScript())
	ws := f.workspace(t, newRepo(t))
	parent := f.promptedParent(t, ws).ID
	child := f.aside(t, ws, parent, "quote", "original").Session
	f.forkOf(t, ws, child)
	f.prompt(t, ws, child, "why")
	f.waitStatus(t, ws, child, "done")
	c := f.h.ScreenClient(t)
	p := sdui.Params{"session": parent, "aside": child, "form": "sendBack", "from": "last"}
	page, err := c.Open(t.Context(), ws, "agents.aside", p)
	require.NoError(t, err)
	other, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.aside", sdui.Params{"session": parent, "aside": child})
	require.NoError(t, err)
	form := child + "/sendBack/form"
	require.NotContains(t, string(other.Tree()), form)
	require.Contains(t, string(page.Tree()), form)
	got := act(t, page, form+"/send", "sendBackSend", map[string]any{form + "/to": "draft", form + "/text": "saved aside", form + "/close": false})
	require.True(t, got.OK, "%+v", got)
	require.NoError(t, page.Close(t.Context()))
	require.NoError(t, other.Close(t.Context()))
	f.restartPlugin(t, ws)
	chat := f.openChat(t, ws, parent)
	chat.Wait(t, shows("saved aside"))
	require.Contains(t, string(chat.Tree()), "original")
}

func TestMaterialOpensTheExactAskDocument(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	page, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.materials", sdui.Params{"session": sid})
	require.NoError(t, err)
	got := act(t, page, "materials", "material", "askdoc/"+doc)
	require.True(t, got.OK, "%+v", got)
	require.Equal(t, &sdui.Nav{Push: &sdui.NavTarget{Route: "agents.askdoc", Params: sdui.Params{"session": sid, "doc": doc}}}, got.Nav)
}

func TestFactoryColumnChecksTheCard(t *testing.T) {
	f := start(t, asideScript())
	ws := f.workspace(t, newRepo(t))
	sid := f.cardSession(t, ws, "review this")
	f.waitStatus(t, ws, sid, "done")
	c := f.h.ScreenClient(t)
	page, err := c.Open(t.Context(), ws, "agents.beside", sdui.Params{"owner": "factory", "ref": "fc_1", "session": sid})
	require.NoError(t, err)
	require.Contains(t, string(page.Tree()), "review this")
	_, err = c.Open(t.Context(), ws, "agents.beside", sdui.Params{"owner": "factory", "ref": "fc_2", "session": sid})
	require.Error(t, err)
}

func TestIndependentDocumentNotes(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	mac := openQuestions(t, f.h.ScreenClient(t), ws, sid, doc)
	pad := openQuestions(t, f.h.ScreenClient(t), ws, sid, doc)
	id := "ask:" + sid + "/" + doc
	for _, op := range []string{"comment", "note", "docNote"} {
		action := "note"
		if op == "comment" {
			action = op
		}
		for i, page := range []*testutil.OpenScreen{mac, pad} {
			value := map[string]string{"op": op, "text": []string{"desktop-", "tablet-"}[i] + op}
			switch op {
			case "comment":
				value["b"] = "b1"
			case "note":
				value["q"] = "question-0"
			}
			got := act(t, page, id, action, value)
			require.True(t, got.OK, "%+v", got)
		}
	}
	// The iPad still has the old text. Neither a stale edit nor deletion
	// can replace the Mac's contribution. A fresh edit can clear the field.
	for _, text := range []string{"stale", ""} {
		got := act(t, pad, id, "note", map[string]string{"op": "docNote", "previous": "tablet-docNote", "text": text})
		require.False(t, got.OK)
	}
	combined := "desktop-docNote\n\ntablet-docNote"
	for _, edit := range [][2]string{{combined, "revised"}, {"revised", ""}, {"", combined}} {
		got := act(t, mac, id, "note", map[string]string{"op": "docNote", "previous": edit[0], "text": edit[1]})
		require.True(t, got.OK, "%+v", got)
	}
	for _, op := range []string{"skipRest", "send", "sendNow"} {
		got := act(t, pad, id, "ask", map[string]string{"op": op})
		require.True(t, got.OK, "%+v", got)
	}
	f.waitStatus(t, ws, sid, "done")
	calls := f.calls(t, "session/prompt")
	require.Len(t, calls, 1)
	for _, op := range []string{"comment", "note", "docNote"} {
		for _, source := range []string{"desktop-", "tablet-"} {
			require.Equal(t, 1, strings.Count(string(calls[0].Params), source+op), "%s", calls[0].Params)
		}
	}
}

func TestOfferedReportSurvivesRead(t *testing.T) {
	f := startEnv(t, nil, asideScript(), testutil.BuildPluginDir(t, "clubmate/plugins/docs", "plugins/docs/plugin.json"))
	repo := newRepo(t)
	ws := f.workspace(t, repo)
	sid := f.promptedParent(t, ws).ID
	path := filepath.Join(repo, "guide.md")
	write(t, path, "# Guide\n\n## Scope\n\nDetails")
	target := path + "#scope"
	another := f.promptedParent(t, ws).ID
	first, other := f.openChat(t, ws, sid), f.openChat(t, ws, sid)
	var offer struct {
		Note      string
		Delivered *bool
	}
	require.NoError(t, f.runAs(t, ws, sid, "docs.open", map[string]any{"path": target}, &offer))
	require.Equal(t, "offered: the user can open the document from the chat or Materials", offer.Note)
	require.Nil(t, offer.Delivered)
	require.ErrorContains(t, f.runAs(t, ws, "", "docs.open", map[string]any{"path": target}, nil), "could not confirm the document offer")
	for _, chat := range []*testutil.OpenScreen{first, other} {
		chat.Wait(t, shows(target))
		require.Contains(t, string(chat.Tree()), `"docCards"`)
	}
	// A second session can offer the same file. Read state follows the
	// file in this workspace, but each turn must keep its own card.
	second := f.openChat(t, ws, another)
	require.NotContains(t, string(second.Tree()), target)
	require.NoError(t, f.runAs(t, ws, another, "docs.open", map[string]any{"path": target}, nil))
	second.Wait(t, shows(target))
	for _, unread := range []bool{true, false} {
		if !unread {
			f.restartPlugin(t, ws)
		}
		p := sdui.Params{"session": sid}
		var list struct {
			Items []struct {
				ID, Path string
				Waits    bool
			}
		}
		require.NoError(t, f.run(t, ws, "agents.materials", p, &list))
		var id string
		for _, m := range list.Items {
			if m.Path == target {
				id = m.ID
				require.Equal(t, unread, m.Waits)
			}
		}
		require.NotEmpty(t, id)
		client := f.h.ScreenClient(t)
		page, err := client.Open(t.Context(), ws, "agents.materials", p)
		require.NoError(t, err)
		got := act(t, page, "materials", "material", id)
		require.True(t, got.OK, "%+v", got)
		require.Equal(t, &sdui.Nav{Push: &sdui.NavTarget{Route: "docs.doc", Params: sdui.Params{"path": path, "anchor": "scope"}}}, got.Nav)
		view, err := client.Open(t.Context(), ws, got.Nav.Push.Route, got.Nav.Push.Params)
		require.NoError(t, err)
		require.Contains(t, string(view.Tree()), "scope")
		require.NoError(t, view.Close(t.Context()))
		require.NoError(t, page.Close(t.Context()))
	}
	second = f.openChat(t, ws, another)
	second.Wait(t, shows(target))
	var kept struct{ Items []struct{ Waits bool } }
	require.NoError(t, f.run(t, ws, "agents.materials", sdui.Params{"session": another}, &kept))
	require.Len(t, kept.Items, 1)
	require.False(t, kept.Items[0].Waits)
	// Offering the same file again creates a fresh unread mark. A press
	// on the transcript card clears it without losing the earlier offer.
	require.NoError(t, f.runAs(t, ws, sid, "docs.open", map[string]any{"path": target}, nil))
	chat := f.openChat(t, ws, sid)
	chat.Wait(t, shows(target))
	var row string
	chat.Look(func(w *testutil.ScreenWindow) {
		for _, key := range w.RowIDs(sid + "/transcript") {
			if n, ok := w.Node(key); ok && n.Props["docCards"] != nil {
				row = key
				break
			}
		}
	})
	require.NotEmpty(t, row)
	got := act(t, chat, row, "openDoc", target)
	require.True(t, got.OK, "%+v", got)
	require.Equal(t, sdui.Params{"path": path, "anchor": "scope"}, got.Nav.Push.Params)
	var reports struct {
		Items []struct {
			ID    string
			Waits bool
		}
	}
	require.NoError(t, f.run(t, ws, "agents.materials", sdui.Params{"session": sid}, &reports))
	require.Len(t, reports.Items, 1)
	require.False(t, reports.Items[0].Waits)

	// If the report has been removed the material still links to the message.
	require.NoError(t, os.Remove(path))
	m, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.materials", sdui.Params{"session": sid})
	require.NoError(t, err)
	requireMaterialRow(t, m, chat, sid, reports.Items[0].ID, row, false)
}

func TestDecisionMaterialOutsideTail(t *testing.T) {
	f, ws, sid, doc := docFixture(t)
	page := openQuestions(t, f.h.ScreenClient(t), ws, sid, doc)
	for _, op := range []string{"skipRest", "send", "sendNow"} {
		got := act(t, page, "ask:"+sid+"/"+doc, "ask", map[string]string{"op": op})
		require.True(t, got.OK, "%+v", got)
	}
	f.waitStatus(t, ws, sid, "done")
	f.waitSaved(t, ws)
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", false))
	path := filepath.Join(f.h.Dirs.PluginState("agents"), "sessions", sid+".jsonl")
	data, err := os.ReadFile(path)
	require.NoError(t, err)
	var last struct {
		Seq      int
		Turn     int
		Worktree string
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	require.NoError(t, json.Unmarshal([]byte(lines[len(lines)-1]), &last))
	for i, line := range strings.Split(string(longLog(ws, last.Worktree, sid)), "\n") {
		if i == 0 {
			continue
		}
		if i > 120 {
			break
		}
		var e map[string]any
		require.NoError(t, json.Unmarshal([]byte(line), &e))
		e["seq"], e["turn"] = last.Seq+i, last.Turn+int(e["turn"].(float64))
		raw, err := json.Marshal(e)
		require.NoError(t, err)
		data = append(append(data, raw...), '\n')
	}
	require.NoError(t, os.WriteFile(path, data, 0600))
	require.NoError(t, f.h.Sup.SetEnabled(t.Context(), "agents", true))
	testutil.Eventually(t, func() bool { return f.run(t, ws, "agents.sessions", map[string]any{}, nil) == nil }, restartWait)
	chat := f.openChat(t, ws, sid)
	m, err := f.h.ScreenClient(t).Open(t.Context(), ws, "agents.materials", sdui.Params{"session": sid})
	require.NoError(t, err)
	requireMaterialRow(t, m, chat, sid, "askdoc/"+doc, "ask:"+sid+"/"+doc+"/entry", true)
}

func requireMaterialRow(t *testing.T, m, chat *testutil.OpenScreen, sid, item, want string, outside bool) {
	t.Helper()
	var screen struct {
		Props struct {
			Anchors   map[string]string `json:"anchors"`
			Materials []json.RawMessage `json:"materials"`
		} `json:"props"`
	}
	require.NoError(t, json.Unmarshal(m.Tree(), &screen))
	require.Equal(t, want, screen.Props.Anchors[item])
	require.NotEmpty(t, screen.Props.Materials)
	got := act(t, m, "materials", "material", item)
	require.True(t, got.OK, "%+v", got)
	var id string
	require.NoError(t, json.Unmarshal(got.Current, &id))
	require.Equal(t, want, id)
	if outside {
		chat.Look(func(w *testutil.ScreenWindow) { require.NotContains(t, w.RowIDs(sid+"/transcript"), id) })
	}
	rows, err := chat.Rows(t.Context(), contract.RowsParams{List: sid + "/transcript", IDs: []string{id}})
	require.NoError(t, err)
	require.Empty(t, rows.Gone)
	require.Equal(t, []string{id}, rows.IDs)
}
