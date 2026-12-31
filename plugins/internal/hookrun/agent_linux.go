package hookrun

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
	"time"

	"clubmate/internal/proc"
)

// AgentRoot returns the folder of the agents' groups, ready for a launch.
func AgentRoot() (string, error) {
	root, err := proc.AgentDirectory()
	if err != nil {
		return "", err
	}
	return root, os.MkdirAll(root, 0700)
}

// StartAgent uses CLONE_INTO_CGROUP. There is no interval in which the child
// can connect to the core as an outside process, even if registration fails.
func StartAgent(cmd *exec.Cmd) (func(), error) {
	root, err := AgentRoot()
	if err != nil {
		return nil, err
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	dir, err := os.MkdirTemp(root, "launch-")
	if err != nil {
		return nil, err
	}
	fd, err := os.Open(dir)
	if err == nil {
		cmd.SysProcAttr.UseCgroupFD = true
		cmd.SysProcAttr.CgroupFD = int(fd.Fd())
		err = cmd.Start()
		fd.Close()
	}
	if err != nil {
		os.Remove(dir)
		return nil, err
	}
	return func() {
		// rmdir is atomic and refuses a group with surviving descendants.
		for delay := time.Second; errors.Is(os.Remove(dir), syscall.EBUSY); delay = min(2*delay, time.Minute) {
			time.Sleep(delay)
		}
	}, nil
}
