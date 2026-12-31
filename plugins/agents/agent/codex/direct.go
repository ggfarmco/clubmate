package codex

import (
	"context"
	"path/filepath"
	"slices"
	"strings"

	"clubmate/plugins/agents/agent"
	"clubmate/plugins/agents/agent/npm"
	"clubmate/plugins/agents/harness"
	"clubmate/plugins/internal/environ"
)

const (
	// DirectVersion is the Codex that the adapter was checked with. TestSchema checks a new one.
	DirectVersion = "0.180.0"
	// directMarker is in the command line of each process of the direct route.
	directMarker = "@openai/codex/bin/codex.js"

	directDir = "codex"
	serverArg = "app-server"
)

var directPackage = npm.Package{Name: "@openai/codex", Version: DirectVersion, Bin: ID, Label: label}

// Direct runs Codex through its App Server, with no codex-acp between.
type Direct struct{ Agent }

const (
	noTerminalText = "Your commands run with no interactive terminal: give each program its flags for that, and don't ask for a tty."
	// The models of GPT-6 run commands in a script of the exec tool. It gives control back after 30 s, also while a gate or a slot still holds the command, and the model then ends its turn.
	waitText     = "A command can wait a long time before it starts, because Clubmate checks it first. Start each exec script with `// @exec: {\"yield_time_ms\": 600000}`. If it still yields, call wait again until the command ends. Never end your turn while a command waits."
	reviewerText = "Your sandbox is read-only and has no network. A build or a test that writes to the disk can't run here: judge from the code and the output that you are given, and never report that a test could not run as a problem of the change."
)

// withLimits tells an agent what this route takes from it.
func withLimits(text string, purpose agent.Purpose) string {
	switch purpose {
	case agent.PurposeVoice:
		return text
	case agent.PurposeReview:
		text += "\n\n" + reviewerText
	}
	return strings.TrimSpace(text + "\n\n" + noTerminalText + "\n\n" + waitText)
}

func (Direct) CallGates() {}
func (Direct) Slots()     {}
func (Direct) Reviewer()  {}

func (Direct) Marker() string { return directMarker }

// Start is what Direct tells itself about a session.
type Start struct {
	SystemText string
	// Alone is a session that nobody watches, so nobody can answer it.
	Alone bool
}

func (Direct) Installed(stateDir string) bool {
	return npm.Installed(filepath.Join(stateDir, directDir), directPackage)
}

func (Direct) Install(ctx context.Context, in agent.InstallInput) (agent.Launch, error) {
	argv, env, err := npm.Setup(ctx, MinNode, filepath.Join(in.StateDir, directDir), directPackage, environ.Drop(in.Env, dropped...), in.Installing)
	return agent.Launch{Argv: append(argv, serverArg), Env: env}, err
}

// withNoSession starts an App Server that no session has. It takes the Codex that is here: also codex-acp brings one.
func withNoSession(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	if (Direct{}).Installed(in.StateDir) {
		return Direct{}.Launch(ctx, in)
	}
	l, err := install(ctx, agent.InstallInput{StateDir: in.StateDir, Env: environ.Drop(in.Env, dropped...), Installing: in.Installing})
	if err != nil {
		return agent.Launch{}, err
	}
	bin := codexBin(filepath.Join(in.StateDir, Dir))
	servers, err := serversToClose(ctx, bin, in, l.Env)
	if err != nil {
		return agent.Launch{}, err
	}
	return served(append([]string{bin, serverArg}, confinedArgs(servers, false)...), l.Env, in), nil
}

// served is a launch that speaks to an App Server.
func served(argv, env []string, in agent.LaunchInput) agent.Launch {
	cold := process{argv: slices.Clone(argv), env: slices.Clone(env), dir: in.Root}
	return agent.Launch{Argv: argv, Env: env, Connect: func(s harness.Stream, ev harness.Events) harness.Conn {
		return newServer(s, ev, in.SessionEnv, cold, newGuard(in.CallHook))
	}}
}

func (d Direct) Launch(ctx context.Context, in agent.LaunchInput) (agent.Launch, error) {
	env := environ.Drop(in.Env, append(keys(in.SessionEnv), dropped...)...)
	l := agent.Launch{Argv: []string{in.Command}, Env: env}
	if in.Command == "" {
		var err error
		if l, err = d.Install(ctx, agent.InstallInput{StateDir: in.StateDir, Env: env, Installing: in.Installing}); err != nil {
			return agent.Launch{}, err
		}
		bin := codexBin(filepath.Join(in.StateDir, directDir))
		if in.Confined {
			servers, err := serversToClose(ctx, bin, in, l.Env)
			if err != nil {
				return agent.Launch{}, err
			}
			l.Argv = append(l.Argv, confinedArgs(servers, in.CallHook != "")...)
		}
		if in.CallHook != "" {
			if err := sandboxHolds(ctx, bin, in.Root, l.Env); err != nil {
				return agent.Launch{}, err
			}
		}
	}
	if in.CallHook != "" {
		l.Argv = append(l.Argv, hookArgs(in.CallHook)...)
	}
	for _, k := range slices.Sorted(slices.Values(keys(in.SessionEnv))) {
		l.Env = append(l.Env, k+"="+in.SessionEnv[k])
	}
	return served(l.Argv, l.Env, in), nil
}

// Modes are the permission modes of a new session.
func (Direct) Modes() *harness.ModeState { return modeState(modeAuto, false) }

func (Direct) Session(in agent.SessionInput) agent.SessionParams {
	return agent.SessionParams{Start: Start{SystemText: withLimits(in.SystemText, in.Purpose), Alone: in.Purpose != agent.PurposeWork}, McpEnv: map[string]string{sessionEnv: in.RecordID}}
}
