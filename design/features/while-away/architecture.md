# While you were away: architecture (card #21)

Arch-1, 22 Dec 2026. State: round 2, after Arch-2's challenge. Code read at 1a36cc4e6, Arch-2's points at b93b1e6fb. Live data was only read.

**Changed on 23 Dec 2026 (card #49, the user's ruling).** The Factory has no "I'm away" button, no page `morning` and no notification at the return. An absence comes only from `remote.returned`, and a fallback waits its deadline also while the user is away. The text below that names "I'm away", `factory.away`, `away/`, `NewsSet.Away` or the page `morning` is the history of card #21; `docs/agents.md` § While you were away says what works now.

## 1. Idea

The agents plugin keeps one stored list of **news rows** per workspace. Each row is one fact with a stable id. Each source has one writer. The agents plugin gives each new fact a rising number `seq`; "read" is one stored mark per workspace. The page is a pure function of the rows in memory: no log read, no git call, no write.

Three kinds of source:

1. The agents plugin's own state: sessions, graph runs, the night review. Rows are recomputed from that state, so a missed event heals at the next start.
2. The bus event `git.landed`, read from a stored cursor.
3. Another plugin's state: `factory` and `cron` send their full current list, as `agents.needs-set` does today.

## 2. Checked before the design

- `git.landed` is enough as the only source of landings. Since the first such event on the bus (19 Dec 17:16) `main` has 57 commits, all 57 have one event, none has two. 31 more events went into `feat/factory`, so A12 is a real filter. One more event is a landing into `main` of another repo of the same workspace (`roots`), so every rule here is per repo.
- The bus is on disk (30 days), and `bus.subscribe` takes `after`. So a landing that comes while the agents plugin is off is read later. The event goes out after the commit with no caller check, also for the user's own landing.
- A landing by a child session is normal: 31 of 89. The landing group must not ask for a top-level session.
- A5 needs one more cut: after "drop `feat(x):`, cut at ` — `" 16 of 57 titles are over 120 characters, the longest is 334.
- `editor-nvim.review` takes `commit^` as `base` by its pattern and resolves it with `rev-parse` (`plugins/editor-nvim/review_open.go:34`). The call itself was not run.
- An agent cannot send a `ui.event`: the method is not in `sessionMethods` (`internal/rpc/caller.go:18`). A graph's command step runs with `Agent: true` (`plugins/agents/graphs/steps.go:647`), cron and triggers too (`automation/action.go`, `Execute`). So a call with `Via: "agents"`, no `Agent` and no `Caller` comes only from the agents plugin's own code. This closes F7.
- A store build compares the `agents.changed` kind only with the string `resolved` (`CompanionModel.swift:328`, `Docs.swift:204` at 7a8856a04), so the new kind `away` is safe there.
- Both store builds hide a section with `rail: false` (`PhoneSections.swift:8` at 65724df41 and 7a8856a04), and neither reads `open` of a notification. So a new section and a new `open` target do not reach a store phone.
- `automation.Executor.withOrigin` does not pass the cron job to `agents.graph-run`. A kickoff that fails gives both a failed cron run and a stopped graph run: two rows, unless the run knows its job.
- A one-shot cron job is deleted when it fires, so its failure is in no state today.
- Cron: 0 of 153 fires in 7 days have the status `error`. The real failures are step errors of graph runs.
- `factory`'s `pass` calls `sendNeeds` also when the workspace did not load (`pull.go:603`), so an empty or short list is a real case.
- A refused landing is in state: `record.LandReviews[]` holds `last: changes`, and `agents.land-done` removes the entry when that branch lands. Of 2,774 stored sessions one holds such an entry, so the rule makes little noise.

## 3. The store (agents plugin)

New package `plugins/agents/internal/news` (pure rules and the store, tested without the app); the wiring is in `plugins/agents/newswire.go`.

```
Row { ID, Home, Rev, Group, Title, Text, At, Seq, Count, Quiet, Gone,
      Things []string, Series, Open {Kind, Ref}, Repo, Commit, Acts []Act }
Mark { Read map[home]int64, ReadAt, Floor time.Time, Next int64, LandSeq int64 }
Span { Since, Until time.Time, Workspace string }
```

Keys: `news/<ws>/<row id>`, one small write per fact, `news-mark/<ws>`, and one `news-spans` for all workspaces (§ 5). `At` is the time of the fact (the event's time, the stored end of the turn or run), never the time of the reconcile. The storage write comes first, then memory, under one writer lock per workspace. The page reads an immutable snapshot and takes no writer lock.

| Row id | Writer | `Rev` | Group |
|---|---|---|---|
| `land/<commit>` | `git.landed` handler | commit | landed |
| `session/<head of the handoff chain>` | session reconcile | turn number + result | broken or finished |
| `run/<graph + input + dir>` | run reconcile | run id + stop time | broken or finished |
| `night/<date>` | `reportNight` | date | decided |
| `card/<id>` | `factory` | `Stopped`, or the id of the newest settled request (§ 6) | broken, decided or finished |
| `cron/<job>` | `cron` | time of the failed fire | broken |

Rules of `Upsert` and `Withdraw`:

- Same id and same `Rev`: the row keeps its `seq`, also when it was withdrawn in between. This makes replays, resends, restarts and one short list safe: a read row stays read.
- Same id and a new `Rev`: the row is replaced and gets a new `seq`, so it is unread again.
- A withdrawn row stays stored with `Gone` until the 7-day sweep.
- When a home plugin stops, its rows are hidden in memory only. They return with their old `seq`. The mark is per home, so a mark pressed while the Factory is off does not read the Factory's rows unseen.
- A fact with `At` before `Floor` is refused. `Floor` is the later of the first start (A11) and now minus 7 days. Rows older than 7 days are deleted in the hourly loop.

A row is **unread** when `Seq > Mark.Read[Home]`, it is not withdrawn and its home runs.

## 4. Rules: what makes a row

Each is one pure function with a table test.

**Landing** (`landRow`). Only when `default` is true in the event. `git.landed` gets two new optional fields from `plugins/git/land.go`: `subject` (first line of the message) and `default` (`into` is the default branch of the event's `repo`). The row stores `Repo` and shows its name when it is not the workspace's own folder. So the agents plugin runs no git. Title: the card's title if the session has a card; else the subject without `type(scope):`, cut at ` — `; if it is still over 110 characters, cut at the last `; ` or `, ` before that, else at a word, with `…`. When #20 lands, its result replaces the title in this one function.

**Session** (`sessionRow`). Takes a top-level session. No row for: a child, a graph node, a gate reviewer, an aside, a card session, a session that runs or needs you.
- broken: `status: error` and not paused by the limit; or a refused landing.
- Refused landing: the turn ended and an entry of `record.LandReviews` has `Last == changes`, no `Request`, no live gate run and not `Left`. `Left` is a new field: `answerGate` sets it on `landActionLeave` (`landgate.go:2103`) and `closeLandCards` sets it; a new verdict clears it. `Answered` cannot serve: it names the tree of the request, which can differ from the tree of the verdict. Cases for the table: refused, then landed in a later turn: no row; refused in a child: no row, the parent handles it; refused, then the session asks the user: Needs you, no row; Leave: no row.
- finished: a turn with `finished` true. `Quiet` for cron, trigger and service sessions (counted, not listed).
- The user closes a failed session: withdrawn, they handled it. A session that Clubmate closed (`AutoClosed`) keeps its row.

**Graph run** (`runRow`). `graphs.Run` gets a stored `End`: `done`, `failed` or `stopped`. Every call of `a.stop` names it, so nobody parses `reason`:

| Stop | `End` |
|---|---|
| a node reported an end outcome | `done`; `failed` when the outcome is the word `fail` or `error`. The words are the graph author's, so `docs/agent-graphs.md` gets this naming rule |
| turn budget, step budget, step error, node failure, kickoff, continue failed, interrupted | `failed` |
| the user or an agent stopped it, its caller is closed | `stopped` |

`failed` is broken, `done` is finished, `stopped` gives no row. Gate runs and runs with a `Caller` session give no row: the caller handles them. `runRow.State` in `agents.sessions` also takes `End`, with the present regular expression only for old runs. Known limit: a graph that sends a failure to an alert step and ends there (`disk-cleanup`: `clean` fail → `alert`, end `done`) is "finished".

**Healed.** Rows of one `Series` (same graph, input and folder; same cron job) share an id. A later good end replaces the failure. A second failure raises `Count` ("3 times") and keeps one row.

**Fold** (`news.Fold`, at read time; A4). `Things` lists what a row covers: card, sessions, run, cron job.
- All rows of one card fold into the first group of the order; the commit moves to that row. A card row and a landing row join by card, by session or by commit (`Card.Landing.Commit`), since after a replay the landing session can be unknown.
- A landing absorbs the "finished" row of its session, its handoff chain, its top-level parent and its run. It does not absorb a failure: a session that landed one change and later stopped gives two rows, because they are two facts. This case is in the fold table.
- A failed graph run absorbs the failure of the cron job that started it.

## 5. Read and the entry

- The page's `Mark all read` button has the node id `read:<seq>:<homes>`: the highest `seq` that this drawing holds, folded and quiet rows included, and the homes that ran at the drawing. The key is the button's own shortcut, so key and click send what the user saw. The handler stores `Read[home] = max(Read[home], seq)` for these homes in one write. It works after a restart, since the plugin remembers no drawing. One mark serves the Mac and the phone.
- **Absences.** `news-spans` holds the spans in which the user was away: each `remote.returned` of 60 minutes or more (all workspaces), and each "I'm away" from on to off (its workspace). A return while "I'm away" is on also adds its span, at any length. Overlapping spans join, so a repeated event changes nothing. Spans older than 7 days go in the sweep; a mark does not touch them.
- **An away row** is an unread row with `At` inside a span. For a folded row: any unread member of the groups broken, decided or landed is inside; for a row that is only finished, its own `At`.
- The entry shows while there is an away row. Its number counts the away rows of broken + decided + landed (A1); with only finished away rows it has no number. "Returned, nothing new, a landing one hour later" gives no entry.
- The page shows the away rows first, in the order of decision 5. The other unread rows stand under one folded line "While you were here · N", which also names how many of them are broken ("· 1 broken"), so a failure that the user missed at the desk is visible. `Mark all read` reads both parts.
- The number of "waits for you" is the length of the sidebar's own Needs you group (`inboxEntries` without Open), from one shared function (A2).
- Other workspaces: `agents.activity` gets the optional `away {count}` while a workspace's entry shows. The last line of the page and the phone's Inbox use this field.

## 6. Factory

- On each change, on start and on `agents.ready`, and only for a workspace that is loaded (`store.loaded`), it sends `agents.news-set {home: "factory", entries, away: {on, since}, notes}`. It sits next to `sendNeeds` in `plugins/factory/needs.go`. Only the plugin named in `home` may call it (`Via`, no `Agent`), as with `needs-set`. The reply `{read: [{id, rev}]}` names the entries already read. The Factory sets its own `Read` under its lock, only when the card's present `Rev` is that `rev`; a card that a fallback settled again in between stays unread. That covers A7 and a call that was lost, with one mechanism. After a mark the agents plugin publishes `agents.changed` with the kind `away`, and the Factory sends again.
- Entries: broken (blocked, cap reached), settled by a fallback and not read, done without a landing (finished). Landed cards are not sent: `git.landed` already gives them. An entry carries `commit` when the card has one. `notes` has the limit lines.
- `Rev` of a broken card is a new stored `Card.Stopped`, set in `putCardLocked` when the state enters `blocked` or `capReached`. `Updated` moves on every change and would make a read card unread.
- Buttons: each entry carries its `acts {id, label, icon, caption, key}`, so the Factory keeps the rule of what a card allows. The agents page refuses an event with `Agent` or `Caller`, then calls the new hidden command `factory.away-act {card?, act}`. It accepts only `Via: "agents"` with no `Agent` and no `Caller`, and takes `moreRounds`, `byHand`, `toAnalyst`, `wontDo`, `giveBack`, `away`. `isUser` does not change.
- See the diff and Open to revert open the card page, as today.
- The sidebar: "Stuck · N", one row per board that has such cards, opens the board (A8). "Decided for you" goes. The "I'm away…" row keeps the id `morning`, which the phone needs, and gets the activity `agents:page/away` for the Mac.
- The page `morning` stays only for a store phone, drawn by the present `morningView`. On the Mac `factory.reveal {page: "morning"}` opens the new page. The away notification gets `open {section: "agents", page: "away"}`. Its text stays; it goes out when the Factory's span has a decided or landed card, as now.

## 7. Cron

`agents.news-set {home: "cron"}` with the jobs whose last fire has the status `error`. "Missed" and "skipped" are policy, not a failure. The status is in the job's `history`, so there is no new store. A one-shot job whose fire failed is not deleted: `recordLocked` saves it again, disabled, with its error, so the Cron screen shows it too. A good fire or a delete by the user withdraws the row. `withOrigin` also passes `cronJob` to `agents.graph-run` (stored on the run; accepted only from the cron plugin, as in `agents.new`).

## 8. Presence

The remote plugin stays the only one that knows presence. Its present 10 s loop (`escalateLoop`) gets a tracker:

- `lastHere` = the newest of: the Mac's last input while the screen is unlocked, now while a phone stream is open, the time the last stream closed. Stored at most once a minute.
- When a tick finds the user here and the gap from the old `lastHere` is 5 minutes or more, it publishes `remote.returned {since, until}`. The agents plugin applies the 60 minutes.
- The order is publish first, then store the new `lastHere`. A crash between the two repeats the event with the same `since`, and the spans join. The other order would lose the return: after the restart the gap would be small. A failed publish leaves `lastHere` as it was, and the next tick tries again.
- An iPad that stays open holds a stream, so the user is never away there. The pushes have the same rule today.
- Times are wall clock (`Round(0)`). One gap formula then also covers sleep, a closed lid, a restart and a Mac that was off. A rule that waits for a "left" event would miss a lid closed within 5 minutes of the last key.
- It uses `presentNow(false)` logic: the 60 s start grace must not count as a return.
- Companion access off: the loop runs anyway. Remote plugin not running: no automatic entry; "I'm away" and ⌘K still work. Silence is never read as absence.

The agents plugin subscribes to `remote.returned` with a stored cursor too, so a return during its restart is not lost.

## 9. Who owns each event

| Event | Owner | Everyone else |
|---|---|---|
| A change lands | `git.landed` → `land/…` | `agents.land-done` writes no row; the Factory sends none |
| A card's session fails or ends | `factory` | the session rule skips card sessions |
| A cron job cannot start its command | `cron` | — |
| A cron job started a run or session that failed | the run or session rule | the cron row folds into the run's row |
| The user reads | the agents mark | the Factory takes it from the reply |
| The user returns | `remote.returned` | no other plugin measures presence |
| "I'm away" goes on or off | `factory` (`away/`) | agents sees it in `news-set` |

## 10. Screens

- Mac: page id `away` in `pageID` and `pageView` (`graphwire.go`), slot `agents.view/page/away`. The entry is one item of the sessions tree under Needs you. New command `agents.away-open` for ⌘K. It accepts the user, and `Via: "factory"` with no `Agent` and no `Caller` (the mirror of `factory.away-act`); an agent is refused. Nothing calls `Focus` except the user's own act.
- iPhone and iPad: new section `agents.away` (`rail: false`), slot `agents.away.main`, same tree from the same function. New native code, all in screens that are native already: a row in `InboxPlugin.swift` under Waiting for you, from `activity.away`; one mapping that opens `factory/morning` as this section, only when the Mac lists `agents.away` (an older Mac: `factory/morning` opens as today, `ModelTests.swift:36`); `open.section` in the event result (`SectionScreen.swift`), so that a card opens from here. An older Mac sends no `activity.away`, so there is no entry.
- What a row opens: card → `factory.reveal` or its phone page; session → the session; run → the run page; night → its report session; cron → the Cron screen; landing → its card, else on the Mac `editor-nvim.review {cwd: repo, base: commit^, head: commit}` and on the phone the landing session.
- Existing nodes are enough (`header`, `list` with sections, `button`). The Designer decides the look, the day folding (A6) and the key.

## 11. Files, in build order (one branch, one landing)

Parts 1-3 only add fields and one event, so they are safe first commits. If the build must shrink, cut in this order: the cron sender (§ 7), then the refused landing (§ 4). Each cut goes to the backlog and is said in the thread, since decision 8 of the card names both.

1. `plugins/remote/presence.go`, `quiet.go`, new `returned.go`: `lastInput`, tracker, event.
2. `plugins/agents/graphs/{run,main,gate,steps,commands,resume,snapshot}.go`: `Run.End`, `Run.CronJob`; `plugins/agents/runrows.go` `endKind`; `plugins/internal/automation/action.go` `withOrigin`.
3. `plugins/git/{events,land}.go`: `subject`, `default`.
4. `plugins/agents/internal/news/`: `store.go`, `rules.go`, `fold.go`, `wire.go` (what waits for the next pass, with its lock). `plugins/agents/newswire.go`: subscriptions with cursors, reconcile from `statusChanged`, `graphsChanged`, `reportNight` and at start; forget the workspace.
5. `plugins/internal/agentsapi/agentsapi.go` (`NewsSet`, `NewsEntry`, `ChangeAway`), `pkg/cmdid`, `plugins/agents/commands.go`; `plugins/factory/{needs,store,model,morning,view_morning,view_board,reveal}.go`; `plugins/cron/{fire,main}.go`.
6. `plugins/agents/away_view.go`, `sidebar.go`, `graphwire.go`, `workspace_activity.go`, `plugin.json`.
7. Companion: `InboxPlugin.swift`, `SectionScreen.swift`, `Navigation.swift`, the activity model in CompanionKit.
8. Docs of check 13, plus `docs/remote.md` (event, compatibility), `docs/cron.md`, `docs/agent-graphs.md`, `docs/triggers.md`.

## 12. Proof of each check

| Check | Proof |
|---|---|
| 1 | A test feeds a copy of the real bus events and records through the store, then compares the landed rows with `git log` of each repo. The copy stays out of the repo |
| 2, 3 | Table tests of `rules.go` and `fold.go`: also landed and later failed = two rows, and the refused-landing cases of § 4 |
| 4 | Test of `Open` for each kind; looked at on the devices |
| 5 | Tracker test with a fake clock: 59 and 60 min, an open phone, a sleep gap, a restart, a crash between publish and store; "returned, nothing new, a landing one hour later" = no entry; no `Focus` call |
| 6 | Mark with the drawing's `seq` while a new row arrives; restart of the plugin and the core. A mark while the Factory is off leaves its rows unread. A card settled again before the reply stays unread |
| 7 | Stop the agents plugin, publish `git.landed`, start it: one row. Restart twice: still one. A short list, then the full list: read cards stay read |
| 8 | Each act from the page works; the same command as an agent, through a graph step and through cron is refused |
| 9 | Start with the Factory disabled |
| 10 | A test storage that fails on any write during a render; time at 115 landings and 150 sessions next to a graph page |
| 11 | `make store-contract` with new `activity.away` and `agents.changed` kind fixtures; new phone with a Mac that has no `agents.away`: `factory/morning` still opens |
| 12 | Title rule on the subjects of 7 days |
| 13, 14 | `ui-check` child; the design gate |

## 13. Left out, and why

- **An event log with no reconcile.** A crash between the state and the log loses or doubles a row. Stable ids with `Rev` do not.
- **Deriving landings from the outcomes journal.** It is a file read, it has no title, and only agent landings are in it.
- **A read flag per row.** One mark does the same with one write, and "shown at the press" is exact.
- **Letting `isUser` accept `Via: "agents"`.** It would open every user-only Factory command to one more path; one narrow command is enough.
- **Broken triggers.** The card names graphs and cron. A trigger's failure needs the same few lines later; I add it to the backlog when the card lands.

## 14. Not proved

- That a `list` item with another plugin's activity (`agents:page/away` in the Factory's sidebar) opens on the Mac. A notification does open that way. If it does not, the row's event calls `agents.away-open` from the Factory, which refuses an event with `Agent` or `Caller` first.
- A core that dies between the commit and the publish of `git.landed` loses that one row. The commit itself is safe. I accept this.
- A pull request that is merged on GitHub sends no `git.landed`, so it is not on the page. The user's repo lands through `git_land` only.

## 15. Notes of Arch-2

Agreed after two rounds in the thread of card #21 (22 Dec 2026). I checked the design against main 8b86ddcb5, the live bus (`bus.db`) and the plugin stores, read only. Nothing was built or run.

What the challenge changed: absence spans in place of `Offered` (§ 5); the same `Rev` keeps its `seq` through a withdraw (§ 3); the read reply names `id + rev` (§ 6); `Repo` on a landing (§ 4); the phone mapping only when the Mac lists `agents.away` (§ 10); no new cron store (§ 7); the mark per home (§ 3, § 5); publish before store in the presence tracker (§ 8).

For the Developer:

- `Mark.Next` and a row are two writes. At load take the larger of the stored `Next` and the highest stored `Seq` + 1, so a crash between the two cannot give one `seq` to two rows.
- At the first start the cursors of `git.landed` and `remote.returned` start at the head of the bus. `Floor` refuses older facts anyway, but a replay of 30 days is wasted work.
- The code was read at 1a36cc4e6. 8b86ddcb5 (the Team page) changed the Factory's views and gave list items the field `grid`: read `view_board.go` again before the sidebar change.
- A card row that was hidden while the Factory was off returns unread, also when its landing row is read. This is correct: "a fallback decided it" is new for the user.
- The user-only check of the page's events is `ev.Agent || ev.Caller != ""`, as in `plugins/factory/screens.go:770`. The agents plugin uses the weaker `a.session(ev.Caller) != nil` in other places (`graphwire.go:301`); do not copy that one here.

For the Designer: the number at the entry counts only what changed while the user was away (this changes decision 1 and A1 of the card on the picture); the folded line "While you were here · N · 1 broken"; a page that has only that line; a session that landed and later failed has two rows; a landing of another repo shows the repo's name; the empty page (A13).

For the accept step, not proved:

- All live numbers come from one Mac and one workspace. All 90 `git.landed` events there have a session, so the user's own landing (no session) is proved only by a test. The same holds for a repo whose default branch is not `main` and for a Mac with no remote plugin.
- § 14, first item: no list item with another plugin's activity exists in the code today. The fallback through `agents.away-open` is written, not run.
- The refused-landing rule stands on one live case of 2,774 sessions. It is the second cut if the build must shrink; the cron sender is the first.

## 16. Changed by the plan (Dev-2, 22 Dec 2026, code at a5d40d486)

Where this section and an earlier one differ, this one is valid. The reasons are in the thread of card #21.

- **Time of a session row** (§ 3): new stored field `record.LastEnd {turn, status, finished, stopped, at}`. Only the live path `notifier.turn` writes it. The replay of owed turns at the start (`main.go`, `s.owe`) does not.
- **Reconcile of sessions** (§ 11): the hook is `notifier.persist`, after a successful write, not `statusChanged`. `persist` is the only place that stores a session record at run time, so it also sees a refused landing, Leave and a delete. It puts the session id into a set; one worker computes the row of that one session. The full pass runs at the start and each hour.
- **Night review** (§ 3, § 4): one app-wide row `night/<date>`, kept under the key `app` with its own mark. It stands in "Decided without you" of every workspace and one mark reads it everywhere. The trailer `Clubmate-Self-Workspace` cannot place it: it names the workspace of the night session, which is always Home. "Other workspaces" and their numbers do not count it.
- **Mark all read** (§ 5): the node id is `read:<seq>:<homes>:<app seq>`.
- **No row limit**: "Also finished" and "While you were here" fold by day, as the landings do. Broken rows stand first and never fold into a day.
- **User check** (§ 6, § 15): the page's events are refused when `ev.Agent`, `ev.Caller != ""`, or `ev.Via` is not empty, `core` or `remote`.
- **`factory.away-act`** (§ 6) also takes `rev`. It is refused when the card's present `Rev` differs, so a late click never acts on a newer stop.
- **Factory sidebar** (§ 6, § 14): "I'm away…" keeps the Factory's own page `morning`. On the Mac that page is one line with a button that calls `agents.away-open`. No list row carries another plugin's activity.
- **⌘K** (§ 10): the live words travel in `Activity.Word` of `agents:page/away`. No new contract field.

### Conditions agreed with Dev-3 before the code

- **C1, the night row on the phone.** The plugin decides once. A workspace with away rows of its own: `activity.away` has the same words as its entry on the Mac, the night row included. When only the night row is left and no workspace has away rows of its own, `activity.away` stands only at the workspace that `nightHome` gives, so the Inbox has one row. "Other workspaces" never counts the night row.
- **C2, a session that will continue by itself.** `LastEnd.continues` is a copy of `Turn.Continues`; there is no look at timers. At the plugin start a record in `error` with `continues` and no stored `LimitWait` or `AuthWait` stores `continues: false`; `at` stays. The same happens when a limit wait ends with no continue (the user cancels it, its job cannot be made). One pure rule (`news.SessionRow`) serves the start, the worker and the hourly pass.
- **C3, a deleted session.** The deleted branch of `notifier.persist` also gives the session to the worker, also when `StorageDelete` fails, so its row goes at once.
- **C4, one door into the Factory.** `Via: agents`, no `Agent`, no `Caller`, and a stamp `rev` that is not empty and is current. One table of refusals.

### Changed while the code was written

- **Series** (§ 3, § 4): each run and each session keeps its own row, with `Series` in the row. The fold hides the failures that a later good end of the same series heals, and counts the failures in a row for "3 times". With one shared id a run that starts again would take the row of an older run that the user has not read.
- **One cursor** (§ 3): `git.landed` and `remote.returned` share one subscription and one stored cursor. The cursor moves after the row is stored. An event that fails stays first in the queue and is tried again.
- **Rev of a refused landing** (§ 3): the tree that the review refused, with no turn number, so a later turn of the session does not make a read row unread.
- **`Mark.Next`** (§ 3) is not stored. The next `seq` comes from the highest stored `Seq` and the marks.
- **A session that the user closed** gives no row at all, also when it finished: the user saw it.
- **When the clients hear of news** (§ 5): the plugin publishes `agents.changed` with kind `away` only when the words of the entry changed, and always after Mark all read.
- **Source of an event** (§ 9): the worker takes `git.landed` only from `plugin:git` and `remote.returned` only from `plugin:remote`.
- **A one-shot job of Cron** (§ 7): a job with `at` or `in` that failed stays, paused, with its error, so its broken row has a job to open. A run that went well deletes the job as before.
- **Click on the Mac** (§ 10): while something broken or decided is on the page, a click picks a row, and a second click or ↩ opens it. Without such a row there is nothing to choose, so one click opens. The page has one key owner (`keys`), and the list takes the prop `pageKeys`.
- **Stuck cards in the Factory** (§ 6, A8): one row for each board that has such cards. It opens `board:<fb>?at=blocked`, the board at its Blocked column. The Factory sends that page id as `stuckPage`, so the line "1 card is still stuck" of the page opens the same place.
- **Page of the Factory on an older phone** (§ 6): `morning` stays for a store build, as one list with no groups in the id and no keys. A new phone opens `agents.away` in its place when the Mac has that section.
- **Notification** (§ 8): the one post after "I'm away" opens `{section: "agents", page: "away"}`. No store build reads `open` of a notification, so an old phone is not changed.
- **⌘K** (§ 10): a command that the user runs from ⌘K or a menu counts as the user's action on the Mac. Before this, the core sent the focus and the Mac did not move.
- **Words after card #15**: a decision that the user can still change has "Take it back" (the word of the card page), not "Give it back to me" as in the frames. At the final gate it is offered only until the commit is in main (`canTakeBack`), and the row says "waits to land" or "landing now".
- **Phone header.** The page's header is `large`, so the iPhone's navigation bar carries its title, the time range and •••; the header is not drawn a second time. The bar shows the small title until the page is pulled down when the page before it (the Inbox) has a small one. "I'm back" is a button under the title, not in •••. The phone's rows are `action` rows: a tap folds or opens, no row stays selected.
- **Words of card #44** (the user's ruling of 22 Dec, after the pictures). On screen one word names what broke or stands: "Stuck", for the group, the entry ("2 stuck, 3 decided, 5 landed"), a card's reason ("Stuck at Merge · checks failed twice"), the sidebar row of the Factory and the list of a store phone. Ids stay (`broken`, `blocked`). The phone's Inbox group is "Needs you". "Open card", "Open session" and so on have no "the", as everywhere in the app. The board's column "Blocked" is card #28.
