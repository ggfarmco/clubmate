package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"clubmate/plugins/internal/gitrepo"
)

const (
	memoryRoot     = "memory"
	memoryExt      = ".md"
	memoryBlobMode = "100644"
	memoryGoneMode = "000000"
)

var (
	errMemoryPath = errors.New("only .md files in memory")
)

type memoryChange struct {
	root string
	rel  string
	data []byte
	gone bool
}

func claudeProjectDir(path string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' {
			return r
		}
		return '-'
	}, path)
}

func sandboxGit(ctx context.Context, dir string, args ...string) ([]byte, error) {
	return gitrepo.Mutate(ctx, dir, append(sandboxGitArgs(dir), args...)...)
}

func sandboxGitArgs(dir string) []string {
	return []string{"--git-dir=" + filepath.Clean(dir) + ".git", "--work-tree=" + dir}
}

func reverseMemory(ctx context.Context, patch []byte, dirs map[string]string) error {
	if len(patch) == 0 {
		return nil
	}
	tmp, err := os.MkdirTemp("", "clubmate-memory-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(tmp)
	mirror := filepath.Join(tmp, "mirror")
	if err := initMemoryRepo(ctx, mirror); err != nil {
		return err
	}
	for slot, dir := range dirs {
		if err := copyMemory(dir, filepath.Join(mirror, memoryRoot, slot)); err != nil {
			return err
		}
	}
	file := filepath.Join(tmp, "memory.patch")
	if err := os.WriteFile(file, patch, 0o600); err != nil {
		return err
	}
	reverse := []string{"apply", "-R", "--whitespace=nowarn"}
	if _, err := sandboxGit(ctx, mirror, append(reverse, "--check", file)...); err != nil {
		return fmt.Errorf("check memory patch: %w", err)
	}
	if _, err := sandboxGit(ctx, mirror, append(reverse, file)...); err != nil {
		return fmt.Errorf("reverse memory patch: %w", err)
	}
	var next, prev []memoryChange
	for slot, dir := range dirs {
		slotNext, slotPrev, err := memoryDelta(dir, filepath.Join(mirror, memoryRoot, slot))
		if err != nil {
			return err
		}
		next, prev = append(next, slotNext...), append(prev, slotPrev...)
	}
	return replaceMemory(next, prev)
}

func initMemoryRepo(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if _, err := sandboxGit(ctx, dir, "init", "-q"); err != nil {
		return fmt.Errorf("init memory repo: %w", err)
	}
	for _, kv := range [][2]string{
		{"user.name", "Clubmate"},
		{"user.email", "clubmate@localhost"},
		{"commit.gpgsign", "false"},
		{"core.hooksPath", "/dev/null"},
		{"core.excludesFile", "/dev/null"},
		{"core.attributesFile", "/dev/null"},
		{"core.autocrlf", "false"},
	} {
		if _, err := sandboxGit(ctx, dir, "config", kv[0], kv[1]); err != nil {
			return fmt.Errorf("configure memory repo: %w", err)
		}
	}
	return nil
}

func memoryDelta(real, mirror string) ([]memoryChange, []memoryChange, error) {
	have, err := readMemory(real)
	if err != nil {
		return nil, nil, err
	}
	want, err := readMemory(mirror)
	if err != nil {
		return nil, nil, err
	}
	var next, prev []memoryChange
	for rel, data := range want {
		old, ok := have[rel]
		if ok && bytes.Equal(old, data) {
			continue
		}
		next = append(next, memoryChange{root: real, rel: rel, data: data})
		prev = append(prev, memoryChange{root: real, rel: rel, data: old, gone: !ok})
	}
	for rel, old := range have {
		if _, ok := want[rel]; !ok {
			next = append(next, memoryChange{root: real, rel: rel, gone: true})
			prev = append(prev, memoryChange{root: real, rel: rel, data: old})
		}
	}
	return next, prev, nil
}

func replaceMemory(next, prev []memoryChange) error {
	for _, c := range next {
		if passesSymlink(c.root, c.rel) {
			return fmt.Errorf("%w: %s is behind a symlink", errMemoryPath, c.rel)
		}
	}
	if err := writeMemory(next); err != nil {
		return errors.Join(err, writeMemory(prev))
	}
	return nil
}

func writeMemory(changes []memoryChange) error {
	var errs []error
	for _, c := range changes {
		if !c.gone {
			continue
		}
		if err := os.Remove(c.path()); err != nil && !errors.Is(err, fs.ErrNotExist) {
			errs = append(errs, err)
		}
	}
	for _, c := range changes {
		if !c.gone {
			errs = append(errs, writeAtomic(c.path(), c.data))
		}
	}
	return errors.Join(errs...)
}

func (c memoryChange) path() string {
	return filepath.Join(c.root, filepath.FromSlash(c.rel))
}

func passesSymlink(root, rel string) bool {
	current := root
	for part := range strings.SplitSeq(rel, "/") {
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		if err != nil {
			return false
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return true
		}
	}
	return false
}

func copyMemory(src, dst string) error {
	if err := os.MkdirAll(dst, 0o700); err != nil {
		return err
	}
	files, err := readMemory(src)
	if err != nil {
		return err
	}
	for rel, data := range files {
		if err := writeAtomic(filepath.Join(dst, filepath.FromSlash(rel)), data); err != nil {
			return err
		}
	}
	return nil
}

func readMemory(dir string) (map[string][]byte, error) {
	files, err := memoryFiles(dir)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]byte, len(files))
	for _, rel := range files {
		data, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel)))
		if err != nil {
			return nil, err
		}
		out[rel] = data
	}
	return out, nil
}

func memoryFiles(dir string) ([]string, error) {
	var out []string
	err := fs.WalkDir(os.DirFS(dir), ".", func(file string, d fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if d.Type().IsRegular() && path.Ext(file) == memoryExt {
			out = append(out, file)
		}
		return nil
	})
	return out, err
}
