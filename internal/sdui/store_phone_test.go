package sdui_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil/storecontract"
	"clubmate/pkg/sdui"
)

func compiledTree(t *testing.T, tree sdui.Node) *sdui.Keyed {
	t.Helper()
	compiled, err := internalsdui.CompileScreen(sdui.Screen{Tree: tree}, nil, nil)
	require.NoError(t, err)
	var parts struct {
		Tree json.RawMessage `json:"tree"`
	}
	require.NoError(t, json.Unmarshal(compiled, &parts))
	keyed, err := sdui.IndexKeyed(parts.Tree)
	require.NoError(t, err)
	return keyed
}

func rowsOf(t *testing.T, n sdui.Node) []sdui.Item {
	t.Helper()
	raw, err := json.Marshal(n.Props["items"])
	require.NoError(t, err)
	var items []sdui.Item
	require.NoError(t, json.Unmarshal(raw, &items))
	return items
}

func slotTree(t *testing.T, tree sdui.Node) (sdui.Node, []byte) {
	t.Helper()
	raw, err := internalsdui.Downlevel(compiledTree(t, tree), nil, time.Now(), nil)
	require.NoError(t, err)
	var n sdui.Node
	require.NoError(t, json.Unmarshal(raw, &n))
	return n, raw
}

var routeSteps = []sdui.RouteStep{
	{ID: "analyst", Label: "Analyst", State: sdui.StepDone},
	{ID: "architect", Label: "Architect", State: sdui.StepSkipped, Note: "skipped by hand · you, 22:59", Gate: "gate · you · 60 min → Fable (model)"},
	{ID: "dev", Label: "Developer", State: sdui.StepHere, Note: "here · ↺ 1 of 3"},
	{ID: "qa", Label: "QA", State: sdui.StepAhead, Back: "↩ back to Developer, cap 3"},
	{ID: "merge", Label: "Merge", Role: "Requester", State: sdui.StepAhead, Gate: "gate · you · no fallback · final"},
}

var timedSteps = []sdui.RouteStep{
	{ID: "analyst", Label: "Analyst", State: sdui.StepDone, Time: "14 min", Split: "12 min work · 2 min in line"},
	{ID: "designer", Label: "Designer", State: sdui.StepUnvisited, Fold: "2 steps not visited"},
	{ID: "plan", Label: "Developer: plan", State: sdui.StepUnvisited, Fold: "2 steps not visited"},
	{
		ID: "dev", Label: "Developer: code", State: sdui.StepDone, Time: "1 h 24 min", Count: "2 visits",
		Visits: []sdui.TimeVisit{{Span: "10:18–11:31", Value: "1 h 13 min", Split: "53 min work · 20 min waited for the limit"}, {Span: "11:38–11:49", Value: "11 min", Split: "work"}},
	},
	{ID: "qa", Label: "QA", State: sdui.StepWaits, Note: "waiting for you", Time: "38 min", Parts: []sdui.TimeLine{{Label: "Since 12:25", Value: "6 min"}, {Label: "Work", Value: "32 min"}}},
	{ID: "merge", Label: "Merge", Role: "Requester", State: sdui.StepAhead, Gate: "gate · you · no fallback · final"},
}

func timeNodes() sdui.Node {
	return sdui.VStack(
		sdui.Timebar("time", "3 h 31 min so far", "09:00 – now 12:31",
			[]sdui.TimeSegment{{From: 0, To: 0.1, Shape: sdui.ShapeWaited}, {From: 0.1, To: 1, Shape: sdui.ShapeWork}},
			[]sdui.TimeRow{{Shape: sdui.ShapeWaited, Label: "Waited for you", Value: "26 min"}, {Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: "Waited for the limit", Value: "7 h 18 min", Detail: "Claude weekly · 03:43–11:01\n7 h 16 min 43 s before the reset · 1 min 32 s after"}, {Shape: sdui.ShapePause, Label: "Other pauses", Value: "46 min", Detail: "46 min stuck"}}),
		sdui.RouteTitled("route", "Route", timedSteps),
		sdui.CardPaths("paths", sdui.CardPathsProps{
			Title: "History", Count: "1 card", Span: "21 Dec · as of 18:04",
			Steps:  []sdui.PathStep{{ID: "dev", Label: "Developer: code"}, {ID: "done", Label: "Done"}},
			Ticks:  []sdui.PathTick{{At: 0, Label: "22:34", Main: true}},
			Cuts:   []sdui.PathCut{{From: 0.4, To: 0.6, Value: "8 h 25 min", Span: "02:26–10:51", Note: "#1 at Developer: code"}},
			Legend: []sdui.PathKey{{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: "Waited for the limit"}, {Shape: sdui.ShapeBack, Label: "Sent back"}},
			Cards: []sdui.PathCard{{
				ID: "fc_1", Tag: "#1", Title: "Agent secrets", Total: "6 h 54 min in all", Detail: "1 h waited for you", Activity: "open", Longest: "Developer: code · 12:10–18:04 · 5 h 54 min",
				Limit:  sdui.TimeLine{Label: "3 h 1 min waited for the limit", Value: "Claude weekly · 13:02–16:03"},
				Visits: []sdui.PathVisit{{Row: 0, From: 0, To: 1, Title: "#1 Developer: code", Span: "12:10–18:04", Value: "5 h 54 min", Waited: "13:02–16:03 waited for the Claude weekly limit", Parts: []sdui.TimeSegment{{From: 0, To: 0.5, Shape: sdui.ShapeUnknown}, {From: 0.5, To: 1, Shape: sdui.ShapePause, Kind: sdui.KindLimit}}}},
				Sums:   []sdui.PathSum{{Row: 0, Value: "5 h 54 min"}},
				End:    &sdui.PathEnd{Row: 1, At: 1},
			}},
		}),
	)
}

