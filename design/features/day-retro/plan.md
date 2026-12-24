# Card #58: plan of implementation

By Dev-1, 23 Dec 2026, version 2 after round 1 of Dev-3 (what changed: § 10), against main 9c18deae3. Code was read, nothing was built. Two probes ran with real agent programs (§ 2).

Read in this order. A later line wins over an earlier one:
1. `architecture.md` (same folder), § 1–12;
2. its § 13;
3. the post "For the plan" of the design-consistency step (card thread, 22:36) and `final.html`;
4. this file, § 1 "Departures".

The last step (§ 7) copies the three documents to `design/features/day-retro/` in the card's branch.

## 1. Departures from the architecture

| # | Architecture says | Plan | Why |
|---|---|---|---|
| P1 | D5: a quiet session refuses each permission request, as Night does | It allows its listed Clubmate tools and refuses all else | Codex asks for permission on **each** Clubmate call. "Refuse all" would refuse `factory_discuss`, so every Codex agent would be missing each night (probe 1) |
| P2 | § 13.3: code makes a denied list from the manifest | An allow list, given to the Clubmate MCP server by an env variable. The server filters both the tool list and the call | A denied list reaches only Claude. The filter in the server holds for Claude and Codex, and a tool added later is denied with no code |
| P3 | § 3: the denied list holds the edit tools and Bash | Claude gets the allow list `Tools: Read, Grep, Glob`, the same field that Night uses | A denied list misses the next edit tool. Probe 2 shows that the Clubmate tools still work beside it |
| P4 | § 11.3: check who reads `restricted()` | Nothing goes into `record.DisallowedTools`, so `restricted()` stays false and `lean()` true | No reader has to change |
| P5 | nothing about a cancelled turn | A quiet turn that ends as `cancelled` counts as a turn with no answer: one reminder | Codex ends its turn so when an escalation is refused (probe 1) |
| P6 | the package is named `council` | It stays `internal/council`, but `package main` imports it as `councils` | `package main` has a type `council`; Go does not compile an import with the same name |
| P7 | `Seat` keeps its JSON keys | `claim` stays in `pull.go`. `Seat` gets its own `Work` struct with the 13 keys that a seat uses: `card, step, agent, run, at, tries, reuse, started, fails, runtime, model, effort, boardTexts` (not `moved`, `moving`, `move*`: only the pull of a card sets them). `Address`, `busyAgent`, `busyCard` move, with aliases in `main` | A seat needs no pull state, and the 45 files that name `claim` stay as they are. Go allows no methods on an alias of another package's type, so 8 methods become functions or public methods (task 1.1) |
| P8 | 4 parts, 4,500 lines | 7 parts, about 8,300 lines | § 5 |
| P9 | § 4: when the user's notes alone are over 12,000, the limit for lessons is 0 | That agent leaves the size check. It keeps its copies, and the day page names it | A lesson of a role is one row for all its agents. With a limit of 0 the row would have to go for the other agents too |

## 2. What was checked with real programs

Scripts: `probes/` beside this file.

1. **Codex** (codex-acp 2.12.1, stub model, mode `read-only`). A Clubmate call sends `session/request_permission`. Allowed: the tool runs. Refused: it does not run and the turn goes on. The request has no tool name; the name is in the `tool_call` update before it, and `discussCallOf` (agents `discuss.go`) already reads it there. The shell can read, but cannot write or reach the socket of the core. A refused escalation ends the turn as `cancelled`. Env variables given to the MCP server reach it.
2. **Claude** (real CLI, Haiku, tools `Read,Grep,Glob`, one Clubmate tool allowed). Built-in tools are exactly these three. The allowed Clubmate tool ran with no request; the other one was refused.

Not checked: the two agents inside Clubmate itself. Part `quiet` does that.

## 3. Tasks

Lines are code only (no tests, docs, `plugin.json`).

