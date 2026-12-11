package main

import (
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/agents/agent/claude"
)

func sessionMeta(rec record, advisor string, self selfParts, chrome, plain bool) *acp.SessionMeta {
	c := claude.New()
	return c.Session(sessionInput(c, rec, advisor, self, chrome, plain)).Meta
}