func TestTimeNodesFallBackToRowsWithTheSameNumbers(t *testing.T) {
	caps := &sdui.Caps{Nodes: map[string]int{"stack": 1, "list": 1}}
	var old sdui.Node
	require.NoError(t, json.Unmarshal(internalsdui.ForEnv(compiledTree(t, timeNodes()), sdui.Env{}, caps).JSONWithoutAutoIDs(), &old))
	slot, raw := slotTree(t, timeNodes())

	marked := slices.Clone(timedSteps)
	for i := range marked {
		marked[i].Tag = "new"
		marked[i].StepMarks = sdui.StepMarks{No: 1, Short: "Nora", Vacant: true, Decides: "only you", Also: "also to step 2", Counts: "back: 1 in", Pick: &sdui.StepPick{Who: "Nora"}}
	}
	assert.Equal(t, sdui.Route("r", timedSteps).Fallback, sdui.WithRoutePlan(sdui.Route("r", marked), "1 step", []sdui.StepTray{{Steps: []string{"dev"}}}).Fallback)

	for name, tree := range map[string]sdui.Node{"client without the nodes": old, "slot": slot} {
		assert.Equal(t, []sdui.Item{
			{ID: "total", Label: "3 h 31 min so far", Detail: "09:00 – now 12:31"},
			{ID: "waited", Label: "26 min waited for you"},
			{ID: "limit", Label: "7 h 18 min waited for the limit", Detail: "Claude weekly · 03:43–11:01", Caption: "7 h 16 min 43 s before the reset · 1 min 32 s after"},
			{ID: "pause", Label: "46 min other pauses", Detail: "46 min stuck"},
		}, rowsOf(t, tree.Children[0]), name)
		assert.Equal(t, []sdui.Item{
			{ID: "title", Label: "Route", Section: true},
			{ID: "analyst", Label: "Analyst", Detail: "14 min", Caption: "12 min work · 2 min in line", Icon: "checkmark.circle"},
			{ID: "designer", Label: "Designer", Detail: "Not visited", Icon: "circle.dashed", Faint: true},
			{ID: "plan", Label: "Developer: plan", Detail: "Not visited", Icon: "circle.dashed", Faint: true},
			{ID: "dev", Label: "Developer: code", Detail: "1 h 24 min · 2 visits", Icon: "checkmark.circle"},
			{ID: "dev/visit/1", Label: "Visit 1 · 10:18–11:31", Detail: "1 h 13 min · 53 min work · 20 min waited for the limit"},
			{ID: "dev/visit/2", Label: "Visit 2 · 11:38–11:49", Detail: "11 min · work"},
			{ID: "qa", Label: "QA", Detail: "38 min · waiting for you", Icon: "bubble.left", Tone: "warning"},
			{ID: "qa/part/1", Label: "Since 12:25", Detail: "6 min"},
			{ID: "qa/part/2", Label: "Work", Detail: "32 min"},
			{ID: "merge", Label: "Merge · Requester", Detail: "gate · you · no fallback · final", Icon: "circle"},
		}, rowsOf(t, tree.Children[1]), name)
		assert.Equal(t, []sdui.Item{
			{ID: "title", Label: "History · 1 card · 21 Dec · as of 18:04", Section: true},
			{ID: "fc_1", Label: "#1 Agent secrets", Detail: "6 h 54 min in all · 1 h waited for you", Caption: "Developer: code · 12:10–18:04 · 5 h 54 min", Activity: "open"},
			{ID: "fc_1/limit", Label: "3 h 1 min waited for the limit", Detail: "Claude weekly · 13:02–16:03", Activity: "open"},
		}, rowsOf(t, tree.Children[2]), name)
	}
	assert.Contains(t, slot.Children[2].Props, "newer")
	storecontract.Check(t, "./internal/sdui", "sdui-times.json", storecontract.Indent(t, raw))
}

