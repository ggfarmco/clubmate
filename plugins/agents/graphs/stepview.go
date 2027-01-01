package graphs

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/pkg/sdui"
	"clubmate/plugins/internal/automation"
	"clubmate/plugins/internal/editorapi"
	"clubmate/plugins/internal/editorcall"
)

const (
	// summaryBy names no agent, since the role picks it.
	summaryBy = "written by an agent"

	actApprove    = "approve"
	actContinue   = "continue"
	actFullOutput = "fullOutput"
	actStepOutput = "stepOutput"
	actOutput     = "output"
	actOpenTurn   = "openTurn"
	optOnce       = "once"
	optAlways     = "always"
	tailLines     = 12
)

type runExtras struct {
	pending     map[string]*pendingInfo
	selected    pick
	live        *liveOutput
	summarizing bool
	now         time.Time
	editors     editorapi.State
}

type pick struct {
	node  string
	move  int
	exact bool
}

func nodeKind(g *Graph, id string) string {
	if g == nil {
		return ""
	}
	n := g.node(id)
	switch {
	case n == nil:
		return ""
	case !n.step():
		return sdui.KindAgent
	case g.check(id):
		return sdui.KindCheck
	}
	return sdui.KindAction
}

func stepSince(st *StepMove) string {
	switch {
	case st == nil:
	case st.Status == stepRunning && !st.StartedAt.IsZero():
		return st.StartedAt.UTC().Format(time.RFC3339)
	case st.Status == stepWaiting && !st.WaitingAt.IsZero():
		return st.WaitingAt.UTC().Format(time.RFC3339)
	}
	return ""
}

func edgeLabel(r *Run, i int, count int, held bool) string {
	if r.Spec == nil || i >= len(r.Spec.Edges) || r.Spec.Edges[i].MaxFires == 0 {
		return ""
	}
	limit := r.Spec.Edges[i].MaxFires + r.Extra[i]
	if held {
		return fmt.Sprintf("×%d/%d · waits for you", limit, limit)
	}
	return fmt.Sprintf("×%d/%d", min(count, limit), limit)
}

func (r *Run) heldEdge(i int) bool {
	for _, h := range r.Held {
		if h.Edge == i {
			return true
		}
	}
	return false
}

func capCard(r *Run, n *runNeed) sdui.Node {
	e := r.Spec.Edges[n.Edge]
	limit := e.MaxFires + r.Extra[n.Edge]
	text := fmt.Sprintf("%s → %s reached its limit of %s. Continue allows one more round; Stop run ends the run.", roleOf(r, e.From), roleOf(r, e.To), rounds(limit))
	return sdui.Card("warning", "exclamationmark.circle", sdui.WithTone(sdui.Text(text), "warning"))
}

func approvalCard(r *Run, n *runNeed, p *pendingInfo) sdui.Node {
	role := roleOf(r, n.Node)
	options := []sdui.PermissionOption{{ID: optOnce, Label: "Allow once", Kind: "allow_once", Shortcut: "opt+1"}}
	if p != nil && p.Rule != "" {
		options = append(options, sdui.PermissionOption{ID: optAlways, Label: "Always allow", Kind: "allow_always", Shortcut: "opt+2", Rule: p.Rule, Scope: mainScope(p.Main), Right: contract.RightAdmin})
	}
	options = append(options, sdui.PermissionOption{ID: reasonRejectDecision, Label: "Reject", Kind: "reject_once", Shortcut: "opt+3"})
	card := sdui.WithAction(sdui.PermissionCard(needTarget(r.ID, n)+"/"+actApprove, n.Node, sdui.PermissionCardProps{
		Text:    "Run " + n.Command + "?",
		Title:   "Run a command?",
		Command: n.Command,
		Caption: role + " · a step of " + cmp.Or(r.Title, r.Graph),
		Options: options,
	}), actApprove)
	var where []string
	if p != nil && p.Dir != "" {
		if p.Place != "" {
			where = append(where, "in "+p.Place)
		}
		if p.inMain() {
			where = append(where, "the main checkout")
		}
		where = append(where, "not in the allow list")
	}
	where = append(where, "Reject ends the step with error · rejected")
	return sdui.VStack(card, sdui.MutedText(strings.Join(where, " · ")))
}

