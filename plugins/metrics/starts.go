package main

import (
	"math"

	"clubmate/pkg/metrics"
)

const (
	startGroup = 30
	quickStart = "warm"
	firstStart = "first"
	fullStart  = "cold"
	windowPart = "window"
	loadedPart = "content"
)

type startRow struct {
	Kind, Part  string
	Total       int
	Before, Now float64
}

func startAction(part, kind string) string {
	return "start." + part + "." + kind
}

func startRows(days []useDay) []startRow {
	var rows []startRow
	for _, kind := range []string{quickStart, firstStart, fullStart} {
		for _, part := range []string{windowPart, loadedPart} {
			action := startAction(part, kind)
			all := merge(days, action, anyLevel, "")
			total := int(all.N())
			if total == 0 {
				continue
			}
			row := startRow{Kind: kind, Part: part, Total: total, Now: lastStarts(days, action, 0)}
			if total >= 2*startGroup {
				row.Before = lastStarts(days, action, startGroup)
			}
			rows = append(rows, row)
		}
	}
	return rows
}

func (r startRow) compared() bool {
	return r.Before > 0
}

func (r startRow) verdict() string {
	switch {
	case !r.compared() || math.Abs(r.Now-r.Before) < leastMS:
		return ""
	case r.Now/r.Before >= leastRatio:
		return "slower"
	case r.Now/r.Before <= 1/leastRatio:
		return "faster"
	}
	return ""
}

func lastStarts(days []useDay, action string, skip float64) float64 {
	var sum metrics.Hist
	left := float64(startGroup)
	for i := len(days) - 1; i >= 0 && left > 0; i-- {
		h := merge(days[i:i+1], action, anyLevel, "")
		n := h.N()
		if n <= skip {
			skip -= n
			continue
		}
		part := min(n-skip, left) / n
		for b := range h {
			sum[b] += h[b] * part
		}
		left -= min(n-skip, left)
		skip = 0
	}
	return sum.Quantile(quantiles[median])
}
