package main

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	internalsdui "clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/agents/acp"
	"clubmate/plugins/internal/agentsapi"
)

func TestSuggestChatOrder(t *testing.T) {
	t.Parallel()
	now := time.Unix(100, 0)
	opener := record{ID: "agt_op", UpdatedAt: now}
	recipient := record{ID: "agt_rc", UpdatedAt: now.Add(-time.Minute)}
	stored := record{ID: "agt_st", UpdatedAt: now.Add(-2 * time.Minute)}
	newest := record{ID: "agt_nw", UpdatedAt: now.Add(time.Minute)}
	step := record{ID: "agt_gs", Run: &agentsapi.Run{ID: "gr_1"}, UpdatedAt: now.Add(time.Hour)}
	service := record{ID: "agt_sv", SystemPrompt: "review", UpdatedAt: now.Add(2 * time.Hour)}
	closed := func(r record) record { r.Status = statusClosed; return r }
	code := chatContext{Slot: codeSlot, Key: "code:/r", Root: "/r"}
	rev := &reviewRef{ID: "rv_1", Opener: opener.ID, Recipient: recipient.ID}
	cases := []struct {
		name   string
		recs   []record
		cc     chatContext
		rev    *reviewRef
		sid    string
		reason string
	}{
		{"review opener", []record{opener, recipient, stored, newest, step}, code, rev, opener.ID, reasonOpener},
		{"opener closed", []record{closed(opener), recipient, stored, newest}, code, rev, recipient.ID, reasonRecipient},
		{"no review", []record{opener, recipient, stored, newest}, code, nil, stored.ID, reasonLast},
		{"wiki ignores the review", []record{opener, stored}, chatContext{Slot: wikiChatSlot, Key: wikiChatContext}, rev, stored.ID, reasonLast},
		{"stored closed", []record{opener, closed(stored), newest, step, service}, code, nil, newest.ID, reasonNewest},
		{"only service sessions", []record{step, service}, code, nil, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			sid, reason := suggestChat(c.recs, c.cc, chatEntry{Session: stored.ID}, c.rev)
			assert.Equal(t, []string{c.sid, c.reason}, []string{sid, reason})
		})
	}
}

func TestColumnPicksTheNewestSessionOfItsWorktree(t *testing.T) {
	t.Parallel()
	at := func(minute int) time.Time { return time.Unix(int64(60*minute), 0) }
	recs := []record{
		{ID: "agt_old", Worktree: "/r", UpdatedAt: at(1)},
		{ID: "agt_home", UpdatedAt: at(2)},
		{ID: "agt_gate", Worktree: "/r", SystemPrompt: "review", UpdatedAt: at(3)},
		{ID: "agt_aside", Worktree: "/r", Aside: &asideInfo{}, UpdatedAt: at(4)},
		{ID: "agt_side", Worktree: "/r/side", UpdatedAt: at(5)},
	}

	rec, ok := columnPick(recs, chatContext{Slot: codeSlot, Root: "/r", Home: "/r", Scratch: true}, chatEntry{Session: "agt_side"})

	assert.Equal(t, []any{"agt_home", true}, []any{rec.ID, ok})
}

