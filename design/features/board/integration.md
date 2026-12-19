# Factory · how it fits Clubmate (round 6, 19 Dec 2026)

Boards: `r6/` (A separate with thin seams, B linked where you already look, C part of the automation), after one fix pass on Fable's check (`r6/fable-check.md`). Designer's reply: `r6/designer-reply.md`. Prompt: `design/board-brief/prompt-r6.md`. The Factory screen itself: `rules.md`.

## The frame

The user (19 Dec, voice): "Agents is tied to this Mac … but agents are the backend of the board, they do practically all the work. The board is an abstraction over agents, so to some degree they must overlap. How deep is unclear. Also a board could in theory be connected to remote agents."

So:
- **One executor seam.** The Factory talks to whoever runs its steps through one seam. In v1 the executor is the local agents plugin; later another Mac or a server. The seam carries: start a step (card, step, agent profile, thread, history) · deliver a message (wake or not) · asks / answer (question or permission, with a request id) · step result (next step + notes) · transcript · diff · land result · free capacity.
- **No Factory rule reads the agents plugin.** The Factory never reads a session's `needsYou`, hub channel, resource slots or worktree path; the executor reports them through the seam. The card stores a branch name, not a path.
- **Mac-only links are views of the local executor.** Each is marked *local executor only* below and degrades cleanly for a card that runs elsewhere: the card reads `runs on ‹Mac›`, the transcript and the diff come from the executor (or `transcript not available · ‹Mac› is offline`), Needs you, gates and the thread work the same.

## Rulings (19 Dec, ask-6; word for word in `r6/rulings.md`)

These are final. The "Pick" column below is marked "ruled" where a ruling set it.

