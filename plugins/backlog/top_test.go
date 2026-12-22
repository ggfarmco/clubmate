package main

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	isdui "clubmate/internal/sdui"
	"clubmate/plugins/internal/backlogapi"
)

func TestTop(t *testing.T) {
	at := time.Date(2026, 12, 20, 18, 20, 0, 0, time.Local)
	boards := []backlogapi.Board{{ID: "fb_1", Title: "Борда", FirstStep: "Analyst"}}
	owners := map[string]owner{
		"agt_run":  {session: true, agent: "claude", status: sessionRunning},
		"agt_ask":  {session: true, agent: "codex", status: "waiting", needsYou: true},
		"agt_node": {session: true, agent: "claude", status: sessionRunning, run: "run_1", runTitle: "Nightly"},
		"agt_gone": {session: true, agent: "claude", stale: true},
	}
	working := func(by string) Task {
		return Task{ID: 7, Status: statusInProgress, ClaimedBy: by, ClaimedAt: at, ClaimedFrom: statusTodo}
	}
	card := func(c BoardCard) Task {
		c.Title, c.Card, c.Number = "Борда", "fc_1", 3
		task := working("Борда · card #3")
		task.Board = &c
		return task
	}
	talk := func(d Discussion) Task {
		d.Session, d.Agent = "agt_run", "Claude"
		return Task{ID: 7, Status: statusTodo, Discussion: &d}
	}
	failed := Task{ID: 7, Status: statusTodo, LastClaimedBy: "agt_gone", Owners: []OwnerMove{{Owner: userOwner, Why: whyCreated}, {Owner: "agt_gone", Why: whyStarted}, {Owner: userOwner, Why: whyStopped, Failure: "exit 1"}}}
	const open = "done wont-do delete"
	for _, tt := range []struct {
		name   string
		task   Task
		boards []backlogapi.Board
		state  stateLine
		ways   string
		more   string
	}{
		{"todo", Task{ID: 7, Status: statusTodo}, boards, stateLine{}, "start* discuss send", open},
		{"idea", Task{ID: 7, Status: statusIdea}, boards, stateLine{}, "start* discuss send", open},
		{"no board", Task{ID: 7, Status: statusTodo}, nil, stateLine{}, "start* discuss", open},
		{"failed last try", failed, boards, stateLine{"Last attempt", "Claude · stopped, exit 1", toneDanger}, "start* discuss send", open},
		{"not now", Task{ID: 7, Status: statusNotNow}, boards, stateLine{}, "send", open},
		{"done", Task{ID: 7, Status: statusDone}, boards, stateLine{}, "", "delete"},
		{"won't do", Task{ID: 7, Status: statusWontDo}, boards, stateLine{}, "", "done delete"},
		{"discussion", talk(Discussion{}), boards, stateLine{"Discussion", "Claude · working", ""}, "open-discussion* end-discussion", open},
		{"the agent asks", talk(Discussion{NeedsYou: true}), boards, stateLine{"Discussion", "Claude · asks you", toneWarning}, "open-discussion* end-discussion", open},
		{"agreed", talk(Discussion{Updated: at}), boards, stateLine{"Discussion", "Claude · task updated Dec 20 18:20", ""}, "open-discussion* work-here send keep", open},
		{"agreed, no board", talk(Discussion{Updated: at}), nil, stateLine{"Discussion", "Claude · task updated Dec 20 18:20", ""}, "open-discussion* work-here keep", open},
		{"on a board", card(BoardCard{State: "Developer · working", Working: true}), boards, stateLine{"Борда · card #3", "Developer · working", ""}, "open-card* return", open},
		{"the card waits", card(BoardCard{State: "Designer · waits for your approval", NeedsYou: true}), boards, stateLine{"Борда · card #3", "Designer · waits for your approval", toneWarning}, "open-card* return", open},
		{"on a board, Factory off", card(BoardCard{State: "Developer · working"}), nil, stateLine{"Борда · card #3", "Factory is off", ""}, "return", open},
		{"in progress", working("agt_run"), boards, stateLine{"In progress", "Claude · working since Dec 20 18:20", ""}, "open-session* take-back", open},
		{"in progress, asks", working("agt_ask"), boards, stateLine{"In progress", "Codex · asks you", toneWarning}, "open-session* take-back", open},
		{"in progress by a run", working("agt_node"), boards, stateLine{"In progress", "Nightly · working since Dec 20 18:20", ""}, "open-session* take-back", open},
		{"in progress by the user", working(userOwner), boards, stateLine{"In progress", "You · since Dec 20 18:20", ""}, "start* send release", open},
		{"in progress by a closed session", working("agt_gone"), boards, stateLine{"In progress", "Claude · session closed", ""}, "start* send take-back", open},
		{"in progress outside Clubmate", working("ci"), boards, stateLine{"In progress", "ci · since Dec 20 18:20", ""}, "take-back", open},
	} {
		t.Run(tt.name, func(t *testing.T) {
			top := topOf(&tt.task, owners, tt.boards, nil)

			assert.Equal(t, tt.ways, wayWords(top.Actions))
			assert.Equal(t, tt.more, wayWords(top.More))
			page := mainView(&tt.task, detail{owners: owners, hasTasks: true, boards: tt.boards, open: backlogapi.WayWontDo})
			require.NoError(t, isdui.Validate(page))
			for _, w := range append(top.Actions, top.More...) {
				_, drawn := findNode(page, w.ID)
				assert.True(t, drawn, w.ID)
			}
			if tt.boards == nil && tt.task.Board == nil {
				raw, err := json.Marshal([]any{page, taskItem(tt.task, rowInfo{owners: owners})})
				require.NoError(t, err)
				assert.NotContains(t, strings.ToLower(string(raw)), "board")
			}
			if tt.state == (stateLine{}) {
				assert.Nil(t, top.State)
				return
			}
			assert.Equal(t, &tt.state, top.State)
		})
	}
}