func TestPickerViewRows(t *testing.T) {
	t.Parallel()
	now := time.Now()
	recs := []record{
		{ID: "agt_1", Title: "Fix login", Worktree: "/r", Status: statusDone, UpdatedAt: now.Add(-time.Hour)},
		{ID: "agt_2", Title: "Docs", Worktree: "/r/.worktrees/docs", Status: statusWaiting, UpdatedAt: now},
		{ID: "agt_4", Title: "Gate review", Worktree: "/r", Status: statusDone, SystemPrompt: "review", UpdatedAt: now},
		{ID: "agt_3", Worktree: "/r", Status: statusClosed, UpdatedAt: now},
	}
	pk := chatPicker{Workspace: "shop", Root: "/r", Recs: recs, Suggested: "agt_1", Reason: reasonLast, NewLabel: newSessionLabel, NewNote: "Starts on main", Now: now}

	tree := pickerView(pk)
	require.NoError(t, internalsdui.Validate(tree))

	list := nodesOf(tree, "list")[0]
	items := list.Props["items"].([]sdui.Item)
	assert.Equal(t, []sdui.Item{
		{ID: suggestedRow, Label: suggestedLabel, Section: true},
		{ID: "agt_1", Label: "Fix login", Icon: statusIcons[statusDone], Caption: "last used here · 1h"},
		{ID: openInRow, Label: "Open in shop", Detail: "1", Section: true},
		{ID: "agt_2", Label: "Docs", Icon: statusIcons[statusWaiting], Tone: "warning", Badge: needsYouBadge, Caption: "docs · now"},
	}, items)
	assert.Equal(t, []any{"agt_1", sdui.ListFilter{Placeholder: filterHint, MinRows: filterMinRows}}, []any{list.Props["focus"], list.Props["filter"]})
	assert.Equal(t, []any{"keys", []string{newKey}, actChatNew, pickerHints}, []any{tree.Type, tree.Props["keys"], tree.Props["action"], tree.Props["hints"]})
	add := buttonsOf(tree, actChatNew)[0]
	assert.Equal(t, []any{newSessionLabel, sdui.VariantSecondary, newKey, true}, []any{add.Props["label"], add.Props["variant"], add.Props["hint"], add.Props["fill"]})
	assert.Equal(t, sdui.ClientHideChat, nodesOf(tree, "button")[0].Props["clientAction"])

	pk.Recs = recs[2:]
	pk.Suggested = ""
	tree = pickerView(pk)
	require.NoError(t, internalsdui.Validate(tree))
	empty := nodesOf(tree, "empty")[0]
	assert.Equal(t, []any{"No open sessions in shop", "A new session starts on main.", closedStay, sectionID}, []any{empty.Props["title"], empty.Props["text"], empty.Props["note"], empty.Props["noteSection"]})
	assert.Equal(t, []any{sdui.VariantPrimary, nil}, []any{buttonsOf(tree, actChatNew)[0].Props["variant"], buttonsOf(tree, actChatNew)[0].Props["fill"]})
	assert.Equal(t, pickerTitle, nodesOf(tree, "text")[0].Props["text"])
	assert.Equal(t, emptyHints, tree.Props["hints"])
}

func TestNewSessionCaptions(t *testing.T) {
	t.Parallel()
	rev := &reviewRef{Base: "1cd7f025ff2e47614a70d3a578a96552469fadeb", Head: "feat/send"}
	assert.Equal(t, []string{
		"Starts on feat/send with this review",
		"Starts on feat/send and sees send.go",
		"Starts on main and sees the page Roadmap",
		"Starts on main",
	}, []string{
		newSessionNote("feat/send", "/r/api/send.go", rev, nil),
		newSessionNote("feat/send", "/r/api/send.go", nil, nil),
		newSessionNote("main", "", nil, &wikiPage{Title: "Roadmap"}),
		newSessionNote("main", "", nil, nil),
	})
}

func TestReviewChipNamesTheHeadBranch(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Review feat/send", reviewChipLabel(reviewRef{Base: "main", Head: "1cd7f025ff2e47614a70d3a578a96552469fadeb"}, "feat/send"))
	assert.Equal(t, "Review feat/x", reviewChipLabel(reviewRef{Base: "main", Head: "feat/x"}, "feat/send"))
}

func TestPanelReviewIsPerWorktree(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), reviews: newReviewBoard()}
	raw, err := json.Marshal(reviewPayload{WorkspaceID: "ws", ID: "rv_1", Worktree: "/r/a", Base: "main"})
	require.NoError(t, err)
	a.reviews.apply(raw)
	a.setCurrentReview(currentReview{WorkspaceID: "ws", Worktree: "/r/a", ID: "rv_1"})

	a.setCurrentReview(currentReview{WorkspaceID: "ws", Worktree: "/r/b", ID: ""})

	rev := a.panelReview("ws", chatContext{Slot: codeSlot, Root: "/r/a"})
	require.NotNil(t, rev)
	assert.Equal(t, "rv_1", rev.ID)
	assert.Nil(t, a.panelReview("ws", chatContext{Slot: codeSlot, Root: "/r/b"}))
}

