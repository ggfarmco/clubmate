package proc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// ScopeEmpty checks the entire cgroup v2 subtree, including nested groups.
// Missing or unreadable events alone do not prove that the group is gone.
func ScopeEmpty(scope string) bool {
	data, err := os.ReadFile(filepath.Join(scope, "cgroup.events"))
	if errors.Is(err, os.ErrNotExist) {
		_, err = os.Stat(scope)
		return errors.Is(err, os.ErrNotExist)
	}
	if err != nil {
		return false
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "populated ") {
			return line == "populated 0"
		}
	}
	return false
}
