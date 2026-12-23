package main

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestScrubForms(t *testing.T) {
	key := "-----BEGIN OPENSSH PRIVATE KEY-----\nabc\n-----END OPENSSH PRIVATE KEY-----"
	image := "data:image/png;base64,AAAA/tmp/AKIAIOSFODNN7EXAMPLE/Users/x"
	s := newScrubber("/Users/me", "/Users/me/dev/app", []string{"/Users/me/dev/notes"}).withBranches([]string{"odd/deep/name"})
	tests := []struct{ in, want string }{
		{"see /Users/me/dev/app/plugins/a.go:12, then", "see plugins/a.go:12, then"},
		{"/Users/me/dev/app", "app"},
		{"/users/me/dev/app/a.go", "a.go"},
		{"`/Users/me/dev/notes/plans/x.md`", "`…/x.md`"},
		{"[plan](/Users/me/dev/notes/plans/x.md)", "[plan](…/x.md)"},
		{"-I/Users/anna/include and /Users/anna", "-I…/include and …"},
		{"/Users/me/My\\ Folder/x.md", "…/x.md"},
		{"file:///Users/me/a/b.html", "…/b.html"},
		{"/private/tmp/claude-501/run/out.txt", "…/out.txt"},
		{"/tmp/x.log and ~/.zshrc", "…/x.log and …/.zshrc"},
		{"~/.claude/projects/-Users-nori-dev-app/a.jsonl", "…/a.jsonl"},
		{"dir -Users-nori-dev-app here", "dir … here"},
		{".worktrees/a/b.go", "b.go"},
		{".worktrees/factory/13-card/plugins/b.go", "plugins/b.go"},
		{".worktrees/odd/deep/name/b.go", "b.go"},
		{"/Users/me/dev/app/.worktrees/feat/x/a/b.go", "a/b.go"},
		{"in .worktrees/feat/x.", "in …"},
		{"https://example.com/tmp/a?b=/home/c", "https://example.com/tmp/a?b=/home/c"},
		{"a/b src/home/x.go /compact /v1/rpc", "a/b src/home/x.go /compact /v1/rpc"},
		{"key ghp_0123456789abcdefghijABCDEFGHIJ012345 end", "key ‹secret removed› end"},
		{"sk-ant-api03-ABCdef0123456789abcdef", "‹secret removed›"},
		{"sk-estimator-checks-parametrize-all", "sk-estimator-checks-parametrize-all"},
		{"AKIAIOSFODNN7EXAMPLE", "‹secret removed›"},
		{"ASIAIOSFODNN7EXAMPLE", "‹secret removed›"},
		{"sk_" + "live_0123456789abcdefABCDEF01", "‹secret removed›"},
		{"npm_0123456789abcdefghijABCDEFGHIJ012345", "‹secret removed›"},
		{"postgres://shop:hunter2@db.example.com/shop", "postgres://shop:‹secret removed›@db.example.com/shop"},
		{"postgres://shop:‹DB_PASS›@db.example.com/shop", "postgres://shop:‹DB_PASS›@db.example.com/shop"},
		{"https://boards.example.com/join#q3Vt8mZr1LxYw6Kd0sNfPA now", "https://boards.example.com/join#‹secret removed› now"},
		{"clubmate://board?server=https%3A%2F%2Fboards.example.com#q3Vt8mZr1LxYw6Kd0sNfPA", "clubmate://board?server=https%3A%2F%2Fboards.example.com#‹secret removed›"},
		{"a\n" + key + "\nb", "a\n‹secret removed›\nb"},
		{"-----BEGIN RSA PRIVATE KEY-----\nMIIEpAIBAAKCAQEA0123456789\nabcdefghijabcdefghij0123 cut", "‹secret removed› cut"},
		{"a file with -----BEGIN RSA PRIVATE KEY----- in it stays", "a file with -----BEGIN RSA PRIVATE KEY----- in it stays"},
		{"<img src=\"" + image + "\"> /Users/me/x", "<img src=\"" + image + "\"> …/x"},
	}
	for _, tt := range tests {
		assert.Equal(t, tt.want, s.text(tt.in), tt.in)
	}
	assert.NotContains(t, strings.ToLower(s.text("x=/USERS/ME/a \"/Users/me\"")), "/users")
}
