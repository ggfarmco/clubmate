package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/agents/internal/resources"
	"clubmate/plugins/internal/agentsapi"
	"clubmate/plugins/internal/toolgate"
)

const (
	callUserRefused = "The user refused this call."
	callStopped     = "The call was stopped before it was checked, so it did not run."
	callYes         = "Yes, proceed"
	callNo          = "No, continue without it"
)

var errNoCallHook = errors.New("the agent of this session does not check its calls with this command")

// policyDesk keeps the policy file of each session whose agent checks its calls with one hook, and answers that hook.
type policyDesk struct {
	policies *callpolicy.Policies
	sessions *registry
	root     string
	board    *resources.Board
	gates    func(ctx context.Context) ([]gateConfig, bool)
	primary  func(ctx context.Context, worktree string) (string, error)
	hold     func(ctx context.Context, s *session, p *agentProc, request string, req harness.PermissionRequest) (harness.PermissionOutcome, bool)
	own      func(reason string) context.Context
	// passes refuses an agent whose calls nobody can check in a repo with gates.
	passes func(ctx context.Context, ag agent.Agent, root string) error
}

func policyPart(a *app) policyDesk {
	return policyDesk{policies: a.callPolicies, sessions: &a.registry, root: policyRoot(a.stateDir), board: &a.resources, gates: a.knownGates, primary: a.hookPrimary, hold: a.holdCall, own: func(reason string) context.Context { return a.host.Own(reason) }, passes: a.toolGatesAllow}
}

func policyRoot(stateDir string) string { return filepath.Join(stateDir, callpolicy.Dir) }

// checksCalls says that the agent of a session runs the hook of this file and not the hooks of toolhook.go.
func checksCalls(rec record) bool {
	_, ok := agentOf(rec).(agent.CallHook)
	return ok
}

// callHookOf is the command that the agent runs before each call. It is empty for an agent with none and for a process with no session, which has no tools.
func callHookOf(stateDir string, ag agent.Agent, sessionEnv map[string]string) string {
	if h, ok := ag.(agent.CallHook); ok && len(sessionEnv) > 0 {
		return h.CallHook(toolHookBinary(), policyRoot(stateDir))
	}
	return ""
}

// sweep removes the folders of sessions that are gone and the old marks in the others.
func (p policyDesk) sweep(now time.Time) {
	entries, err := os.ReadDir(p.root)
	if err != nil {
		return
	}
	for _, e := range entries {
		dir := filepath.Join(p.root, e.Name())
		if p.sessions.session(e.Name()) == nil {
			logError("remove the policy of a gone session", os.RemoveAll(dir))
			continue
		}
		sweepMarks(filepath.Join(dir, "*", "*"), now)
	}
}

func (p policyDesk) dir(rec record) string { return callpolicy.DirOf(p.root, rec.ID) }

func (p policyDesk) policy(ctx context.Context, rec record, gates []gateConfig, known bool) callpolicy.Policy {
	primary, err := p.primary(ctx, rec.Worktree)
	return policyOf(policyFacts{gates: gates, known: known, placed: err == nil, primary: primary, reviewer: rec.GateFor != nil, denied: rec.DisallowedTools, slots: p.board.Enabled()})
}

// sync writes the policy of each session that runs. A hook reads the file at each call, so the change counts at once.
func (p policyDesk) sync(ctx context.Context, gates []gateConfig, known bool) error {
	var errs []error
	for _, s := range p.sessions.allSessions() {
		if rec, live, _, _ := s.hookView(); live && checksCalls(rec) {
			errs = append(errs, callpolicy.Write(p.dir(rec), p.policy(ctx, rec, gates, known)))
		}
	}
	return errors.Join(errs...)
}

// admit writes the policy before a turn and refuses the turn when the hook that must keep it is off.
func (p policyDesk) admit(ctx context.Context, s *session, conn harness.Conn) error {
	rec := s.snapshot()
	if !checksCalls(rec) {
		return p.passes(ctx, agentOf(rec), rec.Worktree)
	}
	gates, known := p.gates(ctx)
	policy := p.policy(ctx, rec, gates, known)
	if err := callpolicy.Write(p.dir(rec), policy); err != nil {
		return fmt.Errorf("%s can't start here: Clubmate could not write what the session may do: %w", agentLabel(rec.Agent), err)
	}
	why := ""
	if h, ok := conn.(harness.HookChecker); ok {
		why = h.HookOff()
	}
	if p.policies.SetOff(rec.ID, why) {
		s.changed(changeUpdate, false)
	}
	if text := hookOffRefusal(agentLabel(rec.Agent), why, policy); text != "" {
		return errors.New(text)
	}
	return nil
}

// can adds why a session has no tool checks to what its agent can do.
func (p policyDesk) can(rec record, can agentsapi.Can) agentsapi.Can {
	why := p.policies.Off(rec.ID)
	if why == "" {
		return can
	}
	actions := map[string]agentsapi.Refusal{agentsapi.ActionCallGates: {Code: agent.RefusedUnsupported, Text: fmt.Sprintf(hookOffPassing, agentLabel(rec.Agent), why)}}
	for action, no := range can.Actions {
		actions[action] = no
	}
	can.Actions, can.CallGates, can.Slots = actions, false, false
	return can
}

type callCheckArgs struct {
	Call  string `json:"call"`
	Tool  string `json:"tool"`
	Input string `json:"input"`
	Dir   string `json:"dir"`
}

