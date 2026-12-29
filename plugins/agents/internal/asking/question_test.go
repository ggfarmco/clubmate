package asking

import (
	"context"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

var errDown = errors.New("down")

// world is everything outside the module. It outlives a run of the plugin. Each step to the outside counts, and all steps from
// dieAt on fail, as when the plugin stopped there.
type world struct {
	mu       sync.Mutex
	disk     map[string]string
	people   []contract.Member
	asker    Asker
	prompts  map[string]string // by id, as a session applies them
	told     int
	notes    []contract.Notification
	steps    int
	dieAt    int
	failTell error
}

func newWorld() *world {
	m := func(id, handle string) contract.Member {
		p := contract.Member{ID: id, Name: handle, Handle: handle}
		p.Rights = []string{contract.RightWorkSee}
		return p
	}
	return &world{disk: map[string]string{}, prompts: map[string]string{}, asker: Asker{Session: "s1", Open: true}, people: []contract.Member{m("prs_v", "vasya"), m("prs_k", "kolya")}}
}

func (w *world) step() error {
	w.steps++
	if w.dieAt > 0 && w.steps >= w.dieAt {
		return errDown
	}
	return nil
}

func (w *world) StorageList(_ context.Context, prefix string) ([]string, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.DeleteFunc(slices.Collect(maps.Keys(w.disk)), func(k string) bool { return !strings.HasPrefix(k, prefix) }), nil
}

func (w *world) StorageGet(_ context.Context, key string, out any) (bool, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	raw, ok := w.disk[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal([]byte(raw), out)
}

func (w *world) StorageSet(_ context.Context, key string, v any) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.step(); err != nil {
		return err
	}
	raw, err := json.Marshal(v)
	w.disk[key] = string(raw)
	return err
}

func (w *world) StorageDelete(_ context.Context, key string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	delete(w.disk, key)
	return nil
}

func (w *world) Read(context.Context, string) ([]contract.Member, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.people), nil
}

// folk is the world as People.
type folk struct{ *world }

func (folk) Changed(pluginsdk.Event) error { return nil }

func (w *world) Asker(string) Asker {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.asker
}

func (w *world) Tell(_ context.Context, _ string, q agentsapi.Question, text string) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.step(); err != nil {
		return err
	}
	if w.failTell != nil {
		return w.failTell
	}
	w.told++
	w.prompts[q.ID] = text
	return nil
}

func (w *world) StopLeft(context.Context, string, func(string) bool) bool { return false }
func (w *world) Changed(string)                                           {}
func (w *world) Moved(context.Context, agentsapi.Question)                {}
func (w *world) AskerName(agentsapi.Question) string                      { return "Claude" }

func (w *world) Notify(_ context.Context, n contract.Notification) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if err := w.step(); err != nil {
		return err
	}
	w.notes = append(w.notes, n)
	return nil
}

func (w *world) notesTo(person string) (n int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, one := range w.notes {
		if one.To == person {
			n++
		}
	}
	return n
}

func (w *world) set(f func()) { w.mu.Lock(); defer w.mu.Unlock(); f() }

func (w *world) run(t *testing.T) *Questions {
	t.Helper()
	m := NewQuestions(Ports{Store: w, People: folk{w}, Sessions: w, Outside: w, Log: func(string, error) {}, Retry: time.Hour})
	require.NoError(t, m.Load(t.Context()))
	m.Start(nil)
	return m
}

func (m *Questions) quiet(t *testing.T) {
	t.Helper()
	testutil.Eventually(t, func() bool { m.mu.RLock(); defer m.mu.RUnlock(); return !m.busy }, 5*time.Second)
}

func toVasya(id string) agentsapi.Question {
	q := agentsapi.Question{}
	q.ID, q.Workspace, q.To, q.Text = id, "ws", "prs_v", "Do we refund shipping?"
	q.From.Session = "s1"
	return q
}

