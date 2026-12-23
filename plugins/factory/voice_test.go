package main

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/boardwire"
	"clubmate/pkg/sdui"
)

const testWatcher = "fp_fedcba9876543210"

type wordsEnv struct {
	t     *testing.T
	owner *app
	view  *app
	b     Board
	cards map[string]Card
}

func watcherOf(t *testing.T, owner *app, b Board) *app {
	t.Helper()
	out := testOutgoing(b)
	out.share.Owner = testOwner
	out.share.People = []person{
		{ID: testOwner, Name: "Nori", Level: boardwire.LevelOwner, State: boardwire.MemberIn, Colour: "blue"},
		{ID: testWatcher, Name: "Anna", Level: boardwire.LevelWatches, State: boardwire.MemberIn},
	}
	all, err := owner.boardRecords(t.Context(), out)
	require.NoError(t, err)
	main := newTestAppOn(t, newMemKV(), owner.now)
	main.ui = newScreenUI()
	w := &watched{link: link{Server: "https://boards.example.com", Board: b.ID, Workspace: testWS, Person: testWatcher, State: boardwire.MemberIn}, records: map[string]boardwire.Record{}}
	for _, r := range all.records {
		w.records[r.Key] = r
	}
	require.NoError(t, main.draw(w))
	main.links.all[b.ID] = w
	return main
}

