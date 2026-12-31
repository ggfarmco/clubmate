package main

import (
	"cmp"
	"context"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"clubmate/internal/schema"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/internal/agentsapi"
)

const (
	voiceTitle = "Voice"
	// sessionSetup changes with the way the session is started, so that one from before is not used again.
	sessionSetup     = "2: the agents plugin sets the mode\n"
	notifyMuted      = "muted"
	sessionKeyPrefix = "voice.session."
	promptKeyPrefix  = "voice.prompt."
	toolPrefix       = "mcp__clubmate__"
	corePlugin       = "core"
	terminalInput    = "session.send"
	allowAlways      = "allow_always"
	allowPrefix      = "allow"
	turnTimeout      = 90 * time.Second
	confirmTimeout   = 60 * time.Second
	cancelTimeout    = 10 * time.Second

	msgNoAnswer     = "the assistant did not answer"
	resultCancelled = "cancelled"
	staleUnknown    = "unknown"
)

var (
	errNotVoiceSession   = errors.New("not the voice session")
	errNotAgentCommand   = errors.New("not an agent command")
	errNotDangerous      = errors.New("not dangerous, call it directly as a Clubmate MCP tool")
	errUtteranceOver     = errors.New("the utterance is over")
	errDeclined          = errors.New("the user declined")
	errNothingToConfirm  = errors.New("nothing to confirm")
	errConfirmChanged    = errors.New("the confirmation changed; answer the one shown now")
	errConfirmPending    = errors.New("another action is waiting for the user's confirmation")
	errUnknownPermission = errors.New("no pending permission request with this id and option")
	errSecretCard        = errors.New("only the card itself allows the use of a secret or a signature: tell the user to answer it there")
	errEmptyAnswer       = errors.New("give text, or request with answers or option")

	builtinTools   = []string{"Bash", "Edit", "Write", "MultiEdit", "NotebookEdit", "Read", "Glob", "Grep", "WebFetch", "WebSearch", "Task", "Agent"}
	answerCommands = []string{cmdid.AgentsAnswer, cmdid.AgentsPermission, cmdid.AgentsElicitation}
	pluginOnlyArgs = []string{"disallowedTools", "systemPrompt", "mode"}
	toolName       = strings.NewReplacer(".", "_", "-", "_")
	allowStems     = []string{"allow", "approve", "разреш", "одобр", "позвол"}
	denyWords      = []string{"не", "нет", "нельзя", "без", "no", "not", "never", "don't", "dont", "won't", "wouldn't", "can't", "cannot"}
	denyStems      = []string{"запре", "отклон", "откаж", "deny", "denied", "reject", "disallow", "forbid", "block"}

	//go:embed prompt.md
	systemPrompt string
)

type stopper interface {
	Stop() bool
}

type commandDef struct {
	ID          string         `json:"id"`
	Plugin      string         `json:"plugin"`
	Agent       bool           `json:"agent"`
	Destructive bool           `json:"destructive"`
	Args        *schema.Object `json:"args"`
}

type newSessionArgs struct {
	Title           string   `json:"title"`
	Notify          string   `json:"notify"`
	Agent           string   `json:"agent"`
	Model           string   `json:"model,omitempty"`
	Effort          string   `json:"effort,omitempty"`
	SystemPrompt    string   `json:"systemPrompt"`
	DisallowedTools []string `json:"disallowedTools"`
}

type newSessionResult struct {
	Session string `json:"session"`
}

type promptArgs struct {
	Session string `json:"session"`
	Text    string `json:"text"`
}

type voicePrompt struct {
	Utterance string  `json:"utterance"`
	Device    string  `json:"device"`
	Heard     string  `json:"heard"`
	Context   Context `json:"context"`
}

type planArgs struct {
	Utterance string `json:"utterance"`
	Summary   string `json:"summary"`
}

type answerArgs struct {
	Utterance string             `json:"utterance"`
	Session   string             `json:"session"`
	Text      string             `json:"text"`
	Request   string             `json:"request"`
	Answers   []agentsapi.Answer `json:"answers"`
	Option    string             `json:"option"`
}

