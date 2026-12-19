# Round 6 follow-up (Fable): more links, and the plan against integration.md

## 1. Links not yet in the map

| Link | Verdict | Reason | Remote executor |
|---|---|---|---|
| (a) Backlog: F sends a task to a board, the card keeps `Backlog: N` | v1 | the user's action; spec § 4.2 intake. Add: card Done closes the task, else two states | Works: no executor in it |
| (b) Wiki: profile knowledge links | v1 | wiki holds the shared knowledge (spec § 4.5) | Plan tells the session to `wiki_read`: local only. Fix: "start a step" carries the page text |
| (b) Retro "For the wiki" (only on the r5 board; not in rules.md, spec or plan) | later, as a suggestion the user accepts | memory has Undo, the wiki has none | Works: the text is in the retro result |
| (b) Agents write the wiki, as today | v1 | an ordinary tool | Local only; a remote step puts the text in its step result |
| (c) A session outside the Factory puts a card on a board | v1 with the guard | `factory.card-add` is agent-visible | Works: the caller is a participant address |
| (d) An outside session asks a card agent | v1: a thread post, recorded, wakes nobody; hub @: never | audit; no steering from outside. Card sessions are not in the hub | Works: the thread is the Factory's |
| (e) A gate decided by a graph | never | ties the Factory to the local graph engine; two caps | — |
| (e) The decider agent runs a graph in its session, answers `factory_verdict` | v1, no Factory code (not checked: may kind `review` start a run) | all inside the executor | Works |
| (e) Land gates | as today | they run at `git_land`, after the final gate | The executor's own; it reports "landed" |

## 2. Plan against integration.md

The plan changes in each, except 3.

1. **P0 · Task 4 and 5, `factory.needs` merged into `needsOrder`.** Cards reach ⌃⌘J and the status line only. The bell pin, the phone list (also a store phone) and push escalation read `agents.sessions` and get no card; the last event is in memory and is lost at an agents restart. Change: cards are entries of the one list, sent again on `agents.ready`.
2. **P1 · Task 4, 13: "Factory cards" group, card sessions left out of Needs you.** integration.md: a chip, the card is the entry, the session row reads "↑ asks". Wait for the user's answer on the chip.
3. **P1 · dock dot.** Plan: the Factory sets its own dot. integration.md says nothing; with one list a card counts on two dots. integration.md adds: an entry names its home plugin; each dot counts its own.
4. **P1 · Task 5 "Card state from sessions", Task 11a phone question.** They read `agents.sessions` (`needsYou`, `limitWait`). Change: one local-executor file behind the seam; the rules read its events.
5. **P1 · Task 5 `startCardSession`, Task 7, Task 11a `diffcache`.** The Factory makes the worktree, stores `Worktree`, runs git. Change: the card keeps `Branch`; worktree and diff belong to the executor.
6. **P1 · thread delivery.** `thread.go` calls `agents.prompt`. Change: the executor's "deliver a message". The store already matches.
7. **P1 · Task 1 `factory.card-add`.** No guard, no "brought by", no address form for an outside session.
8. **P1 · Task 6 `factory.thread-post`.** Any agent wakes a card agent; integration.md recommends no.
9. **P1 · missing tasks.** The four `factory.*` events; Send from an nvim review as "send back with N comments"; the "While you were away" bell row; a step end posts nothing; the retro transcript link.
