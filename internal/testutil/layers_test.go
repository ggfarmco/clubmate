package testutil

import (
	"os/exec"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const importLines = `{{range .Imports}}{{$.ImportPath}} {{.}}{{"\n"}}{{end}}`

func TestPackagesImportOnlyLowerLayers(t *testing.T) {
	cmd := exec.Command("go", "list", "-f", importLines, "./pkg/...", "./internal/...", "./plugins/...")
	cmd.Dir = moduleRoot(t)
	out, err := cmd.Output()
	require.NoError(t, err)
	for line := range strings.Lines(string(out)) {
		from, to, ok := strings.Cut(strings.TrimSpace(line), " clubmate/")
		if !ok {
			continue
		}
		from = strings.TrimPrefix(from, "clubmate/")
		if why := climbs(from, to); why != "" {
			assert.Fail(t, from+" imports "+to+": "+why)
		}
	}
}

func climbs(from, to string) string {
	plugin, isPlugin := pluginOf(to)
	own, inPlugin := pluginOf(from)
	switch {
	case strings.HasPrefix(from, "pkg/") && !strings.HasPrefix(to, "pkg/"):
		return "pkg/ holds what every layer shares, so it imports only pkg/"
	case isPlugin && !strings.HasPrefix(from, "plugins/"):
		return "the core knows plugins only through the protocol"
	case isPlugin && plugin != "internal" && (!inPlugin || plugin != own):
		return "a plugin talks to another through plugins/internal/<id>api"
	case strings.HasPrefix(from, "plugins/internal/") && strings.HasSuffix(from, "api") && strings.HasPrefix(to, "plugins/") && !strings.HasSuffix(to, "api"):
		return "an api package holds payloads, not behaviour"
	}
	return ""
}

func pluginOf(path string) (string, bool) {
	rest, ok := strings.CutPrefix(path, "plugins/")
	if !ok {
		return "", false
	}
	id, _, _ := strings.Cut(rest, "/")
	return id, true
}
