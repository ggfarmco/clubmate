package main_test

import (
	"testing"
)

type taskRecord struct {
	Slug  string     `json:"slug"`
	Repos []taskRepo `json:"repos"`
}

type taskRepo struct {
	Path    string `json:"path"`
	Order   int    `json:"order"`
	LandsBy string `json:"landsBy"`
	Source  string `json:"source"`
}

func (f *fixture) declareTask(t *testing.T, workspace, caller string, slug string, repos ...map[string]any) error {
	t.Helper()
	return f.runFrom(t, workspace, caller, "agents.task", map[string]any{"slug": slug, "repos": repos}, nil)
}