func newWordsEnv(t *testing.T) *wordsEnv {
	now := time.Date(2026, 12, 22, 12, 0, 0, 0, time.Local)
	a := newTestAppOn(t, newMemKV(), func() time.Time { return now })
	a.wire(newFakeExecutor(), &fakeHost{pages: map[string]string{}, dots: map[string]int{}})
	t.Cleanup(a.stopWork)
	e := &wordsEnv{t: t, owner: a, cards: map[string]Card{}}
	board := developmentBoard()
	board.Title, board.Live, board.Version = "Shop", true, 1
	for i := range board.Steps {
		if board.Steps[i].Gate != nil && !board.Steps[i].Gate.Final {
			board.Steps[i].Gate.Fallback = &Fallback{After: 20 * time.Minute, To: "model:opus"}
		}
		if isFinal(board.Steps[i]) {
			board.Steps[i].Gate = &Gate{Decider: userLocal, Final: true, Fallback: &Fallback{After: time.Hour, To: "model:opus"}}
		}
	}
	board.Risk = []RiskRule{{Label: "secrets", Path: "plugins/secrets/"}, {Label: "phone", Path: "client/"}, {Label: "data"}}
	b, err := a.store.addBoard(t.Context(), testWS, board)
	require.NoError(t, err)
	e.b = b
	dev, err := a.store.putAgent(t.Context(), testWS, Agent{ID: "fa_0123456789abcdef", Name: "Dev-1", Roles: []string{"developer"}, Runtime: "codex", CardsAtOnce: 1}, true)
	require.NoError(t, err)
	gate := ""
	for _, s := range b.Steps {
		if s.Gate != nil && !s.Gate.Final {
			gate = s.ID
		}
	}
	if gate == "" {
		gate = b.Steps[slices.IndexFunc(b.Steps, func(s Step) bool { return s.Gate != nil })].ID
	}
	early := now.Add(-3 * time.Hour)
	add := func(name, step, state string, edit func(*Card)) Card {
		c := Card{Board: b.ID, Title: "Card " + name, Step: step, State: state, Since: early, Updated: early, Opened: early, Requester: userLocal, BroughtBy: userLocal}
		if edit != nil {
			edit(&c)
		}
		c, err := a.store.addCard(t.Context(), testWS, c)
		require.NoError(t, err)
		e.cards[name] = c
		return c
	}
	ask := func(c Card, r Request) {
		r.Card, r.Created = c.ID, now.Add(-time.Hour)
		_, _, err := a.store.mutateGate(t.Context(), testWS, c.ID, func(_ *Card, put func(Request) Request) error {
			put(r)
			return nil
		})
		require.NoError(t, err)
	}
	log := func(c Card, entry Entry) {
		entry.At = now.Add(-2 * time.Hour)
		_, err := a.tl.append(t.Context(), testWS, c.ID, entry)
		require.NoError(t, err)
	}
	claims := func(c Card) {
		defer a.store.lock(testWS)()
		require.NoError(t, a.store.setClaimLocked(t.Context(), testWS, claim{Card: c.ID, Step: c.Step, Agent: dev.address(), Run: "fs_1", At: now, Started: true}))
	}
	later := now.Add(10 * time.Minute)

	add("queued", "dev", stateQueued, nil)
	claims(add("working", "dev", stateWorking, nil))
	asks := add("asks", "dev", stateAsksYou, func(c *Card) { c.Ask = "Which colour?" })
	claims(asks)
	ask(asks, Request{Step: "dev", Kind: requestQuestion, From: dev.address(), To: userLocal, Ask: "Which colour?", Fallback: &Fallback{After: time.Hour, To: "model:opus"}, Deadline: &later})
	add("self", "dev", stateAsksYou, func(c *Card) { c.Ask = strings.Replace(askYourStep, "%s", "Developer", 1) })
	add("byHand", "dev", stateAsksYou, func(c *Card) { c.Ask = askByHand })
	add("silent", "dev", stateAsksYou, nil)
	approve := add("approve", gate, stateWaitsForApproval, nil)
	ask(approve, Request{Step: gate, Kind: requestGate, To: userLocal, Decider: userLocal, Fallback: &Fallback{After: time.Hour, To: "model:opus"}, Paused: true, PausedLeft: 9 * time.Minute})
	model := add("model", gate, stateWaitsForApproval, nil)
	ask(model, Request{Step: gate, Kind: requestGate, To: "model:opus", Decider: userLocal, Started: true, Fallback: &Fallback{After: time.Hour, To: "model:opus"}})
	given := add("given", gate, stateWaitsForApproval, nil)
	ask(given, Request{Step: gate, Kind: requestGate, To: userLocal, Decider: userLocal, GivenBack: true})
	log(given, Entry{Kind: entryMark, By: userLocal, Step: gate, Text: markNoFallback + "it is limited"})
	add("cap", "dev", stateCapReached, func(c *Card) { c.Why = "Developer used 3 rounds" })
	add("blocked", "dev", stateBlocked, func(c *Card) { c.Why = "no network" })
	add("limit", "dev", stateWaitsForLimit, nil)
	add("landing", "merge", stateWorking, func(c *Card) { c.Landing = &Landing{Go: true, Asked: true} })
	add("landed", "done", stateDone, func(c *Card) { c.Landing = &Landing{Commit: "abcdef012345", At: early} })
	past := func(kind string) *PastDecision { return &PastDecision{By: "model:opus", At: early, Kind: kind} }
	opus := &Fallback{After: time.Hour, To: "model:opus"}
	secrets := RiskMark{Label: "secrets", Path: keychainFile}
	for name, at := range map[string]struct {
		r     Request
		risk  *CardRisk
		conds []string
	}{
		"timer":    {Request{Fallback: opus, Deadline: &later}, &CardRisk{}, nil},
		"held":     {Request{Fallback: opus, Deadline: &later}, &CardRisk{Marks: []RiskMark{secrets}}, nil},
		"twice":    {Request{Fallback: opus, Deadline: &later}, &CardRisk{Marks: []RiskMark{secrets, {Label: "phone", Path: "client/a.swift"}}}, []string{"data"}},
		"stopped":  {Request{Fallback: opus, Deadline: &later, Past: past(verdictApprove)}, &CardRisk{Marks: []RiskMark{secrets}}, nil},
		"reading":  {Request{Fallback: opus, Deadline: &later}, nil, nil},
		"unread":   {Request{Fallback: opus, Deadline: &later}, &CardRisk{Err: unreadSlow}, nil},
		"returned": {Request{NoFallback: noFallbackTakenBack, Past: past(verdictApprove)}, &CardRisk{}, nil},
		"failed":   {Request{NoFallback: noFallbackFailed, Past: past("")}, &CardRisk{}, nil},
		"atLimit":  {Request{Fallback: opus, WaitsForLimit: true, LimitBack: &later}, &CardRisk{}, nil},
		"noDate":   {Request{Fallback: opus, WaitsForLimit: true}, &CardRisk{}, nil},
	} {
		if at.risk != nil {
			at.risk.Rules = rulesHash(b.Risk)
		}
		c := add(name, "merge", stateWaitsForApproval, func(c *Card) { c.Risk, c.Conditions = at.risk, at.conds })
		at.r.Kind, at.r.Step, at.r.To, at.r.Decider = requestGate, "merge", userLocal, userLocal
		ask(c, at.r)
	}
	log(e.cards["held"], Entry{Kind: entryMark, By: dev.address(), Step: "merge", Text: markOnlyYou + markWords([]RiskMark{secrets})})
	log(e.cards["unread"], Entry{Kind: entryMark, By: dev.address(), Step: "merge", Text: markUnread})
	yes := &Verdict{Kind: verdictApprove, By: "model:opus", At: early, Notes: "fine", ByFallback: true}
	ask(add("willLand", "merge", stateWorking, func(c *Card) { c.Landing = &Landing{Go: true, Asked: true} }), Request{Step: "merge", Kind: requestGate, To: "model:opus", Decider: userLocal, Verdict: yes})
	ask(add("didLand", "done", stateDone, func(c *Card) { c.Landing = &Landing{Commit: "abcdef012345", At: early} }), Request{Step: "merge", Kind: requestGate, To: "model:opus", Decider: userLocal, Verdict: yes})
	add("wont", "dev", stateWontDo, nil)
	add("lost", "gone", stateAsksYou, func(c *Card) { c.Ask = "Where to?" })
	decided := add("decided", "dev", stateWorking, func(c *Card) { c.Marks.DecidedForYou = true })
	log(decided, Entry{Kind: entryMove, By: userLocal, From: "analyst", To: "dev", Why: "good"})
	log(decided, Entry{Kind: entryVerdict, By: "model:opus", Step: gate, Text: verdictApprove, ByFallback: true, Why: "fine"})
	log(decided, Entry{Kind: entryPost, By: userLocal, Text: "A post of the owner"})
	log(decided, Entry{Kind: entryMark, By: userLocal, Step: gate, Text: markGateApplies + "UI"})
	log(decided, Entry{Kind: entryMark, By: userLocal, Step: "merge", Text: markReverted})
	log(decided, Entry{Kind: entryRetro, By: dev.address(), Text: "x", Run: "fs_9"})

	e.view = watcherOf(t, a, b)
	return e
}

