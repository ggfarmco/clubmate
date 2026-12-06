package macui_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestOfferCardRunsOnReturn(t *testing.T) {
	in := start(t, "macui-offer", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	in.focusPlugin("agents", "agents.sidebar")
	before := in.sessions()
	in.cm("command", "run", "agents.new", "prompt=Hello")
	sid := in.added(before).ID
	in.eventually("the turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == sid {
				return s.Status == "done"
			}
		}
		return false
	})
	args, err := json.Marshal(map[string]any{"session": sid, "tool": "git_worktree_switch", "label": "Open the scratch screen of side", "detail": "another worktree · starts its nvim", "args": map[string]string{"root": side}})
	if err != nil {
		t.Fatal(err)
	}
	in.cm("command", "run", "agents.offer", "--args", string(args))
	card := sid + "/offer/of-1"
	in.eventually("the card and the row mark show", func() bool {
		w := in.snapshot().main()
		return w.has(card+"/take") && w.has(sid+"/offer")
	})
	in.pointer("click", sid+"/composer/0")
	in.focusIn(sid)
	in.stepOut("opt+cmd+up")
	in.key("k")
	in.eventually("the bar is on the card above the phone hint", in.barOn(card))

	in.key("return")

	in.eventually("↩ opens the scratch screen of the worktree", func() bool {
		return strings.Contains(in.cm("--json", "bus", "read", "ui.screen", "--limit", "1000"), `"scratchRoot":"`+side+`"`)
	})
	in.eventually("the card is a used record and the mark is gone", func() bool {
		w := in.snapshot().main()
		return !w.has(card+"/take") && !w.has(sid+"/offer")
	})
}

func TestOfferCardsShowInTheScratchScreenAndTheSplit(t *testing.T) {
	in := start(t, "macui-offer-views", "")
	side := in.worktree(in.repo, "side", "2026-11-03T10:00:00")
	file := filepath.Join(side, "notes.txt")
	require.NoError(t, os.WriteFile(file, []byte("offered line\n"), 0o600))
	sid := in.sessionIn("prompt=Hello", "worktree="+side)
	in.eventually("the turn ends", func() bool {
		for _, s := range in.sessions() {
			if s.ID == sid {
				return s.Status == "done"
			}
		}
		return false
	})
	offer := func(n int, tool, label string, args map[string]any) {
		payload, err := json.Marshal(map[string]any{"session": sid, "tool": tool, "label": label, "args": args})
		require.NoError(t, err)
		in.cm("command", "run", "agents.offer", "--args", string(payload))
		take := fmt.Sprintf("%s/offer/of-%d/take", sid, n)
		in.eventually("the card shows", func() bool { return in.snapshot().main().has(take) })
		in.pointer("click", take)
	}

	offer(1, "editor_open", "Open notes.txt", map[string]any{"root": side, "path": file, "exists": true})

	in.eventually("the scratch screen shows the worktree's nvim beside the offering session's chat", func() bool {
		w := in.snapshot().main()
		return w.label("switch", "scratch") != nil && w.has("editor-nvim.main/surface") && w.hasPrefix(sid+"/composer")
	})
	var nvims []struct {
		Root    string `json:"root"`
		Session string `json:"session"`
	}
	in.json(&nvims, "command", "run", "editor-nvim.instances")
	require.Len(t, nvims, 1)
	assert.Equal(t, side, nvims[0].Root)
	in.key("cmd+j")
	in.eventually("the main screen shows the session", func() bool { return in.snapshot().main().label("switch", "main") != nil })
	before := in.terminalList()
	in.cm("command", "run", "terminals.new", "root="+side)
	made := in.terminalAdded(before)
	offer(2, "terminal_new", "Show the terminal", map[string]any{"root": side, "terminal": made.ID})

	in.eventually("the not selected terminal shows in the split with the keys", func() bool {
		return in.snapshot().main().label("switch", "main") != nil && in.splitHolds("terminal:"+made.ID) && in.terminalHasKeys(made.Session)
	})
}
