package main

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"clubmate/internal/testutil"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	councils "clubmate/plugins/factory/internal/council"
	"clubmate/plugins/factory/internal/dayretro"
	"clubmate/plugins/internal/agentsapi"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePeople map[string]contract.Member

// peopleMu: the pass of the board reads the people while a test changes them.
var peopleMu sync.Mutex

func (f fakePeople) Named(_, id string) (contract.Member, error) {
	peopleMu.Lock()
	defer peopleMu.Unlock()
	if m, ok := f[id]; ok {
		return m, nil
	}
	return contract.Member{}, pluginsdk.ErrNoPerson
}

func (f fakePeople) Of(string) ([]contract.Member, error) {
	return slices.SortedFunc(maps.Values(f), func(x, y contract.Member) int { return cmp.Compare(x.ID, y.ID) }), nil
}

func (f fakePeople) Read(_ context.Context, ws string) ([]contract.Member, error) { return f.Of(ws) }

func (f fakePeople) add(id string, boards contract.Boards, rights ...string) contract.Member {
	peopleMu.Lock()
	defer peopleMu.Unlock()
	f[id] = contract.Member{Person: contract.Person{ID: id, Name: id, Handle: id}, Rights: rights, Boards: boards}
	return f[id]
}

func (e *pullEnv) as(who contract.Member) context.Context {
	return pluginsdk.WithSubject(e.t.Context(), contract.Subject{Person: who.ID, Kind: contract.KindApp, Rights: who.Rights, Boards: who.Boards})
}

func (e *pullEnv) calls(who contract.Member, id string, args map[string]any) error {
	raw, err := json.Marshal(args)
	require.NoError(e.t, err)
	ctx := e.as(who)
	by, _ := pluginsdk.SubjectFrom(ctx)
	_, err = e.a.command(ctx, nil, pluginsdk.CommandRun{By: by, ID: id, WorkspaceID: testWS, Args: raw})
	return err
}

func TestAPersonDecidesOnlyTheirGatesAndWakesNoAgent(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	act := []string{contract.RightBoardWatch, contract.RightBoardAct}
	named := people.add("prs_named", contract.Boards{All: act})
	other := people.add("prs_other", contract.Boards{All: act}, contract.RightLand)
	e.a.folks = people
	b, err := e.a.store.mutateBoard(t.Context(), testWS, e.board().ID, Editor{By: userLocal}, func(b *Board) error {
		for i := range b.Steps {
			if b.Steps[i].Gate != nil {
				b.Steps[i].Gate.Decider = personAddress(named.ID)
			}
		}
		return nil
	})
	require.NoError(t, err)
	approve := func(c Card) map[string]any { return map[string]any{"card": c.ID, "verdict": verdictApprove} }

	c, _ := e.a.waitAtGate(t, b)
	require.ErrorIs(t, e.calls(other, cmdid.FactoryGateAnswer, approve(c)), errNotYours)
	require.ErrorContains(t, e.calls(other, cmdid.FactoryMove, map[string]any{"card": c.ID, "step": "dev"}), "needs the team key")
	assert.Equal(t, c.Step, e.got(c.ID).Step)
	require.NoError(t, e.calls(named, cmdid.FactoryGateAnswer, approve(c)))
	assert.Equal(t, "dev", e.got(c.ID).Step)

	last := e.a.testCard(t, b, "security", stateWorking)
	last, _, err = e.a.advance(t.Context(), testWS, last.ID, "merge", devAgent, "")
	require.NoError(t, err)
	require.ErrorIs(t, e.calls(named, cmdid.FactoryGateAnswer, approve(last)), errNeedsMerge)
	r, _ := e.a.store.openGateOf(testWS, last)
	assert.Equal(t, userLocal, e.a.gateHuman(testWS, b, r), "the owner decides when the named person may not merge")

	assert.Equal(t, userLocal, e.a.liveHuman(testWS, b.ID, personAddress("prs_left")), "the owner decides for a person with no access")
}