**What runs where (all parts).**
- `dayPass` and `dayEvent` run on the one goroutine of `loop()`. They only read the day from memory, decide, make at most one storage write (as an event of a card does) and call `launchAsync`. No memory read, gate read, session start or `memory.apply` there.
- All slow work goes through `launchAsync`. Keys: `day/<id>` for a stage (so one at a time for a day), `dayseat/<run>` for each start and reminder, `findings/<card>` for a read. `launchAsync` refuses a second start of a key and waits 30 s after a failure; the longer pauses of § 4 of the architecture are stored in the day. Each call inside has its own deadline: gates and notes 5 s, `memory.apply` of the cleanup 15 s, the start of a session as today.
- The store of the day has one write lock for each workspace. `Owner.Edit` and each other change is read, change, store under this lock, as `mutateCard`. Readers get a copy from memory and never wait for a write to the disk.
- A new day is made by `Open(ws, cards)` under the same lock: it looks again for an open day and for taken cards. The tick and `factory.day-run` can meet; the second one gets the open day back.
- A command and a stage job can meet: each change names the stage and round that it expects, and does nothing when they have moved on.

### Part 1. `base`: moves and shared entries (about 1,200 lines, 250 of them moved)

**Structure (Keeper), these win over the table.** Things that two parallel parts need and that no part named come here:
- K1. The life of one seat is a pure function in `internal/council/rules_seat.go`: started, one reminder, "go on" twice, crash and again, limit, limit over (today `seatEvent`, `nudgeSeat`, `again`, `crash`, `miss`). `job.go` (1.4) keeps a `councils.Seat` in `Day.Runs` and calls it. No second table of the same events. The list and the cleanup do not become a council of one seat: they would then wait for part `council`, and the longest chain grows to about 54 %.
- K2. `internal/council/texts.go` (key `talk/...`, put, get, drop) is written here and not in 2.2: `council` writes the texts and `screens` reads them at the same time. The day's removal after 60 days calls this drop; `dayretro` never touches the key `talk/`.
- K3. The rules of notes move to `internal/dayretro/rules_notes.go`: `memoryTail`, `rankNotes`, `noteRank`, `makeRoom`, `dropReadNotes`, `lessonChars`, `sameNote`, with their limits and source names. `package main` calls them there (`step.go`, `handover.go`, `retro.go`, `memory_client.go`: add the two files to this part). So the callback `shown` of 5.2 goes, and `write`, the cleanup and the step prompt have one rule. The type is `memoryapi.Note`.
- K4. Pure in `internal/dayretro/rules_shared.go`, each used by two parts that run together: which notes are copies of one lesson (`tidy` 5.1, `screens` 6.5), whether the cleanup is off and since when (`tidy` 5.4, `screens` 6.1), the price by stage (`day-data` 4.8, `screens` 6.1).
- K5. `findings/<ws>/<card>` is state of `dayretro`: its key and store stand in `store.go` with the others. `day_findings.go` only reads the agents plugin and calls the store.
- K6. With the automatic retro, its parameters leave too: `auto` of `newRetro` and `once` of `addRetro`, with the search for `r.Auto` in it. The field `Retro.Auto` stays, since it is read.
- K7. No copy of `cloneOf`, `sameTime`, `sameLimit`, `cloneBusy`, `sameBusy`: what the seat needs moves to `internal/council` and `main` calls it. `clip` stays in `main` (its end differs from `texts.Clip`): the caller clips the text before `Crash`.
- K8. The write lock of the day is in the package `dayretro`. No new lock and no new map in `app`.

