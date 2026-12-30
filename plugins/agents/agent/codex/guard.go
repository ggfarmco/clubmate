package codex

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"syscall"
	"time"

	"clubmate/pkg/pluginsdk"
	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/agents/internal/callpolicy"
	"clubmate/plugins/agents/internal/procgroups"
)

const (
	hookSource   = "sessionFlags"
	hookBlocked  = "blocked"
	hookStateKey = "hooks.state"
	// hookSeconds is a day: a gate can hold a call for as long as its review takes.
	hookSeconds = 86400

	sandboxLimit = 20 * time.Second

	hooksOffText   = "the hooks of Codex are turned off, or its administrator allows only their own"
	breachText     = "Codex started %s without the tool checks of Clubmate, so the turn was stopped. Start the session again, or pick another agent."
	noSandboxText  = "Codex can't start here: its sandbox does not work on this computer, so nothing would hold its commands in the project: %s. On Linux it needs user namespaces: install bubblewrap, or allow them for Codex. Or pick another agent."
	sandboxSilence = "it gave no reason"
)

// CallHook is the hook command of a session. It is the same for each session, so its hash stays the same: the program finds the session in its environment.
func (Direct) CallHook(bin, root string) string {
	return callpolicy.Command(bin, root, ID)
}

// hookArgs give the process the hook of Clubmate. The hooks of the user stay as they are. An interactive terminal is off, since what goes into its input later passes no hook.
func hookArgs(command string) []string {
	quoted, _ := json.Marshal(command)
	hooks := fmt.Sprintf(`hooks={PreToolUse=[{matcher=".*",hooks=[{type="command",command=%s,timeout=%d,onFailure="block"}]}]}`, quoted, hookSeconds)
	return []string{"-c", hooks, "--disable", "unified_exec_tty"}
}

// guard watches that each call of a session passed the hook of Clubmate. The mutex of the server guards it.
type guard struct {
	command string
	// off is why the hook does not run. Then the plugin decides if the session may work.
	off     string
	checked map[string]bool
}

func newGuard(command string) guard { return guard{command: command, checked: map[string]bool{}} }

func (g *guard) on() bool { return g.command != "" && g.off == "" }

// note reads one notification and names a call that runs with no check.
func (g *guard) note(method string, params json.RawMessage) string {
	if !g.on() {
		return ""
	}
	switch method {
	case noteHookEnd:
		var n hookEnd
		if json.Unmarshal(params, &n) == nil && n.Run.Source == hookSource && n.Run.Status != hookBlocked {
			g.checked[n.Run.ID[strings.LastIndex(n.Run.ID, ":")+1:]] = true
		}
	case noteItemStarted, noteItemEnd:
		var n notification
		var it item
		if json.Unmarshal(params, &n) != nil || json.Unmarshal(n.Item, &it) != nil || !passesHook(it) {
			return ""
		}
		if method == noteItemEnd {
			delete(g.checked, it.ID)
		} else if !g.checked[it.ID] {
			return named(it)
		}
	}
	return ""
}

// passesHook says that Codex shows this kind of call to the hooks first. The user's own command and more input for a command that runs are no new calls.
func passesHook(it item) bool {
	switch it.Type {
	case "fileChange", "mcpToolCall":
		return true
	case "commandExecution":
		return it.Source != "userShell" && it.Source != "unifiedExecInteraction"
	}
	return false
}

func named(it item) string {
	switch it.Type {
	case "fileChange":
		return "a change of files"
	case "mcpToolCall":
		return it.Server + "." + it.Tool
	}
	return "`" + withoutShell(it.Command) + "`"
}

// breach stops each turn that runs, also of the subagents. The turns of the sessions end with an error.
func (c *server) breach(what string) {
	c.mu.Lock()
	for _, t := range c.threads {
		if t.run != nil && t.run.breach == nil {
			t.run.breach = &harness.Error{Code: harness.CodeInternal, Message: fmt.Sprintf(breachText, what)}
		}
	}
	turns := make([]turnRef, 0, len(c.active))
	for thread, id := range c.active {
		turns = append(turns, turnRef{ThreadID: thread, TurnID: id})
	}
	c.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(pluginsdk.Own("stop a turn with an unchecked call"), interruptLimit)
		defer cancel()
		for _, t := range turns {
			if err := c.rpc.Call(ctx, methodTurnInterrupt, t, nil); err != nil {
				fmt.Fprintf(os.Stderr, "agents: codex: stop a turn with an unchecked call: %v\n", err)
			}
		}
	}()
}

func (c *server) HookOff() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.guard.off
}

type hookState struct {
	Hash    string `json:"trusted_hash,omitempty"`
	Enabled bool   `json:"enabled"`
}

// trustHook gives the part of a thread's config that lets the hook of Clubmate run, by the hash that this Codex makes of it. A session that nobody watches gets no other hook.
func (c *server) trustHook(ctx context.Context, cwd string, alone bool) map[string]hookState {
	c.mu.Lock()
	command := c.guard.command
	c.mu.Unlock()
	if command == "" {
		return nil
	}
	var res hooksResult
	err := c.rpc.Call(ctx, methodHooks, hooksParams{Cwds: []string{cwd}}, &res)
	state, off := map[string]hookState{}, hooksOffText
	for _, folder := range res.Data {
		for _, h := range folder.Hooks {
			switch {
			case h.Source == hookSource && h.Command == command && h.Hash != "":
				state[h.Key], off = hookState{Hash: h.Hash, Enabled: true}, ""
			case alone:
				state[h.Key] = hookState{}
			}
		}
	}
	if err != nil {
		off = fmt.Sprintf("%s: %v", methodHooks, err)
	}
	c.mu.Lock()
	c.guard.off = off
	c.mu.Unlock()
	return state
}

// sandboxHolds runs a command in the sandbox before the session does. Without user namespaces the sandbox of Linux runs nothing at all.
func sandboxHolds(ctx context.Context, bin, root string, env []string) error {
	if runtime.GOOS != "linux" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, sandboxLimit)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "sandbox", "-c", `sandbox_mode="workspace-write"`, "--", "true")
	cmd.Dir, cmd.Env = root, env
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	cmd.WaitDelay = killDelay
	out, err := procgroups.Output(cmd, true)
	if err == nil {
		return nil
	}
	why := strings.TrimSpace(string(out))
	if why == "" {
		why = sandboxSilence
	}
	return fmt.Errorf(noSandboxText, strings.TrimSuffix(firstLine(why), "."))
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

var _ agent.CallHook = Direct{}
