package main

import (
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/agent/codex"
	"clubmate/plugins/agents/internal/turntimes"
)

type timesTree struct {
	raw   string
	bars  map[string]sdui.Node
	table sdui.Node
	rows  map[string][]string
	links map[string]bool
}

func readTimes(t *testing.T, n sdui.Node) timesTree {
	t.Helper()
	raw, err := json.Marshal(n)
	require.NoError(t, err)
	require.NoError(t, internalsdui.Validate(n.ForSlot()))
	out := timesTree{raw: strings.ReplaceAll(string(raw), "\u00a0", " "), bars: map[string]sdui.Node{}, rows: map[string][]string{}, links: map[string]bool{}}
	for _, bar := range nodesOf(n, "timebar") {
		out.bars[bar.ID[strings.LastIndex(bar.ID, "/")+1:]] = bar
	}
	for _, table := range nodesOf(n, "table") {
		out.table = table
		for _, row := range table.Props["rows"].([]sdui.TableRow) {
			for _, c := range row.Cells {
				out.rows[row.ID] = append(out.rows[row.ID], strings.ReplaceAll(c.Text, "\u00a0", " "))
				out.links[row.ID] = out.links[row.ID] || c.Link
			}
		}
	}
	return out
}

func (r *timesRig) page(phone bool, page string) sdui.Node {
	return r.a.timesNode(pluginsdk.Workspace{ID: "w", Name: "sample"}, timesPlace{page: page, phone: phone})
}

func (r *timesRig) event(t *testing.T, slot, node, action string, value any) (any, error) {
	t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(t, err)
	return r.a.uiEvent(t.Context(), r.a.host, pluginsdk.UIEvent{WorkspaceID: "w", Slot: slot, NodeID: node, Action: action, Value: raw})
}

func periodReport(tools int) turntimes.Report {
	now := time.Date(2026, 12, 22, 8, 12, 0, 0, time.UTC)
	first := now.Add(-20 * 24 * time.Hour)
	r := turntimes.Report{From: now.Add(-7 * 24 * time.Hour), To: now, First: &first, Turns: 1611, Sessions: 670, Total: 546_000_000, Cut: 83, Parts: turntimes.Parts{Tools: 278_220_000, Model: 203_580_000, User: 64_140_000, Unknown: 60_000}, Estimated: true, Guessed: 10}
	for i := range tools {
		r.Tools = append(r.Tools, turntimes.ToolStat{Name: fmt.Sprintf("tool%03d", i), Calls: 10, Estimated: 10, Total: new(int64(1000 * (tools - i))), Median: new(int64(100)), Longest: &turntimes.Longest{Session: "agt_1", Turn: 1, Call: "c1", Ms: 400}})
	}
	return r
}

func timesShot(page string, r turntimes.Report) timesScreen {
	return timesScreen{Page: page, State: newTimesState(), Report: r, Ready: true, Workspace: "sample", Linked: func(string) bool { return true }, Loc: time.UTC}
}

func TestTimesPageSaysTheSameAsTheCommand(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1, 2, 3))
	r.serve(t)

	for page, args := range map[string]timesArgs{timesPageID: {}, timesPrefix + "agt_1": {Session: "agt_1"}} {
		got, err := r.times(t, pluginsdk.CommandRun{}, args)
		require.NoError(t, err)
		assert.EqualValues(t, 30_000, got["total"])
		assert.EqualValues(t, 9_000, got["tools"].([]any)[0].(map[string]any)["total"])
		for _, phone := range []bool{false, true} {
			testutil.Eventually(t, func() bool { return len(readTimes(t, r.page(phone, page)).rows) > 0 }, 5*time.Second)
			tree := readTimes(t, r.page(phone, page))
			assert.Equal(t, "Agent time · 30 s", tree.bars["time"].Props["title"])
			assert.Equal(t, []string{"Read", "3", "≈ 9.0 s", "3.0 s"}, tree.rows["tool/Read"][:4])
			assert.True(t, tree.links["tool/Read"])
		}
	}
}

func TestTimesPageReadsNoLog(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.writeLog(t, "agt_1", timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1))
	assert.Contains(t, readTimes(t, r.page(false, timesPrefix+"agt_1")).raw, "Reading the session log…")
	r.drain()
	require.NoError(t, os.RemoveAll(logPath(r.a.stateDir, "agt_1")))

	assert.Equal(t, "Agent time · 10 s", readTimes(t, r.page(false, timesPrefix+"agt_1")).bars["time"].Props["title"])
}

