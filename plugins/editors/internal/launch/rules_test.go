package launch

import (
	"cmp"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/editors/internal/links"
)

type fakeNeovim struct{ Hosted }

func (fakeNeovim) On(context.Context) (bool, error) { return true, nil }

type fakeMac struct {
	Store
	Workspaces
	Programs
	choice Choice
	linked string
	opened []string
}

func (*fakeMac) Locate(context.Context, string, string) (string, error) { return "/w", nil }

func (f *fakeMac) StorageGet(_ context.Context, key string, out any) (bool, error) {
	if key != choicePrefix+ForFiles {
		return false, nil
	}
	raw, err := json.Marshal(f.choice)
	return true, cmp.Or(err, json.Unmarshal(raw, out))
}

func (f *fakeMac) Find(name string) (string, bool) { return name, true }

func (f *fakeMac) App(bundle string) (string, bool) { return "/Applications/" + bundle, true }

func (f *fakeMac) Start(_ context.Context, r Run) (Ended, error) {
	f.opened = append(f.opened, "program "+filepath.Base(r.Argv[0]))
	return Ended{}, nil
}

type fakeLinks struct{ *fakeMac }

func (f fakeLinks) Find(_, _, name string) (links.Link, bool) {
	return links.Link{}, name == "" || name == f.linked
}

func (f fakeLinks) Call(context.Context, links.Link, string, any, any) error {
	f.opened = append(f.opened, "link "+f.linked)
	return nil
}

func TestAConnectedEditorGetsOnlyTheFilesOfItsOwnChoice(t *testing.T) {
	for name, c := range map[string]struct {
		choice Choice
		linked string
		want   string
	}{
		"own command beside a connected Neovim": {Choice{Command: "subl {file}"}, "Neovim", "program subl"},
		"VS Code beside a connected Neovim":     {Choice{Editor: "vscode"}, "Neovim", "program code"},
		"VS Code that is connected":             {Choice{Editor: "vscode"}, "Visual Studio Code", "link Visual Studio Code"},
	} {
		t.Run(name, func(t *testing.T) {
			f := &fakeMac{choice: c.choice, linked: c.linked}
			s := New(Ports{Linked: fakeLinks{f}, Hosted: fakeNeovim{}, Programs: f, Store: f, Workspaces: f})
			_, err := s.Open(t.Context(), Open{Path: "/w/x.go", Who: Who{User: true}})
			require.NoError(t, err)
			assert.Equal(t, []string{c.want}, f.opened)
		})
	}
}

func TestMayLaunch(t *testing.T) {
	press := map[string]struct {
		who      Who
		from     string
		window   verdict
		terminal verdict
	}{
		"the Mac":                           {Who{User: true}, "", start, start},
		"a plugin for a press on the Mac":   {Who{Via: "docs"}, "mac", start, start},
		"a plugin for a press on the phone": {Who{Via: "docs"}, "phone", refuse, startQuietly},
		"the phone":                         {Who{Via: "remote"}, "", refuse, startQuietly},
		"the phone that says mac":           {Who{Via: "remote"}, "mac", refuse, startQuietly},
		"a plugin that forgets from":        {Who{Via: "docs"}, "", refuse, refuse},
		"an unknown plugin":                 {Who{Via: "weather"}, "mac", refuse, refuse},
		"an agent":                          {Who{Agent: true, Caller: "s1"}, "mac", offer, offer},
		"a session without the agent mark":  {Who{Caller: "s1"}, "mac", offer, offer},
		"a cron job or a graph step":        {Who{Agent: true}, "mac", refuse, refuse},
		"a trigger through a plugin":        {Who{Agent: true, Via: "agents"}, "mac", refuse, refuse},
		"nobody":                            {Who{}, "", refuse, refuse},
	}
	for name, c := range press {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, c.window, mayLaunch(c.who, c.from, false), "its own window")
			assert.Equal(t, c.terminal, mayLaunch(c.who, c.from, true), "a Clubmate terminal")
		})
	}
}

func TestOnlyTheUserChoosesAnEditor(t *testing.T) {
	assert.Equal(t, start, mayChoose(Who{User: true}))
	assert.Equal(t, start, mayChoose(Who{Via: "agents"}), "the user's press on the offer card")
	assert.Equal(t, offer, mayChoose(Who{Agent: true, Caller: "s1", Via: "agents"}))
	assert.Equal(t, refuse, mayChoose(Who{Agent: true, Via: "agents"}))
	assert.Equal(t, refuse, mayChoose(Who{Via: "docs"}))
}

