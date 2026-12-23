# Review rules

What a land review checks in this repo, after the correctness of the change. The rules of the code are in [docs/code-structure.md](docs/code-structure.md), the owner of each file of `plugins/agents` in [plugins/agents/MODULES.md](plugins/agents/MODULES.md).

## Check

- **Store builds.** A phone from the App Store can be months old. What the Mac and the phone exchange, or the phone stores, may get new fields; nothing is renamed, removed or changes its meaning ([docs/remote.md](docs/remote.md)).
- **Stored state.** State that a user or an agent relies on survives a restart of the plugin and the core. Old stored values still load.
- **Order.** Each request runs in its own goroutine: state set for a later handler names its target, and a lock is not held over storage, a subprocess or the network.
- **After success only.** A handler checks its arguments before it changes stored state, and writes a cache entry or a done mark only after the work succeeded.
- **One rule, one place.** What a session, task or notification means to the user is decided in the Go plugin; the Mac and the phone show that field.
- **Callers.** A user-only check refuses a call from an agent session.
- **Private details.** No file or message holds a name, path or project of the user.

## Skip

- What `make lint` finds: copies, colours, locks and state outside their module.
- Style, naming, wording, and tests you would add.

## Tests

Read each test that the diff adds against [docs/testing.md](docs/testing.md) § Which tests stay. A new test that does not have to stay is a P1, with its file and line: it only helped to write the code, another test shows the same behaviour, or its failure is one that no user would miss. A missing test is never a finding.

## Blocking questions

A yes to one of these is a P1, with its file and line.

1. Is the same edit made in two places?
2. Does a new test start the app for a rule that a plain function decides?
3. Does the diff add a module, port, shared tool or allow line, and nothing in the task shows the user's yes?
