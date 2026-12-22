package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/internal/testutil"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/shortcuttest"
)

const pastedValue = "ghp_dummyvalue1234567890"

func (e *testEnv) ui(action, node string, value any) error {
	e.t.Helper()
	raw, err := json.Marshal(value)
	require.NoError(e.t, err)
	_, err = e.p.uiEvent(e.t.Context(), pluginsdk.UIEvent{Slot: settingsSlot, NodeID: node, Action: action, Value: raw})
	return err
}

func (e *testEnv) tree() string {
	e.h.mu.Lock()
	defer e.h.mu.Unlock()
	return string(e.h.trees["/"+settingsSlot])
}

func (e *testEnv) node() sdui.Node {
	e.t.Helper()
	var n sdui.Node
	require.NoError(e.t, json.Unmarshal([]byte(e.tree()), &n))
	require.NoError(e.t, internalsdui.Validate(n))
	return n
}

func (e *testEnv) sheet() string {
	e.p.view.mu.Lock()
	defer e.p.view.mu.Unlock()
	if e.p.view.sheet == nil {
		return ""
	}
	return e.p.view.sheet.id
}

func (e *testEnv) shows(text string) {
	e.t.Helper()
	testutil.Eventually(e.t, func() bool { return strings.Contains(e.tree(), text) }, 5*time.Second)
}

func TestAddSheetSavesThroughSecretsSet(t *testing.T) {
	e := newEnv(t)
	require.NoError(t, e.ui(actAdd, "add", nil))
	require.NoError(t, e.ui(actKind, "kind", kindEnv))
	id := e.sheet()
	form := map[string]any{"name": "gh-token", "value": pastedValue, "env": "", "programs": "gh, git", "mask": true, "policy": "each", "works": "chosen", "note": "releases"}
	require.NoError(t, e.ui(actSave, id, form))
	require.Equal(t, id, e.sheet())
	e.shows("Tick at least one workspace.")

	form["workspace/ws_1"] = true
	require.NoError(t, e.ui(actSave, id, form))
	e.shows(`"id":"GH_TOKEN"`)
	testutil.Eventually(t, func() bool { return e.sheet() == "" }, 5*time.Second)
	s, _, err := e.p.secret(t.Context(), "GH_TOKEN")
	require.NoError(t, err)
	assert.Equal(t, []string{"gh", "git"}, s.Programs)
	assert.Equal(t, []string{"ws_1"}, s.Scope)
	assert.Equal(t, "each", s.Policy)
	assert.Equal(t, "GH_TOKEN", s.Env)
	assert.Equal(t, pastedValue, e.value("GH_TOKEN"))

	require.NoError(t, e.ui(actAdd, "add", nil))
	form["value"] = "another-value-123"
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	e.shows("GH_TOKEN exists. Open it to replace its value.")
	assert.Equal(t, pastedValue, e.value("GH_TOKEN"))
}

func TestEditSheetKeepsOrReplacesTheValue(t *testing.T) {
	e := newEnv(t)
	e.set("GH_TOKEN", pastedValue, map[string]any{"env": "GITHUB_TOKEN"})
	form := map[string]any{"env": "GITHUB_TOKEN", "programs": "", "mask": false, "policy": "auto", "works": "all", "note": ""}
	require.NoError(t, e.ui(actOpen, "secrets", "GH_TOKEN"))
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	e.shows(`auto · never used`)
	assert.Equal(t, pastedValue, e.value("GH_TOKEN"))

	require.NoError(t, e.ui(actOpen, "secrets", "GH_TOKEN"))
	require.NoError(t, e.ui(actReplace, e.sheet()+"/replace", nil))
	form["value"] = "a-new-dummy-value"
	require.NoError(t, e.ui(actSave, e.sheet(), form))
	testutil.Eventually(t, func() bool { return e.sheet() == "" }, 5*time.Second)
	assert.Equal(t, "a-new-dummy-value", e.value("GH_TOKEN"))
}

func TestAFailedSaveStaysInTheSheetWithoutTheValue(t *testing.T) {
	values := newMemValues()
	e := newEnvWith(t, values)
	values.onSave = func(string, []byte) error { return storeError{"the Keychain did not save the value (exit 1)"} }
	require.NoError(t, e.ui(actAdd, "add", nil))
	require.NoError(t, e.ui(actKind, "kind", kindEnv))
	id := e.sheet()
	require.NoError(t, e.ui(actSave, id, map[string]any{"name": "GH_TOKEN", "value": pastedValue, "works": "all", "policy": "session"}))
	e.shows("nothing changed: the Keychain did not save the value")
	assert.Equal(t, id, e.sheet())
	assert.NotContains(t, e.tree(), pastedValue)
}

