package eventlog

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
	l := New(path)
	l.Write(Envelope{Kind: KindTurnEnd})
	l.Close()

	var kinds []string
	require.NoError(t, l.Replay(func(e Envelope) { kinds = append(kinds, e.Kind) }))

	assert.Equal(t, []string{KindNew, KindTurnEnd}, kinds)
}

func TestLogDropsOldestLinesPastTheLimit(t *testing.T) {
	t.Parallel()
	l := New(filepath.Join(t.TempDir(), "s.jsonl"))
	l.WriteFault = func() error { return syscall.ENOSPC }
	big := json.RawMessage(`"` + strings.Repeat("x", behindLimit/2) + `"`)
	for range 3 {
		l.Write(Envelope{Kind: KindPrompt, Payload: big})
	}

	assert.Len(t, l.behind, 1)
	assert.Equal(t, 2, l.behindDrops)
}