| Task | Module, files | What | Lines |
|---|---|---|---|
| 1.1 Move the seat | `internal/council/model.go`; main: `council.go`, `rules_council.go`, `council_run.go`, `pull.go`, `rules_waits.go`, `model.go`, `view_council.go`, `rules_limitstops.go`, callers | Types `Address, Work, Busy, BusyCard, Seat, Council` with the **same JSON keys**. Public methods of `Seat`: `Open, LimitedAt, Name, Again, Crash, Miss`. Functions in `main`: `sameCard` (it is used as a method value, `rules_waits.go:47`), `asks`, `limited`, `asking`, `waitsLimit`, `does` of the wait list; `seatAsks`, `limitWords`, `seatWords` of a seat. `claim.past()` stays a method. Main: aliases, and `type council struct { councils.Council; Kind, Step, Request, Rule, Posted, Outcome }`. The 4 literals `council{…}` change (`committee.go:56`, `council_run.go:224`, `places.go:119`, `view_council.go:125`). No behaviour changes | 350 |
| 1.2 Types of the discussion | `internal/council/talk.go` | `Talk, Topic, Proposal, Act, Say` (architecture § 2) and a `Clone` that copies every slice | 90 |
| 1.3 Record of the day | `internal/dayretro/{model,store,ports}.go` | `Day{ID, Date, At, Cards, Stage, Runs, Council, Topics, Lessons, Tidy, Times, Why}`, `Lesson{Key, Topic, Role, Text, Notes}`, `Tidy{State, Items, Sizes, Undone, Kept, Tries, RetryAt}`. Load and one write per change for `day/`, `daychecked/`, `dayfrom/`, `daytidy/`, `dayundo/`; delete of texts and images after 60 days | 260 |
| 1.4 One-session job | `internal/dayretro/job.go` | Used by the list and the cleanup: start, one reminder, one new session, limit wait. State in `Day.Runs` | 150 |
| 1.5 Entries | `pkg/cmdid/cmdid.go`, `plugin.json`, `main.go`, `pull.go` (`onEvent`: a card id `fd_…` goes to `dayEvent` **before** the board lookup; `pass` calls `dayPass`), `screens.go` (page kinds `day`, `daytalk`, `daytidy`; `card:fd_…` opens the day; ⌘K entry) | Commands: `factory.discuss`, `factory.day` (agent); `factory.day-run`, `factory.tidy-run`, `factory.tidy-undo` (hidden, user only). `plugin.json` has all args of all five. `factory.day` is one command with two owners: `base` writes the dispatch by the caller's run (`Day.Runs`: list → `day.go`, cleanup → `day_tidy.go`). `dayChanged(ws, day)`, which each part calls after a write, is a stub in `view_day.go`. A handler with no code yet answers "not built yet" | 180 |
| 1.6 Old automatic retro goes | `carddone.go`, `retro.go`, `landing.go` | `cardDone` no longer calls `startTeamRetro` and `teamRetroLater`; both go. `cardDone` and `landRefused` call `keepFindings` (stub). `retroCommand` and stored retros that did not start stay | 20 |
| 1.7 Stub files | main: `day.go`, `day_jobs.go` (starts a one-session job through the Executor), `day_seats.go`, `day_prompt.go`, `day_findings.go`, `day_tidy.go`, `discuss.go`, `view_day.go`, `view_day_talk.go`, `view_day_tidy.go` | One owner each later, so parallel parts share no file | 130 |

Each part sends its own rough numbers in its first post when they differ from this table by more than 30 %.

Proof: the tests of #32 pass with no edit; a stored council of today's build reads the same after a restart (temporary test with the JSON of the old build).

### Part 2. `council`: the shared discussion (about 1,320, 200 moved)

**Structure (Keeper).** Decisions are in `rules.go`, `rules_talk.go` and `rules_seat.go` (K1, made by `base`), and #32 goes through them: no second event table stays in `council_run.go`. The store of the texts is `texts.go` of `base` (K2). `go list -deps ./plugins/factory/internal/council` must not name `dayretro`. archlint does not check `plugins/factory`: look by hand that no `rules*.go` has a context, port, lock, clock or `pluginsdk`.

| Task | Files | What | Lines |
|---|---|---|---|
| 2.1 Rules | `internal/council/rules.go`, `rules_talk.go` | Pure: `late(council, LimitRule{After, Cap, Need}, now)`, `checkSay`, `settleTopic` (once, when a round closes), `asked(talk, seat)` (who has something new), `nextPhase` | 380 |
| 2.2 Runner | `internal/council/council.go`, `ports.go`, `texts.go` | `Owner{Edit, Start, Remind, Free}`; `Take, Hold, Answer, Skip, Started, NotStarted, Event, Tick`; the event table of architecture § 2; texts `talk/<ws>/<council>/<round>/<seat>` are stored **before** the seat becomes `in`. `Tick` closes the gap after a stop between the two writes: a `working` seat with a stored text of the open round becomes `in` before any reminder or "go on", so nobody pays twice | 450 |
| 2.3 #32 on the runner | `council_run.go`, `rules_council.go`, `council.go`, `committee.go`, `council_prompt.go` | A card owner. `takeSeat, holdSeat, opinionCommand, councilSkipCommand, startSeat, passSeats, seatEvent` call named operations. `main` writes no field of a seat. Questions to the user stay in `main` (`asksOrEnds`, `finishedTurn`, `dropQuestions`, `endPast`) | 330 |
| 2.4 Tool | `discuss.go` | `factory_discuss {council, round, points?, none?, says?}`: the owner is found by the run of the caller; all arguments are checked before a write | 160 |

