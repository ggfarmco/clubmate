package diagnostics_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/diagnostics"
)

func TestCrashReportsPicksRecentClubmateReports(t *testing.T) {
	now := time.Now()
	user, system := t.TempDir(), t.TempDir()
	write := func(dir, name, body string, age time.Duration) {
		t.Helper()
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, []byte(body), 0o600))
		require.NoError(t, os.Chtimes(p, now.Add(-age), now.Add(-age)))
	}
	for i := range diagnostics.CrashMax {
		write(user, fmt.Sprintf("Clubmate-2026-12-18-13%02d00.ips", i), `{"app_name":"Clubmate"}`, time.Duration(i+1)*time.Minute)
	}
	write(user, "Clubmate-2026-12-18-120000.ips", `{"app_name":"Clubmate"}`, 2*time.Hour)
	write(system, "JetsamEvent-2026-12-18-130500.ips", `{"bug_type":"298"}`+"\n"+`{"processes":[{"name":"Safari"},{"name":"Clubmate","reason":"per-process-limit"}]}`, 30*time.Second)
	write(system, "JetsamEvent-2026-12-18-130400.ips", `{"bug_type":"298"}`+"\n"+`{"processes":[{"name":"Clubmate"},{"name":"Safari","reason":"per-process-limit"}]}`, 20*time.Second)
	write(user, "Telegram-2026-12-18-130000.ips", `{"app_name":"Telegram"}`, time.Minute)
	write(user, "lc-2026-12-18-130000.ips", "{\"app_name\":\"lc\"}\n{\"args\":\"/Users/x/clubmate/build\"}", time.Minute)
	write(system, "voice_2026-12-18-130000_Mac.diag", "Command:         voice\nPath:            /Applications/Clubmate.app/Contents/Resources/bin/plugins/voice\n", 50*time.Second)
	write(user, "Clubmate-2026-12-16-130000.ips", `{"app_name":"Clubmate"}`, 48*time.Hour)
	write(system, "agents.test_2026-12-18-130000_Mac.diag", "/Users/x/clubmate/agents.test", time.Minute)
	write(user, "Clubmate-notes.txt", "clubmate", time.Minute)
	require.NoError(t, os.Symlink(filepath.Join(user, "Telegram-2026-12-18-130000.ips"), filepath.Join(user, "Clubmate-2026-12-18-130600.ips")))

	entries := diagnostics.CrashReports([]string{user, system, filepath.Join(user, "Retired")}, now)

	var names []string
	for _, e := range entries {
		names = append(names, e.Name)
	}
	assert.Equal(t, []string{
		"crashes/JetsamEvent-2026-12-18-130500.ips",
		"crashes/voice_2026-12-18-130000_Mac.diag",
		"crashes/Clubmate-2026-12-18-130000.ips",
		"crashes/Clubmate-2026-12-18-130100.ips",
		"crashes/Clubmate-2026-12-18-130200.ips",
	}, names)
	assert.Contains(t, string(entries[0].Data), "per-process-limit")
}
