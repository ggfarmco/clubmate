package main

import "golang.org/x/sys/unix"

func memoryKiB() int64 {
	var sys unix.Sysinfo_t
	if err := unix.Sysinfo(&sys); err != nil {
		logError("sysinfo", err)
		return 0
	}
	return int64(sys.Totalram) * int64(sys.Unit) / bytesPerKiB
}
