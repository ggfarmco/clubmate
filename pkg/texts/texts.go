package texts

import (
	"strconv"
	"strings"
)

const ellipsis = "…"

func And(items []string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], ", ") + " and " + items[len(items)-1]
}

func FirstLine(s string) string {
	line, _, _ := strings.Cut(strings.TrimSpace(s), "\n")
	return line
}

func Clip(s string, limit int) string {
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return string(r[:limit-1]) + ellipsis
}

func OneLine(s string, limit int) string {
	return Clip(strings.Join(strings.Fields(s), " "), limit)
}

func Span(seconds int) string {
	if seconds >= 60 && seconds%60 == 0 {
		return strconv.Itoa(seconds/60) + " min"
	}
	return strconv.Itoa(seconds) + " s"
}

func Clock(sec int64) string {
	if sec == 0 {
		return "<1 s"
	}
	var parts []string
	for _, u := range []struct {
		n    int64
		unit string
	}{{sec / 3600, " h"}, {sec / 60 % 60, " min"}, {sec % 60, " s"}} {
		if u.n > 0 {
			parts = append(parts, strconv.FormatInt(u.n, 10)+u.unit)
		}
	}
	return strings.Join(parts, " ")
}

// Thousands writes a count with a comma between the thousands.
func Thousands(n int) string {
	s := strconv.Itoa(n)
	for at := len(s) - 3; at > 0; at -= 3 {
		s = s[:at] + "," + s[at:]
	}
	return s
}
