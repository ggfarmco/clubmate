package main

import "clubmate/plugins/internal/editorapi"

func sentComments() []editorapi.ReviewComment {
	return []editorapi.ReviewComment{
		{ID: 4, File: "pkg/sdui/node.go", Side: "right", LineStart: 23, LineEnd: 23, Type: "issue", Text: "Workspace is set only by the Always allow path.\nSay so in a comment.", Status: "open", LineText: "\tWorkspace string"},
		{ID: 7, File: "internal/sdui/catalog.go", Side: "left", LineStart: 41, LineEnd: 44, Type: "question", Text: "Why sort by title now?", Status: "open", Replies: []string{"agent: Titles are stable across restarts.", "user: Ids are too."}},
	}
}