type runArgs struct {
	Utterance string `json:"utterance"`
	Command   string `json:"command"`
	Args      string `json:"args"`
	Summary   string `json:"summary"`
}

type doneArgs struct {
	Utterance string `json:"utterance"`
	Result    string `json:"result"`
}

type confirmArgs struct {
	Utterance string `json:"utterance"`
	Approve   bool   `json:"approve"`
	Confirm   int    `json:"confirm"`
}

func (v *voice) agentCommand(ctx context.Context, cmd pluginsdk.CommandRun) (any, error) {
	switch cmd.ID {
	case "voice.plan":
		var args planArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.plan(cmd, args)
	case "voice.answer":
		var args answerArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.answer(ctx, cmd, args)
	case "voice.run":
		var args runArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return v.run(ctx, cmd, args)
	case "voice.done":
		var args doneArgs
		if err := pluginsdk.DecodeArgs(cmd.Args, &args); err != nil {
			return nil, err
		}
		return nil, v.done(cmd, args)
	}
	return nil, fmt.Errorf("unknown command %q", cmd.ID)
}

func (v *voice) plan(cmd pluginsdk.CommandRun, args planArgs) error {
	u, err := v.caller(cmd, args.Utterance)
	if err != nil {
		return err
	}
	if !v.update(u, func(s *State) { s.Plan = args.Summary }) {
		return errUtteranceOver
	}
	return nil
}

func (v *voice) answer(ctx context.Context, cmd pluginsdk.CommandRun, args answerArgs) error {
	u, err := v.caller(cmd, args.Utterance)
	if err != nil {
		return err
	}
	if err := v.live(u); err != nil {
		return err
	}
	switch {
	case args.Request != "" && args.Option != "":
		p := agentsapi.PermissionArgs{Session: args.Session, Request: args.Request, Option: args.Option}
		if err := v.confirmPermission(ctx, u, p); err != nil {
			return err
		}
		if err := v.live(u); err != nil {
			return err
		}
		return v.h.RunCommand(ctx, cmdid.AgentsPermission, cmd.WorkspaceID, p, nil)
	case args.Request != "" && len(args.Answers) > 0:
		return v.h.RunCommand(ctx, cmdid.AgentsElicitation, cmd.WorkspaceID, agentsapi.ElicitationArgs{Session: args.Session, Request: args.Request, Action: "accept", Answers: args.Answers}, nil)
	case args.Request == "" && args.Text != "":
		return v.h.RunCommand(ctx, cmdid.AgentsAnswer, cmd.WorkspaceID, promptArgs{Session: args.Session, Text: args.Text}, nil)
	}
	return errEmptyAnswer
}

func (v *voice) run(ctx context.Context, cmd pluginsdk.CommandRun, args runArgs) (json.RawMessage, error) {
	u, err := v.caller(cmd, args.Utterance)
	if err != nil {
		return nil, err
	}
	target, err := v.agentTarget(ctx, args.Command)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	if strings.TrimSpace(args.Args) != "" {
		if err := json.Unmarshal([]byte(args.Args), &fields); err != nil {
			return nil, fmt.Errorf("args: invalid JSON object: %w", err)
		}
	}
	if err := checkArgs(target, fields); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil, err
	}
	if err := v.confirm(ctx, u, Confirm{Title: args.Summary, Command: target.ID, Args: raw}); err != nil {
		return nil, err
	}
	var out json.RawMessage
	if err := v.h.RunCommand(ctx, target.ID, cmd.WorkspaceID, json.RawMessage(raw), &out); err != nil {
		return nil, err
	}
	return out, nil
}

func (v *voice) done(cmd pluginsdk.CommandRun, args doneArgs) error {
	u, err := v.caller(cmd, args.Utterance)
	if err != nil {
		return err
	}
	v.update(u, func(s *State) {
		s.Phase = phaseDone
		s.Result = args.Result
		s.Confirm = nil
	})
	return nil
}

