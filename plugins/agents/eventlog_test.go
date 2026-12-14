package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogAppendAfterTornLine(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	require.NoError(t, os.WriteFile(path, []byte(`{"kind":"session/new"}`+"\n"+`{"kind":"tor`), 0o600))
	l := newEventLog(path)
	l.write(envelope{Kind: kindTurnEnd})
	l.close()

	var kinds []string
	require.NoError(t, l.replay(func(e envelope) { kinds = append(kinds, e.Kind) }))

	assert.Equal(t, []string{kindNew, kindTurnEnd}, kinds)
}

func TestLogKeepsFailedLinesAndWritesThemInOrderAfterRecovery(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1", Workspace: "w"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	full := true
	s.log.writeFault = func() error {
		if full {
			return syscall.ENOSPC
		}
		return nil
	}
	record := func(n int) {
		s.mu.Lock()
		s.recordLocked(actorUser, kindPrompt, map[string]int{"n": n})
		s.mu.Unlock()
	}

	record(1)
	record(2)
	record(3)
	full = false
	record(4)
	s.log.close()

	var got []string
	var seqs []int64
	require.NoError(t, s.log.replay(func(e envelope) {
		got = append(got, e.Kind+string(e.Payload))
		seqs = append(seqs, e.Seq)
	}))
	notices := 0
	for _, e := range got {
		if strings.Contains(e, logBehindTitle) {
			notices++
		}
	}
	assert.Equal(t, 1, notices)
	var prompts []string
	for _, e := range got {
		if strings.HasPrefix(e, kindPrompt) {
			prompts = append(prompts, e)
		}
	}
	assert.Equal(t, []string{kindPrompt + `{"n":1}`, kindPrompt + `{"n":2}`, kindPrompt + `{"n":3}`, kindPrompt + `{"n":4}`}, prompts)
	assert.IsIncreasing(t, seqs)
	assert.Len(t, seqs, 5)
}

func TestLogDropsOldestLinesPastTheLimit(t *testing.T) {
	t.Parallel()
	l := newEventLog(filepath.Join(t.TempDir(), "s.jsonl"))
	l.writeFault = func() error { return syscall.ENOSPC }
	big := json.RawMessage(`"` + strings.Repeat("x", behindLimit/2) + `"`)
	for range 3 {
		l.write(envelope{Kind: kindPrompt, Payload: big})
	}

	assert.Len(t, l.behind, 1)
	assert.Equal(t, 2, l.behindDrops)
}