func TestPanelContextLivesInTheComposer(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, AgentSessionID: "s1", Status: statusDone}
	sc := screen{View: transcriptView{Session: rec, Entries: []*entry{{Kind: entryUser, ID: "u1", Text: "hi"}}}, Composer: "agt_1/composer/0"}
	chip := contextChip{chip: sdui.Attachment{ID: "ctx/page", Kind: "page", Path: "Roadmap page", Context: true, Removable: true}, att: attachment{Kind: "page", Path: "Roadmap page", Text: "page note"}}
	st := &sessionUI{}
	render := func() sdui.Node {
		s := sc
		if st.context {
			s.Context = &contextScreen{Problem: noContextLog, Selected: st.contextSelected, Open: st.contextOpen, Worktree: "/r"}
		}
		tree := codeView([]record{rec}, s, codePanel{Wiki: true, Back: backButton(), Chips: []contextChip{chip}})
		require.NoError(t, internalsdui.Validate(tree))
		return tree
	}

	tree := render()
	assert.Empty(t, buttonsOf(tree, actContext))
	assert.Equal(t, contextLabel, nodesOf(tree, "composer")[0].Props["context"])
	row := barOf(t, tree)
	assert.Equal(t, []string{chatBackNode, chatHideNode}, []string{row.Children[0].ID, row.Children[len(row.Children)-1].ID})

	st.contextOpen = map[string]bool{ctxChat: false}
	st.contextEvent(actContext, "ctx/page")
	tree = render()
	assert.Empty(t, buttonsOf(tree, actContext))
	assert.Equal(t, transcriptLabel, nodesOf(tree, "composer")[0].Props["context"])
	groups := nodesOf(tree, "tree")[0].Props["items"].([]sdui.TreeItem)
	assert.Equal(t, []any{1, ctxGroup + ctxChat, true, ctxChatItem + "ctx/page"}, []any{len(groups), groups[0].ID, groups[0].Expanded, nodesOf(tree, "tree")[0].Props["selected"]})
	assert.Equal(t, "page note", nodesOf(tree, "markdown")[0].Props["text"])
	assert.Contains(t, texts(tree), noContextLog)
}

func TestPanelContextDetailKeepsAWayBackWithoutChips(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Worktree: "/r", Agent: agentClaude, AgentSessionID: "s1", Status: statusDone}
	sc := screen{View: transcriptView{Session: rec}, Composer: "agt_1/composer/0", Context: &contextScreen{Problem: noContextLog, Selected: ctxChatItem + "ctx/page"}}

	tree := codeView([]record{rec}, sc, codePanel{Wiki: true, Back: backButton()})

	require.NoError(t, internalsdui.Validate(tree))
	assert.Len(t, nodesOf(tree, "empty"), 1)
	assert.Equal(t, transcriptLabel, nodesOf(tree, "composer")[0].Props["context"])
}

func TestScratchColumnHeaderHasStopWhileRunning(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Title: "Fix login", Worktree: "/r", Agent: agentClaude, AgentSessionID: "s1", Status: statusRunning, HandoffFrom: "agt_0"}
	sc := screen{
		View:         transcriptView{Session: rec, Entries: []*entry{{Kind: entryUser, ID: "u1", Text: "hi"}}},
		Composer:     "agt_1/composer/0",
		EditorReview: reviewDiffview,
		Parent:       "Orchestrator",
		ForkedFrom:   "agt_2",
		Review:       &reviewProgress{ID: "rv_1"},
		Attachments:  []pendingAttachment{{ID: "a1", attachment: attachment{Kind: "file", Path: "/r/main.go"}}},
	}
	menu := []sdui.HeaderSession{{ID: "agt_1", Label: "Fix login", Icon: "play.circle"}}

	tree := codeView([]record{rec}, sc, codePanel{Sessions: menu})

	require.NoError(t, internalsdui.Validate(tree))
	head := nodesOf(tree, "header")[0]
	assert.Equal(t, []any{"Fix login", true, statusRunning, menu, actChatPick, actChatNew}, []any{head.Props["title"], head.Props["compact"], head.Props["status"], head.Props["sessions"], head.Props["sessionsAction"], head.Props["sessionsNew"]})
	var ids []string
	for _, b := range nodesOf(head, "button") {
		ids = append(ids, b.ID)
	}
	assert.Equal(t, []string{"agt_1/stop", "agt_1/" + contextNode + "/toggle", chatHideNode}, ids)
	assert.NotContains(t, buttonsOf(tree, actStop)[0].Props, "iconOnly")
	assert.Equal(t, true, nodesOf(head, "button")[2].Props["corner"])
	assert.NotContains(t, nodesOf(tree, "composer")[0].Props, "context")

	rec.Status = statusIdle
	sc.View.Session = rec
	tree = codeView([]record{rec}, sc, codePanel{})
	assert.Empty(t, buttonsOf(tree, actStop))
}

