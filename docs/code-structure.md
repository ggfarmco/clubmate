# Code structure

Where new code goes, when to extract, and what the checks refuse. `ARCHITECTURE.md` has the layers between packages; this page has the rules inside a plugin.

## Shape

A **module** is a package `plugins/<plugin>/internal/<module>`. It owns its data, its lock and its storage keys. `package main` of a plugin is wiring: it builds the modules and connects them.

- **Decisions** are in `rules*.go`. Such a function takes facts and returns a result. It has no `context.Context`, port, lock, disk, network or clock: `now` is an argument.
- **Actions** are in all other files. They gather facts, call a decision, store the result, unlock, then tell others.
- **Ports** are small interfaces in `ports.go`, declared by the module that calls them. A port exists only for disk, network, processes, the clock, `pluginsdk.Host` or another module.

A module never writes the data of another module. It asks through a port, by a named operation (`landing.MarkTold(id)`), never through a general `Edit(func)`. `plugins/<plugin>/MODULES.md` is the map: it names the owner of each file and of each section of stored state. `plugins/agents` ([map](../plugins/agents/MODULES.md)) and `plugins/factory` ([map](../plugins/factory/MODULES.md)) have one. The session `record` of agents is cut into one struct per owner (`landingSection`), and the JSON stays flat, because stored sessions and store-build phones read it. A package moves out of `package main` when its first code moves or when a feature first needs it. The first package of Factory on this form is `plugins/factory/internal/dossier`, which owns the storage keys `dossier/` and the folder of the document copies (`factoryapi.DossierFolder`). The components that `package main` holds today, structs with their own lock, are a temporary form: make no new ones.

An example, module `parcels`. `rules.go`:

```go
func advance(q queue, tip string, now time.Time) (queue, bool) {
	if q.Tip == tip || now.Before(q.RetryAt) {
		return q, false
	}
	return queue{Tip: tip}, true
}
```

`ports.go` and `parcels.go`:

```go
type git interface {
	Tip(ctx context.Context, branch string) (string, error)
}

func (m *Module) Check(ctx context.Context) error {
	tip, err := m.git.Tip(ctx, m.branch)
	if err != nil {
		return err
	}
	if moved, err := m.move(ctx, tip); err != nil || !moved {
		return err
	}
	return m.notes.Moved(ctx, tip)
}
```

`move` holds the module's write lock: it calls `advance` with a copy, stores the result and shows it to readers only after the store succeeds. Git runs before the lock and the note goes out after it. `advance` gets a table test with no fakes.

## When to extract

| Case | Rule | Who checks |
|---|---|---|
| A command id, JSON key, storage key prefix, topic, env name or user text | Defined once. | the `cmdid` test, `make lint-copies`; archlint for ids in Swift |
| A mechanism on the closed list | Only through the shared tool, from the first use. | archlint |
| A mechanism not on the list | The second module that needs it extracts it and proposes it for the list. | review |
| The same edit made in two places | The two places become one in the same commit. | review |
| Looks the same, describes different things | Not merged. The reason goes to `tools/duplint/allow.txt`. | `make lint-copies` |
| An abstraction with one user | Refused, except a port. | review |
| A parameter that exists for one caller | The abstraction is wrong: split it back. | review |

**The closed list:** decoding command args; change-and-store under a lock; a ticker loop; a fake Host in tests; a command id as a string in Swift.

## Shared tools

