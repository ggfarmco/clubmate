# Clubmate in roots

One model of the whole of Clubmate in the [roots](../../roots) language: what each part keeps, what it lets whom do,
what happens by itself, and what each part leaves out. Read it like code: a module is a file of 100 to 400 lines, sixteen are longer, up to 650.

## Read it

| To find | Open |
|---|---|
| which processes there are and what each hosts | [system.roots2](system.roots2) |
| what a module asks, hears and emits | [MAP.md](MAP.md), made by `roots-next map` |
| a word of the model (`command`, `policy`, `storage`) | [architecture/clubmate_app.roots2](architecture/clubmate_app.roots2) |
| ids and small types every module uses | [types.roots2](types.roots2) |
| one part of the app | the file of its module, below |

| Folder | Holds |
|---|---|
| `core/` | the core process: workspaces, the bus, plugins, commands, terminal sessions, slots of the UI, notifications |
| `agents/` | the agents plugin, one module for each thing it does |
| `factory/`, `git/`, `secrets/`, `voice/`, `remote/` | the plugins with more than one module |
| `plugins/` | the plugins with one module each |
| `clients/` | the Mac app, the Companion, the CLI, the relays, the host of a terminal session |

In an editor with `roots-next lsp`: `gd` on a name goes to its declaration, on a path of `code at` to the code; `K`
explains a word; the symbol search finds a command by its name.

A module begins with what it leaves out (`[partial("…")]`), then its data, its events, the outside it asks, its
commands, its policies and its entries. **Read the `[…]` notes as part of the logic**: what is not written does not
happen, but for what they name.

## Lines that need a word

| Line | Reads |
|---|---|
| `for each t in Turn where t.session = session and state = running` | the turns of this session that run: a bare name at the left of a comparison (`state`) is a property of the record, a name at the right is one the command knows |
| `ask Git.tree(w) { tree(id) goes on; gone { … } }` | the lines below the ask, in the same block, run only after the answer `tree`, and `id` is known there; after `gone` only its own lines run |
| `ask Agents.may_prompt(session, from)` with no braces | when the other one refuses, this command refuses with the same code, and what it changed is undone |
| an `ask` with no `goes on` | the lines of one answer run, then the lines below the ask, unless a line rejects |
| `reject busy if held` | it stops: the caller hears `busy`, and all that was changed is undone; `ignore` does the same, and the caller hears no error; in a `for each` directly in an `every` or `starts` block both end that turn of the loop only |
| `return note = why` | sets the answer and does not stop: the lines below still run |
| `commit` | what stands above it stays, also when a line below rejects |
| `[within 5 seconds, once]` | how long it waits and how often it asks; then `no answer { … }` runs |
| `[unbounded, once]` | it waits as long as it takes; on a port: for each ask that says nothing else |
| `[not undone]` | what the outside did stays done when the command rejects later |
| `t becomes failed` | the record's state changes, in the ways its state list allows |
| `whenever a Recent where recent.at + 10 seconds <= now { … }` | as soon as it is true for a record, for each such record |
| `asks: Flag = any(h in Hold: …)` in a record | computed at each read, never set |
| `a or b and c` | `and` binds first: `a or (b and c)` |
| `sorted by at` | the smallest first: the oldest, `a` before `b` |
| `Task { id = new TaskNumber; title }`, `return id, created = yes` | a bare name where values are given by name: `title = title` |
| `= unstated "…"` | the model does not say how it is found; the text says what it means |
| `[partial("…")]` with `{}` | the command exists; the words say what it does and the model leaves out |
| `[inherited("…")]` | the code does so, nobody chose it here; `[decided by owner("…")]` was chosen |

## Check it

```
R=../../roots/target/release/roots-next     # the roots repository beside this one, at S202 or later
$R check model                              # no error is expected; a warning names what a `[partial]` hides
$R scenarios model                          # the examples of a module, run on the model; `check` runs them too
$R scenarios model --json > plugins/backlog/testdata/scenarios.json
$R fmt model --width 110
$R map model > model/MAP.md
$R say model --out /tmp/say                 # each module in plain words, for a reader who knows no roots
python3 model/commands.py                   # every command of every plugin.json is there, with its arguments
```

A path of `code at` or `docs at` that does not exist, and a section that a document does not have, are errors.