func TestPhoneFilterLeavesTheMacAlone(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	r.session("agt_1", "")
	r.a.loaded = make(chan struct{})
	close(r.a.loaded)
	r.serve(t)
	p := r.a.workspaceState("w")
	p.restored, p.selected = true, timesPageID
	mac := timesPlace{page: timesPageID}
	before := r.a.timesOf("w", mac)

	_, err := r.event(t, timesSidebarSlot, "pages", actSelect, timesPageID)
	require.NoError(t, err)
	_, err = r.event(t, timesMainSlot, timesPageID+"/days", actTimesPick, "30")
	require.NoError(t, err)
	_, err = r.event(t, timesSidebarSlot, "pages", actSelect, timesPrefix+"agt_1")
	require.NoError(t, err)

	assert.Equal(t, before, r.a.timesOf("w", mac))
	phone := timesPlace{page: timesPrefix + "agt_1", phone: true}
	assert.False(t, r.a.timesShown(timesKeyOf("w", phone.page, r.a.timesOf("w", phone))), "no phone looks")
	r.a.uiMu.Lock()
	r.a.present["w"], r.a.watched["w"] = true, []string{timesSection}
	r.a.uiMu.Unlock()
	assert.True(t, r.a.timesShown(timesKeyOf("w", phone.page, r.a.timesOf("w", phone))))
	assert.Equal(t, 30, r.a.timesOf("w", timesPlace{page: timesPageID, phone: true}).Filter.Days)
	assert.Equal(t, timesPageID, p.selected)

	_, err = r.event(t, mainSlot, timesPageID+"/agent", actTimesPick, codex.ID)
	require.NoError(t, err)
	assert.Equal(t, turntimes.Filter{Days: 7, Agent: codex.ID}, r.a.timesOf("w", mac).Filter)
	_, err = r.a.uiEvent(t.Context(), r.a.host, pluginsdk.UIEvent{WorkspaceID: "w", Slot: mainSlot, NodeID: timesPageID + "/all", Action: actTimesAll, Caller: "agt_1"})
	require.ErrorIs(t, err, errUserAction)
}

