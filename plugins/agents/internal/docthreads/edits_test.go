package docthreads

import (
	"context"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestTheStatesOfAnEdit(t *testing.T) {
	late := []string{EditWorking, EditAnswered, EditFailed, EditStopped, EditUnsure, EditUnread}
	sent := []string{EditHanded, EditWorking, EditUnsure}
	for e, want := range map[editEvent]map[string][]string{
		evHand:         {EditHanded: {EditWaiting}},
		evCancel:       {EditCancelled: {EditWaiting, EditHanded, EditNoRight, EditUnsure, EditOverlap, EditLost, EditClosed}},
		evOverlap:      {EditOverlap: {EditHanded}},
		evLost:         {EditLost: {EditHanded}},
		evRefused:      {EditFailed: {EditHanded}},
		evSent:         {EditWorking: {EditHanded, EditUnsure}},
		evBack:         {EditHanded: {EditWorking, EditUnsure}},
		evUnsent:       {EditFailed: sent},
		evUnsure:       {EditUnsure: {EditHanded, EditWorking}},
		evNoRight:      {EditNoRight: {EditHanded}},
		evClosed:       {EditClosed: {EditWaiting, EditHanded}},
		evRemoved:      {EditCancelled: sent},
		evOverSaved:    {EditSaved: sent},
		evOverAnswered: {EditAnswered: sent},
		evOverUnread:   {EditUnread: sent},
		evFailed:       {EditFailed: sent},
		evStopped:      {EditStopped: sent},
		evDoneSaved:    {EditSaved: late},
		evDoneAnswered: {EditAnswered: slices.DeleteFunc(slices.Clone(late), func(s string) bool { return s == EditAnswered })},
		evDoneUnread:   {EditUnread: {EditWorking, EditFailed, EditStopped, EditUnsure}},
		evRead:         {EditSaved: {EditUnread}},
		evReadSame:     {EditAnswered: {EditUnread}},
		evAgain:        {EditWaiting: {EditOverlap, EditLost, EditClosed}},
		evUndone:       {EditUndone: {EditSaved}},
	} {
		to := slices.Collect(maps.Keys(want))[0]
		for _, state := range []string{EditWaiting, EditHanded, EditWorking, EditSaved, EditAnswered, EditFailed, EditStopped, EditUnread, EditNoRight, EditUnsure, EditOverlap, EditLost, EditClosed, EditCancelled, EditUndone} {
			got, ok := nextEdit(state, e)
			if slices.Contains(want[to], state) {
				assert.True(t, ok && got == to, "%q after event %d: %q", state, e, got)
			} else {
				assert.False(t, ok, "%q after event %d: %q", state, e, got)
			}
		}
	}
}

func TestARestartWhileTheAuthorWorksSendsTheRequestOnce(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.fix("", "th1", "m1", "e_1", "shorter", true))
	w.waitEdit("th1", EditHanded)
	w.send("e_1")
	w.waitEdit("th1", EditWorking)
	w.start()
	w.Start(t.Context())
	w.waitEdit("th1", EditWorking)
	assert.Equal(t, 1, w.turns.given("e_1"))

	require.NoError(t, os.WriteFile(w.path, []byte("# A plan\n\nshort\n"), 0o600))
	require.NoError(t, w.Done(t.Context(), "ws", "s1", "e_1", "Done."))
	v := w.waitEdit("th1", EditSaved)
	assert.Equal(t, "the passage", v.Before.Text)
	assert.Equal(t, "short", v.After.Text)
	assert.Equal(t, 1, v.Others)
	assert.Equal(t, 1, w.turns.given("e_1"))
}

