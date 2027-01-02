package docthreads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/contract"
)

const syncWait = 5 * time.Second

const guestDocument = "# Plan\n\nthe neighbour paragraph\n\nthe passage\n\nlast words\n"

func TestAGuestGetsOnlyThePassageAndTheThread(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, os.WriteFile(w.path, []byte(guestDocument), 0o600))
	w.people.set("dana", "sam")
	require.NoError(t, w.note("", "th1", "n1", "a private note", true))
	require.NoError(t, w.ask("", "th2", "m9", "about another place", true))
	q := w.question("", "th1", "m1", "@dana is "+w.path+" right? sk-secret", false)
	q.Place = nil
	q.To = []Mention{{Person: "dana", Start: 0, End: 5}}
	require.NoError(t, w.Invite(t.Context(), q))

	page, err := w.GuestPage(t.Context(), "ws", "person:dana", "th1")
	require.NoError(t, err)
	view, err := w.GuestScreen(t.Context(), "ws", "person:dana", "th1")
	require.NoError(t, err)
	data, err := json.Marshal(view)
	require.NoError(t, err)
	assert.Contains(t, page.HTML, "the passage")
	assert.Contains(t, string(data), "@dana is plan.md right? ***")
	for _, secret := range []string{"neighbour", "last words", "private note", "another place", filepath.Dir(w.path), "sk-secret", `"before"`, `"author"`} {
		assert.NotContains(t, string(data)+page.HTML, secret)
	}
	for _, other := range []string{"person:sam", ""} {
		_, err := w.GuestScreen(t.Context(), "ws", other, "th1")
		assertRefused(t, err, RefuseNotShared)
	}
	_, err = w.GuestScreen(t.Context(), "ws", "person:dana", "th2")
	assertRefused(t, err, RefuseNotShared)
	_, err = w.Author(t.Context(), "ws", "person:dana", "th1")
	assertRefused(t, err, RefuseGone)
}

func TestTheAccessOfAGuestEndsAndDoesNotComeBackByItself(t *testing.T) {
	w := newWorld(t)
	require.NoError(t, os.WriteFile(w.path, []byte(guestDocument), 0o600))
	w.people.set("dana", "sam")
	whole := w.question("", "th1", "m1", "@dana @sam look", true)
	whole.To = []Mention{{Person: "dana", Start: 0, End: 5}, {Person: "sam", Start: 6, End: 10}}
	whole.Whole, whole.CopyPlace = whole.Shown, &Place{Kind: "text", First: 2, Last: 2, Quote: "the passage"}
	require.NoError(t, w.Invite(t.Context(), whole))
	sees := func(person string) string {
		page, err := w.GuestPage(t.Context(), "ws", "person:"+person, "th1")
		if err != nil {
			assertRefused(t, err, RefuseNotShared)
			return ""
		}
		return page.HTML
	}
	require.Contains(t, sees("dana"), "neighbour")
	w.waits("th1", "dana", "sam")
	assert.Error(t, w.Note(t.Context(), w.question("person:dana", "TH1", "m1", "mine", true)), "one folder on a disk of macOS: deleting it would delete the files of th1")

	require.NoError(t, w.reply("dana", "th1", "1", "yes"))
	w.waits("th1", "sam")
	require.NoError(t, w.Resolve(t.Context(), "ws", "", "th1"))
	w.waits("th1")
	require.Contains(t, sees("dana"), "neighbour", "a closed thread stays readable")
	assertRefused(t, w.reply("dana", "th1", "2", "more"), RefuseReadOnly)
	require.NoError(t, w.reply("dana", "th1", "1", "yes"), "a repeat of what came is no new message")

	require.NoError(t, w.TakeBack(t.Context(), "ws", "", "th1", "dana"))
	assert.Empty(t, sees("dana"))
	assert.Contains(t, sees("sam"), "neighbour")
	testutil.Eventually(t, func() bool { return w.invites.of("dana") == "hidden" }, syncWait)

	require.NoError(t, w.Reopen(t.Context(), "ws", "", "th1"))
	assert.Empty(t, sees("dana"))
	w.people.join("sam", 7)
	assert.Empty(t, sees("sam"), "who left and came back is asked again")
	again := w.question("", "th1", "m2", "@dana @sam once more", false)
	again.To = whole.To
	require.NoError(t, w.Invite(t.Context(), again))
	for _, person := range []string{"dana", "sam"} {
		assert.Contains(t, sees(person), "the passage")
		assert.NotContains(t, sees(person), "neighbour", "a new invitation gives no older copy")
	}
}

