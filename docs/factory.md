# Factory

The `factory` plugin runs boards: a card goes through steps, and role agents work on it. This file says what is built. Spec: `clubmate-notes/superpowers/specs/2026-12-19-factory-design.md`. Look: `design/features/board/rules.md`. How it fits Clubmate: `design/features/board/integration.md`.

## Words

Board, column, step, role, card, gate, fallback, timeline, route. A **board** has columns, steps and moves. A **card** is one idea or task on one board. A **step** is where a card is. A **move** is an allowed way from one step to another; a **back** move has a cap. An **address** names who did or decides something: `user:local`, `agent:<fa_id>`, `model:<runtime>/<model id>` (`model:codex/gpt-5.5`; the short `model:fable` means `model:claude/fable`; a runtime is an open string), `session:<agt_id>`, `cron:<job id>`, `trigger:<trigger id>`. A role filler or a gate decider is only `user`, `agent` or `model`. An address of another Mac (`peer:<mac>/…`) is refused in v1 (`ErrRemoteAddress`).

Ids: boards `fb_…`, cards `fc_…`, timeline entries `fe_…`, requests `fr_…`. A card also has a number per workspace (`#1`, `#2`, …), from 1.

## Boards and templates

`factory.board-new {template, title?, repo?, base?}` makes a draft board (`live` false, `version` 0). Only the user.

| Template | What it makes |
|---|---|
| `development` | Roles Requester (the user), Analyst, Architect, Developer, QA, Security. Steps `analyst` → `architect` → `dev` → `qa` → `security` → `merge` → `done`. The `architect` step has a gate: decider `user:local`, applies when `architecture`, fallback after 60 min to `model:fable`. `dev`, `qa` and `security` are code steps. `merge` has the final gate with no decider. Moves: the forward move of each step, and the back moves `dev→analyst` (cap 3), `qa→dev` (cap 3), `qa→analyst` (cap 2), `security→dev` (cap 3), `architect→analyst` (cap 3). |
| `blank` | The columns only. |

Both give the columns Needs you, Backlog, In progress, Blocked, Waiting for merge, Done, Archive (kinds `needsYou`, `backlog`, `progress`, `blocked`, `merge`, `done`, `archive`), automation on with 20 cards a day, and an outside wake cap of 3. A step has a `kind` for the session that runs it: `spike` for the analyst and the architect, `feature` for the developer, `review` for QA and security.

Stored in plugin storage, key `board/<workspace>/<id>`.

### Writing a board

The Board writer (an agent session, or the user) writes a board with `factory_board_write` (`factory.board-write {board, steps?, moves?, roles?, columns?, sources?, automationOn?, perDay?, outsideWakeCap?}`). Each list that the call gives replaces that whole list. A step is `{id, title, role, column, kind, code, gateDecider, gateWhen, gateAfter, gateTo, gateFinal}`: a gate field makes the step a gate (the manifest has no nested object args, so the gate is flat). A source is `{item, kind words|assumption, words}`. A title is the id when it is empty.

- On a draft board the change is made in place. A draft refuses a change that removes a step a card is on.
- A board that was live once and is switched off keeps the live rule: the change goes to `pending`, so the next switch-on shows its impact and tells the agents.
- On a live board the change goes to `pending`. A second write changes the pending board. Nothing on the board changes until the user switches it on.

The checks (each refusal is `invalid_params`): ids are 1 to 40 of `A-Z a-z 0-9 - _`, each id once; at most 64 steps and 256 moves; each step names a column and a role of the board (a step in a Done or Archive column may have no role); a step kind is `feature`, `fix`, `refactor`, `docs`, `test`, `ui-check`, `review` or `spike`; each move names two different steps of the board, once; a cap is 0 or 1 to 50; a filler, a decider and a fallback target are `user:…`, `agent:…` or `model:…`; a fallback is after a duration above 0; column kinds are the seven kinds above, and the board has a `needsYou`, a `blocked` and an `archive` column; a source of kind `words` has the user's words; `perDay` is 1 to 1000; `outsideWakeCap` is 0 to 20. A plugin cannot write a board.

### Trial

`factory_trial` (`factory.trial {board}`, read-only) checks the pending board when there is one, else the board, and returns `{ok, pending, items: [{step, problem}]}`. The items: the board has no steps; no move goes to a step from the first step; no one fills the role of a step; a gate (not the final gate) has no decider; a card on a step cannot get to Done; a back move has no cap; an agent or a `model:` filler that takes a step runs on a runtime that is not usable for the board's repo (`Executor.Runtimes(ws, repo)`, the item gives the runtime's `why`); a `model:` filler names a model that its runtime does not list. A role is filled when it has a filler or an agent has the role (see Agents).

### Switching a board on

`factory.board-on {board}` (only the user):

- A draft board becomes live with `version` 1. A switched-off board with no pending change becomes live again with the same `version`; with a pending change it takes it as a live board does.
- A live board with a pending change takes it (`version` + 1). A live board with no pending change fails with `this board is live and has no pending change`.

The reply is `{board, impact: [{card, number, now, after, kind}]}`, one row for each card that is not done or won't do. `kind` is `keeps` (the card's step and the moves from it stay), `nextMoveChanges` (the step stays, the moves from it change) or `stepRemoved` (the step is gone; `after` is empty). A card ends its current step under the old rules and keeps `boardVersion` until its next move; the next move uses the new moves. A card with `stepRemoved` gets the state `asksYou` and the ask `The board changed: where does this card go?`; the user moves it with `factory.move`. Each switch-on publishes `factory.board.changed`. The impact is also the list of cards whose agent must hear of the change (see Threads § Board change).

### Switching a board off

`factory.board-off {board}` (only the user; Switch it off on How this board works) makes a live board not live and keeps its `version`. Steps that run go on until they end (a run that ends with no result still gets its retries); no queued card starts a step, and intake and automation stop (a board that is not live refuses them). Agents may write the board and fill its roles again; a write goes to `pending`, as on a live board. `factory.board-on` (⌘↩) switches it on again and applies the pending change with its impact. The reply is the board; `factory.board.changed` goes out with `live` false. A draft board fails with `this board is off already`; an agent session or a plugin gets `only the user can switch a board off`.

## Cards and the route

`factory.card-add` puts a card at the board's first step with state `queued`. States: `queued`, `working`, `asksYou`, `waitsForApproval`, `waitsForLimit`, `blocked`, `capReached`, `done`, `wontDo`. The cards that wait for the user are those in `asksYou`, `waitsForApproval` and `capReached`; `factory.boards` counts them as `needsYou`.

**Column.** The plugin decides the column of a card and sends it as `column` in `factory.card`, `factory.cards`, `factory.move` and `factory.card-set`. The state comes first: `asksYou`, `waitsForApproval` and `capReached` show in the Needs you column, `blocked` in Blocked, `wontDo` in Archive. Else the card shows in the column of its step.

**Route.** The board's moves are the frame: a move along the route (`moveCard`) must be one of the board's moves from the card's step, or it fails with `the board does not allow this move` (`ErrNotAllowed`) and the card does not change. A forward move of a card that waits for approval at a gate fails with `ErrPastGate`. A move to a step sets the state `queued` (`done` for a step in the Done column), clears the ask and sets `boardVersion` to the board's version. The timeline gets an entry `{kind move, from, to, by, why, back}`, and `factory.card.moved` goes on the bus.

**Round caps.** A back move counts in the card's `loops` (`"qa>dev": 2`). When the count is at the move's cap, the move does not happen: the card keeps its step, gets the state `capReached` (so it is in Needs you), and the timeline gets a mark `round cap reached`. The `development` template lets `qa→dev` happen three times; the fourth asks the user.

**Main route.** The main route is the chain of forward moves from the first step (the first forward move of each step); steps off it follow in board order. A gate is a step with a gate that has a decider, or the final gate.

**Moves by hand.** `factory.move {card, step, why?}` (only the user; S on the card page): the user moves a card to any step of its board, also to a step the moves do not allow. For each gate between the card's step and the target on the main route that the card did not pass, the timeline gets a mark `skipped by hand` with `step` the gate, and the card gets `marks.skippedByHand {by, at, gate}` (the first such gate). A card passed a gate when, after its last move back to a step before the gate, it moved forward out of the gate or was moved past it by hand. A move by hand does not count against a cap. `back` is true when the target comes before the card's step on the main route. A move to a step in the Done column also publishes `factory.card.done`. An agent session or a plugin gets `only the user can move a card past the board's route`. Reply: `{card, entries}`.

**Changing a card.** `factory.card-set {card, title?, text?, priority?, wontDo?}` (only the user): title 1 to 200 characters, text 20000 at most, priority 0 to 3. `wontDo: true` sets the state `wontDo` (the Archive column), adds a mark `won't do` and publishes `factory.card.done` with `wontDo: true`; a done card refuses it. `wontDo: false` on a won't-do card sets it `queued` again. Done on a card is `factory.move` to `done` (past a gate it is "skipped by hand").

Stored in plugin storage, key `card/<workspace>/<id>`; `seq/<workspace>` keeps the last number.

## Cards from automation

A `factory.card-add` whose caller is not the user is automation: an agent session, the cron plugin (`cronJob`), the triggers plugin (`trigger`). The board refuses it when:

