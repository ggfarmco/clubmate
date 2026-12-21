package main

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"clubmate/plugins/internal/agentsapi"
)

func TestLanguageRuleReachesSessionsThatTalkToAgents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		rec  record
		want bool
	}{
		{"root", record{ID: "agt_1"}, true},
		{"child", record{ID: "agt_1", ParentSession: "agt_0"}, true},
		{"factory card", record{ID: "agt_1", Card: &agentsapi.Card{ID: "fc_1"}}, true},
		{"aside", record{ID: "agt_1", ParentSession: "agt_0", Aside: &asideInfo{}}, false},
		{"service", record{ID: "agt_1", SystemPrompt: "x"}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			text := sessionMeta(tt.rec, "", selfParts{}, false, false).SystemPrompt.Append
			if tt.want {
				assert.Contains(t, text, languageRule)
				return
			}
			assert.NotContains(t, text, languageRule)
		})
	}
}
