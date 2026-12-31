package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"

	"clubmate/internal/buildinfo"
)

const promptHashLen = 12

var (
	repoInstructionFiles = []string{"CLAUDE.md", "CLAUDE.local.md", filepath.Join(".claude", "CLAUDE.md"), "AGENTS.md"}
	userInstructionFiles = []string{filepath.Join(".claude", "CLAUDE.md"), filepath.Join(".codex", "AGENTS.md")}
)

type promptVersion struct {
	Clubmate string `json:"clubmate"`
	Repo     string `json:"repo,omitempty"`
	User     string `json:"user,omitempty"`
}

func promptsAt(dir string) *promptVersion {
	home, _ := os.UserHomeDir()
	return &promptVersion{Clubmate: buildinfo.String(), Repo: filesHash(dir, repoInstructionFiles), User: filesHash(home, userInstructionFiles)}
}

func instructionsDir(root, origin string) string {
	if _, err := os.Stat(root); err != nil && origin != "" {
		return origin
	}
	return root
}

func textHash(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])[:promptHashLen]
}

func filesHash(dir string, names []string) string {
	if dir == "" {
		return ""
	}
	h := sha256.New()
	found := false
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			continue
		}
		found = true
		h.Write([]byte(name))
		h.Write([]byte{0})
		h.Write(data)
		h.Write([]byte{0})
	}
	if !found {
		return ""
	}
	return hex.EncodeToString(h.Sum(nil))[:promptHashLen]
}
