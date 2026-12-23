package sdui

import (
	"slices"
	"strconv"
	"strings"

	"clubmate/pkg/lists"
)

type PathStep struct {
	ID    string `json:"id"`
	Label string `json:"label"`
}

type PathTick struct {
	At    float64 `json:"at"`
	Label string  `json:"label"`
	Main  bool    `json:"main,omitempty"`
}

type PathCut struct {
	From  float64 `json:"from"`
	To    float64 `json:"to"`
	Value string  `json:"value"`
	Span  string  `json:"span,omitempty"`
	Note  string  `json:"note,omitempty"`
}

type PathKey struct {
	Shape string `json:"shape"`
	Kind  string `json:"kind,omitempty"`
	Label string `json:"label"`
}

type PathVisit struct {
	Row   int           `json:"row"`
	From  float64       `json:"from"`
	To    float64       `json:"to"`
	Parts []TimeSegment `json:"parts,omitempty"`
	Back  bool          `json:"back,omitempty"`
	Open  bool          `json:"open,omitempty"`
	Title string        `json:"title"`
	Span  string        `json:"span"`
	Value string        `json:"value"`
	Split string        `json:"split,omitempty"`
	Spend string        `json:"spend,omitempty"`
	Share string        `json:"share,omitempty"`

	Waited string `json:"waited,omitempty"`
}

type PathSum struct {
	Row    int        `json:"row"`
	Value  string     `json:"value"`
	Detail string     `json:"detail,omitempty"`
	Spend  string     `json:"spend,omitempty"`
	Share  string     `json:"share,omitempty"`
	Tail   []TimeLine `json:"tail,omitempty"`
}

type PathEnd struct {
	Row int     `json:"row"`
	At  float64 `json:"at"`
}

type PathCard struct {
	ID       string      `json:"id"`
	Tag      string      `json:"tag"`
	Title    string      `json:"title"`
	Total    string      `json:"total"`
	Detail   string      `json:"detail,omitempty"`
	Activity string      `json:"activity,omitempty"`
	Lane     int         `json:"lane,omitempty"`
	Lanes    int         `json:"lanes,omitempty"`
	Visits   []PathVisit `json:"visits"`
	Sums     []PathSum   `json:"sums,omitempty"`
	End      *PathEnd    `json:"end,omitempty"`
	Note     string      `json:"note,omitempty"`
	Side     *PathSide   `json:"side,omitempty"`
	Longest  string      `json:"-"`
	Limit    TimeLine    `json:"-"`
}

const (
	PathLineCard  = "card"
	PathLineOpen  = "open"
	PathLineTotal = "total"
	PathLineNote  = "note"
)

var PathLineKinds = []string{PathLineCard, PathLineOpen, PathLineTotal, PathLineNote}

type PathLine struct {
	ID       string   `json:"id"`
	Kind     string   `json:"kind"`
	Tag      string   `json:"tag,omitempty"`
	Title    string   `json:"title"`
	Time     string   `json:"time,omitempty"`
	Waited   string   `json:"waited,omitempty"`
	Shares   []string `json:"shares,omitempty"`
	Note     string   `json:"note,omitempty"`
	Bar      float64  `json:"bar,omitempty"`
	Amount   string   `json:"amount,omitempty"`
	Detail   string   `json:"detail,omitempty"`
	Split    string   `json:"split,omitempty"`
	Activity string   `json:"activity,omitempty"`
	Early    bool     `json:"early,omitempty"`
	Limit    TimeLine `json:"-"`
}

type PathTable struct {
	Columns []string   `json:"columns"`
	Lines   []PathLine `json:"lines"`
	Early   string     `json:"early,omitempty"`
}

type PathSummary struct {
	Title string    `json:"title"`
	Span  string    `json:"span,omitempty"`
	Note  string    `json:"note,omitempty"`
	Rows  []TimeRow `json:"rows,omitempty"`
	Foot  *TimeLine `json:"foot,omitempty"`

	Activity string   `json:"activity,omitempty"`
	Limit    TimeLine `json:"-"`
}

type PathSideRow struct {
	Row   int     `json:"row"`
	Count string  `json:"count,omitempty"`
	Bar   float64 `json:"bar"`
	Value string  `json:"value"`
	Main  bool    `json:"main,omitempty"`
}

type PathSide struct {
	Title string        `json:"title"`
	Rows  []PathSideRow `json:"rows"`
	Money bool          `json:"-"`
}

type PathAgent struct {
	Label string  `json:"label"`
	Count string  `json:"count,omitempty"`
	Bar   float64 `json:"bar"`
	Value string  `json:"value"`
}

type PathAgents struct {
	Title string      `json:"title"`
	Line  string      `json:"line,omitempty"`
	Head  string      `json:"head,omitempty"`
	Rows  []PathAgent `json:"rows"`
}

type PathPeriod struct {
	Value   string   `json:"value"`
	Options []Option `json:"options"`
	Action  string   `json:"action"`
}

type CardPathsProps struct {
	Open   string
	Title  string
	Count  string
	Span   string
	Steps  []PathStep
	Ticks  []PathTick
	Cuts   []PathCut
	Legend []PathKey
	Cards  []PathCard

	Period    *PathPeriod
	Week      string
	StoreWeek TimeLine
	Summary   *PathSummary
	Table     *PathTable
	Notes     []string
	Repeat    string
	Largest   string
	Agents    *PathAgents
	Caption   *TimeLine
	Side      *PathSide
	Tail      string
}

