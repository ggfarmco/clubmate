package npm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"clubmate/plugins/agents/internal/procgroups"
	"clubmate/plugins/internal/environ"
)

const (
	Marker         = ".clubmate-installed"
	InstallTimeout = 10 * time.Minute
	probeTimeout   = 15 * time.Second
	tailCap        = 4 << 10
)

var kegs = []string{"/opt/homebrew/opt/node@22/bin/node", "/usr/local/opt/node@22/bin/node"}

type Package struct {
	Name      string
	Version   string
	Bin       string
	Label     string
	Overrides map[string]string
}

func (p Package) stamp() string {
	parts := []string{p.Version}
	for _, name := range slices.Sorted(maps.Keys(p.Overrides)) {
		parts = append(parts, name+"@"+p.Overrides[name])
	}
	return strings.Join(parts, " ")
}

type VersionError struct {
	Min   int
	Label string
	Found string
}

func (e VersionError) Error() string {
	return fmt.Sprintf("Node %d+ is required to run %s (found %s)", e.Min, e.Label, e.Found)
}

type InstallError struct {
	err error
}

func (e InstallError) Error() string { return e.err.Error() }

func (e InstallError) Unwrap() error { return e.err }

func Setup(ctx context.Context, min int, prefix string, p Package, env []string, installing func(bool)) (argv, runEnv []string, err error) {
	node, err := Node(ctx, min, p.Label)
	if err != nil {
		return nil, nil, err
	}
	env = environ.WithPathDir(env, filepath.Dir(node))
	ctx, cancel := context.WithTimeout(ctx, InstallTimeout)
	defer cancel()
	script, err := Install(ctx, prefix, p, env, installing)
	if err != nil {
		return nil, nil, err
	}
	return []string{node, script}, env, nil
}

func Node(ctx context.Context, min int, label string) (string, error) {
	node, version := Lookup(ctx, min)
	if node == "" || Major(version) < min {
		found := version
		if found == "" {
			found = "none"
		}
		return "", VersionError{Min: min, Label: label, Found: found}
	}
	return node, nil
}

func Lookup(ctx context.Context, min int) (string, string) {
	var candidates []string
	if p, err := exec.LookPath("node"); err == nil {
		candidates = append(candidates, p)
	}
	candidates = append(candidates, kegs...)
	first, firstVersion := "", ""
	for _, c := range candidates {
		if info, err := os.Stat(c); err != nil || info.Mode().Perm()&0o111 == 0 {
			continue
		}
		v := nodeVersion(ctx, c)
		if v == "" {
			continue
		}
		if Major(v) >= min {
			return c, v
		}
		if first == "" {
			first, firstVersion = c, v
		}
	}
	return first, firstVersion
}

func nodeVersion(ctx context.Context, node string) string {
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	out, err := procgroups.Output(exec.CommandContext(ctx, node, "--version"), false)
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(strings.TrimSpace(string(out)), "v")
}

func Major(version string) int {
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	n, err := strconv.Atoi(major)
	if err != nil {
		return 0
	}
	return n
}

func Install(ctx context.Context, prefix string, p Package, env []string, installing func(bool)) (string, error) {
	if err := os.MkdirAll(filepath.Dir(prefix), 0o700); err != nil {
		return "", err
	}
	lock, err := os.OpenFile(prefix+".lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return "", err
	}
	defer lock.Close()
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return "", fmt.Errorf("lock %s: %w", prefix, err)
	}
	defer syscall.Flock(int(lock.Fd()), syscall.LOCK_UN)
	pkgDir := filepath.Join(prefix, "node_modules", filepath.FromSlash(p.Name))
	if !installed(prefix, pkgDir, p) {
		installing(true)
		err := reinstall(ctx, prefix, p, env)
		installing(false)
		if err != nil {
			return "", InstallError{err: err}
		}
	}
	manifest, err := readPackage(pkgDir)
	if err != nil {
		return "", fmt.Errorf("read %s: %w", p.Name, err)
	}
	bin := manifest.bin(p.Bin)
	if bin == "" {
		return "", fmt.Errorf("%s has no %s bin", p.Name, p.Bin)
	}
	return filepath.Join(pkgDir, filepath.FromSlash(bin)), nil
}

func Installed(prefix string, p Package) bool {
	return installed(prefix, filepath.Join(prefix, "node_modules", filepath.FromSlash(p.Name)), p)
}

func installed(prefix, pkgDir string, p Package) bool {
	marker, err := os.ReadFile(filepath.Join(prefix, Marker))
	if err != nil || string(marker) != p.stamp() {
		return false
	}
	manifest, err := readPackage(pkgDir)
	return err == nil && manifest.Version == p.Version
}

func reinstall(ctx context.Context, prefix string, p Package, env []string) error {
	if err := os.RemoveAll(prefix); err != nil {
		return err
	}
	if err := os.MkdirAll(prefix, 0o700); err != nil {
		return err
	}
	if len(p.Overrides) > 0 {
		root, err := json.Marshal(map[string]any{"overrides": p.Overrides})
		if err != nil {
			return err
		}
		if err := os.WriteFile(filepath.Join(prefix, "package.json"), root, 0o600); err != nil {
			return err
		}
	}
	if err := npmInstall(ctx, prefix, p, env); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(prefix, Marker), []byte(p.stamp()), 0o600)
}

func npmInstall(ctx context.Context, prefix string, p Package, env []string) error {
	npm, err := lookPathIn(env, "npm")
	if err != nil {
		return errors.New("npm is required to install the " + p.Label + " agent")
	}
	ctx, cancel := context.WithTimeout(ctx, InstallTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, npm, "install", "--prefix", prefix, "--no-audit", "--no-fund", p.Name+"@"+p.Version)
	cmd.Dir = prefix
	cmd.Env = env
	out, err := procgroups.Output(cmd, true)
	if err != nil {
		text := strings.TrimSpace(string(out))
		if len(text) > tailCap {
			text = text[len(text)-tailCap:]
		}
		return fmt.Errorf("npm install %s@%s: %w\n%s", p.Name, p.Version, err, text)
	}
	return nil
}

func lookPathIn(env []string, name string) (string, error) {
	for _, kv := range slices.Backward(env) {
		if dirs, ok := strings.CutPrefix(kv, "PATH="); ok {
			for _, dir := range filepath.SplitList(dirs) {
				p := filepath.Join(dir, name)
				if info, err := os.Stat(p); err == nil && !info.IsDir() && info.Mode().Perm()&0o111 != 0 {
					return p, nil
				}
			}
			break
		}
	}
	return exec.LookPath(name)
}

type packageManifest struct {
	Version string          `json:"version"`
	Bin     json.RawMessage `json:"bin"`
}

func readPackage(dir string) (packageManifest, error) {
	var m packageManifest
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil {
		return m, err
	}
	return m, json.Unmarshal(data, &m)
}

func (m packageManifest) bin(name string) string {
	var single string
	if json.Unmarshal(m.Bin, &single) == nil {
		return single
	}
	var named map[string]string
	if json.Unmarshal(m.Bin, &named) != nil {
		return ""
	}
	if b, ok := named[name]; ok {
		return b
	}
	if len(named) == 1 {
		for _, b := range named {
			return b
		}
	}
	return ""
}