Proof: tests of #32 with no edit. Kept test: a third owner (no card, no day) runs alone → topics → agreement, with a restart in the middle (check 15). `internal/council` imports nothing of the day, the card or `package main`.

### Part 3. `quiet`: sessions that cannot disturb anybody (about 380, starts beside `base`)

**Structure (Keeper).**
- The list of allowed tools stands once, in `rules_quiet.go`. The env of the MCP server, `Permissions.Allow` of Claude and `quietAnswer` all take it from there.
- Claude's tools go through the struct `agent.Night` {Tools, Allow} that `claude.go:169` already applies. No second field and no second branch beside it; rename the struct if the name disturbs.
- A refusal is `nightOutcome(options)`, the name of the called tool is `discussCallOf`, the hiding is one more word in `hiddenFrom`.
- The env name `CLUBMATE_MCP_TOOLS` is one constant in `pkg/contract`, beside `WorkspaceEnv`: `plugins/agents` and `internal/cli` both use it.
- `quiet.go`, `rules_quiet.go` go on the row `sidetalks` of `MODULES.md`; archlint fails without it. New functions take `record`, not `*session`: 1,795 functions take a bag now, the ceiling is 1,807.

| Task | Files | What | Lines |
|---|---|---|---|
| 3.0 Field | `agentsapi.go` | `Card.Quiet bool json:"quiet,omitempty"`. This part owns it, so it can start with no other part | 5 |
| 3.1 Rule | agents `quiet.go`, `rules_quiet.go`, row in `MODULES.md` (module `sidetalks`, beside `discuss.go`) | `record.quiet()` = the card ref has `quiet`. Pure `quietAnswer(call, options)`: a listed Clubmate tool → allow once; all else → refuse | 110 |
| 3.2 Places | `agent.go` `Request` (before Night and before the answer for a discussion), `elicit.go` (decline), `sidebar.go` `needsYouItself` (false), `discuss.go` `pinnedMode()` (also for a quiet record; `StartMode` stays empty, since `restricted()` reads it), `attach.go` (env for new, fork **and** resume), `install.go` | Claude: `Tools` Read, Grep, Glob, and `Permissions.Allow` with the listed tools | 110 |
| 3.2a Texts | `finish.go` (`finishText`, `afkTextFor`), `install.go:165` | A quiet record gets its own short text in place of `finishCardText`: "This is a night session of the Factory. Nobody reads a question here. End with the tool that your prompt names." No `afkCardText`, and no "ask the user with your question tool" in the system text | 40 |
| 3.2b Alone | `night_session.go` `hiddenFrom` | A quiet session is hidden from every other agent, as Night: `agents_transcript` and `agents_search` do not find it. The user can still open it | 5 |
| 3.3 Filter | `internal/mcp/server.go` (`tools` and `call`), `internal/cli/mcp.go` | `CLUBMATE_MCP_TOOLS=a,b,c`: only these are listed and only these can be called. Not set: as now. Set but empty: none | 60 |
| 3.4 Limit | `limitwait.go`: no change; check that a quiet session waits for its limit and goes on | | 20 |

Allowed: `factory_discuss, factory_day, factory_card, factory_cards, factory_thread, agents_transcript, agents_search, wiki_read, wiki_search, memory_search, backlog_get, backlog_list, factory_memory_note`.

Proof (check 14): kept test with a fake agent in a quiet session that calls one denied tool of each kind (`notify_post`, `factory_thread_post`, `agents_new`), asks a question and requests a permission; the bell and Needs you do not change. By hand in a test app: one real Claude and one real Codex session, each calls a listed tool and a denied one. Print the whole first prompt and the system text of a quiet session of each runtime, and name each `[Clubmate …]` block in it. P1 and P5 exist only for Codex: while an agent of the board runs on Codex, the card does not go to `accept` with the Codex half open.

