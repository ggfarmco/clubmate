package main

import (
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"clubmate/pkg/metrics"
)

type dice uint32

func (d *dice) roll() float64 {
	*d = *d*1664525 + 1013904223
	return float64(*d) / 4294967296
}

func (d *dice) normal() float64 {
	x := d.roll()
	if x == 0 {
		x = 1e-9
	}
	return math.Sqrt(-2*math.Log(x)) * math.Cos(6.28318*d.roll())
}

type sampleAction struct {
	name                string
	med, spread, perDay float64
}

type change struct {
	from, until int
	by          float64
	tailFrom    int
	tailGrow    float64
}

type sample struct {
	days     int
	changes  map[string]change
	quickDay int
	quickBy  float64
	perDay   map[string]float64
}

var sampleStart = time.Date(2026, 12, 23, 0, 0, 0, 0, time.UTC)

func sampleActions() []sampleAction {
	list := []sampleAction{
		{inputs, 7, .55, 5200}, {"type", 5, .45, 9400}, {"palette.open.local", 19, .4, 31},
		{loaded, 84, .42, 74}, {withData, 168, .5, 26}, {"session.switch.local", 38, .4, 26},
		{newSession, 14, .45, 21}, {"session.new.content", 121, .45, 21}, {"workspace.switch.kept", 47, .4, 28},
	}
	for _, s := range []struct {
		id                    string
		kept, content, perDay float64
	}{
		{"agents", 58, 150, 60}, {"factory", 41, 190, 34}, {"editor-nvim", 36, 0, 22}, {"backlog", 33, 120, 18}, {"wiki", 29, 96, 9},
		{"terminals", 18, 0, 12}, {"cron", 24, 88, 3}, {"triggers", 22, 84, 2}, {"processes", 26, 140, 2},
	} {
		screen := "screen." + s.id + "."
		if s.content == 0 {
			list = append(list, sampleAction{screen + frame, s.kept, .4, s.perDay})
			continue
		}
		list = append(list, sampleAction{screen + kept, s.kept, .4, s.perDay * .8}, sampleAction{screen + content, s.content, .5, s.perDay * .2}, sampleAction{screen + frame, s.kept * .6, .4, s.perDay * .2})
	}
	return list
}

func (s sample) files() []metrics.DayFile {
	seed := dice(11)
	var out []metrics.DayFile
	last, previous := 179, 0
	for d := range s.days {
		released := []int{1, 2, 1, 1, 0, 2, 1}[d%7]
		last += released
		versions := []int{last}
		if previous != 0 && previous != last {
			versions = []int{previous, last}
		}
		previous = last
		file := metrics.DayFile{V: metrics.Version, Day: sampleStart.AddDate(0, 0, d).Format(metrics.DayFormat)}
		mood := math.Exp(.07 * seed.normal())
		busy := 1.0
		if w := sampleStart.AddDate(0, 0, d).Weekday(); w == time.Saturday || w == time.Sunday {
			busy = .6
		}
		for _, a := range sampleActions() {
			day := mood * math.Exp(.05*seed.normal())
			if perDay, ok := s.perDay[a.name]; ok {
				a.perDay = perDay
			}
			uses := math.Max(0, math.Floor(a.perDay*busy*(.75+.5*seed.roll())+.5))
			c := s.changes[a.name]
			for i, v := range versions {
				med := a.med * day
				if c.by > 0 && v >= c.from && (c.until == 0 || v < c.until) {
					med *= c.by
				}
				k := uses
				if len(versions) == 2 {
					k = math.Floor(uses*.35 + .5)
					if i == 1 {
						k = uses - k
					}
				}
				buckets := map[int]float64{}
				drawn := int(min(k, 400))
				for j := range drawn {
					ms := med * math.Exp(a.spread*seed.normal())
					if c.tailGrow > 0 && j%14 == 0 {
						ms *= 1 + c.tailGrow*min(1, max(0, float64(d-c.tailFrom)/20))
					}
					buckets[metrics.Bucket(ms)] += k / float64(drawn)
				}
				if k > 0 {
					file.Rows = append(file.Rows, metrics.Row{Version: fmt.Sprintf("0.0.%d", v), Action: a.name, Level: 2, Buckets: whole(buckets)})
				}
			}
		}
		version := fmt.Sprintf("0.0.%d", last)
		hangs := int(math.Floor(11*busy*(.6+.8*seed.roll()) + .5))
		file.Rows = append(file.Rows, metrics.Row{Version: version, Action: freezes, Level: 2, Buckets: map[int]int{66: hangs}})
		if seed.roll() < .4 {
			file.Rows = append(file.Rows, metrics.Row{Version: version, Action: "screen.wiki.left", Level: 2, Count: 1})
		}
		file.Rows = append(file.Rows, s.startsOf(d, len(versions) == 2, version)...)
		out = append(out, file)
	}
	return out
}

func whole(buckets map[int]float64) map[int]int {
	out := map[int]int{}
	for b, n := range buckets {
		out[b] = max(1, int(math.Floor(n+.5)))
	}
	return out
}

func (s sample) startsOf(d int, updated bool, version string) []metrics.Row {
	seed := dice((d + 3) * 7919)
	for range 5 {
		seed.roll()
	}
	times := map[string]map[int]int{}
	add := func(action string, ms float64) {
		if times[action] == nil {
			times[action] = map[int]int{}
		}
		times[action][metrics.Bucket(ms)]++
	}
	start := func(kind string, window, content float64) {
		k := math.Exp(.16 * seed.normal())
		add(startAction(windowPart, kind), window*k)
		if seed.roll() >= .13 {
			add(startAction(loadedPart, kind), content*k*math.Exp(.08*seed.normal()))
		}
	}
	if updated {
		start(firstStart, 1450, 2450)
	}
	by := 1.0
	if d < s.quickDay {
		by = s.quickBy
	}
	for range []int{1, 2, 1, 2, 1, 1, 2}[d%7] {
		start(quickStart, 420*by, 700*by)
	}
	if d%7 == 3 {
		start(fullStart, 930, 1600)
	}
	var rows []metrics.Row
	for _, action := range slices.Sorted(maps.Keys(times)) {
		rows = append(rows, metrics.Row{Version: version, Action: action, Level: 2, Buckets: times[action]})
	}
	return rows
}

func (s sample) useDays() []useDay {
	var days []useDay
	for _, f := range s.files() {
		days = append(days, newUseDay(f))
	}
	return days
}

func plain(text string) string {
	return strings.ReplaceAll(text, space, " ")
}