func spendNodes() sdui.Node {
	return sdui.VStack(
		sdui.TimebarOf("spend", sdui.TimebarProps{
			Title: "$84.2 at API rates", Span: "Weekly share not recorded", Note: "Shares cover Claude only.",
			Rows: []sdui.TimeRow{{Shape: sdui.ShapeWork, Label: "Planning", Value: "3%", Bar: 0.07, Amount: "$3.0"}},
			Foot: &sdui.TimeLine{Label: "Includes repeat visits", Value: "$11.7 · 14%"},
		}),
		sdui.RouteTable("route", "Route", []string{"Time", "API ($)", "Share"}, []sdui.RouteStep{
			{
				ID: "dev", Label: "Developer: code", State: sdui.StepDone, Time: "1 h 54 min", Count: "2 visits", Spend: "42.6", Share: "51%", Usage: "Codex · usage not reported, excluded from total",
				Visits: []sdui.TimeVisit{{Span: "23:52–01:14", Value: "1 h 22 min", Spend: "33.8", Share: "40%"}, {Span: "01:21–01:45", Value: "32 min", Spend: "8.8", Share: "11%"}},
				Tail:   []sdui.TimeLine{{Label: "1 repeat visit", Value: "32 min", Spend: "8.8", Share: "11%"}},
			},
			{ID: "merge", Label: "Merge", State: sdui.StepDone, Time: "53 min", Spend: "5.3", Share: "6%", Parts: []sdui.TimeLine{{Label: "Merge review", Spend: "2.3", Share: "3%"}}},
			{ID: "retro", Label: "Retro", State: sdui.StepDone, Plain: true, Count: "1 run", Spend: "8.6", Share: "10%", Split: "After Done · excluded from time"},
		}),
		sdui.CardPaths("paths", sdui.CardPathsProps{
			Title: "History", Count: "2 cards", Open: "open",
			Steps:   []sdui.PathStep{{ID: "dev", Label: "Developer: code"}},
			Period:  &sdui.PathPeriod{Value: "30d", Options: []sdui.Option{{Value: "7d", Label: "Last 7 days"}, {Value: "30d", Label: "Last 30 days"}}, Action: "journalPeriod"},
			Week:    "This week · ≈6% of Claude’s limit on this board, 18% in all.",
			Summary: &sdui.PathSummary{Title: "$84.2 at API rates", Span: "1 finished card", Rows: []sdui.TimeRow{{Shape: sdui.ShapeWork, Label: "Code", Value: "51%", Bar: 1, Amount: "$42.6"}}},
			Table: &sdui.PathTable{Columns: []string{"Card", "Time", "Waited for you", "Planning", "Code", "Checks and merge", "Retro", "At API rates"}, Lines: []sdui.PathLine{
				{ID: "fc_2", Kind: sdui.PathLineCard, Tag: "#2", Title: "Memory plugin", Time: "13 h 9 min", Waited: "8 h 25 min", Shares: []string{"3%", "51%", "36%", "10%"}, Bar: 1, Amount: "$84.2", Activity: "a2", Detail: "13 h 9 min in all · 8 h 25 min waited for you", Split: "Planning 3% · Code 51% · Checks and merge 36% · Retro 10%", Limit: sdui.TimeLine{Label: "3 h 4 min waited for the limit", Value: "Claude weekly · 2 waits"}},
				{ID: "total", Kind: sdui.PathLineTotal, Title: "1 finished card", Shares: []string{"3%", "51%", "36%", "10%"}, Amount: "$84.2"},
				{ID: "fc_3", Kind: sdui.PathLineOpen, Tag: "#3", Title: "Agent secrets", Time: "6 h 54 min", Note: "In progress · Developer: code", Bar: 0.7, Amount: "at least $58.0", Activity: "a3", Detail: "6 h 54 min so far · in Developer: code"},
				{ID: "note/1", Kind: sdui.PathLineNote, Title: "From 21 Dec · New sessions start without the advisor."},
			}},
			StoreWeek: sdui.TimeLine{Label: "This board · ≈6% of Claude’s weekly limit", Value: "All sessions used 18% this week"},
			Notes:     []string{"The chart shows the last card."},
			Repeat:    "Repeat visits · $11.7 · 14% of recorded usage",
			Largest:   "Largest step · Developer: code · 5 visits · 51%",
			Agents:    &sdui.PathAgents{Title: "Agents", Line: "Dev-1 · 5 visits · 51%", Head: "Agents · finished cards", Rows: []sdui.PathAgent{{Label: "Dev-1", Count: "5 visits", Bar: 1, Value: "51%"}}},
			Caption:   &sdui.TimeLine{Label: "20–21 Dec · 2 cards", Value: "as of 18:04"},
			Side:      &sdui.PathSide{Title: "Share · finished cards", Rows: []sdui.PathSideRow{{Row: 0, Count: "5 visits", Bar: 1, Value: "51%", Main: true}, {Row: 1, Count: "1 run", Bar: 0.2, Value: "10%"}}},
			Tail:      "Retro",
			Cards: []sdui.PathCard{{
				ID: "fc_2", Tag: "#2", Title: "Memory plugin", Total: "13 h 9 min in all", Activity: "a2",
				Visits: []sdui.PathVisit{{Row: 0, From: 0, To: 1, Title: "#2 Developer: code", Span: "23:52–01:14", Value: "1 h 22 min", Spend: "33.8", Share: "40%"}},
				Sums:   []sdui.PathSum{{Row: 0, Value: "1 h 54 min", Spend: "42.6", Share: "51%", Tail: []sdui.TimeLine{{Label: "1 repeat visit", Value: "32 min", Spend: "8.8", Share: "11%"}}}},
				Side:   &sdui.PathSide{Title: "Share of #2", Rows: []sdui.PathSideRow{{Row: 0, Bar: 1, Value: "51%"}}},
			}},
		}),
	)
}

