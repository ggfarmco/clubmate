# Card #47: "Discuss" at a gate. Architecture

## What the build changed

1. **No "I'm away" code.** Card #49 removes it, on the user's order. So `awayDue`, `TalkEnded`, the argument `confirmed` and the End confirm (frame 06) are not built. If #49 is not in main when the code starts, `handOver` keeps its line: an open talk is `Paused`, so nobody decides during it, and after the end "away" decides as it does today.
2. **`Paused` is always set during a talk,** also at a gate with no fallback. Else a changed Merge rule could add a fallback and `refit` would start a deadline in the middle of a talk. Readers that show a timer then ask for `Fallback != nil` too.
3. **Two durable marks on `Discuss`:** `Used` (the verdict carried the note) and `Over` (session stopped, unsent note posted). `dropGates` writes a verdict and keeps the request, so the marks survive each road. One function, `settleTalks`, finishes each talk that lost its gate.
4. **Name clash:** `hold` is already a type in `risk.go`. The functions are `holdTalk`, `endHold`, `releaseTalk`.
5. **`NeedEntry.Talk`,** a new field beside `Session`. `askedBy` keeps its meaning ("the session asks the card's question").
6. **No `cardRetry` change.** A failed start clears `Discuss`; the next start has a new run id.
7. **The phone dock extends the native `AgreedCard`.** The chat screen on the phone is native and has no SDUI slot. Gate, card, flow and Needs you pages stay SDUI.
8. Only a closed or deleted session ends a talk; an error or a usage limit keeps the hold. End writes `Discuss.Ending` and stops the session; `settleTalks` ends the talk when the run is over and repeats the stop until then.
9. A note that did not go with a verdict is posted as "From the discussion, not sent with the decision: ...".

Status: design of Arch-1 after challenge round 1 of Arch-2 (D4, D7, § 3 hold, § 4, § 6) and the design challenge (D9, away after a talk, `note`, one row in Needs you). Read against main a9599251d and `factory/39-card` d264dfdd2 (code read only; no build, no app run).
Build on main after #39 is in. The developer copies this file to `design/features/card-discuss/architecture.md` in the card's branch.
Scope: defaults 1-14 of the card and assumptions A-G of the Analyst, all accepted. One default is changed: default 5, the time left after a talk (§ 3, Hold and release).

## 1. Decisions

| # | Question | Decision |
|---|---|---|
| D1 | Who owns the state | Factory. The discussion is a field of the gate request. agents holds the mode of the session and a copy of what the buttons show. Factory corrects the copy, as backlog does with `reconcileTalks`. |
| D2 | Where the hold lives | The open discussion is the hold. It sets `Paused`, which `handOver` and `refit` already respect; `timersGoOn` also asks `Request.discussed()`. The time left stays in `PausedLeft`. |
| D3 | How "open" is known | Derived, not stored: `Discuss != nil && Verdict == nil`. So each road that decides or drops the request also ends the talk, with no code of its own. |
| D4 | How the session starts and is watched | The executor starts it, as each Factory session, with a `Talk` mark on the stored run record. This gives storage, resync after a restart, "ended" on close and delete, and the link that opens the session. In agents the talk is **not** a card session: it gets `discuss {card}` and no `card` arg, so `rec.Card` stays nil. |
| D5 | Who writes the result | One new agent tool, `factory_discuss_result`. Only the session of the open discussion can call it. |
| D6 | Who decides | The user's button in the chat. agents passes the press to one hidden Factory command. Factory checks all and calls the `settle` that the gate page calls. |
| D7 | Second subject of `discussInfo` | `Card` beside `Task`, exactly one set. One mode, one block list, one dock card. What differs (owner plugin, words, own tools, refused tools) is a table of two rows. |
| D8 | Old phones | A card discussion goes in a new field of the session row, never in `discussion`. |
| D9 | Decision outside the chat | The gate page, the decision flow and the chat send the same note with the verdict, and the `rev` of the note that the user saw. |

