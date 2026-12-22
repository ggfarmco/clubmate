package turntimes_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/agents/internal/turntimes"
)

var commandLines = map[string]string{
	`cd x && cat a; go test ./...`:               "go test",
	`FOO=1 timeout 5 git push origin main`:       "git push",
	`sh -c 'rg a b'`:                             "rg",
	`bash -lc "cd /x && make app"`:               "make",
	`zsh build.sh`:                               "script",
	`./run.sh --secret`:                          "script",
	`$CH --x`:                                    "other",
	``:                                           "other",
	`git -C /a/b status`:                         "git",
	`git -C /a/b push`:                           "git push",
	`cd /a && ls | head`:                         "ls",
	`for i in 1 2; do echo $i; done`:             "shell loop",
	`for i in 1 2; do go test ./$i; done`:        "go test",
	`find . -name x | xargs -n 1 rg y`:           "find",
	`sudo -u bob env A=1 swift build`:            "swift",
	`if make lint; then echo ok; fi`:             "make",
	`echo done`:                                  "echo",
	`cd /private/tmp`:                            "cd",
	`TOKEN=abc my-tool`:                          "other",
	`"/Applications/Google Chrome" --headless x`: "chrome",
}

func TestCommandName(t *testing.T) {
	t.Parallel()
	for line, want := range commandLines {
		assert.Equal(t, want, turntimes.CommandName(line), line)
	}
}

func TestEveryNameIsFromTheList(t *testing.T) {
	t.Parallel()
	known := turntimes.CommandNames()
	hostile := []string{`secret-token-123`, `/Users/a/b`, "`x`", `git $(cat /etc/passwd)`, `go /tmp/x`, `git push-secret`, `"unfinished`, "cat <<EOF\nmy secret\nEOF"}
	for line := range commandLines {
		hostile = append(hostile, line)
	}
	for _, line := range hostile {
		assert.Contains(t, known, turntimes.CommandName(line), line)
	}
}

func TestToolName(t *testing.T) {
	t.Parallel()
	cases := []struct{ meta, name, kind, want string }{
		{"Read", "x", "read", "Read"},
		{"", "view_image", "read", "view_image"},
		{"", "", "think", "think"},
		{"mcp__clubmate__git_test", "", "", "git_test"},
		{"mcp__other__do", "", "", "mcp__other__do"},
		{"", "/Users/a/b c", "", "other"},
		{"", "", "", "other"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, turntimes.ToolName(c.meta, c.name, c.kind))
	}
}