func TestSpendFallsBackToRowsWithTheSameNumbers(t *testing.T) {
	slot, raw := slotTree(t, spendNodes())

	assert.Equal(t, []sdui.Item{
		{ID: "total", Label: "$84.2 at API rates", Detail: "Weekly share not recorded", Caption: "Shares cover Claude only."},
		{ID: "bar/1", Label: "Planning", Detail: "3% · $3.0"},
		{ID: "foot", Label: "Includes repeat visits", Detail: "$11.7 · 14%"},
	}, rowsOf(t, slot.Children[0]))
	assert.Equal(t, []sdui.Item{
		{ID: "title", Label: "Route", Section: true},
		{ID: "dev", Label: "Developer: code", Detail: "1 h 54 min · $42.6 · 51% · 2 visits", Caption: "Codex · usage not reported, excluded from total", Icon: "checkmark.circle"},
		{ID: "dev/visit/1", Label: "Visit 1 · 23:52–01:14", Detail: "1 h 22 min · $33.8 · 40%"},
		{ID: "dev/visit/2", Label: "Visit 2 · 01:21–01:45", Detail: "32 min · $8.8 · 11%"},
		{ID: "dev/tail/1", Label: "1 repeat visit", Detail: "32 min · $8.8 · 11%"},
		{ID: "merge", Label: "Merge", Detail: "53 min · $5.3 · 6%", Icon: "checkmark.circle"},
		{ID: "merge/part/1", Label: "Merge review", Detail: "$2.3 · 3%"},
		{ID: "retro", Label: "Retro · 1 run", Detail: "$8.6 · 10%", Caption: "After Done · excluded from time"},
	}, rowsOf(t, slot.Children[1]))

	paths := slot.Children[2]
	require.Equal(t, "stack", paths.Type)
	period := paths.Children[0].Children[3]
	assert.Equal(t, []any{"select", "30d", "journalPeriod"}, []any{period.Type, period.Props["value"], period.Props["action"]})
	assert.Equal(t, "open", paths.Children[1].Props["action"])
	assert.Equal(t, []sdui.Item{
		{ID: "week", Label: "This board · ≈6% of Claude’s weekly limit", Detail: "All sessions used 18% this week"},
		{ID: "summary", Label: "$84.2 at API rates", Detail: "1 finished card"},
		{ID: "bar/1", Label: "Code", Detail: "51% · $42.6"},
		{ID: "cards", Label: "Cards", Section: true},
		{ID: "fc_2", Label: "#2 Memory plugin", Detail: "13 h 9 min in all · 8 h 25 min waited for you", Caption: "$84.2 at API rates", Activity: "a2"},
		{ID: "fc_2/split", Label: "Planning 3% · Code 51%", Detail: "Checks and merge 36% · Retro 10%", Activity: "a2"},
		{ID: "fc_2/limit", Label: "3 h 4 min waited for the limit", Detail: "Claude weekly · 2 waits", Activity: "a2"},
		{ID: "fc_3", Label: "#3 Agent secrets", Detail: "6 h 54 min so far · in Developer: code", Caption: "at least $58.0 at API rates", Activity: "a3"},
		{ID: "note/1", Label: "From 21 Dec", Detail: "New sessions start without the advisor."},
		{ID: "notes/1", Label: "The chart shows the last card."},
		{ID: "steps", Label: "Steps · 1 finished card", Section: true},
		{ID: "steps/dev", Label: "Developer: code", Detail: "5 visits · 51%"},
		{ID: "steps/tail", Label: "Retro", Detail: "1 run · 10%"},
		{ID: "agents", Label: "Agents · 1 finished card", Section: true},
		{ID: "agents/1", Label: "Dev-1", Detail: "5 visits · 51%"},
	}, rowsOf(t, paths.Children[1]))
	storecontract.Check(t, "./internal/sdui", "sdui-spend.json", storecontract.Indent(t, raw))
}