| Mechanism | Tool today | Planned |
|---|---|---|
| Command args | `pluginsdk.DecodeArgs`, `CommandRun.Decode`, `CommandRun.DecodeNamed` | `pkg/pluginsdk/command`: one table per plugin with id, typed handler and who may call it, checked against `plugin.json` |
| Ticker loop | `pluginsdk.Every` | |
| Change and store | none | `pkg/pluginsdk/state`: `Update(ctx, key, func(*T) error)`, one lock per key |
| Fake Host in tests | none | `internal/testutil/fakehost` |
| Command ids in Swift | none | `CommandID.swift`, generated from the manifests |
| Work per key: one run and at most one more queued | `plugins/internal/coalesce` `Keyed` | |
| A list another plugin holds, read in the background and kept per key: one read at a time, an answer older than the last change is dropped, a redraw only when it differs | `plugins/internal/coalesce` `Lists` | |
| A repeated change is done once: the ids that an object applied, kept with it for 9 days, and the short print of the fields that a client saw | `pluginsdk` `AppliedState`, `StartApplied`, `FinishApplied`, `PruneApplied`, `AppliedLife`, `Seen` | |
| Open a page for the one who asked, and fail when no app took it | `Host.ShowPlace`, `pluginsdk.ErrNoApp`; `Host.OpenPlace` when the caller needs the answer, a target or a node | |
| The people of a workspace in a plugin | `Host.NewPeople`: `Of` and `Find` for a render, `Fresh` for a render that must not show an old list (it refuses while the list is being read, and `Changed` comes after it), `Read` for a decision, `Changed` for the event `people.changed`, `Author` for the name of a person whom a record keeps with `pluginsdk.AuthorOf`. No plugin works out from grants who sees a workspace or a board | |
| Work that a plugin does for itself, and the rights of the one who asks | `Host.Own(reason)` for a loop, a timer or a start; `pluginsdk.After(ctx)` for the rest of a handler's work; an `http.Server` gets its `BaseContext` from `Host.Own`; `pluginsdk.AsPlugin(ctx, reason)` for a result that is due by a role or a read for the plugin's own decision; `pluginsdk.May`, `pluginsdk.IsPerson`, `pluginsdk.MayOn` for the board of an object, `Subject.MayStartAgents` | |
| Files, texts, lists | `pkg/files`, `pkg/texts`, `pkg/lists` | |

A new tool replaces old copies: its landing converts at least two users, the rest become backlog tasks. A mechanism whose tool is only planned may be written by hand until the tool lands.

## Tests

- **Decisions:** table tests in the module's package. No Host, no app.
- **Actions:** the module with fakes of its own ports.
- **Full start** (core and plugin process), only for these four, each in a file with its name:

| File | For |
|---|---|
| `restart_*_test.go` | state that survives a restart |
| `contract_*_test.go` | a contract between plugins |
| `protocol_*_test.go` | the agent protocol, with the fake agent |
| `store_contract*_test.go` | what a store-build phone reads |

This says at which level to write a test, not that it stays: tests are scaffolding, and [testing.md](testing.md) says which of them stay after the landing. When a module moves, a rule test that stays replaces the full-start tests that prove the same rule.

## What archlint checks

`tools/archlint` (`make lint-structure`, the land test, CI) compares the change with its merge base. "Rise" is more than in the base, per plugin. The checks that block need a `MODULES.md`; `pure` also runs in a plugin that has only a ceiling.

