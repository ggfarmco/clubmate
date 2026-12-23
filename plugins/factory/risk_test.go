package main

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var secretsRule = []RiskRule{{Path: "plugins/secrets/", Label: "secrets"}}

func TestRiskMatch(t *testing.T) {
	const keychain = "plugins/secrets/keychain.go"
	for _, tt := range []struct {
		pattern, file string
		want          bool
	}{
		{"plugins/secrets/", keychain, true},
		{"plugins/secrets", keychain, true},
		{keychain, keychain, true},
		{"PLUGINS/Secrets/", keychain, true},
		{"plugins/secret", "plugins/secrets/a.go", false},
		{"plugins/remote/pair*", "plugins/remote/pairing.go", true},
		{"plugins/remote/pair*", "plugins/remote/x/pair.go", false},
		{"**/migrations/", "a/b/migrations/1.sql", true},
		{"**/migrations/", "migrations/1.sql", true},
		{"docs/", "docs", false},
		{"docs", "docs", true},
		{strings.Repeat("**/", 60) + "x", strings.Repeat("a/", 200) + "y", false},
	} {
		assert.Equal(t, tt.want, riskMatch(tt.pattern, tt.file), "%s against %s", tt.pattern, tt.file)
	}
}

func TestHoldOf(t *testing.T) {
	now := rulesHash(secretsRule)
	mark := []RiskMark{{Label: "secrets", Path: "plugins/secrets/a.go"}}
	for _, tt := range []struct {
		name  string
		rules []RiskRule
		card  Card
		want  hold
	}{
		{"an empty list", nil, Card{Risk: &CardRisk{Rules: now, Marks: mark, Err: "gone"}}, hold{}},
		{"a mark wins over an error", secretsRule, Card{Risk: &CardRisk{Rules: now, Marks: mark, Err: "gone"}}, hold{Kind: holdLabel, Marks: mark}},
		{"a condition is a label", secretsRule, Card{Conditions: []string{"Secrets"}}, hold{Kind: holdLabel, Marks: []RiskMark{{Label: "secrets"}}}},
		{"an error", secretsRule, Card{Risk: &CardRisk{Rules: now, Err: "gone"}}, hold{Kind: holdUnread, Err: "gone"}},
		{"no scan", secretsRule, Card{}, hold{Kind: holdReading}},
		{"a scan of another list", secretsRule, Card{Risk: &CardRisk{Rules: "old", Marks: mark}}, hold{Kind: holdReading}},
		{"a clean scan", secretsRule, Card{Risk: &CardRisk{Rules: now}}, hold{}},
	} {
		assert.Equal(t, tt.want, holdOf(Board{Risk: tt.rules}, tt.card), tt.name)
	}
}

func TestCheckRisk(t *testing.T) {
	many := make([]RiskRule, maxRiskRules+1)
	for i := range many {
		many[i] = RiskRule{Label: strconv.Itoa(i)}
	}
	require.NoError(t, checkRisk(many[1:]))
	require.NoError(t, checkRisk([]RiskRule{{Path: "**/pair*/", Label: strings.Repeat("я", maxRiskLabel)}}))
	for name, rules := range map[string][]RiskRule{
		"51 rules":      many,
		"no label":      {{Path: "docs/"}},
		"a long label":  {{Label: strings.Repeat("x", maxRiskLabel+1)}},
		"absolute":      {{Path: "/etc", Label: "x"}},
		"above":         {{Path: "../x", Label: "x"}},
		"above, inside": {{Path: "a/../b", Label: "x"}},
		"a bad pattern": {{Path: "a/[", Label: "x"}},
	} {
		assert.ErrorContains(t, checkRisk(rules), "invalid_params: risk", name)
	}
}

func TestChangedReadsWhatTheBranchChanges(t *testing.T) {
	repo := t.TempDir()
	put := func(name, text string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o700))
		require.NoError(t, os.WriteFile(filepath.Join(repo, name), []byte(text), 0o600))
	}
	gitAt(t, repo, "init", "-q", "-b", "main")
	put("plugins/secrets/old.go", strings.Repeat("package secrets\n", 40))
	put("gone.go", "package gone\n")
	gitAt(t, repo, "add", ".")
	gitAt(t, repo, "commit", "-qm", "base")
	gitAt(t, repo, "checkout", "-qb", "factory/1-ship")
	gitAt(t, repo, "mv", "plugins/secrets/old.go", "new.go")
	gitAt(t, repo, "rm", "-q", "gone.go")
	put("docs/два слова.md", "x\n")
	gitAt(t, repo, "add", ".")
	gitAt(t, repo, "commit", "-qm", "work")
	gitAt(t, repo, "checkout", "-q", "main")
	e := newTestExecutor(t, newFakeAgentsHost())
	e.cards["fc_1"] = cardRecord{Branch: "factory/1-ship", Worktree: repo}

	tip, files, err := e.Changed(t.Context(), "fc_1")

	require.NoError(t, err)
	assert.Len(t, tip, 40)
	assert.ElementsMatch(t, []string{"plugins/secrets/old.go", "new.go", "gone.go", "docs/два слова.md"}, files)

	e.git = func(ctx context.Context, dir string, args ...string) ([]byte, error) {
		if args[0] == "diff" {
			return make([]byte, patchBytes), nil
		}
		return runGit(ctx, dir, args...)
	}
	_, _, err = e.Changed(t.Context(), "fc_1")
	require.ErrorIs(t, err, errManyFiles)

	e.cards["fc_1"] = cardRecord{Branch: "factory/1-ship", Worktree: filepath.Join(repo, "removed")}
	_, _, err = e.Changed(t.Context(), "fc_1")
	require.ErrorIs(t, err, errWorktreeGone)
}

func gitAt(t *testing.T, dir string, args ...string) {
	t.Helper()
	_, err := runGit(t.Context(), dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t"}, args...)...)
	require.NoError(t, err)
}
