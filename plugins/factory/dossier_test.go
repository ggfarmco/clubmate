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
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/factory/internal/dossier"
)

func (k *memKV) of(card string) map[string]string {
	k.mu.Lock()
	defer k.mu.Unlock()
	out := map[string]string{}
	for key, raw := range k.data {
		if strings.Contains(key, card) {
			out[key] = string(raw)
		}
	}
	return out
}

func (e *pullEnv) endWith(card, run, more string) (cardReply, error) {
	var args stepDoneArgs
	require.NoError(e.t, json.Unmarshal([]byte(`{"card":"`+card+`","next":"qa","notes":"Done.",`+more+`}`), &args))
	cmd := agentCmd(args)
	cmd.Caller = "agt_" + run
	if _, err := stepDoneCommand(e.a, e.t.Context(), cmd, args); err != nil {
		return cardReply{}, err
	}
	return e.shown(card), nil
}

func (e *pullEnv) shown(card string) cardReply {
	out, err := cardCommand(e.a, e.t.Context(), agentCmd(cardArgs{Card: card}), cardArgs{Card: card})
	require.NoError(e.t, err)
	return out.(cardReply)
}

func TestDecisionsAreKeptOnceAcrossACrashAndARefusedStepEndChangesNothing(t *testing.T) {
	const one = `"decisions":[{"what":"One key per card","why":"An older build keeps it.","rejected":[{"what":"Fields of the card","why":"An older build drops them."}]}]`
	e := newPullEnv(t)
	b := e.board()
	e.developer("Dev one")
	c := e.card(b, "dev", "Decisions", time.Now())
	require.NoError(t, e.a.pullOnce(t.Context(), testWS))
	run := e.starts(1)[0].Run
	testutil.Eventually(t, func() bool {
		cl, _ := e.a.store.claim(testWS, c.ID)
		return cl.Started
	}, waitFor)

	before := e.kv.of(c.ID)
	for _, wrong := range []string{
		`"decisions":[{"what":"No reason"}]`,
		`"decisions":[{"what":"A","why":"B","replaces":"fd_0000000000000000"}]`,
		one + `,"docs":[{"path":"plan.md","kind":"plan","name":"Plan"}]`,
	} {
		_, err := e.endWith(c.ID, run, wrong)
		require.ErrorContains(t, err, "invalid_params")
	}
	require.Equal(t, before, e.kv.of(c.ID))

	e.kv.mu.Lock()
	e.kv.failPrefix = pastKey(testWS, c.ID)
	e.kv.mu.Unlock()
	_, err := e.endWith(c.ID, run, one)
	require.ErrorContains(t, err, "storage is down")
	e.a.stopWork()
	e.kv.mu.Lock()
	e.kv.failPrefix = ""
	e.kv.mu.Unlock()
	e.a = e.start()
	require.NoError(t, e.a.store.ensure(t.Context(), testWS))
	crashed := e.shown(c.ID).Decisions
	require.Len(t, crashed, 1)

	reply, err := e.endWith(c.ID, run, one)
	require.NoError(t, err)
	assert.Equal(t, crashed, reply.Decisions)
}