### Part 4. `day-data`: cards, signals, list, lessons, spend (about 1,440)

**Structure (Keeper).** 4.7 writes through `changeNotes` (`memory_client.go:229`), which has the op id, the lock and the diff already: the module sees it as a port, and this part does not edit `memory_client.go`. Room and size come from K3, the price by stage from K4, the store of findings from K5. A verdict is decoded as `landgate.Verdict` (`plugins/internal/landgate`), no new type.

Uses only the types of `base`. A fake port stands for the sessions.

| Task | Files | What | Lines |
|---|---|---|---|
| 4.1 When and which cards | `internal/dayretro/rules_day.go`, `day.go` | `due(now, last, open, news)`; mark of today; `dayfrom`; first start past 02:00 writes the mark, before 02:00 it does not; taken = day records + `Retro.Auto`; only boards that run on this Mac (`loopAction`). `CLUBMATE_FACTORY_DAY_AT`. The hash of all notes is read in the stage job, not on the loop | 200 |
| 4.2 Findings | `day_findings.go`, `executor.go`, `executor_local.go` (`Findings(ctx, ws, runs)`), fake executor | `agents.gate-verdicts` needs a gate id, so it asks `agents.gates` first, then each gate. Stored as `findings/<ws>/<card>`, one row per verdict; "none" is stored too. A failed read is tried again in the pass, never stored | 220 |
| 4.3 Signals and digest | `rules_signals.go`, `rules_digest.go` | Back moves, the user's words, findings, waits over 30 min, cost. At most 30,000 characters for each agent, the most expensive cards first, the rest one line each | 380 |
| 4.6 List | `internal/dayretro/list.go`, `rules_list.go` | `factory_day {topics}`: refused while a point is in no topic; at most 8 discussed (cards, then cost); two failures: each point is its own topic | 200 |
| 4.7 Write | `internal/dayretro/write.go`, `rules_lessons.go` | Notes by hash id of day, topic, agent; op id `day:<id>:lessons`; `makeRoom` first; a full agent is left out and named; an act that is a check or a rule goes to the backlog as an idea, after a search for it | 270 |
| 4.8 Spend, manual run | `spend_store.go`, `day.go` | `saveSpend` also takes `fd_…` ids; split by stage from `Times`. `factory.day-run {cards?}`, user only, hidden: with no arg it starts the day now. `cards` names done cards that the day takes **also** when they had an automatic retro or finished before this build; a card that is in a day record is still refused | 170 |

Proof: table tests of `due`, of the taken cards and of the arg `cards`.

### Part 5. `day-run`: seats, prompts, stages (about 650)

**Structure (Keeper).** A seat of the day starts through the same function as the list and the cleanup (`day_jobs.go`, made by `tidy`): base checkout, ref `fd_...`, `Quiet`, runtime, prompt. `day_seats.go` adds only who and when. "At most 6 at a time" is a count of working seats in a pure rule, no semaphore.

| Task | Files | What | Lines |
|---|---|---|---|
| 4.4 Seats of the day | `day_seats.go`, `internal/dayretro/talk.go` | Owner of the council for a day: base checkout of the board, at most 6 sessions at a time, `Ref{ID: fd_…, Title: "Daily retro · Dec 24", Quiet: true}`, `Handoff` off, sessions closed at the end of a stage. Limit rule `{1 h, 12 h, half}` | 300 |
| 4.5 Prompts | `day_prompt.go` | Alone, each round, list. Topics and talk in the language of the cards; lessons in English. A session that is new in round 2 gets its own earlier answers. The prompt before the last round says that the last one takes no proposal | 230 |
| 4.9 Stages | `day.go`, `internal/dayretro/day.go` | alone → list → talk → write → tidy → done, on the runner of `council`, the list and the cleanup | 120 |

Proof. Kept restart test: the plugin stops between a stored answer and the next stage: no answer is asked twice, no lesson is written twice. By hand: `kill -9` of the plugin and of the core in each stage, a limit before and in the middle of a stage.
**Before this part ends:** one short run on the real model with 2 agents and 1 card in a test app (about $3), to see that both understand `factory_discuss`.

### Part 6. `tidy`: the night cleanup and its undo (about 1,300)

