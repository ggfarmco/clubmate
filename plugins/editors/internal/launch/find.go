package launch

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"clubmate/pkg/files"
)

const (
	bundleInside = ".app/Contents/"
	homeMark     = "~/"
)

type Mac struct{}

func (s *Service) findKnown(k known) string {
	for _, bundle := range k.apps {
		app, ok := s.ports.Programs.App(bundle)
		if !ok {
			continue
		}
		if k.cli == "" {
			return app
		}
		if cli, ok := s.ports.Programs.Find(filepath.Join(app, k.cli)); ok {
			return cli
		}
	}
	if k.path == "" {
		return ""
	}
	at, _ := s.ports.Programs.InApp(k.path)
	return at
}

func (Mac) App(bundle string) (string, bool) {
	dirs := []string{"/Applications"}
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "Applications"))
	}
	for _, dir := range dirs {
		if path := filepath.Join(dir, bundle); files.IsDir(path) {
			return path, true
		}
	}
	return "", false
}

func (Mac) Find(name string) (string, bool) {
	if rest, ok := strings.CutPrefix(name, homeMark); ok {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		name = filepath.Join(home, rest)
	}
	if strings.Contains(name, "/") && !filepath.IsAbs(name) {
		return "", false
	}
	path, err := exec.LookPath(name)
	if err != nil || !filepath.IsAbs(path) {
		return "", false
	}
	return path, true
}

func (m Mac) InApp(name string) (string, bool) {
	path, ok := m.Find(name)
	if !ok {
		return "", false
	}
	real, err := filepath.EvalSymlinks(path)
	if err != nil || !strings.Contains(real, bundleInside) {
		return "", false
	}
	return path, true
}
