package graphs

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"clubmate/internal/sdui"
	"clubmate/pkg/pluginsdk"
	sdk "clubmate/pkg/sdui"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/shortcuttest"
)

func TestViewShortcutsDeclared(t *testing.T) {
	running := &Run{ID: "gr_1", Title: "Review loop", Status: statusRunning, Nodes: []RunNode{{ID: "coder", Role: "Coder", Start: true, Session: "agt_1"}}}
	stopped := &Run{ID: "gr_2", Title: "Review loop", Status: statusStopped}
	t.Chdir("..")
	shortcuttest.RequireDeclared(t, mainView(running, map[string]agentsapi.Session{"agt_1": {ID: "agt_1", Status: "waiting"}}, runExtras{}), mainView(stopped, nil, runExtras{}), graphView(graphFile{Name: "review-loop"}, nil, draft{}, "", trustView{}, nodeDetail{}), helpView(nil))
}

func showNodes(t *testing.T, a *app, r *Run) map[string]shownNode {
	t.Helper()
	out, err := a.command(t.Context(), nil, pluginsdk.CommandRun{ID: "agents.graph-show", WorkspaceID: "ws1", Args: json.RawMessage(`{"id":"` + r.ID + `"}`)})
	require.NoError(t, err)
	nodes := map[string]shownNode{}
	for _, n := range out.(shownRun).Nodes {
		nodes[n.ID] = n
	}
	return nodes
}

func TestStepSec_A1_ShowCarriesAudit(t *testing.T) {
	a, _, p, r := approvalApp(t, "auto", "Bash(make test)")
	p.results = []stepResult{{ExitCode: 1, Tail: "FAIL"}}
	turnDone(t, a, "agt_1", 1)
	st := showNodes(t, a, r)["tests"]
	assert.Equal(t, outFail, st.Status)
	require.NotNil(t, st.Last)
	assert.Equal(t, "make test", st.Last.Command)
	assert.Equal(t, "/wt/coder", st.Last.Dir)
	assert.Equal(t, "rule Bash(make test)", st.Last.AllowedBy)
	require.NotNil(t, st.Last.ExitCode)
	assert.Equal(t, 1, *st.Last.ExitCode)
	assert.Equal(t, "FAIL", st.Last.Tail)
}

func runView(t *testing.T, a *app, id string) sdk.Node {
	t.Helper()
	a.mu.Lock()
	r := cloneRun(a.runs[id])
	a.mu.Unlock()
	view := mainView(r, nil, a.extras(r))
	require.NoError(t, sdui.Validate(view))
	return view
}

func graphChildren(view sdk.Node) []sdk.Node {
	return view.Children[2].Children
}

func TestApprovalCard(t *testing.T) {
	a, _, _, r := approvalApp(t, "default")
	a.runs[r.ID].Spec.node("tests").In = inMain
	turnDone(t, a, "agt_1", 1)
	view := runView(t, a, r.ID)
	assert.Equal(t, []sdk.HeaderBadge{{Text: "waiting for you", Tone: "warning"}}, view.Children[0].Props["badges"])
	require.Len(t, view.Children[0].Children, 1)
	card := graphChildren(view)[0].Children[0]
	assert.Equal(t, "permissionCard", card.Type)
	assert.Equal(t, []any{r.ID + "/approve", "tests", "Run a command?", "make test", "Tests · a step of Review gate", "approve"}, []any{card.ID, card.Props["request"], card.Props["title"], card.Props["command"], card.Props["caption"], card.Props["action"]})
	assert.Equal(t, []sdk.PermissionOption{
		{ID: "once", Label: "Allow once", Kind: "allow_once", Shortcut: "opt+1"},
		{ID: "always", Label: "Always allow…", Kind: "allow_always", Shortcut: "opt+2", Rule: "Bash(make test)", Scope: "in the main checkout (/repo)"},
		{ID: "reject", Label: "Reject", Kind: "reject_once", Shortcut: "opt+3"},
	}, card.Props["options"])
	assert.Equal(t, []string{"in /repo · the main checkout · not in the allow list · Reject ends the step with error · rejected"}, texts(graphChildren(view)[0].Children[1]))
	require.NoError(t, a.approveFromSection(t.Context(), pluginsdk.UIEvent{WorkspaceID: "ws1", Action: actApprove, Value: json.RawMessage(`{"request":"tests","option":"reject"}`)}, r.ID))
	assert.Equal(t, reasonRejected, stepMoves(a, r.ID, "tests")[0].Step.Reason)
}

func TestOutputPanelFlagsCheckFiles(t *testing.T) {
	a, _, _, r := stepApp(t, stepResult{ExitCode: 0, CheckFiles: []string{"Makefile", "rules.mk"}})
	turnDone(t, a, "agt_1", 1)
	panel := graphChildren(runView(t, a, r.ID))[0]
	assert.Equal(t, []any{"The check's own files changed in this run: Makefile, rules.mk.", "warning"}, []any{panel.Children[1].Props["text"], panel.Children[1].Props["tone"]})
}

func texts(n sdk.Node) []string {
	var out []string
	if n.Type == "text" {
		out = append(out, n.Props["text"].(string))
	}
	for _, c := range n.Children {
		out = append(out, texts(c)...)
	}
	return out
}

func TestSelectingARunUnfoldsRuns(t *testing.T) {
	a := testApp(t, &fakeCore{})
	a.fold("ws1", groupRuns, true)

	a.unfoldRunsFor("ws1", "graph:review-loop")
	assert.Equal(t, map[string]bool{groupRuns: false}, a.expanded["ws1"])
	a.unfoldRunsFor("ws1", "gr_1")
	assert.Equal(t, map[string]bool{groupRuns: true}, a.expanded["ws1"])
}