// checkCommand speaks for the session that calls, so nobody asks for another one.
func (p policyDesk) checkCommand(ctx context.Context, cmd pluginsdk.CommandRun, args callCheckArgs) (any, error) {
	s := p.sessions.session(cmd.Caller)
	if s == nil {
		return nil, errNeedsSession
	}
	if !checksCalls(s.snapshot()) {
		return nil, errNoCallHook
	}
	if !toolgate.SafeID(args.Call) || args.Tool == "" || !json.Valid([]byte(args.Input)) {
		return nil, errors.New("invalid_params: a call has an id, a tool and its input as JSON")
	}
	return p.policies.Ask(ctx, cmd.Caller, args.Call, p.own("check a tool call"), func(ctx context.Context) callpolicy.Answer { return p.judge(ctx, s, args) }), nil
}

// judge asks the gates first and the queue of heavy commands after them, so that a held call takes no slot.
func (p policyDesk) judge(ctx context.Context, s *session, args callCheckArgs) callpolicy.Answer {
	rec := s.snapshot()
	c := checkedCall{callCheckArgs: args, s: s, dir: p.dir(rec), row: agentOf(rec).(agent.CallHook).HeldCall(args.Call, args.Tool, json.RawMessage(args.Input), args.Dir)}
	if rec.GateFor == nil {
		if no := p.askGates(ctx, rec, &c); no != "" {
			return c.refused(no)
		}
	}
	if args.Tool == toolgate.Bash {
		if no := p.askSlot(ctx, &c); no != "" {
			return c.refused(no)
		}
	}
	return callpolicy.Answer{State: callpolicy.Allow}
}

// checkedCall is one call that the hook asks about.
type checkedCall struct {
	callCheckArgs
	s     *session
	dir   string
	row   json.RawMessage
	shown bool
}

// show puts the call into the journal. Codex tells about a call only when it starts.
func (c *checkedCall) show() {
	if !c.shown {
		c.shown = true
		c.tell(c.row)
	}
}

func (c *checkedCall) tell(body json.RawMessage) {
	thread := c.s.snapshot().AgentSessionID
	c.s.update(harness.NewUpdate(thread, body).Record)
}

func (c *checkedCall) refused(why string) callpolicy.Answer {
	c.show()
	raw, err := json.Marshal(map[string]any{"sessionUpdate": harness.UpdateToolCallUpdate, "toolCallId": c.Call, "status": toolFailed, "content": []any{map[string]any{"type": "content", "content": harness.ContentBlock{Type: "text", Text: why}}}})
	if err == nil {
		c.tell(raw)
	}
	return callpolicy.Answer{State: callpolicy.Deny, Text: why}
}

func (p policyDesk) askGates(ctx context.Context, rec record, c *checkedCall) string {
	request := "call-" + c.Call
	req := harness.PermissionRequest{ID: request, SessionID: rec.AgentSessionID, ToolCall: c.row, Options: []harness.PermissionOption{{OptionID: optionAllow, Name: callYes, Kind: optionAllow}, {OptionID: rejectOnce, Name: callNo, Kind: rejectOnce}}}
	if marked(c.dir, c.Call) {
		c.show()
	}
	out, held := p.hold(ctx, c.s, nil, request, req)
	if !held {
		if !c.s.onlyUserMay(request) {
			return ""
		}
		out = c.s.requestPermission(ctx, nil, request, c.s.maskRequest(req.Params()))
	}
	logError(callMarkLog, dropMark(c.dir, c.Call))
	switch {
	case out.Outcome == harness.OutcomeSelected && out.OptionID == optionAllow:
		return ""
	case out.Outcome != harness.OutcomeSelected:
		return callStopped
	}
	c.s.payRefusals()
	return strings.ReplaceAll(takeFindings(c.dir, c.Call, callUserRefused), askUserQuestionTool, cmp.Or(askTool(agentOf(rec)), askUserQuestionTool))
}

func (p policyDesk) askSlot(ctx context.Context, c *checkedCall) string {
	var in struct {
		Command string `json:"command"`
	}
	if json.Unmarshal([]byte(c.Input), &in) != nil {
		return ""
	}
	w := resources.Waiter{Session: c.s.snapshot().ID, Call: c.Call, Command: clipRunes(oneLine(in.Command), slotCommandRunes), Target: resources.SimTarget(in.Command)}
	for {
		answer := p.board.Acquire(ctx, w, nil)
		switch answer.State {
		case resources.StateDenied:
			return answer.Text
		case resources.StateNone, resources.StateGranted:
			return ""
		}
		if ctx.Err() != nil {
			return callStopped
		}
		c.show()
		w.ID = answer.Request
	}
}

// onlyUserMay says that no gate could judge the call, so the user does.
func (s *session) onlyUserMay(request string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.userOnly[request]
}

func dropMark(dir, call string) error {
	err := os.Remove(filepath.Join(dir, toolHookMarks, call))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// takeFindings gives what a gate wrote for the agent of a refused call. The file moves, so that no later prompt says it again.
func takeFindings(dir, call, other string) string {
	path := filepath.Join(dir, toolHookFindings, call)
	raw, err := os.ReadFile(path)
	if err != nil || len(raw) == 0 {
		return other
	}
	logError(callFindingsLog, os.Rename(path, filepath.Join(dir, toolHookTold, call)))
	return string(raw)
}

// holdDir is where the hook of a session keeps its marks, or empty when no gate holds this call. An agent with a call hook asks before the call, so what it asks the user after that is no second look.
func (a *app) holdDir(ctx context.Context, rec record, p *agentProc) string {
	if !checksCalls(rec) {
		return a.toolHookDir(ctx, rec)
	}
	if p != nil || rec.GateFor != nil {
		return ""
	}
	return callpolicy.DirOf(policyRoot(a.stateDir), rec.ID)
}

func usesOf(rec record, tool string, input json.RawMessage) []toolgate.Use {
	if h, ok := agentOf(rec).(agent.CallHook); ok {
		return h.Uses(tool, input, "")
	}
	return []toolgate.Use{{Tool: tool, Input: input}}
}
