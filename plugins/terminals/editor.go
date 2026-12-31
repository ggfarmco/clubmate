package main

import (
	"os"
	"path/filepath"

	"clubmate/pkg/pluginsdk"
)

const editorTerm = "xterm-ghostty"

var scrubEnv = []string{"VIM", "VIMRUNTIME"}

func nvimEnv() []string {
	client := filepath.Join(pluginsdk.ResourcesDir(), "nvim", "start.lua")
	if _, err := os.Stat(client); err != nil || !filepath.IsAbs(client) {
		return nil
	}
	return []string{"CLUBMATE_NVIM=" + client}
}

func editorEnv() []string {
	env := []string{"COLORTERM=truecolor"}
	if dir := terminfoDir(); dir != "" {
		env = append(env, "TERM="+editorTerm, "TERMINFO="+dir)
	}
	return env
}

func terminfoDir() string {
	dir := filepath.Join(pluginsdk.ResourcesDir(), "terminfo")
	if info, err := os.Stat(filepath.Join(dir, "78", editorTerm)); err != nil || !info.Mode().IsRegular() || !filepath.IsAbs(dir) {
		return ""
	}
	return dir
}