func (v *voice) confirmed(workspace string, args confirmArgs) error {
	u := v.lookup(workspace, args.Utterance)
	if u == nil {
		return errUnknownUtterance
	}
	return v.resolveConfirm(u, args.Approve, args.Confirm)
}

func (v *voice) routeAsync(u *utterance) {
	if err := v.prompt(v.ctx, u); err != nil {
		v.fail(u, err)
	}
}

func (v *voice) prompt(ctx context.Context, u *utterance) error {
	v.mu.Lock()
	text, err := json.Marshal(voicePrompt{Utterance: u.state.Utterance, Device: u.where.Device, Heard: u.state.Heard, Context: u.where})
	v.mu.Unlock()
	if err != nil {
		return err
	}
	sid, err := v.promptSession(ctx, u, string(text), "")
	if err == nil || errors.Is(err, errUtteranceOver) {
		return nil
	}
	logError("prompt the voice session "+sid, err)
	_, err = v.promptSession(ctx, u, string(text), cmp.Or(sid, staleUnknown))
	if errors.Is(err, errUtteranceOver) {
		return nil
	}
	return err
}

func (v *voice) promptSession(ctx context.Context, u *utterance, text, stale string) (string, error) {
	sid, err := v.voiceSession(ctx, u.workspace, stale)
	if err != nil {
		return "", err
	}
	if !v.update(u, func(s *State) { s.Session = sid }) {
		return sid, errUtteranceOver
	}
	v.armTurn(u)
	err = v.h.RunCommand(ctx, cmdid.AgentsPrompt, u.workspace, promptArgs{Session: sid, Text: text}, nil)
	if v.cancelled(u) {
		// The stop of the cancel can reach the session before this prompt does.
		v.stopTurn(u)
		return sid, errUtteranceOver
	}
	return sid, err
}

func (v *voice) voiceSession(ctx context.Context, workspace, stale string) (string, error) {
	v.sessionMu.Lock()
	defer v.sessionMu.Unlock()
	key := sessionKeyPrefix + workspace
	var sid, version string
	if _, err := v.h.StorageGet(ctx, key, &sid); err != nil {
		return "", err
	}
	if _, err := v.h.StorageGet(ctx, promptKeyPrefix+workspace, &version); err != nil {
		return "", err
	}
	by, err := v.roleOf(ctx, roleVoice)
	if err != nil {
		return "", err
	}
	if by.Why != "" {
		return "", errors.New(by.Why)
	}
	if sid != "" && sid != stale && version == promptVersion() {
		var sessions []agentsapi.Session
		if err := v.h.RunCommand(ctx, cmdid.AgentsSessions, workspace, map[string]string{"session": sid}, &sessions); err != nil {
			return "", err
		}
		if slices.ContainsFunc(sessions, func(s agentsapi.Session) bool { return s.ID == sid && by.runs(s) }) {
			return sid, nil
		}
	}
	tools, err := v.dangerousTools(ctx)
	if err != nil {
		return "", err
	}
	args := newSessionArgs{
		Title:           voiceTitle,
		Notify:          notifyMuted,
		Agent:           by.Agent,
		Model:           by.Model,
		Effort:          by.Effort,
		SystemPrompt:    systemPrompt,
		DisallowedTools: append(slices.Clone(builtinTools), tools...),
	}
	var res newSessionResult
	if err := v.h.RunCommand(ctx, cmdid.AgentsNew, workspace, args, &res); err != nil {
		return "", fmt.Errorf("start the voice session: %w", err)
	}
	if err := v.h.StorageSet(ctx, key, res.Session); err != nil {
		return "", err
	}
	return res.Session, v.h.StorageSet(ctx, promptKeyPrefix+workspace, promptVersion())
}

// runs says that a session was started for this role as it is now. A session from before Codex names no agent.
func (r roleNow) runs(s agentsapi.Session) bool {
	return cmp.Or(s.Agent, agentsapi.LegacyAgent) == r.Agent && s.StartModel == r.Model && s.StartEffort == r.Effort
}

