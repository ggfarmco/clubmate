# Card #48: standstills of the usage limit on the charts. Architecture

Status: the design, with three changes of the plan built in (P4: the reset of a card held with no session; P6: the list of stops on the phone; P9: the id of a session stop). Read against main 3d050db98 (code read, no build, no app run). The rules of § 3 were run over all 3337 session logs and 9840 turn rows of this workspace; the results are in § 3.
Scope: decisions 1-16 of the card. Three of them get a more exact rule, because the real records break the plain text (§ 3: R3, R5, R6).

## 1. Decisions

| # | Question | Decision |
|---|---|---|
| D1 | Who owns the stops | Module `measure` of `plugins/agents`: a new line type `Stop` in the day files of `turntimes.Store` (`times/*.jsonl`). One store for session stops and card stops, kept 90 days |
| D2 | What starts a session stop | A note in the session's event log, `limit_stop`, that `limitwait.go` writes when a turn ends on a subscription limit. The meter reads it, as it reads `call_ran` and `call_wait`. No parsing of "Stopped by the usage limit" for new logs |
| D3 | What ends it | The next prompt that is not a steer, `session/close`, or a new note `limit_over` (the user cancelled the continue, or no continue could be planned) |
| D4 | How card stops get there | Factory derives them from its own `log` (spells) and sends them with a hidden command `agents.stops-set`, upsert by id. Same pattern as `agents.needs-set` and `agents.news-set` |
| D5 | Card and its own session once | Every stop has a unit: the card id when the session has `rec.Card`, else the session id. The sum is the union per unit, then the sum over units |
| D6 | One number | One pure function makes `stops` of the report. The page and `agents.times` read the same `Report` |
| D7 | Old records | One pass over the logs that still exist, up to each session's cursor. A row with `limit` and no stop gives a stop with the subscription only |
| D8 | Old phone | The store builds get no `timebar` and no `cardpaths`: `pkg/sdui/older.go` sends them the `fallback` list. So the words of the list carry the wait (§ 5). A later build that knows `timebar` and not this card draws `shape: pause`; the new field `kind: "limit"` carries the new form. No new value in `shape` |
| D9 | The days | The data is `days[]`. The node is open until the Designer picks the form (§ 5, two options with their cost) |
| D10 | `map-change` | Not true: no new module, no port between modules of `plugins/agents`, no shared tool. New files go into the row `measure`. `limitwait.go` (module `turns`) writes a note through `noteLocked`, which it can do today |

Not used: a field in `Row`. An older build that rewrites a row (tokens that come late) would drop it. An older build skips a line without `v` and without `s`. (`Row.idle` in R6 is a field of `Row` all the same: when an old build drops it, others only seem to have worked longer.)
Not used: factory asked by agents during the count. The number would then depend on whether factory runs.

## 2. Data

### Notes in the session log (`turntimes` owns the kinds)