**The one new link:** the discussion mode of agents accepts Factory as a second owner. Factory sets it with `agents.discussion-set` and ends it with `agents.close`, as for each run; a button of the chat calls `factory.discussion-answer`. The user's yes covers it. No new module, no new shared tool: `map-change` is not needed.

Rejected:
- *State in agents.* The hold must be written together with the gate; two plugins cannot do that in one write.
- *A list of discussions with its own storage key.* A second truth beside the request, and each road that ends a gate would need code to close it.
- *Only `Paused`.* `timersGoOn(anyPost)` of #39 starts such a gate after any agent reply.
- *A talk as a card session (`rec.Card`) that opts out.* About 40 places in agents read `rec.Card != nil` as "session of a step"; each missed one is a wrong rule (`ofCard`, `spend.go`, `result_landing.go`). With no `rec.Card` the talk behaves as a backlog discussion, which works today.
- *Start through `agents.new` with no run.* Then Factory must watch closed, deleted and restarted sessions a second way.

## 2. Data

`plugins/factory/request.go`
```go
type Discussion struct {
	Run      string
	Agent    string    // runtime
	Model    string
	About    string
	At       time.Time
	Started  bool
	Note     string    // at most 2000 characters, no verdict in it
	Next     string    // "approve" or a step id
	Rev      int       // +1 with each note
	NoteAt   time.Time
}
```
`Request.Discuss *Discussion`, copied in `clone()`. `Request.TalkEnded time.Time`: when a talk ended with no decision and with no confirmed End; it outlives `Discuss`. The session id comes from `Run`, as for each run.
`runRecord.Talk bool` (`executor_local.go`). It must be stored on the record: late events come after the discussion is over.

## 3. Life of a discussion

**Start: `factory.discuss {card, request, agent, model, effort, about, phone}`**, hidden, user only (`isUser` or `isRelayedUser`).
1. Check all args, `userGate`, the step is on the board, not a watcher of a shared board. A request with `GivenBack` never has the button (`waitingGate` refuses it, and `dropGates` would not end its talk). A final gate taken back before the landing is a new request with no `GivenBack` (`returnToUser`), so it has the button.
2. One `mutateGate`: if `Discuss` is open, return its run (the second start opens the same session). Else write `Discuss` with a new run id and hold the timer.
3. `exec.StartStep` with `Talk`; then `Started = true`; then `OpenSession(run, phone)`.
4. A failure removes `Discuss`, releases the hold and shows the error. After a crash between 2 and 3, `settleTalks` sees an open discussion that is not started and not in the memory set of starts: it stops the session if there is one and ends the talk.

**Hold and release**, pure, `rules_discussion.go`:
- `hold(r, now)`: a running deadline becomes `PausedLeft`; `Paused = true`; `WaitsForLimit` is cleared.
- `endHold(r)`: `PausedLeft = max(PausedLeft, min(Fallback.After, talkGrace))`, `talkGrace` = 10 min. Written when the talk ends, also when an open thread question keeps the pause, so `timersGoOn` later uses it.
- `release(r, now)`: does nothing while `discussed()` or `len(WaitsOn) > 0`; else pause fields cleared, and deadline = now + `PausedLeft` only when `Fallback != nil`.

Why default 5 ("with the time left") changes: the fallback stands in for a user who is absent, and a user who just talked is present. With zero left, a closed chat at Merge would start a landing seconds after the user doubted.

**"I'm away" after a talk.** Pure `awayDue(r, away, now)` replaces the bare `away` in `handOver`:
- away was turned on after `TalkEnded` (`Away.Since`): decides at once, as today. The user said it after the talk.
- away was on before the talk ended: decides at `TalkEnded + min(Fallback.After, talkGrace)`, or at the deadline when that is earlier.
- End that the user confirmed (`confirmed` in the answer) does not set `TalkEnded`: decides at once. End with no `confirmed` while away is on (away came on after the button was drawn) is an end with the grace, never at once.

`endHold` sets `TalkEnded` on each other road: closed or deleted session, End with no confirm, failed start, a crash in the start. `waitWords` takes the time from the same function, so the page never shows a later time than the real one.

