package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
)

func (e *testEnv) phone(slot, action, node string, value any) error {
	e.t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	_, err = e.p.uiEvent(e.t.Context(), pluginsdk.UIEvent{WorkspaceID: testWorkspace, Slot: slot, NodeID: node, Action: action, Value: raw, Via: pluginsdk.ViaRemote, Device: "dev_1"})
	return err
}

func (e *testEnv) screen(slot string) string {
	e.t.Helper()
	e.h.mu.Lock()
	raw := e.h.trees[testWorkspace+"/"+slot]
	e.h.mu.Unlock()
	if raw == nil {
		return ""
	}
	var n sdui.Node
	require.NoError(e.t, json.Unmarshal(raw, &n))
	require.NoError(e.t, internalsdui.Validate(n))
	return string(raw)
}

func TestAuditListRendersNoValue(t *testing.T) {
	e := newEnv(t)
	e.setup = func(p *plugin) { p.trail.pause = time.Millisecond }
	e.restart()
	e.set("GH_TOKEN", pastedValue)
	list := func() string { return e.screen(auditSidebar) }
	testutil.Eventually(t, func() bool { return strings.Contains(list(), "GH_TOKEN") }, 5*time.Second)
	used := e.auditUse(Record{Session: "agt_1", SessionTitle: "Release notes", Secret: "GH_TOKEN", Mode: modeSign, Target: "Base · 1 ETH", Decision: decisionAllowed, Why: whyRules, Sign: &SignRecord{Format: "evm-tx", PayloadHash: "0x" + strings.Repeat("ab", 32), Signature: "0x" + strings.Repeat("cd", 65)}})
	e.auditUse(Record{Secret: "GH_TOKEN", Mode: modeRun, Target: "denied tool", Decision: decisionDenied})
	e.auditUse(Record{Secret: "GH_TOKEN", Mode: modeRun, Target: "refused tool", Decision: decisionRefused, Why: whyNoGrant})
	e.auditUse(Record{Secret: "GH_TOKEN", Mode: modeLeak, Target: "seen in the transcript, masked"})
	for range auditStep {
		e.auditUse(Record{Secret: "GH_TOKEN", Mode: modeRun, Target: "many", Decision: decisionAllowed})
	}

	require.NoError(t, e.phone(auditSidebar, actTrailTab, "decisions", trailDenied))
	assert.Contains(t, list(), "denied tool")
	assert.Contains(t, list(), "refused tool")
	assert.NotContains(t, list(), "Base")
	assert.Contains(t, list(), `"badge":"1"`)
	require.NoError(t, e.phone(auditSidebar, actTrailTab, "decisions", trailAllowed))
	assert.NotContains(t, list(), "Base")
	require.NoError(t, e.phone(auditSidebar, actTrailMore, "more", nil))
	assert.Contains(t, list(), "Base")
	require.NoError(t, e.phone(auditSidebar, actTrailOpen, "records", used.ID))
	assert.Contains(t, list(), `"selected":"`+used.ID+`"`)
	record := e.screen(auditMain)
	assert.Contains(t, record, strings.Repeat("cd", 65))
	assert.NotContains(t, record, `"sheet"`)
	assert.NotContains(t, record, actCancel)
	assert.NotContains(t, list()+record, pastedValue)
}

func TestAuditActionsFromThePhoneAreReadOnly(t *testing.T) {
	e := newEnv(t)
	e.set("GH_TOKEN", pastedValue)
	before := e.h.stored()
	for action := range e.p.uiActions() {
		if e.p.trailActions()[action] == nil {
			require.Error(t, e.phone(auditSidebar, action, "secrets", "GH_TOKEN"), action)
		}
		require.Error(t, e.phone(settingsSlot, action, "secrets", "GH_TOKEN"), action)
	}
	for action := range e.p.trailActions() {
		require.NoError(t, e.phone(auditSidebar, action, "x", "GH_TOKEN"), action)
	}
	assert.Equal(t, before, e.h.stored())
	for _, ev := range []pluginsdk.UIEvent{{Agent: true}, {Caller: "agt_1"}, {Via: "voice"}} {
		ev.WorkspaceID, ev.Slot, ev.Action = testWorkspace, auditSidebar, actTrailMore
		_, err := e.p.uiEvent(t.Context(), ev)
		require.ErrorIs(t, err, errUserOnly)
	}
}
