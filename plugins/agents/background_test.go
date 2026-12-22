package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/internal/proc"
	"clubmate/plugins/agents/internal/resources"
)

func TestBackgroundWork(t *testing.T) {
	t.Parallel()
	up := time.Date(2026, 10, 31, 12, 0, 0, 0, time.UTC)
	claude := proc.Process{PID: 2, PPID: 1, Comm: "claude", StartTime: up}
	mcp := []proc.Process{
		claude,
		{PID: 3, PPID: 2, Comm: "npm exec chrome-devtools-mcp@latest", StartTime: up.Add(time.Second)},
		{PID: 4, PPID: 3, Comm: "chrome-devtools-mcp", StartTime: up.Add(2 * time.Second)},
	}
	helper := append(mcp[:3:3],
		proc.Process{PID: 7, PPID: 2, Comm: "sh", StartTime: up.Add(time.Hour)},
		proc.Process{PID: 8, PPID: 7, Comm: "git", StartTime: up.Add(time.Hour)},
		proc.Process{PID: 9, PPID: 7, Comm: "sh", StartTime: up.Add(time.Hour)},
	)
	tests := []struct {
		name  string
		procs []proc.Process
		want  bool
	}{
		{"mcp servers at startup", mcp, false},
		{"git fsmonitor daemon claude started", helper, false},
		{"shell", append(mcp[:1:1], proc.Process{PID: 5, PPID: 2, Comm: "zsh", StartTime: up.Add(time.Second)}), true},
		{"late descendant", append(mcp[:3:3], proc.Process{PID: 6, PPID: 4, Comm: "Google Chrome", StartTime: up.Add(time.Hour)}), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, backgroundWork(1, tt.procs, fsmonitorArgs))
		})
	}
}

func TestSessionBackground(t *testing.T) {
	t.Parallel()
	up := time.Date(2026, 11, 2, 12, 0, 0, 0, time.UTC)
	procs := []proc.Process{
		{PID: 2, PPID: 1, Comm: "claude", StartTime: up},
		{PID: 3, PPID: 1, Comm: "claude", StartTime: up},
		{PID: 4, PPID: 3, Comm: "zsh", StartTime: up.Add(time.Hour)},
		{PID: 5, PPID: 2, Comm: "chrome-devtools-mcp", StartTime: up},
		{PID: 6, PPID: 5, Comm: "Google Chrome", StartTime: up.Add(time.Hour)},
		{PID: 7, PPID: 2, Comm: "sh", StartTime: up.Add(time.Hour)},
		{PID: 8, PPID: 7, Comm: "git", StartTime: up.Add(time.Hour)},
	}
	args := func(pid int) []string {
		if pid == 2 {
			return []string{"claude", "--resume=a"}
		}
		if pid == 3 {
			return []string{"claude", "--session-id=b"}
		}
		return fsmonitorArgs(pid)
	}
	tests := []struct {
		name         string
		agentID      string
		alone        bool
		alive, known bool
	}{
		{"own claude with a late non-shell descendant and its git fsmonitor daemon", "a", false, false, true},
		{"own claude runs a shell", "b", false, true, true},
		{"unknown session among others", "c", false, false, false},
		{"unknown session alone", "c", true, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			alive, known := sessionBackground(1, tt.agentID, tt.alone, procs, args)
			assert.Equal(t, []bool{tt.alive, tt.known}, []bool{alive, known})
		})
	}
}

func fsmonitorArgs(pid int) []string {
	run := []string{"/usr/bin/git", "-c", "core.quotePath=false", "fsmonitor--daemon", "run"}
	switch pid {
	case 7, 9:
		return append([]string{"/bin/sh", "-c", `exec 3<&0; "$@" & watcher=$!; (read -r _ <&3; kill 0) & stopper=$!; wait $watcher; kill $stopper`, "sh"}, run...)
	case 8:
		return run
	}
	return nil
}

func TestHolderShellFindsAClippedCommand(t *testing.T) {
	t.Parallel()
	command := `cd /work/repository/backend/service/test && TZ=UTC go test ./... -count=1 2>&1 | grep -E "^(--- FAIL|FAIL|ok|panic)|Error:" | head; cd ../src && go test ./...`
	argv := map[int][]string{2: {"/bin/zsh", "-c", "-l", "source snap.sh && eval '" + command + "' < /dev/null && pwd -P"}}
	h := resources.Holder{Command: clipRunes(oneLine(command), slotCommandRunes)}

	pid, ok := holderShell(1, h, []proc.Process{{PID: 2, PPID: 1, Comm: "zsh"}}, map[int]bool{}, func(pid int) []string { return argv[pid] })

	assert.Equal(t, []any{2, true}, []any{pid, ok})
}
