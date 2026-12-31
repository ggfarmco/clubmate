package cli

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"clubmate/internal/nrev/store"
)

func TestScopeKeepsCommentsOfReviewsApart(t *testing.T) {
	db := filepath.Join(t.TempDir(), "review.db")
	run := func(args ...string) string {
		var out, errs bytes.Buffer
		require.Zero(t, Run(args, &out, &errs), errs.String())
		return out.String()
	}
	add := func(text string, more ...string) {
		run(append([]string{"add", "--db", db, "--file", "a.go", "--line-start", "1", "--type", "note", "--text", text}, more...)...)
	}
	add("of the part", "--scope", "48.1")
	add("of the worktree")

	for want, args := range map[string][]string{"of the part": {"--scope", "48.1"}, "of the worktree": {"--scope", ""}} {
		var got []store.Comment
		require.NoError(t, json.Unmarshal([]byte(run(append([]string{"list", "--db", db, "--json"}, args...)...)), &got))
		require.Len(t, got, 1)
		require.Equal(t, want, got[0].Text)
	}
}