func (r *Run) outputStep(selected string) (string, int) {
	pick := func(node string) int {
		for i := len(r.Moves) - 1; i >= 0; i-- {
			m := r.Moves[i]
			if m.Node == node && m.Step != nil && m.Step.Status != stepWaiting && m.Step.Reason != reasonMerged {
				return i
			}
		}
		return -1
	}
	if selected != "" {
		if i := pick(selected); i >= 0 {
			return selected, i
		}
	}
	for i := len(r.Moves) - 1; i >= 0; i-- {
		if m := r.Moves[i]; m.Step != nil && m.Step.Status != stepWaiting && m.Step.Reason != reasonMerged {
			return m.Node, i
		}
	}
	return "", -1
}

func (r *Run) shownMove(sel pick) (string, int) {
	if sel.exact && sel.move < len(r.Moves) && r.Moves[sel.move].Node == sel.node && r.closedTurn(sel.move) {
		return sel.node, sel.move
	}
	if n := r.node(sel.node); n != nil && !n.Step {
		if i := r.lastTurn(sel.node); i >= 0 {
			return sel.node, i
		}
	}
	return r.outputStep(sel.node)
}

func (r *Run) closedTurn(i int) bool {
	m := r.Moves[i]
	n := r.node(m.Node)
	return n != nil && !n.Step && m.Step == nil && !m.Open
}

func (r *Run) lastTurn(node string) int {
	for i := len(r.Moves) - 1; i >= 0; i-- {
		if r.Moves[i].Node == node && r.closedTurn(i) {
			return i
		}
	}
	return -1
}

func (r *Run) round(node string, move int) (int, int) {
	n, at := 0, 0
	for i, m := range r.Moves {
		if m.Node == node && m.Step != nil && m.Step.Reason != reasonMerged {
			n++
			if i == move {
				at = n
			}
		}
	}
	return at, n
}

func agentPanel(r *Run, node string, move int, summarizing bool) sdui.Node {
	m := r.Moves[move]
	role := roleOf(r, node)
	meta := []string{cmp.Or(r.moveOutcome(m), onDone)}
	if m.Turn > 0 {
		meta = append(meta, "turn "+strconv.Itoa(m.Turn))
	}
	if !m.Ended.IsZero() {
		meta = append(meta, humanDuration(m.Ended.Sub(m.At)))
	}
	var text sdui.Node
	var notes []sdui.Node
	switch {
	case m.Summary != "":
		text, notes = sdui.Text(m.Summary), []sdui.Node{sdui.MutedText(summaryBy)}
	case summarizing:
		text = sdui.MutedText("Summarizing")
	case m.Reply != "":
		text, notes = sdui.WithLines(sdui.Text(m.Reply), 3), []sdui.Node{sdui.MutedText("the end of its reply")}
	default:
		text = sdui.MutedText("No summary of this turn.")
	}
	open := automation.ActionNode(r.ID, automation.DetailAction{Action: actOpenTurn, Label: "Open " + role, Icon: "sparkles", Variant: sdui.VariantSecondary})
	head := sdui.HStack(sdui.Text(role), sdui.MutedText(strings.Join(meta, " · ")))
	return sdui.Card("", statusIcon("done"), append([]sdui.Node{head, text, sdui.HStack(open)}, notes...)...)
}