func TestAGateOfAPersonWaitsForThemAndNotForTheOwner(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	act := []string{contract.RightBoardWatch, contract.RightBoardAct}
	named := people.add("prs_named", contract.Boards{All: act})
	e.a.folks = people
	b, err := e.a.store.mutateBoard(t.Context(), testWS, e.board().ID, Editor{By: userLocal}, func(b *Board) error {
		for i := range b.Steps {
			if b.Steps[i].Gate != nil {
				b.Steps[i].Gate.Decider = personAddress(named.ID)
			}
		}
		return nil
	})
	require.NoError(t, err)
	c, _ := e.a.waitAtGate(t, b)
	sent := func() Need {
		e.a.sendNeeds(t.Context(), testWS)
		e.fx.mu.Lock()
		defer e.fx.mu.Unlock()
		require.Len(t, e.fx.Needs[testWS], 1)
		return e.fx.Needs[testWS][0]
	}
	dot := func() int { e.host.mu.Lock(); defer e.host.mu.Unlock(); return e.host.dots[testWS+"/"+factorySection] }

	n := sent()
	assert.Equal(t, []string{c.ID, named.ID}, []string{n.ID, n.To})
	assert.NotContains(t, n.Wait+n.Text+n.Question, named.Name, "it speaks to the person who reads it")
	assert.NotContains(t, n.Text, onTheMac, "the Mac is not theirs")
	assert.Empty(t, e.a.needList(testWS))
	assert.Zero(t, dot())

	named.Gone = true
	peopleMu.Lock()
	people[named.ID] = named
	peopleMu.Unlock()
	assert.Empty(t, sent().To, "the gate of a person with no access is the owner's")
	assert.Len(t, e.a.needList(testWS), 1)
	// A pass of the board that began before the person left can write its count last. The next one puts it right.
	testutil.Eventually(t, func() bool { e.a.sendNeeds(t.Context(), testWS); return dot() == 1 }, 5*time.Second)
}

func TestACardThatWentToAHiddenBoardIsGone(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	b, hidden := e.board(), e.titled("Hidden")
	who := people.add("prs_guest", contract.Boards{Of: map[string][]string{b.ID: {contract.RightBoardWatch, contract.RightBoardAct}}})
	e.a.folks = people
	c := e.a.testCard(t, b, "analyst", stateWorking)
	draw := func() error {
		_, err := e.a.cardScreen(e.as(who), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}, Person: who.ID})
		return err
	}
	require.NoError(t, draw())
	_, err := e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.Board = hidden.ID; return nil })
	require.NoError(t, err)
	require.ErrorIs(t, draw(), pluginsdk.ErrGone)
	require.Error(t, e.calls(who, cmdid.FactoryThreadPost, map[string]any{"card": c.ID, "text": "hi"}))
}

func TestTheSameWordsOfTwoPeopleAreTwoPosts(t *testing.T) {
	e := newPullEnv(t)
	people := fakePeople{}
	act := contract.Boards{All: []string{contract.RightBoardWatch, contract.RightBoardAct}}
	one, two := people.add("prs_one", act), people.add("prs_two", act)
	e.a.folks = people
	c := e.a.testCard(t, e.board(), "analyst", stateWorking)
	for _, who := range []contract.Member{one, one, two} {
		_, _, err := e.a.postOnce(e.as(who), testWS, c, Entry{Text: "Looks good", Aside: true}, nil, "", false)
		require.NoError(t, err)
	}
	var by []Address
	for _, entry := range e.a.tl.list(testWS, c.ID, 0, 20) {
		if entry.Kind == entryPost {
			by = append(by, entry.By)
		}
	}
	assert.Equal(t, []Address{personAddress(one.ID), personAddress(two.ID)}, by, "a repeat of one person is one post")
}

// strictHost refuses a command as the core does: by the right that the manifest of its plugin declares.
type strictHost struct {
	handoffHost
	rights map[string]string
}

func newStrictHost(t *testing.T, h handoffHost) strictHost {
	out := strictHost{handoffHost: h, rights: map[string]string{}}
	for _, plugin := range []string{"agents", "git"} {
		raw, err := os.ReadFile("../" + plugin + "/plugin.json")
		require.NoError(t, err)
		var m struct {
			Contributes struct {
				Commands []struct{ ID, Right string }
			}
		}
		require.NoError(t, json.Unmarshal(raw, &m))
		for _, c := range m.Contributes.Commands {
			out.rights[c.ID] = c.Right
		}
	}
	return out
}

func (h strictHost) RunCommand(ctx context.Context, id, ws string, args, out any) error {
	if by, ok := pluginsdk.SubjectFrom(ctx); ok && guestOf(by) && !slices.Contains(by.Rights, h.rights[id]) {
		return fmt.Errorf("denied: %s needs the right %s", id, h.rights[id])
	}
	return h.handoffHost.RunCommand(ctx, id, ws, args, out)
}