func TestOldClientKeepsTheTimeAndTextOfARow(t *testing.T) {
	items := []sdui.Item{
		{ID: "move", Label: "Dev-1 · moved it", Detail: "Developer → QA", Lead: "23:45", Strong: true},
		{ID: "post", Label: "Arch-2 · posted", Lead: "23:48", Excerpt: "Проект для #2075:\nчасть 1"},
		{ID: "plain", Label: "Plain", Detail: "d"},
	}
	team := []sdui.Item{
		{ID: "columns", Label: "Role", Section: true, Cells: []sdui.ItemCell{{Text: "Filled by"}, {Text: "Now"}}},
		{ID: "dev", Label: "Developer", Cells: []sdui.ItemCell{{Text: "Dev-1", Detail: "agent · Claude Opus"}, {Text: "2 blocked", Detail: "#7, #6 at Merge", Tone: "danger"}}},
		{ID: "gate", Label: "Developer gate", Detail: "you decide", Under: true},
	}
	grid := []sdui.Item{
		{ID: "columns", Label: "Board roles", Section: true, Cells: []sdui.ItemCell{{Text: "Assigned to"}, {Text: "Current cards"}}, Grid: &sdui.ItemGrid{Label: "Board role"}},
		{ID: "person:1", Label: "Anna", Detail: "Watches", Icon: "person.crop.circle", Avatar: &sdui.Avatar{Text: "A", Colour: "magenta"}, Grid: &sdui.ItemGrid{Label: "Anna", Detail: "Watches", Apart: true}},
		{ID: "fill:dev", Label: "Developer", Detail: "Change assignment", Icon: "pencil", Grid: &sdui.ItemGrid{Label: "Developer", Detail: "Plan · Code", Change: "Change"}},
		{ID: "rolerow:dev:1", Label: "Dev-1", Detail: "Assigned to Developer · Agent", Caption: "Working on #3 · Agent secrets", Icon: "person.crop.circle", Grid: &sdui.ItemGrid{Column: 1, Label: "Dev-1", Detail: "Agent", Now: []sdui.GridNow{{Text: "Working on #3", Detail: "Agent secrets", Icon: "play.circle", Tone: "accent"}}}},
		{ID: "rolerow:dev:2", Label: "Dev-2", Detail: "Available for Developer · Agent", Icon: "person.crop.circle", Grid: &sdui.ItemGrid{Column: 1, Label: "Dev-2", Detail: "Agent", Lead: "Available instead"}},
		{ID: "assign:dev:2", Label: "Assign Dev-2", Icon: "person.badge.plus", Grid: &sdui.ItemGrid{Column: 2, Label: "Assign agent"}},
		{ID: "gate:dev", Label: "Developer gate", Detail: "You approve each card", Disabled: true, Grid: &sdui.ItemGrid{Label: "You approve each card", Still: true}},
		{ID: "fill:qa", Label: "QA", Detail: "Change assignment", Icon: "pencil", Grid: &sdui.ItemGrid{Label: "QA", Change: "Assign"}},
		{ID: "fill:sec", Label: "Security", Icon: "person.2", Grid: &sdui.ItemGrid{Label: "Security", Change: "Read only", Plain: true}},
	}
	picture := func(name string) *sdui.ImageRef {
		return &sdui.ImageRef{Path: "/Users/me/shots/" + name, Rel: name, Width: 1280, Height: 800}
	}
	result := sdui.VStack(
		sdui.StyledText("The gate shows the documents.", sdui.StyleLead),
		sdui.WithInset(sdui.WithWrap(sdui.HStack(sdui.StyledText("In main 37d7b38c4", sdui.StyleSecondary))), sdui.InsetIcon),
		sdui.WithLabelled(sdui.HStack(sdui.MutedText("1"), sdui.Text("Open the gate."))),
		sdui.Shots("shots", "agt_0000000000000001", []sdui.Shot{{Label: "Gate", Before: picture("b.png"), After: *picture("a.png")}, {After: *picture("n.png")}}),
	)
	attached := []sdui.Item{
		{ID: "wiki:notes", Label: "Notes", Detail: "Wiki page", Icon: "doc.text", Activity: "wiki:page/shop/notes.md", Menu: []sdui.MenuEntry{{Action: "detach", Label: "Detach"}}},
		{ID: "task:9", Label: "Task #9", Caption: "Task deleted", Disabled: true},
	}
	links := sdui.WithNumberLinks(sdui.Markdown("After card #47 and task #9."), map[string]string{"9": "Write the docs"}, map[string]map[string]string{"47": {"id": "fc_2", "title": "Attached"}})
	slot, raw := slotTree(t, sdui.VStack(sdui.List("journal", items, ""), sdui.Route("route", routeSteps), sdui.List("team", team, ""), sdui.List("grid", grid, ""), result, sdui.List("attached", attached, "").WithSearch("Search", "find", "no"), links))

	rows := rowsOf(t, slot.Children[0])
	assert.Equal(t, "23:45 · Developer → QA", rows[0].Detail)
	assert.Equal(t, "23:48", rows[1].Detail)
	assert.Equal(t, "Проект для #2075: часть 1", rows[1].Caption)
	assert.Equal(t, items[2], rows[2])
	assert.Equal(t, "Developer → QA", items[0].Detail)
	filled := rowsOf(t, slot.Children[2])[1]
	assert.Equal(t, "Dev-1 · agent · Claude Opus", filled.Detail)
	assert.Equal(t, "2 blocked · #7, #6 at Merge", filled.Caption)
	storecontract.Check(t, "./internal/sdui", "sdui-rows.json", storecontract.Indent(t, raw))
}

