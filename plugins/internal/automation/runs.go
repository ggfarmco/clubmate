package automation

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

const (
	ActShowRun  = "showRun"
	HistoryID   = "history"
	whenLayout  = "Jan 2 15:04:05"
	clockLayout = "15:04"
	dayLayout   = "Jan 2"
)

var startedSession = regexp.MustCompile(`"session":\s*"([^"]+)"`)

type RunCells func(r Run) (extra []string, words string)

type RunLink func(r Run) (action, label string)

type runGroup struct {
	id    string
	runs  []Run
	extra []string
	words string
}

func RunsTable(history []Run, loc *time.Location, extra []sdui.Column, cells RunCells, link RunLink) sdui.Node {
	groups := groupRuns(history, cells)
	rows := make([]sdui.TableRow, 0, len(history))
	for _, g := range groups {
		if len(g.runs) == 1 {
			rows = append(rows, runRow(RunID(g.runs[0]), g.runs[0], g.extra, g.words, link, loc, 0))
			continue
		}
		label, tone := StatusLabel(g.runs[0])
		newest, oldest := g.runs[0].At.In(loc), g.runs[len(g.runs)-1].At.In(loc)
		when := newest.Format(clockLayout) + " – " + oldest.Format(clockLayout)
		if newest.YearDay() != oldest.YearDay() || newest.Year() != oldest.Year() {
			when = newest.Format(dayLayout) + " – " + oldest.Format(dayLayout)
		}
		cellsOf := []sdui.Cell{{Text: when}}
		for _, e := range g.extra {
			cellsOf = append(cellsOf, sdui.Cell{Text: e})
		}
		cellsOf = append(cellsOf, sdui.Cell{Text: label + " ×" + strconv.Itoa(len(g.runs)), Tone: tone}, sdui.Cell{Text: "same result: " + g.words})
		rows = append(rows, sdui.TableRow{ID: g.id, HasChildren: true, Cells: cellsOf})
		for _, r := range g.runs {
			rows = append(rows, runRow(RunID(r), r, g.extra, g.words, link, loc, 1))
		}
	}
	columns := append([]sdui.Column{{ID: "when", Title: "When", Width: 150}}, extra...)
	columns = append(columns, sdui.Column{ID: "status", Title: "Status", Width: 80}, sdui.Column{ID: "result", Title: "Result"})
	table := sdui.Table(HistoryID, columns, rows, "", sdui.Sort{})
	table.On = ShowRunOn()
	return table
}

func ShowRunOn() map[string]sdui.Action {
	return map[string]sdui.Action{sdui.OnSelect: sdui.Event(ActShowRun)}
}

func PickedRun(ev pluginsdk.UIEvent, history []Run, cells RunCells) (Run, error) {
	id, err := EventText(ev)
	if err != nil {
		return Run{}, err
	}
	for _, g := range groupRuns(history, cells) {
		if g.id == id {
			return g.runs[0], nil
		}
	}
	return FindRun(history, "r"+strings.TrimLeft(id, "rg"))
}

func RunID(r Run) string {
	return "r" + strconv.FormatInt(r.At.UnixNano(), 10)
}

func LatestRun(id, route string, history []Run) sdui.Node {
	n := sdui.WithVariant(sdui.Button(id+"/latest", "Show the latest run as JSON", "chevron.right"), sdui.VariantGhost)
	if r, ok := LastRun(history); ok {
		n.On = map[string]sdui.Action{sdui.OnTap: sdui.Push(route, map[string]any{ParamID: id, ParamRun: RunID(r)}, nil)}
	}
	return sdui.HStack(n)
}

func RunPage(act Action, icon string, r Run, loc *time.Location, titles map[string]string, extra []sdui.Node, actions ...sdui.Node) sdui.Node {
	label, tone := StatusLabel(r)
	badge := sdui.HeaderBadge{Text: label, Tone: map[string]string{"ok": "success", "danger": "danger", "warn": "warning"}[tone]}
	at := r.At.In(loc).Format(whenLayout)
	rows := append([]sdui.Node{Property("When", at, "")}, extra...)
	rows = append(rows, Property("Result", Words(act.Command, act.Args, r, titles), ""))
	return sdui.VStack(
		sdui.Header(act.Name, sdui.HeaderProps{Icon: icon, Meta: at, Badges: []sdui.HeaderBadge{badge}}, actions...),
		sdui.Scroll(sdui.VStack(Properties(rows...), sdui.MutedText(runJSON(r)))),
	)
}

func RunSession(command string, r Run) string {
	if m := startedSession.FindStringSubmatch(r.Result); r.Target == "" && command == agentNew && m != nil {
		return m[1]
	}
	return r.Target
}

func runJSON(r Run) string {
	out := struct {
		Run
		Result any `json:"result,omitempty"`
	}{Run: r}
	if json.Valid([]byte(r.Result)) {
		out.Result = json.RawMessage(r.Result)
	} else if r.Result != "" {
		out.Result = r.Result
	}
	raw, _ := json.MarshalIndent(out, "", "  ")
	return string(raw)
}

func groupRuns(history []Run, cells RunCells) []runGroup {
	var groups []runGroup
	for _, r := range NewestFirst(history) {
		extra, words := cells(r)
		if n := len(groups); n > 0 && sameRun(groups[n-1], r, extra, words) {
			groups[n-1].runs = append(groups[n-1].runs, r)
			groups[n-1].id = "g" + strconv.FormatInt(r.At.UnixNano(), 10)
			continue
		}
		groups = append(groups, runGroup{id: "g" + strconv.FormatInt(r.At.UnixNano(), 10), runs: []Run{r}, extra: extra, words: words})
	}
	return groups
}

func sameRun(g runGroup, r Run, extra []string, words string) bool {
	label, _ := StatusLabel(r)
	last, _ := StatusLabel(g.runs[0])
	return label == last && words == g.words && strings.Join(extra, "\x00") == strings.Join(g.extra, "\x00")
}

func runRow(id string, r Run, extra []string, words string, link RunLink, loc *time.Location, depth int) sdui.TableRow {
	label, tone := StatusLabel(r)
	cells := []sdui.Cell{{Text: r.At.In(loc).Format(whenLayout)}}
	for _, e := range extra {
		cells = append(cells, sdui.Cell{Text: e})
	}
	result := sdui.Cell{Text: words}
	if link != nil {
		result.Action, result.Label = link(r)
	}
	cells = append(cells, sdui.Cell{Text: label, Tone: tone}, result)
	return sdui.TableRow{ID: id, Depth: depth, Cells: cells}
}
