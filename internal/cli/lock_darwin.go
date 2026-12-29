package cli

import (
	"os"
	"syscall"
)

func lockSecretRun(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR|syscall.O_EXLOCK|syscall.O_NONBLOCK, 0600)
}

func useLoginRuntime() {}
