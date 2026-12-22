package main

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/plugins/internal/agentsapi"
)

func TestANumberLinksTheCardOrTheTaskItNames(t *testing.T) {
	t.Parallel()
	mic, settings := cardLink{ID: "fc_7", Title: "Mic crash"}, cardLink{ID: "fc_9", Title: "Settings"}
	found := numbered{
		tasks: map[int]string{7: "Old task", 9: "Triggers", 601: "Number search"},
		cards: map[int]cardLink{7: mic, 9: settings},
	}
	for name, tc := range map[string]struct {
		text  string
		card  bool
		tasks map[string]string
		cards map[string]cardLink
	}{
		"card session":            {text: "#9 went on, see #601.", card: true, tasks: map[string]string{"601": "Number search"}, cards: map[string]cardLink{"9": settings}},
		"card session, task word": {text: "It comes from backlog task #9.", card: true, tasks: map[string]string{"9": "Triggers"}},
		"card word":               {text: "Карточка **#7** ждёт, #9 тоже, задача #601 нет.", tasks: map[string]string{"601": "Number search"}, cards: map[string]cardLink{"7": mic}},
		"card list":               {text: "Cards #7, #9 wait.", cards: map[string]cardLink{"7": mic, "9": settings}},
		"card then task":          {text: "Карточка #7 и задача #9 ждут.", card: true, tasks: map[string]string{"9": "Triggers"}, cards: map[string]cardLink{"7": mic}},
		"task then card":          {text: "Task #9, card #7.", tasks: map[string]string{"9": "Triggers"}, cards: map[string]cardLink{"7": mic}},
		"no word and both exist":  {text: "Filed #9 and #601.", tasks: map[string]string{"601": "Number search"}},
		"both words":              {text: "Card #9 came from task #9."},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			text, err := json.Marshal(tc.text)
			require.NoError(t, err)
			s, _ := seqSession(t, seqPrompt, `{"turn":1,"seq":2,"kind":"session/update","payload":{"sessionUpdate":"agent_message_chunk","messageId":"m1","content":{"type":"text","text":`+string(text)+`}}}`, `{"turn":1,"seq":3,"kind":"turn_end","payload":{}}`)
			if tc.card {
				s.rec.Card = &agentsapi.Card{ID: "fc_9", Number: 9}
			}
			s.view(0)

			s.setNumbered(found)

			entries := s.view(0).Entries
			last := entries[len(entries)-1]
			assert.Equal(t, tc.tasks, last.TaskLinks)
			assert.Equal(t, tc.cards, last.CardLinks)
		})
	}
}
