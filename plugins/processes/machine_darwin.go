package main

import (
	"golang.org/x/sys/unix"
)

func memoryKiB() int64 {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		logError("hw.memsize", err)
		return 0
	}
	return int64(total / bytesPerKiB)
}
