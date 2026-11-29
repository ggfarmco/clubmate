package gitrepo

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
)

const (
	overrideCacheLimit = 256
	includeDepth       = 10
)

var (
	systemConfigs = []string{
		"/etc/gitconfig",
		"/opt/homebrew/etc/gitconfig",
		"/usr/local/etc/gitconfig",
		"/Library/Developer/CommandLineTools/usr/etc/gitconfig",
		"/Applications/Xcode.app/Contents/Developer/usr/etc/gitconfig",
		"/Applications/Xcode.app/Contents/Developer/usr/share/git-core/gitconfig",
		"/Library/Developer/CommandLineTools/usr/share/git-core/gitconfig",
	}
)

type overrideEntry struct {
	signature string
	env       []string
}

var overrideCache = struct {
	mu      sync.Mutex
	entries map[string]overrideEntry
}{entries: map[string]overrideEntry{}}

func cachedOverrides(repo, keys string, lookup func() ([]string, error)) ([]string, error) {
	files, ok := configFiles(repo)
	if !ok {
		return lookup()
	}
	signature, ok := configSignature(files)
	if !ok {
		return lookup()
	}
	key := files[0] + "\x00" + keys
	overrideCache.mu.Lock()
	entry, hit := overrideCache.entries[key]
	overrideCache.mu.Unlock()
	if hit && entry.signature == signature {
		return slices.Clone(entry.env), nil
	}
	found, err := lookup()
	if err != nil {
		return nil, err
	}
	after, ok := configSignature(files)
	if !ok || after != signature {
		return found, nil
	}
	overrideCache.mu.Lock()
	if len(overrideCache.entries) >= overrideCacheLimit {
		clear(overrideCache.entries)
	}
	overrideCache.entries[key] = overrideEntry{signature: signature, env: slices.Clone(found)}
	overrideCache.mu.Unlock()
	return found, nil
}

func configFiles(repo string) ([]string, bool) {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_COMMON_DIR") != "" {
		return nil, false
	}
	gitDir, commonDir, ok := resolveDirs(repo)
	if !ok {
		return nil, false
	}
	files := []string{gitDir, filepath.Join(commonDir, "config"), filepath.Join(gitDir, "config.worktree")}
	if global := os.Getenv("GIT_CONFIG_GLOBAL"); global != "" {
		files = append(files, global)
	} else if home, err := os.UserHomeDir(); err == nil {
		files = append(files, filepath.Join(home, ".gitconfig"))
		if xdg := os.Getenv("XDG_CONFIG_HOME"); xdg != "" {
			files = append(files, filepath.Join(xdg, "git", "config"))
		} else {
			files = append(files, filepath.Join(home, ".config", "git", "config"))
		}
	}
	if os.Getenv("GIT_CONFIG_NOSYSTEM") == "" {
		if system := os.Getenv("GIT_CONFIG_SYSTEM"); system != "" {
			files = append(files, system)
		} else {
			files = append(files, systemConfigs...)
		}
	}
	return files, true
}

func resolveDirs(root string) (string, string, bool) {
	dotGit := filepath.Join(root, ".git")
	info, err := os.Lstat(dotGit)
	if err != nil {
		return "", "", false
	}
	if info.IsDir() {
		return dotGit, dotGit, true
	}
	data, err := os.ReadFile(dotGit)
	if err != nil {
		return "", "", false
	}
	target, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "gitdir: ")
	if !ok {
		return "", "", false
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	common, err := os.ReadFile(filepath.Join(target, "commondir"))
	if err != nil {
		return target, target, true
	}
	commonDir := strings.TrimSpace(string(common))
	if !filepath.IsAbs(commonDir) {
		commonDir = filepath.Join(target, commonDir)
	}
	return target, filepath.Clean(commonDir), true
}