A handoff gives a session a new id: `agents.successor { old: SessionId [goes on as next]; … }`. So a module that keeps a
`SessionId` in a record and hears an event of Agents about it is an error (`left_behind`) until it says what becomes of
the record: a rule on `agents.successor` or a command such as `handed_off(from: SessionId [goes on as to], to: SessionId)`
that changes it, or `[except left_behind, inherited("…")]` on the record with what happens to it. `grep -rn "lost at a handoff" model`
lists what a handoff loses.

## Scenarios

[plugins/backlog_scenarios.roots2](plugins/backlog_scenarios.roots2) shows the rules of Backlog on examples: `given`
a start, `when` somebody asks, `then` what must be true. They run twice. `roots-next check` runs them on the model.
`TestModelScenarios` in `plugins/backlog` runs the same steps on the real plugin, once as an MCP tool and once as `cm`
from an agent's shell (`CLUBMATE_MODEL_SCENARIOS=1 go test -run TestModelScenarios ./plugins/backlog`; it takes about 2 minutes, so only the nightly run includes it), and compares each answer, each event and each request to Agents and Factory with what the model
predicts. It reads `plugins/backlog/testdata/scenarios.json`, so it needs no `roots-next`; write that file again after a
change of the scenarios or of the module. When the two differ, one of them is wrong: decide which, then change it.

[agents/handoff_scenarios.roots2](agents/handoff_scenarios.roots2) shows what the next session has after a handoff. These
run on the model only; `TestTheNextSessionInheritsEachFieldThatNoRuleExcludes` holds the code to the same rule.
[agents/landing_scenarios.roots2](agents/landing_scenarios.roots2) shows that a change keeps its place in the landing
queue at a handoff; `TestQueueSurvivesRestart` checks the same on the code.

They are examples, not a proof. A rule with no scenario is not compared, and two requests at once cannot be shown.
A list of cards that comes from Factory changes one task at most: the plugin does not promise the order of the events of
several tasks.

## Write a module

The pattern is [plugins/awake.roots2](plugins/awake.roots2). The language in 170 lines is `roots/next/spec/TOUR.md`; the
reference is `roots/next/spec/LANGUAGE.md` (§ 13 has the short forms).

1. **Read the document and the code first.** The model follows the code. Where they differ, the model follows the code
   and an `[open("…")]` note says what the document says.
2. **Say what a person must know, not all the code does.** Data that outlives a call, who may do what, each refusal a
   caller can meet, what happens by itself, what is told to others, what the outside is asked for and what follows
   when it does not answer. Leave out: words of the UI, rendering, caches that change no answer, logging, retries of a
   write, conversions, migrations.
3. **The first lines say what is left out**: one to four `[partial("…")]` above `module`, each one line. A command that
   is not modelled keeps its name, its arguments and its own `[partial("…")]` that says in a few words what it does.
   No other "not written yet" stays.
4. **Names carry the meaning.** Take the words of the document. A text after a property says what the name cannot.
5. **Notes are rare and short**: `[decided by owner("…")]` for a rule the user made and why, `[inherited("…")]` for a
   surprise in the code, `[open("…")]` for a real question. One line each. No line numbers, no names of Go functions.
6. **Short lines, one level.** A condition of more than two lines gets a derived property or a `block` with a name.
   An `ask` whose good answer continues the work says `at(tree) goes on`, its refusals stand beside it, and the work
   goes on below the ask, not inside it. The bound that most asks of a port share stands on the port:
   `port Git "…" [unbounded, once] { … }`.
7. **The order**: values, records, events, ports, commands, blocks, policies, entries, stores.
8. **Another module is asked, not copied**: `ask Agents.busy(w) [within 10 seconds, once] { … no answer { … } }`, and
   `whenever Agents.agents.changed(workspace) happens { … }`. A module of the same process is asked with no bound.
   Name only the parts of an answer that you use: `ask Agents.facts(session) { done(night, afk) goes on }` finds them by
   name, wherever they stand.
9. **Who may call** stands after `by`. One plugin only: `reject git_only if caller.plugin != PluginId("git")`. The same
   form passes an id on as another type: `AnySessionId(session)`, `Text(card)`.
10. An id type of one module stands at the top of its file; one that several modules use stands in `types.roots2`.
