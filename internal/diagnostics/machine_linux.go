package diagnostics

import (
	"os"
	"strings"
)

func osVersion() string {
	release, _ := os.ReadFile("/proc/sys/kernel/osrelease")
	return strings.TrimSpace(string(release))
}