func TestAPersonWithNoRightToPromptAnswersAnAgentAndStartsNone(t *testing.T) {
	h, e, run := handedOff(t, "fc_1")
	h.shows(agentsapi.Session{ID: oldSession, Status: agentsapi.StatusClosed, Turns: 1})
	e.h = newStrictHost(t, h)
	ctx := pluginsdk.WithSubject(t.Context(), contract.Subject{Person: "prs_a", Kind: contract.KindApp})
	require.NoError(t, e.Answer(ctx, run, "", Reply{Text: "redis"}))
	require.NoError(t, e.Answer(ctx, run, "el-1", Reply{Fields: []FieldAnswer{{}}}))
	require.ErrorIs(t, discard(e.Branches(ctx, "w", "")), errNoRepo, "the list of worktrees is read for the choice of a branch")
	require.ErrorContains(t, e.Reopen(ctx, run), "denied")
	require.ErrorContains(t, e.Prompt(ctx, "w", oldSession, "go on"), "denied")
	require.ErrorContains(t, e.Land(ctx, run, "main", ""), "denied")
}

func TestAPersonWhoReadsNoSessionsAttachesCardsAndLearnsNoTitles(t *testing.T) {
	e := newPullEnv(t)
	b := e.board()
	folks := fakePeople{}
	e.a.folks = folks
	c, err := e.a.store.addCard(t.Context(), testWS, Card{ID: "fc_a", Board: b.ID, Title: "Secret plans"})
	require.NoError(t, err)
	_, err = e.a.store.addCard(t.Context(), testWS, Card{ID: "fc_b", Board: b.ID, Title: "Secret card"})
	require.NoError(t, err)
	for kind, n := range map[string]contract.Name{placeWiki: {Activity: wikiActivity + "p", Title: "Secret page"}, placeTask: {Activity: taskActivity + "7", Title: "Secret task", Number: 7}} {
		e.a.names.lists[nameKey{testWS, kind}] = &nameList{items: []contract.Name{n}, byRef: map[string]contract.Name{placeRef(kind, n): n}}
	}
	boards := contract.Boards{All: []string{contract.RightBoardWatch, contract.RightBoardAct}}
	for who, want := range map[*contract.Member]int{new(folks.add("prs_a", boards)): 1, new(folks.add("prs_b", boards, contract.RightWorkSee)): 3} {
		a := e.a.seenBy(e.as(*who), testWS, who.ID)
		a.warmPlaces(t.Context(), testWS)
		found := 0
		for _, g := range a.attachSource(testWS, c, "secret") {
			found += len(g.Rows)
		}
		require.Equal(t, want, found)
		_, err := a.placeOf(testWS, placeTask, "7")
		_, titled := a.taskTitle(testWS, c.ID)(7)
		require.Equal(t, want == 3, err == nil)
		require.Equal(t, want == 3, titled)
	}
}

func TestAGuestOpensTheDailyRetroFirst(t *testing.T) {
	e := newPullEnv(t)
	folks := fakePeople{}
	e.board()
	who := folks.add("prs_a", contract.Boards{All: []string{contract.RightBoardWatch}}, contract.RightWorkSee)
	seat := councils.Seat{Role: "dev", Title: "Dev-1", State: councils.SeatIn}
	for id, stage := range map[string]string{"dd_open": dayretro.StageTalk, "dd_done": dayretro.StageDone} {
		c := councils.Council{ID: "council_" + id, Seats: []councils.Seat{seat}, Talk: &councils.Talk{Round: 1}}
		require.NoError(t, e.kv.StorageSet(t.Context(), "day/"+testWS+"/"+id, dayretro.Day{ID: id, Date: "2026-01-02", At: time.Now(), Stage: stage, Council: &c}))
		require.NoError(t, councils.NewTexts(e.kv).Put(t.Context(), testWS, c.ID, 0, "dev", councils.Answer{Points: []councils.Point{{Title: "A slow build", Text: "It took an hour."}}}))
	}
	e.a.stopWork()
	e.a = e.start()
	e.a.folks = folks
	for _, id := range []string{"dd_open", "dd_done"} {
		for _, view := range []string{"", kindDayTalk} {
			_, err := e.a.roomScreen(e.as(who), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenDay, Person: who.ID, Params: sdui.Params{"day": id, paramView: view}})
			require.NoError(t, err)
		}
		d, _ := e.a.days.Day(testWS, id)
		said, err := e.a.readTalk(t.Context(), testWS, d)
		require.NoError(t, err)
		require.Len(t, said.alone["dev"].Points, 1, "the owner reads the talk after the guest")
	}
}