func stopDays() sdui.Node {
	table := sdui.Table("stops", []sdui.Column{{ID: "when", Title: "When"}}, []sdui.TableRow{{ID: "stop/1", Cells: []sdui.Cell{{Text: "Dec 20 03:12 – 10:01", Detail: "1 h 42 min after the reset"}}}}, "", sdui.Sort{})
	return sdui.TimeDays("limit", sdui.TimeDaysProps{
		Label: "Waited for the limit", Value: "9 h 16 min", Live: true, Lines: []string{"21 h 16 min across 4 sessions", "overlapping waits count once"}, Month: "Dec", WorkLabel: "Work", Open: "stopOpen", Table: &table,
		Days: []sdui.TimeDay{{Label: "20", Long: "Sun 20", Title: "Sun, Dec 20", Work: "8 h 40 min", Stopped: "6 h 49 min", WorkSpans: []sdui.TimeSpan{{From: 0, To: 0.1}}, StopSpans: []sdui.TimeSpan{{From: 0.13, To: 0.41}}}},
		Stops: []sdui.StopItem{
			{ID: "stop/1", Title: "Claude weekly", Value: "6 h 49 min", Lines: []string{"Dec 20 03:12 – 10:01", "3 sessions · Nobody else worked"}, Expanded: true, Facts: []sdui.TimeLine{{Label: "Session total", Value: "18 h"}}, Members: []sdui.StopMember{{ID: "agt_1", Title: "Nightly check", Detail: "03:12 – 10:01 · 6 h 49 min"}}},
			{ID: "stop/2", Title: "Codex", Value: "2 h 27 min", Lines: []string{"Dec 19 21:05 – 23:32"}},
		},
		More: &sdui.StopMore{ID: "group/stops", Label: "2 more stops"},
	})
}

func agentTimeNodes() sdui.Node {
	longest := sdui.Cell{Text: "18 min 21 s", Action: "timesLongest", Label: "Open", Link: true}
	return sdui.VStack(
		sdui.StackWideFrom(900,
			sdui.TimebarOf("time", sdui.TimebarProps{
				Title: "Agent time · 151 h 40 min", Span: "Dec 15 01:12 – now", Note: "Sum of 1 611 turns in 670 sessions", Style: sdui.TimebarParts,
				Rows: []sdui.TimeRow{{Shape: sdui.ShapeWork, Label: "Tools", Value: "≈ 90 h 10 min", Bar: 1, Amount: "59%", Was: "was 61%"}, {Shape: sdui.ShapeUnknown, Label: "Not measured", Value: "1 min", Amount: "0%", Was: "was 0%"}, {Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: "Waited for the limit", Value: "7 h 18 min", Detail: "Claude weekly · not in agent time"}},
			}),
			sdui.TimebarOf("tokens", sdui.TimebarProps{
				Title: "Tokens", Note: "Known for 1 440 of 1 611 turns", Style: sdui.TimebarValues, Heads: []string{"Last 7 days", "Previous 7 days"},
				Rows: []sdui.TimeRow{{Shape: sdui.ShapeWork, Label: "Written by model", Value: "41 M", Was: "38 M"}, {Shape: sdui.ShapeWork, Label: "Read from cache", Value: "9.1 B", Was: "8.2 B"}},
			}),
		),
		stopDays(),
		sdui.Timebar("session", "42 min 23 s", "03:30 – 18:08", []sdui.TimeSegment{{From: 0, To: 0.4, Shape: sdui.ShapeWork}, {From: 0.4, To: 1, Shape: sdui.ShapePause, Kind: sdui.KindLimit}},
			[]sdui.TimeRow{{Shape: sdui.ShapePause, Kind: sdui.KindLimit, Label: "Waited for the limit", Value: "6 h 49 min", Detail: "Claude weekly"}, {Shape: sdui.ShapePause, Label: "Other pauses", Value: "12 min"}}),
		sdui.WithColumnLayout(sdui.Table("tools", []sdui.Column{{ID: "tool", Title: "Tool"}, {ID: "total", Title: "Total", Align: "right", Width: 90}, {ID: "median", Title: "Median", Align: "right", Width: 70, Priority: 1, Under: "total"}, {ID: "longest", Title: "Longest", Align: "right", Width: 90}},
			[]sdui.TableRow{{ID: "go test", Cells: []sdui.Cell{{Text: "go test"}, {Text: "≈ 21 h"}, {Text: "44 s"}, longest}, Was: []sdui.Cell{{Text: "Previous 7 days"}, {Text: "≈ 19 h"}, {Text: "41 s"}}}}, "", sdui.Sort{Column: "total", Desc: true}), "Last 7 days", "Previous 7 days"),
		sdui.WithStepTimes(sdui.Route("route", []sdui.RouteStep{{
			ID: "dev", Label: "Developer: code", State: sdui.StepDone, Time: "1 h 22 min", Times: "times:agt_1",
			Visits: []sdui.TimeVisit{{Span: "23:52–01:14", Value: "1 h 22 min", Times: "times:agt_1"}},
		}}), "stepTimes"),
	)
}

