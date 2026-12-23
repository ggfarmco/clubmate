package main

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestServerLinksNoPlugin(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	require.NoError(t, err)
	deps := strings.Fields(string(out))
	require.Contains(t, deps, "clubmate/pkg/boardwire")
	assert.Empty(t, slices.DeleteFunc(deps, func(p string) bool {
		return !strings.HasPrefix(p, "clubmate/plugins/") && (!strings.HasPrefix(p, "clubmate/internal/") || p == "clubmate/internal/boardserver")
	}))
}
