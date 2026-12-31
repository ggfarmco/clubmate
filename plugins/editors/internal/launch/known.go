package launch

import (
	"slices"
	"strconv"
	"strings"

	"clubmate/plugins/internal/editorapi"
)

const (
	openTool = "/usr/bin/open"
	vscodeIn = "Contents/Resources/app/bin/"
)

type known struct {
	id   string
	name string
	apps []string
	cli  string
	path string
	link []string
	argv func(at string, p spot) []string
}

type spot struct {
	File string
	Root string
	Line int
	Col  int
}

var editors = []known{
	{id: "vscode", name: "VS Code", apps: []string{"Visual Studio Code.app"}, cli: vscodeIn + "code", path: "code", link: []string{"Visual Studio Code"}, argv: gotoArgv},
	{id: "cursor", name: "Cursor", apps: []string{"Cursor.app"}, cli: vscodeIn + "cursor", path: "cursor", argv: gotoArgv},
	{id: "zed", name: "Zed", apps: []string{"Zed.app"}, cli: "Contents/MacOS/cli", path: "zed", argv: zedArgv},
	jetbrains("goland", "GoLand"),
	jetbrains("idea", "IntelliJ IDEA", "IntelliJ IDEA Ultimate", "IntelliJ IDEA CE", "IntelliJ IDEA Community Edition"),
	jetbrains("pycharm", "PyCharm", "PyCharm Professional Edition", "PyCharm CE", "PyCharm Community Edition"),
	jetbrains("webstorm", "WebStorm"),
	jetbrains("phpstorm", "PhpStorm"),
	jetbrains("clion", "CLion"),
	jetbrains("rubymine", "RubyMine"),
	jetbrains("rider", "Rider"),
	jetbrains("rustrover", "RustRover"),
}

func jetbrains(id, name string, more ...string) known {
	k := known{id: id, name: name, argv: jetbrainsArgv, link: more}
	for _, n := range append([]string{name}, more...) {
		k.apps = append(k.apps, n+".app")
	}
	return k
}

func knownBy(ref string) (known, bool) {
	i := slices.IndexFunc(editors, func(k known) bool { return strings.EqualFold(k.id, ref) || k.called(ref) })
	if i < 0 {
		return known{}, false
	}
	return editors[i], true
}

func (k known) called(name string) bool {
	return slices.ContainsFunc(k.names(), func(n string) bool { return strings.EqualFold(n, name) })
}

func (k known) names() []string {
	if k.name == "" {
		return nil
	}
	return append([]string{k.name}, k.link...)
}

func isNeovim(ref string) bool {
	return strings.EqualFold(ref, editorapi.NeovimID)
}

func gotoArgv(at string, p spot) []string {
	return append(withRoot([]string{at}, p), "--goto", p.at())
}

func zedArgv(at string, p spot) []string {
	return append(withRoot([]string{at}, p), p.at())
}

func jetbrainsArgv(at string, p spot) []string {
	argv := withRoot([]string{openTool, "-na", at, "--args"}, p)
	if p.Line > 0 {
		argv = append(argv, "--line", strconv.Itoa(p.Line))
		if p.Col > 0 {
			argv = append(argv, "--column", strconv.Itoa(p.Col))
		}
	}
	return append(argv, p.File)
}

func (k known) folderArgv(at, root string) []string {
	if k.cli == "" {
		return []string{openTool, "-na", at, "--args", root}
	}
	return []string{at, root}
}

func withRoot(argv []string, p spot) []string {
	if p.Root == "" {
		return argv
	}
	return append(argv, p.Root)
}

func (p spot) at() string {
	out := p.File
	if p.Line > 0 {
		out += ":" + strconv.Itoa(p.Line)
		if p.Col > 0 {
			out += ":" + strconv.Itoa(p.Col)
		}
	}
	return out
}
