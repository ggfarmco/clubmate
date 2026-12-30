package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	mapFile     = "plugins/agents/MODULES.md"
	allowList   = "tools/archlint/allow.txt"
	ceilingList = "tools/archlint/ceiling.txt"
	mapHead     = "# Modules\n\n## Modules\n\n| Module | Owns | Sections | Packages | Files |\n|---|---|---|---|---|\n"
	sessionsRow = "| `sessions` | Which sessions exist | core | - | main.go, session.go |\n"
	turnsRow    = "| `turns` | The queue | turnQueue | turns | queue.go |\n"
	wiring      = "package main\n\nimport \"clubmate/plugins/agents/internal/turns\"\n\ntype app struct {\n\tturns *turns.Queue\n}\n\nfunc main() {}\n\nfunc (a *app) one() {}\n"
	sessionFile = "package main\n\ntype session struct {\n\trec record\n\twaitState\n}\n\ntype record struct {\n\tcoreSection\n\tturnQueueSection\n}\n\ntype coreSection struct {\n\tTitle string\n}\n"
	queueFile   = "package main\n\ntype turnQueueSection struct {\n\tQueue []string\n}\n\ntype waitState struct {\n\twaits int\n}\n\nfunc (s *session) push(text string) {\n\ts.rec.Queue = append(s.rec.Queue, text)\n}\n"
)

type repo struct {
	t   *testing.T
	dir string
}

func newRepo(t *testing.T) repo {
	t.Helper()
	r := repo{t: t, dir: t.TempDir()}
	r.git("init", "-q")
	r.write(mapFile, mapHead+sessionsRow+turnsRow)
	r.write("plugins/agents/main.go", wiring)
	r.write("plugins/agents/session.go", sessionFile)
	r.write("plugins/agents/queue.go", queueFile)
	r.write("plugins/agents/internal/turns/turns.go", "package turns\n\ntype Queue struct{}\n")
	r.write(allowList, "")
	r.write(ceilingList, "plugins/agents 3\n")
	r.commit()
	return r
}

func (r repo) git(args ...string) {
	r.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", r.dir, "-c", "user.name=a", "-c", "user.email=a@example.com", "-c", "commit.gpgsign=false", "-c", "core.hooksPath=/dev/null"}, args...)...)
	out, err := cmd.CombinedOutput()
	require.NoError(r.t, err, string(out))
}

func (r repo) commit() {
	r.t.Helper()
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "base")
}

func (r repo) write(path, text string) {
	r.t.Helper()
	path = filepath.Join(r.dir, path)
	require.NoError(r.t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(r.t, os.WriteFile(path, []byte(text), 0o644))
}

func (r repo) replace(path, old, text string) {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join(r.dir, path))
	require.NoError(r.t, err)
	require.Contains(r.t, string(raw), old)
	r.write(path, strings.Replace(string(raw), old, text, 1))
}

func (r repo) lint(args ...string) (problems []string, printed string) {
	r.t.Helper()
	var stdout, stderr bytes.Buffer
	code := run(r.t.Context(), r.dir, append([]string{"-git", filepath.Join(r.dir, ".git"), "-base", "HEAD"}, args...), &stdout, &stderr)
	require.Less(r.t, code, 2, stderr.String())
	for line := range strings.Lines(stderr.String()) {
		problems = append(problems, strings.TrimSuffix(line, "\n"))
	}
	assert.Equal(r.t, len(problems) > 0, code == 1)
	return problems, stdout.String()
}

func (r repo) passes() {
	r.t.Helper()
	problems, _ := r.lint()
	assert.Empty(r.t, problems)
}

func (r repo) fails(parts ...string) {
	r.t.Helper()
	problems, _ := r.lint()
	require.Len(r.t, problems, 1)
	for _, part := range parts {
		assert.Contains(r.t, problems[0], part)
	}
}

func TestNewStateNeedsAPlaceOnTheMap(t *testing.T) {
	r := newRepo(t)
	r.replace("plugins/agents/session.go", "waitState\n", "waitState\n\tretryAt int\n")
	r.write("plugins/agents/queue.go", queueFile+"\nfunc next(s session) int { return s.retryAt }\n")
	r.fails("plugins/agents/session.go:6: \"retryAt\" is loose in session", "section turnQueue", "internal/turns", mapFile)

	r.write("plugins/agents/session.go", sessionFile)
	r.write("plugins/agents/queue.go", strings.Replace(queueFile, "waits int\n", "waits int\n\tretryAt int\n", 1))
	r.fails("plugins/agents/queue.go:9: \"retryAt\" is loose in session")

	r.write("plugins/agents/queue.go", strings.Replace(queueFile, "Queue []string\n", "Queue []string\n\tRetryAt int\n", 1))
	r.replace("plugins/agents/main.go", "turns *turns.Queue\n", "turns *turns.Queue\n\tlater turns.Queue\n")
	r.passes()
}

