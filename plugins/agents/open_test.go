package main_test

import (
	"testing"

	"clubmate/internal/testutil"
)

type openItem struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	State    string `json:"state"`
	Answer   string `json:"answer"`
	Task     int    `json:"task"`
	Number   int    `json:"number"`
	Question string `json:"question"`
	Label    string `json:"label"`
}

func (f *fixture) doneSession(t *testing.T, workspace string) string {
	t.Helper()
	session := f.newSession(t, workspace)
	f.prompt(t, workspace, session, "done")
	f.waitStatus(t, workspace, session, "done")
	testutil.Eventually(t, func() bool { return f.session(t, workspace, session).AgentSessionID != "" }, wait)
	return session
}