- **Direction:** B, plus C's four events (`factory.card.moved`, `factory.gate.waits`, `factory.card.done`, `factory.board.changed`). Kept from the fix pass and Fable's check: one Needs you list (oldest first, the board as a label), the bell rule, the thread in the Factory's store, the executor seam, no graph fills a step, no trigger answers a gate.
- **Card sessions in Agents:** a chip on the session row (`#1407 · QA step`) and in its header, ⌘[ back to the card; no "Factory cards" group. *Local executor only.*
- **nvim review comments:** one Send: "Send back to ‹step› with N comments" (a recorded back move) or "Post to the thread". *Local executor only.*
- **Cards from automation:** only boards that allow it, but the setting "accepts cards from automation" is **on by default** (user note), with a cap per night; the card line says `brought by ‹participant› · from ‹source›`. A board owner turns it off.
- **A session outside a card @-mentions a role or an agent of the card:** yes, the mention wakes it (user: "why not?"). The post is a thread entry in the Factory's store, recorded with `from ‹session›`, never a hub channel; delivery goes through the executor. Each wake counts against the card's round cap and the agent's limits, so outside mentions cannot loop. A woken agent answers in the thread; it does not move the card or change the card's worktree outside its own step.
  - *Why not, answered:* Fable's "no" was about the hub (local, members only, 7 days) and runaway wakes; the thread store and the round cap cover both.
- **Journal:** in v1: a read-only board view (filters on stored data: agent, card, kind) of all threads, moves, verdicts and retros, it reads stored data and adds no rule and no chat surface.
- **The retro run:** v1, a step session; its transcript opens from the timeline line and from each note's source `retro #1407`.
- **Not asked, stays later:** a retro's "For the wiki" is a later suggestion the user accepts.

## Needs you has one owner (Fable P0)

Today the count, the status-line popover, ⌃⌘J, the bell's "Waiting for you" pin, the phone list and push escalation read one list of the agents plugin. The Factory decides which cards need the user (CLAUDE.md: decided once, in the Go plugin) and hands each card to that one list as an entry with no session, as run and gate entries are today. A card whose step session asks counts once: the card is the entry, the session row shows `↑ asks` under it. Pushes for a card are held, escalated and withdrawn as for sessions. A store-build phone shows such an entry as a plain row (`Answer on the Mac` when it cannot answer); no new value in a strict enum the store builds read.

## Links

v1 / later / never. "Pick" is mine after Fable's check; where the designer and Fable disagree, both are shown.

| Link | Designer | Fable | Pick | Remote card |
|---|---|---|---|---|
| Status line "N need you" counts cards and sessions | v1 | v1 (one list, see above) | v1 | works: entries come from the Factory |
| ⌃⌘J one queue, oldest first; a card opens on the Factory | v1 | v1 | v1 | works |
| Popover and bell grouped by board | v1 (lightly) | never: breaks the one ⌃⌘J order and the bell's pin | never: one list, the board as a label | works |
| Bell content | all Factory items | only what waits for you + one row "While you were away: N settled, N landed" | Fable's; a step end posts nothing | works |
| Card session in Agents (B): chip `#1407 · QA step` on the row in its worktree group, header names card, step, board; ⌘[ back to the card | v1 | v1 | v1, ruled · *local executor only* | no row on this Mac; the card reads `runs on ‹Mac›` |
| r5's "Factory cards" group in Agents | replace by the chip | never: takes a session out of its worktree | never (ruled: the chip) | — |
| Card thread | a hub channel | never as a hub channel (hub is local, members only, 7 days); the thread lives in the Factory's store, the executor delivers messages | Fable's | works |
| Board change and @-mention reach the card's agent during the run | v1 | v1, through the executor | v1 | works |
| Review in nvim from a card (worktree diff against the base) | v1, most valuable | v1 | v1 · *local executor only* | button hidden; the diff comes from the executor |
| nvim review comments | each to the thread, wakes | one Send: "Send back to ‹step› with N comments" (a recorded move) or "Post to the thread, wake nobody" | Fable's, ruled | works (the same notes in the gate sheet) |
| ⌘J on a card → its worktree's nvim | — | v1 | later (not drawn) · *local executor only* | `No worktree on this Mac` |
| A question of a card session whose worktree is on screen in Neovim | — | opens in the chat column (decision 8); a gate opens on the Factory | as Fable | works |
| Cards from automation (cron, triggers, any agent session) | later | the guard is v1: `factory_card_new` is agent-visible on day 1 | v1 guard: a board setting "accepts cards from automation", ruled: **on by default**, a board owner turns it off, with a cap; card line `brought by ‹participant› · from cron ‹job›` | works |
| Cron screen shows "filed 2 cards" | C | never (a job runs one command) | never; the board shows it | — |
| Factory events on the bus (`factory.card.moved`, `factory.gate.waits`, `factory.card.done`, `factory.board.changed`), triggers may fire on them | C, notify only | v1, names become a contract | v1, ruled | works |
| A trigger pushes "gate waits" with sound | C | never (the gate is already pushed, held, escalated) | never | — |
| A trigger answers a gate | no | never (user-only check refuses) | never | — |
| A graph fills a board step | not yet | never: ties the Factory to the local graph engine | never; the step's agent may run a graph inside its session | — |
| Land queue and land gates | as today | as today | as today: the step's session calls `git_land` | the executor lands by its rules and reports "waits to land" / "landed" |
| Backlog: F sends a task to a board; the card keeps `Backlog: N` | — | v1; the card reaching Done closes the task, else two states | v1 | works: no executor in it |
| Wiki: an agent profile's knowledge links to wiki pages | — | v1; "start a step" carries the page text (a remote step cannot `wiki_read` this Mac) | v1 | works with the text in the seam |
| Wiki: a retro suggests "For the wiki" (drawn on r5 only) | — | later, as a suggestion the user accepts (memory has Undo, the wiki has none) | later | works |
| Agents write the wiki, as today | — | v1, an ordinary tool | v1 · *local executor only* | a remote step puts the text in its step result |
| An orchestrator or any agent session outside the Factory puts a card on a board | — | v1 with the automation guard; the caller is a participant address | v1 with the guard | works |
| A session outside the Factory asks a card's agent | — | v1: a post in the card thread, recorded, wakes nobody; a hub @-mention: never | ruled: an @ in the card thread wakes the role or agent, recorded `from ‹session›`, counts against the round cap; never through the hub | works |
| A gate decided by a graph (review-loop, a gate graph) | — | never: ties the Factory to the local graph engine, two caps | never | — |
| The gate's decider agent runs a graph inside its session and gives the verdict | — | v1, no Factory code | v1 | works |
| Dock dots | — | each Needs you entry names its home plugin; each dot counts its own, so a card counts on the Factory's dot only | v1 | works |
| Phone: one Needs you list with cards and sessions | v1 | v1 on the Factory's SDUI screen; native grouped lists later (a store build) | v1 | works; transcript from the executor |

## Audit of team talk

The user (19 Dec): "It would be interesting to look into the board's chat later: how they talk, how they run retros. For audit, debugging, to understand how it works, and to see that they go in the right direction. But probably we see this in the card anyway, right?"

Mostly yes, per card: the card's timeline (thread posts and moves with who, when, why; F moves only), gate verdicts with their marks, the step sessions' transcripts, and the retro's result (a timeline line, one notification, memory notes with source `retro #1407`). Three gaps:

| Gap | Rule | When | Remote card |
|---|---|---|---|
| The retro run itself (what it read, how it reasoned) | A retro runs as an ordinary step session; the timeline line and each note's source `retro #1407` open its transcript | v1 (ruled) | transcript from the executor |
| Talk outside one card (agent ↔ agent, the Analyst asking people or agents, a gate decider's reasoning such as Fable's verdict and why) | All team talk about a card goes through its thread in the Factory's store; a card session gets no other channel to its team; a decider's verdict carries its reasoning in the thread; talk not about one card goes to the agent's own log on its profile. Nothing is lost | v1 (a data rule, no screen) | works: the store is the Factory's |
| One view over a board | "Journal": read-only, all threads, moves, verdicts and retros of a board, filtered by agent, card and kind (e.g. back moves only); reads stored data, adds no rule and no chat surface | v1 (ruled) | works; transcripts from the executor |

Never: a second chat surface for agents apart from the threads.

## The plan against this map (Fable's follow-up, `r6/fable-followup.md`)

`clubmate-notes/superpowers/plans/2026-12-19-factory-plan.md` differs here; the plan changes in each, except 2, which waits for the user:

1. **P0 · Tasks 4, 5: `factory.needs` merged into `needsOrder`.** Cards reach ⌃⌘J and the status line only; the bell pin, the phone list and push escalation read `agents.sessions` and get no card, and the last event is lost at an agents restart. Change: cards are entries of the one list, sent again on `agents.ready`.
2. **P1 · Tasks 4, 13: the "Factory cards" group, card sessions left out of Needs you.** Ruled (ask-6): a chip on the session row; the card is the entry, the session row reads `↑ asks`. The plan changes.
3. **P1 · the dock dot.** One list means a card could count on two dots: an entry names its home plugin, each dot counts its own.
4. **P1 · Task 5 "Card state from sessions", Task 11a phone question.** They read `agents.sessions` (`needsYou`, `limitWait`). Change: one local-executor file behind the seam; the Factory's rules read its events.
5. **P1 · Task 5 `startCardSession`, Task 7, Task 11a `diffcache`.** The Factory makes the worktree, stores `Worktree`, runs git. Change: the card keeps `Branch`; the worktree and the diff belong to the executor.
6. **P1 · thread delivery.** `thread.go` calls `agents.prompt`. Change: the executor's "deliver a message" (the store already matches).
7. **P1 · Task 1 `factory.card-add`.** No guard, no "brought by", no address form for an outside session. Ruled: the board setting "accepts cards from automation", on by default, with a cap.
8. **Task 6 `factory.thread-post`.** Ruled (ask-6): an @-mention from any agent wakes the mentioned card agent, so the plan's wake stays; it must go through the executor's "deliver a message" (item 6), and the woken agent may only answer in the thread outside its own step.
9. **P1 · missing tasks.** The Journal view (ruled v1); the four `factory.*` events; the nvim review Send as "send back with N comments" or "post"; the "While you were away" bell row; a step end posts nothing; the retro transcript link.

## You decided (ask-6; see Rulings)

From A, B, C after the fix pass, merged with Fable's list:

1. **Direction:** A separate, thin seams · B linked where you already look (designer's pick) · C part of the automation. Fable's pick: B's links with A's flat lists and A's thread store, plus C's four events and the automation guard. **Ruled: B + C's events.**
2. **Card sessions in Agents:** a chip in the worktree tree (recommended) · r5's "Factory cards" group. **Ruled: the chip.**
3. **Review comments from nvim:** Send offers "send back to the step" or "post, wake nobody" (recommended) · straight to the session that wrote the diff, outside the board's record. **Ruled: Send offers both.**
4. **Cards from automation:** only boards that accept it, capped, off by default (recommended) · any board, as a draft in Needs you · never. **Ruled: allowed boards only, on by default, capped.**
5. **A session outside a card @-mentions its agents:** no (recommended) · yes. **Ruled: yes, @ wakes (thread store, round cap).**
6. **Journal:** in v1 as a read-only view with filters · later, after v1 (Fable) · never (cards are enough). **Ruled: v1.**
7. **The retro run:** open its transcript from the timeline (recommended) · show only its result. **Ruled: transcript from the timeline.**
8. **Retro "For the wiki":** a suggestion you accept (recommended, later) · never. **Stays later (not asked).**

## Left to the builder

The executor seam's command names and payloads; event payloads (each with `workspace`); how a remote executor authenticates (with multiplayer, spec § 4.7).
