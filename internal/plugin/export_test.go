package plugin

import (
	"syscall"
	"testing"
)

var (
	CallConn  = callConn
	KillGroup = killGroup
)

func SetKillpg(t *testing.T, f func(int, syscall.Signal) error) {
	old := killpg
	killpg = f
	t.Cleanup(func() { killpg = old })
}
