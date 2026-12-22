package selfrepo

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"clubmate/pkg/files"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/internal/memoryfiles"
)

const (
	selfDir       = "self"
	PromptFile    = "prompt.md"
	selfLessons   = "lessons.md"
	selfManifest  = ".claude-plugin/plugin.json"
	SkillsDir     = "skills"
	selfSkillFile = "SKILL.md"
	selfBranch    = "main"
	Timeout       = 30 * time.Second
)

var selfSeed = map[string]string{
	PromptFile:   "",
	selfLessons:  "",
	selfManifest: `{"name":"self"}`,
}

type Store struct {
	dir string
	mu  sync.Mutex
}

func New(stateDir string) *Store {
	return &Store{dir: filepath.Join(stateDir, selfDir)}
}

func (x *Store) Ensure(ctx context.Context) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	for name, content := range selfSeed {
		if err := writeIfMissing(filepath.Join(x.dir, name), content); err != nil {
			return err
		}
	}
	if _, err := x.git(ctx, "init", "-q", "--template=", "-b", selfBranch); err != nil {
		return err
	}
	if _, err := x.git(ctx, "rev-parse", "-q", "--verify", "HEAD"); err == nil {
		return x.clearInterrupted(ctx)
	}
	if err := x.dropIndexLock(); err != nil {
		return err
	}
	return x.commit(ctx, "Start the self")
}

func (x *Store) Prompt() string {
	data, err := os.ReadFile(filepath.Join(x.dir, PromptFile))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

func (x *Store) Skills() []string {
	root := filepath.Join(x.dir, SkillsDir)
	entries, err := os.ReadDir(root)
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries {
		if _, err := os.Stat(filepath.Join(root, e.Name(), selfSkillFile)); err == nil {
			names = append(names, e.Name())
		}
	}
	return names
}

func (x *Store) Reset(ctx context.Context) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.clearInterrupted(ctx); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(x.dir, PromptFile), nil, 0o600); err != nil {
		return err
	}
	if err := os.RemoveAll(filepath.Join(x.dir, SkillsDir)); err != nil {
		return err
	}
	return x.commit(ctx, "Reset the prompt and skills")
}

func (x *Store) commit(ctx context.Context, message string) error {
	if _, err := x.git(ctx, "add", "-A"); err != nil {
		return err
	}
	changed, err := x.git(ctx, "status", "--porcelain")
	if err != nil || changed == "" {
		return err
	}
	_, err = x.git(ctx, "commit", "-q", "--no-verify", "-m", message)
	return err
}

func (x *Store) Parts() agent.SelfParts {
	x.mu.Lock()
	defer x.mu.Unlock()
	parts := agent.SelfParts{Prompt: x.Prompt()}
	if len(x.Skills()) > 0 {
		parts.PluginDir = x.dir
	}
	return parts
}

func writeIfMissing(path, content string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if errors.Is(err, os.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = f.WriteString(content)
	return errors.Join(err, f.Close())
}

const (
	gitSparseFile    = "info/sparse-checkout"
	selfSparse       = "/*\n!/" + selfPatchesDir + "/\n!/" + reportDir + "/\n"
	nightRecentLimit = 10
	nightRecentID    = 12
	nightNoChanges   = "none"
	reportDir        = "reports"
	reportExt        = ".md"
	kindReport       = "report"
)

func (x *Store) Clone(ctx context.Context, dir string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	args := []string{"clone", "-q", "--template=", "--separate-git-dir=" + SandboxGitDir(dir), x.dir, dir}
	if _, err := x.git(ctx, args...); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(dir, GitDirName)); err != nil {
		return err
	}
	return hidePatches(ctx, dir)
}

func (x *Store) Recent(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	list, err := x.Changes(ctx, ChangesLimit)
	if err != nil {
		return "", err
	}
	list = slices.DeleteFunc(list, func(c Change) bool { return c.Undone || !slices.Contains(revertKinds, c.Kind) })
	if len(list) == 0 {
		return nightNoChanges, nil
	}
	lines := make([]string, 0, nightRecentLimit)
	for _, c := range list[:min(nightRecentLimit, len(list))] {
		lines = append(lines, c.ID[:min(nightRecentID, len(c.ID))]+" "+c.Summary)
	}
	return strings.Join(lines, "; "), nil
}

func hidePatches(ctx context.Context, dir string) error {
	if err := files.Save(filepath.Join(SandboxGitDir(dir), gitSparseFile), []byte(selfSparse)); err != nil {
		return err
	}
	for _, kv := range [][2]string{{"core.sparseCheckout", "true"}, {"core.sparseCheckoutCone", "false"}} {
		if _, err := memoryfiles.Git(ctx, dir, "config", kv[0], kv[1]); err != nil {
			return fmt.Errorf("configure the self's copy: %w", err)
		}
	}
	if _, err := memoryfiles.Git(ctx, dir, "read-tree", "-mu", "HEAD"); err != nil {
		return fmt.Errorf("hide memory patches: %w", err)
	}
	return nil
}

func SandboxGitDir(dir string) string {
	return filepath.Clean(dir) + GitDirName
}

func (x *Store) SaveReport(ctx context.Context, date, workspace, title, text string) error {
	x.mu.Lock()
	defer x.mu.Unlock()
	if err := x.settle(ctx); err != nil {
		return err
	}
	if err := files.Save(filepath.Join(x.dir, reportDir, date+reportExt), []byte(text+"\n")); err != nil {
		return err
	}
	return x.record(ctx, changeMessage(title+" "+date, "", kindReport, "", workspace))
}

func (x *Store) ChangeDiff(ctx context.Context, id string) (string, error) {
	return x.git(ctx, "show", "--format=", "--no-color", "--no-ext-diff", "--no-textconv", id, "--", PromptFile, SkillsDir)
}

func (x *Store) Head(ctx context.Context) (string, error) {
	return x.git(ctx, "rev-parse", "HEAD")
}