func (e *wordsEnv) gate() string { return e.cards["approve"].Step }

func (e *wordsEnv) pages() []string {
	out := []string{boardPage(e.b.ID), teamPage(e.b.ID), howtoPage(e.b.ID), kindJournal + ":" + e.b.ID, journalPage(e.b.ID, journalFilter{Kind: filterAll}), journalPage(e.b.ID, journalFilter{Agent: agentUser, Kind: filterAll}), gatePage(e.b.ID, e.gate(), "")}
	for _, c := range e.cards {
		out = append(out, cardPage(c.ID), cardPage(c.ID)+"?moves=1", gatePage(e.b.ID, e.gate(), c.ID))
	}
	slices.Sort(out)
	return out
}

func (e *wordsEnv) tree(a *app, page string, mac bool) sdui.Node {
	n := a.pageTreeFor(e.t.Context(), testWS, page, mac)
	require.NoError(e.t, internalsdui.Validate(n.ForSlot()), page)
	return n
}

var (
	saysYou    = regexp.MustCompile(`(?i)\b(you|your|yours|my|mine)\b`)
	watcherToo = []string{"Anna (you)", " · you watch", "I needs you", "I Needs you"}
)

func TestAWatcherIsNeverCalledYou(t *testing.T) {
	e := newWordsEnv(t)
	for _, page := range e.pages() {
		for _, mac := range []bool{true, false} {
			n := e.tree(e.view, page, mac)
			raw, err := json.Marshal(n)
			require.NoError(t, err)
			text := string(raw) + e.view.keyLine(testWS, page)
			require.NotContains(t, text, textGone, page)
			require.NotContains(t, text, textCannotShow, page)
			for _, ok := range watcherToo {
				text = strings.ReplaceAll(text, ok, "")
			}
			text = regexp.MustCompile(`"(kind|id|state)":"[^"]*"`).ReplaceAllString(text, "")
			for _, at := range saysYou.FindAllStringIndex(text, -1) {
				t.Errorf("%s (mac %v): …%s…", page, mac, text[max(0, at[0]-60):min(len(text), at[1]+30)])
			}
		}
	}
}