func outputPanel(r *Run, node string, move int, live *liveOutput, summarizing bool, now time.Time, editors editorapi.State) sdui.Node {
	st := r.Moves[move].Step
	role := roleOf(r, node)
	var meta []string
	if at, all := r.round(node, move); all > 1 {
		meta = append(meta, "round "+strconv.Itoa(at))
	}
	switch {
	case st.Status == stepRunning && !st.StartedAt.IsZero() && now.After(st.StartedAt):
		meta = append(meta, stepRunning+" · "+humanDuration(now.Sub(st.StartedAt)))
	case st.Status == stepRunning:
		meta = append(meta, stepRunning)
	case st.Outcome == onError:
		meta = append(meta, onError+" · "+cmp.Or(st.Reason, "failed"))
	default:
		meta = append(meta, st.Outcome)
	}
	if st.ExitCode != nil && st.Reason != "exit "+strconv.Itoa(*st.ExitCode) {
		meta = append(meta, "exit "+strconv.Itoa(*st.ExitCode))
	}
	if st.Status == stepFinished && st.Note == "" {
		meta = append(meta, humanDuration(time.Duration(st.Duration)*time.Millisecond))
	}
	if st.Note != "" {
		meta = append(meta, st.Note)
	}
	if st.FirstFail != nil && st.Outcome == outPass {
		meta = append(meta, fmt.Sprintf(noteFlaky, st.FirstFail.ExitCode))
	}
	if st.FirstFail != nil && st.Outcome == outFail {
		meta = append(meta, noteFailedTwice)
	}
	head := sdui.HStack(sdui.Text(role), sdui.MutedText(strings.Join(meta, " · ")))
	var buttons []sdui.Node
	if label, ok := editors.FileLabel("Open in"); ok {
		full := automation.ActionNode(r.ID, automation.DetailAction{Action: actFullOutput, Label: label, Help: editors.FileHint("Open the full output of " + role + " in"), Icon: "doc.text", Variant: sdui.VariantSecondary})
		if st.Output == "" {
			full = sdui.WithDisabled(full)
		}
		buttons = append(buttons, full)
	}
	tail, lines := strings.TrimRight(st.Tail, "\n"), st.Lines
	if live != nil {
		tail, lines = live.tail, live.lines
	}
	var body []sdui.Node
	switch {
	case st.Status == stepRunning && strings.TrimSpace(tail) == "":
		body = append(append(body, sdui.BlockText("Nothing printed yet.")), rowOf(buttons)...)
		body = append(body, sdui.MutedText(role+" is still running: the tail follows its output."))
	case strings.TrimSpace(tail) == "":
		body = append(append(body, sdui.BlockText("No output — the command printed nothing.\n"+st.Command+" in "+cmp.Or(st.Dir, "the run's folder"))), rowOf(buttons)...)
	default:
		split := strings.Split(tail, "\n")
		shown := split[max(0, len(split)-tailLines):]
		copyButton := sdui.WithCopy(sdui.WithVariant(sdui.Button(r.ID+"/copy", "Copy", "doc.on.doc"), sdui.VariantGhost), tail)
		body = append(body, sdui.BlockText(strings.Join(shown, "\n")), sdui.HStack(append(buttons, copyButton)...))
		var notes []string
		if r.Moves[move].Summary != "" {
			notes = append(notes, summaryBy)
		}
		if all := max(lines, len(split)); len(shown) < all {
			notes = append(notes, fmt.Sprintf("last %d of %d lines", len(shown), all))
		}
		if st.Status == stepRunning {
			notes = append(notes, role+" is still running: the tail follows its output.")
		}
		if len(notes) > 0 {
			body = append(body, sdui.MutedText(strings.Join(notes, " · ")))
		}
	}
	top := []sdui.Node{head}
	switch {
	case r.Moves[move].Summary != "":
		top = append(top, sdui.Text(r.Moves[move].Summary))
	case summarizing && st.Status == stepFinished:
		top = append(top, sdui.MutedText("Summarizing"))
	}
	if len(st.CheckFiles) > 0 {
		top = append(top, sdui.WithTone(sdui.Text(fmt.Sprintf(checkFilesNote, strings.Join(st.CheckFiles, ", "))), "warning"))
	}
	glyph := stepGlyph(stepStatus(st))
	return sdui.Card("", statusIcon(glyph), append(top, body...)...)
}

func rowOf(buttons []sdui.Node) []sdui.Node {
	if len(buttons) == 0 {
		return nil
	}
	return []sdui.Node{sdui.HStack(buttons...)}
}

func stepGlyph(status string) string {
	switch status {
	case stepWaiting, stepRunning:
		return status
	case onError:
		return "error"
	case notStarted:
		return "idle"
	case outPass, onDone:
		return "done"
	}
	return "fail"
}