// The plugin stops at each step in turn, starts again, and whoever got an error repeats the call.
func TestAStopAtAnyStepLosesAndDoublesNothing(t *testing.T) {
	for dieAt := 1; ; dieAt++ {
		w := newWorld()
		w.dieAt = dieAt
		m := w.run(t)
		_, askErr := m.Ask(t.Context(), toVasya("q1"))
		m.quiet(t)
		_, answerErr := m.Answer("q1", "prs_v", "Yes, in full.")
		m.quiet(t)
		reached := w.steps >= dieAt

		w.set(func() { w.dieAt = 0 })
		m = w.run(t)
		if askErr != nil {
			_, err := m.Ask(t.Context(), toVasya("q1"))
			require.NoError(t, err)
		}
		if answerErr != nil {
			_, err := m.Answer("q1", "prs_v", "Yes, in full.")
			require.NoError(t, err)
		}
		m.quiet(t)

		q, err := m.Get("q1", "prs_v")
		require.NoError(t, err)
		assert.Equal(t, agentsapi.QuestionClosed, q.State, "stop at step %d", dieAt)
		assert.Len(t, w.disk, 1)
		require.Len(t, w.prompts, 1, "stop at step %d", dieAt)
		assert.Contains(t, w.prompts["q1"], "Yes, in full.")
		assert.Contains(t, w.prompts["q1"], "This is advice, not an approval of the owner.")
		assert.LessOrEqual(t, w.notesTo("prs_v"), 2, "only a stop between the notification and its mark repeats it")
		assert.Zero(t, m.Owed("s1"))
		if !reached {
			assert.Equal(t, 1, w.notesTo("prs_v"))
			assert.Equal(t, 1, w.told)
			require.Greater(t, dieAt, 5)
			return
		}
	}
}

func TestWhoHearsOfEachEnd(t *testing.T) {
	gone := func(w *world, id string) {
		w.people = slices.DeleteFunc(w.people, func(m contract.Member) bool { return m.ID == id })
	}
	answered := func(t *testing.T, m *Questions, _ *world) {
		_, err := m.Answer("q1", "prs_v", "Yes")
		require.NoError(t, err)
	}
	withdrawn := func(t *testing.T, m *Questions, _ *world) { _, err := m.Drop("q1"); require.NoError(t, err) }
	removed := func(_ *testing.T, m *Questions, w *world) { w.set(func() { gone(w, "prs_v") }); m.Check("ws") }
	for name, c := range map[string]struct {
		asker   Asker
		person  string
		end     func(*testing.T, *Questions, *world)
		state   string
		prompt  string
		note    string
		noNotes bool
	}{
		"answer to a session":            {asker: Asker{Session: "s1", Open: true}, end: answered, state: agentsapi.QuestionClosed, prompt: "@vasya"},
		"answer to a closed session":     {asker: Asker{Session: "s1"}, end: answered, state: agentsapi.QuestionClosed, note: "owner"},
		"answer after the step":          {asker: Asker{Session: "s1", StepOver: true}, end: answered, state: agentsapi.QuestionClosed},
		"answer to a person":             {person: "prs_k", end: answered, state: agentsapi.QuestionClosed, note: "prs_k"},
		"answer to the owner":            {person: contract.PersonOwner, end: answered, state: agentsapi.QuestionClosed, note: "owner"},
		"withdrawn, open session":        {asker: Asker{Session: "s1", Open: true}, end: withdrawn, state: agentsapi.QuestionWithdrawn, prompt: "@vasya"},
		"withdrawn, closed session":      {asker: Asker{Session: "s1"}, end: withdrawn, state: agentsapi.QuestionWithdrawn},
		"removed person, open session":   {asker: Asker{Session: "s1", Open: true}, end: removed, state: agentsapi.QuestionReturned, prompt: "@vasya"},
		"removed person, person asked":   {person: "prs_k", end: removed, state: agentsapi.QuestionReturned, note: "prs_k"},
		"removed author":                 {person: "prs_k", end: func(_ *testing.T, m *Questions, w *world) { w.set(func() { gone(w, "prs_k") }); m.Check("ws") }, state: agentsapi.QuestionWithdrawn},
		"answer during a handoff, later": {asker: Asker{Session: "s1", Handing: true}, end: answered, state: agentsapi.QuestionAnswered},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld()
			w.asker = c.asker
			m := w.run(t)
			ask := toVasya("q1")
			if c.person != "" {
				ask.From = contract.QuestionFrom{Person: c.person}
			}
			_, err := m.Ask(t.Context(), ask)
			require.NoError(t, err)
			m.quiet(t)
			require.Equal(t, 1, w.notesTo("prs_v"))
			c.end(t, m, w)
			m.quiet(t)
			q, ok := m.get("q1")
			require.True(t, ok)
			assert.Equal(t, c.state, q.State)
			assert.Contains(t, w.prompts["q1"], c.prompt)
			assert.Equal(t, c.prompt != "", len(w.prompts) == 1)
			want := []string{"prs_v"}
			if c.note != "" {
				want = append(want, strings.TrimPrefix(c.note, "owner"))
			}
			var got []string
			for _, n := range w.notes {
				got = append(got, n.To)
			}
			assert.Equal(t, want, got)
			before := len(w.notes) + w.told
			m = w.run(t)
			m.quiet(t)
			assert.Equal(t, before, len(w.notes)+w.told, "a start repeats nothing")
		})
	}
}

