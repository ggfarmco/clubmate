package docthreads

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A thread at the wrong words sends "Fix this" to somebody else's text, so where a passage goes with the file is held here.
func TestWhereAPassageStandsInALaterVersion(t *testing.T) {
	const plan = "# Plan\n\n- save logs\n- save drafts\n\n## Mac\n\nPending\n\n## Web\n\nPending\n\nThe last words.\n"
	edit := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(plan) }
	mac, web := Place{First: 3, Last: 3, Quote: "Pending"}, Place{First: 5, Last: 5, Quote: "Pending"}
	word := Place{Quote: "save", First: 1, Last: 1, After: " logs"}
	for name, c := range map[string]struct {
		place Place
		now   string
		// block is where it stands, or -1 for nowhere.
		block, nth int
	}{
		"the first of two, a change elsewhere":  {place: mac, now: "New.\n\n" + edit("last", "very last"), block: 4},
		"the second of two, a change elsewhere": {place: web, now: "New.\n\n" + edit("last", "very last"), block: 6},
		"the first of two is another text":      {place: mac, now: strings.Replace(plan, "Pending", "Ready", 1), block: -1},
		"a word of an item under a new item":    {place: word, now: edit("- save logs", "- save temp\n- save logs"), block: 1, nth: 1},
		"a removed text, a change elsewhere":    {place: Place{First: 4, Last: 4}, now: "New.\n\n" + edit("last", "very last"), block: 5},
		"a removed text, its neighbour is gone": {place: Place{First: 3, Last: 3}, now: strings.Replace(plan, "## Mac\n\nPending\n\n", "", 1), block: 1},
	} {
		seat, _, ok := stepOf(sheetOf(plan), sheetOf(c.now)).followed(c.place)
		require.Equal(t, c.block >= 0, ok, name)
		if ok {
			assert.Equal(t, c.block, seat.First, name)
			assert.Equal(t, c.nth, seat.Nth, name)
		}
	}
}

func TestAPassageKeepsItsPlaceOnlyWhenItsWordsAreWhole(t *testing.T) {
	const plan = "# Plan\n\nCheck the delivery address.\n\nThe last words.\n"
	for name, c := range map[string]struct {
		now string
		ok  bool
	}{
		"a word beside it changed":               {now: "# Plan\n\nConfirm the delivery address.\n\nThe last words.\n", ok: true},
		"its own words changed":                  {now: "# Plan\n\nCheck the home address.\n\nThe last words.\n"},
		"it is gone, the words stand elsewhere":  {now: "# Plan\n\nThe last words.\n\nNo delivery address here.\n"},
		"the words stand twice after the change": {now: "# Plan\n\nConfirm the delivery address.\n\nThe delivery address.\n"},
	} {
		s := stepOf(sheetOf(plan), sheetOf(c.now))
		place := Place{First: 1, Last: 1, Quote: "delivery address"}
		at, ok := s.from.linesOf(place, true)
		require.True(t, ok)
		_, ok = s.keeps(place, at)
		assert.Equal(t, c.ok, ok, name)
	}
}