func TestVersionsOfADocumentKeepTheirBytesAfterARewriteAndARestart(t *testing.T) {
	t.Setenv("CLUBMATE_PLUGIN_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	e := newPullEnv(t)
	open := func() { e.a.docDirs = func(context.Context, string) []string { return []string{dir} } }
	open()
	b := e.board()
	e.agent(agentWriteArgs{Name: "Arch", Roles: []string{"Architect"}})
	e.developer("Dev one")
	c, err := e.a.store.addCard(t.Context(), testWS, Card{Board: b.ID, Title: "Copies", Step: "architect", State: stateQueued, Conditions: []string{"architecture"}, Requester: userLocal, BroughtBy: userLocal})
	require.NoError(t, err)
	end := func(next, name, text string) {
		path := writeFile(t, filepath.Join(dir, name), text)
		var cl claim
		testutil.Eventually(t, func() bool {
			_ = e.a.pullOnce(t.Context(), testWS)
			cl, _ = e.a.store.claim(testWS, c.ID)
			return cl.Started && cl.Run != ""
		}, waitFor)
		args := stepDoneArgs{}
		require.NoError(t, json.Unmarshal([]byte(`{"card":"`+c.ID+`","next":"`+next+`","notes":"Done.","docs":[{"path":"`+path+`","kind":"design","name":"Design"}]}`), &args))
		cmd := agentCmd(args)
		cmd.Caller = "agt_" + cl.Run
		_, err := stepDoneCommand(e.a, t.Context(), cmd, args)
		require.NoError(t, err)
	}
	answer := func(verdict, notes string) {
		args := gateAnswerArgs{Card: c.ID, Verdict: verdict, Notes: notes}
		_, err := gateAnswerCommand(e.a, t.Context(), userCmd(args), args)
		require.NoError(t, err)
	}
	end("dev", "final.html", "one")
	atGate := e.a.stepDocs(t.Context(), testWS, c, "architect")
	require.Len(t, atGate, 1)
	assert.Equal(t, "final.html", atGate[0].Rel)
	require.NoError(t, os.Remove(atGate[0].Path))
	kept := e.a.stepDocs(t.Context(), testWS, c, "architect")
	require.Len(t, kept, 1)
	require.NotEqual(t, atGate[0].Path, kept[0].Path)
	require.FileExists(t, kept[0].Path)
	current, _ := e.a.store.card(testWS, c.ID)
	r, ok := e.a.openGateOf(testWS, current)
	require.True(t, ok)
	params := sdui.Params{paramCard: c.ID, "request": r.ID}
	sc, err := e.a.cardScreen(t.Context(), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenGate, Params: params})
	require.NoError(t, err)
	rows := findNodes(sc.Tree, func(n sdui.Node) bool { return n.Type == "button" && n.Props["action"] == actionStepDoc })
	require.NotEmpty(t, rows)
	result, err := e.a.cardPress(t.Context(), pluginsdk.UIEvent{WorkspaceID: testWS, Route: screenGate, Params: params, NodeID: rows[0].ID, Action: actionStepDoc, By: contract.Subject{Person: contract.PersonOwner, Kind: contract.KindApp, Rights: []string{contract.RightBoardWatch}}})
	require.NoError(t, err)
	require.Nil(t, result.Value)
	require.Equal(t, navTo(place{"docs.doc", sdui.Params{"path": kept[0].Path}}), result.Nav)
	answer(verdictRevise, "Again")
	end("dev", "final.html", "two")
	answer(verdictRevise, "Again")
	end("dev", "round-3.html", "three")
	answer(verdictApprove, "")
	came := time.Now()
	end("qa", "round-3.html", "three")
	assert.Len(t, e.a.dossiers.Of(testWS, c.ID).NamedSince("dev", came), 1)

	require.NoError(t, os.RemoveAll(dir))
	e.a.stopWork()
	e.a = e.start()
	open()
	docs := e.shown(c.ID).Documents
	require.Len(t, docs, 1)
	var got []string
	for _, v := range docs[0].Versions {
		raw, err := os.ReadFile(v.Path)
		require.NoError(t, err)
		got = append(got, string(raw))
	}
	assert.Equal(t, []string{"one", "two", "three"}, got)
	assert.Equal(t, fateApproved, docs[0].Versions[2].Fate.Kind)
}

func TestAWatcherDoesNotGetACopyWhoseSourceWasClosed(t *testing.T) {
	e := newTeamEnv(t)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	require.NoError(t, err)
	gitIn(t, dir, "init", "-q")
	writeFile(t, filepath.Join(dir, ".gitignore"), "drafts/\n")
	b := e.a.testBoard(t)
	c := e.a.testCard(t, b, "dev", stateWorking)
	keep := func(name, path, text string) {
		src := dossier.Source{Path: writeFile(t, filepath.Join(dir, path), text), Kind: dossier.KindPlan, Name: name, Root: dir}
		copies, err := e.a.dossiers.Copy(t.Context(), testWS, c.ID, []dossier.Source{src}, e.clk.now())
		require.NoError(t, err)
		_, err = e.a.dossiers.Record(t.Context(), testWS, c.ID, dossier.Change{Step: "dev", Run: text, By: "agent:fa_1", At: e.clk.now(), Copies: copies})
		require.NoError(t, err)
	}
	keep("Open plan", "docs/open.md", "first words")
	keep("Open plan", "docs/open.md", "second words")
	keep("Quiet plan", "drafts/quiet.md", "quiet words")
	keep("Notes", "notes.md", "other words")

	e.share(b)
	there := e.serverText(b.ID)
	assert.Contains(t, there, "second words")
	for _, closed := range []string{"first words", "quiet words", "Quiet plan"} {
		assert.NotContains(t, there, closed)
	}

	writeFile(t, filepath.Join(dir, ".gitignore"), "drafts/\ndocs/\n")
	keep("Later plan", "later/plan.md", "later words")
	e.a.touchFeeds(testWS, c.ID, "")
	testutil.Eventually(t, func() bool {
		there := e.serverText(b.ID)
		return strings.Contains(there, "later words") && !strings.Contains(there, "second words") && !strings.Contains(there, "Open plan")
	}, waitFor)

	require.NoError(t, e.a.docShare(t.Context(), testWS, b.ID, filepath.Join(dir, "later"), false))
	testutil.Eventually(t, func() bool { return !strings.Contains(e.serverText(b.ID), "later words") }, waitFor)
}