func TestAgentTimesReachAnOldPhoneWithTheSameNumbers(t *testing.T) {
	slot, raw := slotTree(t, agentTimeNodes())

	assert.Equal(t, "vertical", slot.Children[0].Props["direction"])
	assert.Equal(t, []sdui.Item{
		{ID: "total", Label: "Agent time · 151 h 40 min", Detail: "Dec 15 01:12 – now", Caption: "Sum of 1 611 turns in 670 sessions"},
		{ID: "bar/1", Label: "Tools", Detail: "≈ 90 h 10 min · 59% · was 61%"},
		{ID: "bar/2", Label: "Not measured", Detail: "1 min · 0% · was 0%"},
		{ID: "limit", Label: "7 h 18 min waited for the limit", Detail: "Claude weekly · not in agent time"},
	}, rowsOf(t, slot.Children[0].Children[0]))
	assert.Equal(t, []sdui.Item{
		{ID: "total", Label: "Tokens", Caption: "Known for 1 440 of 1 611 turns"},
		{ID: "bar/1", Label: "Written by model", Detail: "41 M · 38 M"},
		{ID: "bar/2", Label: "Read from cache", Detail: "9.1 B · 8.2 B"},
	}, rowsOf(t, slot.Children[0].Children[1]))
	assert.Empty(t, slot.Children[1].Children)
	assert.Equal(t, []sdui.Item{
		{ID: "total", Label: "9 h 16 min waited for the limit so far", Detail: "21 h 16 min across 4 sessions · overlapping waits count once"},
		{ID: "stop/1", Label: "Claude weekly · 6 h 49 min", Detail: "Dec 20 03:12 – 10:01", Caption: "3 sessions · Nobody else worked"},
		{ID: "stop/2", Label: "Codex · 2 h 27 min", Detail: "Dec 19 21:05 – 23:32"},
		{ID: "more", Label: "2 more stops"},
	}, rowsOf(t, slot.Children[1]))
	assert.Equal(t, []sdui.Item{
		{ID: "total", Label: "42 min 23 s", Detail: "03:30 – 18:08"},
		{ID: "limit", Label: "6 h 49 min waited for the limit", Detail: "Claude weekly"},
		{ID: "pause", Label: "12 min other pauses"},
	}, rowsOf(t, slot.Children[2]))
	storecontract.Check(t, "./internal/sdui", "sdui-agent-times.json", storecontract.Indent(t, raw))
}

const opinionText = "Все подписки уходят 1-го числа. Это 400 посылок в день, а склад собирает 150.\nЯ взял заказы за ноябрь. В обычный день уходит 90 посылок, в самый занятой ушло 162, и последние 12 курьер забрал уже утром. Если подпишется хотя бы треть постоянных покупателей, на 1-е число придётся 400 наборов.\nПомочь может смена на выходных."

func partsProps() sdui.PartsProps {
	return sdui.PartsProps{
		Title: "Parts", Summary: "1 stuck · 2 of 4 done", Note: "You moved the card to Developer: plan at 15:20.", Foot: "Lines of code without tests, docs and generated files.",
		Columns: []string{"Lines planned", "written", "Lines written", "plan"}, Selected: "fc_7", Open: "partOpen", Act: "partAct", StateRight: true,
		Acts: []sdui.PartAct{{ID: "goon", Label: "Go on with the parts"}},
		Rows: []sdui.PartRow{
			{
				ID: "fc_7", Kind: sdui.PartRowPart, Number: "3.7", Title: ".env profiles", State: "Stuck at 15:28", Tone: sdui.PartBlocked, Planned: "2,400", Written: "2,263",
				Detail: "run.go conflicts with 3.5.", Way: "The other parts go on.",
				Acts: []sdui.PartAct{{ID: "retry", Label: "Try again", Icon: "arrow.clockwise", Key: "⌘↩"}, {ID: "leave", Label: "Leave out…", Confirm: "Leave out 3.7?", Message: "Its work is kept."}},
			},
			{ID: "fc_9", Kind: sdui.PartRowPart, Number: "3.9", Title: "Signing formats", State: "Waits for 3.7", Tone: sdui.PartWait, Planned: "2,900", From: "fc_7"},
			{
				ID: "done", Kind: sdui.PartRowFinished, Title: "3.1, 3.2", State: "Done, in the branch of #3", Tone: sdui.PartDone, Planned: "4,500", Written: "4,827", Opened: true,
				Rows: []sdui.PartRow{{ID: "fc_2", Kind: sdui.PartRowPart, Number: "3.2", Title: "Caller tokens", Tone: sdui.PartDone, Planned: "2,700", Written: "3,091", Over: true, Detail: "91 over the limit."}},
			},
			{ID: "fc_8", Kind: sdui.PartRowLeft, Number: "3.8", Title: "Export", State: "Left out · you, 14:02", Tone: sdui.PartLeft},
			{
				ID: "warehouse", Kind: sdui.PartRowPart, Title: "Warehouse", State: "Against", Tone: sdui.PartAgainst, Cut: 3,
				Detail: opinionText, Change: "Отправлять в тот день месяца, когда покупатель оформил первый заказ.",
			},
		},
	}
}