func TestWordsForTheOwnerAndForAWatcher(t *testing.T) {
	e := newWordsEnv(t)
	v := e.view.viewerOf(testWS, boardPage(e.b.ID))
	require.NotNil(t, v)
	gate, _ := stepOf(e.b, e.gate())
	role := func(step string) string { s, _ := stepOf(e.b, step); return roleTitle(e.b, s) }
	card := func(a *app, name string) Card { c, _ := a.store.card(testWS, e.cards[name].ID); return c }
	state := func(name string) func(*app) string {
		return func(a *app) string { text, tone := a.stateLine(e.b, card(a, name)); return text + "|" + tone }
	}
	row := func(name, kind string) func(*app) string {
		return func(a *app) string {
			for _, x := range a.tl.list(testWS, e.cards[name].ID, 0, 99) {
				if x.Kind == kind {
					r := a.eventRow(testWS, e.b, x)
					return strings.Join([]string{r.Label, r.Badge, r.Tone}, "|")
				}
			}
			return ""
		}
	}
	words := func(name string) func(*app) waitWords {
		return func(a *app) waitWords { w, _ := a.cardWords(testWS, card(a, name)); return w }
	}
	badge := func(name string) func(*app) string { return func(a *app) string { return words(name)(a).Badge } }
	line := func(name string) func(*app) string { return func(a *app) string { return words(name)(a).Line } }
	for name, at := range map[string]struct {
		words          func(*app) string
		owner, watcher string
	}{
		"asks":                  {state("asks"), role("dev") + " · asks you|warning", role("dev") + " · asks Nori|"},
		"approval":              {state("approve"), role(gate.ID) + " · waits for your approval|warning", role(gate.ID) + " · waits for Nori|"},
		"model decides":         {state("model"), role(gate.ID) + " · waits for your approval|warning", role(gate.ID) + " · waits for Opus (model)|"},
		"cap":                   {state("cap"), "Developer used 3 rounds|danger", "Developer used 3 rounds|"},
		"blocked":               {state("blocked"), "Blocked · no network|danger", "Blocked · no network|danger"},
		"queued":                {state("queued"), role("dev") + " · queued|", role("dev") + " · queued|"},
		"column":                {func(a *app) string { return a.cardColumn(card(a, "asks"), e.b) }, columnNeedsYou, columnProgress},
		"column of a gone step": {func(a *app) string { return a.cardColumn(card(a, "lost"), e.b) }, columnNeedsYou, columnBlocked},
		"given back":            {badge("given"), "Only you · taken back", "Only Nori · taken back"},
		"no fallback":           {badge("silent"), role("dev") + " asks you", role("dev") + " asks Nori"},
		"deciding":              {line("model"), "Opus is deciding now.", "Opus is deciding now."},
		"paused":                {line("approve"), "Opus waits until your question is answered. Then you have 9 min left.", "Opus waits until a question of Nori is answered. Then Nori has 9 min left."},
		"timer":                 {line("timer"), "If you don't answer by 12:10, Opus approves the card or sends it back.", "If Nori does not answer by 12:10, Opus approves the card or sends it back."},
		"held badge":            {badge("held"), "Only you · secrets", "Only Nori · secrets"},
		"held":                  {line("held"), "Only you decide. It changes " + keychainFile + ", and your Merge rule “secrets” leaves such cards to you.", "Only Nori decides. It changes " + keychainFile + ", and Nori’s Merge rule “secrets” leaves such cards to Nori."},
		"held twice":            {line("twice"), "Only you decide. It changes " + keychainFile + " (rule “secrets”) and client/a.swift (rule “phone”). Your Merge rules leave such cards to you. An agent marked it “data”.", "Only Nori decides. It changes " + keychainFile + " (rule “secrets”) and client/a.swift (rule “phone”). Nori’s Merge rules leave such cards to Nori. An agent marked it “data”."},
		"stopped":               {line("stopped"), "Only you decide. Opus approved the card, then a fix changed " + keychainFile + ". Your Merge rule “secrets” leaves such cards to you.", "Only Nori decides. Opus approved the card, then a fix changed " + keychainFile + ". Nori’s Merge rule “secrets” leaves such cards to Nori."},
		"reading":               {line("reading"), "Only you decide until Clubmate has read which files the card changes.", "Only Nori decides until Clubmate has read which files the card changes."},
		"unread":                {line("unread"), "Only you decide. Clubmate can't read which files the card changes: reading them took too long.", "Only Nori decides. Clubmate can't read which files the card changes: reading them took too long."},
		"taken back":            {line("returned"), "Only you decide. Opus approved the card at 09:00 and you took it back.", "Only Nori decides. Opus approved the card at 09:00 and Nori took it back."},
		"failed":                {line("failed"), "Only you decide. Opus could not decide; the thread says why.", "Only Nori decides. Opus could not decide; the thread says why."},
		"limit":                 {line("atLimit"), "If you don't answer, Opus decides after 12:10, when its usage limit resets.", "If Nori does not answer, Opus decides after 12:10, when its usage limit resets."},
		"limit unknown":         {line("noDate"), "If you don't answer, Opus decides when its usage limit resets.", "If Nori does not answer, Opus decides when its usage limit resets."},
		"held mark":             {row("held", entryMark), role("merge") + " · waits only for you: secrets · " + keychainFile + "||", role("merge") + " · waits only for Nori: secrets · " + keychainFile + "||"},
		"by fallback":           {row("decided", entryVerdict), "Opus (model) · approved|decided for you|", "Opus (model) · approved|decided for Nori|"},
		"mark":                  {row("decided", entryMark), role(gate.ID) + " · you made this gate apply: UI||", role(gate.ID) + " · Nori made this gate apply: UI||"},
		"post":                  {row("decided", entryPost), "You · posted||", "Nori · posted||"},
		"asked in the journal": {func(a *app) string {
			r := a.eventRow(testWS, e.b, Entry{Kind: entryQuestion, By: "model:opus", Text: "Why?"})
			return r.Label + "|" + r.Tone
		}, "Opus (model) · asks you|warning", "Opus (model) · asks Nori|"},
		"decided card": {func(a *app) string { return strings.Join(a.cardMarks(card(a, "decided")), ",") }, "decided for you", "decided for Nori"},
		"name": {func(a *app) string {
			return a.whoName(testWS, map[bool]Address{true: Address("person:" + testOwner), false: userLocal}[a.guest != nil])
		}, "you", "Nori"},
		"gate rule": {func(a *app) string {
			b, _ := a.store.board(testWS, e.b.ID)
			s, _ := stepOf(b, gate.ID)
			return a.gateSentence(testWS, b, s)
		}, "You decide", "Nori decides"},
		"waited": {func(a *app) string { return a.waiter().waited() }, "Waited for you", "Waited for Nori"},
	} {
		if name == "gate rule" {
			assert.True(t, strings.HasPrefix(at.words(e.owner), at.owner), at.words(e.owner))
			assert.True(t, strings.HasPrefix(at.words(v), at.watcher), at.words(v))
			continue
		}
		assert.Equal(t, at.owner, at.words(e.owner), "owner: "+name)
		assert.Equal(t, at.watcher, at.words(v), "watcher: "+name)
	}

	assert.True(t, hasText(e.tree(e.view, cardPage(e.cards["willLand"].ID), true), "**Opus approved the merge for Nori at 09:00.** Nori can take it back until the card is in main."))
	assert.True(t, hasText(e.tree(e.view, cardPage(e.cards["didLand"].ID), true), "**Opus approved the merge for Nori at 09:00.** The card landed in main at 09:00."))
	merge := e.tree(e.view, howtoPage(e.b.ID), true)
	assert.True(t, hasText(merge, "At Merge, Opus decides if Nori does not answer for 1 hour. When Nori is away, at once."))
	assert.True(t, hasText(merge, "Always wait for Nori: secrets, phone, data."))
	assert.NotContains(t, treeJSON(t, e.tree(e.view, howtoPage(e.b.ID)+"?form=merge", false)), "/form/")
	assert.True(t, hasText(e.tree(e.view, cardPage(e.cards["byHand"].ID), true), "Nori works on this step by hand"))
	assert.True(t, hasText(e.tree(e.view, cardPage(e.cards["silent"].ID), true), "This step waits for Nori"))
	assert.True(t, hasText(e.tree(e.view, cardPage(e.cards["asks"].ID), false), "Which colour?"))
}
