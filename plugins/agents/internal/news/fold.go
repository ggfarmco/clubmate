package news

import (
	"cmp"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

const (
	OpenMax    = 12
	thingCard  = "card:"
	thingSha   = "commit:"
	thingCron  = "cron:"
	thingRun   = "run:"
	thingAgent = "session:"
)

var groupOrder = []string{GroupBroken, GroupDecided, GroupLanded, GroupFinished}

type Item struct {
	Row
	Times    int
	LandedAt time.Time
	unread   []Row
}

type Part struct {
	Broken   []Item
	Decided  []Item
	Landed   []Item
	Finished []Item
	Quiet    int
}

type View struct {
	Away     Part
	Here     Part
	Own      Part
	Seq      int64
	AppSeq   int64
	Homes    []string
	Absences []Span
	ReadAt   time.Time
	AwayNow  Away
	Notes    []string
	Stuck    int

	StuckPage string
}

type Day struct {
	Date  time.Time
	Items []Item
}

type foldInput struct {
	workspace string
	rows      map[string]Row
	app       map[string]Row
	live      map[string]bool
	mark      Mark
	appMark   Mark
	away      Away
	spans     []Span
}

func (p Part) Empty() bool {
	return len(p.Broken)+len(p.Decided)+len(p.Landed)+p.Done() == 0
}

func (p Part) Done() int {
	return len(p.Finished) + p.Quiet
}

func (p Part) Changed() int {
	return len(p.Broken) + len(p.Decided) + len(p.Landed)
}

func (p Part) Words() string {
	var out []string
	for _, c := range []struct {
		n    int
		word string
	}{{len(p.Broken), "stuck"}, {len(p.Decided), GroupDecided}, {len(p.Landed), GroupLanded}} {
		if c.n > 0 {
			out = append(out, fmt.Sprintf("%d %s", c.n, c.word))
		}
	}
	if len(out) == 0 && p.Done() > 0 {
		return fmt.Sprintf("%d %s", p.Done(), GroupFinished)
	}
	return strings.Join(out, ", ")
}

func (p *Part) add(it Item) {
	switch it.Group {
	case GroupBroken:
		p.Broken = append(p.Broken, it)
	case GroupDecided:
		p.Decided = append(p.Decided, it)
	case GroupLanded:
		p.Landed = append(p.Landed, it)
	default:
		if it.Quiet {
			p.Quiet++
			return
		}
		p.Finished = append(p.Finished, it)
	}
}

func (v *View) Empty() bool {
	return v.Away.Empty() && v.Here.Empty()
}

func (v *View) Items() []Item {
	var out []Item
	for _, p := range []Part{v.Away, v.Here} {
		out = slices.Concat(out, p.Broken, p.Decided, p.Landed, p.Finished)
	}
	return out
}

func Days(items []Item) []Day {
	var out []Day
	for _, it := range items {
		at := it.At.In(time.Local)
		date := time.Date(at.Year(), at.Month(), at.Day(), 0, 0, 0, 0, time.Local)
		if n := len(out); n > 0 && out[n-1].Date.Equal(date) {
			out[n-1].Items = append(out[n-1].Items, it)
			continue
		}
		out = append(out, Day{Date: date, Items: []Item{it}})
	}
	return out
}

func fold(in foldInput) *View {
	v := &View{Seq: seqOf(in.rows), AppSeq: seqOf(in.app), Homes: slices.Sorted(maps.Keys(in.live)), ReadAt: in.mark.ReadAt, AwayNow: in.away}
	healed, times := series(in.rows)
	var rows []Row
	appIDs := map[string]bool{}
	for id, r := range in.rows {
		if !r.Gone && in.live[r.Home] && r.Seq > in.mark.Read[r.Home] && !healed[id] {
			rows = append(rows, r)
		}
	}
	for id, r := range in.app {
		if !r.Gone && r.Seq > in.appMark.Read[r.Home] {
			rows = append(rows, r)
			appIDs[id] = true
		}
	}
	slices.SortFunc(rows, newest)
	v.Absences = absences(in)
	for _, it := range join(rows, times) {
		if !it.away(v.Absences) {
			v.Here.add(it)
			continue
		}
		v.Away.add(it)
		if !appIDs[it.ID] {
			v.Own.add(it)
		}
	}
	return v
}

func seqOf(rows map[string]Row) int64 {
	var top int64
	for _, r := range rows {
		top = max(top, r.Seq)
	}
	return top
}

func newest(x, y Row) int {
	return cmp.Or(y.At.Compare(x.At), cmp.Compare(y.Seq, x.Seq), strings.Compare(x.ID, y.ID))
}

func series(rows map[string]Row) (map[string]bool, map[string]int) {
	bySeries := map[string][]Row{}
	for _, r := range rows {
		if r.Series != "" {
			bySeries[r.Series] = append(bySeries[r.Series], r)
		}
	}
	healed, times := map[string]bool{}, map[string]int{}
	for _, list := range bySeries {
		slices.SortFunc(list, newest)
		shown, over := "", false
		for _, r := range list {
			switch {
			case r.Group != GroupBroken:
				over = true
			case r.Gone:
			case over || shown != "":
				healed[r.ID] = true
			default:
				shown = r.ID
			}
			if r.Group == GroupBroken && !r.Gone && !over {
				times[shown]++
			}
		}
	}
	return healed, times
}

func absences(in foldInput) []Span {
	var mine []Span
	for _, sp := range in.spans {
		if sp.Workspace == "" || sp.Workspace == in.workspace {
			mine = append(mine, Span{Since: sp.Since, Until: sp.Until})
		}
	}
	if in.away.On {
		mine = append(mine, Span{Since: in.away.Since, Until: in.away.Since.Add(10 * 365 * 24 * time.Hour)})
	}
	mine = joinSpans(mine)
	return slices.DeleteFunc(mine, func(sp Span) bool {
		return !in.mark.ReadAt.IsZero() && sp.Until.Before(in.mark.ReadAt) && !spanHolds(in, sp)
	})
}

func spanHolds(in foldInput, sp Span) bool {
	for _, r := range in.rows {
		if !r.Gone && in.live[r.Home] && r.Seq > in.mark.Read[r.Home] && sp.holds(r.At) {
			return true
		}
	}
	for _, r := range in.app {
		if !r.Gone && r.Seq > in.appMark.Read[r.Home] && sp.holds(r.At) {
			return true
		}
	}
	return false
}

func (sp Span) holds(at time.Time) bool {
	return !at.Before(sp.Since) && !at.After(sp.Until)
}

func (it Item) away(spans []Span) bool {
	inside := func(at time.Time) bool {
		return slices.ContainsFunc(spans, func(sp Span) bool { return sp.holds(at) })
	}
	if it.Group == GroupFinished {
		return inside(it.At)
	}
	return slices.ContainsFunc(it.unread, func(r Row) bool { return r.Group != GroupFinished && inside(r.At) })
}

func rank(group string) int {
	return slices.Index(groupOrder, group)
}

func shares(r Row, seen map[string]bool, prefixes ...string) bool {
	return slices.ContainsFunc(r.Things, func(t string) bool {
		return seen[t] && slices.ContainsFunc(prefixes, func(p string) bool { return strings.HasPrefix(t, p) })
	})
}

func join(rows []Row, times map[string]int) []Item {
	var clusters [][]Row
	for _, r := range rows {
		cluster := []Row{r}
		keys := thingSet(cluster)
		var rest [][]Row
		for _, c := range clusters {
			if slices.ContainsFunc(c, func(o Row) bool { return shares(o, keys, thingCard, thingSha) }) {
				cluster = append(cluster, c...)
				continue
			}
			rest = append(rest, c)
		}
		clusters = append(rest, cluster)
	}
	landed, failed := map[string]bool{}, map[string]bool{}
	for _, r := range rows {
		for _, t := range r.Things {
			if r.Group == GroupLanded {
				landed[t] = true
			}
			if r.Group == GroupBroken && r.Home == HomeOwn {
				failed[t] = true
			}
		}
	}
	var out []Item
	for _, c := range clusters {
		slices.SortFunc(c, func(x, y Row) int { return cmp.Or(cmp.Compare(rank(x.Group), rank(y.Group)), newest(x, y)) })
		it := Item{Row: c[0], unread: c, Times: times[c[0].ID]}
		if it.Group == GroupFinished && shares(it.Row, landed, thingAgent, thingRun) {
			continue
		}
		if it.Group == GroupBroken && it.Home != HomeOwn && shares(it.Row, failed, thingCron) {
			continue
		}
		for _, r := range c {
			if r.Group == GroupLanded {
				it.Commit, it.Repo, it.LandedAt = r.Commit, r.Repo, r.At
				break
			}
		}
		out = append(out, it)
	}
	slices.SortFunc(out, func(x, y Item) int { return newest(x.Row, y.Row) })
	return out
}

func thingSet(rows []Row) map[string]bool {
	out := map[string]bool{}
	for _, r := range rows {
		for _, t := range r.Things {
			out[t] = true
		}
	}
	return out
}