func promptVersion() string {
	sum := sha256.Sum256([]byte(sessionSetup + systemPrompt))
	return hex.EncodeToString(sum[:8])
}

func (v *voice) dangerousTools(ctx context.Context) ([]string, error) {
	cmds, err := v.commands(ctx)
	if err != nil {
		return nil, err
	}
	tools := []string{toolPrefix + toolName.Replace(terminalInput)}
	for _, c := range cmds {
		if !c.Agent || !c.Destructive || c.ID == terminalInput || slices.Contains(answerCommands, c.ID) {
			continue
		}
		tools = append(tools, toolPrefix+toolName.Replace(c.ID))
	}
	return tools, nil
}

func (v *voice) agentTarget(ctx context.Context, id string) (commandDef, error) {
	cmds, err := v.commands(ctx)
	if err != nil {
		return commandDef{}, err
	}
	i := slices.IndexFunc(cmds, func(c commandDef) bool { return c.ID == id })
	if i < 0 {
		return commandDef{}, fmt.Errorf("unknown command %q", id)
	}
	c := cmds[i]
	if !c.Agent || strings.HasPrefix(c.ID, "voice.") {
		return commandDef{}, fmt.Errorf("%w: %s", errNotAgentCommand, id)
	}
	if slices.Contains(answerCommands, c.ID) {
		return commandDef{}, fmt.Errorf("%s: answer sessions with voice.answer", id)
	}
	if !c.Destructive && c.ID != terminalInput {
		return commandDef{}, fmt.Errorf("%w: %s", errNotDangerous, id)
	}
	return c, nil
}

func (v *voice) commands(ctx context.Context) ([]commandDef, error) {
	var cmds []commandDef
	if err := v.h.Call(ctx, "command.list", struct{}{}, &cmds); err != nil {
		return nil, fmt.Errorf("list commands: %w", err)
	}
	return cmds, nil
}

func (v *voice) confirmPermission(ctx context.Context, u *utterance, p agentsapi.PermissionArgs) error {
	var tr transcript
	if err := v.h.RunCommand(ctx, cmdid.AgentsTranscript, u.workspace, map[string]any{"session": p.Session, "compact": true}, &tr); err != nil {
		return err
	}
	for _, e := range tr.Entries {
		if e.Kind != entryPermission || e.ID != p.Request {
			continue
		}
		i := slices.IndexFunc(e.Options, func(o PermissionOption) bool { return o.OptionID == p.Option })
		if i < 0 {
			return fmt.Errorf("%w: %s", errUnknownPermission, p.Option)
		}
		if e.Card != nil && e.Card.Secret && strings.HasPrefix(e.Options[i].Kind, allowPrefix) {
			return errSecretCard
		}
		title := "Allow: "
		switch kind := e.Options[i].Kind; {
		case kind == allowAlways:
			title = "Always allow: "
		case !strings.HasPrefix(kind, allowPrefix) || v.heardAllow(u, p):
			return nil
		}
		raw, err := json.Marshal(p)
		if err != nil {
			return err
		}
		return v.confirm(ctx, u, Confirm{Title: title + permissionTitle(e), Command: cmdid.AgentsPermission, Args: raw})
	}
	return fmt.Errorf("%w: %s", errUnknownPermission, p.Request)
}

func (v *voice) heardAllow(u *utterance, p agentsapi.PermissionArgs) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	s := u.where.Session
	return s != nil && s.ID == p.Session && s.Permission != nil && s.Permission.Request == p.Request && asksToAllow(u.state.Heard)
}

func asksToAllow(heard string) bool {
	words := strings.FieldsFunc(strings.ToLower(strings.ReplaceAll(heard, "’", "'")), func(r rune) bool {
		return !isWordRune(r) && r != '\''
	})
	stem := func(stems []string) bool {
		return slices.ContainsFunc(words, func(w string) bool {
			return slices.ContainsFunc(stems, func(s string) bool { return strings.HasPrefix(w, s) })
		})
	}
	deny := slices.ContainsFunc(words, func(w string) bool { return slices.Contains(denyWords, w) })
	return stem(allowStems) && !deny && !stem(denyStems)
}

