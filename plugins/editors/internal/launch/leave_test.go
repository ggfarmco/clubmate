package launch

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/plugins/editors/internal/links"
)

func TestAWorktreeStaysWhileItsNeovimDoesNotSayWhatIsUnsaved(t *testing.T) {
	tree := t.TempDir()
	terminals := &oneTerminal{runs: contract.TerminalInstance{ID: "t", Session: "s", Root: tree, Editor: true, Process: "nvim"}}
	s := New(Ports{Linked: settledLinks{links.New(links.Ports{})}, Terminals: terminals})

	err := s.LeaveWorktree(t.Context(), Leave{Workspace: "w", Path: tree})

	require.EqualError(t, err, "unsaved buffers: unknown")
	assert.Empty(t, terminals.closed)
	assert.False(t, s.closed(tree), "a refused removal lets Neovim start again")
	require.NoError(t, s.LeaveWorktree(t.Context(), Leave{Workspace: "w", Path: tree, Force: true}))
	assert.Equal(t, []string{"t"}, terminals.closed)
	assert.True(t, s.closed(tree), "no Neovim starts until git has removed the folder")
}

type settledLinks struct{ *links.Service }

func (settledLinks) Unsettled(time.Time) time.Duration { return 0 }

type oneTerminal struct {
	Terminals
	runs   contract.TerminalInstance
	closed []string
}

func (*oneTerminal) On(context.Context) (bool, error) { return true, nil }

func (o *oneTerminal) Instances(context.Context, string) ([]contract.TerminalInstance, error) {
	return []contract.TerminalInstance{o.runs}, nil
}

func (o *oneTerminal) Close(_ context.Context, _, id string) error {
	o.closed = append(o.closed, id)
	return nil
}
