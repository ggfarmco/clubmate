# Card #58: one team retro a day, and a night cleanup of all lessons. Architecture

## What the build changed

`plan.md` § 1 holds what the plan changed (P1 to P9). After the plan:

1. **Tool of a seat:** `factory_council_answer`, not `factory_discuss`: card #47 landed first with `factory.discuss` (the user talks at a gate). `factory_discuss` below means this tool.
2. **Title:** "Daily retro · Dec 24", and the source of a lesson reads "from the daily retro" (design post of 23 Dec).
3. **Half of the seats** (§ 3, limits): in the talk only the seats that answered alone count, since the others can never answer there.
4. **History that no point names:** when the session of the list fails twice, each card with such history is one more problem that is not discussed.
5. **A day that the user starts** does not take the place of the night.
6. **Rows without focus:** the list prop `keyCursor` of the card page (cards #57 and #54), with the cursor in `focus`, not a prop of its own.

Status: design of Arch-1, version 2, after the challenge of Arch-2 (what changed: § 12). Read against main 15574f12b (code read, no build, no app run). Numbers come from a read-only copy of this Mac's stores of 23 Dec, 21:43; the copy is deleted.
Ruling of the user (23 Dec): the retro is built on the council of #32, the discussion is a shared part. "Council" below is that of #32.

## 1. Decisions

| # | Question | Decision |
|---|---|---|
| D1 | Extend the council or take a part out | Take the shared part out into `plugins/factory/internal/council`: the seat, its rules, the rounds, the runner. The card council becomes its first user, the day its second. A card is not used as a carrier: about 35 readers of `Card` would see a card that is none |
| D2 | Where the day lives | Module `plugins/factory/internal/dayretro`: record `day/<ws>/<id>`, stages, signals, lessons, cleanup, undo. `package main` only wires |
| D3 | Who speaks | A new session for each agent, with a digest that code makes. Not the old card sessions (§ 7) |
| D4 | How sessions of a day look to the agents plugin | As sessions of a card ref `{id: "fd_…", board, title: "Retro 24 Dec"}`. This gives with no new code: no notification, a group of closed sessions, the spend rows, `runs-here`. `StepStart.Handoff` is off |
| D5 | Silence | New field `quiet` in `agentsapi.Card`. The agents plugin already has the three places, all for `Night`: `agent.go:329` refuses a permission request, `elicit.go:136` declines a question, `needsYou` in `sidebar.go`. `quiet` joins them there, plus a list of denied tools like `gateReviewerDenied`. `Night` itself does not fit: it also turns off the wait for a limit (`limitwait.go:189`), which check 12 needs |
| D6 | Rounds | All asked seats answer at the same time and see the round before. At most 3 rounds. Code counts agreement; no model judges it |
| D7 | Who writes a lesson | The proposal holds the exact lesson text for each role. When it is agreed, code writes that text. No paid session between the agreement and the memory |
| D8 | A lesson for a role | A copy for each agent of the role. The cleanup shows and edits the copies as one row (§ 5) |
| D9 | Cleanup | One session that sees all roles, gives a plan in several calls; code checks the whole plan and applies it in one transaction |
| D10 | Undo | The images before and after are stored before the change. Undo compares each note with its image after and leaves a changed one alone |
| D11 | `map-change` | True: two new module packages in `plugins/factory`. It needs the user's yes (docs/code-structure.md § Map changes). `plugins/factory` has no `MODULES.md`; this card does not add one, since archlint would then ask for a row for each of about 170 files |

## 2. The shared part: `internal/council`

It knows seats, topics, rounds and texts. It does not know cards, days, retros or lessons (check 15).

```go
type Council struct {            // embedded in the card's `council`: the same JSON keys as now
	ID string; Seats []Seat; Opened time.Time; Deadline *time.Time; Closed, Over bool
	Talk *Talk `json:"talk,omitempty"` // nil: a council of #32, one hidden answer
}
type Talk struct {
	Phase string                 // alone | topics | together | done
	Round, Rounds int
	Topics []Topic
	Facts []string               // what an answer may name as its fact; the caller gives it
	Roles []string               // which roles an act may name; the caller gives it
	MostText int                 // the longest act text; the caller gives it
}
type Topic struct { ID, Title, Text string; Points, Refs []string; State string // open | agreed | split | listed
	Proposals []Proposal; Agreed []string; Chosen int }
type Proposal struct { N int; Seat string; Round int; Text string; Acts []Act }
type Act struct { Role, Text string }   // what a role does differently; the caller decides what it does with it
type Say struct { Round int; Seat, Topic, To, Stand string; Proposal int; Text, Fact string; At time.Time }

type Owner interface {
	Edit(ctx context.Context, ref string, fn func(*Council) error) error // storage port, see below
	Start(ctx context.Context, ref string, s Seat) error     // starts or wakes the seat's session with its prompt
	Remind(ctx context.Context, ref string, s Seat, why string) error
	Free(ref string, s Seat) (ok bool, back *time.Time)      // may this seat work now
}
```

- **`Owner.Edit` is a storage port** and not the general `Edit(func)` that docs/code-structure.md refuses: the council's data belongs to the module and only lies inside the record of its owner (a card, a day). Only the module calls it. `package main` writes no field of a seat; it calls named operations: `Take` (claim, agent, run), `Hold` (waits for a place or a limit, missing), `Answer` (word, why), `Skip`, `Started`, `NotStarted`. They replace the writes of today in `takeSeat`, `holdSeat`, `opinionCommand`, `councilSkipCommand`, `startSeat`.
- **`Talk` has one user today.** It is accepted against the rule "an abstraction with one user", because the user asked for a shared discussion (ruling of 23 Dec; the card step is backlog #2484). The wait rule has a value per caller for the same reason.
- **What moves from #32:** the type `seat` with its JSON keys, `again`, `crash`, `miss`, `open`, `limitedAt`, `lateAt`, the reminder and "go on" counts, and the frame of `launchSeat`, `seatNotStarted`, `runSeat`, `nudgeSeat`, `seatEvent`. What stays in `package main`: `Kind`, `Step`, `Rule`, `Request`, `Outcome`, `Posted`, the vote, the choice of an agent with a free place (`takeSeats`), the prompt of an expert, all views. The tests of #32 stay as they are; a change of one of them is a finding.
- **Limit wait** is one rule with parameters `{After, Cap, Need}`. Council: 1 h, no cap, 1 answer (votes: 0), as now. Day: § 3.
- **Alone:** each seat gives points `{title, text, refs, proposal?}` or says that it has none, with a reason. The proposal is optional; code puts it on the topic that holds the point, so round 1 already has something to discuss. Who merges the points does not see the proposals. The texts are hidden from every agent until the phase ends.
- **Topics** come from the caller, by `SetTopics`. The shared part does not merge.
- **Together.** Round 1 asks all seats. Each answers with a list of says and may propose. Stands: `agree` (a proposal number, a text and a fact), `object` (a text and a fact), `pass`. A fact must be in `Facts`, else the call is refused. The same call refuses an act with a role that is not in `Roles` or a text over `MostText`. This is the guard against empty agreement; that the fact fits is shown to the user, not proved.
- **Who is asked again:** a seat with something new for it: an open topic with a proposal on which it took no stand, a reply to it (`to`), or a new proposal for its role. The others cost nothing.
- **When a topic is agreed** (pure `settleTopic`): one proposal, at least 2 seats agree (its author counts), for each role in `Acts` that has a seat which is in at least one of its seats agrees, and nobody's last stand on it is `object`. A `pass` does not block. A role in `Acts` with no answer today does not block either: its lesson is written and the page says "decided without <role>". Two such proposals: more agreements, then the newer. A new proposal is a new number: an agreement never moves to a changed text. The last round takes no new proposal, since nobody could answer it; the prompt of the round before says so. After the last round an open topic is `split` and keeps its two strongest positions. One seat alone: its own proposal counts, and the page says that only one took part.
- **Texts:** `talk/<ws>/<council>/<round>/<seat>`, written before the seat becomes `in`. A call names its round; a late one gets "this round is over".

Event of a seat's session x state (the same for both users):

| Event | `working` | `in`, between rounds | `missing` or council over |
|---|---|---|---|
| turn ended, no answer | one reminder, then `missing` | nothing | nothing |
| still for 45 s (restart) | "go on" twice, then `missing` | nothing | nothing |
| session ended or failed | one new session, then `missing` | the next round opens it again, or starts a new one when it is gone | nothing |
| limit, limit over | flag on the seat | flag, read before the next round | nothing |
| asks the user | council: as now. Day: cannot come (D5); if it does, the turn counts as one with no answer | dropped | dropped |
| the call comes twice | - | refused, "your answer is in already" | refused, "stop here" |

A new session in round 2 or 3 gets its own earlier points and answers in the prompt, so it does not depend on the lost session.

**Commands.** New agent tool `factory_discuss {council, round, points?, none?, says?}`. `factory_opinion` does not change.

## 3. The day: `internal/dayretro`

Record `day/<ws>/<id>`, one write per step: `{id, date, at, cards[], stage, runs{list, tidy}, council, topics, lessons, tidy, times{stage: from}, why}`. Stages: `alone -> list -> talk -> write -> tidy -> done`.

**When it starts** (pure `due(now, last, open, news)`, called from the pull loop's 30 s tick): local time is past 02:00 and neither a record nor the mark `daychecked/<ws>` has today's date or a later one. The first such tick decides for the whole day: it takes the cards that are done by then. When there is nothing to do, or a day is still open, it writes only the mark, and the cards that finish later go to the next night. The notes are read for this at that one tick, not every 30 s. A Mac that slept has no mark of today, so it starts once after it wakes. The first start of this build writes the mark of today, so an update in the afternoon starts nothing. `CLUBMATE_FACTORY_DAY_AT` for tests; hidden `factory.day-run` (user only) starts it now.

**Each card once.** Taken cards = the ids in all day records plus the cards with an automatic retro (`Retro.Auto`). A day takes: `done`, not won't do, no part, on a live board that runs on this Mac, finished after the first start of this build (`dayfrom/<ws>`), not taken. The record with its cards is one write, and that write is the claim. All 50 done cards of today have an automatic retro, so the first day takes none of them. Day records are never deleted (about 10 KB each); texts and undo images go after 60 days.

**The four ways to Done.** `cardDone` stops calling `startTeamRetro` and `teamRetroLater`; both go. In their place it reads the land findings once more (below). An automatic retro that an older build stored and did not start still runs. `factory.retro` stays.

**Signals** (pure rules over the threads, no model):

| Signal | From | 23 Dec |
|---|---|---|
| back move, with the notes of who sent it back | thread | 74 |
| words of the user: posts, reasons of verdicts | thread | 25 |
| findings of the land review | new `Executor.Findings(ws, runs)` over `agents.gate-verdicts` | 20 on cards of the day |
| waits over 30 min, limits, blocked | the card's log | not counted |
| cost of the agent's own steps | spend | - |

I ran the join on the real day: of 20 refused landings 14 belong to card sessions and all 14 map to their card; the other 6 are not Factory work. The main gate's 100 verdicts reach back 31 hours, so they cannot be read at 02:00. They are read and stored by card and run (`findings/<ws>/<card>`, one row per verdict) when `landRefused` comes, and once more when the card is done: a session that fixes a finding and lands again in the same turn sends no refusal. A read that failed is tried again in the pass while a refusal has no stored answer; "no verdict for this run" is an answer too (a conflict, red tests).

**Digest of an agent:** for each of its cards the title, its steps with cost, the back moves that it sent or got, the user's words and the land findings; the most expensive cards first; at most 30 000 characters, the rest one line each. Without the filter "sent or got" and without a cap the largest was 77 000 (Dev-3, 34 cards). It also gets its own notes, and may read a thread with `factory_card` or its own old session.

**Alone.** One seat for each agent that worked on a card of the day (`workedOn`). At most 6 sessions at a time. Role ids are per board, agents and their memory are per workspace: in a day a role is its id over all live boards of this Mac, and its agents are the union of `fills`.
**Where a seat runs:** in the base checkout (`Executor.OpenBase`) of the board on which the agent's cards of the day cost most; the list and the cleanup use the board with the most cards. With no base, or when it cannot be opened, that is the main checkout, as with a retro of today. The denied tools hold every edit tool and Bash as a whole: Read and search are enough here, and a list of Bash patterns does not stop `>`. The list of denied tools reaches only Claude (`agent/claude/claude.go`); a quiet Codex seat starts in the mode `read-only` that `DiscussMode` names. That `factory_discuss` works in it is not checked; the plan checks it first.
They do not take a card place of the agent: a card that waits all night at a gate would hold the retro. Up to 5 points each.

**List.** One session (`claude`, the default model) gets all points and the signals that no point names. It answers `factory_day {day, topics: [{title, cause, cards, points, signals}]}`. Code refuses it when a point is in no topic, so nothing gets lost in the merge. It gives no solution. When it fails twice, each point is its own topic. Code, not the lead, picks what is discussed: number of cards, then cost; at most 8. The rest is `listed`. No points and no signals: the day goes on to the cleanup.

**Write.** For each agreed topic one note for every agent of each role in `Acts` (`fills`), also for one that was not there. The day stores `lessons: [{key, topic, role, text, notes: {agent: note id}}]`; the key ties the copies together. The text was checked at the call (1000 characters). `makeRoom` runs first; an agent that is still full (200 notes) is left out and named in the summary, so one agent never stops the write for the others. Source `retro 24 Dec`, `new: true`, so the profile's Undo and Keep work as now; the note's source opens the day page. Note ids are a hash of day, topic and agent, op id `day:<id>:lessons`: a second run changes nothing. An act that is a check in code or a rule of the project goes to the backlog as an idea; its text carries the day and topic, and a restart looks for it before it adds.

**Limit (check 12).** A seat at its limit waits, and the agents plugin continues its session. With less than half of the seats in, the day waits with no end. With half or more in and all others at their limit: a seat whose reset is known to come later than 12 h after the start of the stage is `missing` at once; for the others the day waits until the reset plus 1 h, and with no known reset 12 h at most. The reason is "usage limit until …". So a Claude limit at 02:00 moves the whole day, and a weekly Codex limit of one agent does not hold twelve others.

## 4. Cleanup

**When:** after `write`, when the hash of all notes differs from the one after the last cleanup, or someone is over 12 000.

**Input:** all lessons by role, each with id, date, source and its copies, and the own notes of the agents. Today: 242 000 characters of lessons and 207 000 of own notes, about 160 000 tokens. With the start of a session that is 232 000 tokens, over a window of 200 000. The model is Claude `opus`: sessions of this project ran to 731 000 tokens on it. When the session does not start or ends as too long, the second try gets only the lessons (about 135 000 tokens) and leaves the own notes as they are; the summary says it. The input also shows which agent has two roles.

**Plan:** `factory_day {day, items: [{note, do, into?, to?, text?, why, proof?}], finish?}`, at most 100 items a call, each checked at that call (text up to 1000 characters, known note, known role), stored as `daytidy/<ws>/<id>/<n>`. `do`: `change`, `merge` (into another note), `move` (to a role), `remove` (`why`: duplicate of an id, out of date, not needed), `lesson` (an own note becomes a lesson), `idea` (to the backlog). A lesson with no item is kept, and the table shows it so.

**Checks at `finish`,** on the whole plan: every id was in the input; no note of the user; a duplicate's twin and a merge's target stay; "out of date" has a `proof` path that exists in the repo; the notes of the user plus the lessons of each agent are at most 12 000 characters. An agent with two roles has one limit for both lists. A refusal lists all faults with the sizes per agent. The prompt asks for 11 000, so that the notes an agent writes in the day still have room. When the user's notes alone are over the limit, the limit for lessons is 0 and the summary says it.

**Who gets a row:** a row of a role goes to every agent that fills the role now. The key of the row tells two cases apart: an agent with no id in it is new in the role and gets the copy; an agent whose id is there but whose note is gone lost it by hand, and does not get it again. A copy that the user edited has the source `you` and is the user's from then on.

**Apply:** one `memory.apply`, op id `day:<id>:tidy`. A note that changed since the input is left out, together with its merge group. Own notes that were in the input and have no room go away, as `dropReadNotes` does today. Changed notes get no `new` and no `prev`: their undo is the one of the day. `maxApplyOps` 600 -> 2000 (today's own notes alone are 263, lessons 345); this call has its own deadline of 15 s, not the 2 s of a note edit.

**When it fails:** a session that ends without `finish` gets one reminder, then one new session with the stored parts of the plan. After that the memory stays as it was, the summary says why, and the next night tries again. A plan refused 5 times counts as a failure. When the memory plugin does not answer, the stage tries again after 10 min, the pause grows to 2 h; the count and the time are in the record, so a restart does not start a fast loop.

**Undo:** `factory.tidy-undo {day, notes?}`, user only. The images `dayundo/<ws>/<id>/<agent>` `{note, before, after}` are written before the apply. For each: the note now equals `after` -> `before` comes back (a put with the same id revives a removed note, `putNote` clears `deleted`; an added one is removed); else it stays and the reply names it. `notes` limits it to some rows, so one lost lesson does not need the whole undo. Only the newest cleanup that is not undone can be undone, then the one before. A note that the user brought back is protected with no end: the day record holds its id, and code refuses an item on it. The user can still change or remove it on the profile. After an undo of the whole cleanup the cleanup is off until the user starts it (`factory.tidy-run`, user only, the button Run the cleanup on the day page); the day retro goes on. Each summary then says "cleanup is off since <date>, N agents over the limit".

## 5. Copies and not one stored lesson of a role

Notes live in the scope `agent:<id>`. The step prompt, the profile, Undo and Keep, the export and the store phone read them there. A role scope would change all of these, and the memory plugin. The cost of copies is that they can drift: so copies are tied by the stored key of their row, not by equal text. The input shows one row, a copy that drifted stands under it, and an item on the row changes all. The same note id in each scope is not simpler: `retroOpsList.apply` looks for the owner of a note by its id and takes the first agent it finds. The first cleanup has no keys yet; there equal texts are the fallback. Today no two agents share a text, so the first cleanup makes the common list. The three developers have 84 000 characters together and end with one list of 12 000. This is the biggest loss of text and the place to look at in the table (check 10).

## 6. Restart: what is stored first

| Stage | Order | After a stop in between |
|---|---|---|
| start | record with cards | nothing taken, or taken once |
| alone, talk | text, then seat `in` | the answer is asked once more only when its text was not stored |
| list | topics and stage in one write | the session is asked again |
| write | `memory.apply` by op id, then stage | same ids, same result |
| tidy | parts of the plan; undo images; `memory.apply`; stage | `memory.notes {opId}` says if it was applied; if not, images are made again from the notes of now |
| undo | `memory.apply` by op id, then the mark | same result |

Builds: the JSON of a card council keeps its keys. An older build does not read `day/`, starts its retro per card for cards that finish under it, and the new build skips these (`Retro.Auto`). An older build leaves an open day alone; the new one goes on with it.

## 7. Price of a day

Measured on 23 Dec: a new session starts at about 72 000 tokens before its work. A short new Opus session (10 calls) $0.88, Fable $1.86. Waking a cold session of 230 000 tokens $1.78 (2 cases only), a warm short turn $0.20 Opus, $0.35 Fable. A retro of today starts at 209 000 tokens, since its prompt holds 404 000 characters of notes: that is most of its $3.19.

| Estimate | 23 Dec (34 cards, 13 agents) | 22 Dec (13 cards, 9 agents) | quiet day (3 cards, 7 agents) |
|---|---|---|---|
| alone | $18 | $13 | $10 |
| list | $1.5 | $1 | $1 |
| rounds | $9 | $6 | $4 |
| cleanup | $6 first night, then $3 | $3 | $3 |
| **day** | **about $32-35** | **about $23** | **about $18** |
| now | $96.8-100 | $25.5 | about $7-9 |

The rounds are the warm case: about 26 wakes. All cache writes of this project in the last two days have the 1 h lifetime, and three waves of 6 sessions with the list between them stay under it. When the account runs over its included usage the lifetime is 5 min; then about 26 cold wakes cost $17 in place of $9, and 23 Dec costs about $40-43. The same after a long wait for a limit.
These are estimates; check 11 asks for the real price. A quiet day costs more than now, because the price follows the number of agents and not of cards. What cuts it, when the real number is too high: fewer than 3 cards wait for the next day.
Old sessions instead: 257 pairs of agent and card on 23 Dec, about $1.8 each to wake, over $400. Only one old session per agent is about $40 and knows 1 card of up to 34.

**Where it shows:** `saveSpend` also stores rows with a day's id (`spend/<ws>/fd_…`); the day page splits them by stage with `times`. The history of a board gets one line for the days; its card totals do not change.

## 8. What the screens get (for the Designer)

- Page `day:<id>` on the Mac and, as SDUI, on the phone, also a store build. The list of days is one entry in Factory. `card:fd_…` opens the same page, since the sessions list links there.
- States: each stage, waits for a limit, nothing to discuss, a cleanup only, done, cleanup taken back (fully, partly, with the notes that stayed).
- For a topic: cards, cause, the chosen decision, who agreed with which fact, who got the lesson; or both positions; or "listed". Who was missing and why. The whole discussion by round, with who answered whom. The table of the cleanup per role. The price by stage.
- Undo needs a question before it runs. No bell, no Needs you. The state "cleanup is off" with the button to start it.
- The phone page uses only nodes that store build 1977 draws; a new node needs a fallback.
- **The user must know before the final gate:** the first night takes only the cards that finish after the update, maybe none. It does the largest cleanup, with no bell (developers 84 000 -> 12 000 characters), with a plan that nobody saw: it is not the plan of check 10. The undo is there.

## 9. Parts

| Part | After | Files | Lines, about |
|---|---|---|---|
| `council` shared part, #32 on it | - | `internal/council/*`, `council.go`, `council_run.go`, `rules_council.go`, `committee.go` | 1100 (400 moved) |
| `day` | council | `internal/dayretro/*`, `carddone.go`, `retro.go`, `pull.go`, `executor*.go`, `spend_store.go`, `plugin.json`; agents: `gates.go`, `spawn.go`, `record.go`, `sidebar.go`, `agentsapi.go` | 1600 |
| `tidy` with undo | day | `internal/dayretro/tidy*.go`, `memory_client.go`; memory: `notes.go` | 900 |
| `screens` | day, tidy | `view_day*.go`, `screens.go`, `view_history.go` | 900 |

All land in the card's branch first, so main never has a time with no retro at all.
Docs with the code: `docs/factory.md` (Memory and retros, Experts and committees, The bell, Spend), `docs/memory.md`, `docs/agents.md` (`quiet`), `model/factory/retros.roots2`, `design/features/board/rules.md` (f2).

## 10. Proof for each check

| Check | Proof |
|---|---|
| 1 | the four paths to Done with the fake executor: no retro starts; `factory.retro` in the test app |
| 2, 12 | table test of `due` and of the taken cards; a run in the test app with `kill -9` of the plugin and of the core in each stage; a limit from the fake agent before and in the middle of a stage; the number of started sessions is the same as without a stop |
| 3, 5 | test app on the Mac and the phone simulator, a day with an agreed, a split and a listed topic and a missing agent |
| 4, 10, 11 | one real run on a copy of the stores in a test app: the discussion, the table of the cleanup, `spend` by stage |
| 6 | table test: acts and `fills` in, notes out |
| 7, 9 | the plan of the real run applied to the copy: sizes per agent, the text of a step prompt; a fixture with notes of the user, also over the limit |
| 8 | cleanup, one note changed by the user and one new note, plugin restart, undo; compare all notes with the state before |
| 13 | tests of #32 with no change; one council in the test app |
| 14 | in the same runs: the lists of the bell and of Needs you before and after, with a fake agent that asks and that requests a permission |
| 15 | `internal/council` imports nothing of the day or the card (archlint shows it); a test with a third owner; text in `docs/factory.md` |

The real run spends about $30 of the user's subscription. It runs once, on the finished code. A copy of the real stores is private: it stays out of the repo, of screenshots and of commits, and is deleted after the run.

## 11. Risks and what I did not check

1. Moving #32 is the riskiest code of the card. It landed today. Part `council` changes no behaviour and lands alone with the tests of #32 unchanged.
2. Models may agree too easily. Code asks for a fact and for the agreement of each role that must change. Whether the talk is real, only the run of check 4 shows.
3. `quiet` must not make a session `restricted()` (`record.go:437`): that is true for each session with denied tools and changes its setup. The plan checks the readers of `restricted()`.
4. The prices of rounds and of the cleanup are estimates from other kinds of sessions.
5. `agents_transcript` can still read another session in the phase alone, as with #32; the prompt forbids it.

## 12. What the challenge changed

Taken from Arch-2: one check per night with a stored mark; text limits at the call and `makeRoom`, so that one lesson never stops a stage; land findings stored at the refusal; consent by role, no proposal in the last round, a first proposal with a point; no wait for a reset after the cap; lessons for a new agent of a role; keys for copies; no 14-day timers; named operations in place of writes from outside; the place, the model and the cold price.
Added in the same pass: findings are read at done as well; a copy that was removed by hand does not come back; an update in the afternoon starts no day; Bash is off as a whole.

## 13. Corrections of Arch-2 at the pass (23 Dec)

Arch-2 passed version 2 with these four corrections. They win over the text above. No new round was needed.

1. **Mark at the first start (§ 3, When it starts).** The first start of this build writes the mark `daychecked/<ws>` only when the local time is past 02:00. A start before 02:00 writes no mark; else an update at 00:30 skips the night that follows.
2. **When `settleTopic` runs (§ 2).** Once for each round, when the round closes: every asked seat is `in` or `missing`. Never when one answer comes, because all seats answer at the same time and an objection of the same round would come after the agreement.
3. **Tools of a quiet session (D5, § 3 Where a seat runs).** A list of denied names is not enough for check 14: `notify_post`, `remote_push`, `agents_notify`, `agents_ask_doc`, `docs_present`, `secrets_request`, `browser_handoff` and `agents_connect_repo` reach the user, and `factory_thread_post`, `agents_new`, `agents_prompt`, `cron_add` and `triggers_add` wake other work at night. A quiet session gets the Clubmate tools from an allow list, and code makes the denied list from the manifest (all agent tools minus the allowed ones), so a tool that is added later is denied by default. Allowed: `factory_discuss`, `factory_day`, `factory_card`, `factory_cards`, `factory_thread`, `agents_transcript`, `agents_search`, `wiki_read`, `wiki_search`, `memory_search`, `backlog_get`, `backlog_list`, `factory_memory_note`. The proof of check 14 uses a fake agent that calls a denied tool of each kind.
4. **Undo of a role lesson on a profile (§ 3 Write, § 5).** "Undo and Keep work as now" means one copy: Undo on the profile of Dev-1 leaves the lesson with Dev-2 and Dev-4, and the cleanup does not give it back to Dev-1. The Designer decides what the button says, or that it acts on all copies of the key; the key makes both possible.
