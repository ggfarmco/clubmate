package tuihost

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
)

const ghosttyTerm = "xterm-ghostty"

var ErrMissing = errors.New("not found in PATH")

type Launch struct {
	Path       string
	Args       []string
	Env        []string
	Unset      []string
	PathAppend []string
	Addr       string
	Prepare    func() error
}

func BaseLaunch(bundledRel, name string) (Launch, error) {
	l := Launch{Env: []string{"COLORTERM=truecolor"}}
	if dir := TerminfoDir(); dir != "" {
		l.Env = append(l.Env, "TERM="+ghosttyTerm, "TERMINFO="+dir)
	}
	if tools := pluginsdk.ToolsDir(); tools != "" {
		l.PathAppend = []string{tools}
	}
	if l.Path = Bundled(bundledRel); l.Path != "" {
		return l, nil
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return Launch{}, fmt.Errorf("%s %w", name, ErrMissing)
	}
	l.Path = path
	return l, nil
}

func Bundled(rel string) string {
	dir := pluginsdk.ResourcesDir()
	if dir == "" || rel == "" {
		return ""
	}
	path := filepath.Join(dir, rel)
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o111 == 0 {
		return ""
	}
	return path
}

func TerminfoDir() string {
	dir := pluginsdk.ResourcesDir()
	if dir == "" {
		return ""
	}
	dir = filepath.Join(dir, "terminfo")
	if info, err := os.Stat(filepath.Join(dir, "78", ghosttyTerm)); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return dir
}
