package main

import (
	"math"
	"slices"
	"time"
)

const (
	quietGap    = 90 * time.Minute
	pathWindow  = 12 * time.Hour
	maxPathCuts = 20
	maxHours    = 12
)

var tickSteps = []time.Duration{5 * time.Minute, 10 * time.Minute, 15 * time.Minute, 30 * time.Minute, time.Hour, 2 * time.Hour, 3 * time.Hour, 6 * time.Hour, 12 * time.Hour, 24 * time.Hour}

type timeSpan struct {
	From time.Time
	To   time.Time
}

type pathAxis struct {
	From  time.Time
	To    time.Time
	Cuts  []timeSpan
	width time.Duration
	drawn time.Duration
}

func newPathAxis(visits []timeVisit, window time.Duration) pathAxis {
	events := pathEvents(visits)
	if len(events) == 0 {
		return pathAxis{}
	}
	x := pathAxis{From: events[0], To: events[len(events)-1], width: quietGap}
	for {
		x.Cuts = longGaps(events, x.width)
		width := x.longestWhole(visits)
		if len(x.Cuts) > maxPathCuts {
			width = max(width, 2*x.width)
		}
		if width <= x.width {
			break
		}
		x.width = width
	}
	x.drawn = x.between(x.From, x.To)
	if window > 0 && x.drawn > window {
		x.startAt(events, window)
	}
	return x
}

func pathEvents(visits []timeVisit) []time.Time {
	var out []time.Time
	for _, v := range visits {
		out = append(out, v.From, v.To)
		for _, p := range v.Parts {
			out = append(out, p.From, p.To)
		}
	}
	slices.SortFunc(out, time.Time.Compare)
	return slices.CompactFunc(out, time.Time.Equal)
}

func longGaps(events []time.Time, width time.Duration) []timeSpan {
	var out []timeSpan
	for i := 1; i < len(events); i++ {
		if events[i].Sub(events[i-1]) > width {
			out = append(out, timeSpan{From: events[i-1], To: events[i]})
		}
	}
	return out
}

func (x *pathAxis) longestWhole(visits []timeVisit) time.Duration {
	var longest time.Duration
	for _, v := range visits {
		cut := slices.ContainsFunc(x.Cuts, func(c timeSpan) bool { return c.From.Before(v.To) && v.From.Before(c.To) })
		if !cut {
			longest = max(longest, v.To.Sub(v.From))
		}
	}
	return longest
}

func (x *pathAxis) startAt(events []time.Time, window time.Duration) {
	for i, at := range slices.Backward(events) {
		if x.between(at, x.To) <= window {
			continue
		}
		x.From = events[i+1]
		if gap := events[i+1].Sub(at); gap <= x.width {
			x.From = events[i+1].Add(x.between(events[i+1], x.To) - window)
		}
		break
	}
	x.Cuts = slices.DeleteFunc(x.Cuts, func(c timeSpan) bool { return c.From.Before(x.From) })
	x.drawn = x.between(x.From, x.To)
}

func (x *pathAxis) between(from, to time.Time) time.Duration {
	d := to.Sub(from)
	for _, c := range x.Cuts {
		start, stop := later(c.From, from), earlier(c.To, to)
		if !stop.After(start) {
			continue
		}
		whole, part := c.To.Sub(c.From), stop.Sub(start)
		d -= part - time.Duration(float64(part)/float64(whole)*float64(x.width))
	}
	return d
}

func (x *pathAxis) at(t time.Time) float64 {
	if x.drawn <= 0 {
		return 0
	}
	return share(float64(x.between(x.From, earlier(later(t, x.From), x.To))) / float64(x.drawn))
}

func (x *pathAxis) hours() []time.Time {
	step := tickSteps[len(tickSteps)-1]
	if i := slices.IndexFunc(tickSteps, func(d time.Duration) bool { return x.drawn/d <= maxHours }); i >= 0 {
		step = tickSteps[i]
	}
	var out []time.Time
	from := x.From.In(time.Local)
	at := time.Date(from.Year(), from.Month(), from.Day(), 0, 0, 0, 0, time.Local)
	at = at.Add(from.Sub(at).Truncate(step) + step)
	for at.Before(x.To) && len(out) < maxHours {
		if i := slices.IndexFunc(x.Cuts, func(c timeSpan) bool { return !at.Before(c.From) && at.Before(c.To) }); i >= 0 {
			at = at.Add(x.Cuts[i].To.Sub(at).Truncate(step) + step)
			continue
		}
		out = append(out, at)
		at = at.Add(step)
	}
	return out
}

func share(f float64) float64 {
	return math.Round(min(max(f, 0), 1)*1e5) / 1e5
}
