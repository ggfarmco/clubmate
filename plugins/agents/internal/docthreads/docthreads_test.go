package docthreads

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
)

func TestTheStatesOfAnAnswer(t *testing.T) {
	no := ""
	all := []change{changeAsk, changeFirst, changeEnd, changeStop, changeLost, changeRefused}
	for state, want := range map[string][]string{
		AnswerNone:        {AnswerAsked, no, no, no, no, no},
		AnswerAsked:       {no, AnswerAnswering, AnswerFailed, AnswerStopped, AnswerInterrupted, AnswerFailed},
		AnswerAnswering:   {no, no, AnswerDone, AnswerStopped, AnswerInterrupted, AnswerFailed},
		AnswerDone:        {AnswerAsked, no, no, no, no, no},
		AnswerStopped:     {AnswerAsked, no, no, no, no, no},
		AnswerFailed:      {AnswerAsked, no, no, no, no, no},
		AnswerInterrupted: {AnswerAsked, no, no, no, no, no},
	} {
		for i, c := range all {
			to, ok := next(state, c)
			if !ok {
				to = no
			}
			assert.Equal(t, want[i], to, "%q after change %d", state, c)
		}
	}
}

func TestAThreadOfAnotherPersonIsNotSeenAndNotChanged(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, w.ask("dana", "th1", "m1", "why?", true))
	w.waitState("dana", "th1", AnswerDone)
	before := w.store.raw(threadKey("ws", "th1"))

	_, threads, err := w.Screen(t.Context(), "ws", "sam", w.path)
	require.NoError(t, err)
	assert.Empty(t, threads)
	for name, act := range map[string]func() error{
		"ask":     func() error { return w.ask("sam", "th1", "m2", "and?", false) },
		"ask new": func() error { return w.ask("sam", "th1", "m2", "and?", true) },
		"retry":   func() error { return w.Retry(t.Context(), "ws", "sam", w.path, "th1", "m1") },
		"stop":    func() error { return w.Stop(t.Context(), "ws", "sam", "th1", "m1") },
		"seen":    func() error { return w.Seen(t.Context(), "ws", "sam", "th1", "m1") },
		"resolve": func() error { return w.Resolve(t.Context(), "ws", "sam", "th1") },
		"reopen":  func() error { return w.Reopen(t.Context(), "ws", "sam", "th1") },
		"author": func() error {
			return w.Choose(t.Context(), Press{Workspace: "ws", By: "sam", Path: w.path, Thread: "th1"}, "s2")
		},
		"delete":  func() error { return w.Delete(t.Context(), "ws", "sam", "th1") },
		"picture": func() error { _, err := w.Picture("ws", "sam", "th1", "x"); return err },
		"open":    func() error { _, err := w.Author(t.Context(), "ws", "sam", "th1"); return err },
	} {
		var refused *Refusal
		require.ErrorAs(t, act(), &refused, name)
		assert.Equal(t, RefuseGone, refused.Code, name)
	}
	assert.Equal(t, before, w.store.raw(threadKey("ws", "th1")))
}

// world is the module with fakes of its ports.
type world struct {
	*Service
	t       *testing.T
	store   *memory
	path    string
	dir     string
	quit    chan struct{}
	turns   *fakeTurns
	invites *fakeInvites
	people  *fakePeople
	reader  *fakeReader
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{t: t, store: &memory{data: map[string][]byte{}}, dir: t.TempDir(), quit: make(chan struct{}), turns: &fakeTurns{at: map[string]Where{}}, invites: &fakeInvites{state: map[Invite]string{}}, people: &fakePeople{}, reader: &fakeReader{}}
	w.path = filepath.Join(t.TempDir(), "plan.md")
	require.NoError(t, os.WriteFile(w.path, []byte("# Plan\n\nthe passage\n"), 0o600))
	w.start()
	require.NoError(t, w.Shown(t.Context(), Shown{Workspace: "ws", Path: w.path, Session: "s1", At: time.Now()}))
	return w
}

func (w *world) start() {
	w.Service = New(Ports{
		Reader: w.reader, Authors: fakeAuthors{}, Documents: fakeDocuments{}, Store: w.store, Spend: noSpend{}, Dir: w.dir, Journals: noJournals{},
		Pictures: noPictures{}, Turns: w.turns, Own: func(string) context.Context { return context.Background() },
		Mask:    func(out io.Writer) io.WriteCloser { return open{out} },
		Invites: w.invites, People: w.people, MaskText: func(s string) string { return strings.ReplaceAll(s, "sk-secret", "***") }, GuestChanged: func(context.Context, string, string) {},
		Changed: func(context.Context, string, string) {}, After: context.WithoutCancel,
		Log: func(what string, err error) { w.t.Log(what, err) }, Now: time.Now, Quit: w.quit,
		Gone: func(context.Context, string) bool { return false },
	})
}

func (w *world) ask(by, thread, message, text string, first bool) error {
	return w.Ask(w.t.Context(), w.question(by, thread, message, text, first))
}

