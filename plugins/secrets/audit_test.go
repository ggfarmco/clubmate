package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/testutil"
	"clubmate/pkg/sdui"
)

func (e *testEnv) records(args map[string]any) []Record {
	e.t.Helper()
	var reply auditReply
	require.NoError(e.t, e.user("secrets.audit", args, &reply))
	return reply.Records
}

func (e *testEnv) auditUse(r Record) Record {
	e.t.Helper()
	r, err := e.p.audit(e.t.Context(), r)
	require.NoError(e.t, err)
	return r
}

func TestStoreChangesAreAudited(t *testing.T) {
	e := newEnv(t)
	e.set("GH_TOKEN", "ghp_abcdefgh1234")
	require.NoError(t, e.user("secrets.set", map[string]any{"name": "GH_TOKEN", "value": "ghp_abcdefgh5678", "policy": "auto"}, nil))
	require.NoError(t, e.user("secrets.delete", map[string]any{"name": "GH_TOKEN"}, nil))

	got := e.records(map[string]any{})
	require.Len(t, got, 3)
	for i, want := range []Record{
		{Decision: "deleted"},
		{Decision: "changed", Target: "value replaced, policy: once per session → auto"},
		{Decision: "added"},
	} {
		assert.Equal(t, "change", got[i].Mode)
		assert.Equal(t, "user", got[i].Caller)
		assert.Equal(t, "GH_TOKEN", got[i].Secret)
		assert.Equal(t, want.Decision, got[i].Decision)
		assert.Equal(t, want.Target, got[i].Target)
	}
}

func TestAgentSeesOnlyItsOwnRecordsAndThoseBelow(t *testing.T) {
	e := newEnv(t)
	e.h.on("agents.sessions", func(string, json.RawMessage) (any, error) {
		return []map[string]any{
			{"id": "agt_1"},
			{"id": "agt_2", "parentSession": "agt_1", "status": "closed"},
			{"id": "agt_3", "handoffFrom": "agt_2", "parentSession": ""},
			{"id": "agt_4"},
		}, nil
	})
	for _, s := range []string{"agt_1", "agt_2", "agt_3", "agt_4"} {
		e.auditUse(Record{Session: s, Caller: "session", Secret: "GH_TOKEN", Mode: "run", Decision: "allowed"})
	}
	var reply auditReply
	require.NoError(t, e.agent("secrets.audit", "agt_1", map[string]any{}, &reply))
	var got []string
	for _, r := range reply.Records {
		got = append(got, r.Session)
	}
	assert.Equal(t, []string{"agt_3", "agt_2", "agt_1"}, got)

	require.NoError(t, e.agent("secrets.audit", "agt_4", map[string]any{"session": "agt_1"}, &reply))
	assert.Empty(t, reply.Records)
	require.ErrorIs(t, e.agent("secrets.audit-export", "agt_1", map[string]any{"path": "/tmp/x"}, nil), errUserOnly)
}

func TestAuditSurvivesRestartAndAFinishedUseIsOneRecord(t *testing.T) {
	e := newEnv(t)
	first := e.auditUse(Record{Secret: "A", Mode: "run", Decision: "allowed"})
	e.auditUse(Record{Secret: "B", Mode: "run", Decision: "denied"})
	first.Result, first.DurationMS = "exit 0", 1200
	require.NoError(t, e.p.finish(t.Context(), first))
	e.restart()
	got := e.records(map[string]any{})
	require.Len(t, got, 2)
	assert.Equal(t, "B", got[0].Secret)
	assert.Equal(t, "A", got[1].Secret)
	assert.Equal(t, "exit 0", got[1].Result)
	assert.EqualValues(t, 1200, got[1].DurationMS)
}

func TestAuditFiltersAndPages(t *testing.T) {
	e := newEnv(t)
	start := time.Date(2026, 12, 20, 23, 0, 0, 0, time.UTC)
	for i := range 6 {
		name := []string{"A", "B"}[i%2]
		e.auditUse(Record{At: start.Add(time.Duration(i) * 30 * time.Minute), Secret: name, Mode: "run", Decision: "allowed"})
	}
	var page auditReply
	require.NoError(t, e.user("secrets.audit", map[string]any{"limit": 4}, &page))
	require.Len(t, page.Records, 4)
	assert.Equal(t, 2, page.More)
	var last auditReply
	require.NoError(t, e.user("secrets.audit", map[string]any{"limit": 4, "before": page.Records[3].ID}, &last))
	require.Len(t, last.Records, 2)
	assert.Zero(t, last.More)
	assert.Len(t, e.records(map[string]any{"secret": "B"}), 3)
	assert.Len(t, e.records(map[string]any{"since": start.Add(time.Hour).Format(time.RFC3339)}), 4)
	assert.Empty(t, e.records(map[string]any{"decision": "denied"}))
}