func TestStopWords(t *testing.T) {
	task := Task{ID: 7, Status: statusInProgress, ClaimedFrom: statusIdea, Board: &BoardCard{Title: "Борда", Card: "fc_1", Number: 3, Working: true, Branch: "factory/3-x"}}
	back := topOf(&task, nil, []backlogapi.Board{{ID: "fb_1"}}, nil).Actions[1].Confirm
	assert.Equal(t, &backlogapi.Confirm{Title: "Return #7 to Idea?", Message: "This stops the agent and closes card #3 on Борда. The task stays open.", Detail: "What is written so far stays on the branch factory/3-x.", Button: "Stop and return", Danger: true}, back)

	task.Board.Working, task.Board.Branch = false, ""
	back = returnWay(&task).Confirm
	assert.Equal(t, &backlogapi.Confirm{Title: "Return #7 to Idea?", Message: "This closes card #3 on Борда. The task stays open.", Button: "Return", Danger: true}, back)
}

func TestSendSaysWhatTheCardGets(t *testing.T) {
	task := Task{ID: 7, Status: statusTodo, Description: "text", Note: "note", Links: []Link{{Kind: linkRelates, Task: 8}}, Attachments: []Attachment{{Kind: attachFile, Ref: "a.md"}, {Kind: attachFile, Ref: "b.md"}}}
	send := sendChoices(task, nil, nil)
	assert.Equal(t, "Description, 1 link, 2 files, a note", send.Includes)
	assert.Equal(t, sendText, send.Text)

	task.Description = strings.Repeat("я", 26400)
	send = sendChoices(task, nil, nil)
	assert.True(t, send.Cut)
	assert.Regexp(t, `^The card gets the first 19,\d{3} of 26,400 characters and a link to the full task\.$`, send.Text)
}

func wayWords(ways []backlogapi.Way) string {
	ids := make([]string, 0, len(ways))
	for _, w := range ways {
		if w.Primary {
			w.ID += "*"
		}
		ids = append(ids, w.ID)
	}
	return strings.Join(ids, " ")
}
