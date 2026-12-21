package sdui

import "slices"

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
}

type PathSum struct {
	Row    int    `json:"row"`
	Value  string `json:"value"`
	Detail string `json:"detail,omitempty"`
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
	Longest  string      `json:"-"`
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
}

func CardPaths(id string, p CardPathsProps) Node {
	items := make([]Item, 0, len(p.Cards)+1)
	items = append(items, Item{ID: "title", Label: joinRow(p.Title, p.Count, p.Span), Section: true})
	cards := slices.Clone(p.Cards)
	for i, c := range cards {
		cards[i].Visits = nonNil(c.Visits)
		items = append(items, Item{ID: c.ID, Label: c.Tag + " " + c.Title, Detail: joinRow(c.Total, c.Detail), Caption: c.Longest, Activity: c.Activity})
	}
	n := withRows("cardpaths", id, map[string]any{
		"title": p.Title, "count": p.Count, "span": p.Span,
		"steps": nonNil(p.Steps), "ticks": nonNil(p.Ticks), "cuts": nonNil(p.Cuts), "legend": nonNil(p.Legend), "cards": nonNil(cards),
	}, items)
	if p.Open != "" {
		n.Fallback.Props["action"] = p.Open
	}
	return n
}
