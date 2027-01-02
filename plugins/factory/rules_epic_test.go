package main

import (
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAListOfAnEpicIsCheckedAsAWhole(t *testing.T) {
	line := func(key string, more ...string) CutCard {
		return CutCard{Key: key, Title: "Card " + key, Text: "Build " + key + ".", Files: []string{"pkg/" + key + ".go"}, Lines: 100, After: more}
	}
	with := func(l CutCard, change func(*CutCard)) CutCard {
		change(&l)
		return l
	}
	accept := CutCard{Key: "land", Title: "Accept and land", Text: "Check the whole.", Last: true}
	many := func(n int) []CutCard {
		var out []CutCard
		for i := range n {
			out = append(out, line("c"+strconv.Itoa(i)))
		}
		return out
	}
	for name, c := range map[string]struct {
		lines []CutCard
		lands string
		end   bool
		// fault is a part of the refusal; empty when the list passes.
		fault string
	}{
		"two cards":                      {lines: many(2), lands: landsEach},
		"twenty cards":                   {lines: many(20), lands: landsEach},
		"one card":                       {lines: many(1), lands: landsEach, fault: "has 2 to 20 cards, this one has 1"},
		"one card at the end check":      {lines: []CutCard{with(line("a"), func(l *CutCard) { l.Why = "The request asks for it." })}, lands: landsEach, end: true},
		"an end check with no reason":    {lines: many(1), lands: landsEach, end: true, fault: "why is required"},
		"21 cards":                       {lines: many(21), lands: landsEach, fault: "this one has 21"},
		"no way to land":                 {lines: many(2), fault: "lands must be"},
		"a circle":                       {lines: []CutCard{line("a", "b"), line("b", "a")}, lands: landsEach, fault: `card "a": it waits for itself`},
		"an unknown card":                {lines: []CutCard{line("a", "x"), line("b")}, lands: landsEach, fault: `after names "x"`},
		"one key twice":                  {lines: []CutCard{line("a"), line("a")}, lands: landsEach, fault: "two cards have this key"},
		"one file at the same time":      {lines: []CutCard{line("a"), with(line("b"), func(l *CutCard) { l.Files = []string{"PKG/a.go"} })}, lands: landsEach, fault: `both claim`},
		"one file one after the other":   {lines: []CutCard{line("a"), with(line("b", "a"), func(l *CutCard) { l.Files = []string{"pkg/a.go"} })}, lands: landsEach},
		"a file in a claimed folder":     {lines: []CutCard{line("a"), with(line("b"), func(l *CutCard) { l.Files = []string{"pkg/"} })}, lands: landsEach, fault: "both claim pkg/a.go"},
		"a path out of the repo":         {lines: []CutCard{line("a"), with(line("b"), func(l *CutCard) { l.Files = []string{"../x"} })}, lands: landsEach, fault: "relative path"},
		"over 3000 lines with no reason": {lines: []CutCard{line("a"), with(line("b"), func(l *CutCard) { l.Lines = 3001 })}, lands: landsEach, fault: "over the limit"},
		"a shared branch":                {lines: []CutCard{line("a"), line("b"), accept}, lands: landsBranch},
		"a shared branch nobody lands":   {lines: many(2), lands: landsBranch, fault: "needs one card with last: true"},
		"a last card with no branch":     {lines: []CutCard{line("a"), accept}, lands: landsEach, fault: `card "land": last is only for`},
		"a card after the last one":      {lines: []CutCard{line("a"), line("b", "land"), accept}, lands: landsBranch, fault: "no card waits for the last one"},
	} {
		t.Run(name, func(t *testing.T) {
			out, err := checkEpicCut(c.lines, c.lands, c.end)
			if c.fault != "" {
				require.ErrorContains(t, err, c.fault)
				return
			}
			require.NoError(t, err)
			assert.Len(t, out, len(c.lines))
		})
	}
}