- `limit_stop {turn, at, name, reset, next}`. `turn` is the turn that ended, `at` the time of its `turn_end`. `name` is the words of the refusal ("weekly", "session", "Fable"), empty when it names none. `reset` is the true reset, without the 90 s margin; absent when unknown. `next` is the time Clubmate will continue; absent when nothing is planned (no reset known, third attempt failed).
- `limit_over {turn, why}`: `cancelled` (`cancelLimitWait`) or `unplanned` (`scheduleLimitJob` failed: `next` is cleared, the stop goes on).
- Not written for: night sessions, a turn that was cancelled or closed, refusals with "spend" or "credit" in the text (#2265).
- `turn` is in the payload, because `settleLimitWait` runs after the lock that wrote `turn_end`: a prompt can start in between. A note for a turn that already has a later prompt gets that prompt as its end.

### Reading a refusal: one function

`limits.ReadRefusal(text, at) (Refusal{Name, Reset}, bool)` in `internal/limits/refusal.go`. `parseLimitReset`, `parseLimitRetry` and the prefixes move there from `limitwait.go`; `limitReset` and the old-log reader both call it.
- Name: `^You['’]ve (?:hit|reached) your (?:(.+?) )?limit`; "usage" counts as no name; "spend" and "credit" are refused.
- Codex writes a curly apostrophe and its `turn_end` says only "Internal error": the text is in the failure notice after it. Read the notice, not `turn_end`.
- The 5-hour limit is called "session limit" in the Claude Code binary (2.1.355: "You've hit your session limit"). No such refusal is in the records.

### Stop line

`{"stop": id, "ws", "sid", "turn", "card", "agent", "name", "from", "reset", "next", "end", "why"}`; the last line of an id wins.
- Session stop: id `<session>@<turn>` (a meter after a restart does not know the seq of `turn_end`, and a turn is refused once, at its end), `sid` the session, `card` from `rec.Card`. The key is `sid`, not `s`: an older build reads a line with `s` as a cursor.
- Card stop: id `<card>@<from, unix ms>`, no `sid`.
- The line goes to the day file of `from`, so `Prune` drops it after 90 days.
- `Store.Append(rows, stops, mark)` writes the stops before the rows, since the rows carry the cursor. A crash between the two reads the same log lines again and writes the same ids.
- `OpenStore` keeps the open stop of each session (`Store.OpenStop(session)`), so a restart during the wait loses nothing.
- `LastRow` picks the row by `Seq`, not by `Off` (`rowHead` gets `Seq`). This is the second half of #2254; without it an old rewritten row can get the wait. The first half of #2254 stays open.

### Order, cache, upgrade

- The keeper is one goroutine, so the pass over old logs and a meter never run at the same time; only their order varies.
- The meter keeps no open stop of its own: at a prompt, a close and a `limit_over` the keeper asks `Store.OpenStop(session)`. The pass reads a log up to the place its live meter has read, or up to the stored cursor when there is no meter. So an upgrade during a wait closes the stop in each order: pass, then prompt: the meter finds the open stop; prompt, then pass: the pass reads both. (The stored cursor alone is not enough: it stays before a prompt whose turn is still open.)
- `save` and `stops-set` raise `gens` of the session and of the workspace when rows **or** stops were written. Today `save` does it for rows only.
- While the report has an open stop, it is made again each minute through `timesReport.again` (a live turn: 5 s, as now), only while it is shown. The command counts at the call.
- R3 reads turns of all workspaces. A turn elsewhere does not raise `gens` here: the report follows within `timesFresh` (5 min).

### Card stops

- `spell` gets `limit {runtime, name, reset}` (omitempty) for the state `waitsForLimit`. When only the reset changes, `nextLog` updates the last spell in place.
- `agentsapi.LimitWait` gets `reset` and `name`; the executor passes them in `ExecEvent`. A card held with no session (`holdForLimit`) takes the limit that the executor keeps for the runtime (`execlimitof/<runtime>`, beside the time of `execlimit/<runtime>`), not `LimitBack`, which has the 90 s margin in it. Unknown: no `reset`, and R7 takes one from a member that overlaps.
- `rules_limitstops.go` (pure): spells of all cards of the boards that run on this Mac -> list of the last 90 days, at most 500. Sent at start and when the list changed; a failed send is repeated on the next pass (as `sendNeeds`).
- `agents.stops-set {stops}`: only the factory plugin may call it (`cmd.Via`, `cmd.Agent`, as `needsSetCommand`). It checks every entry first, then the keeper stores them and the command answers after the write, within `timesWait` (8 s); later than that it fails and factory sends again. Upsert only: a short list after a start (a board that did not load) removes nothing.
- A gate whose fallback waits for the limit (`request.WaitsForLimit`) is not a stop: the card waits for the user there, and its log says so. `stood/<ws>/<card>` stays as it is.
- `boardwire.Spell` gets the same optional `limit`, so a team viewer sees the name.

## 3. Rules (pure, `internal/turntimes/rules_stops.go` and `rules_stops_report.go`; the name puts them under archlint `pure`)

R1. **From** the end of the refused turn.

R2. **To**, in this order:
1. Cancelled: the time of the cancel, at most the reset.
2. Continued: the prompt.
3. Still pending (the live session has `LimitWait.pausing()`, or factory confirmed the open card since this start): now, `open: true`.
4. Not continued: the earlier of close and reset. A deleted session: the time of the deletion counts as close.
5. Nothing known: `unknownEnd`, "end not recorded", not in any sum.

R3. **The limit let work through** (more exact than decision 1). For a session stop with no `next` (nobody was going to continue it), the end is also not later than the start of the first real turn after it that the same limit would have refused.
- Real: not refused, and the model wrote something (`tokens.out` > 0; with no token data: 10 s or longer).
- Same subscription, in any workspace: the limit is of the account. R5 and R6 read one workspace.
- Which turns the limit would refuse: name empty, "weekly" or "session": every model. Any other name is a model family: the first word of `Row.Model`, case-blind ("Fable" = "Fable 5.2"). A name that no turn matches never ends by R3.
- Card stops are out of R3: factory always continues a held card and records the end itself.

Why: on 14 Nov a child session was refused at 16:12 and left; its parent worked on 46 s later, so the limit was gone. By the plain text that session "stands" until 16 Nov 11:00 and turns a full stop of 33 h into a partial one of 42 h 50 min. A stop with `next` is not touched: that session really waits for our plan.

R4. **One stop in the list**: same subscription, same name, overlap or a gap of at most 1 min (a continue that is refused again at once). A stop with no name joins an overlapping stop of its subscription. Clock = union of the members. Under 1 min: not in the list, not drawn, not in the sums.

R5. **All stood**: other agents of the workspace worked less than 1 min on the clock inside the stop, all agents, filter or not. Zero is not usable: on 30 Nov the sessions woke 0.3 s apart, and the stop would be "partial".

R6. **Work** is the union of the turns, without:
- a refused turn in which the model wrote nothing (it ran under a minute). A refused turn that worked before the refusal is work until the refusal: on 15 Nov such a turn ran 1 h 47 min;
- the time a turn waited for the user or for a child. The meter stores these spans of 1 min and more as `Row.idle` (`divide` already has them). Real case: a turn stood 5 h 02 min on a question to the user in the night of 23 Nov. Old rows have no `idle` and count in full.

R7. **Before and after the reset**: each member has its own reset. A moment is "after" only when every member that stands then is past its reset; else it is "before". So a continue that is refused again at once, with a later reset, is "before". A member with no reset takes the latest reset of the members that overlap it; when no member has one, there are no parts. The parts add up to the clock.

R8. **Period and filter**: cut at the edges of the period. The filter works on the turn that was refused (agent, model); a card stop has no model and leaves with a model filter. Days are local days.

### The rules over all real records (simulation, 23 Dec)

| Stop | Clock | Sum | Units | Others worked | Before / after reset |
|---|---|---|---|---|---|
| 12 Nov, Fable, 33 s | not drawn | | 3 | | |
| 14 Nov 16:12, weekly, 50 s | not drawn | | 2 | | |
| 15 Nov 01:44 - 16 Nov 11:02, weekly | 33 h 18 min | 66 h 36 min | 2 | none: all stood | 33 h 16 min / 2 min 33 s |
| 19 Nov 14:29 - 23 Nov 11:01, Fable | 92 h 32 min | 277 h 19 min | 3 | 12 h 32 min: partial | 92 h 30 min / 1 min 31 s |
| 23 Nov 10:32 - 11:00, weekly | 28 min | 28 min | 1 | 9 s: all stood | 28 min / 0 |
| 30 Nov 03:43 - 11:01, weekly | 7 h 18 min | 34 h 47 min | 6 | 0.3 s: all stood | 7 h 17 min / 1 min 32 s |
| 21-22 Dec, Codex, 4 cards moved to the fallback | not drawn (0.1-0.4 s) | | | | |

Checks 1, 2 and 7 of the card hold in the simulation. R3 over the turns of all workspaces gives the same ends as over one. No chain with two resets is in the records, so R7 needs a table test. The card says 12 h 33 min for the work beside the Fable stop, the simulation 12 h 32 min: the refused instant turns are out.

## 4. Report and command

`Report.Stops` -> `agents.times` field `stops` (workspace and one session); `limit` keeps its meaning.

`{clock, sum, before, after, others, knownSince, list: [{from, to, open, unknownEnd, agent, name, reset, clock, sum, before, after, others, all, members: [{session?, card?, from, to}]}], days: [{day, work, stopped, workSpans, stopSpans}]}`. Times in ms; spans are shares 0..1 of the day, joined when under 0.1 % apart. `days` is not in the reply of the command, only in the page.
A hidden session (an aside) keeps its time and loses its id for another agent, as `withoutHidden` does.
Cards: numbers and titles come from factory with the stop (`number`, `title` in `agents.stops-set`), so the list needs no second call.

**Old records.** The marker file `times/stops` is absent: read each session log that exists from 0 to its cursor (the meter owns the rest), only the needed kinds, with the progress line "Reading older sessions". Then write the marker with `knownSince` = 30 days before the pass. A stop of the pass and one of the meter have the same id. A row with `limit` and no stop of that session and turn: from `to`, length `limit`, subscription only; made in the report, not stored.
No stop in the period: "No stops by a usage limit in the last 30 days"; when `knownSince` is inside the period: "… since 24 Nov".

## 5. Views (data for the Designer; the form is his)

- **Workspace, 7 and 30 days.** With stops: the days, a total line, the list. A press on a stop opens its members (`State.Open["stop/<id>"]`); a member opens the session (as `longest` does, plain text when it was deleted) or the card (`revealCard`). Without stops: one line. On the phone the list of stops is inside the node of the days, on the Mac it is a table: a store phone gets the words of the node, and a separate table would show the same stops twice.
- **Session.** `segments` of the `timebar`: turns and limit stops in order, other pauses left out; one more row "Waited for the limit" (7 parts + 1 = 8, the maximum of the node). Only when the session had a stop and no single turn is picked. The note "Usage limit: …" goes.
- **Card.** `barRows`: own row "Waited for the limit" with subscription, name and the parts before and after the reset; "Other pauses" = queue + Stuck. `barSegments` and `pathCard` set `kind: "limit"`; `addSegment` compares shape and kind.
- **Journal.** Same segment, a key in the legend, the tooltip has time and subscription.
- **A limit spell under 1 min counts as work of the next state** (`recordedParts`). `minutesBetween` cuts to whole minutes, so a 1.4 s stop over a minute edge would show "1 min" on a card that went to its fallback (check 5).

**The days: two options for the Designer.**
- A. A new node `timedays`: per day both tracks (work, stop) and their hours. Cost: a Go node with a `fallback`, a place in `typesAfterStore`, a view on Mac and Companion, a fixture. Meets decision 8 in full.
- B. `timebar` with one track of segments over the period, rows "Worked" and "Waited for the limit". Almost free. It has no hours per day, and one track cannot show work and a stop at the same time, so decision 8 is met only in part: a partial stop (19-23 Nov) needs words.
Default if the Designer says nothing: A.

**Store phone (1.0, 1.1): what the lists say.**
- Card and session: the `timebar` row as a list row, "7 h 18 min waited for the limit", with subscription, name and the parts in its detail (`barItems` does this from the row).
- Journal: one card gets the same row through `summary`; with several cards the line of a card that waited gets "7 h 18 min waited for the limit" in the text `storeItems` prints. Today nothing in that list names the limit: new work.
- Workspace: the total and one row per stop.

**For the Designer.** Every automatic continue comes 90 s after the reset, so "after the reset" is about 1.5 min on each good stop: plain text, no accent, under 5 min. "session" is Claude's word for the 5-hour limit and reads wrongly beside agent sessions; the data keeps the word, the label is his.

**Clients.** New optional `kind` in a time segment, a time row and a legend key; `SDUITimeShape` gets no new case from the wire. Fixture for `make store-contract`: the lists above.

## 6. Files

| Area | Files |
|---|---|
| Agents, measure | `internal/turntimes/stops.go` (new: `Stop`, reading the notes), `rules_stops.go`, `rules_stops_report.go` (new), `meter.go` (`Take`, `usedKinds` + `session/close`, `prompt`), `settle.go` (`divide` -> `idle`), `store.go`, `row.go`, `report.go`; `internal/limits/refusal.go` (new); `times_keeper.go` (`save`, `meter`, `compute`, the pass), `times_stops.go` (new: `stops-set`, pending), `times_command.go`, `times_view.go`; `MODULES.md` (new file in the row) |
| Agents, turns | `limitwait.go` (`planLimitWait`, `settleLimitWait`, `cancelLimitWait`, `scheduleLimitJob`; `limitWait` gets `Reset`, `Name`) |
| Contracts | `plugins/internal/agentsapi`, `pkg/cmdid`, `pkg/boardwire/records.go`, `pkg/sdui/timebar.go`, `pkg/sdui/cardpaths.go` (`storeItems`), with option A `pkg/sdui/timedays.go` (new) and `older.go` |
| Factory | `spells.go`, `pull.go` (`limit`, `holdForLimit`), `executor.go`, `executor_local.go` (`limitEvents`), `council_run.go` (`execLimit`), `cardtime.go`, `view_times.go`, `view_history.go`, `rules_limitstops.go` (new), `publish.go`, `viewer_lens.go` |
| Clients | `SDUITimes.swift`, Mac `TimebarNodeView.swift`, `PathHistoryView.swift`, Companion `TimeNodes.swift`, `PathHistory.swift`, with option A a view for `timedays` on each |
| Docs | `docs/agents.md` § Time and tokens, `docs/factory.md` § Time, § Journal, `docs/sdui-protocol.md`, `docs/remote.md` § Compatibility, `plugin.json` of agents (`agents.times`, `agents.stops-set` hidden) |

About 2000 lines: one part. #42 changes `timebar.go` and `SDUITimes.swift`, #23 the words in `view_times.go` and `view_history.go`: merge main before the views.

## 7. How to prove it

- Checks 1, 2, 7: a scratch Go test on `records` with `Clock.Now` = 1 Dec 2026 gives the table of § 3; again with the logs taken away: "Claude" in place of "Fable". For the pictures, build the stop lines from the copy, move them by whole days to today and seed the test app; the private folder stays out of the repo.
- Check 8: stop, restart the plugin and the core during the wait, continue: one stop, same numbers. Again with a kill between the write of the stops and of the rows.
- Check 9: the page and `agents.times` for 7 and 30 days with and without a filter.
- Check 5: a card with a fallback, the refusal 1 s before a full minute. The move runs in the same `onEvent` that takes `execLimit` (it ends with `pass`); the 4 real ones took 0.05-1.4 s. A Stop that fails for over a minute is a real wait and shows.
- Upgrade during a wait: old build refuses, new build starts, the session continues before and after the pass: one closed stop in both.
- Old build -> new -> old -> new on one `times` folder: rows, cursors and stops stay. The cursor of the old build passes the notes, so a stop from its time comes back only from `Row.limit`: no name, no reset, and not at all when nobody continued it. Accepted.
- Checks 3, 4, 6, 10, 11 as the card says.

Not proven by code reading: a real 5-hour refusal; the look of the days; how long the pass takes in Go (a Python scan of all logs took 3 s).
