package main

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestAGoodTurnOfAnySessionEndsTheStoredLimitOfItsRuntime(t *testing.T) {
	now := time.Now()
	refused, until := now.Add(-time.Hour), now.Add(10*time.Hour)
	for name, tc := range map[string]struct {
		limit  string
		served agentsapi.Served
		free   bool
	}{
		"a turn after the refusal":             {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeClaude, Model: "Haiku 5.5", Since: now}, true},
		"a turn that began before the refusal": {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeClaude, Model: "Haiku 5.5", Since: refused.Add(-time.Minute)}, false},
		"another runtime":                      {agentsapi.LimitWeekly, agentsapi.Served{Runtime: runtimeCodex, Since: now}, false},
		"another model than the limit names":   {"Fable", agentsapi.Served{Runtime: runtimeClaude, Model: "Opus 5.6", Since: now}, false},
		"the model that the limit names":       {"Fable", agentsapi.Served{Runtime: runtimeClaude, Model: "Fable 5.2", Since: now}, true},
	} {
		t.Run(name, func(t *testing.T) {
			h, e, _ := handedOff(t, "fc_1")
			waits := agentsapi.Session{ID: oldSession, Status: statusError, LimitWait: &agentsapi.LimitWait{At: until, Name: tc.limit, Since: refused}}
			h.shows(waits)
			e.update("fs_1", func(st *runState) { st.Runtime = runtimeClaude })
			e.refresh(t.Context(), oldSession)
			require.False(t, e.Capacity(runtimeClaude, "").Free)

			e.busEvent(t.Context(), bus(agentsapi.TopicTurn, agentsapi.Turn{Workspace: "other", Session: "agt_other", Status: statusDone, Served: &tc.served}))
			assert.Equal(t, tc.free, e.Capacity(runtimeClaude, "").Free)

			again := newLocalExecutor(h, time.Now)
			t.Cleanup(again.close)
			require.NoError(t, again.load(t.Context()))
			again.update("fs_1", func(st *runState) { st.Runtime = runtimeClaude })
			again.refresh(t.Context(), oldSession)
			assert.Equal(t, tc.free, again.Capacity(runtimeClaude, "").Free, "after a restart")

			waits.LimitWait = &agentsapi.LimitWait{At: until, Name: tc.limit, Since: now.Add(time.Minute)}
			h.shows(waits)
			again.refresh(t.Context(), oldSession)
			assert.False(t, again.Capacity(runtimeClaude, "").Free, "a new refusal")
		})
	}
}

// A limit holds the models and the account of its quota, and only a good turn of the refused model on that account ends it.
func TestALimitHoldsItsModelsAndItsAccount(t *testing.T) {
	now := time.Now()
	const a, b, main, spark = "gpt-6-spark", "gpt-6-astra", "", "q-spark"
	refusal := func(quota, account, refused string, models ...string) *agentsapi.LimitWait {
		return &agentsapi.LimitWait{At: now.Add(10 * time.Hour), Since: now, LimitOf: agentsapi.LimitOf{Quota: quota, Account: account, Models: models, Refused: refused}}
	}
	named := refusal(spark, "one", "Spark", a, "Spark")
	whole := refusal("q-main", "one", "Spark")
	turn := func(model, account string) *agentsapi.Served {
		return &agentsapi.Served{Runtime: runtimeCodex, Model: model, Account: account, Since: now.Add(time.Minute)}
	}
	for name, tc := range map[string]struct {
		wait    *agentsapi.LimitWait
		account string
		byDef   string
		served  *agentsapi.Served
		// held is for the model A, the model B and a run with no model.
		held [3]bool
	}{
		"a named quota":                          {named, "one", b, nil, [3]bool{true, false, false}},
		"the default is the refused model":       {named, "one", a, nil, [3]bool{true, false, true}},
		"the default is not known":               {named, "one", main, nil, [3]bool{true, false, true}},
		"the main quota":                         {whole, "one", b, nil, [3]bool{true, true, true}},
		"the account is not known":               {named, "", b, nil, [3]bool{true, false, false}},
		"the second account":                     {whole, "two", b, nil, [3]bool{false, false, false}},
		"a good turn of B":                       {named, "one", b, turn("Astra", "one"), [3]bool{true, false, false}},
		"a good turn of A on another account":    {named, "one", b, turn("Spark", "two"), [3]bool{true, false, false}},
		"a good turn of A on no known account":   {named, "one", b, turn("Spark", ""), [3]bool{true, false, false}},
		"a good turn of A on the account":        {named, "one", b, turn("Spark", "one"), [3]bool{}},
		"the main quota, a good turn of B":       {whole, "one", b, turn("Astra", "one"), [3]bool{true, true, true}},
		"a record from before holds each model":  {refusal("", "", ""), "one", b, nil, [3]bool{true, true, true}},
		"a record from before, a good turn of B": {refusal("", "", ""), "one", b, turn("Astra", "one"), [3]bool{}},
	} {
		t.Run(name, func(t *testing.T) {
			h, e, _ := handedOff(t, "fc_1")
			signedIn := func(e *localExecutor, account string) {
				e.busEvent(t.Context(), bus(agentsapi.TopicUsage, agentsapi.Usage{Accounts: map[string]string{runtimeCodex: account}}))
				e.mu.Lock()
				e.models["w"] = modelsEntry{at: now, runtimes: []RuntimeInfo{{Name: runtimeCodex, Default: tc.byDef}}}
				e.mu.Unlock()
			}
			held := func(e *localExecutor) (out [3]bool) {
				for i, model := range []string{a, b, ""} {
					c := e.Capacity(runtimeCodex, model)
					out[i] = !c.Free
					if c.Limit != nil {
						assert.Empty(t, c.Limit.LimitOf, "a card is for guests too, so it names no account")
					}
				}
				return out
			}
			signedIn(e, tc.account)
			e.update("fs_1", func(st *runState) { st.Runtime = runtimeCodex })
			h.shows(agentsapi.Session{ID: oldSession, Status: statusError, LimitWait: tc.wait})
			e.refresh(t.Context(), oldSession)
			e.busEvent(t.Context(), bus(agentsapi.TopicTurn, agentsapi.Turn{Workspace: "other", Session: "agt_other", Status: statusDone, Served: tc.served}))
			assert.Equal(t, tc.held, held(e))

			again := newLocalExecutor(h, time.Now)
			t.Cleanup(again.close)
			require.NoError(t, again.load(t.Context()))
			signedIn(again, tc.account)
			assert.Equal(t, tc.held, held(again), "after a restart")
			if tc.account == "two" {
				signedIn(again, "one")
				assert.Equal(t, [3]bool{true, true, true}, held(again), "the limit of the first account stays")
			}
		})
	}
}

func TestTheEndOfAWaitDropsTheLimitOfItsQuotaOnly(t *testing.T) {
	h, e, _ := handedOff(t, "fc_1")
	e.update("fs_1", func(st *runState) { st.Runtime = runtimeCodex })
	shows := func(quota, model string) {
		row := agentsapi.Session{ID: oldSession, Status: statusError}
		if quota != "" {
			row.LimitWait = &agentsapi.LimitWait{At: time.Now().Add(time.Hour), Since: time.Now(), LimitOf: agentsapi.LimitOf{Quota: quota, Account: quota, Models: []string{model}, Refused: model}}
		}
		h.shows(row)
		e.refresh(t.Context(), oldSession)
	}
	shows("q1", "one")
	shows("q2", "two")
	shows("", "")
	assert.False(t, e.Capacity(runtimeCodex, "one").Free)
	assert.True(t, e.Capacity(runtimeCodex, "two").Free)
}
