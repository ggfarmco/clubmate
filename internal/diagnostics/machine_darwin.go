package diagnostics

import (
	"golang.org/x/sys/unix"
)

func osVersion() string { v, _ := unix.Sysctl("kern.osproductversion"); return v }