func TestAPersonWhoReadsNoSessionsGetsNoLinkToTheDiscussionOfACard(t *testing.T) {
	e := newPullEnv(t)
	folks := fakePeople{}
	e.a.folks = folks
	c, r := e.a.waitAtGate(t, e.board())
	const session = "agt_discussed"
	require.NoError(t, e.a.store.changeRequest(t.Context(), testWS, r, func(r *Request) bool {
		r.Discuss = &Discussion{Run: "fs_talk", Agent: "claude", At: time.Now()}
		return true
	}))
	e.fx.mu.Lock()
	e.fx.Talks = map[string]TalkNow{"fs_talk": {Session: session, State: agentsapi.TalkWorking, Since: time.Now(), Started: true}}
	e.fx.mu.Unlock()
	watch := contract.Boards{All: []string{contract.RightBoardWatch}}
	answers := func(who contract.Member) string {
		out, err := e.a.cardScreen(e.as(who), pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Params: sdui.Params{paramCard: c.ID}, Person: who.ID})
		require.NoError(t, err)
		by, _ := pluginsdk.SubjectFrom(e.as(who))
		raw, err := json.Marshal(map[string]any{"card": c.ID})
		require.NoError(t, err)
		read, err := e.a.command(e.as(who), nil, pluginsdk.CommandRun{By: by, ID: cmdid.FactoryCard, WorkspaceID: testWS, Args: raw})
		require.NoError(t, err)
		all, err := json.Marshal([]any{out, read})
		require.NoError(t, err)
		return string(all)
	}
	got := answers(folks.add("prs_watch", watch))
	assert.NotContains(t, got, session)
	assert.NotContains(t, got, screenBeside)
	assert.Contains(t, got, "is working", "the state of the discussion stays")
	got = answers(folks.add("prs_work", watch, contract.RightWorkSee))
	assert.Contains(t, got, session)
	assert.Contains(t, got, screenBeside)
}

func TestTheLastAcceptanceOpensForWhoMayNotMerge(t *testing.T) {
	e := newScreenEnv(t)
	people := fakePeople{}
	e.a.folks = people
	dir := t.TempDir()
	e.a.reviewTree = func(string) (string, bool) { return dir, true }
	reader := people.add("prs_reader", contract.Boards{All: []string{contract.RightBoardWatch, contract.RightBoardAct}}, contract.RightWorkSee)
	b := e.board()
	e.followWithFinalGate(b)
	c := e.a.testCard(t, b, "security", stateWorking)
	c, _, err := e.a.advance(t.Context(), testWS, c.ID, "merge", devAgent, "")
	require.NoError(t, err)
	opens := func(ctx context.Context, person string, off any) {
		sc, err := e.a.cardScreen(ctx, pluginsdk.ScreenRequest{WorkspaceID: testWS, Route: screenCard, Person: person, Params: sdui.Params{paramCard: c.ID}})
		require.NoError(t, err)
		_, err = sdui.CompileScreen(sc, sdui.AnyRoute, nil)
		require.NoError(t, err)
		for _, layout := range sc.Tree.Children[:2] {
			for action, disabled := range map[string]any{actionChanges: nil, actionApprove: off} {
				buttons := findNodes(layout, func(n sdui.Node) bool { return n.Props["action"] == action })
				require.Len(t, buttons, 1, action)
				require.Equal(t, disabled, buttons[0].Props["disabled"], action)
			}
		}
	}
	opens(e.as(reader), reader.ID, true)

	r, _ := e.a.store.openGateOf(testWS, c)
	require.NoError(t, e.a.store.changeRequest(t.Context(), testWS, r, func(r *Request) bool { r.GivenBack = true; return true }))
	_, err = e.a.store.mutateCard(t.Context(), testWS, c.ID, func(c *Card) error { c.State, c.Step = stateWorking, "dev"; return nil })
	require.NoError(t, err)
	opens(t.Context(), "", nil)
}