func CardPaths(id string, p CardPathsProps) Node {
	cards := slices.Clone(p.Cards)
	for i, c := range cards {
		cards[i].Visits = lists.NonNil(c.Visits)
	}
	props := map[string]any{
		"title": p.Title, "count": p.Count, "span": p.Span,
		"steps": lists.NonNil(p.Steps), "ticks": lists.NonNil(p.Ticks), "cuts": lists.NonNil(p.Cuts), "legend": lists.NonNil(p.Legend), "cards": lists.NonNil(cards),
	}
	setText := func(name, text string) {
		if text != "" {
			props[name] = text
		}
	}
	setText("week", p.Week)
	setText("repeat", p.Repeat)
	setText("largest", p.Largest)
	setText("tail", p.Tail)
	if len(p.Notes) > 0 {
		props["notes"] = p.Notes
	}
	setPart(props, "period", p.Period)
	setPart(props, "summary", p.Summary)
	setPart(props, "table", p.Table)
	setPart(props, "agents", p.Agents)
	setPart(props, "caption", p.Caption)
	setPart(props, "side", p.Side)

	items := p.storeItems()
	if p.Period == nil {
		items = append([]Item{{ID: "title", Label: joinRow(p.Title, p.Count, p.Span), Section: true}}, items...)
	}
	n := withRows("cardpaths", id, props, items)
	if p.Open != "" {
		n.Fallback.Props["action"] = p.Open
	}
	if p.Period != nil {
		period := WithAction(Select(id+"/period", p.Period.Options, p.Period.Value), p.Period.Action)
		stack := VStack(HStack(StrongText(p.Title), MutedText(p.Count), Spacer(), period), *n.Fallback)
		n.Fallback = &stack
	}
	return n
}

func setPart[T any](props map[string]any, name string, part *T) {
	if part != nil {
		props[name] = part
	}
}

func (p CardPathsProps) storeItems() []Item {
	var items []Item
	if p.StoreWeek.Label != "" {
		items = append(items, Item{ID: "week", Label: p.StoreWeek.Label, Detail: p.StoreWeek.Value})
	}
	if s := p.Summary; s != nil {
		bars := barItems("summary", TimebarProps{Title: s.Title, Span: s.Span, Note: s.Note, Rows: s.Rows, Foot: s.Foot})
		bars[0].Activity = s.Activity
		items = append(append(items, bars...), limitItem("summary", s.Limit, s.Activity)...)
	}
	if p.Table == nil && p.Summary == nil {
		for _, c := range p.Cards {
			items = append(items, Item{ID: c.ID, Label: c.Tag + " " + c.Title, Detail: joinRow(c.Total, c.Detail), Caption: c.Longest, Activity: c.Activity})
			items = append(items, limitItem(c.ID, c.Limit, c.Activity)...)
		}
	}
	if p.Table != nil {
		items = append(items, Item{ID: "cards", Label: "Cards", Section: true})
		for _, l := range p.Table.Lines {
			items = append(items, l.items()...)
		}
	}
	for i, note := range p.Notes {
		items = append(items, Item{ID: "notes/" + strconv.Itoa(i+1), Label: note})
	}
	of := ""
	if p.Summary != nil && p.Table != nil {
		of = p.Summary.Span
	}
	if p.Side != nil {
		items = append(items, Item{ID: "steps", Label: joinRow("Steps", of), Section: true})
		for _, r := range p.Side.Rows {
			step, value := Item{ID: "steps/tail", Label: p.Tail}, r.Value
			if r.Row < len(p.Steps) {
				step = Item{ID: "steps/" + p.Steps[r.Row].ID, Label: p.Steps[r.Row].Label}
			}
			if p.Side.Money {
				value = dollars(value)
			}
			step.Detail = joinRow(r.Count, value)
			items = append(items, step)
		}
	}
	if p.Agents != nil {
		items = append(items, Item{ID: "agents", Label: joinRow(p.Agents.Title, of), Section: true})
		for i, a := range p.Agents.Rows {
			items = append(items, Item{ID: "agents/" + strconv.Itoa(i+1), Label: a.Label, Detail: joinRow(a.Count, a.Value)})
		}
	}
	return items
}

const shareColumns = 4

func (l PathLine) items() []Item {
	switch l.Kind {
	case PathLineTotal:
		return nil
	case PathLineNote:
		label, detail, _ := strings.Cut(l.Title, RowSeparator)
		return []Item{{ID: l.ID, Label: label, Detail: detail}}
	}
	amount := l.Amount
	if amount != "" {
		amount += " at API rates"
	}
	card := Item{ID: l.ID, Label: l.Tag + " " + l.Title, Detail: l.Detail, Caption: amount, Activity: l.Activity}
	limit := limitItem(l.ID, l.Limit, l.Activity)
	if l.Split == "" {
		return append([]Item{card}, limit...)
	}
	split := Item{ID: l.ID + "/split", Label: l.Split, Activity: l.Activity}
	if len(l.Shares) == shareColumns {
		words := strings.Split(l.Split, RowSeparator)
		half := (len(words) + 1) / 2
		split.Label, split.Detail = joinRow(words[:half]...), joinRow(words[half:]...)
	}
	return append([]Item{card, split}, limit...)
}

func limitItem(card string, limit TimeLine, activity string) []Item {
	if limit.Label == "" {
		return nil
	}
	return []Item{{ID: card + "/" + KindLimit, Label: limit.Label, Detail: limit.Value, Activity: activity}}
}