**Structure (Keeper).** The apply goes through `changeNotes` too, with the deadline as an argument (4 s for all others, 15 s here): no second way to `memory.apply`. The start of a job in `day_jobs.go` is the one that `day-run` uses for seats. Size and order of notes from K3; copies of a lesson and "the cleanup is off" from K4.

| Task | Files | What | Lines |
|---|---|---|---|
| 5.0 Start | `day_jobs.go` | The first real start of a one-session job, with `Quiet` on | 30 |
| 5.1 Input | `internal/dayretro/tidy_input.go` | Lessons by role; copies tied by the stored key; equal text only for the first cleanup; own notes; second try with lessons only | 170 |
| 5.2 Plan | `rules_tidy.go`, `tidy.go` | `factory_day {items, finish?}`: check at each call, then the whole plan. 12,000 characters for user notes and lessons; "out of date" needs a path that exists in the repo; protected ids; at most 200 live notes for each agent (a `move` adds one to each agent of the role); 5 refusals = failure. **One measure:** `main` gives the module the function `shown(notes) int` = `len(memoryTail(notes))`, and `finish` asks that it holds every user note and every lesson. No second count. Over 12,000 by user notes, or by user notes and protected lessons: P9 | 350 |
| 5.3 Apply | `tidy_apply.go`, `memory_client.go`, `plugins/memory/{notes.go,plugin.json}` | Images first, then **one** `memory.apply`, op id `day:<id>:tidy`. `maxApplyOps` 600 → 2,000; own deadline of 15 s for this call only. `plugins/memory/plugin.json` gives `memory.apply` `timeout: 30`: with none the core stops at the same 15 s (`routeTimeout`), and three such stops kill the memory plugin. A note that changed since the input is left out with its merge group. Retry after 10 min, pause grows to 2 h, stored. The call holds the write lock of the notes; another note change waits 4 s at most and is then refused with "try again", so the time by hand counts here | 260 |
| 5.4 Undo | `undo.go`, `rules_undo.go` | Compare each note with its image after. Equal: bring back. Else leave it and name it. **Whole undo:** writes the image before with its own `At` and protects nothing, so each agent sees the same lessons as before the cleanup; then the cleanup is off until `factory.tidy-run`. **Some rows (`notes`):** the lesson gets the date of now, so it stands first in the prompt, and it is protected | 260 |
| 5.5 Prompt and commands | `day_tidy.go` | Model Claude `opus`. The prompt asks for 11,000. Commands refuse an agent session | 230 |

Proof. Kept test: cleanup, the user edits one note and adds one, restart, undo: every other note is as before **with its `At`**, and `memoryTail` gives the same list; the two are not touched (check 8); the fixture has notes of the user (check 9). By hand: time of `memory.apply` with 2,000 ops on a copy of the store, with `maskTexts` over all texts (it runs before the transaction); above 4 s, tell the reviewer before the limit is raised.
**Before this part ends:** one real cleanup on a copy of the notes (about $6). It is also the evidence of checks 7 and 10.

### Part 7. `screens` (about 2,000)

**Structure (Keeper).** The page draws and decides nothing: copies of a lesson, "the cleanup is off", the price by stage come from K4, the texts from K2, what an agent sees from K3. Undo, Mark read, Mark all read and U find the copies by the one function of K4. The three pages share one function for the words of a stage and one for "missing, with the reason"; the row in the sidebar and the row on the phone share one too.

Draws from a stored `Day`, so it can start with day records made by hand: `scripts/day-seed.py` (new, invented texts only) writes one record for each state of the frames into the state folder of a test app, as `scripts/board-copy.py` does for a board. `day-run` then replaces them with a real one.

