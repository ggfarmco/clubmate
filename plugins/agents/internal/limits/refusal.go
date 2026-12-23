package limits

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	noName           = "usage"
	retryDateLayout  = "Jan 2 2006"
	retryClockLayout = "3:04 PM"
)

var (
	refusalRe  = regexp.MustCompile(`^(?:You['’]ve (?:hit|reached) your|The Codex account has reached its) (?:(\S+(?: \S+){0,3}?) )?limit\b`)
	resetRe    = regexp.MustCompile(`resets (?:([A-Z][a-z]{2}) (\d{1,2}) at )?(\d{1,2})(?::(\d{2}))?\s?(am|pm)(?: \(([^)]+)\))?`)
	retryRe    = regexp.MustCompile(`[Tt]ry again at (?:([A-Z][a-z]{2} \d{1,2})(?:st|nd|rd|th), (\d{4}) )?(\d{1,2}:\d{2} [AP]M)`)
	moneyWords = []string{"spend", "credit", "credits"}
)

type Refusal struct {
	Name  string
	Reset time.Time
	Money bool
}

func ReadRefusal(text string, at time.Time) (Refusal, bool) {
	m := refusalRe.FindStringSubmatch(text)
	if m == nil {
		return Refusal{}, false
	}
	r := Refusal{Name: m[1]}
	r.Money = slices.ContainsFunc(strings.Fields(r.Name), func(w string) bool { return slices.Contains(moneyWords, w) })
	if r.Name == noName {
		r.Name = ""
	}
	r.Reset = RetryTime(text, at)
	if r.Reset.IsZero() {
		r.Reset = resetTime(text, at)
	}
	return r, true
}

func resetTime(text string, now time.Time) time.Time {
	m := resetRe.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	loc := time.Local
	if m[6] != "" {
		l, err := time.LoadLocation(m[6])
		if err != nil {
			return time.Time{}
		}
		loc = l
	}
	hour, _ := strconv.Atoi(m[3])
	minute, _ := strconv.Atoi(m[4])
	if hour < 1 || hour > 12 || minute > 59 {
		return time.Time{}
	}
	hour %= 12
	if m[5] == "pm" {
		hour += 12
	}
	local := now.In(loc)
	if m[1] == "" {
		at := time.Date(local.Year(), local.Month(), local.Day(), hour, minute, 0, 0, loc)
		if !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		return at
	}
	month, err := time.Parse("Jan", m[1])
	if err != nil {
		return time.Time{}
	}
	day, _ := strconv.Atoi(m[2])
	at := time.Date(local.Year(), month.Month(), day, hour, minute, 0, 0, loc)
	if at.Before(now.AddDate(0, 0, -1)) {
		at = at.AddDate(1, 0, 0)
	}
	return at
}

func RetryTime(text string, now time.Time) time.Time {
	m := retryRe.FindStringSubmatch(text)
	if m == nil {
		return time.Time{}
	}
	day := now.Local().Format(retryDateLayout)
	if m[1] != "" {
		day = m[1] + " " + m[2]
	}
	at, err := time.ParseInLocation(retryDateLayout+" "+retryClockLayout, day+" "+m[3], time.Local)
	if err != nil {
		return time.Time{}
	}
	return at
}