func TestCommandRefusals(t *testing.T) {
	for text, want := range map[string]string{
		"":                               "The command is empty.",
		"subl":                           "Add {file}.",
		"subl {file} {range}":            "{range} is for reviews.",
		"subl {file} {branch}":           "Clubmate doesn’t know {branch}.",
		"subl {file} | cat":              "The command has",
		"subl {file} > out":              "The command has",
		"subl {file}; rm x":              "The command has",
		"subl '{file}":                   "A quote or a bracket is not closed.",
		"subl {file}\nrm x":              "The command has a line break.",
		"subl {file}\u202e":              "The command has an invisible character.",
		"subl ~/x {file}":                "The command has ~ in an argument.",
		"subl $HOME/x {file}":            "The command has a variable.",
		"subl *.go {file}":               "The command has a file pattern.",
		`sh -c "vi {file}"`:              "A file name can’t go inside a script.",
		`env A=1 bash -lc "vi {file}"`:   "A file name can’t go inside a script.",
		`/bin/zsh --norcs -c 'x {file}'`: "A file name can’t go inside a script.",
		`nvim -c "e {file}"`:             "A file name can’t go inside a script.",
		`python3 -c "open('{file}')"`:    "A file name can’t go inside a script.",
	} {
		_, refused := parseCommand(ForFiles, text)
		require.NotNil(t, refused, text)
		assert.Contains(t, refused.Lead, want, text)
	}
	_, refused := parseCommand(ForReviews, "git diff {file}")
	require.NotNil(t, refused)
	assert.Equal(t, "{file} is for files.", refused.Lead)
	_, refused = parseCommand(ForReviews, "nvim -c 'DiffviewOpen {range}'")
	require.Nil(t, refused)
	c, refused := parseCommand(ForReviews, "lazygit")
	require.Nil(t, refused)
	assert.True(t, c.comparesItself())
}

func TestStartGivesTheProgramItsWords(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Мои файлы.app")
	require.NoError(t, os.MkdirAll(dir, 0o755))
	cli, out := filepath.Join(dir, "my cli"), filepath.Join(dir, "out")
	require.NoError(t, os.WriteFile(cli, []byte("#!/bin/sh\nfor a; do echo \"<$a>\"; done > "+"\"$(dirname \"$0\")/out\"\nenv | grep -c CLUBMATE_ >> \"$(dirname \"$0\")/out\"\ntrue\n"), 0o755))
	t.Setenv("CLUBMATE_AGENT_SESSION", "s1")
	inTree := spot{File: "/w/a b/файл $(x);.go", Root: "/w/a b", Line: 4, Col: 7}
	outside := spot{File: "/elsewhere/-x"}
	vscode, _ := knownBy("VS Code")
	zed, _ := knownBy("zed")
	own := func(text string) target {
		c, refused := parseCommand(ForFiles, text)
		require.Nil(t, refused)
		return target{ID: CommandID, command: c, at: cli}
	}
	for name, c := range map[string]struct {
		target target
		at     spot
		want   []string
	}{
		"vscode":              {target{ID: vscode.id, known: vscode, at: cli}, inTree, []string{"/w/a b", "--goto", inTree.File + ":4:7"}},
		"vscode, no tree":     {target{ID: vscode.id, known: vscode, at: cli}, outside, []string{"--goto", outside.File}},
		"zed":                 {target{ID: zed.id, known: zed, at: cli}, inTree, []string{"/w/a b", inTree.File + ":4:7"}},
		"own":                 {own("subl +{line} {file} {root}"), inTree, []string{"+4", inTree.File, "/w/a b"}},
		"own, no tree":        {own("subl {root} {file}:{line}:{col}"), outside, []string{outside.File + ":1:1"}},
		"own, quoted words":   {own(`subl 'a b' "{file}" ''`), outside, []string{"a b", outside.File, ""}},
		"own, after a script": {own(`sh -c 'vi "$1"' sh {file}`), inTree, []string{"-c", `vi "$1"`, "sh", inTree.File}},
	} {
		t.Run(name, func(t *testing.T) {
			ended, err := Mac{}.Start(t.Context(), Run{Dir: t.TempDir(), Argv: c.target.argv(c.at)})
			require.NoError(t, err)
			require.Equal(t, Ended{}, ended)
			raw, err := os.ReadFile(out)
			require.NoError(t, err)
			want := ""
			for _, w := range c.want {
				want += "<" + w + ">\n"
			}
			assert.Equal(t, want+"0", strings.TrimSpace(string(raw)))
		})
	}
	t.Run("a variable before the program", func(t *testing.T) {
		argv := own("env A=1 subl {file}").argv(outside)
		assert.Equal(t, []string{envTool, "A=1", cli, outside.File}, argv)
		argv = own("A=1 subl {file}").argv(outside)
		assert.Equal(t, []string{envTool, "A=1", cli, outside.File}, argv)
	})
}
