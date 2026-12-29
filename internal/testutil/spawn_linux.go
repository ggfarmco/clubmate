package testutil

import "os/exec"

// Linux does not need the Darwin posix_spawn adapter.
func Spawn(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}