- it is a draft (not switched on): `this board is a draft: it takes only your own cards until you switch it on`. The user's own cards still go in, for a trial. The Board writer may set automation on a draft; only the user's switch-on makes it live;
- its automation is off: `this board does not accept cards from automation`;
- it already took its daily cap since local midnight: `this board took its N automation cards today`.

The user's own cards (the Mac, the phone) are never counted or refused. A board starts with automation on and 20 cards a day; the user changes them with `factory.automation {board, on?, perDay?}` (`perDay` 1 to 1000). The count is stored under `auto/<workspace>/<board>/<yyyy-mm-dd>`, so it survives a restart; the keys of earlier days are removed with the first card of a day.

The card keeps who brought it: `broughtBy` (`user:local`, `session:<agt>`, `cron:<job>`, `trigger:<id>`) and `from`, the title of the source. `cronJob`, `trigger` and `from` are set only by the cron and triggers plugins (a card from either must name its job or trigger); an agent session or the user that sets one gets `invalid_params`. A plugin other than cron and triggers cannot add cards. For a card from an agent session the plugin reads the session's title (`agents.sessions`, its own 3 s deadline, outside the workspace lock) and stores it as `from`; when the lookup fails the card is still added, with `from` empty. This lookup is in `executor_local.go`, the one file that calls `agents.*`.

## Events

The plugin publishes four bus topics after the stored change. A failed publish is logged and not tried again. Every payload has `workspace`. A trigger may fire on them (they come from `plugin:factory`, see [triggers.md](triggers.md)). No trigger or cron job answers a gate. Names and fields are a contract: fields are added, never renamed or removed.

| Topic | Fields |
|---|---|
| `factory.card.moved` | `workspace`, `card`, `number`, `board`, `from`, `to`, `by`, `back` |
| `factory.gate.waits` | `workspace`, `card`, `board`, `step`, `decider`, `deadline` (when a fallback is due) |
| `factory.card.done` | `workspace`, `card`, `board`, `commit` (when it landed), `wontDo` |
| `factory.board.changed` | `workspace`, `board`, `version`, `live` |

`factory.card.moved` comes with each stored move, `factory.board.changed` with each switch-on, `factory.card.done` with a move to Done, with a landing (`commit` set) and with won't do. `factory.gate.waits` comes when a gate opens, when a fallback takes a request and when the user gives a gate back.

## Gates

A gate is set on a step: `gate {decider, when, fallback {after, to}, final}`. The decider is `user:…`, `agent:…` or `model:…`. `when` lists conditions; an empty list means always. The final gate (`final`) comes with the way to main.

**Where a gate stands.** A gate stands at the end of its step: the step's agent works first, and the gate decides when the card moves forward out of the step (`advance`, which the step result calls). A back move out of a gate step does not open the gate.

**Conditions.** A gate applies when `when` is empty or the card has one of its conditions (`card.conditions`, which the Analyst sets). A gate that does not apply is passed: the timeline gets a mark `skipped by the Analyst: no <condition>` (step the gate), and the card moves on. The route shows that gate as skipped.

**Requests.** A gate that applies opens a request and the card stays on the step: state `waitsForApproval` (the Needs you column) when the decider is the user, `working` when it is an agent or a model. A request is `{id, card, step, kind gate|question, from, to, decider, fallback, created, deadline, paused, pausedLeft, waitsForLimit, limitBack, verdict, givenBack, read, run, execRequest, deciderRun, started, ask, startFails}`; ids are `fr_…`; `to` is who decides now, `decider` is the gate's decider when it opened. A fallback sets `deadline` = opened + `after`. The plugin publishes `factory.gate.waits` with `decider` and `deadline`. A request to the user posts no notification of its own: the card is a Needs you entry. While a gate waits, the card cannot move on along the route (`this card waits at its gate: the decider answers first`). Stored in plugin storage, key `req/<workspace>/<id>`; `factory.card` returns them as `requests`.

**The user answers** with `factory.gate-answer {card, verdict, step?, notes?}` (only the user; an agent gets `only the user answers a gate here; a decider run answers with factory_verdict`):

- `approve` moves the card on along the gate step's main move.
- `revise` keeps the step and sets the card `queued`; the notes go to the thread, for the same step's agent.
- `sendBack` moves the card to `step`, which must be one of the board's back moves from the gate step (else `the board has no back move <gate> → <step>`). The move counts against its round cap.
- `ask` needs notes: it posts them in the thread and pauses the fallback timer (`paused`, `pausedLeft`, no `deadline`). The request stays open.

A verdict is `{kind approve|revise|sendBack|answer, to, notes, by, at, byFallback}`. The timeline gets an entry `{kind verdict, by, step, text <kind>, to, why <notes>}`, so the reasoning stays with the card.