func TestAsideHeaderFitsTheNameTag(t *testing.T) {
	t.Parallel()
	rec := record{ID: "agt_1", Status: statusWaiting, Aside: &asideInfo{}}

	tree := asideHeader(screen{View: transcriptView{Session: rec}})

	require.NoError(t, internalsdui.Validate(tree))
	assert.Equal(t, true, tree.Props["compact"])
	assert.True(t, tree.Props["badges"].([]sdui.HeaderBadge)[0].Waits)
	assert.Equal(t, true, buttonsOf(tree, actSendBackOpen)[0].Props["rest"])
}

func TestPanelHideClickIsIgnored(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), reviews: newReviewBoard()}

	assert.NoError(t, a.act(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws", Slot: wikiChatSlot, NodeID: chatHideNode, Action: "click"}))
}

func barOf(t *testing.T, n sdui.Node) sdui.Node {
	t.Helper()
	for _, s := range nodesOf(n, "stack") {
		if s.Props["inset"] == sdui.InsetBar {
			return s
		}
	}
	t.Fatal("no bar")
	return sdui.Node{}
}

func buttonsOf(n sdui.Node, action string) []sdui.Node {
	var out []sdui.Node
	for _, b := range nodesOf(n, "button") {
		if b.Props["action"] == action {
			out = append(out, b)
		}
	}
	return out
}

func TestContextChipsShowInTheSentMessage(t *testing.T) {
	t.Parallel()
	atts := []attachment{
		{Kind: "review", Path: "Review feat/x", Text: fmt.Sprintf(reviewNote, "0123456789abcdef0123456789abcdef01234567", "feat/x", "/r")},
		{Kind: "page", Path: "Roadmap page", Text: fmt.Sprintf(pageNote, "Roadmap", "shop/roadmap")},
	}
	var content []json.RawMessage
	for _, b := range promptBlocks(promptArgs{Text: "what next?", Attachments: atts}, "/r", acp.PromptCapabilities{}) {
		raw, err := json.Marshal(b)
		require.NoError(t, err)
		content = append(content, raw)
	}

	assert.Equal(t, []sdui.Attachment{{Kind: "review", Path: "Review feat/x"}, {Kind: "page", Path: "Roadmap page"}}, promptAttachments(content, "/r"))
}

func TestRemovedChipComesBackForNewContent(t *testing.T) {
	t.Parallel()
	a := &app{uiState: newUIState(), reviews: newReviewBoard()}
	for _, p := range []reviewPayload{{WorkspaceID: "ws", ID: "rv_1", Worktree: "/r", Base: "main"}, {WorkspaceID: "ws", ID: "rv_2", Worktree: "/r", Base: "dev"}} {
		raw, err := json.Marshal(p)
		require.NoError(t, err)
		a.reviews.apply(raw)
	}
	cc := chatContext{Slot: codeSlot, Root: "/r"}
	rec := record{ID: "agt_1", Worktree: "/r"}
	a.setCurrentReview(currentReview{WorkspaceID: "ws", Worktree: "/r", ID: "rv_1"})
	chips := a.contextChips("ws", cc, rec, "feat/x")
	require.Len(t, chips, 1)
	a.sessionState("ws", rec.ID).contextOff = map[string]string{chips[0].chip.ID: chips[0].content()}
	require.Empty(t, a.shownChips("ws", cc, rec, "feat/x"))

	a.setCurrentReview(currentReview{WorkspaceID: "ws", Worktree: "/r", ID: "rv_2"})

	shown := a.shownChips("ws", cc, rec, "feat/x")
	require.Len(t, shown, 1)
	assert.Equal(t, fmt.Sprintf(reviewNote, "dev", "feat/x", "/r"), shown[0].att.Text)
}