func TestTimesPageStates(t *testing.T) {
	t.Parallel()
	const session = timesPrefix + "agt_1"
	rec := record{ID: "agt_1", Agent: codex.ID, Title: "#6 Developer"}
	full := periodReport(1)
	full.Prev = &turntimes.Previous{Ready: true, Turns: 983, Total: 466_440_000, Parts: &turntimes.Parts{Tools: 46, Model: 54}}
	for _, tt := range []struct {
		name   string
		page   string
		report turntimes.Report
		change func(*timesScreen)
		want   []string
		never  []string
	}{
		{"session log is read", session, turntimes.Report{}, func(sc *timesScreen) { sc.Ready, sc.Session = false, &rec }, []string{"Reading the session log…", "A long session takes a few seconds.", `"loading":true`}, nil},
		{"session with no turns", session, turntimes.Report{}, func(sc *timesScreen) { sc.Session = &rec }, []string{"No finished turns yet", "Times appear after the first turn."}, nil},
		{"log deleted before it was read", session, turntimes.Report{}, func(*timesScreen) {}, []string{"No times for this session", "Its log was deleted before the times were read."}, []string{actTimesBack}},
		{"first pass", timesPageID, turntimes.Report{}, func(sc *timesScreen) { sc.Reading = timesReading{Of: 2773} }, []string{"Reading older sessions…", "0 of 2 773 read. You can leave this page."}, nil},
		{"filter matches nothing", timesPageID, turntimes.Report{}, func(sc *timesScreen) { sc.State.Filter.Agent = "qwen" }, []string{"No turns by Qwen (local) in the last 7 days", "Show all agents"}, nil},
		{"no turns at all", timesPageID, turntimes.Report{}, func(*timesScreen) {}, []string{"No turns in the last 7 days"}, []string{"Show all"}},
		{"numbers grow", timesPageID, full, func(sc *timesScreen) { sc.Reading = timesReading{Read: 12, Of: 2773} }, []string{"Reading older sessions: 12 of 2 773. The numbers grow until it ends. The previous 7 days are not compared until then.", "Sum of 1 611 turns in 670 sessions · 83 counted to their last event"}, []string{"was ", "No calls", "Prev. median"}},
		{"previous days are not read yet", timesPageID, full, func(sc *timesScreen) {
			sc.Reading, sc.Report.Prev = timesReading{Read: 12, Of: 2773}, &turntimes.Previous{Ready: true}
		}, []string{"are not compared until then"}, []string{"No turns in the previous"}},
		{"no earlier period", timesPageID, periodReport(1), func(sc *timesScreen) {
			sc.Report.Prev = &turntimes.Previous{From: time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)}
		}, []string{"Records start on Dec 2. Comparison starts on Dec 29, after two full periods."}, []string{"was ", "Prev. median", "previous 7 days"}},
		{"comparison", timesPageID, full, func(*timesScreen) {}, []string{"Previous 7 days · 129 h 34 min", "was 46%", "was 0%", "Prev. median", "No calls"}, nil},
		{"measured in another way", timesPageID, full, func(sc *timesScreen) {
			p := *full.Prev
			p.Differs = []string{turntimes.PartTools, turntimes.PartChecks}
			sc.Report.Prev = &p
		}, []string{"No “was” for Tools and checks: they were measured in another way before.", "was 54%"}, []string{"was 46%", "Prev. median"}},
		{"filter by an agent with no tokens", timesPageID, turntimes.Report{Turns: 2, Sessions: 2, Agents: []string{agentClaude, codex.ID}, Total: 20_000, Parts: turntimes.Parts{Model: 20_000}}, func(sc *timesScreen) { sc.State.Filter.Agent = codex.ID }, []string{"Not measured for Codex."}, nil},
		{"calls that never ran", timesPageID, periodReport(1), func(sc *timesScreen) { sc.Report.Tools[0].NeverRan = 4 }, []string{"10 · 6 timed"}, nil},
		{"deleted log", timesPageID, periodReport(1), func(sc *timesScreen) { sc.Linked = func(string) bool { return false } }, []string{"The numbers stay for 90 days. With no log, the longest call is not a link.", "0.4 s"}, []string{actTimesLongest}},
		{"codex", session, turntimes.Report{Turns: 2, TurnList: []turntimes.TurnRef{{Turn: 1}, {Turn: 2, Live: true}}, Agents: []string{codex.ID}, Models: []string{"6.3 Astra"}, CutTurns: []int{1}, Total: 20_000, Parts: turntimes.Parts{Model: 15_000, Unknown: 5_000}, Tools: []turntimes.ToolStat{{Name: "edit", Calls: 3, NotMeasured: 3}}}, func(sc *timesScreen) { sc.Session = &rec }, []string{"Not measured for Codex.", "Not measured: Codex sent the start and the result of some calls together.", "Codex · 6.3 Astra", "2 turns · pauses between turns not counted · turn 1 counted to its last event", "Agent time · 20 s so far", "Turn 2 of 2 · now", "All 2 turns", "#6 Developer"}, []string{`"0 s"`, "<0.1 s"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			for _, phone := range []bool{false, true} {
				sc := timesShot(tt.page, tt.report)
				tt.change(&sc)
				sc.Phone = phone
				raw := readTimes(t, timesPage(sc)).raw
				for _, want := range tt.want {
					if phone && slices.Contains([]string{"Codex · 6.3 Astra", "#6 Developer"}, want) {
						continue
					}
					assert.Contains(t, raw, want)
				}
				for _, never := range tt.never {
					assert.NotContains(t, raw, never)
				}
			}
		})
	}
}

func TestTimesTableFoldsAndSorts(t *testing.T) {
	t.Parallel()
	report := periodReport(300)
	report.Inner = slices.Clone(report.Tools)
	report.InnerCalls = 3000
	sc := timesShot(timesPageID, report)
	ids := func() []string {
		var out []string
		for _, row := range nodesOf(timesPage(sc), "table")[0].Props["rows"].([]sdui.TableRow) {
			out = append(out, row.ID)
		}
		return out
	}

	assert.Equal(t, []string{"tool/tool011", timesMore, timesInner}, ids()[11:])
	assert.Equal(t, "288 more tools · ≈ 11 h 34 min", readTimes(t, timesPage(sc)).rows[timesMore][0])
	sc.Phone = true
	assert.Len(t, ids(), 10)
	sc.State.Open = map[string]bool{timesMore: true, timesInner: true, timesInnerMore: true}
	readTimes(t, timesPage(sc))
	assert.Len(t, ids(), 603)
	sc.State.Sort = sdui.Sort{Column: colTool}
	sc.Report.Tools[299].Total, sc.Report.Tools[299].NotMeasured = nil, 10
	assert.Equal(t, "tool/tool000", ids()[0])
	sc.State.Sort = sdui.Sort{Column: colTotal}
	assert.Equal(t, []string{"tool/tool298", "tool/tool299"}, []string{ids()[0], ids()[300]})
	sc.State.Sort = sdui.Sort{Column: colTokens}
	readTimes(t, timesPage(sc))
	assert.Equal(t, "tool/tool000", ids()[0], "a sort by a column that is not there is the first sort")
}