func TestPruneDropsOldRecords(t *testing.T) {
	e := newEnv(t)
	now := time.Now()
	e.auditUse(Record{At: now.AddDate(0, 0, -91), Secret: "OLD", Mode: "run"})
	e.auditUse(Record{At: now.AddDate(0, 0, -89), Secret: "KEPT", Mode: "run"})
	e.restart()
	testutil.Eventually(t, func() bool { return len(e.records(map[string]any{})) == 1 }, 5*time.Second)
	assert.Equal(t, "KEPT", e.records(map[string]any{})[0].Secret)
}

func TestExportWritesJSONLinesAndKeepsAnExistingFile(t *testing.T) {
	e := newEnv(t)
	e.auditUse(Record{Secret: "A", Mode: "run", Decision: "allowed"})
	e.auditUse(Record{Secret: "B", Mode: "run", Decision: "allowed"})
	path := filepath.Join(t.TempDir(), "audit.jsonl")
	var reply exportReply
	require.NoError(t, e.user("secrets.audit-export", map[string]any{"path": path}, &reply))
	assert.Equal(t, 2, reply.Records)
	raw, err := os.ReadFile(path)
	require.NoError(t, err)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	require.Len(t, lines, 2)
	var r Record
	require.NoError(t, json.Unmarshal([]byte(lines[0]), &r))
	assert.Equal(t, "A", r.Secret)
	require.Error(t, e.user("secrets.audit-export", map[string]any{"path": path}, nil))
	require.Error(t, e.user("secrets.audit-export", map[string]any{"path": "audit.jsonl"}, nil))
}

func TestACutLineDoesNotHideTheNextRecord(t *testing.T) {
	e := newEnv(t)
	first := e.auditUse(Record{Secret: "A", Mode: "run", Decision: "allowed"})
	f, err := os.OpenFile(filepath.Join(e.p.auditDir, first.At.Format(time.DateOnly)+auditFileExt), os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	_, err = f.WriteString(`{"id":"cut`)
	require.NoError(t, errors.Join(err, f.Close()))

	e.auditUse(Record{At: first.At, Secret: "B", Mode: "run", Decision: "allowed"})

	assert.Len(t, e.records(map[string]any{}), 2)
}

func TestTheAuditPagesCountOldDaysOnceAndFollowTheLog(t *testing.T) {
	e := newEnv(t)
	now := time.Now().UTC()
	old := e.auditUse(Record{At: now.AddDate(0, 0, -3), Secret: "A", Session: agt1, SessionTitle: "Old", Mode: "run", Decision: "allowed"})
	for i := range 3 {
		e.auditUse(Record{At: now.Add(time.Duration(i) * time.Microsecond), Secret: "B", Mode: "run", Decision: "denied"})
	}
	count := func(v auditView) (int, []string) {
		pg, err := e.p.auditPage(t.Context(), v)
		require.NoError(t, err)
		var ids []string
		for _, r := range pg.records {
			ids = append(ids, r.Secret+" "+r.Result)
		}
		assert.Equal(t, []string{"A", "B"}, pg.secrets)
		assert.Equal(t, []sdui.Option{{Value: agt1, Label: "Old"}}, pg.sessions)
		return pg.total, ids
	}

	total, ids := count(auditView{limit: 2})
	assert.Equal(t, 4, total)
	assert.Equal(t, []string{"B ", "B "}, ids)
	old.Result = "exit 0"
	require.NoError(t, e.p.finish(t.Context(), old))
	total, ids = count(auditView{secret: "A", decision: decisionAllowed, limit: 2})
	assert.Equal(t, 1, total)
	assert.Equal(t, []string{"A exit 0"}, ids)

	pg, err := e.p.trailPage(t.Context(), trailView{tab: trailDenied, limit: 1, record: old.ID})
	require.NoError(t, err)
	assert.Equal(t, 2, pg.left)
	assert.Equal(t, "exit 0", pg.record.Result)
}
