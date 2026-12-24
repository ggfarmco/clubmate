package main

import "clubmate/plugins/agents/internal/textsearch"

type searchArgs struct {
	Query string `json:"query"`
}

func (a *app) search(workspaceID, query string) []textsearch.Result {
	return a.searchIn(a.refs(workspaceID), query)
}

func (a *app) searchIn(recs []*record, query string) []textsearch.Result {
	sessions := make([]textsearch.Session, len(recs))
	for i, rec := range recs {
		sessions[i] = textsearch.Session{ID: rec.ID, Title: rec.Title, Status: rec.Status, Worktree: rec.Worktree, ParentSession: rec.ParentSession, UpdatedAt: rec.UpdatedAt, Log: logPath(a.stateDir, rec.ID), AgentWords: func() string { return rowAgentWords(*rec) }}
	}
	return a.texts.Search(sessions, query)
}

func (a *app) logPaths(recs []record) []string {
	out := make([]string, len(recs))
	for i, rec := range recs {
		out[i] = logPath(a.stateDir, rec.ID)
	}
	return out
}