func (a *app) extras(r *Run, selected pick) runExtras {
	a.mu.Lock()
	x := runExtras{pending: map[string]*pendingInfo{}, selected: selected, now: a.now(), editors: a.editors()}
	for k, p := range a.pending {
		if node, ok := strings.CutPrefix(k, r.ID+"/"); ok {
			x.pending[node] = pendingOf(p)
		}
	}
	_, move := r.shownMove(x.selected)
	x.summarizing = move >= 0 && a.summarizing[r.ID+"/"+strconv.Itoa(move)]
	a.mu.Unlock()
	if move >= 0 && r.Moves[move].Step != nil && r.Moves[move].Step.Status == stepRunning && r.Moves[move].Step.Output != "" {
		if live, ok := readLive(r.Moves[move].Step.Output); ok {
			x.live = &live
		}
	}
	return x
}

type permissionValue struct {
	Request string `json:"request"`
	Option  string `json:"option"`
}

// A node or edge can wait more than once. Keep the displayed move in the
// control identity, then check it again under the engine lock.
func needTarget(id string, n *runNeed) string {
	return id + "/" + strconv.Itoa(n.Move) + "/" + strconv.Itoa(n.Edge)
}

func (a *app) answerNeed(ctx context.Context, ev pluginsdk.UIEvent, id string) error {
	r, err := a.lookup(ev.WorkspaceID, id)
	if err != nil {
		return err
	}
	n := r.need()
	if n == nil || ev.NodeID != needTarget(id, n)+"/"+ev.Action {
		return ErrStepAnswered
	}
	cmd := pluginsdk.CommandRun{WorkspaceID: ev.WorkspaceID, By: ev.By, Via: ev.Via, Through: ev.Through, RequestID: ev.RequestID}
	switch {
	case ev.Action == actApprove && n.Kind == needStep:
		var v permissionValue
		if json.Unmarshal(ev.Value, &v) != nil || v.Request == "" || v.Request != n.Node {
			return pluginsdk.ErrGone
		}
		cmd.ID = "agents.graph-approve"
		cmd.Args, err = json.Marshal(approveArgs{ID: id, Node: v.Request, Decision: v.Option, Move: &n.Move})
	case ev.Action == actContinue && n.Kind == needCap:
		cmd.ID = "agents.graph-continue"
		cmd.Args, err = json.Marshal(continueArgs{ID: id, Edge: n.Edge, Move: &n.Move})
	default:
		return pluginsdk.ErrGone
	}
	if err != nil {
		return err
	}
	_, err = a.command(ctx, nil, cmd)
	return err
}

func (a *app) fullOutput(ctx context.Context, ev pluginsdk.UIEvent, runID, node string) (any, error) {
	r, err := a.lookup(ev.WorkspaceID, runID)
	if err != nil {
		return nil, err
	}
	_, move := r.outputStep(node)
	if move < 0 || r.Moves[move].Step.Output == "" {
		return nil, fmt.Errorf("graph run %q has no output for %q", runID, cmp.Or(node, "its steps"))
	}
	from := editorcall.From(ev)
	args, err := json.Marshal(editorapi.OpenArgs{Path: r.Moves[move].Step.Output, Focus: true, From: from})
	if err != nil {
		return nil, err
	}
	raw, err := a.runCommand(ctx, automation.CommandRequest{ID: cmdid.EditorOpen, WorkspaceID: ev.WorkspaceID, Args: args, Caller: ev.Caller})
	var opened struct {
		Note string `json:"note"`
	}
	if err == nil && len(raw) > 0 {
		err = json.Unmarshal(raw, &opened)
	}
	return editorcall.Answer(from, opened.Note, err)
}

func needDetail(r *Run, n *runNeed) string {
	if n.Kind == needStep {
		return "approve"
	}
	limit := r.Spec.Edges[n.Edge].MaxFires + r.Extra[n.Edge]
	return fmt.Sprintf("%d of %d", limit, limit)
}

func (p *pendingInfo) inMain() bool {
	return p.Main != "" && filepath.Clean(p.Dir) == filepath.Clean(p.Main)
}

func homeShort(path, home string) string {
	if home == "" {
		return path
	}
	if rest, ok := strings.CutPrefix(path, filepath.Clean(home)); ok && (rest == "" || strings.HasPrefix(rest, "/")) {
		return "~" + rest
	}
	return path
}