func TestARetryOfARequestThatMayHaveArrivedGivesOneChange(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.fix("", "th1", "m1", "e_1", "shorter", true))
	w.send("e_1")
	w.waitEdit("th1", EditWorking)
	w.turns.set("e_1", Where{Place: PlaceUnsure})
	w.Look("s1")
	w.waitEdit("th1", EditUnsure)
	require.NoError(t, w.fix("", "th2", "m2", "e_2", "longer", true))
	again := func() error {
		return w.RetryEdit(t.Context(), Press{Workspace: "ws", Path: w.path, Thread: "th1", Edit: "e_1"}, "e_3", strings.Repeat("a", 64))
	}
	require.NoError(t, again())
	require.NoError(t, again())
	w.start()
	w.Start(t.Context())
	w.send("e_2")
	w.over("e_2", Where{})
	w.send("e_3")
	w.waitEdit("th1", EditWorking)
	old, err := w.turns.Where(t.Context(), "s1", "e_1")
	require.NoError(t, err)
	assert.Equal(t, PlaceRemoved, old.Place, "nobody can send the old one any more")
	assert.Equal(t, 1, w.turns.given("e_3"))
	assert.ErrorIs(t, w.Done(t.Context(), "ws", "s1", "e_1", "Done."), ErrReplaced)
}

func TestARetryAfterAHalfChangeKeepsTheFirstText(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.fix("", "th1", "m1", "e_1", "shorter", true))
	w.send("e_1")
	w.waitEdit("th1", EditWorking)
	require.NoError(t, os.WriteFile(w.path, []byte("# Plan\n\nhalf\n"), 0o600))
	w.over("e_1", Where{Stopped: true})
	w.waitEdit("th1", EditStopped)
	require.NoError(t, w.RetryEdit(t.Context(), Press{Workspace: "ws", Path: w.path, Thread: "th1", Edit: "e_1"}, "e_2", strings.Repeat("a", 64)))
	w.send("e_2")
	w.over("e_2", Where{Words: "It is there already."})
	v := w.waitEdit("th1", EditSaved)
	assert.Equal(t, "the passage", v.Before.Text)
	assert.Equal(t, "half", v.After.Text)
}

func TestAWordThatStandsTwiceGoesOutFromAnOlderVersionOnThePage(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, os.WriteFile(w.path, []byte("# Plan\n\nthe passage\n\nsave it\n\nplease save\n"), 0o600))
	word := w.question("", "th2", "m2", "shorter", true)
	word.Edit, word.Place = "e_2", &Place{Kind: "text", First: 3, Last: 3, Quote: "save", Before: "please "}
	require.NoError(t, w.fix("", "th1", "m1", "e_1", "shorter", true))
	w.send("e_1")
	w.waitEdit("th1", EditWorking)
	require.NoError(t, os.WriteFile(w.path, []byte("# Plan\n\nshort\n\nsave it\n\nplease save\n"), 0o600))
	w.over("e_1", Where{})
	w.waitEdit("th1", EditSaved)

	require.NoError(t, w.Fix(t.Context(), word))
	w.send("e_2")
	w.waitEdit("th2", EditWorking)
}

func TestTheOldTextStaysForAFieldThatWasOpenBeforeTheFileChanged(t *testing.T) {
	w := newWorld(t)
	q := w.question("", "th1", "m1", "shorter", true)
	q.Edit = "e_1"
	require.NoError(t, w.Hold(t.Context(), "ws", "", w.path, q.Shown))
	require.NoError(t, os.WriteFile(w.path, []byte("# Plan\n\nsomething else\n"), 0o600))
	w.start()
	require.NoError(t, w.Fix(t.Context(), q))
	assert.Contains(t, w.waitEdit("th1", EditLost).Acts, ActView)
	html, _, err := w.Original(t.Context(), "ws", "", "th1")
	require.NoError(t, err)
	assert.Contains(t, html, "the passage")
}

