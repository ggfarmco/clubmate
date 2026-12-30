package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/limits"
)

type noSpend struct{ quotaCore }

func (noSpend) spendTree() limits.Tree { return nil }

func TestOnlyTheOwnerAndThePluginsSeeWhatTheAccountsUsed(t *testing.T) {
	t.Parallel()
	used := 50
	q := quotaDesk{usage: &limits.Tracker{}, core: noSpend{}}
	q.usage.Observe("codex", []harness.Quota{{Account: "a@example.com", Windows: []harness.Window{{Minutes: 300, Used: &used}}}})
	by := func(kind, person string) contract.Subject { return contract.Subject{Kind: kind, Person: person} }
	for name, tc := range map[string]struct {
		cmd  pluginsdk.CommandRun
		sees bool
	}{
		"the owner":            {pluginsdk.CommandRun{Via: pluginsdk.ViaCore, By: by(contract.KindApp, contract.PersonOwner)}, true},
		"the owner's phone":    {pluginsdk.CommandRun{Via: pluginsdk.ViaRemote, By: by(contract.KindApp, contract.PersonOwner)}, true},
		"a plugin":             {pluginsdk.CommandRun{Via: "factory", By: by(contract.KindPlugin, "")}, true},
		"a guest":              {pluginsdk.CommandRun{Via: pluginsdk.ViaRemote, By: by(contract.KindApp, "guest")}, false},
		"an agent":             {pluginsdk.CommandRun{Agent: true, Via: pluginsdk.ViaCore, By: by(contract.KindApp, contract.PersonOwner)}, false},
		"an agent of a plugin": {pluginsdk.CommandRun{Agent: true, Via: "factory", By: by(contract.KindPlugin, "")}, false},
	} {
		t.Run(name, func(t *testing.T) {
			raw, err := json.Marshal(q.report(tc.cmd))
			require.NoError(t, err)
			assert.NotContains(t, string(raw), "a@example.com")
			if tc.sees {
				assert.Contains(t, string(raw), `"used":50`)
				return
			}
			assert.JSONEq(t, `{"windows":{},"quotas":[],"accounts":{},"sessions":{}}`, string(raw))
		})
	}
}
