package reviews

import (
	"context"
	"errors"
	"os/exec"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/editors/internal/launch"
	"clubmate/plugins/editors/internal/links"
	"clubmate/plugins/internal/editorapi"
)

type moving struct {
	*world
	Tools
	s      *Service
	review contract.EditorReview
	shows  string
	late   bool
	fails  bool
	calls  []string
}

var (
	oldNvim = links.Link{Instance: "old", Workspace: "one", Session: "s_1", Editor: contract.EditorInfo{Name: "Neovim"}, Capabilities: []string{"review"}}
	ownNvim = links.Link{Instance: "own", Workspace: "one", Session: "s_2", Editor: contract.EditorInfo{Name: "Neovim"}, Capabilities: []string{"review", "unsaved"}}
)

func TestReviewMovesOutOfTheOldNeovimWithItsPeople(t *testing.T) {
	for name, tc := range map[string]moving{
		"the old one closes it first":     {},
		"the old one reports it too late": {late: true},
		"the new one does not start":      {fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			tree := t.TempDir()
			for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "a"}} {
				require.NoError(t, exec.Command("git", append([]string{"-C", tree}, args...)...).Run())
			}
			m := &tc
			m.world, m.s, m.shows = &world{kept: map[string][]byte{}, now: time.Now()}, New(), "old"
			m.review = contract.EditorReview{ID: "rv_one", State: contract.EditorReviewOpen, Worktree: tree, BaseName: "main"}
			rec := Record{ID: "rv_one", Workspace: "one", Worktree: tree, BaseName: "main", Opener: "as_1", Recipient: "as_2", Sent: 2, Card: &editorapi.ReviewCard{ID: "fc_1"}, ShownBy: "old", WasShown: true, UsedAt: time.Now()}
			require.NoError(t, m.StorageSet(t.Context(), recordPrefix+rec.ID, rec))
			m.s.Connect(Ports{Linked: m, Tools: m, Host: m, Watch: m})
			require.NoError(t, m.s.records.load(t.Context()))
			m.tell(oldNvim, m.review)

			err := m.s.Show(t.Context(), Show{Workspace: "one", Who: launch.Who{User: true}, Review: editorapi.ReviewShow{ID: "rv_one"}})
			assert.Equal(t, tc.fails, err != nil)
			assert.Equal(t, "close old", m.calls[0], "the old one lets it go before another shows it")

			m.tell(oldNvim, contract.EditorReview{ID: "rv_one", State: contract.EditorReviewClosed})
			now, ok := m.s.records.at("rv_one")
			require.True(t, ok, "the review is gone")
			assert.Equal(t, []any{"as_1", "as_2", 2, "fc_1"}, []any{now.rec.Opener, now.rec.Recipient, now.rec.Sent, now.rec.Card.ID})
			if !tc.fails {
				assert.Equal(t, "own", now.rec.ShownBy)
				assert.Equal(t, shown, now.state)
			}
		})
	}
}

func (m *moving) ClientScreens(context.Context, string) ([]contract.ClientScreen, error) {
	return nil, nil
}

func (m *moving) Own(string) context.Context {
	return context.Background()
}

func (m *moving) StorageDeletePrefix(context.Context, string) error {
	return nil
}

func (m *moving) TerminalOf(context.Context, links.Link) (string, error) {
	return "", nil
}

func (m *moving) tell(link links.Link, r contract.EditorReview) {
	m.s.State(link, r)
	m.s.events.wait(func() {})
}

func (m *moving) At(instance string) (links.Link, bool) {
	return map[string]links.Link{"old": oldNvim, "own": ownNvim}[instance], instance != ""
}

func (m *moving) Serving(string, string, string) (links.Link, bool) { return links.Link{}, false }

func (m *moving) Reload(context.Context, string, string) error { return nil }

func (m *moving) Present(instance string) ([]contract.EditorReview, bool) {
	if instance != m.shows {
		return nil, true
	}
	return []contract.EditorReview{m.review}, true
}

func (m *moving) Call(_ context.Context, link links.Link, method string, _, _ any) error {
	switch method {
	case contract.EditorReviewClose:
		m.calls = append(m.calls, "close "+link.Instance)
		if !m.late {
			m.tell(link, contract.EditorReview{ID: m.review.ID, State: contract.EditorReviewClosed})
		}
	case contract.EditorReviewShow:
		m.calls, m.shows = append(m.calls, "show "+link.Instance), link.Instance
	}
	return nil
}

func (m *moving) State(context.Context) (editorapi.State, error) {
	return editorapi.NeovimState(), nil
}

func (m *moving) Nvim(context.Context, string, string, bool) (links.Link, error) {
	m.tell(oldNvim, m.review)
	if m.fails {
		return links.Link{}, errors.New("it did not start")
	}
	return ownNvim, nil
}

func (m *moving) Reveal(context.Context, links.Link) error { return nil }

func (m *moving) Publish(context.Context, string, any) (pluginsdk.Event, error) {
	return pluginsdk.Event{}, nil
}

func (m *moving) RunCommand(context.Context, string, string, any, any) error { return nil }

func (m *moving) Follow(context.Context, string) error { return nil }

func (m *moving) Drop(context.Context, string) error { return nil }