| Place | Change |
|---|---|
| `refit` | no code: it already respects `Paused` |
| `handOver` | respects `Paused` already; `awayDue` in place of `away` |
| `timersGoOn` | for a discussed request clears only the answered `WaitsOn`; the timer stays held |
| end with no decision | `Discuss = nil`, `endHold` and `release` in one `mutateGate`; an open thread question keeps the pause |
| `waitWords` | its own words before the `Paused` case; `Paused` with no `WaitsOn` gets a neutral sentence (a watcher of a shared board sees this one, with no new wire field) |

End asks for a confirm only with "I'm away" on and a fallback that can decide after the release (no open thread question).

**Result: `factory_discuss_result {note, next}`**, agent tool. Refused when the caller is not the session of the open discussion, the text is empty or over 2000 characters (the refusal gives the length), or `next` is not `approve` and not a step that `mayReturn` allows. Writes `Note, Next, Rev+1`. The description of the tool says: `note` = what to change or keep and why, no verdict in the text; `next` carries the verdict. A new result replaces the old one until the user decides. The prompt says: when the result asks for a change, propose a return.

**Decision: `factory.discussion-answer {card, request, session, way: approve|return|end, step, rev, shown, confirmed}`**, hidden. agents calls it with `RunCommandFor(ev.Caller)`. In this order it refuses, with the reason and with no change:
1. the caller is not the relayed user (a ui event of an agent session is refused before that by `isDiscussAction` in `userAction`);
2. the request is decided or gone ("The card was already approved on the gate page");
3. the session is not the session of the discussion;
4. `rev` is old: the agent wrote a new result after the user saw the buttons;
5. approve or return with no result yet: only End is there;
6. approve at a final gate and `shown` is not `endOf().mark()`, or `shown` is empty: the card shows the new words.

Then `settle` with `Notes = Note`. The note goes to the feed, to "Why it is here", to the thread tail of the next step's prompt and, for Approve at Merge, to the landing prompt. No new road for the text. 2000 characters fit the 6000 of the tail.

**Decision on the gate page or in the flow while a note exists.** Same `settle`. `factory.gate-answer` gets the optional `noteRev`. Approve there sends the stored note; Send back opens with the step and the note as an editable draft. An old `noteRev` is refused with "the note changed" and the draft stays (`Review new note`). With an open talk that has a note, a verdict with no `noteRev` (an older client) goes through without the note, and the note goes to the thread as for "not decided", so it is never lost and never sent unseen. The page's Approve action carries `rev` beside the mark of `endOf()`, so a store build sends it back as it is.

**End with no decision.** If there is a result, one thread post by the discussion session (`session:<id>`, wakes nobody): "Discussed, not decided: ...". First the post, then the clear; before the post, check that no post of this run is there. It is not a post of the user (it would count as an unread comment) and never the Summary of the step.

**What ends a talk**

| Event | How it ends | The other plugin is down |
|---|---|---|
| Button approve / return | `settle` writes the verdict | Factory down: the press fails, the chat shows it, nothing changes |
| Button End | clear and release | same |
| Session closed or deleted | `execTalk` (ended) → `settleTalks` | Factory down: `resync` at its start finds the closed run |
| Gate page, Move, Won't do, takeover by a landing | the request is decided or dropped; the talk run has no open discussion | agents down: `settleTalks` repeats Stop at each pass until the run is ended |
| Board change removes the step | the step is not on the board → end with no decision, no release (the card asks the user) | same |

A decision stops the session in the same call, after `settle`: Approve at Merge starts the landing there, a return gives the worktree to the step agent, and Bash still runs in a talk. `settleTalks` is the retry. The session stays readable in Closed, and `agents.close` keeps the worktree. A run that is already ended and that the user opens again is not stopped.

**`settleTalks`** runs in `pass()`: a pure plan in `rules_discussion.go` over open discussions, talk runs and session rows gives the list of ends, sets and stops. Copy differs (`rev`, ways) → `agents.discussion-set`.

## 4. Traps in the code

