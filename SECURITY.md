# Security

## Reporting a vulnerability

Report it privately through GitHub: [Security → Report a vulnerability](https://github.com/ggfarmco/clubmate/security/advisories/new) on this repository. Please don't open a public issue, pull request or discussion for it, and don't send it as an in-app problem report (those go to the developers' relay and are read by agents).

Include what an attacker needs (an agent session, a paired phone, a web page, a relay token, a process on the Mac), the steps, and what they get. You'll get an answer in the advisory thread; a fix lands in a release and the advisory is published with it.

Only the latest release gets fixes. Clubmate ships often, so update before you report.

## Trust model

Clubmate runs agents with your user's rights on your Mac. What it guards, and what it doesn't:

| Actor | Treated as | Where it's written down |
|---|---|---|
| You, in the app, the CLI outside an agent session, or a paired phone | the user | [Agents § Approvals](docs/agents.md#approvals), [Remote § Security model](docs/remote.md#security-model) |
| An agent using the MCP tools | limited: agent-visible commands only, destructive ones ask you, its own workspace only | below |
| A process an agent runs (its shell, `cm`, its MCP server, a hook) | an agent, when the core sees it under the agent's process; it may name only a session that process runs | below |
| Any other process running as your user (a plugin, a script, a process that left the agent's tree) | the user while you are alone: the socket is not a boundary. When somebody else has access and the process is not under a terminal of yours, it only reads | below |
| Web pages, report bundles, files in a repo | untrusted data | [Agent browser](docs/browser.md), [Remote § Problem reports](docs/remote.md#problem-reports) |
| The push relay and its callers | authenticated per Mac by a token | [Push relay](docs/push-relay.md) |

### The socket is not a boundary

The core listens on a unix socket in your runtime dir, mode `0700`, and checks that a peer has your uid. When it accepts a connection it reads the peer's pid and walks up its parents. When the peer or its process group is an agent process that the agents plugin registered (`process.register` with `agent: true`, checked by pid and start time), or a parent is one, or the peer is already gone while agents run, the connection is a session connection, whatever the process says about itself: `command.run` runs as an agent call (`agent: true`), so a command without `agent: true` is refused, a destructive one asks you, and the workspace check applies; the connection may call only a short list of core methods (`core.ping`, `command.run`, `command.list`, `command.capabilities`, `plugin.list`, `workspace.list`, `workspace.get`, `workspace.home`, `workspace.show`, `bus.subscribe`, `bus.unsubscribe`, `bus.head`, `notify.post`, `ui.sections`, `ui.screens`, `ui.presence`, `process.roots`, `activities.list`, `editor.state`) and gets denied for the others (`ui.act`, `ui.key`, `ui.approve`, `session.send`, `workspace.folder.add`, `storage.set` and the rest). So unsetting `CLUBMATE_AGENT_SESSION` in an agent's shell no longer makes `cm` act as you. The caller is bound to the process too: the agents plugin tells the core which sessions each agent process runs (`process.sessions`, updated on attach and detach), and `command.run` on a session connection is denied when its `caller` is not one of the sessions of the agent process that holds the peer, so code under a Codex child (one process per session) cannot act as its parent. A Claude process is shared by the sessions of one worktree: they can name each other. A peer that is already gone matches no process, so every call from it is denied.

On Linux the core reads the cgroup of the peer in place of its parents. Each agent process starts in a cgroup of its own below the service, so its children stay in it also when they outlive it, and a process number that is used again changes nothing. A peer in such a group whose agent is not registered (yet, no more, or because the core refused it) gets no connection at all.

Still open: the session id in `caller` is what the request says, so an agent can name another session of its workspace (one agent process holds many sessions, so the pid cannot tell them apart). A process that leaves the agent's tree and its process group passes as you, and that takes one line: a background job that outlives its shell and is adopted by launchd, a job given to `launchctl` or `osascript`, or a command typed into a terminal that is not under the agent. On Linux it is a program that the agent has another service start for it (`systemd-run --user`, `systemctl --user`, `ssh localhost`), or one that writes its own number into the cgroup of the service. Treat anything an agent can run as able to do what you can.

While somebody else has access to a workspace here, a process that the core finds under no agent, no plugin, no app and no terminal of yours may only read ([Who is on the line](docs/sdui-protocol.md#who-is-on-the-line)). This stops a job that left its agent, cron and tmux, but it is no boundary either: a program can open a window of a terminal app, use `ssh localhost`, make itself the main program of an `.app` or use an app whose main program runs scripts, or type into a terminal of yours.

### What an agent may do

- Only commands marked `agent: true` in their plugin's manifest, listed by `clubmate command list --agent` ([Agents § What agents can do](docs/agents.md#what-agents-can-do)). Hidden helpers and user-only commands are out of reach.
- A prompt an agent sends to another session is marked as not coming from you, so it never counts as your approval.
- Some actions stay yours: answering connect and land requests, mode and config, AFK and finish defaults, open items, the cards and permissions of messages across workspaces, graph approval and trust, pairing, companion access and the Mac's name and colours on the phone. They refuse any agent session as caller, and the core refuses them on a session connection (see above).

### Destructive commands ask you

A command marked `destructive` shows an alert in the app before it runs: closing or killing sessions, typing into a terminal, answering a session as you, removing a worktree, and others. The alert names the action, workspace, target session, the agent session that asked and every argument. Deny is the default. With no answer within 60 s, or with the app closed, the command is refused ([Agents § Approvals](docs/agents.md#approvals)). Cron jobs, triggers and graph steps call commands as an agent, so they get the same approval ([cron](docs/cron.md), [triggers](docs/triggers.md)).

### Workspace scope

An agent acts only in its own workspace. `clubmate mcp` refuses a `workspace` argument other than `$CLUBMATE_WORKSPACE_ID`, and the core refuses an agent's `session.read`, `session.send` and `session.kill` on another workspace's session ([Agents § MCP](docs/agents.md#mcp-claude-code-and-other-mcp-clients)). Some lists (`session.list`, `process.tree`) still span all workspaces.

One path crosses workspaces: `agents.send-across` sends a text to an open agent session of another workspace. It is delivered only after you allow it on a card, once or always for that direction between the two workspaces, and it is marked as not coming from you. The text is another agent's and untrusted: with "Always allow", whatever steers an agent of the first workspace can write to the agents of the second ([Agents § Messages across workspaces](docs/agents.md#messages-across-workspaces)).

### Phone and remote tokens

- The Mac listens only on its Tailscale addresses. WireGuard authenticates the hosts, and a per-device token authorises the app ([Remote § Network](docs/remote.md#network)).
- Pairing codes are 128 random bits, single use, valid 5 minutes and rate-limited per source. Device tokens are 32 random bytes; the Mac stores only their SHA-256. Revoking a device closes its streams.
- A paired phone acts as you. It reads every workspace's plugin UI, presses any of its buttons, runs the commands marked `remote` and answers any pending permission ([Remote § Security model](docs/remote.md#security-model)). Pair only devices you control.
- Pushes go Mac → [push relay](docs/push-relay.md) → APNs. Each Mac has its own relay token. Once a Mac registers the device tokens of its paired phones, the relay refuses its pushes to any other device. The relay authenticates that registration with the Mac's token alone, so a leaked token is revoked on the relay with `token rm` ([Push relay § Device binding](docs/push-relay.md#device-binding)).

### Agent browser

Agents browse in a hidden WebKit browser in the app ([Agent browser](docs/browser.md)).

- Page text is untrusted. The snapshot tool says so, and agents must not follow instructions found in it.
- The core refuses local and private network addresses: `localhost`, `.local`, loopback, private, CGNAT and link-local ranges, including DNS names that resolve there. The app refuses such names and IP literals on redirects and clicks. DNS rebinding can still slip through ([Agent browser § Address guard](docs/browser.md#address-guard)).
- Each workspace has its own cookie and sign-in store. Through the MCP tools, a sign-in made for one workspace's agent during a handoff can't be used from another workspace, but any agent session of that workspace can use it ([Agent browser § Data store](docs/browser.md#data-store)). From an agent's shell the session connection rule above applies, so `--workspace <other>` is refused too.