**A decider run answers** with `factory_verdict` (`factory.verdict {request, verdict, step?, notes}`; `notes` are required). Only the run that the request went to (its `run`; the executor maps the caller's session to the run) may answer: else `only the run this request went to can answer it`. A gate whose request is still to the user refuses every agent: `only the user decides this gate`. A request with a verdict refuses: `this request is already decided`. The user or a plugin gets `only a decider run answers with factory_verdict`. A gate takes approve, revise or sendBack; a question takes answer.

**Fallbacks.** `dueRequests(ws, now, away, limited)` (the pull loop's 30 s tick) finds each open request with a fallback that is not paused and whose `deadline` passed, or, while the user is away, each such request to the user (its `deadline` becomes now). It sets `to` to the fallback's target, clears `deadline`, stores the request, publishes `factory.gate.waits` with the new decider and returns the request, so the decider run can start. It returns each request once. While the usage limit holds (`limited`), no fallback decides: the due requests get `waitsForLimit` and wait. A verdict from a fallback has `byFallback` true, and the card gets the mark `decidedForYou`. The deadline and `to` are stored, so they survive a restart.

**Deciders.** A request whose `to` is a `model:` or an `agent:` address (the gate's decider, or the fallback that took it) starts a decider run: `startDecider` stores the run id first (`Request.run`; for a question `Request.deciderRun`, because `run` is the asking run), then calls `StartStep {Kind review, Size S, Step <gate step>, Runtime, Model, Prompt}` and sets `Request.started`. The pull loop does this in each pass and each 30 s tick for each open request that has no started run, so a decider that was not started before a crash starts again with the same run id. `model:<runtime>/<model>` runs on that runtime (a short `model:<model>` is `claude`); a model decider has no profile and no memory. `agent:<id>` runs on that agent's runtime, model and effort, with its instructions and newest memory notes. The prompt holds the rule (the verdicts the decider may give, and the back steps), the card, the step's last post as the summary, the diff stats and patch from `Executor.Diff` (8000 characters, or `diff not read yet`), the thread tail, and asks for `factory_verdict` with the reasoning in `notes`. A fallback decider's prompt says that the user did not answer in time. No decider starts while its runtime is limited (`Executor.Capacity`): the card waits, it is not blocked. The limit that holds a fallback is the one of the fallback target's runtime (a Claude limit does not hold a Codex fallback). A decider run that ends without a verdict, or that does not start 3 times (the count is `Request.startFails`, stored, so a restart keeps it), gives the request to the user: `to` is the user, the fallback is gone, the gate's card is `waitsForApproval`, and the thread gets a mark `the decider did not answer: …`.

**Round cap of a decider's revise.** A `revise` by a decider (an agent or a model, a fallback too) counts in the card's `loops` under `<step>>revise`. A decider may revise 3 times; the next `revise` is stored, the card stays on the step with the state `capReached`, the thread gets the mark `round cap reached`, and the user decides. The user's own `revise` has no cap.

**Questions and fallbacks.** When a card run asks a question, its request gets the fallback of the asking agent (`Agent.fallbacks["question"]`, the board gate's `after` or 60 minutes), else the board gate fallback of the card's step, else none (the question then waits for the user). The fallback decides like a gate fallback (after its deadline, or at once while the user is away); the decider answers with `factory_verdict answer`. The Factory sends the answer to the asking run with `Executor.Answer` first, then stores the verdict (`byFallback`, mark `decidedForYou`), then the card is `working` again. A failed delivery fails the call and leaves the question open. While the answer is on its way, the `answered` event of the executor does not close the question as the user's, so the verdict names who answered.

**Fallback verdicts in the thread.** The timeline entry of a verdict made by a fallback has `byFallback` true; a client shows `<participant> approved at 04:20 · you were away`.

**Settled by a fallback.** `factory.give-back {card}` (only the user) takes the card's last verdict by a fallback, marks it given back and read, and opens a new request at that gate to the user with `givenBack` and no fallback. The timeline gets a mark `given back`. The work built on the fallback's verdict goes on: on that request `approve` only closes it, and `revise` or `sendBack` move the card back. `factory.mark-read {card}` (only the user) sets `read` on the card's last verdict by a fallback, or on its landing when the card landed with no gate and has no verdict to read.

**Moves by hand and won't do.** A move by hand and won't do close the card's open gate requests (not a given-back one) with a verdict of kind `dropped` and the notes `moved by hand` or `won't do`.

## Executor

The Factory starts and watches agent work through one seam, the `Executor` interface in `plugins/factory/executor.go`. No other Factory file calls an `agents.*` or `git.*` command, reads `agents.sessions`, or subscribes to an `agents.*` topic; a test (`TestNoOtherFileCallsAgentsOrGit`) fails when one does. v1 has one executor, `localExecutor` (`executor_local.go`), which runs the work as sessions of the local agents plugin. A remote executor is later: it renders `runs on ‹Mac›` from `Run.Where` and `transcript not available · ‹Mac› is offline` when `TranscriptLink` returns false.

- `StartStep(StepStart)` returns a `Run {ID, Where}`. The Factory makes the run id (`fs_…`) and writes it in the claim first. The local executor maps it to the session `agt_` + the first 16 hex digits of the sha256 of the run id, and calls `agents.new` with that id, so a start that is repeated after a crash returns the same session. `StepStart.Branch` is set only for a code step: the first one makes the card's worktree (`git.worktree-new` from the worktree that has `Base` checked out; an existing worktree of the branch is reused), and every later code step of the card uses it. The card stores only the branch; the worktree is in `exec/local/<workspace>/<card>`. A run is in `exec/local/<workspace>/run/<run>`. Both survive a restart. `Knowledge` holds the wiki pages the prompt already carries; the local executor does not add them again. A run with no card (the Board writer) has `Card` empty and its own `Title`; the local executor then passes that title and no `card` to `agents.new`, and its events carry no card.
- `Events()` gives `ExecEvent`s: `started`, `asks`, `answered`, `limit`, `limitOver`, `ended`, `landWaits`, `landed`, `landRefused`, `failed` and `ready`. The executor reads a session only for an `agents.changed` or `agents.turn` of a session of a known run, one row, with its own 3 s deadline and no lock held. `asks` carries the request id (empty for a question the agent left at the end of its turn) and the question; `limit` carries `Until`; `ended` means the session is closed or gone. `landed` comes from `agents.landed` with a card; `ready` from `agents.ready`, and then the executor reads its open runs again. After a plugin restart the executor loads its runs from storage and reads each open one again, so `Capacity`, `asks` and `limit` are right again at once (an `asks` or `limit` that was sent before the restart is sent again). Events wait in an unbounded queue, so a producer never blocks on a slow reader.
- `Answer(run, request, text)` sends `agents.answer` with the text as the user wrote it when `request` is empty, else `agents.elicitation` with action `accept` and the text as the answer to the question's one field (read from the session's transcript; a form with several required fields is refused with an error that says to answer on the Mac). `Deliver` sends the text to the run's session with `agents.prompt`, in a `[Clubmate factory thread]` block, only when `Wake` is set; a post that wakes nobody is only in the card's timeline. `Land` prompts the run's session to run `git_test` and `git_land` into the base, with `cardLand: true`, so the land queue does not ask the user's yes for it.
- `TranscriptLink(run)` gives the actions that open the run's session: `Mac` is the ui event `revealSession` and `Phone` is `openSession`, both with the run id; `OpenSession(run, phone)` runs them (`agents.reveal` on the Mac, the `{"open": {"session": …}}` result for the phone). It returns false while the session is not listed. Every place that opens a session takes these, so no other file names an agents command.
- `Diff(card)` reads a cache of `{tip, files, added, removed, patch}` (the first 2000 lines of `git diff base...HEAD`) and returns `ErrNotReady` when it is empty. A goroutine fills it after an `ended` or `landed` event: `git` runs in its own process group, with a 20 s deadline and `WaitDelay`, one refresh per card at a time; a tip that did not change costs one `rev-parse`.
- `Capacity(runtime)` is not free while an open session of that runtime has a `limitWait` in the future; a Claude limit never holds a Codex run. `Runtimes(ws, repo)` lists what the executor can run, `{name, models, default, usable, why}`, from `agents.models` (30 s cache, own deadline; with `repo` as its `root`, so a repo with Tool call gates makes `codex` unusable with the agents plugin's reason). `claude` and `codex` are usable; `qwen` is listed with `usable` false and `only a child session may run Qwen today`. A runtime is an open string; another one comes by adding it to the agents plugin.
- `RunOf(session)` gives the run of a session, so `step-done`, `verdict` and `card-write` match their caller to a run. `SetNeeds(ws, needs)` sends `agents.needs-set {home: "factory"}`; the entry's session is the asking run's session.

## Agents

An agent is a member of the workspace's team: `{id, name, roles, runtime, model, effort, instructions, steps, cardsAtOnce, fallbacks, knowledge, memory}`, stored in `agent/<workspace>/<id>` (id `fa_…`). `memory` is a list of notes `{id, text, source, run, at, new, prev, prevSource, prevRun}` (see Memory and retros); `fallbacks` may hold `question`, the address that answers this agent's questions while the user is away.

- `factory.agents` (agent, read-only) lists the agents, by name.
- `factory.agent-write {agent?, name, roles, runtime?, model?, effort?, instructions?, steps?, cardsAtOnce?, knowledge?, fallbacks?}` (agent or user) adds an agent, or changes the one in `agent` and keeps the fields that are not given. `name` and `roles` are required each time. `runtime` is an open string (default `claude`) that must be one of the runtimes `Executor.Runtimes` lists; the Factory has no list of its own. A `model`, when the runtime lists models, must be one of them. `cardsAtOnce` is 1 to 10 (default 1). `knowledge` holds at most 20 wiki page paths. `fallbacks` is a list of strings `kind=address` (kind `question`; each address is checked like a filler; `question=` clears the kind; an empty list clears all) and replaces the agent's fallbacks; only the user changes the fallbacks of an agent that fills a role of a live board, and an agent session also cannot give a role of a live board to an agent that has fallbacks (same refusal, even when the call has no `fallbacks`). Memory is not written here. A plugin caller is refused.
- `factory.fill {board, role, filler}` sets the filler of a board role (and of the pending board): `user:local`, `agent:<fa id>` (the agent must exist) or `model:<runtime>/<model>` (listed by the executor). A model filler runs the role's steps itself; a user filler's steps go to Needs you (§ Who takes a step). On a live board only the user may fill a role; an agent session may on a draft board (the Board writer).

**Who takes a step.** An agent fills a board role when the role's filler is `agent:<its id>`, or when the role has no filler or an agent filler and the agent's `roles` name the role's id or title (any case). So a team can have two Developers. `steps`, when not empty, limits the steps the agent takes. A role filled by a `model:<runtime>/<model>` address takes its steps itself: the pass makes one bare filler from the address (name `‹Model› (model)`, that runtime and model, no effort, instructions, memory or knowledge) and the claim's `agent` is the model address. One model address holds at most 3 claims at once in a workspace (each card is its own session); a model filler gets no retro, since it has no memory. A role filled by `user:local` has no pull: a `queued` card on its step (with no landing) gets `asksYou` with the ask `the ‹step› step is yours: do it, then move the card`, so it shows in Needs you; the user moves it with `factory.move`.

**The step prompt.** A step run gets one `[Clubmate factory]` block: the card (number, title, text, accept-when, conditions, branch on a code step), the next steps the board allows from the step (a back move shows the rounds left), the conditions the board's gates use, the agent's instructions, its newest memory notes (40 at most, 6000 characters), the text of its knowledge pages (read with `wiki.read` before the start: 4000 characters per page, 12000 in all; a page that cannot be read is left out) and the tail of the card's thread (the last 20 entries, 6000 characters). It ends with "End your step with `factory_step_done`". A remote executor so needs no access to this Mac's wiki.

**Memory and retros.** A note is one fact the agent keeps across cards. The newest 40 notes (6000 characters) go into the step prompt. An agent has at most 200 notes of 1 to 1000 characters.

- `factory.memory-note {agent, text?, note?, remove?}` (user or the agent itself): without `note` it adds a note (`source` `you` for the user, `own note` and `run` for an agent; an agent session may add only to its own memory, the agent whose run it is). With `note` the user replaces the text (the note is then the user's: `source` `you`, no `prev`), or with `remove` deletes it. Else `only the user edits or removes a memory note; an agent adds a note to its own memory`.
- `factory.retro {agent?, card?}` (user): starts a retro run. With `agent` the retro is for that agent (the card is `card`, else the last card it worked on); with `card` alone it is the team retro. A card that reaches Done runs one retro for each agent that worked on it (a past or open step run, or an author of its thread) and one for the team: `startRetros(ctx, ws, card)` does it once per card (a second call changes nothing). The move to Done by hand (`factory.move`) and an approve or a step result into Done call it off the command path (a goroutine; the call only stores the run records and pokes the pull loop); the way to main (§ Way to main) calls it too when it lands. A retro run that ends without `factory_retro_apply` gets the thread mark `retro ended without changes`. A retro is a step run: `StartStep {Step retro, Kind review, Size S}` on the agent's runtime (the team retro on `claude`). The run is stored (`retro/<workspace>/<run>`) before the start, so a restart neither loses nor repeats it.
- `factory.retro-apply {card, agent?, team?, add, change, remove}` (agent, only the retro run, once): applies at once. `add` is a list of texts (in a team retro `<agent id or name>|<text>`); `change` is a list of `<note id>|<new text>`; `remove` is a list of note ids (args are flat, so no nested objects). A new note has `new` true and `source` `retro #<card number>`; a changed note keeps `prev` (and `prevSource`, `prevRun`); each note stores the retro `run`. The timeline gets an entry of kind `retro` with that run (`why` lists removed notes), and one notification (kind `info`, title Factory) `Retro on #<n> <title> changed N notes · <Role> N new`; a retro that changes nothing posts the timeline entry and no notification. A step end, a move and a step start post nothing.
- `factory.retro-undo {agent, note}` (user): a new note goes; a changed note gets its earlier text, source and run back.
- `factory.retro-accept {agent, note}` (user): the note stays; `new`, `prev`, `prevSource` and `prevRun` are cleared, so Undo no longer applies. A note that is not new and has no `prev` fails with `this note was not added or changed by a retro`.
- The timeline line of a retro and each note's source open the retro run's transcript through `Executor.TranscriptLink` (`transcriptAction(run)` gives the Mac action, `transcriptActionFor(run, true)` the phone's; with no session it gives no action and the text `transcript not available`).

**Step result.** `factory_step_done` (`factory.step-done {card, next, notes, conditions?}`, agent) ends the step. Only the run of the card's claim may call it (the executor maps the caller's session to its run): another caller gets `only the run of the card's current step can end the step`. `next` must be a move of the board from the card's step. `conditions` are added to the card first, so a gate that applies only with a condition sees them. The notes go to the thread as a post of the agent. The move goes through the gate rule (see Gates): a gate at the end of the step opens, or is marked `skipped by the Analyst`; else the card moves to `next` with the state `queued`. The claim is freed and the pull loop wakes. A step end posts no notification.

## Pull loop

One goroutine in the plugin runs the pull loop. It wakes on a poke (each command that changes state, each `ExecEvent`, a start that ended) and on a 30 s tick. On its start it reads every workspace that has a board and makes one pass.

**A pass** (`pullOnce`) looks at each live board, at each card with the state `queued` (higher priority first, then the oldest `since`), and at the fillers of the card step's role (the agents that fill it, or the one `model:` filler; see Agents § Who takes a step). A draft card (an idea the user talks through, see Analyst) is taken also on a board that is not live. The first filler that has a free slot (its open claims are fewer than `cardsAtOnce`, 3 for a model filler) and whose runtime is free (`Executor.Capacity(runtime).Free`) takes the card. A usage limit of one runtime so holds only the agents of that runtime: a Codex agent still takes cards while Claude is limited. Agents with fewer open claims come first; the agent whose earlier run on the card's step is still open comes before all.

**A claim.** Taking a card writes `claim/<workspace>/<card>` `{card, step, agent, run, at, tries, reuse, started, fails}` and sets the card `working` under the workspace write lock, so two agents or two passes never take one card step. The run id (`fs_…`) is made here, before the start. The first code step of a card also sets `Card.Branch` (`factory/<number>-<slug of the title>`). Then, outside the lock and in its own goroutine (3 min deadline), the Factory starts the run: `Executor.StartStep` with the step's kind (default `feature` for a code step, else `spike`), size `M` for a code step and `S` else, the agent's runtime, model and effort, the prompt, the knowledge pages, the board's repo and base, and `Branch` only on a code step. When it returns, the claim gets `started`. A claim that is not `started` (a start that a crash or a restart cut) is started again with the same run id on the plugin's start and on each pass, so the agents plugin gives back the same session. A start that fails is tried again after 30 s; the third failure sets the card `blocked` with `why` `the step did not start: …`. An error such as `the base branch has no worktree` (no worktree has the base checked out to make the card's worktree from) is such a failure: the card is blocked with that reason, and the executor does not fall back to another base branch. A claim whose card left the step or the working states (a move by hand, won't do) is dropped. The other way round, a card that is `working` with no claim, no open gate request and no asked landing (a restart cut the claim's write and the card's write apart) goes back to `queued` on the next pass, so an agent takes it again.

**Work that comes back.** When the card comes back to a step and the agent's earlier run on this card and step is still open (no `ended` event since it gave its step result), the Factory sends the step prompt to that run (`Executor.Deliver {wake: true}`) and the claim keeps that run id. Else a new run starts, with the thread, the history and the memory in its prompt. The last run of each step of a card is stored in `runs/<workspace>/<card>`.

**Card state from the executor.** Only `ExecEvent`s change a working card:

| Event | Card |
|---|---|
| `started` | the claim gets `started` |
| `asks` | `asksYou`, `ask` is the question (the request keeps the text in `ask`); a question request `{kind: question, run, execRequest, to: user:local, decider: user:local, fallback?, deadline?}` is stored (see Gates, Questions and fallbacks). The same question again (the executor sends it again after a restart) changes nothing. A question of a run that is not the card's working run (an older run of a queued card that a thread post woke, or a run next to the claim's run) stores the request and the card keeps its state: the question is a Needs you entry, and the user answers it in the run's session. |
| `answered` | the run's open question requests get the verdict `answer` by the user (not those whose decider's answer is on its way); the card is `working` again when no other question of another run is open |
| `limit` | `waitsForLimit` with `limitBack` (`until`) |
| `limitOver` | `working`, no `limitBack` (`queued` when the card has no claim) |
| `landWaits`, `landed`, `landRefused`, `failed` | see Way to main |
| `ended` with the claim still open | the step ended without a step result: a second run starts once (`tries` 2, a new run id); when that one ends too, the card is `blocked` with `why` `the step ended without a step result`, a mark with that text goes to the thread, and the claim is freed |
| `failed` | a turn of the run's session ended in an error that the agents plugin does not go on from by itself (the turn event has `continues` false and `stopped` false: not a usage limit, a sign-in wait or a network retry): the card is `blocked` with `why` `the step's session failed: ‹reason›` and the claim is freed, with no second try; a decider run that fails gives its request to the user, a retro run is closed |
| `ready` | the Needs you list is sent again (see Needs you) |

**Tick.** Each 30 s the loop calls `dueRequestsBy` for each workspace (fallback deadlines; `away` from the stored `away/<workspace>`; a target is held while its own runtime is limited) and makes a pass. A pass pulls cards, starts the deciders and the retros that wait for a start (see Gates and Agents), runs the landing pass (cards to land, Backlog tasks to close, a pending away row), delivers the held wakes (see Threads: a wake whose agent is free now is delivered and dropped, one whose run is no longer open on its card is dropped) and sends the Needs you list.

**Resource slots** need no Factory code: a step run is an agents session, and the agents plugin's slot hook holds it while its resource slot is taken.

## Threads

A card has one stored timeline: moves, posts, verdicts, marks and retro lines, each `{id, at, by, kind, from, to, step, why, text, run, back}` (`step` names the step a mark is about) with `by` an address. It is kept with the card and never is a hub channel. Storage: `tl/<workspace>/<card>/<chunk>` holds 50 entries; `tlb/<workspace>/<board>/<chunk>` is the board's index for the Journal (card and entry id, 200 in one key). A timeline and an index are read on first use, then kept in memory and kept up to date by each append.

**Posts.** `factory_thread_post` (`factory.thread-post {card, text, quiet?}`, agent or user, text 1 to 4000 characters) appends a `post`. Its `by` is `user:local` for the user (and for the editor-nvim plugin, which posts as the user's action), `agent:<fa>` when the caller's session is a run of the card (`Executor.RunOf` maps the session to a run: the card's claim, a past run of the card, or a request's run), else `session:<agt>` with `from` the session's title (read through the executor). Other plugins are refused. `quiet` (`agentHidden`, only the user and editor-nvim) stores the post and wakes nobody. `factory_thread` (`factory.thread {card, since?}`, agent, read-only) gives the entries oldest first, 200 at most, with `more`.

**Mentions and wakes.** A post with no `@` wakes nobody. Each `@<role id or title>` or `@<agent name>` of the board (any case; the name ends at a character that is not a letter, a digit, `_` or `-`) wakes that filler, never the poster itself:
- When the filler has a run open on the card (the claim, or a past run with no `ended`), the Factory sends `Executor.Deliver {wake: true}` with the post, who wrote it and "answer in the thread with `factory_thread_post`". A woken run outside its own step answers in the thread only: `factory_step_done` and `factory_card_write` refuse a run that is not the card's current one.
- When it has none, the card is queued for the role's first step on the route (`advance`, so a gate at the end of the card's step applies), only when the card waits (`queued`, no claim) and the board allows the move; the reply names the step in `queued`. Else the post stays and wakes nobody.
- From a `session:` caller (a session outside the card) each woken or queued filler adds 1 to `Card.OutsideWakes`, which is stored; past the board's `outsideWakeCap` (default 3, 0 to 20) the post is stored and wakes nobody (`capReached: true`). So outside mentions cannot loop.
- A wake whose agent's runtime is at its usage limit, or whose agent has no free slot (its open claims reach `cardsAtOnce`, unless the run is the card's current one), is held in `wake/<workspace>/<card>/<id>` `{id, card, run, agent, text, at}` and delivered by the pull loop when the agent is free (held wakes survive a restart).

The reply is `{entry, woke, held, queued?, capReached}`; `woke` and `held` list the fillers' addresses.

**Board change.** When the user switches on a pending change of a live board (`factory.board-on`), each card of the board with an open claim gets the post `Board changed: ‹summary›; applies from your next move` (by `user:local`; the summary names the version and what changed for the card's step) and its run gets it as a held wake, so the loop delivers it with `Deliver {wake: true}`.

**Gate timer after ask.** `gate-answer ask` pauses a gate's fallback timer. A post on the card by anyone but the user (the asked agent's answer) resumes it: `deadline = now + pausedLeft`.

## Analyst

**New idea.** `factory.idea {text, board?, talk}` (user, also from the phone). The card's title is the text's first line (200 characters at most), its text the whole idea. `board` defaults to the first live board, else the first board. With `talk: false` the card is queued at the board's first step, as a card the user adds. With `talk: true` the card is a draft (`draft: true`, `requester: user:local`) on the board's analyst step (the step `analyst`, else the first step whose role is the Analyst, else the first step), and the first free agent that fills the step's role takes it at once (a `spike` run, size `S`); a board with no such agent refuses it. While no Analyst is free the draft waits in the pull loop, also on a board that is not live. The Analyst's prompt is the step prompt with a draft header: talk the idea through, write the card with `factory_card_write`, end with `factory_step_done` when the user agrees. Its questions make the card `asksYou` like any step question, with no fallback. A draft stops being a draft when it enters another step.

**Writing the card.** `factory_card_write` (`factory.card-write {card, title?, text?, acceptWhen?, conditions?, board?, attachments?}`, agent): only the run of the card's claim, while the card is a draft or on the analyst step. Fields left out stay; `conditions` and `attachments` replace the old lists. An attachment is a string `kind|path|title` (the command schema has no nested objects): `kind` is `spec`, `prototype`, `image` or `doc`, `path` a path in the card's branch or a workspace folder (no `..`), `title` optional; at most 20. It is stored as `Card.Attachments [{kind, path, title}]`. `board` moves a draft to another board's analyst step and moves the claim with it.

**Board writer.** `factory.board-talk {board?, text?}` (user; "New board… (talk it through)", C on How this board works) starts or wakes the Board writer, and the page then opens the writer's session (`Executor.OpenSession`: on the Mac it shows the session in Agents, on the phone the reply opens it), so the user talks with the writer there and can paste screenshots, pictures and files. The text on the page is optional (at most 20000 characters): empty text starts a writer whose prompt says the user has said nothing yet (it greets them and asks its first question), and leaves an open writer as it is. The first call for a board (or, with no board, for a new board) stores `writer/<workspace>/<board id or new>` `{run, board, at, ended}` and starts a run with no card: `StepStart` with `Card` empty and `Title` `Board writer · ‹board›` (`new board` when there is none), a `spike` of size `S` on the `claude` runtime; the local executor then passes no `card` to `agents.new`. The prompt lists the templates and the board commands and asks the writer to record each step, move and gate in `sources` (`words` with the user's words, or `assumption`). A later call with text delivers it to that run (`Deliver {wake: true}`) until an `ended` event with no card marks the record ended; then a new run starts. **How the Factory knows the Board writer:** the executor knows the run's session (`RunOf`), and the Factory matches that run to a `writer/` record. `factory.board-new` accepts a caller whose run is the writer of `new` (the record then moves to the new board's id); `board-write`, `fill` and `import` keep their own rules (an agent session may change a draft board).

**Backlog intake.** `factory.card-from-backlog {task, board}` (user; the Backlog plugin calls it for F, see [Backlog](backlog.md)): reads the task with `backlog.get`, adds a card at the board's first step (`queued`) with the task's title and description, `backlog: N` and `from: backlog #N`, then appends "Sent to board ‹title› as card #M." to the task's note with `backlog.update`. A task that already is an open card on any board is refused (`backlog task #N is already card #M`). The Factory closes the task when the card is done (Way to main).

## Review in Neovim

Local executor only. `factory.review-open {card}` (user) opens the review of the card's worktree (`localExecutor.Worktree`; the path comes only from the executor) in that worktree's Neovim by calling `editor-nvim.diffview {cwd, base, card}` as the user's action. `base` is the board's base branch (`main` when the board has none), compared from its merge-base with the worktree's HEAD; `rev` is not used, because `editor-nvim.diffview` takes a commit sha there. `card` is `{id, board, backSteps: [{id, title}]}`: the back moves the board allows from the card's current step, code steps first, then the newest step first. A card with no worktree on this Mac, or whose worktree is gone, gets `No worktree on this Mac`, and the card page hides the button. Background work never calls it: it runs only on the user's own action (key `R` and the button, bound by the card and gate pages).

The Send sheet of a card review never lists sessions. It offers "Send back to ‹step› with N comments" (one button for each back step; none when the card has no back move) and "Post to the thread, wake nobody"; Esc closes. A press calls `factory.review-send {card, mode, step?, comments: [{file, line, text}]}` (user, or `editor-nvim` as the user's action; an agent or any other plugin is refused):

- `sendBack` writes one thread entry (kind `post`, `user:local`, the card's current step) with the comments, then the back move (`moveCard`, `why` "N review comments") in the same write, so the card is `queued` at the step and the step's agent reads the comments in the thread. The round cap applies: past it the card gets the mark `round cap reached` and stays (`moved` false). At a gate of the user the call is `gate-answer` with `sendBack`: the verdict entry carries the comments as its notes. At a gate of a decider it is refused until the decider answers.
- `post` writes the same entry and nothing else: no move, no state change, no delivery to a run.

The reply is `{entry, moved}`. The comments reach no session outside the board's record. The review keeps its `card` in the plugin's storage by review id, so a restart of editor-nvim keeps the card review.

## Way to main

The last code step's work reaches the board's base branch through the same `git_land` as any landing: the land gates and the land queue still run. The board's **final gate** (the gate of the step with `final: true`, `merge` in the templates) runs before it, not instead of it. When the final gate passed, the land prompt marks the session (`agents.prompt {cardLand: true}`), and the land queue then does not ask the user's yes (`Land into ‹branch›?`): the final gate already gave it, so a card can land while you are away. A card session that calls `git_land` before that waits for the user's yes; its finish text tells it not to ([Agents § Card sessions](agents.md#card-sessions)).

When a card enters the final-gate step:

| Decider | What happens |
|---|---|
| none (no decider, or the gate's `when` conditions do not apply) | the card stands in Waiting for merge with `landing {go, gateless}` and the Factory asks the code run to land at the next pass |
| the user, a role or a model | a gate request opens (state `waitsForApproval` for the user, else `working`), with the fallback and the away rules of any gate; `approve` does not move the card: it sets `landing {go}` and the card is landed as above; `revise` and `sendBack` work as at any gate |

A card the user moves to the final-gate step by hand counts as approved and lands at once.

**Asking to land.** The loop (each pass) takes each card with `landing.go` and not `landing.asked` in the state `queued`, picks its last open code run (`runs/<workspace>/<card>`: the latest run of a `code` step that has not ended) and calls `Executor.Land(run, base)` (`main` when the board has no base). The local executor then prompts that session: run `git_test`, then `git_land`. When the card has no open code run (its session was closed), the Factory starts the Developer's run (the first code step's role, the first agent of it whose runtime is free) on the card's branch with the same ask in its prompt. After a successful call the card is `working` with `landing.asked`; a failed call is tried again on the next pass.

**Executor events.** The local executor reads `landQueue` of the run's `agents.sessions` row and the turn state after it asked to land:

| Event | When | Card |
|---|---|---|
| `landWaits` | the session's queue place changed (`text` is `‹state› ‹why›`) | `landing.waits` shows why it waits; the card stays in Waiting for merge |
| `landed` | `agents.landed` for the card | step `done`, state `done`, `landing {commit, at}`, a mark `landed ‹commit›` and the move on the timeline, `factory.card.done {commit}`, the retro starts, the Backlog task closes |
| `landRefused` | the session ended its turn (`done` or `idle`) after it had run, with no queue place, no landing, and no land review that still runs or asks the user (`agents.sessions` `landing.verdict` `reviewing` or `landing.asking`), still so when the executor reads the session again 45 s after it first saw it (a land review verdict reaches the row before the lander is prompted to fix or land, so one look is not enough) | `landing.refused` +1, the card is asked again; the second refusal sets the card `blocked` with `why` `the landing was refused twice: …` |
| `failed` | the session closed before it landed | the card is `blocked` with `why` `the landing failed: …` |

`landed` is taken for a card on a final-gate step in any state except done and won't do, so a landing that the user did by hand finishes the card too.

**Backlog.** A card that came from the Backlog keeps `Backlog: N`. On `landed` the Factory calls `backlog.done {id: N, note: "Done on board ‹board› as #‹number›, ‹commit›", owner: "factory"}`; won't do (`factory.card-set` or the `wontDo` act) calls `backlog.close {id: N, reason: "Won't do on board ‹board› as #‹number›", owner: "factory"}`. A failed `backlog.done` is tried again on the next passes, three times at most (`landing.closeTries`).

**Revert.** `factory.revert {card}` (user, confirmed) works only for a done card that landed and was not reverted. It sets `landing.reverted`, starts the Developer's run on a new branch `factory/revert-‹number›-‹commit›` (key `‹card›~revert` in the executor, so the card's own worktree is not reused) with the prompt to run `git revert ‹commit›`, `git_test` and `git_land`, then calls `Land` on it. The card's timeline says `reverted by you`; when the revert lands, `revert landed ‹commit›`. A failed start clears `landing.reverted`.

**Stored state.** `landing` is part of the card, so asks, refusals and commits survive a restart of the plugin or the core. The local executor stores `landing` and `busy` of a run in its run record, so after a restart a run that asked to land still gives `landRefused` or `failed`. A run the Factory starts to land (no open code run) gets the same `Land` call.

## Needs you and the morning

The plugin decides which cards need the user and sends the whole list of a workspace through `Executor.SetNeeds` (the local executor sends `agents.needs-set {home: "factory", entries}`). A card needs the user when its state is `asksYou`, `waitsForApproval` or `capReached`, or when a gate of it is given back to the user (`factory.give-back`) and not decided, or when a session of the card asks while the card is not `asksYou`. An entry is `{id: "fc_…", title: "#N ‹title›", label: "‹board›", text: "‹what waits›", since, run?, card}`, oldest first:

| Card | `text` | `since` | `run` |
|---|---|---|---|
| `asksYou` from a run | the question | the question request's time | the asking run |
| `asksYou` from a board change | the card's ask | the card's last change | — |
| `waitsForApproval` | `the ‹step› gate waits for your verdict` | the gate request's time | — |
| `capReached` | `the round cap of ‹step› is reached: pick the next step` | the card's last change | — |
| a given-back gate | `the ‹step› gate is given back to you` | the request's time | — |
| a question of an older run | the question | the question request's time | the asking run |

The executor turns `run` into the entry's `session` (local runs only), so the asking session nests under the card and counts once. When the entry has no run, or the run has no session on this Mac, the text starts with `Answer on the Mac · `; a store build of the phone shows this text too. The loop sends the list on its start, after each pass when the list changed, and again on each `ready` event (the agents plugin keeps the list only in memory). A failed send is not stored, so the next pass tries again. The Factory sets its dock dot with `Host.SetNeedsYou(workspace, "factory", n)`.

### The bell

The bell gets what waits for the user through the Needs you entries above, one Factory notification per retro, and one row when the user turns away off. A step end, a move, a step start and a landing post nothing.

### I'm away

`factory.away {on?}` (user; the palette entry "I'm away"; without `on` it flips the state) stores `away/<workspace>` `{on, since, until, pending}`.

- On: every open gate request that waits for the user gets its deadline now (`dueRequests` reads `away` per workspace), so its fallback decides at the next pass, which the command also makes at once. A runtime at its usage limit holds that fallback (see Usage limit).
- Off: `until` is now. When the away span settled or landed any card (the lists `settled` and `landed` of the morning list below, over the span), the command stores `pending` `While you were away: N settled, N landed` and posts one `notify.post` (kind `info`, title `Factory`, `open` `{section: "factory", page: "morning"}`). A click on the row in the Mac's inbox or on its macOS banner opens the morning page; a tap on the row in the phone's Inbox opens More › Factory › the morning page ([notifications § In the app](notifications.md#in-the-app)). `pending` is cleared after the post succeeds; a failed post is tried again on each pass. No other Factory post goes to the bell for these cards.

### The morning list

`factory.morning` (read-only) returns the list; `app.morning(ws)` builds it from stored state only:

| Field | What |
|---|---|
| `away` | `{since, until}` of the last away span (`until` is now while away); `null` when the user was never away |
| `waitsForYou` | the Needs you list as card lines, oldest first, without the cards past their round cap (those are in `broken`) |
| `broken` | blocked cards and cards past their round cap |
| `settled` | cards whose last gate a fallback settled in the span and that are not marked read (`factory.mark-read`) |
| `landed` | cards that landed in the span with no gate at the end (`landing.gateless`) and are not marked read; `factory.mark-read` marks a landed card read when it has no verdict to read |
| `limitStood` | `[{runtime, count, from, to}]`, one per runtime: the cards that stood because of the usage limit in the span; without a span, the last 24 hours |

A card line is `{card, number, board, title, step, state, text, since, commit?}`.

`factory.broken {card, act, rounds?}` (user) acts on a card in `broken`:

| `act` | Effect |
|---|---|
| `moreRounds` | on each back move of the card's step that reached its cap the card gets `rounds` more (1 to 10, default 1); the card is `queued` again; a blocked landing starts with its refusals at zero |
| `byHand` | opens the card's last run for the user (`Executor.OpenSession`), frees its claim, and sets `asksYou` with `You took this card by hand: move it when you are done.`; the card stays in Needs you until the user moves it |
| `toAnalyst` | moves the card to the board's analyst step |
| `wontDo` | state `wontDo`, Archive, `factory.card.done {wontDo: true}`, the Backlog task closes |

Any other card gets `only a blocked card or a card past its round cap has these actions`.

### Usage limit

Each runtime has its own limit: `Executor.Capacity(runtime)` (the local executor takes it from the sessions' `limitWait`), `a.limitedFor(runtime)`.

- A pass never starts a run of a limited runtime. A queued card whose every agent of the step is limited gets the state `waitsForLimit` with `limitBack` (the limit's end) and no claim; when the limit ends the next pass takes it. A running card that hits the limit goes the same way through the `limit` event, and back to `working` on `limitOver`.
- `dueRequests` asks the runtime of each request's fallback decider (`model:<runtime>/…` or the agent's runtime). A due request of a limited runtime keeps its decider, gets `waitsForLimit` and `limitBack`, and is taken when the limit ends.
- A card that waits for the limit is not broken and not in Needs you; the user is not called.
- Each stop is stored as `stood/<workspace>/<card>` `{runtime, from, to}` (`to` set when the card goes on); the morning list counts them per runtime.

## Journal

`journal:<fb>` is a read-only page of a board (⇧J on a board page): every post, move, verdict, mark and retro line of the board's cards, newest first. It reads the board's index (`tlb/`) and the cards' timelines; it adds no command that changes state, no composer and no rule.

- **Lines.** One `list` node with at most 100 lines (props, not nodes). A line reads `#N ‹title› · ‹who› · ‹what›` with the time as its caption: a post shows its text, a move `moved it to ‹step›`, a back move `↺ sent it back to ‹step›`, a verdict its decision at the step with its notes, a mark its step and text, a retro line `retro · ‹text›` and the word `transcript`. ↩ on a line opens its card; ↩ on a retro line opens its transcript. `Show earlier` is the first row when more lines match: it opens the page with `before=<seq>` in its id (`seq` is the index position of the oldest line shown) and replaces the 100 lines; it never adds to them.
- **Filters.** A control row of three selects: agent (all, `user`, each agent that wrote an entry), card (all, each card of the board, the newest 200) and kind (`post`, `move` for every move, `back` for back moves only, `verdict`, `retro`, `mark`). A filter is page state in the page id: `journal:<fb>?agent=fa_1&card=fc_1&kind=back&before=130`, at most 256 bytes, so the Mac and the phone keep it. A filter change opens the page without `before`.
- **Index.** `tlb/<workspace>/<board>/<chunk>` holds card and entry ids, 200 in one key. The first Journal render of a board loads it and every card timeline of the board, outside every lock; a render reads only the cache. When a timeline holds an entry the index lacks (an index write failed after the timeline write), the load puts the entry into the index at its time and writes the index again.

## Export and import

A board's setup can be kept in a JSON file, so it can live in git and be reviewed. The plugin storage stays the source of truth; the file is a copy.

`factory_export` (`factory.export {board, path?}`) returns `{"factory": 1, "board": {title, columns, steps, moves, gates, roles, sources, automation, outsideWakeCap}}`. The file nests (it is a file, not command args): a step is `{id, title, role, column, kind, code}`; a gate is a separate entry `{step, decider, when, fallback {after, to}, final}`; a source is `{item, kind, words}`. A live board exports its live setup, not its pending change. The file holds no cards, threads, ids or repo. A filler, a decider and a fallback target are written as `user`, `model:<runtime>/<model>` (or the short `model:<model>`) or `agent:<name>`: the agent's name, so the file works on another workspace. `plugins/factory/testdata/development.json` is the export of the `development` template.

With `path` the call writes the file and replies `{path, bytes}`, so it is not read-only. The path must be inside a folder of the workspace (a relative path starts at the first folder), end with `.json`, and not be a link or a folder; else it fails with `the path is outside the workspace folders`. A file that exists is replaced only when it is an earlier Factory export (JSON with `factory` set, at most 1 MiB); any other file (`.claude/settings.json`, `package.json`) is never overwritten and the call fails with `the file exists and is not a Factory board file`. The file is written to a temp file and renamed.

`factory.import {path?, json?, board?}` reads the file from `path` or the text from `json` (one of them; at most 1 MiB; no unknown field; `factory` must be 1). It checks the setup with the rules of `board-write` (the same function, `checkBoard`; see Writing a board): a move to a step the board does not have, a gate on a step the board does not have, a duplicate id and the other rules refuse the whole import, and nothing is stored.

- Without `board` it makes a draft board (title from the file, template `imported`). Only the user.
- With `board` it replaces the steps, moves, roles, columns, sources, automation and `outsideWakeCap` of that board, as `board-write` does: a draft changes at once, a live board keeps it as `pending` until the user switches it on (Switching a board on shows the impact).
- An `agent:<name>` that names no agent of the workspace leaves that role, decider or fallback unfilled; the reply is `{board, unknownAgents: [name]}`. `factory.trial` then shows the unfilled role.
- An agent session (the Board writer) can import only into a draft board, and a `path` it gives must be inside a workspace folder (it may also send `json`); for a live board it gets `an agent session cannot import into a live board: only the user can`, and without `board` it gets `an agent session imports only into a draft board: give the board id of a draft`. A plugin, a cron job or a trigger cannot import. The user may read a file anywhere.

## Screen

The plugin has the section Factory (after Backlog), with `views: true` and `home: "page/needs"`: with no stored activity the Mac shows `factory:page/needs`, never `factory:main`. It has two screens: `factory.home` (the sidebar, legacy slot `factory.sidebar`) and `factory.page {id}` (the page, legacy slot `factory.main`, `anyRow`). One function, `pageTree` in `plugins/factory/screens.go`, draws each page, for the Mac view slot `factory.view/page/<id>` and for the phone screen `factory.page`, so both show the same tree.

On the Mac a card page has the card's session beside it, in the chat column `factory.chat` that the agents plugin renders (leading edge; [Agents § Chat panel](agents.md#chat-panel)). The card page is `clamp(0.4 × W, 320, 540)` wide, W being the screen without the sidebar (320 below 800 pt); the session keeps at least 320 pt, and below that the column opens over the card page as a sheet. Dragging the divider sets the card's width (320 up to W − gap − 320) for that window; the Mac remembers it per workspace window as `factoryCardWidth`. `factory.reveal {card? | page?}` (hidden; the user, or a plugin acting for the user's own click; an agent session gets `only the user can reveal a page`) renders that page, then calls `ui.focus` on `factory.view/page/<id>` (`card:<id>` for a card), so Back to the card in Agents, ⌃⌘J on a card entry and the bell's "Waiting for you" row land on the card page. Background work never calls it.

**Page ids.** `needs` (Needs you · all boards), `board:<fb>`, `card:<fc>` (with `?before=<n>` for earlier timeline entries and `?moves=1` for moves only), `gate:<fb>:<step>` (with `?card=<fc>` for the card in view), `mine`, `idea`, `team:<fb>`, `agent:<fa>` (with `?board=<fb>` for the way back to the team), `howto:<fb>` (`howto:new` is New board… (talk it through)), `journal:<fb>` and `morning` (with `?group=broken` or `?group=decided` for one group). An unknown id shows "This page is gone".

**Sidebar.** New card or idea…, Needs you · all boards with its count, one row for each card that needs you (`#N title`, the board, the state line and the clock line: `→ ‹who› at HH:MM`, `paused · N min left` or `fallback waits for the limit · from HH:MM`), Broken and Decided for you · landed with their counts (they open `morning?group=broken` and `morning?group=decided`), the limit line when cards stood because of a usage limit, I'm away… (`Away · since HH:MM` while away; it opens `morning`), My ideas, the section Boards with each board's Needs you count, and New board… (talk it through). The away row is above Boards, so it does not read as a board. The counts and the limit line come from `app.morning(ws)`, the same list as `factory.morning`; the clients do not count. The list sets `pickLocal`: on the Mac a click opens the row's activity and does not move the phone.

**Links.** Each link carries the `activity` `factory:page/<id>` (the Mac opens it at once) and an event whose result is `{"open": {"page": id}}` (the phone pushes that page). No handler returns `nav.push`. A key on a Mac view slot renders the target view and moves the focus there; only the user's own key or click does this.

**Activities.** The plugin publishes activities only for `page/needs`, `page/morning` and `page/board:<fb>` of each board. Card and gate pages open from links.

**Render scope.** A store write names the card and the board it changes. The plugin then renders only the shown view slots and open phone pages whose page shows that card or board (a board page shows its cards; `needs` and the sidebar show all). Each view slot and each `factory.page` instance skips a tree equal to the last one it sent (sha256). A render reads the snapshot only; it calls no executor command and posts nothing to the bell. A view slot is dropped when its activity is in neither `views` nor `viewsBehind` of `ui.screen`.

**Key line.** Under the header of every page (Needs you, board, card, gate, Journal, team, profile, How this board works, New board, New idea, My ideas, the morning list) one muted line shows the page's most used keys and `⌘/ all keys`; in a narrow column it shrinks to the first key, Esc and `⌘/ all keys` (the `short` text of the node), so it stays on one line. Only the Mac view slot has it (`renderView` adds it); the `factory.page` tree of the phone has none. The `keys` node's `hints` carry every key of the page: ⌘/ lists them.

**Board page.** The header (one line: the team line of the roles that have a state, then the automation line `N of M today` or `up to M a day`) with the buttons How this board works, Team and Journal, the labeled row Accepts cards from automation with its toggle (`factory.automation`), and the `board` node: one column per board column (not Archive), in In progress one group per step, a rail for blocked, merge and done, Needs you cards first by how long they wait, each Needs you card with its fallback (`no fallback` when none). A card from automation shows `brought by ‹who› · from ‹From›`.

**Card page.** The header (board · state), Agents (only when the card's run has a session), Review (only with a worktree), Move… (to a step), Edit, Revert… (only for a done card that landed and was not reverted; it asks first, then calls `factory.revert`); the labels are short so the buttons stay on one row in the narrow column beside a session. When the card asks the user, a question block with a text field sends `factory.answer`. A side column shows the properties and the route (✓ done, ● current, ○ to come, skipped by hand or by the Analyst, `↺ N of cap` on the step a back move led to: N is the count of that move in `loops`, cap is its cap). Esc goes back to the board, Needs you, gate or Journal page the card was opened from. On a gate page Esc closes the open form, else goes back to Needs you or the board, whichever opened it; on the Journal it goes back to the board. The timeline shows 50 entries and a Show earlier row; F filters it to moves. The post form sends `factory.thread-post`.

**Gate page.** The cards at the gate, the picked card's text, the step summary, the diff line (`N files · +A −R`), Approve, Ask or revise…, Send back to…, Open review, the thread tail and the fallback footer. Every form button calls `factory.gate-answer` with the caller of the event.

**Team page.** `team:<fb>`: a back button with the board's title, then one row per role and filler: the role is the label, `Filled by` the detail (`Dev · agent · Claude Opus`, `· 2 at once` when the agent takes more than one card, `you` for the user, `empty · fill it` for nobody) and the caption what the role does now (`working`, `1 queued`, `asks you`, `waits for your approval`). Under a role whose step has a gate a row `‹Role› gate` says who decides, the fallback (`if you are away or silent 60 min: Fable (model)`) and `N waits`. An agent row opens its profile; a role with a user or model filler, or with nobody, opens the form Fill with… (labeled `Filled by`, in this order: You; the agents that have this role; the other agents with their roles; the models of each usable runtime by short name only (`Opus (model)`; a runtime whose list has short names shows only those, not the full model ids); last the agents with no role, marked `no role`). The form says that a model fills a role bare (no prompt, memory or knowledge) and has New agent for ‹Role›…, which opens the New agent form with the role in Roles; Make then also fills the role with the new agent (`factory.fill`). Agents that fill no role of the board come last. N opens the New agent form (labeled Name, Roles, Runtime, Model, Effort, Instructions, Takes, Knowledge; a line says that Instructions are the agent's prompt, that its memory grows from retros and notes on its profile, and that Knowledge lists the wiki pages it reads); `factory.agent-write` and `factory.fill` do the work, with the caller of the event. New role… (R) asks the Board writer to add a role (`factory.board-talk` with the words `I want to add a role to this board…`) and opens its session, where the user says what the role does, its steps and who fills it; a board's roles come only from its template and the Board writer.

**Profile.** `agent:<fa>`: the header has the name, the meta `agent · Claude Opus` and a back button (Team, or Needs you when the page was not opened from a team). Rows: Role (`developer · on Shop and Bugs`), runtime (a runtime that is not usable shows its `why`), model, effort, Takes (steps and cards at once), Its fallbacks, the instructions; then Now (the cards whose claim is this agent's; ↩ opens the card), the memory notes (newest first, with date and source; `new` marks a retro's new note; the row menu has Edit, Accept, Undo, the retro's transcript and Remove). E edits (the model and effort lists are those of the picked runtime, from `Executor.Runtimes`, read from the cache that `prepare` fills before a render), N adds a note, R runs a retro (a key only, in the key line and the ⌘/ list; the header has no button for it, because a retro runs by itself when a card reaches Done, so the phone, which has no keys, has no manual retro), U undoes the new note under the cursor. Accept (`factory.retro-accept`) keeps the note and clears `new` and `prev`. The list Knowledge · in the wiki shows the agent's wiki page paths (not links yet).

**How this board works.** `howto:<fb>`: the route as a `graph` node (`howto:<fb>/route`): one node per step in route order, the first with `start`. A node shows the step's title (a title that repeats gets a number: `Developer 1`, `Developer 2`) and who fills its role (`‹name› · agent · ‹runtime› ‹model›`, a model, `you`, or `nobody yet`). A gate step is a `check` node labeled `gate` or `final gate`. Each move is an out of its step: `→ ‹step›` with a plain edge, a back move `↩ ‹step› · cap N` with a `never` edge (faint, dashed) whose label is `cap N`. A step in the Done column with no moves out is not a node: the move into it is an out `done` with the end ring. On a board the Board writer made, a step that is `my assumption` is `pending` (dashed), and its source (`from your words: …` or `my assumption`), the gate's rule (`decides: …`, fallback) and the move's source are tooltips, not rows; a board from a template has no source. With a pending change the graph draws the new rules, a new step tagged `new`. A click on a node (↩ on the focused graph; a tap on the phone, which lists the nodes) sends `open` with the step id: the team page opens with the Fill form of the step's role. Under the graph: one hint line, the automation line with the outside wake cap, and on a live board with a pending change what changes and what happens to each card before switch-on. T runs `factory.trial`, C asks the Board writer (`factory.board-talk`, then its session opens), ⌘↩ calls `factory.board-on`, Switch it off (a live board) calls `factory.board-off` and the header then says `off · version N`, ⇧E calls `factory.export` into `<title>.factory.json` of the first workspace folder. The result of each shows in a card on the page. A source key is the step id (a step; `step:<id>` reads too), `<from>><to>` (a move) or `gate:<step>` (a gate). A route of more than 16 steps or 32 moves (the `graph` node's limits) shows as a list at the same id instead: one row per step with who takes it and its outs; a click opens the Fill form the same way.

**Morning list.** `morning`: the header with I'm away / I'm back (`factory.away`; ⇧A here, on a board page and on Needs you), the away line (`You were away 7 h 10 min; fallbacks settled 3 and 1 change landed; 3 wait for you, 2 are broken; 2 stood because of the limit.` from `app.morning(ws)`: the span's length, then only the parts that are not zero, the stood count adding the cards of every runtime; `You are away since HH:MM` while away is on; with no away span, the hint `Press I'm away when you leave: each gate with a fallback starts its clock now, and this page lists what was decided while you were away.`), then one list with the groups of `app.morning(ws)` that have cards: Waits for you (the Needs you cards, oldest first, with the clock line; a row opens the card or its gate), Broken, Settled by fallbacks and Landed while you were away (`HH:MM · landed <commit> · final gate: none, checks passed`), and one line per runtime that stood because of the usage limit (`Stood because of the limit · 2 cards · 01:40–04:00 · went on by themselves`, or `Stands … · from HH:MM · goes on by itself` while the limit lasts). A row of the last three groups picks the card (page state, the first such card when none is picked); the picked card shows its actions as rows right under it, in the same list, so the arrow keys pass through them and ↩ or a tap runs one (a row of Waits for you has no action rows: it carries its action as a badge, `Answer` for a card that asks and `Open to approve` for a gate, and opens on a click or ↩): Broken has More rounds (⌥1), Take it by hand (⌥2), To the Analyst (⌥3) and Won't do (W) (`factory.broken`); Settled has Give it back to me (G, `factory.give-back`), Mark read (M, `factory.mark-read`) and See the diff (opens the card); Landed has Open to revert (opens the card page, which has Revert…) and Mark read (M). There is no one-key revert. A key for another group than the picked card's does nothing, and the Mac key line and the `⌘/` list show only the keys of the picked card's group (Waits for you: ↩ open; Broken: ⌥1, ⌥2, ⌥3, W; Settled: G, M; Landed: M). `morning?group=broken` shows only Broken, `morning?group=decided` only Settled and Landed; there Esc goes back to `morning`, and from `morning` to Needs you. While a runtime is at its usage limit the Needs you rows read `fallback waits for the limit · from HH:MM`.

**Make this gate apply.** On a card page, a gate that the Analyst skipped (`skipped by the Analyst: no <condition>` on the route) has the button Make this gate apply (Y). It calls `factory.gate-apply {card, step}` (user only): the card gets the gate's first condition, so the gate opens each time the card next leaves that step; a card already past the gate does not go back (move it with S to have the gate decide now). The route then reads `· applies from the next pass` and the timeline has `you made this gate apply: <condition>`. An agent session gets `only the user can make a gate apply to a card`.

**New idea and My ideas.** `idea`: the text, Talk it through with the Analyst (`factory.idea` with `talk`), Add as a card as it is (⌘↩), Cancel (Esc); a board picker shows when there is more than one board. The card opens after it is made; after Talk it through, the Analyst's session of the card opens too (`Executor.OpenSession`), so the user talks there and can paste screenshots and pictures. `mine`: the cards with `Requester user:local`, with the board and where each stands; the sidebar has the row My ideas.

**Sessions.** The ui events `revealSession` and `openSession` call `Executor.OpenSession`, only for the user's own action; an agent caller is refused.

`factory.answer {card, text}` (user only) sends the text unchanged to the run that asks with `Executor.Answer`. A card that asks nothing gets `this card asks nothing now`; an empty or too long text is refused before anything changes.

## Commands

| Command | Who | What |
|---|---|---|
| `factory.boards` | agent, read-only | `[{id, title, live, needsYou}]` |
| `factory.board-new` | user; the Board writer of a new board | `{template, title?, repo?, base?}` → the new board |
| `factory.board` | agent, read-only | `{board}` → the board with steps, moves, gates, roles and automation |
| `factory.card-add` | agent (automation) or user | `{board, title, text?}` → the card; see Cards from automation |
| `factory.automation` | user | `{board, on?, perDay?}` → `{on, perDay, today}` |
| `factory.card` | agent, read-only | `{card, before?, limit?}` → `{card, timeline, total, requests}`; the timeline is oldest first, 50 entries by default, 200 at most |
| `factory.cards` | agent, read-only | `{board?}` → the cards, by number |
| `factory.move` | user | `{card, step, why?}` → `{card, entries}`; any step, past a gate too |
| `factory.card-set` | user | `{card, title?, text?, priority?, wontDo?}` → the card |
| `factory.board-write` | agent (the Board writer) or user | the board's lists → the board; pending on a live board |
| `factory.board-on` | user | `{board}` → `{board, impact}` |
| `factory.board-off` | user | `{board}` → the board |
| `factory.trial` | agent, read-only | `{board}` → `{ok, pending, items}` |
| `factory.export` | agent | `{board, path?}` → the board file; with `path` writes it and returns `{path, bytes}`; see Export and import |
| `factory.import` | user; agent on a draft board | `{path?, json?, board?}` → `{board, unknownAgents}`; see Export and import |
| `factory.gate-answer` | user | `{card, verdict, step?, notes?}` → `{card, request, entries}`; see Gates |
| `factory.verdict` | agent (the decider run) | `{request, verdict, step?, notes}` → `{card, request, entries}` |
| `factory.give-back` | user | `{card}` → `{card, request, entries}` |
| `factory.gate-apply` | user | `{card, step}` → card |
| `factory.mark-read` | user | `{card}` → `{card, request, entries}` |
| `factory.agents` | agent, read-only | → the agents, by name |
| `factory.agent-write` | agent or user | `{agent?, name, roles, runtime?, model?, effort?, instructions?, steps?, cardsAtOnce?, knowledge?, fallbacks?}` → the agent |
| `factory.fill` | user; agent on a draft board | `{board, role, filler}` → the board |
| `factory.step-done` | agent (the step run) | `{card, next, notes, conditions?}` → `{card, entries}` |
| `factory.memory-note` | agent (its own memory) or user | `{agent, text?, note?, remove?}` → `{agent, note}` |
| `factory.retro` | user | `{agent?, card?}` → `{run, card, agent}` |
| `factory.retro-apply` | agent (the retro run) | `{card, agent?, team?, add?, change?, remove?}` → `{changed, entry, agents}` |
| `factory.retro-undo` | user | `{agent, note}` → `{agent, note}` |
| `factory.retro-accept` | user | `{agent, note}` → `{agent, note}` |
| `factory.review-open` | user | `{card}` → `{}`; see Review in Neovim |
| `factory.review-send` | user; editor-nvim as the user's action | `{card, mode, step?, comments}` → `{entry, moved}`; see Review in Neovim |
| `factory.thread-post` | agent or user | `{card, text, quiet?}` → `{entry, woke, held, queued?, capReached}`; see Threads |
| `factory.thread` | agent, read-only | `{card, since?}` → `{entries, more}` |
| `factory.reveal` | user; a plugin for the user's click | `{card? \| page?}` → nothing; focuses the page on the Mac |
| `factory.idea` | user | `{text, board?, talk}` → the card; see Analyst |
| `factory.card-write` | agent (the card's Analyst run) | `{card, title?, text?, acceptWhen?, conditions?, board?, attachments?}` → the card |
| `factory.board-talk` | user | `{board?, text?}` → `{run, started}` |
| `factory.card-from-backlog` | user (the Backlog plugin) | `{task, board}` → the card |
| `factory.answer` | user | `{card, text}` → `{request}`; see Screen |
| `factory.away` | user | `{on?}` → `{on, since, until, pending}`; see I'm away |
| `factory.morning` | user, read-only | → the morning list; see The morning list |
| `factory.revert` | user | `{card}` → the card; see Way to main |
| `factory.broken` | user | `{card, act, rounds?}` → the card; see The morning list |

In an agent session the tools are `factory_boards`, `factory_board`, `factory_card_add`, `factory_card`, `factory_cards`, `factory_board_write`, `factory_trial`, `factory_export`, `factory_import`, `factory_verdict`, `factory_agents`, `factory_agent_write`, `factory_fill`, `factory_step_done`, `factory_memory_note`, `factory_retro_apply`, `factory_thread_post`, `factory_thread`, `factory_card_write` and `factory_board_new` (the Board writer only). The agent-visible texts are in `plugins/factory/plugin.json`.
