package main

import (
	"slices"
	"strconv"

	"clubmate/plugins/internal/plural"
)

func (r *report) summary(last map[string]actionState, lastStarts []string) string {
	n := len(r.days)
	if n < firstReport {
		return plural.Count(n, "1 day", "%d days") + " of use"
	}
	var news []string
	var still []found
	for _, f := range r.found() {
		before := last[f.Action]
		switch {
		case f.back && before.Open != nil:
			news = append(news, "Back: "+f.Short)
		case f.back:
		case before.Open == nil && f.Slow:
			news = append(news, "Slower: "+f.Short)
		case before.Open == nil:
			news = append(news, "Faster: "+f.Short)
		default:
			still = append(still, f)
		}
	}
	for _, v := range r.startVerdicts() {
		if !slices.Contains(lastStarts, v) {
			news = append(news, v)
		}
	}
	switch {
	case len(news) > 1:
		return strconv.Itoa(len(news)) + " changes"
	case len(news) == 1:
		return news[0]
	case len(still) == 0:
		return "No clear change"
	}
	word := "Still fast: "
	if still[0].Slow {
		word = "Still slow: "
	}
	if len(still) > 1 {
		return word + strconv.Itoa(len(still)) + " actions"
	}
	return word + still[0].Still
}

func (r *report) startVerdicts() []string {
	var out []string
	for _, s := range r.starts {
		v := s.verdict()
		if v == "" {
			continue
		}
		if text := map[string]string{"slower": "Slower", "faster": "Faster"}[v] + ": app " + s.Part; !slices.Contains(out, text) {
			out = append(out, text)
		}
	}
	return out
}