func TestSettingsNeverRendersAValue(t *testing.T) {
	e := newEnv(t)
	e.p.identities = nil
	e.set("GH_TOKEN", pastedValue)
	e.set("PIN", "9417")
	r := e.auditUse(Record{Session: "agt_1", SessionTitle: "Release notes", Caller: callerSession, Secret: "GH_TOKEN", Mode: modeRun, Target: "gh pr list", Decision: decisionAllowed, Why: whySession, Result: "exit 0", DurationMS: 1240})
	var views []sdui.Node
	for _, step := range []struct {
		action, node string
		value        any
		want         string
	}{
		{actTab, "tabs", tabSecrets, "per session · just now"},
		{actOpen, "secrets", "GH_TOKEN", "just now · Release notes"},
		{actReplace, "", nil, "New value"},
		{actOpen, "secrets", "PIN", "under 8 characters"},
		{actAdd, "add", nil, "Paste the value"},
		{actTab, "tabs", tabAudit, "Release notes · gh pr list"},
		{actRecord, "records", r.ID, "Allowed by the grant of this session"},
	} {
		require.NoError(t, e.ui(step.action, step.node, step.value), step.action)
		views = append(views, e.node())
		tree := e.tree()
		assert.Contains(t, tree, step.want, step.action)
		assert.NotContains(t, tree, pastedValue, step.action)
		assert.NotContains(t, tree, "9417", step.action)
	}
	shortcuttest.RequireDeclared(t, views...)
}

func TestOnlyAMaskedValueIsShownAsShort(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.set("PIN", "9417")
	e.set("DEBUG", "true", map[string]any{"noMask": true})
	e.shows("DEBUG")
	assert.Equal(t, 1, strings.Count(e.tree(), `"badge":"short"`))
	require.NoError(t, e.ui(actOpen, "secrets", "DEBUG"))
	assert.NotContains(t, e.tree(), "under 8 characters")
}

func TestUIEventFromAnAgentIsRefused(t *testing.T) {
	e := newEnv(t)
	e.set("GH_TOKEN", pastedValue)
	for _, ev := range []pluginsdk.UIEvent{{Agent: true}, {Caller: "agt_1"}, {Device: "dev_1"}, {Via: "voice"}} {
		ev.Slot, ev.Action, ev.NodeID, ev.Value = settingsSlot, actDelete, "secrets", json.RawMessage(`"GH_TOKEN"`)
		_, err := e.p.uiEvent(t.Context(), ev)
		require.ErrorIs(t, err, errUserOnly)
	}
	require.NoError(t, e.ui(actDelete, "secrets", "GH_TOKEN"))
	e.shows("No secrets yet")
}

func TestAuditTabFiltersPagesAndExportsWhatItShows(t *testing.T) {
	e := newEnv(t)
	start := time.Now().Add(-time.Hour)
	for i := range 60 {
		e.auditUse(Record{At: start.Add(time.Duration(i) * time.Second), Session: "agt_1", SessionTitle: "Release notes", Secret: "A", Mode: modeRun, Target: fmt.Sprintf("tool %d", i), Decision: decisionAllowed})
	}
	e.auditUse(Record{Session: "agt_2", SessionTitle: "Nightly", Secret: "B", Mode: modeRun, Target: "gh", Decision: decisionRefused, Why: whyNoGrant})
	e.auditUse(Record{Session: "agt_2", SessionTitle: "Nightly", Secret: "B", Mode: modeLeak})
	require.NoError(t, e.ui(actTab, "tabs", tabAudit))
	assert.Contains(t, e.tree(), "Show 12 more · 12 left")
	assert.NotContains(t, e.tree(), "tool 11\"")
	require.NoError(t, e.ui(actRecord, "records", moreRow))
	assert.Contains(t, e.tree(), "tool 0\"")

	require.NoError(t, e.ui(actByWhat, "byDecision", wordLeak))
	assert.Contains(t, e.tree(), "1 record, no values")
	require.NoError(t, e.ui(actByWhat, "byDecision", decisionRefused))
	assert.Contains(t, e.tree(), "Nightly · gh · needs a standing grant for this job")
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	require.NoError(t, e.ui(actExport, "export/form", map[string]any{"path": path}))
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	assert.Equal(t, 1, strings.Count(string(raw), "\n"))
	require.Error(t, e.ui(actExport, "export/form", map[string]any{"path": path}))

	require.NoError(t, e.ui(actBySecret, "bySecret", "A"))
	assert.Contains(t, e.tree(), "No records match these filters.")
	e.node()
	require.NoError(t, e.ui(actDays, "days", "30"))
	e.restart()
	set, err := e.p.settings(t.Context())
	require.NoError(t, err)
	assert.Equal(t, 30, set.AuditDays)
}

func TestNameOnlyOffersWhatThisMacHas(t *testing.T) {
	t.Setenv(testModeEnv, "1")
	t.Setenv(testIdentitiesEnv, "Developer ID Application: Example (ABCDE12345),release-notary")
	e := newEnv(t)
	require.NoError(t, e.ui(actAdd, "add", nil))
	require.NoError(t, e.ui(actKind, "kind", kindReference))
	e.shows("release-notary")
	require.NoError(t, e.ui(actSave, e.sheet(), map[string]any{"name": "NOTARY", "target": "release-notary", "works": "all"}))
	e.shows("Name only · release-notary")

	out := "  1) 0123456789ABCDEF0123456789ABCDEF01234567 \"Apple Development: Example (ABCDE12345)\"\n     1 valid identities found\n"
	assert.Equal(t, []string{"Apple Development: Example (ABCDE12345)"}, matches(identityLine, []byte(out)))
	assert.Equal(t, []string{"release-notary"}, matches(notaryLine, []byte(`    "acct"<blob>="com.apple.gke.notary.tool.saved-creds.release-notary"`)))
}