func TestOpenRowOnThePhoneKeepsTheTimesThatHaveNoPrevious(t *testing.T) {
	t.Parallel()
	report := periodReport(1)
	report.Prev = &turntimes.Previous{Ready: true, Turns: 983, Total: 466_440_000, Differs: []string{turntimes.PartTools}}
	report.Tools[0].Was, report.Tools[0].Why = &turntimes.ToolStat{Calls: 7}, "measured in another way"
	sc := timesShot(timesPageID, report)
	was := func() []string {
		var out []string
		for _, c := range nodesOf(timesPage(sc), "table")[0].Props["rows"].([]sdui.TableRow)[0].Was {
			out = append(out, c.Text)
		}
		return out
	}

	assert.Equal(t, []string{"Previous 7 days", "7", "", "", "", "", "0"}, was())
	sc.Phone = true
	assert.Equal(t, []string{"Previous 7 days", "7", "—", "—", "—", "—", "0"}, was())
}

func TestResultTokensOnThePhoneSayTheyAreAGuessBesideTheNumber(t *testing.T) {
	t.Parallel()
	report := periodReport(1)
	report.Tokens = &turntimes.Tokens{}
	report.Tools[0].Tokens = 841_000
	sc := timesShot(timesPageID, report)
	column := func() []string {
		table := nodesOf(timesPage(sc), "table")[0]
		last := len(sc.columns()) - 1
		return []string{table.Props["columns"].([]sdui.Column)[last].Title, table.Props["rows"].([]sdui.TableRow)[0].Cells[last].Text}
	}

	assert.Equal(t, []string{"Result tokens ≈", "841k"}, column())
	sc.Phone = true
	assert.Equal(t, []string{"Result tokens", "≈ 841k"}, column())
}

func TestTimesWords(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []string{"≈ 7.1 s", "<0.1 s"}, []string{guessed(timesDur(7_100)), guessed(timesDur(3))})
	for ms, want := range map[int64]string{0: "<0.1 s", 7_100: "7.1 s", 9_960: "10 s", 43_600: "44 s", 59_700: "1 min", 295_000: "4 min 55 s", 599_600: "10 min", 960_000: "16 min", 69_420_000: "19 h 17 min"} {
		assert.Equal(t, want, timesDur(ms), strconv.FormatInt(ms, 10))
	}
	for n, want := range map[int64]string{999: "999", 315_400: "315k", 999_500: "1.0M", 21_400_000: "21.4M", 3_918_000_000: "3\u00a0918M"} {
		assert.Equal(t, want, tokenCount(n))
	}
	assert.Equal(t, []int64{34, 33, 33}, splitWhole([]int64{1, 1, 1}, 100))
}

func TestRevealOpensTheCall(t *testing.T) {
	t.Parallel()
	r := newTimesRig(t)
	s := r.session("agt_1", "")
	r.a.loaded = make(chan struct{})
	close(r.a.loaded)
	log := timesLines(t, "agt_1", 0, time.Now().Add(-time.Hour), 1, 2)
	r.writeLog(t, "agt_1", log)
	r.a.sessions["agt_1"] = newSession(s.rec, newEventLog(logPath(r.a.stateDir, "agt_1")), false, func(string, bool) {})
	reveal := func(cmd pluginsdk.CommandRun, call string) error {
		cmd.WorkspaceID = "w"
		_, err := r.a.revealCommand(t.Context(), cmd, revealArgs{Session: "agt_1", Call: call})
		return err
	}

	require.ErrorIs(t, reveal(pluginsdk.CommandRun{Caller: "agt_1"}, "c1"), errUserAction)
	require.EqualError(t, reveal(pluginsdk.CommandRun{}, "c9"), "This call is no longer in the chat")
	require.NoError(t, reveal(pluginsdk.CommandRun{}, "c1"))
	assert.Equal(t, "agt_1/tool/c1", r.a.sessionState("w", "agt_1").anchor)
	assert.Equal(t, "agt_1", r.a.workspaceState("w").selected)

	r.serve(t)
	_, err := r.times(t, pluginsdk.CommandRun{}, timesArgs{})
	require.NoError(t, err)
	r.page(true, timesPageID)
	testutil.Eventually(t, func() bool {
		_, ready := r.a.times.report(reportKey{Workspace: "w", Filter: newTimesState().Filter})
		return ready
	}, 5*time.Second)
	reply, err := r.event(t, timesMainSlot, timesPageID+"/tools", actTimesLongest, "tool/Read")
	require.NoError(t, err)
	raw, err := json.Marshal(reply)
	require.NoError(t, err)
	assert.JSONEq(t, `{"open":{"session":"agt_1","entry":"c1"}}`, string(raw))
}
