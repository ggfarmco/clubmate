package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	loop = `func %s(items []string) int {
	total := 0
	for _, item := range items {
		if item != "" {
			total += len(item)
		}
	}
	return total
}
`
	wire = "type %s struct {\n\tID string `json:\"id\"`\n\tTitle string `json:\"title,omitempty\"`\n\tTurn int `json:\"turn\"`\n\tAsks bool `json:\"asks\"`\n}\n"
)

func TestCopiesFailUntilTheyAreAllowedAndAnUnusedAllowanceFails(t *testing.T) {
	root := t.TempDir()
	write := func(path, text string) {
		path = filepath.Join(root, path)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(text), 0o644))
	}
	write("a/a.go", "package a\n\n"+fmt.Sprintf(loop, "sum")+fmt.Sprintf(wire, "Row"))
	write("b/b.go", "package b\n\n"+fmt.Sprintf(loop, "count")+"type Other struct {\n\tAsks bool `json:\"asks\"`\n\tTurn int `json:\"turn\"`\n\tTitle string `json:\"title\"`\n\tID string `json:\"id\"`\n}\n")
	write("b/b_test.go", "package b\n\n"+fmt.Sprintf(loop, "again"))
	write("allow.txt", "")
	allow := filepath.Join(root, "allow.txt")

	problems, err := check(root, allow)
	require.NoError(t, err)
	require.Len(t, problems, 2)
	assert.Contains(t, problems[0], "the same function body is written 2 times: a/a.go:3 sum, b/b.go:3 count")
	assert.Contains(t, problems[1], "the same wire struct is written 2 times: a/a.go:12 Row, b/b.go:12 Other")

	write("allow.txt", "a.sum b.count # why\na.Row b.Other\nc.gone d.gone\n")
	problems, err = check(root, allow)
	require.NoError(t, err)
	require.Len(t, problems, 1)
	assert.Contains(t, problems[0], `"c.gone d.gone" is not a copy any more`)
}
