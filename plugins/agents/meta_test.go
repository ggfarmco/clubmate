package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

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

func TestAskUserRuleSendsStandAloneCardsAndAskDoc(t *testing.T) {
	assert.Contains(t, askUserText, "A card must stand alone")
	assert.Contains(t, askUserText, "agents_ask_doc")
	assert.NotContains(t, askUserText, "%!")
}