func TestWhatAGuestSaidBeforeARetryReachesTheAuthor(t *testing.T) {
	w := newWorld(t)
	w.people.set("dana")
	w.reader.fail(errors.New("no answer"))
	q := w.question("", "th1", "m1", "@dana and @Claude, why?", true)
	q.To = []Mention{{Person: "dana", Start: 0, End: 5}, {Person: MentionAuthor, Start: 10, End: 17}}
	require.NoError(t, w.Ask(t.Context(), q))
	w.waitState("", "th1", AnswerFailed)
	require.NoError(t, w.reply("dana", "th1", "1", "because of the tide"))
	asked := w.reader.count()
	w.reader.fail(nil)
	require.NoError(t, w.Retry(t.Context(), "ws", "", w.path, "th1", "m1"))
	w.waitState("", "th1", AnswerDone)
	assert.Equal(t, asked+1, w.reader.count(), "a reply starts nobody")
	assert.Contains(t, w.reader.last(), "@dana, a colleague whom the person asked")
	assert.Contains(t, w.reader.last(), "because of the tide")
}

func assertRefused(t *testing.T, err error, code string) {
	t.Helper()
	var refused *Refusal
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, code, refused.Code)
}

func (w *world) reply(person, thread, n, text string) error {
	return w.Reply(w.t.Context(), Said{Workspace: "ws", By: "person:" + person, Thread: thread, Message: "m_" + strings.Repeat(n, 24), Text: text, Digest: digest(text)})
}

// waits says whose Needs you has a line.
func (w *world) waits(thread string, people ...string) {
	w.t.Helper()
	require.True(w.t, testutil.Poll(func() bool { return assert.ObjectsAreEqual(people, w.invites.open(thread)) }, syncWait), "%v wait and not %v", w.invites.open(thread), people)
}

type fakeInvites struct {
	mu    sync.Mutex
	state map[Invite]string
}

func (f *fakeInvites) Put(_ context.Context, i Invite) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.state[i] == "" {
		f.state[i] = "open"
	}
	return nil
}

func (f *fakeInvites) End(_ context.Context, i Invite, hide bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if hide {
		f.state[i] = "hidden"
	} else if f.state[i] == "open" {
		f.state[i] = "ended"
	}
	return nil
}

func (f *fakeInvites) Moved(context.Context, string) {}

func (f *fakeInvites) open(thread string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []string
	for _, person := range []string{"dana", "sam"} {
		for i, state := range f.state {
			if i.Thread == thread && i.Person == person && state == "open" {
				out = append(out, person)
			}
		}
	}
	return out
}

func (f *fakeInvites) of(person string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i, state := range f.state {
		if i.Person == person {
			return state
		}
	}
	return ""
}

type fakePeople struct {
	mu   sync.Mutex
	list []contract.Member
}

func (f *fakePeople) set(ids ...string) {
	for _, id := range ids {
		f.join(id, 1)
	}
}

func (f *fakePeople) join(id string, joined int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := contract.Member{Person: contract.Person{ID: id, Handle: id}, Joined: joined}
	for i := range f.list {
		if f.list[i].ID == id {
			f.list[i] = m
			return
		}
	}
	f.list = append(f.list, m)
}

func (f *fakePeople) Fresh(string) ([]contract.Member, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]contract.Member{}, f.list...), nil
}

func (f *fakePeople) Read(context.Context, string) ([]contract.Member, error) { return f.Fresh("") }
