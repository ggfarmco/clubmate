package docthreads

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Undo writes into a file of the user, so what it changes and when it refuses is held here.
func TestTheChangeOfAPassageAndItsUndo(t *testing.T) {
	const plan = "# Plan\n\nFirst.\n\nSecond is long, it has two sentences.\nAnd two lines.\n\nThird.\n\n- one\n- last\n"
	edit := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(plan) }
	second := "Second is long, it has two sentences.\nAnd two lines.\n\n"
	for name, c := range map[string]struct {
		quote, after string
		// then is the file at the moment of the undo, or empty when nobody touched it.
		then, undone string
		own, others  int
		moved        bool
	}{
		"own place":                             {quote: "First.", after: edit("First.", "1st."), undone: plan, own: 1},
		"one item of a list":                    {quote: "last", after: edit("- last", "- 2"), undone: plan, own: 1},
		"two more places":                       {quote: "First.", after: edit("First.", "1st.", "Third", "3rd", "# Plan", "# A plan"), undone: edit("Third", "3rd", "# Plan", "# A plan"), own: 1, others: 2},
		"only another place":                    {quote: "First.", after: edit("Third", "3rd"), others: 1},
		"a new paragraph behind it":             {quote: "First.", after: edit("First.\n", "First.\n\nMore.\n"), undone: plan, own: 1},
		"somebody writes elsewhere":             {quote: "First.", after: edit("First.", "1st."), then: "New.\n\n" + edit("First.", "1st.", "Third", "3rd"), undone: "New.\n\n" + edit("Third", "3rd"), own: 1},
		"somebody writes there":                 {quote: "First.", after: edit("First.", "1st."), then: edit("First.", "1st!"), own: 1},
		"removed":                               {quote: "First.", after: edit("First.\n\n", ""), undone: plan, own: 1},
		"removed, and somebody writes there":    {quote: "First.", after: edit("First.\n\n", ""), then: edit("First.", "Another."), own: 1},
		"moved":                                 {quote: "First.", after: edit("First.\n\n", "", "Third.\n\n", "Third.\n\nFirst.\n\n"), undone: plan, own: 2, moved: true},
		"moved, and somebody writes there":      {quote: "First.", after: edit("First.\n\n", "", "Third.\n\n", "Third.\n\nFirst.\n\n"), then: edit("First.\n\n", "", "Third.\n\n", "Third.\n\nFirst!\n\n"), own: 2, moved: true},
		"moved behind a shorter neighbour":      {quote: "And two lines.", after: edit(second, "", "Third.\n\n", "Third.\n\n"+second), undone: plan, own: 2, moved: true},
		"moved before a shorter neighbour":      {quote: "And two lines.", after: edit(second, "", "First.\n\n", second+"First.\n\n"), undone: plan, own: 2, moved: true},
		"changed places with a far text":        {quote: "First.", after: edit("First.", "Third.", "Third.", "First."), undone: plan, own: 2, moved: true},
		"copied to two places is not a move":    {quote: "Third.", after: "Third.\n\n" + edit("First.\n\n", "First.\n\nThird.\n\n", "Third.\n\n", ""), undone: "Third.\n\n" + edit("First.\n\n", "First.\n\nThird.\n\n"), own: 1, others: 2},
		"another text arrives beside it":        {quote: "First.", after: edit("First.\n\n", "First.\n\nThird.\n\n", "Third.\n\n", ""), undone: plan, own: 2},
		"a line arrives inside another change":  {quote: "First.", after: edit("First.\n", "1st.\n- one\n", "\n- one\n", "\n"), undone: plan, own: 2},
		"the end of the file, and a new ending": {quote: "last", after: strings.TrimSuffix(edit("- last", "- 2"), "\n"), undone: plan, own: 1},
	} {
		at, ok := linesOf(plan, Place{Quote: c.quote}, false)
		require.True(t, ok, name)
		own := ownOf(plan, c.after, at)
		assert.Len(t, own.hunks, c.own, name)
		assert.Equal(t, c.others, own.others, name)
		assert.Equal(t, c.moved, own.moved, name)
		then := c.then
		if then == "" {
			then = c.after
		}
		undone, ok := restoreLines(plan, c.after, then, own.hunks)
		assert.Equal(t, c.undone != "", ok, name)
		assert.Equal(t, c.undone, undone, name)
	}
}
