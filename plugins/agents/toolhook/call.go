package main

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"strings"
	"time"

	"clubmate/internal/paths"
	"clubmate/internal/proc"
	"clubmate/internal/rpc"
	"clubmate/pkg/cmdid"
	"clubmate/pkg/contract"
	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	_ "clubmate/plugins/agents/agent/modules"
	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/internal/toolgate"
)

const (
	sessionEnv = "CLUBMATE_AGENT_SESSION"
	blocked    = 2
	askFor     = 40 * time.Second
	askAgain   = time.Second

	noPolicyText = "Clubmate could not read what this session may do, so the call did not run. Tell the user."
	deniedText   = "This session may not run this call: Clubmate refuses "
	goneText     = "Clubmate is not running, and a gate must check this call. It did not run. Tell the user."
	leftText     = "The agent of this call is gone."
)

// silentFor is how long the core may not answer. A restart of Clubmate takes less.
var silentFor = 30 * time.Second

// asker asks the core once. An error is no answer.
type asker func(ctx context.Context, args map[string]string) (callpolicy.Answer, error)

type denial struct {
	Hook denialOutput `json:"hookSpecificOutput"`
}

type denialOutput struct {
	Event    string `json:"hookEventName"`
	Decision string `json:"permissionDecision"`
	Reason   string `json:"permissionDecisionReason"`
}

// checkCall is the hook of an agent whose hooks can block but not ask. It prints a refusal or nothing. What it can't print it says with the exit code, which also blocks.
func checkCall(args []string, stdin io.Reader, stdout io.Writer, ask asker, gone func() bool) int {
	refusal := refusalOf(args, stdin, ask, gone)
	if refusal == "" {
		return 0
	}
	raw, err := json.Marshal(denial{Hook: denialOutput{Event: "PreToolUse", Decision: "deny", Reason: refusal}})
	if err == nil {
		_, err = stdout.Write(raw)
	}
	if err != nil {
		return blocked
	}
	return 0
}

func refusalOf(args []string, stdin io.Reader, ask asker, gone func() bool) string {
	raw, err := io.ReadAll(stdin)
	var c *call
	if err != nil || json.Unmarshal(raw, &c) != nil || c == nil || c.Tool == "" || c.ID == "" || len(args) != 2 {
		return noPolicyText
	}
	ag, _ := agent.Get(args[1])
	reader, ok := ag.(agent.CallHook)
	if !ok {
		return noPolicyText
	}
	dir := callpolicy.DirOf(args[0], os.Getenv(sessionEnv))
	policy, err := callpolicy.Read(dir)
	if err != nil {
		return noPolicyText
	}
	uses := reader.Uses(c.Tool, c.Input, c.Cwd)
	place := toolgate.Place{}
	if len(policy.Rules) > 0 {
		place, _ = toolgate.PlaceOf(c.Cwd)
	}
	step, rule := policy.Decide(uses, place.Repo)
	switch step {
	case callpolicy.Pass:
		return ""
	case callpolicy.Refuse:
		return deniedText + strings.TrimSpace(rule.Tool+" "+rule.Text) + "."
	case callpolicy.AskGate:
		if !policy.Elsewhere(uses, place.Repo) {
			place = toolgate.Place{}
		}
		mark(dir, c.ID, place)
	}
	return answerOf(c, ask, gone, step == callpolicy.AskGate)
}

// answerOf asks until the core decides. Only a gate needs the core: a command that just waits for a slot runs with no answer.
func answerOf(c *call, ask asker, gone func() bool, gate bool) string {
	args := map[string]string{"call": c.ID, "tool": c.Tool, "input": string(c.Input), "dir": c.Cwd}
	heard := time.Now()
	for !gone() {
		ctx, cancel := context.WithTimeout(pluginsdk.Own("check a tool call"), askFor)
		answer, err := ask(ctx, args)
		cancel()
		switch {
		case err != nil && time.Since(heard) >= silentFor && gate:
			return goneText
		case err != nil && time.Since(heard) >= silentFor:
			return ""
		case err != nil:
			time.Sleep(min(askAgain, silentFor))
			continue
		case answer.State == callpolicy.Allow:
			return ""
		case answer.State == callpolicy.Deny && answer.Text != "":
			return answer.Text
		case answer.State != callpolicy.Wait:
			return noPolicyText
		}
		heard = time.Now()
	}
	return leftText
}

func askCore(ctx context.Context, args map[string]string) (callpolicy.Answer, error) {
	var answer callpolicy.Answer
	dirs, err := paths.Resolve()
	if err == nil {
		err = dirs.CheckRuntime()
	}
	if err != nil {
		return answer, err
	}
	c, err := rpc.Dial(ctx, dirs.CoreSocket())
	if err != nil {
		return answer, err
	}
	defer c.Close()
	if err := c.SignIn(ctx); err != nil {
		return answer, err
	}
	err = c.Call(ctx, "command.run", map[string]any{"id": cmdid.AgentsCallCheck, "workspaceId": contract.WorkspaceFromEnv(), "caller": os.Getenv(sessionEnv), "args": args}, &answer)
	return answer, err
}

// orphaned says that the agent is gone. A shell can stand between, so the parent of the parent counts too.
func orphaned() func() bool {
	parent := os.Getppid()
	grand, err := proc.ParentPID(parent)
	return func() bool {
		if os.Getppid() != parent {
			return true
		}
		if err != nil || grand <= 1 {
			return parent <= 1
		}
		now, err := proc.ParentPID(parent)
		return err != nil || now != grand
	}
}
