package agent_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// agentName is an agent id in code, an import of an adapter, or a test that a record is of the agent from before the choice.
var agentName = regexp.MustCompile(`"(claude|codex|probe)"|\b(claude|codex|probe)\.ID\b|\bagentClaude\b|"clubmate/plugins/agents/agent/(claude|codex|probe)"|[!=]= *(agentsapi\.LegacyAgent|legacyRuntime)\b`)

// agentEnum is a command that takes only the agents of today.
var agentEnum = regexp.MustCompile(`"enum": *\[[^\]]*"(claude|codex|probe)"`)

// named are the files outside the adapters that may name an agent, with the reason. Do not add a plugin that starts agents:
// it reads agents.models, and an ability of one agent is an interface of the package agent.
var named = map[string]string{
	"plugins/internal/agentsapi/agentsapi.go":                        "LegacyAgent: a record from before the choice names no agent",
	"plugins/internal/claudecli/claudecli.go":                        "the name of the program of Claude Code on PATH",
	"plugins/hooks/events.go":                                        "the group of the hooks that the user has in the settings of Claude Code",
	"plugins/agents/agent/registry.go":                               "the agent that a Mac starts with before the user picks one",
	"plugins/agents/record.go":                                       "the storage keys of the first agent have no name in them",
	"plugins/agents/roles.go":                                        "roles from before the choice, and the check that leaves Claude alone when nobody uses it",
	"plugins/agents/rules_roles.go":                                  "roles from before the choice",
	"plugins/agents/codexroute.go":                                   "Codex has two routes, and a session keeps its own",
	"plugins/agents/text.go":                                         "short texts lend a process of Codex only when it is installed",
	"plugins/agents/install.go":                                      "the name for the files of the Claude setup below",
	"plugins/agents/setup.go":                                        "the setup check of Claude: its install and its login",
	"plugins/agents/agentwork.go":                                    "the background sign-in of Claude",
	"plugins/agents/firststart.go":                                   "the first screen offers Claude and one other agent",
	"plugins/agents/view.go":                                         "the first screen offers Claude and one other agent",
	"plugins/agents/night_session.go":                                "night work runs only on Claude: see NotAtNight of Codex",
	"plugins/agents/internal/fakeagent/main.go":                      "the fake plays both agents",
	"plugins/agents/agent/modules/modules.go":                        "the list of the adapters",
	"plugins/agents/internal/fakecodex/main.go":                      "the fake plays Codex",
	"client/ClubmateShared/Sources/ClubmateShared/UsageReport.swift": "the limits of a Mac with an old version have no provider: they are of Claude",
	"client/Companion/App/PlacesFixture.swift":                       "sample data",
	"client/Companion/App/UsageFixture.swift":                        "sample data",
}

func TestOnlyAdaptersNameAnAgent(t *testing.T) {
	root := filepath.Join("..", "..", "..")
	left := map[string]bool{}
	for path := range named {
		left[path] = true
	}
	for _, dir := range []string{"plugins", "internal", "pkg", "cmd", "client"} {
		require.NoError(t, filepath.WalkDir(filepath.Join(root, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, err := filepath.Rel(root, path)
			if err != nil {
				return err
			}
			if d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") || strings.Contains(d.Name(), "Tests") || adapter(rel) {
					return filepath.SkipDir
				}
				return nil
			}
			names := agentName
			switch {
			case d.Name() == "plugin.json":
				names = agentEnum
			case filepath.Ext(rel) != ".go" && filepath.Ext(rel) != ".swift" || strings.HasSuffix(rel, "_test.go"):
				return nil
			}
			code, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if name := names.Find(code); name != nil {
				assert.NotEmpty(t, named[rel], "%s names an agent: %s. Read agents.models, or give the adapter an ability: docs/harness.md", rel, name)
				delete(left, rel)
			}
			return nil
		}))
	}
	assert.Empty(t, left, "these files name no agent now: take them off the list")
}

func adapter(dir string) bool {
	parent, name := filepath.Split(dir)
	return parent == "plugins/agents/agent/" && name != "acpconn" && name != "npm" && name != "modules"
}