func configSignature(files []string) (string, bool) {
	var b strings.Builder
	for _, name := range os.Environ() {
		if strings.HasPrefix(name, "GIT_CONFIG") || strings.HasPrefix(name, "HOME=") || strings.HasPrefix(name, "XDG_CONFIG_HOME=") {
			if envIncludes(name) {
				return "", false
			}
			b.WriteString(name)
			b.WriteByte('\n')
		}
	}
	seen := map[string]bool{}
	ok, onBranch := true, false
	var visit func(name string, depth int)
	visit = func(name string, depth int) {
		if seen[name] || !ok {
			return
		}
		seen[name] = true
		info, err := os.Stat(name)
		switch {
		case err != nil:
			fmt.Fprintf(&b, "%s absent\n", name)
			return
		case !info.Mode().IsRegular():
			fmt.Fprintf(&b, "%s special\n", name)
			return
		}
		writeStat(&b, name, info)
		data, err := os.ReadFile(name)
		if err != nil {
			ok = false
			return
		}
		paths, branch, resolved := includePaths(data, name)
		onBranch = onBranch || branch
		if !resolved || (len(paths) > 0 && depth >= includeDepth) {
			ok = false
			return
		}
		for _, path := range paths {
			visit(path, depth+1)
		}
	}
	for _, name := range files[1:] {
		visit(name, 0)
	}
	if onBranch {
		head := filepath.Join(files[0], "HEAD")
		if info, err := os.Stat(head); err == nil {
			writeStat(&b, head, info)
		} else {
			fmt.Fprintf(&b, "%s absent\n", head)
		}
	}
	return files[0] + "\n" + b.String(), ok
}

func writeStat(b *strings.Builder, name string, info os.FileInfo) {
	var ino uint64
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		ino = uint64(st.Ino)
	}
	fmt.Fprintf(b, "%s %d %d %d\n", name, info.Size(), info.ModTime().UnixNano(), ino)
}

func envIncludes(env string) bool {
	name, value, _ := strings.Cut(env, "=")
	if name == "GIT_CONFIG_PARAMETERS" {
		return strings.Contains(strings.ToLower(value), "include")
	}
	return strings.HasPrefix(name, "GIT_CONFIG_KEY_") && strings.HasPrefix(strings.ToLower(value), "include")
}

func includePaths(data []byte, from string) ([]string, bool, bool) {
	var paths []string
	include, onBranch := false, false
	for line := range strings.Lines(string(data)) {
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "[") {
			start := max(strings.LastIndex(line, `"`), 0)
			rel := strings.Index(line[start:], "]")
			if rel < 0 {
				return nil, false, false
			}
			end := start + rel
			section := line[1:end]
			lower := strings.ToLower(section)
			if cut := strings.IndexAny(section, " \t\""); cut >= 0 {
				section = section[:cut]
			}
			section = strings.ToLower(strings.TrimSpace(section))
			include = section == "include" || section == "includeif"
			onBranch = onBranch || (section == "includeif" && strings.Contains(lower, "onbranch:"))
			line = strings.TrimSpace(line[end+1:])
		}
		if !include {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found || strings.ToLower(strings.TrimSpace(key)) != "path" {
			continue
		}
		path, ok := includePath(value, from)
		if !ok {
			return nil, false, false
		}
		paths = append(paths, path)
	}
	return paths, onBranch, true
}

func includePath(value, from string) (string, bool) {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, `"`) {
		end := strings.LastIndex(value, `"`)
		if end == 0 {
			return "", false
		}
		value = value[1:end]
	} else if cut := strings.IndexAny(value, "#;"); cut >= 0 {
		value = strings.TrimSpace(value[:cut])
	}
	switch {
	case value == "" || strings.Contains(value, `\`):
		return "", false
	case strings.HasPrefix(value, "~/"):
		home, err := os.UserHomeDir()
		if err != nil {
			return "", false
		}
		return filepath.Join(home, value[2:]), true
	case strings.HasPrefix(value, "~"):
		return "", false
	case filepath.IsAbs(value):
		return filepath.Clean(value), true
	}
	return filepath.Join(filepath.Dir(from), value), true
}