1. `asks()` (`pull.go`) makes a `requestQuestion` with a fallback for any run. For a talk, a model would then answer in the user's place. `finishedTurn` would write `CloseDone`. Filter once, in `localExecutor.emit`: a run with `Talk` gives only `execTalk` (works / waits / your turn / ended). It never gives `execEnded`: `ended()` calls `endPast` for a run that has no past record. Limit data is still stored.
2. `runOfCaller` must not return a talk run. Else `factory_step_done`, `factory_verdict` and `factory_pr_open` accept the discussion agent as the agent of the step, and its thread posts start the timers of #39. A separate `talkOfCaller` serves the result tool.
3. `engine.tellRuns` knows claims and `r.Run` only: add the talk run, or its events are lost.
4. On close, `setStatusLocked` lifts the edit block. For a card it writes `Over` instead: no edits after reopen, no buttons, "close after" may close it. A task keeps `Lifted`.
5. `flowSteps` gives a step for the session and one for the card. The steps of the session that a card entry names as its talk are left out.
6. The talk has no `rec.Card`, so it opts in where it wants a card, and only there: the chip and "Back to the card" (`sidebar.go`, `view.go`); the spend pseudo-step `discuss` (`spend.go`); the second start with the same session id (`cardRetry`); the chat pane beside the card page (the session of the card's entry goes before `shownCardSession`); the system text without open items and results (`install.go`).
6a. Needs you shows one row for a talk: the card row, which opens the chat. Do not reach that with `hidden` on the session row. A store build cannot open a card row (its id is no session, docs/remote.md), so the nested session row is its only way to the chat. The wire keeps the session row with `rowUnder`; the card row gets an additive field `talk` (the session id). The Mac list and a new phone draw no second row for that session, open it from the card row, and show the card row as selected while the chat is open. The row's words come from Go in one form.
7. `answerCardGate` calls `RunCommand` with no caller. The new call must use `RunCommandFor`.
8. Start only with claude and codex, the runtimes where the edit block works (`talkCatalog`).
9. Tools. Refused for a card, on top of `discussBlocked`: `factory_thread_post` and `agents_prompt` (each can make a step agent edit the worktree while the card stands and nobody decided), `agents_open_items` (a second item beside the card), `agents_result` (a second result). `factory_card_write`, `factory_memory_note`, `factory_step_done` need no row: they refuse a caller with no run, which trap 2 ensures. `agents_ask_doc` and the question tool stay: they are the wait of the talk's own session, which is nested under the card and not counted (`underCards`, `activityOf`).
10. Known limit, as in the backlog: Bash is not blocked. A commit made in the talk would land at Merge. The prompt forbids it; no text promises more.

## 5. What the user sees (for the Designer)

- **Gate page, card page, decision flow:** "Discuss" between Approve and the rest. During the talk: "Open discussion", how long it is open, "the timer stands", and the result when there is one. Approve and Send back stay active there.
- **Start form:** the form of backlog "Discuss first..." (about, agent, model), one component.
- **Chat, dock card above the composer**, states: no result yet (only End) / result with buttons, the proposed one first / Approve at a final gate with the words of what it does / the words changed, look again / decided elsewhere, by whom / over.
- **Return buttons:** the proposed step is a button; the other steps are in the shared `ReturnList`.
- **Needs you:** one row for the card, which opens the chat: "Claude is working · 2 min", "Claude needs a reply · 12 min", "Note ready · 12 min".
- The final words, keys and frames are in the Designer's final page and win over this section.
- **Taken-back decision, watcher of a shared board:** no button. The watcher sees "Timer paused"; that a talk is open waits for v2.
- Also look at: the chat pane beside the card page (the talk is shown there while it is open), a long result (2000 characters) on the iPhone.

## 6. Compatibility

- Session row: new field `cardDiscussion {card, number, title, rev, note, ways}`. `discussion` stays only for a task: its decoder on phones needs `task`.
- A store-build phone shows an ordinary session and can talk. Both store builds list each section under More and draw its pages from SDUI (`PhoneSections.more`, `SectionScreen`), and `open.session` in a reply opens the session. Not proved: that a row there leads to the gate page. Task 8 checks it and adds a gate page fixture to `make store-contract`. If it does not hold, the rule is: talk on the phone, decide on the Mac. The acceptance names which one is true.
- New phone with an older Mac: no field, no button.
- `agentsapi.Decision.Discuss {open, since, label, session}` and `backlogapi.Way.Returns` are additive, `omitempty`. `boardwire` does not change in v1.
- Stored backlog discussions have no `card` and read as before.

## 7. Tasks

One branch, one session, about 1500 lines without tests: no parts.

| # | Task | Files and functions |
|---|---|---|
| 1 | State and hold | factory `request.go` (`Request`, `clone`, `handOver`), `delivery.go` (`timersGoOn`), new `rules_discussion.go` (`hold`, `endHold`, `release`, `awayDue`, `discussed`, `planTalks`) |
| 2 | Talk run | `executor.go` (`StepStart.Talk`, `execTalk`), `executor_local.go` (`runRecord`, `StartStep`: `discuss` in place of `card`, `emit`), `pull.go`, `engine.go` (`tellRuns`), `intake.go`/`gate.go` (`runOfCaller`, `talkOfCaller`) |
| 3 | Commands | new `discussion.go` (`discussCommand`, `discussResultCommand`, `discussionAnswerCommand`, `endTalk`, `settleTalks`), `plugin.json`, `discussPrompt` from the sections of `deciderPrompt` in `model_participant.go` |
| 4 | Mode in agents | `discuss.go` (`discussInfo.Card/Over`, `fromBacklog` → `fromOwner`, `discussAllowed`), new `rules_discussion.go` (subject table), `commands.go` (`newCommand`), `session.go` (`setStatusLocked`), `finish.go` (`discussPolicy`), `spawn.go`, `autoclose.go`, `install.go`, `cardneeds.go` (`cardRetry`) |
| 5 | Buttons in the chat | agents `discuss_card.go` (`discussCard`, `discussNext`, `discussAct`), `decide.go` (`flowSteps`), `main.go` (session row), `backlogapi.Way` |
| 6 | Gate, card, flow, Needs you | factory `view_gate.go` (`gatePicked`, `gateKeys`), `decision.go`, `mergewords.go` (`waitWords`), `gate.go` (`gateAnswerCommand`: `noteRev`), `needs.go` (`needOf`), card page; agents `cardneeds.go`, `rules_cardshown.go`; `agentpick` form shared with `backlog/page.go` |
| 7 | Cost | agents `spend.go`; factory `spend*.go`, `view_spend.go`: pseudo-step `discuss`, as `retroStep` |
| 8 | Phone | `ClubmateProtocol` (`AgentSession.cardDiscussion`, `talk`), `CompanionKit/SessionNodes.swift` (one row), `CompanionKit/SessionScreen.swift` (`AgreedCard`), `SessionDetailView.swift`, `DecisionScreen.swift` |
| 9 | Texts | `docs/factory.md` (Gates, Needs you), `docs/agents.md` (Discussion, Needs you), `docs/shortcuts.md` if a key is added, `plugin.json`; `plugins/agents/MODULES.md`: new file in the row sidetalks |

The new functions of agents take the state they read, not `*app` or `*session` (`lint-structure` ceiling).
#22, #32, #40 and #41 change the same files: merge main before task 6.

## 8. Checks

Acceptance 1-12 of the Analyst, on the test app with a small board. Tests that stay, three at most:
- the timer does not decide while a talk is open: after a restart, after an agent's reply in the thread, after a changed Merge rule; then it goes on with the time left, 10 min at least (or the whole time of the gate when that is shorter), also with "I'm away" on when the talk ended by closing the session;
- a question of the discussion agent makes no Factory request (trap 1);
- an old `rev`, an old `shown` and an agent session are refused with no change.

`agents.close` keeps the worktree (`lifecycle.go`, `closeSession(..., false)`). No check in git or agents was found that refuses a landing while a second session is open in the worktree; the talk is stopped after `settle` in any case. Confirm it once in the build.
