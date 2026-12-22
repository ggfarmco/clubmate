package main

import (
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestLogKeepsFailedLinesAndWritesThemInOrderAfterRecovery(t *testing.T) {
	t.Parallel()
	s := newSession(record{ID: "agt_1", Workspace: "w"}, newEventLog(filepath.Join(t.TempDir(), "s.jsonl")), true, func(string, bool) {})
	full := true
	s.log.WriteFault = func() error {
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
	s.log.Close()

	var got []string
	var seqs []int64
	require.NoError(t, s.log.Replay(func(e envelope) {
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