func TestAWriteFromAnotherModuleFails(t *testing.T) {
	r := newRepo(t)
	write := "\nfunc (s *session) %() {\n\ts.rec.turnQueueSection.Queue[0] = \"\"\n}\n"
	r.write("plugins/agents/queue.go", queueFile+strings.Replace(write, "%", "clear", 1))
	r.passes()

	r.write("plugins/agents/queue.go", queueFile)
	r.write("plugins/agents/session.go", sessionFile+strings.Replace(write, "%", "clear", 1))
	r.fails("plugins/agents/session.go:18: ", "Queue", "section turnQueue", "module sessions", "internal/turns")
}

func TestBagFunctionsMayGrowToTheCeiling(t *testing.T) {
	r := newRepo(t)
	r.replace("plugins/agents/main.go", "func (a *app) one() {}\n", "func (a *app) one() {}\n\nfunc two(a *app) {}\n")
	r.passes()

	r.replace("plugins/agents/main.go", "func two", "func three(s *session) {}\n\nfunc two")
	problems, _ := r.lint()
	require.Len(t, problems, 2)
	assert.Contains(t, problems[0], "plugins/agents/main.go:13: three takes *app or *session")
	assert.Contains(t, problems[0], "4, the ceiling is 3")

	r.commit()
	r.replace("plugins/agents/main.go", "func two(a *app)", "func four(a *app)")
	r.passes()

	r.write(ceilingList, "plugins/agents 4\n")
	r.fails(ceilingList, "may only go down")
}

func TestAComplexFunctionNeedsAReason(t *testing.T) {
	const file, list = "internal/core/core.go", "tools/archlint/complexity.txt"
	// deep has the complexity 1+2+…+levels.
	deep := func(name string, levels int) string {
		return "func " + name + "(a bool) {\n" + strings.Repeat("if a {\n", levels) + strings.Repeat("}\n", levels) + "}\n"
	}
	r := newRepo(t)
	r.write(file, "package core\n\n"+deep("old", 9))
	r.commit()
	r.passes()

	r.write(file, "package core\n\n"+deep("old", 9)+"\n//gocognit:ignore\n"+deep("fresh", 7))
	r.fails(file, "internal/core fresh has complexity 28, 0 in the base")
	r.write(list, "internal/core fresh 28 reason # a table would hide the order\n")
	r.passes()

	r.write(file, "package core\n\n"+deep("old", 10))
	r.write(list, "internal/core old 55 dispatcher # one case for each kind\n")
	r.fails(file, "old has complexity 55, 45 in the base", "yes: who, where")
	r.write(list, "internal/core old 55 dispatcher # one case for each kind; yes: the user, card 1\n")
	r.passes()

	r.write(list, "internal/core old 55 debt # stood before\n")
	r.passes()
	r.commit()
	r.write(file, "package core\n\n"+deep("old", 11))
	r.fails(file, "old has complexity 66, 55 in the base")
	r.write(list, "internal/core old 66 debt # stood before\n")
	r.fails(list, "was 55 and may only go down")

	r.write(list, "internal/core old 55 debt # stood before\n")
	r.write(file, "package core\n\n"+deep("old", 7))
	_, printed := r.lint()
	assert.Contains(t, printed, "internal/core old has complexity 28 now")
	r.commit()
	r.write(file, "package core\n\n"+deep("old", 8))
	r.write(list, "internal/core old 36 debt # stood before\n")
	r.fails(file, "old has complexity 36, 28 in the base")
}

func TestOnlyAdaptersImportTheProtocol(t *testing.T) {
	r := newRepo(t)
	const text = "package x\n\nimport _ \"clubmate/plugins/agents/acp\"\n"
	r.write("plugins/agents/agent/codex/codex.go", text)
	r.passes()
	r.write("plugins/agents/turn_test.go", strings.Replace(text, "package x", "package main", 1))
	problems, _ := r.lint()
	require.Len(t, problems, 1)
	assert.Contains(t, problems[0], "plugins/agents/turn_test.go:3: imports plugins/agents/acp.")
}