func (w *world) question(by, thread, message, text string, first bool) Question {
	w.t.Helper()
	shown, err := fakeDocuments{}.Version(w.t.Context(), "ws", w.path)
	require.NoError(w.t, err)
	q := Question{Workspace: "ws", By: by, Path: w.path, Thread: thread, Message: message, Text: text, Shown: shown.Sum, Digest: strings.Repeat("b", 64)}
	if first {
		q.Place = &Place{Kind: "text", Quote: "the passage"}
	}
	return q
}

func (w *world) view(by, thread string) ThreadView {
	w.t.Helper()
	_, threads, err := w.Screen(w.t.Context(), "ws", by, w.path)
	require.NoError(w.t, err)
	for _, v := range threads {
		if v.ID == thread {
			return v
		}
	}
	return ThreadView{}
}

func (w *world) waitState(by, thread, state string) ThreadView {
	w.t.Helper()
	testutil.Eventually(w.t, func() bool { return w.view(by, thread).Answer.State == state }, 5*time.Second)
	return w.view(by, thread)
}

type memory struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memory) raw(key string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return string(m.data[key])
}

func (m *memory) StorageGet(_ context.Context, key string, out any) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, ok := m.data[key]
	if !ok {
		return false, nil
	}
	return true, json.Unmarshal(raw, out)
}

func (m *memory) StorageSet(_ context.Context, key string, v any) error {
	raw, err := json.Marshal(v)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.data[key] = raw
	return err
}

func (m *memory) StorageDelete(_ context.Context, key string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, key)
	return nil
}

func (m *memory) StorageDeletePrefix(ctx context.Context, prefix string) error {
	keys, _ := m.StorageList(ctx, prefix)
	for _, key := range keys {
		_ = m.StorageDelete(ctx, key)
	}
	return nil
}

func (m *memory) StorageList(_ context.Context, prefix string) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []string
	for key := range m.data {
		if strings.HasPrefix(key, prefix) {
			out = append(out, key)
		}
	}
	return out, nil
}

// fakeReader answers each question with one word, or fails.
type fakeReader struct {
	mu      sync.Mutex
	prompts []string
	err     error
}

func (f *fakeReader) fail(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.err = err
}

func (f *fakeReader) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.prompts)
}

func (f *fakeReader) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.prompts[len(f.prompts)-1]
}

func (*fakeReader) Warm(context.Context, string, string) error { return nil }

func (*fakeReader) Open(_ context.Context, c Copy) (Opened, error) {
	return Opened{Thread: c.Author + "-copy", Free: func() {}}, nil
}

func (f *fakeReader) Ask(_ context.Context, _ string, p Prompt, on func(Event)) (End, error) {
	f.mu.Lock()
	f.prompts = append(f.prompts, p.Text)
	err := f.err
	f.mu.Unlock()
	if err != nil {
		return End{}, err
	}
	on(Event{Kind: EventText, Text: "because"})
	return End{}, nil
}

func (*fakeReader) Stop(context.Context, string) error { return nil }

func (*fakeReader) Forget(context.Context, string, string, string) error { return nil }

type fakeAuthors struct{}

func (fakeAuthors) Facts(_ context.Context, _, session string) (Author, bool, error) {
	return Author{Session: session, Agent: "claude", Source: "src-" + session, Copies: true}, true, nil
}

func (fakeAuthors) Folder(context.Context, string, string) (string, error) { return "/", nil }

func (fakeAuthors) Writer(context.Context, string, string) (string, error) { return "", nil }

func (fakeAuthors) Eligible(context.Context, string) ([]Author, error) {
	return []Author{{Session: "s2", Title: "Other"}}, nil
}

type fakeDocuments struct{}

func (fakeDocuments) Version(_ context.Context, _, path string) (Text, error) {
	data, err := os.ReadFile(path)
	sum := sha256.Sum256(data)
	return Text{Path: path, Sum: hex.EncodeToString(sum[:]), Text: string(data)}, err
}

func (d fakeDocuments) Exact(ctx context.Context, workspace, path string) (Text, error) {
	return d.Version(ctx, workspace, path)
}

func (fakeDocuments) Restore(context.Context, string, string, string, string) (bool, string, error) {
	return false, "", nil
}

type noSpend struct{}

func (noSpend) Report(context.Context, string, string, string, string, time.Time, float64) (float64, error) {
	return 0, nil
}

func (noSpend) Workspaces(context.Context) ([]string, error) { return nil, nil }

func (noSpend) Forget(context.Context, string) error { return nil }

type noJournals struct{}

func (noJournals) List() ([]string, error) { return nil, nil }

func (noJournals) Shown(string, func(Shown)) error { return nil }

type noPictures struct{}

func (noPictures) Take(context.Context, string, []string) ([]Picture, error) { return nil, nil }

func (noPictures) Collect(context.Context, string, Copy, string) []Picture { return nil }

type open struct{ io.Writer }

func (open) Close() error { return nil }
