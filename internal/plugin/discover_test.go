package plugin_test

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/plugin"
)

func TestDiscoverSkipsRetiredPlugin(t *testing.T) {
	for _, id := range []string{"graphs", "editor-vscode", "lazygit"} {
		t.Run(id, func(t *testing.T) {
			root := t.TempDir()
			dir := filepath.Join(root, id)
			require.NoError(t, os.Mkdir(dir, 0o700))
			require.NoError(t, os.WriteFile(filepath.Join(dir, id), []byte("#!/bin/sh\n"), 0o700))
			writeManifest(t, dir, fmt.Sprintf(`{"id":%q,"name":"Old","version":"0.1.0","protocol":1,"command":[%q],"contributes":{"commands":[{"id":"%s.run","title":"Run"}]}}`, id, id, id))
			manifests, errs := plugin.Discover([]string{root})
			assert.Empty(t, errs)
			assert.Empty(t, manifests)
		})
	}
}
