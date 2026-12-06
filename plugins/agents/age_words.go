package main

import (
	"fmt"
	"time"
)

const (
	pickerMore = "show %d more"
	branchIcon = "arrow.triangle.branch"

	wordToday     = "today"
	wordYesterday = "yesterday"
	daysFormat    = "%d d"
	weeksFormat   = "%d w"
	monthsFormat  = "%d mo"
	daysPerWeek   = 7
	daysPerMonth  = 30
	daysAsDays    = 14
	daysAsWeeks   = 60
)

func ageWord(age time.Duration) string {
	days := int(age / (24 * time.Hour))
	switch {
	case days <= 0:
		return wordToday
	case days == 1:
		return wordYesterday
	case days < daysAsDays:
		return fmt.Sprintf(daysFormat, days)
	case days < daysAsWeeks:
		return fmt.Sprintf(weeksFormat, days/daysPerWeek)
	}
	return fmt.Sprintf(monthsFormat, days/daysPerMonth)
}
