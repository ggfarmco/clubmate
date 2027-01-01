# Harnesses: how to add an agent

A harness is a program that runs an agent session, such as Claude Code or Codex. Clubmate knows each one through an adapter in `plugins/agents/agent/<id>`. A new harness is that folder and one line in `plugins/agents/agent/modules/modules.go`. No other plugin and no client changes: they read the agents, their models and what each one can do from `agents.models`.

`agent/probe` is the proof. It is a small adapter for tests, and its change touched no product plugin and no client.

## Steps

1. **Find the protocol.** An agent that speaks ACP takes `acpconn.New` as its `Connect`. Another protocol needs its own `harness.Conn`, as `agent/codex` has for the App Server.
2. **Write the adapter.** `agent.Agent` is all that Clubmate needs: `ID`, `Label`, `Bin`, `Scope`, `Launch`, `Auth` and `Session`. `ID` is lower case, goes into stored records and never changes. Make it the lower-case form of `Label`: some lines have only the id and build the name from it (`agentsapi.AgentName`).
3. **Add abilities.** Each one is a small interface in `agent/agent.go` or `harness/harness.go` (see below). Leave out what the agent can't do. Never write an ability that only half works.
4. **Register it** in `modules.go`.
5. **Run the suite.** Call `harnesstest.Run` on a fake of the agent. `Subject.Cannot` holds the reason for each ability that the agent lacks, and the suite checks that the adapter refuses it.
6. **Try it in the test app**: a new session, a child of another agent, a Factory step, a cron job.

## Abilities

| Interface | What it opens |
|---|---|
| `Installer`, `Sized` | Clubmate installs the adapter itself and tells its size |
| `Accounter`, `Branded` | the account, the company that gets the text, the glyph |
| `CallGates`, `CallHook` | Tool call gates, voice commands. A `CallHook` returns `callpolicy.Command` with its own id, and the hook program asks its `Uses` |
| `Marked` | finds the processes that a crash left, when `Bin` is not in their command line |
| `Slots` | the resource limits (`slots`) |
| `Discusser` | discussions, and quiet sessions of the Factory |
| `DayOnly` | says why a `Discusser` does not run at night |
| `Reviewer` | land gates with a review |
| `Asides` | asides |
| `Service`, `VoiceModer` | the voice assistant |
| `TextMaker`, `TextReady` | short texts: titles, summaries. `harness.Spares` keeps what `Warm` got ready |
| `PromptKeeper` | the agent can tell later which prompts a thread has (`harness.PromptFinder`), and which error means that the thread is gone |
| `RoleModeler`, `Armed`, `Settled` | the model of a role, model `auto` |
| `ModeLister`, `ModeLabeler` | the modes before the first session, and their names |
| `ContextReader`, `Usage`, `LimitReader` | the context, the tokens, the limits of the account |
| `Timed` | how to read the times of its tool calls. Without it a very short call has no known time |
| `harness.Rewinder`, `Compacter`, `SignIner`, `QuotaReader`, `ModelLister`, `TextRunner` | calls that only some connections have |

`Resume`, `Fork`, `Steer` and `ExtraDirs` are not interfaces: the process tells them in `Info.Caps`.

## What the agent can't do

`agent.May` (`agent/may.go`) is the only rule. It makes the reason, and `agents.models` gives it in `can.actions` under the name of the action. A form shows the reason beside the agent before the start. A start that comes another way gets the same text from `agents.new`. A plugin never builds this text and never compares an agent id.

## Rules for plugins

- **A new record names its agent**: a job, a trigger, a Factory agent, a discussion. When the user picks none, take `isDefault` of `agents.models`; `for: job` gives the agent of work that nobody watches.
- **An old record with no agent** means `agentsapi.LegacyAgent` (`claude`), also after the user changes the main agent.
- **A failed read of the catalog refuses nothing.** `agents.new` checks again.
- **A form remembers nothing of one agent.** The models and the modes of each agent come from its own entry.

`TestOnlyAdaptersNameAnAgent` looks for agent names in the Go and Swift code outside the adapters. The files that may have one are in its list, each with the reason. Before you add a file there, look for an ability that the adapter can declare.

## The probe

Set `CLUBMATE_AGENTS_COMMAND_PROBE` to the fake agent (`plugins/agents/internal/fakeagent`) before the core starts. `Probe` is then in each list of agents, with the models `probe-1` and `probe-2`. It echoes each prompt. Without the variable nobody sees it.