func TestTheSameWordsAtAnotherPlaceAreNotThePassage(t *testing.T) {
	w := newWorld(t)
	write := func(text string) { require.NoError(t, os.WriteFile(w.path, []byte(text), 0o600)) }
	press := func(thread, edit string, place Place) {
		q := w.question("", thread, "m-"+edit, "change it", true)
		q.Edit, q.Place = edit, &place
		require.NoError(t, w.Fix(t.Context(), q))
	}
	write("- Save as PDF\n- Share by link\n- Save as HTML\n\n## Mac\n\nPending\n\n## Web\n\nPending\n")
	press("th1", "e_1", Place{Kind: "text", Quote: "Save", After: " as PDF"})
	w.send("e_1")
	w.waitEdit("th1", EditWorking)
	write("- Save as PDF\n- Copy link\n- Save as HTML\n\n## Mac\n\nPending\n\n## Web\n\nPending\n")
	w.over("e_1", Where{Words: "It is fine."})
	assert.Equal(t, 1, w.waitEdit("th1", EditAnswered).Others, "another item is not the change of this one")

	mac := Place{Kind: "text", First: 2, Last: 2, Quote: "Pending"}
	press("th2", "e_2", mac)
	press("th3", "e_3", mac)
	w.send("e_2")
	w.waitEdit("th2", EditWorking)
	write("- Save as PDF\n- Copy link\n- Save as HTML\n\n## Mac\n\nReady\n\n## Web\n\nPending\n")
	w.over("e_2", Where{})
	w.waitEdit("th3", EditOverlap)
	assert.Zero(t, w.turns.given("e_3"))
}

func TestARequestBringsTheEarlierPicturesAndNoPrivateOnes(t *testing.T) {
	of := func(id, note string, sums ...string) Message {
		m := Message{ID: id, By: ByPerson, Note: note}
		for _, sum := range sums {
			m.Pictures = append(m.Pictures, Picture{Sum: sum})
		}
		return m
	}
	thread := Thread{Messages: []Message{of("ask", "", "a", "b"), of("note", NotePrivate, "secret"), of("fix", "", "b", "c"), of("later", "", "d")}}
	assert.Equal(t, []string{"a", "b", "c"}, thread.picturesTo("fix"))
}

func (w *world) fix(by, thread, message, edit, text string, first bool) error {
	q := w.question(by, thread, message, text, first)
	q.Edit = edit
	return w.Fix(w.t.Context(), q)
}

func (w *world) waitEdit(thread, state string) *EditView {
	w.t.Helper()
	testutil.Eventually(w.t, func() bool { e := w.view("", thread).Edit; return e != nil && e.State == state }, 5*time.Second)
	return w.view("", thread).Edit
}

// send is the agent that takes a request from the queue, after the check.
func (w *world) send(id string) {
	w.t.Helper()
	testutil.Eventually(w.t, func() bool { return w.turns.given(id) > 0 }, 5*time.Second)
	require.True(w.t, w.Giving(w.t.Context(), "ws", id).OK)
	w.turns.set(id, Where{Place: PlaceGoing})
	w.Look("s1")
}

func (w *world) over(id string, at Where) {
	at.Place = PlaceOver
	w.turns.set(id, at)
	w.Look("s1")
}

// fakeTurns is the queue of one session.
type fakeTurns struct {
	mu    sync.Mutex
	at    map[string]Where
	gives []string
}

func (f *fakeTurns) set(id string, at Where) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.at[id] = at
}

func (f *fakeTurns) given(id string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Count(strings.Join(f.gives, " "), id)
}

func (f *fakeTurns) Give(_ context.Context, _ string, r Request) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if _, ok := f.at[r.ID]; ok {
		return nil
	}
	f.gives = append(f.gives, r.ID)
	f.at[r.ID] = Where{Place: PlaceQueued}
	return nil
}

func (f *fakeTurns) Take(_ context.Context, _, id string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.at[id].Place == PlaceGoing {
		return false, nil
	}
	f.at[id] = Where{Place: PlaceRemoved}
	return true, nil
}

func (f *fakeTurns) Where(_ context.Context, session, id string) (Where, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	at, ok := f.at[id]
	if !ok {
		at.Place = PlaceNew
	}
	at.Session = session
	return at, nil
}

func (f *fakeTurns) MayWrite(context.Context, string, string) error { return nil }
