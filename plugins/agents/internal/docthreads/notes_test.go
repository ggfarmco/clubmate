package docthreads

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestNotesGoToTheAuthorOnceInOneMessage(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.note("", "th1", "m1", "first", true))
	require.NoError(t, w.note("", "th1", "m2", "second", false))
	require.NoError(t, w.note("", "th2", "m3", "third", true))
	shown := w.notes("")
	require.Equal(t, 3, shown.Count)
	assert.Zero(t, w.turns.given("b_"))

	stale := *shown
	require.NoError(t, w.EditNote(t.Context(), "ws", "", NoteChange{Thread: "th1", Message: "m2", Was: digest("second"), Text: "newer", Digest: digest("newer")}))
	var refused *Refusal
	require.ErrorAs(t, w.EditNote(t.Context(), "ws", "", NoteChange{Thread: "th1", Message: "m2", Was: digest("second"), Text: "older", Digest: digest("older")}), &refused)
	assert.Equal(t, RefuseEdited, refused.Code)
	require.ErrorAs(t, w.sendNotes("b_0", &stale), &refused)
	assert.Equal(t, RefuseEdited, refused.Code)
	assert.Equal(t, "newer", w.view("", "th1").Messages[1].Text)

	shown = w.notes("")
	require.NoError(t, w.sendNotes("b_1", shown))
	testutil.Eventually(t, func() bool { return w.turns.given("b_1") == 1 }, 5*time.Second)
	require.NoError(t, w.sendNotes("b_1", shown))
	require.ErrorAs(t, w.sendNotes("b_2", shown), &refused)
	assert.Equal(t, RefuseEmpty, refused.Code)
	text := w.Giving(t.Context(), "ws", "b_1").Text
	for _, words := range []string{"first", "newer", "third"} {
		assert.Equal(t, 1, strings.Count(text, "> "+words)+strings.Count(text, "\n"+words+"\n"), words)
	}

	w.turns.set("b_1", Where{Place: PlaceGoing})
	w.start()
	w.Start(t.Context())
	require.NoError(t, w.sendNotes("b_1", shown))
	require.ErrorAs(t, w.sendNotes("b_2", shown), &refused)
	assert.Equal(t, 1, w.turns.given("b_"))

	require.NoError(t, w.note("", "th1", "m4", "one more", false))
	require.NoError(t, w.Done(t.Context(), "ws", "s1", "b_1", "All done."))
	assert.Equal(t, 1, w.view("", "th1").Unread, "the answer stands above the newer note")
	require.NoError(t, w.Seen(t.Context(), "ws", "", "th1", "a-b_1"))
	assert.Zero(t, w.view("", "th1").Unread)
}

func TestANoteWhosePlaceIsNotKnownNamesNoLine(t *testing.T) {
	w := newWorld(t)
	write := func(text string) { require.NoError(t, os.WriteFile(w.path, []byte(text), 0o600)) }
	write("## Mac\n\nPending\n\n## Web\n\nPending\n\nA limit.\n")
	for thread, place := range map[string]Place{"th1": {Kind: "text", First: 1, Last: 1, Quote: "Pending"}, "th2": {Kind: "text", First: 4, Last: 4, Quote: "A limit."}} {
		q := w.question("", thread, "m-"+thread, "change it", true)
		q.Place = &place
		require.NoError(t, w.Note(t.Context(), q))
	}
	write("## Mac\n\nReady\n\n## Web\n\nPending\n\nA limit.\n")
	require.NoError(t, w.sendNotes("b_1", w.notes("")))
	testutil.Eventually(t, func() bool { return w.turns.given("b_1") > 0 }, 5*time.Second)
	text := w.Giving(t.Context(), "ws", "b_1").Text
	assert.NotContains(t, text, "now line 7", "the same words under Web are not the passage")
	assert.Contains(t, text, "now line 9")
	assert.Equal(t, 1, strings.Count(text, notFoundText))
}

func (w *world) note(by, thread, message, text string, first bool) error {
	q := w.question(by, thread, message, text, first)
	q.Digest = digest(text)
	return w.Note(w.t.Context(), q)
}

// digest is any sum that differs for other words.
func digest(text string) string { return readKey(text, "") }

func (w *world) notes(by string) *NotesView {
	w.t.Helper()
	a, _, err := w.Screen(w.t.Context(), "ws", by, w.path)
	require.NoError(w.t, err)
	return a.Notes
}

func (w *world) sendNotes(batch string, shown *NotesView) error {
	return w.SendNotes(w.t.Context(), "ws", "", w.path, Sending{Batch: batch, Notes: shown.Items, Session: "s1"})
}
