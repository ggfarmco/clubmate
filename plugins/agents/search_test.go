package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/plugins/agents/internal/eventlog"
)

func searchApp(t *testing.T, recs ...record) *app {
	t.Helper()
	a := &app{stateDir: t.TempDir(), registry: registry{sessions: map[string]*session{}}}
	a.wire()
	require.NoError(t, os.MkdirAll(filepath.Join(a.stateDir, eventlog.SessionsDir), 0o700))
	for _, rec := range recs {
		a.sessions[rec.ID] = newSession(rec, newEventLog(logPath(a.stateDir, rec.ID)), false, func(string, bool) {})
	}
	return a
}

func logLine(t *testing.T, kind string, turn int, payload any) string {
	t.Helper()
	raw, err := json.Marshal(payload)
	require.NoError(t, err)
	line, err := json.Marshal(envelope{Kind: kind, Turn: turn, Payload: raw})
	require.NoError(t, err)
	return string(line) + "\n"
}

func appendLog(t *testing.T, a *app, id string, lines ...string) {
	t.Helper()
	f, err := os.OpenFile(logPath(a.stateDir, id), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	require.NoError(t, err)
	defer f.Close()
	_, err = f.WriteString(strings.Join(lines, ""))
	require.NoError(t, err)
}
