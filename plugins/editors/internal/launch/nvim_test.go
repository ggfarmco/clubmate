package launch

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/contract"
)

func TestSecondNeovimNeverStartsWhereOneRuns(t *testing.T) {
	ours := contract.TerminalInstance{ID: "ours", Session: "ours", Root: "/w", Editor: true, Process: "nvim -- a.go"}
	waits := contract.TerminalInstance{ID: "ours", Session: "ours", Root: "/w", Editor: true}
	ended := contract.TerminalInstance{ID: "ours", Session: "ours", Root: "/w", Editor: true, Exited: true}
	other := contract.TerminalInstance{ID: "other", Session: "other", Root: "/x", Editor: true, Process: "nvim"}
	typed := contract.TerminalInstance{ID: "typed", Session: "typed", Root: "/x", Process: "nvim --clean"}
	shell := contract.TerminalInstance{ID: "shell", Session: "shell", Root: "/w", Process: "make nvim"}
	for name, c := range map[string]struct {
		terminals []contract.TerminalInstance
		linked    string
		looked    string
		unsettled time.Duration
		want      nvimMove
	}{
		"nothing runs":                              {want: nvimStart},
		"its Neovim is not connected yet":           {terminals: []contract.TerminalInstance{ours}, want: nvimAwait},
		"its terminal has no program yet":           {terminals: []contract.TerminalInstance{waits}, want: nvimLook},
		"its terminal still has none":               {terminals: []contract.TerminalInstance{waits}, looked: "ours", want: nvimReplace},
		"its terminal has exited":                   {terminals: []contract.TerminalInstance{ended}, want: nvimStart},
		"one of another worktree":                   {terminals: []contract.TerminalInstance{other, shell}, want: nvimStart},
		"a typed one after a restart":               {terminals: []contract.TerminalInstance{typed}, unsettled: time.Second, want: nvimSettle},
		"a typed one that is connected":             {terminals: []contract.TerminalInstance{typed}, linked: "typed", unsettled: time.Second, want: nvimStart},
		"a typed one that never connects":           {terminals: []contract.TerminalInstance{typed}, want: nvimStart},
		"its own is asked before a typed one waits": {terminals: []contract.TerminalInstance{typed, ours}, unsettled: time.Second, want: nvimAwait},
	} {
		t.Run(name, func(t *testing.T) {
			got, _ := decideNvim(nvimScene{
				terminals: c.terminals, looked: c.looked, unsettled: c.unsettled,
				here: func(root string) bool { return root == "/w" }, linked: func(id string) bool { return id == c.linked },
			})
			assert.Equal(t, c.want, got)
		})
	}
}
