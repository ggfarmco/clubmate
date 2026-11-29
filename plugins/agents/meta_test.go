package main

import (
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent/claude"
)

const advisorOffEnv = "CLAUDE_CODE_DISABLE_ADVISOR_TOOL"

var (
	askUserText = askUserFor("AskUserQuestion")
	leanOptions = claude.LeanOptions
	userPlugins = claude.UserPlugins
)

func sessionMeta(rec record, advisor string, self selfParts, chrome, plain bool) *acp.SessionMeta {
	c := claude.New()
	return c.Session(sessionInput(c, rec, advisor, self, chrome, plain)).Meta
}
