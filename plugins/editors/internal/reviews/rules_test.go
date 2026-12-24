package reviews

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
)

func TestReviewOfAnEditorOutlivesAProgramThatShowedIt(t *testing.T) {
	w := &world{kept: map[string][]byte{}, now: time.Now()}
	open := func() *records {
		r := newRecords(w, func() time.Time { return w.now }, func(string) {})
		require.NoError(t, r.load(t.Context()))
		return r
	}
	r := open()
	hears := func(what sign, by, terminal string) state {
		_, now, err := r.meet(t.Context(), "rv_1", happening{what: what, by: by}, func(rec *Record) error { rec.Terminal = terminal; return nil })
		require.NoError(t, err)
		return now.state
	}
	hears(opened, "nvim", "")
	for _, terminal := range []string{"t_1", "t_2"} {
		hears(ran, "", terminal)
		require.Equal(t, kept, hears(left, terminal, ""), terminal)
		r = open()
		require.Equal(t, kept, hears(unlisted, "nvim", ""), "the same editor connects again")
	}
	hears(opened, "nvim", "")
	assert.Equal(t, ended, hears(closed, "nvim", ""))
}

func TestReviewStaysUntilItsUserClosesIt(t *testing.T) {
	now := time.Now()
	mine := Record{ID: "rv_1", ShownBy: "nvim", WasShown: true, Opener: "as_1", UsedAt: now}
	alone, old := mine, mine
	alone.Opener, old.UsedAt = "", now.Add(-keptFor-time.Hour)
	inTool, both := old, old
	inTool.ShownBy, inTool.WasShown, inTool.Terminal, both.Terminal = "", false, "t_1", "t_1"
	sent := inTool
	sent.Recipient = "as_2"
	list := []contract.EditorReview{{ID: "rv_1"}}
	heard := func(open []contract.EditorReview, known bool) sign { return reconcile("rv_1", open, known) }

	for name, tc := range map[string]struct {
		rec     Record
		from    state
		what    sign
		by      string
		showing int
		lost    time.Duration
		noTree  bool
		want    state
	}{
		"a press makes it":                                 {rec: mine, from: ended, what: pressed, want: kept},
		"the editor reports it open":                       {rec: mine, from: kept, what: opened, by: "other", want: shown},
		"the user closes it":                               {rec: mine, from: shown, what: closed, by: "nvim", want: ended},
		"another editor closes its own":                    {rec: mine, from: shown, what: closed, by: "other", want: shown},
		"a report after the end":                           {rec: mine, from: ended, what: closed, by: "nvim", want: ended},
		"the editor quits":                                 {rec: mine, from: shown, what: unlinked, by: "nvim", want: kept},
		"another editor quits":                             {rec: mine, from: shown, what: unlinked, by: "other", want: shown},
		"the editor is back with it":                       {rec: mine, from: kept, what: heard(list, true), by: "nvim", want: shown},
		"the editor is back and it was closed meanwhile":   {rec: mine, from: kept, what: heard(nil, true), by: "nvim", want: ended},
		"a new editor starts empty":                        {rec: mine, from: kept, what: heard(nil, true), by: "new", want: kept},
		"the editor can't read its list":                   {rec: mine, from: kept, what: heard(nil, false), by: "nvim", want: kept},
		"an old list while it is being shown":              {rec: mine, from: kept, what: heard(nil, true), by: "nvim", showing: 1, want: kept},
		"the editor did not show it":                       {rec: mine, from: shown, what: missed, by: "nvim", want: kept},
		"Close review":                                     {rec: mine, from: kept, what: dropped, want: ended},
		"its worktree is gone":                             {rec: mine, from: shown, what: checked, noTree: true, want: ended},
		"not used for 30 days":                             {rec: old, from: kept, what: checked, want: ended},
		"not used for 30 days and shown":                   {rec: old, from: shown, what: checked, want: shown},
		"nobody's review, its editor just left":            {rec: alone, from: kept, what: checked, lost: time.Second, want: kept},
		"nobody's review, its editor left long ago":        {rec: alone, from: kept, what: checked, lost: time.Minute, want: ended},
		"nobody's review, long ago, but it is being shown": {rec: alone, from: kept, what: checked, lost: time.Minute, showing: 1, want: kept},
		"a session's review, its editor left long ago":     {rec: mine, from: kept, what: checked, lost: time.Minute, want: kept},
		"a tool starts with it":                            {rec: inTool, from: ended, what: ran, want: kept},
		"its tool has run for 30 days":                     {rec: inTool, from: kept, what: checked, lost: time.Minute, want: kept},
		"its tool ends":                                    {rec: inTool, from: kept, what: left, by: "t_1", want: ended},
		"the old terminal of a review ends":                {rec: inTool, from: kept, what: left, by: "t_0", want: kept},
		"its tool ends, an editor has shown it":            {rec: both, from: kept, what: left, by: "t_1", want: kept},
		"its tool ends, it has a recipient":                {rec: sent, from: kept, what: left, by: "t_1", want: kept},
		"its tool ends, an editor shows it":                {rec: both, from: shown, what: left, by: "t_1", want: shown},
		"an editor lists nothing while its tool runs":      {rec: both, from: kept, what: heard(nil, true), by: "nvim", want: kept},
		"its worktree is gone while its tool runs":         {rec: inTool, from: kept, what: checked, noTree: true, want: ended},
	} {
		t.Run(name, func(t *testing.T) {
			s := standing{rec: tc.rec, state: tc.from, showing: tc.showing}
			if tc.lost > 0 {
				s.lost = now.Add(-tc.lost)
			}
			assert.Equal(t, tc.want, next(s, happening{what: tc.what, by: tc.by, noTree: tc.noTree, now: now}))
		})
	}
}