| Task | Files | What | Lines |
|---|---|---|---|
| 6.1 Day page | `view_day.go`, `rules_day_words.go` | Two results at the top, stages, problems that open in place, not agreed, not discussed, missing agents, price by stage; states of frames 08–11 | 620 |
| 6.2 Discussion | `view_day_talk.go` | By problem ("All problems" too) or by agent; who answered whom; "Open session" | 330 |
| 6.3 Cleanup page | `view_day_tidy.go` | Seen before / sees now; seven groups; Bring back; Undo with `WithConfirmMessage`; handles the `sort` event of store builds 1.0–1.2 | 420 |
| 6.4 Entries | `view_board.go` (`homeTree`, `phoneRows`: the last group also when nothing is stuck), `view_history.go` (one line), `screens.go` | Row "Daily retro", detail "Dec 24" or "working", no tone, no count | 160 |
| 6.5 Profile | `view_profile.go`, `retro.go` (`retroUndoCommand`), `retro_accept.go` | "Dec 24 · from the daily retro · also Dev-2 and Dev-4"; old notes stay as they are; Undo, Mark read, Mark all read and U act on all copies of the key | 220 |
| 6.6 Keys and redraw | `screens.go` | J K ↩ T U R [ ] / J K ↩ B Esc / J K O Esc; four in the header, `keysSuffix` for the rest. A change of a day redraws the day pages, the sidebar and the profiles of the agents in it; a change of notes or of spend redraws an open day page | 250 |

Words come from `dayLabel, clockSpan, whenText, dollars, atRates, countText`. No new format and no new SDUI node.
Proof: `make app` and shots of the Mac (light, dark, 640 pt), iPhone and iPad against `r3-consistency/`; large text; the plain rows of an old phone build.

## 4. Every check has a task

| Accept when | Task | Proof |
|---|---|---|
| 1 no own retro on four paths; manual one works | 1.6 | four paths with the fake executor (temporary); manual retro in the test app |
| 2 each card once, restarts, sleep | 2.2, 4.1, 4.4, 4.7, 5.3 | kept restart test; `kill -9` by hand in each stage, plugin and core |
| 3 summary for each problem, missing agents | 4.6, 4.7, 6.1 | test app day with agreed, split, listed, missing |
| 4 real talk | 2.x, 3.2b, 4.5 | the real run |
| 5 whole talk on the Mac and the phone | 6.2 | shots |
| 6 lesson only for roles that change, for each agent | 4.7 | table test |
| 7 at most 12,000 and all in the prompt | 5.2, 5.3 | sizes per agent and one step prompt from the copy |
| 8 one undo for all | 5.4 | kept test |
| 9 user notes unchanged | 5.2 | the same kept test |
| 10 table "lesson, what, why" | 5.2, 6.3 | the real run |
| 11 real price in three parts | 4.8, 6.1 | the real run (§ 7.4): the price of the per-card retros of the **same cards**, and beside it $96.8 / 31 cards and $25.5 / 13 cards |
| 12 limit at 02:00 | 2.1, 4.4, 3.4 | table test; fake agent with a limit |
| 13 council of #32 as before | 1.1, 2.3 | its tests with no edit; one council in the test app |
| 14 silence at night | 3.x | kept test, and the lists before and after the real run |
| 15 shared part not tied to the retro | 2.x | kept test with a third owner; text in `docs/factory.md` |

Decisions: D1 → 1.1, 2.x · D2 → 1.3 · D3 → 4.3, 4.4 · D4 → 4.4 (title by the consistency post) · D5 → 3.x (P1–P4) · D6 → 2.1 · D7 → 4.7 · D8 → 4.7, 5.1, 6.5 · D9 → 5.2 · D10 → 5.4 · D11 → 1.x, yes given at the design gate. § 13: 1 → 4.1, 2 → 2.1, 3 → 3.x, 4 → 6.5.
Consistency post: 1, 8 → 6.5 · 2, 3, 4, 5 → 6.x · 6, 7 → 6.4, 1.5 · 9 → 5.4, § 7 · line for design-language.md → § 7.

**Tests that stay: 5** (third owner; quiet session; day restart; cleanup undo; stored council JSON only if it catches a break). All others are deleted before the landing.

## 5. Order and size

```
quiet ───────────────── tidy ──────┐
base ─┬──────────────── tidy       │
      ├─ council ──────────────────┼─ day-run ── last step
      ├─ day-data ─────────────────┘             in the card's branch
      └─ screens ─────────────────────────────── 
```

| Part | After | Lines |
|---|---|---|
| base | - | 1,200 |
| quiet | - | 380 |
| council | base | 1,320 |
| day-data | base | 1,440 |
| tidy | base, quiet | 1,300 |
| screens | base | 2,000 |
| day-run | council, day-data, tidy | 650 |
| **sum** | | **8,290** |

