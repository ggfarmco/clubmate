package main

import (
	"maps"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"clubmate/pkg/contract"
)

func TestAnAnswerWaitsForTheOneWhoAsked(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	ask := personAsk{Question: contract.Question{ID: "q1", Workspace: "ws", To: "prs_b", Text: "Refund?", At: at}, Asker: "Nori", Place: "Orders"}
	ended := ask
	ended.End = &askEnd{Title: "@b replied", Text: "Yes", At: at.Add(2 * time.Hour)}
	p := &personNeeds{asks: func(_, person string) []personAsk {
		switch person {
		case "prs_b":
			return []personAsk{ask}
		case "prs_a", contract.PersonOwner:
			return []personAsk{ended}
		}
		return nil
	}}
	spaces := map[string]bool{"ws": true, "quiet": true}
	session := at.Add(3 * time.Hour)
	for person, want := range map[string]string{"prs_b": "Nori · Orders: Refund?", "prs_a": "@b replied · Orders: Yes", contract.PersonOwner: "@b replied · Orders: Yes", "prs_c": ""} {
		got := map[string]workspaceActivity{}
		if person == contract.PersonOwner {
			got["ws"] = workspaceActivity{NeedsYou: 1, Running: 2, Waiting: []waitingRow{{ID: "agt_1", NeedsYouSince: &session}}}
		}
		p.addTo(got, person, maps.Keys(spaces))
		assert.NotContains(t, got, "quiet")
		if want == "" {
			assert.Empty(t, got)
			continue
		}
		act := got["ws"]
		assert.Len(t, act.Waiting, act.NeedsYou)
		assert.Equal(t, want, act.Waiting[0].Title+": "+act.Waiting[0].NeedWords)
		if person == contract.PersonOwner {
			assert.Equal(t, []int{2, 2}, []int{act.NeedsYou, act.Running})
		}
	}
}
