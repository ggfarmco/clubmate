package landgate

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/files"
)

const (
	CommonEnv      = "CLUBMATE_LAND_COMMON"
	ProtectEnv     = "CLUBMATE_LAND_PROTECT"
	ProtectGlobEnv = "CLUBMATE_LAND_PROTECT_GLOB"
	VerdictsEnv    = "CLUBMATE_LAND_VERDICTS"
	QueueEnv       = "CLUBMATE_LAND_QUEUE"
	priorCountEnv  = "CLUBMATE_GIT_CONFIG_COUNT"
	configCountEnv = "GIT_CONFIG_COUNT"
	hooksPathKey   = "core.hooksPath"

	Approved = "approved"
	Changes  = "changes"

	ByReviewer = "reviewer"
	ByCheck    = "check"
	ByDocs     = "docs"
	ByUser     = "user"
	ByCarried  = "carried"
)

var (
	//go:embed hook.sh
	hookScript []byte

	hookNames = []string{
		"applypatch-msg", "pre-applypatch", "post-applypatch", "pre-commit", "pre-merge-commit", "prepare-commit-msg",
		"commit-msg", "post-commit", "pre-rebase", "post-checkout", "post-merge", "pre-push", "pre-receive", "update",
		"proc-receive", "post-receive", "post-update", "reference-transaction", "pre-auto-gc", "post-rewrite",
		"sendemail-validate", "post-index-change", "p4-changelist", "p4-prepare-changelist", "p4-post-changelist",
		"p4-pre-submit",
	}
)

type Verdict struct {
	Gate     string    `json:"gate,omitempty"`
	Old      string    `json:"old"`
	OldTree  string    `json:"oldTree,omitempty"`
	Tree     string    `json:"tree"`
	Outcome  string    `json:"outcome"`
	By       string    `json:"by"`
	Reviewer string    `json:"reviewer,omitempty"`
	Commit   string    `json:"commit,omitempty"`
	Findings []string  `json:"findings,omitempty"`
	Deferred []string  `json:"deferred,omitempty"`
	Summary  string    `json:"summary,omitempty"`
	Flaky    string    `json:"flaky,omitempty"`
	At       time.Time `json:"at"`
}

func Install(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for _, name := range hookNames {
		path := filepath.Join(dir, name)
		if old, err := os.ReadFile(path); err == nil && bytes.Equal(old, hookScript) {
			continue
		}
		if err := files.Replace(path, hookScript, 0o755); err != nil {
			return err
		}
	}
	return nil
}

var Inherited = []string{priorCountEnv, CommonEnv, ProtectEnv, ProtectGlobEnv, VerdictsEnv, QueueEnv}

func SessionEnv(env []string, hooksDir, common string, protect, glob []string, verdicts, queue string) map[string]string {
	if common == "" {
		return map[string]string{}
	}
	count := 0
	for _, kv := range env {
		if name, value, _ := strings.Cut(kv, "="); name == configCountEnv {
			count, _ = strconv.Atoi(value)
		}
	}
	out := map[string]string{
		priorCountEnv:                             strconv.Itoa(count),
		fmt.Sprintf("GIT_CONFIG_KEY_%d", count):   hooksPathKey,
		fmt.Sprintf("GIT_CONFIG_VALUE_%d", count): hooksDir,
		configCountEnv:                            strconv.Itoa(count + 1),
		CommonEnv:                                 common,
		VerdictsEnv:                               verdicts,
		QueueEnv:                                  queue,
	}
	if len(protect) > 0 {
		out[ProtectEnv] = strings.Join(protect, " ")
		out[ProtectGlobEnv] = strings.Join(glob, " ")
	}
	return out
}

func Write(dir string, v Verdict) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return files.Save(filepath.Join(dir, key(v.Old, v.Tree)), data)
}

func Remove(dir string, v Verdict) error {
	if err := os.Remove(filepath.Join(dir, key(v.Old, v.Tree))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func key(old, tree string) string {
	return old + "-" + tree + ".json"
}

const anyDepth = "**"

func Match(pattern, name string) bool {
	return matchParts(strings.Split(pattern, "/"), strings.Split(name, "/"))
}

func matchParts(pattern, name []string) bool {
	p, n, deep, taken := 0, 0, -1, 0
	for n < len(name) {
		switch {
		case p < len(pattern) && pattern[p] == anyDepth:
			deep, taken = p, n
			p++
		case p < len(pattern) && matchPart(pattern[p], name[n]):
			p++
			n++
		case deep >= 0:
			taken++
			p, n = deep+1, taken
		default:
			return false
		}
	}
	return !slices.ContainsFunc(pattern[p:], func(part string) bool { return part != anyDepth })
}

func matchPart(pattern, name string) bool {
	ok, err := path.Match(pattern, name)
	return err == nil && ok
}