func (v *voice) live(u *utterance) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if u.terminal() {
		return errUtteranceOver
	}
	return nil
}

func (v *voice) cancelled(u *utterance) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	return u.state.Phase == phaseCancelled
}

func (v *voice) stopTurn(u *utterance) {
	v.mu.Lock()
	sid := u.state.Session
	shared := false
	for _, o := range v.utterances {
		shared = shared || o != u && !o.terminal() && o.state.Session == sid
	}
	v.mu.Unlock()
	if sid == "" || shared {
		return
	}
	ctx, cancel := context.WithTimeout(v.ctx, cancelTimeout)
	defer cancel()
	logError("cancel the voice turn", v.h.RunCommand(ctx, cmdid.AgentsCancel, u.workspace, map[string]string{"session": sid}, nil))
}

func (v *voice) confirm(ctx context.Context, u *utterance, c Confirm) error {
	v.mu.Lock()
	busy := u.confirm != nil
	v.mu.Unlock()
	if busy {
		return errConfirmPending
	}
	ch := make(chan bool, 1)
	if !v.update(u, func(s *State) {
		u.confirms++
		c.ID = u.confirms
		s.Phase = phaseConfirm
		s.Confirm = &c
		u.confirm = ch
	}) {
		return errUtteranceOver
	}
	timer := v.after(confirmTimeout, func() { _ = v.resolveConfirm(u, false, 0) })
	defer timer.Stop()
	select {
	case approve := <-ch:
		if !approve {
			v.update(u, func(s *State) {
				s.Phase = phaseCancelled
				s.Result = resultCancelled
			})
			return errDeclined
		}
	case <-u.done:
		return errUtteranceOver
	case <-ctx.Done():
		return ctx.Err()
	}
	if !v.update(u, func(s *State) {
		s.Phase = phaseThinking
		s.Confirm = nil
	}) {
		return errUtteranceOver
	}
	v.armTurn(u)
	return nil
}

func (v *voice) resolveConfirm(u *utterance, approve bool, id int) error {
	v.mu.Lock()
	ch := u.confirm
	if ch != nil && id != 0 && (u.state.Confirm == nil || u.state.Confirm.ID != id) {
		v.mu.Unlock()
		return errConfirmChanged
	}
	u.confirm = nil
	v.mu.Unlock()
	if ch == nil {
		return errNothingToConfirm
	}
	ch <- approve
	return nil
}

func (v *voice) armTurn(u *utterance) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if u.turn != nil {
		u.turn.Stop()
	}
	if u.terminal() {
		return
	}
	u.turn = v.after(turnTimeout, func() { v.turnExpired(u) })
}

func (v *voice) turnExpired(u *utterance) {
	v.mu.Lock()
	waiting := u.state.Phase == phaseConfirm
	v.mu.Unlock()
	if waiting {
		v.armTurn(u)
		return
	}
	if v.fail(u, errors.New(msgNoAnswer)) {
		v.stopTurn(u)
	}
}

func (v *voice) caller(cmd pluginsdk.CommandRun, uid string) (*utterance, error) {
	u := v.lookup(cmd.WorkspaceID, uid)
	if u == nil {
		return nil, errUnknownUtterance
	}
	v.mu.Lock()
	sid := u.state.Session
	v.mu.Unlock()
	if !cmd.Agent || cmd.Caller == "" || cmd.Caller != sid {
		return nil, errNotVoiceSession
	}
	return u, nil
}

func checkArgs(c commandDef, fields map[string]json.RawMessage) error {
	if c.ID == cmdid.AgentsNew {
		for _, name := range pluginOnlyArgs {
			if _, ok := fields[name]; ok {
				return fmt.Errorf("args.%s: not allowed in agent calls", name)
			}
		}
	}
	if c.Plugin != corePlugin && c.Args == nil {
		return nil
	}
	if path := schema.Undeclared(c.Args, fields); path != "" {
		return fmt.Errorf("%s: not allowed in agent calls", path)
	}
	return nil
}