Longest chain: base → day-data → day-run, 3,290 lines (40 %; version 1: 55 %). `quiet` runs beside `base`, so P1–P5 are checked in Clubmate before the other parts rest on them. At most three run at once: after `base` first `council`, `day-data` and `tidy`, because `day-run` waits for them; `screens` takes the first free place. No part is over 3,000.

The architect wrote 4,500. The difference: the shared entries, the two one-session jobs, prompts, and screens with 24 states.

## 6. Limits that the approved design does not name

I chose these. The tool's refusal names the limit and the size.

| Limit | Value |
|---|---|
| title of a point or a topic | 60 characters (from the design) |
| text of a point, a proposal | 1,000 |
| cause of a topic | 600 |
| one say | 600 |
| says in one call | 20 |
| topics in the list | 60, of them at most 8 discussed |
| faults named in one refusal | 20 |
| a fact | the number of a card of the day, or the id of a signal or a point |

## 7. After the parts (one developer, in the card's branch)

1. Merge base, all tests, `make lint`, `make app`.
2. Docs in the same commit: `docs/factory.md`, `docs/memory.md`, `docs/agents.md` (`quiet`), `docs/shortcuts.md`, `design/design-language.md` (the line of the consistency post), `design/features/board/rules.md` f2, `model/factory/retros.roots2`, final texts of `plugin.json`.
3. Copy `architecture.md` (line 175 and the button name corrected), `final.html` and this file to `design/features/day-retro/`. `scripts/check-private.sh` first: the pages must hold no home path.
4. **The real run, once** (about $30 of the user's subscription) on a copy of the stores, made on the day of the run: checks 4, 7, 10, 11. `factory.day-run` with `cards` takes all cards that finished on the last full day with 10 cards or more. Until this card lands, main still starts a retro for each card, so the spend of the same cards holds the old price too. The copy is deleted after it and never gets into the repo or a screenshot. The report says that the agents already had the lessons of the old retros of that day, so they may name fewer problems.
5. Old App Store build: the day page shows plain rows.

## 8. Risks

1. **Move of #32** (1.1, 2.3): the largest risk. Two steps: `base` only moves, `council` only reroutes. An edit of a test of #32 is a finding.
2. **Open cards touch the same files:** #47 and #55 (`record.go`, `screens.go`, `pull.go`), #54 and #57 (`executor*.go`, `pull.go`), #54 (`elicit.go`, `install.go`). None touches the council, retro or memory code. Merge main into the card's branch before each part starts.
3. **`fd_…` is no card.** Code that looks up a card by the id of a session finds nothing. `base` lists the callers of `store.card(ev.Card)` and of the ref in agents; each must answer "nothing", not an error.
4. **Agreement too easy.** Code asks for a fact and for each role that must change. Only the real run shows if the talk is real.
5. **Price** is an estimate until the real run. If it is higher: fewer than 3 cards wait for the next day. That would be a decision of the user.
6. **Disk:** 25 GB free at 23:40, 98 % full (39 GB one hour before). One heavy build at a time; check before each.

## 9. Not in this card

The discussion as a card step: backlog #2484. Labels of the session link in Cron and Repos: #2492. No new leftover from this plan.

## 10. What round 1 of Dev-3 changed

B1 → § 5, parts 4 and 5, field `Quiet` owned by `quiet`. B2 → 4.8 (arg `cards`), § 7.4. B3 → 5.4, 5.2, P9. B4 → 3.2a. B5 → § 3 "What runs where".
N1 → P7, 1.1. N2 → 2.2. N3 → 1.5. N4 → 5.2. N5 → 3.2 and the proof of part 3. N6 → 5.2, 5.3. N7 → part 7, § 5. N8 → 3.2b.

## 11. Added by the Keeper at the structure step

A paragraph "Structure (Keeper)" stands at the top of each part in § 3. The cut stays as it is; `base` grows by about 200 lines, of them about 130 moved, and `council` gets smaller by about 100. The longest chain is then about 42 %. `docs/factory.md` names both modules with the storage keys that each one owns, since `plugins/factory` has no `MODULES.md`.
