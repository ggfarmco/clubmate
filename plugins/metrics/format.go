package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/metrics"
)

const space = "\u00a0"

func tight(s string) string {
	return strings.ReplaceAll(s, " ", space)
}

func ms(value float64) string {
	switch rounded := math.Round(value); {
	case value == 0:
		return "—"
	case rounded < 1000:
		return tight(strconv.Itoa(int(rounded)) + " ms")
	}
	return seconds(value)
}

func roughly(value float64) string {
	switch rounded := math.Round(value/10) * 10; {
	case value == 0:
		return "—"
	case rounded < 1000:
		return tight(strconv.Itoa(int(rounded)) + " ms")
	}
	return seconds(value)
}

func seconds(value float64) string {
	return tight(fmt.Sprintf("%.1f s", value/1000))
}

func date(day string) string {
	t, err := time.Parse(metrics.DayFormat, day)
	if err != nil {
		return day
	}
	return tight(t.Format("Jan 2"))
}

func span(w [2]string) string {
	from, to := date(w[0]), date(w[1])
	fromMonth, _, _ := strings.Cut(from, space)
	toMonth, day, _ := strings.Cut(to, space)
	switch {
	case from == to:
		return from
	case fromMonth == toMonth:
		return from + "–" + day
	}
	return from + " – " + to
}

func spanOf(days []useDay) [2]string {
	return [2]string{days[0].Day, days[len(days)-1].Day}
}

func count(n float64) string {
	whole := int(math.Round(n))
	switch {
	case whole >= 10000:
		return strconv.Itoa(int(math.Round(n/1000))) + "k"
	case whole >= 1000:
		return fmt.Sprintf("%d,%03d", whole/1000, whole%1000)
	}
	return strconv.Itoa(whole)
}

func bold(s string) string {
	return "**" + s + "**"
}

func table(head []string, rows [][]string) string {
	rule := make([]string, len(head))
	for i := range rule {
		rule[i] = "---:"
	}
	rule[0] = "---"
	lines := make([]string, 0, len(rows)+2)
	for _, r := range append([][]string{head, rule}, rows...) {
		lines = append(lines, "| "+strings.Join(r, " | ")+" |")
	}
	return strings.Join(lines, "\n")
}

func rowLabel(label string) string {
	if len([]rune(label)) <= 17 {
		return tight(label)
	}
	return strings.Replace(strings.Replace(label, "New session", "New"+space+"session", 1), " ·", space+"·", 1)
}

var numberWords = []string{"no", "one", "two", "three", "four", "five", "six", "seven"}

var loadWords = []string{"under light load", "under moderate load", "under heavy load", "in Low Power Mode or running hot"}
