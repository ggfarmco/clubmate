package main

import (
	"slices"
	"strings"
)

// afterLanding are the words that start a check which the user can make only after the landing. The prompt asks for the first; agents also write them in the language of the card.
var afterLanding = []string{"after it lands", "after the landing", "after the merge", "after landing", "после слияния", "после посадки", "после мержа", "когда изменение попадёт"}

// splitChecks parts the checks that the user can make now from those that need the landing.
func splitChecks(checks []string) (now, later []string) {
	for _, check := range checks {
		text := strings.ToLower(strings.TrimSpace(check))
		if slices.ContainsFunc(afterLanding, func(head string) bool { return strings.HasPrefix(text, head) }) {
			later = append(later, check)
		} else {
			now = append(now, check)
		}
	}
	return now, later
}