func TestTwoPeopleAtOnceEachGetTheirOwn(t *testing.T) {
	w := newWorld()
	m := w.run(t)
	other := toVasya("q2")
	other.To = "prs_k"
	var wg sync.WaitGroup
	for range 8 {
		for _, q := range []agentsapi.Question{toVasya("q1"), other} {
			wg.Go(func() { _, err := m.Ask(t.Context(), q); assert.NoError(t, err) })
		}
	}
	wg.Wait()
	m.quiet(t)
	for range 4 {
		wg.Go(func() { _, err := m.Answer("q1", "prs_v", "from vasya"); assert.NoError(t, err) })
		wg.Go(func() { _, err := m.Answer("q2", "prs_k", "from kolya"); assert.NoError(t, err) })
		wg.Go(func() { _, err := m.Answer("q2", "prs_v", "not mine"); assert.ErrorIs(t, err, ErrNoQuestion) })
	}
	wg.Wait()
	m.quiet(t)
	assert.Equal(t, 1, w.notesTo("prs_v"))
	assert.Equal(t, 1, w.notesTo("prs_k"))
	assert.Equal(t, 2, w.told)
	assert.Contains(t, w.prompts["q1"], "from vasya")
	assert.Contains(t, w.prompts["q2"], "from kolya")
}

func TestLimitsRepeatsAndHandoff(t *testing.T) {
	w := newWorld()
	m := w.run(t)
	for _, id := range []string{"a", "b", "c", "d", "e"} {
		q := toVasya(id)
		q.Text = id
		_, err := m.Ask(t.Context(), q)
		require.NoError(t, err)
	}
	_, err := m.Ask(t.Context(), toVasya("f"))
	require.ErrorIs(t, err, ErrTooMany)
	again := toVasya("other")
	again.Text = "a"
	got, err := m.Ask(t.Context(), again)
	require.NoError(t, err)
	assert.Equal(t, "a", got.ID)
	m.Handed("s1", "s2")
	assert.Zero(t, m.Owed("s1"))
	assert.Len(t, m.Of("s2"), 5)
	m.quiet(t)

	// The next session closes with the answer still in its queue: the owner gets it.
	_, err = m.Answer("a", "prs_v", "yes")
	require.NoError(t, err)
	m.quiet(t)
	require.Equal(t, 1, w.told)
	w.set(func() { w.asker = Asker{Session: "s2"} })
	m.Lost([]string{"a", "unknown"})
	m.quiet(t)
	assert.Equal(t, 1, w.notesTo(""))
	require.Len(t, m.For("ws", contract.PersonOwner), 1)
	require.NoError(t, m.Read("a", contract.PersonOwner))
	assert.Empty(t, m.For("ws", contract.PersonOwner))
}