- `loose`: a field of `app` or `session`, or a field of `record` outside a section of the map. A rise fails.
- `locks`: a `sync` or `atomic` field or variable in `package main`. A rise fails; a lock in a module package is free.
- `outside`: a write to a section from a file of another module. A rise fails.
- `imports`: only `plugins/agents/acp`, `plugins/agents/agent/*` and `plugins/agents/internal/fakeagent` import `plugins/agents/acp`, also in tests. It takes no allow line.
- `bag`: a function that takes `*app` or `*session`. It fails when the number rises and is above `tools/archlint/ceiling.txt`. The ceiling only goes down: a structure landing lowers it to its own result plus 40, and archlint refuses a higher one.
- `pure`: a context, port, lock, disk, process, network, clock or `pluginsdk` in `rules*.go`. Any fails.
- `map`: a file of `package main` or a folder of `internal/` that is not on the map exactly once, or a row that names something gone. Any fails.
- `starts`: a full-start test outside the four kinds of file. Only reported until the fake Host exists.
- `screenKeys`: a plugin writes a storage key with the name of a selection or a device (`selected/`, `viewer/`, `sort/`, …). What is open, chosen or folded lives in the client ([sdui-protocol.md § Live screens](sdui-protocol.md#live-screens)). A rise fails. A key that names stored data and not a view, as `device/` of a paired phone, takes a line in `allow.txt`.
- `mechanics`: a hand-written copy of the closed list. Only reported until the tool of that line exists.
- `askers`: two checks on every plugin, over the whole tree and not only the change. Any fails.
  - `context.Background()` or `context.TODO()` in a plugin. Such work names nobody, so the core refuses what it asks for. The way out is the context of the handler, `pluginsdk.After(ctx)` when the work outlives it, or `Own(reason)` for a loop, a timer or a start.
  - `pluginsdk.AsPlugin` in a function that is not in `asPluginPlaces` (`tools/archlint/askers.go`). A place is right in two cases only: the result is due by a role and not by the right of this person, or the plugin reads for its own decision and shows nothing of it to the one who asked. A function that passes the right on is marked as a wrapper, and each function that calls it needs a line of its own. A line whose function no longer uses it fails too.
- `complexity`: a new or grown function that is hard to read. See [Complexity](#complexity).

A failure names the place and the way out. For an urgent fix, a line in `tools/archlint/allow.txt` lets a counted number through, with the reason and who said yes. `pure`, `map` and `askers` take no such line: their way out is always open, and a new place for `AsPlugin` is a change to its table, where a reviewer sees it.

### Complexity

archlint scores each function of `plugins`, `pkg`, `internal` and `cmd` with gocognit (a library, its version is in `go.mod`), without the tests, and compares it with the function of the same folder and name in the base. A function that did not grow never fails.

| Score of a new or grown function | What happens |
|---|---|
| up to 15 | Nothing. This is the goal. |
| 16 to 25 | A note. |
| 26 to 40 | Fails without a line in `tools/archlint/complexity.txt`. |
| above 40 | The line also says who said yes. |

A line is `<folder> <function> <number> <kind> # why; yes: <who, where>`, for example `plugins/factory (*app).room 30 dispatcher # one case for each button`. It lets the function through up to its number. The kinds:
- `reason`: why the function is better whole. Do not cut a function into pieces only for the score.
- `dispatcher`: a flat switch that only picks a handler. The limits are the same; the word keeps these apart from real decisions.
- `debt`: the function stood before this check. The number may only go down, and a base that has the file takes no new `debt` line. In such a base `debt` is only a record: it lets no growth through, also not up to its number. Growth needs a `reason`.

A line works for the change that adds or changes it; once it is in the base word for word it is a record, and more growth needs a changed line. A function that is renamed or goes to another folder is new, so it needs a line under its new name. When a function gets simpler, archlint prints a note: lower the number or remove the line in the same change.

It does not see a function literal outside a function, and it reads calls by name, so it can miss a recursion between methods.

## Map changes

These need the user's yes **before** the work: a new module (a new row), a port between two modules, a new shared tool, a line in `allow.txt`. These do not: the package of a module on the map, a new file in a row, a field in a section of its own module.

The ceiling is not on this list, because it only goes down. A change that has to pass it gets a `bag` line in `allow.txt`.

archlint prints `map changed: …` for a new row, a section that moves or an allow line. The task or the commit message says where the user said yes.

## Weekly run

One session does this once a week:
1. Read the counts: `go run ./tools/archlint -report`, and the same with `-tree <commit of a week ago>` for the trend.
2. Read one module in full and compare it with its numbers. A number that fell while the code got worse is a finding.
3. Write one page for the user, outside the repo: counts and trend, each map change with its yes, what moved, the median time of the structure steps on the board.
4. Add structure cards to the board: about 30% of the cards, until no section has a write from outside its module **and** fewer than 700 functions take `*app` or `*session`; then 10%. The user can drop a card.

Pick a module that no open card touches, the most often changed first. A structure landing is small and changes no behaviour; a bug found on the way is its own fix.