func TestPartsForAStorePhone(t *testing.T) {
	slot, raw := slotTree(t, sdui.VStack(sdui.Parts("parts", partsProps())))

	list := slot.Children[0]
	assert.Equal(t, []any{"list", "parts", "partOpen"}, []any{list.Type, list.ID, list.Props["action"]})
	assert.Equal(t, []sdui.Item{
		{ID: "title", Label: "Parts · 1 stuck · 2 of 4 done", Section: true},
		{ID: "note", Label: "You moved the card to Developer: plan at 15:20.", Disabled: true},
		{ID: "fc_7", Label: "3.7 .env profiles", Detail: "Stuck at 15:28", Caption: "plan 2,400 lines · written 2,263"},
		{ID: "fc_9", Label: "3.9 Signing formats", Detail: "Waits for 3.7", Caption: "plan 2,900 lines"},
		{ID: "done", Label: "3.1, 3.2", Detail: "Done, in the branch of #3", Caption: "plan 4,500 lines · written 4,827"},
		{ID: "fc_2", Label: "3.2 Caller tokens", Caption: "plan 2,700 lines · written 3,091"},
		{ID: "fc_8", Label: "3.8 Export", Detail: "Left out · you, 14:02"},
		{ID: "warehouse", Label: "Warehouse", Detail: "Against", Caption: opinionText},
	}, rowsOf(t, list))
	newer, ok := list.Props["newer"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "parts", newer["type"])
	storecontract.Check(t, "./internal/sdui", "sdui-parts.json", storecontract.Indent(t, raw))
}

func askNodes() sdui.Node {
	form := func(answer sdui.Node, buttons ...sdui.Node) sdui.Node {
		n := sdui.Form("page/answer/q1", append([]sdui.Node{sdui.Text("When does the box go out?"), answer}, buttons...)...)
		n.Props = map[string]any{"action": "answerSend"}
		return n
	}
	rows := sdui.WithAction(sdui.List("page/answer/q1/f/0/0", []sdui.Item{{ID: "q1/0", Label: "On the day of the order", Icon: "circle"}}, ""), "answerPick")
	pick := sdui.Choice("page/answer/q1/f/0", sdui.ChoiceProps{Style: "radio", Options: []sdui.ChoiceOption{{Value: "day", Label: "On the day of the order", Shortcut: "opt+1"}}})
	stop := sdui.WithMenu(sdui.WithAction(sdui.Button("page/automation", "Stop cards from automation", "bolt"), "automation"), sdui.MenuWords{Label: "Cards from automation", Detail: "4 of 20 today", Checked: new(true), Group: "board"})
	keys := sdui.WithKeyEntries(sdui.Keys("page/keys", []string{"t"}, sdui.VStack(
		sdui.Header("Box of the month", sdui.HeaderProps{Number: "#55", State: &sdui.HeaderState{Place: "Developer: plan"}}, stop),
		sdui.Ask(form(pick, sdui.Button("page/answer/q1/send", "Send", "")), form(rows)),
		sdui.Board("board", []sdui.BoardColumn{{ID: "needs", Title: "Needs you", Kind: "needsYou", Count: 1, Cards: []sdui.BoardCard{{
			ID: "fc_55", Number: 55, Title: "Box of the month", State: "Dev-1 asks: When does the box go out?", Tone: "warning",
			Ask: "When does the box go out?", By: "Dev-1", Rule: "you decide", Act: "Answer",
		}, {ID: "fc_31", Number: 31, Title: "Labels", State: "Stuck · checks failed twice", Tone: "danger", Stuck: "checks failed twice"}}}}),
	)), []sdui.KeyEntry{{Keys: []string{"t"}, Label: "thread"}, {Keys: []string{"j", "k"}, Label: "card"}}, true)
	return keys
}

func TestAStorePhoneAnswersWithOneTap(t *testing.T) {
	slot, raw := slotTree(t, askNodes())

	form := slot.Children[0].Children[1]
	assert.Equal(t, []any{"form", "page/answer/q1", "answerSend"}, []any{form.Type, form.ID, form.Props["action"]})
	assert.Equal(t, "answerPick", form.Children[1].Props["action"])
	storecontract.Check(t, "./internal/sdui", "sdui-ask.json", storecontract.Indent(t, raw))
}
