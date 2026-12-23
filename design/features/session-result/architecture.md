# Session result: architecture (card #20)

Arch-1, 22 Dec 2026. State: round 2, after Arch-2's challenge (points 1–10). Arch-2 agreed on 22 Dec; his notes are in §14 and the developer's plan takes them. Line numbers are of 1a36cc4e6.

## 1. Idea

The session log is the only store. It gets the landings, the agent's words, the worktrees the session made, and facts read from git once per turn. Test outcomes stay with the git plugin, per tree, and the answer is copied into the facts. A pure function builds the result from the loaded session. The Mac, the phone and the Factory draw the same SDUI tree. There is no new database, and deletion with the session comes free.

Checked before the design:

- A transcript open already replays the whole log (`session.loadLocked`). So the result may read loaded entries, but it must add no git, disk or second log read to that path. Baseline through `cm` on agt_e2ca40781370cb61 (25 MB log): 1.74 s cold, 0.19 s warm. The longest log is 98 MB; it was not timed.
- `git show --numstat` of one landing: 0.02–0.03 s.
- For Claude, the replies of `git_land` and `git_test` in the log carry the commit and the tree. For Codex, MCP calls go through its `exec` tool, so the log text is not a dependable source. New evidence must therefore come from the git plugin.
- `git_land` refuses an agent landing with no passing receipt for the landed tree, when the repo has `.clubmate/land-test.sh` (since f7955dd6b, 19 Dec).
- A failed `git_test` tool call is not always a failed test: agt_e6481b6e137fac02 has one that the user rejected and one that a permission rule denied.
- `turnInfo.relayed` says that a turn's prompt was not the user's word (since 26 Nov, 4cc083fb0; an older log reads each prompt as the user's). A later prompt in the same turn overwrites it (`applyPrompt`), so the span rule needs its own flag, see §3.
- The recorded worktree is seldom where the work is. Of 657 top-level sessions with activity in the last 9 days, 69 landed; 63 of these are recorded in the main checkout, and 43 of the 63 made a worktree with `git_worktree_new`. 8 made one and did not land.

## 2. Records

In the session log, through `session.recordLocked`, applied in `session.apply` (`transcript.go:709`). New file `plugins/agents/result_state.go`.

| Kind | Written by | Payload |
|---|---|---|
| `landed` | `agents.land-done`, from the git plugin | `{commit, into, source, repo, sourceTree, tested, note}` |
| `work-tree` | `agents.work-tree`, from the git plugin after `git_worktree_new` by an agent session | `{path, branch, base}` |
| `result` | `agents.result` | `{changed, check[], notDone[], shots[{label, before, after}]}` |
| `result-facts` | the agents plugin after a turn | `{turn, landings[{commit, subject, files, added, removed}], branch{path, name, into, head, clean, files, added, removed}, edited, tests{outcome, note}, ui}` |

**Tests stay with the git plugin** (Arch-2's 5b). `testRun.once` stores `test-outcome/<repo, tree>` = `{outcome: passed|failed|timedOut, note, at}`, newest wins, pruned after 14 days like the receipts. It is a prefix of its own, so a failure can never count as a landing receipt. A run whose worktree changed, or that did not start, stores nothing. A failed write is logged and does not fail the run. New hidden command `git.test-state {path}` returns the outcome for the tree that is there now: `HEAD` of a clean branch worktree, the staged tree for the shared checkout, else empty. So a pass on an older tree is "not run" by construction, and it does not matter which session ran the test. There is no `test-run` record and no `agents.test-done`.

**Landing.** `landCommand` (`land.go:188`) adds `sourceTree`, `tested` and `note` to `landGateCall`; `tested` is true only when a script exists and the receipt was found.

**A landing by another session.** `landDoneCommand` records `landed` on the lander, and also on the top-level session that `builderOf` names. For a card it records it on each session of the same card with `record.HasResult` (set when a `result` event is applied): `codeRun` (`plugins/factory/landing.go:166`) gives the landing to the newest live code run, which is often not the Developer's.

**What the test covered.** A line of the script that starts with `[land-test] ` becomes the run's `note`: free text of at most 80 characters that Clubmate prints and never reads. This repo's `.clubmate/land-test.sh` prints `[land-test] 12 Go packages`, and `; Swift not covered` when `client/` changed. No note, an old run or another repo's script: only `Land tests passed`.

**Old sessions.** `applyTool` derives `landed` and `work-tree` in memory from completed `mcp__clubmate__git_land` and `git_worktree_new` calls (Claude only). `tested` is true when a `git_test` call of the same span passed before the landing. For an old session that did not land, a reply `failed on tree <hex>` counts when it is the current tree. A recorded event with the same commit or path wins. Nothing is written back.

## 3. Which turn has a result

New file `plugins/agents/result.go`, pure: `resultOf(state, rec)`. It runs once per change of the session state and the value is kept on the session; a render only reads it.

A turn **worked** when one of these is true:
- it has a `landed`;
- the agent called `agents.result` in it;
- its `result-facts` show a change of the branch (§4);
- an edit tool wrote a file whose nearest repo root is the session's own checkout. Agent memory, the scratchpad, temp folders and other worktrees do not count (agt_37882cc99cc89a90 T4 edits only a memory file, so it did not work).

For a session with `Card`, "a change of the branch" means only that the turn has its own `Commits`: the runs of a card share one worktree, and a QA build must not make a result.

**Spans** (Arch-2's rule). A new span starts at the first turn after a landing that the user's own prompt started. Landings with only relayed turns between them are one span. `turnInfo` gets `userPrompted`: set by a prompt that is neither relayed nor steered, and not cleared by a later prompt of the same turn.

- agt_f4c11b165616a7d9: one span, 10 landings.
- agt_e2ca40781370cb61: T4 is the user's answer after the landing of T3. The result is 3da6e10ff; 864a94ce1 stands under Earlier.

**One result per span that worked**, placed after the last entry of the span's last worked turn. The newest one is the session's result. The older ones are one line each at their own place. That is a function of the log only.

- **Facts:** the landings of the span; else the branch. For N landings: `10 landings in main · 84 files` (the sum of the files of each commit), the first 3 subjects, `7 more`; a click shows all.
- **Words:** the newest `result` event of the span. They are out of date when a later user-prompted turn of the span worked by more than a landing; then the fallback applies.
- **Fallback:** the first paragraph of the last agent message of the span's last worked turn, at most 400 characters, marked `From the last message`.
- **Earlier landings**, from older spans: one line, at most 3, then `N more`.

The title is the session title. The subject is the commit subject up to the first ` — `.

**Who gets one.** No `ParentSession`, not `restricted()`, not an aside, not a graph node or gate reviewer, no `HandoffTo` unless it landed.

**`foldable`** (the session opens on the result) needs all of:
- `displayStatus` is `done`, `idle`, `review`, or closed with such a `ClosedStatus`; not running, waiting, error, asks, or children running or waiting.
- The last ended turn is the turn where the newest result stands, and the user did not stop it.

agt_37882cc99cc89a90 opens on its transcript. So does **agt_e6481b6e137fac02**: it landed in turn 10, and turn 15 is a new answer. For the accept step: check 1 opens its result from its line.

**Test words**

| Case | Words |
|---|---|
| each landing of the span has `tested`, or the outcome for the current tree is passed | `Land tests passed` + note |
| some landings have it | `Land tests passed for 9 of 10` |
| the outcome for the current tree is failed or timed out | `Land tests failed` |
| no outcome for the current tree, also after a later change | `Land tests not run in Clubmate` |

## 4. Facts from git

`noteResult(s)` stands beside `markReview(s)` at its two call sites: `turn.go` (`if finished`) and `turngate.go` (`doneTail`). It runs with no lock held, under `checkpointLimit`.

**Where the work is:** the newest `work-tree` that still exists, when the session is recorded in the shared main checkout; else `rec.Worktree`.

- Landing: `git show --numstat --format=%s <commit>` in `repo`; when the worktree is gone, in the workspace's main checkout.
- A branch: numstat of `merge-base(base, HEAD)` against the work tree with new files that are not ignored, base from `baseOf`. After a landing from this branch it compares with the landed source head, because a squash does not merge the branch. The line says `uncommitted changes` when the tree is not clean.
- Did the branch change in this turn? In a worktree the session made: head or numbers differ from the last `result-facts`, or from the base for the first. In a linked `rec.Worktree`: the turn's start and end checkpoints differ. In a card session: `Commits`.
- The shared main checkout with no worktree of its own: `at least 3 files edited`, from edit tools. It does not say "not committed", because a plain `git commit` is not seen. Attributed commits are not used there (Arch-2: of 47, 46 were already `landed` and 1 was another session's).
- Tests: `git.test-state` for that path.

**Old sessions and restarts.** `result-facts` that the log does not have are read in the background on the first open, one run per session, and kept in memory only. Until then the line shows what the log says (`bd632e555 in main`). The open never waits.

**A branch landed outside Clubmate.** On open, an unlanded result checks in the background the `landed` verdict that `git.worktrees` already caches. True → `in main`. A live branch → `not in main yet`. A branch or worktree that is gone → `not landed through Clubmate`.

**Interface change without shots.** `ui` is true when a changed non-test file has a UI extension (css, tsx, vue, xib, …), is source code with view, screen, page, sheet, panel, window or widget in its name, or is a `.swift` file that imports SwiftUI, AppKit or UIKit. By name alone the rule marks 138 of the last 420 commits of main and misses 45 that touch Swift in `client/`; the import part is not measured. A wrong hit costs one muted line.

## 5. The command

`agents.result {changed, check?, notDone?, shots?: [{after, before?, label?}]}`, tool `agents_result`. Limits: `changed` 400 characters; `check` and `notDone` 3 items of 200; 6 shots, 8 MiB each (`imageBytes`).

It checks every argument and file first, then copies the images to `uploads/<session>/shots/`, then records. A failed copy removes the copies and records nothing. `uploads/<session>` already goes with the session (`dropUploads`, `notifier.go:588`). A second call replaces the words. The call is `hidden` in the transcript, like `agents_open_items`.

Refused for: a child ("put it in your report to the parent"), a service session, an aside, another session's id, and an agent in a card session ("pass them with factory_step_done").

`agents.image` (`images.go:112`) also serves a file inside `uploads/<session>/shots/`, checked by path after symlinks are resolved. It does not load the log for that.

`resultText` beside `openItemsText` (`finish.go:39`), added in `install.go` only for top-level sessions: when your task changed files, call `agents_result` once at the end, before `agents_open_items`, in the user's language; again after later changes; pass before and after shots of a changed screen.

`agents.result-get {session}` (hidden, agentHidden) returns the struct and the SDUI node, for the Factory, #17 and #21. For a result that is not landed it reads the branch and the test outcome again, so the caller gets the numbers of now. Callers use it in the background only.

## 6. Card agents write once

`Code` means "runs in the card's worktree", and on the user's board 5 steps have it (dev, code-challenge, qa, arch-review, accept). So only the prompt of `developerStep(b)` (`landing.go:435`) names the result fields, and only that step may pass them.

`factory_step_done` gets optional `changed`, `check`, `notDone`, `shots`. `changed` is the change of the whole card, not of the last round, in the language of the card's text. `notes` stay for the next agent. The thread post is `notes`, then `Changed:`, `Check:` and `Not done:` lines, so the next agent and the deciding model read everything from one place, each thing is written once, and `model_participant.go` does not change.

`stepDoneCommand` sends the fields to `agents.result` through a new `Executor.PutResult` **before** the card moves. A refused field fails the call and the card stays, so the agent can correct it. An agents plugin that does not answer is logged and the step goes on without a result.

`Card.ResultRun` is written in the same `prep` as the move: the run after a successful `PutResult`, empty when the Developer's step ends without one. So a later round without a result never leaves an old one on the gate.

## 7. Merge gate

The Factory picks the session, not the agents plugin: `Executor.Result(card)` asks `agents.result-get` for `Card.ResultRun`. It is a cache read like `Diff` (`executor_local.go:429`), refreshed in the background when that session changes, when the card's `Diff` finds a new tip, after a landing, and when the gate page opens.

`gatePicked` (`view_gate.go:208`): when the step's gate is `Final` and the cache has a result, it draws the result in place of `summaryNodes` **and** of the `Diff ·` line, so the page has one file count. Else both stand as today.

**For the Designer and the user:** on this board the landing run calls `git_test` after the Merge gate. The gate will mostly read `Land tests not run in Clubmate`. That is true, not an error.

## 8. Drawing

`plugins/agents/result_view.go` builds the tree from existing nodes: title, changed, shots, check, not done, facts, source line. The Designer also draws the case with 10 landings; without shots it must fit 1280×800. The same text and order reach every client with no second rule. One new node, `shots {session, items: [{label, before, after}]}`, with a `fallback` list and a place in `typesAfterStore` (`pkg/sdui/older.go`), since a store phone draws the Factory page. Mac: `MessageImages` thumbnails and `ImageViewer`. Phone: `TranscriptImages`.

- **Mac, folded:** the `transcript` node with only the result, the open-items card when something is open, and `Show transcript`. It stays the transcript pane, so focus keys work. The composer does not move.
- **Mac, unfolded:** the current result stands under the last message. The results of older spans are one line each (§3).
- **Phone:** `agents.transcript` gets optional `result {turn, foldable, open, node}` and `turns[].resultLine`. A native `Show transcript` button. A store phone ignores both and shows the transcript; a new phone with an older Mac gets none and does the same.

## 9. Fold state

`record.ResultFold {turn, open, watched}`, stored with the record, so it survives restarts. A newer result has another turn, so the old choice does not count.

| Event | Owner | Effect |
|---|---|---|
| the result becomes ready while the session is shown on the Mac (`shownSessions`) | `noteResult` | `watched` true: the transcript stays |
| the user selects another session, then this one | `selectSession`, only when the selection changes | `watched` false: opens folded |
| the key, the button, a click on a result line | `agents.result-fold` | `open` set |
| a jump, a search hit, a link to a turn or an item | `anchorTurn` | `watched` true: the target is visible |
| a new prompt | `foldable` is false | the transcript |
| the result becomes ready while the phone shows the session | the phone, on that screen only | stays open there; `watched` is not sent |

Folded = `foldable && !open && !watched`. Facts that arrive late never change the fold.

Key: **⌥⌘R** toggles, also from the composer, on the Mac and the iPad. It is not in `docs/shortcuts.md` today. The Designer may choose another.

## 10. Build order

1. `plugins/git/landtest.go` (outcomes, note, `git.test-state`), `land.go`, `commands.go` (`worktreeNewCommand`), `plugin.json`, `.clubmate/land-test.sh`, `pkg/cmdid`; `docs/git.md`.
2. `plugins/agents/result_state.go`, `result.go`, `result_facts.go`; `transcript.go` (`apply`, `applyTool`, `hiddenTool`), `landgate.go` (`landDoneCommand`), `commands.go` (`agents.work-tree`), `turn.go`, `turngate.go`, `record.go`.
3. `result_command.go`, `images.go`, `finish.go`, `install.go`, `commands.go`, `plugin.json`, `internal/mcp/clubmate.md`.
4. `result_view.go`, `view.go` (`mainView`), `transcript_view.go`, `ui.go`; `pkg/sdui/shots.go`, `older.go`, `internal/sdui`; Mac renderer; ⌥⌘R; `docs/shortcuts.md`, `docs/agents.md`, `docs/sdui-protocol.md`.
5. `CompanionKit/AgentsModels.swift`, `SessionDetailView.swift`, `SessionKeys.swift`, `SDUI/`; store-contract fixtures; `docs/remote.md`.
6. `plugins/factory/model.go` (`Card.ResultRun`), `step.go`, `executor.go`, `executor_local.go`, `view_gate.go`, `plugin.json`, `docs/factory.md`.

## 11. Proof for each check

1. A read-only dump of the 5 logs through `go test -overlay`: commits, files, tests against git; Mac shots at 1280×800. Files by git: bd632e555 12, 864a94ce1 20, 3da6e10ff 17, 37d7b38c4 12, a8f37ff5f 5, 57e83dfcd 3. For agt_e2ca40781370cb61 the result is 3da6e10ff and 864a94ce1 stands under Earlier. agt_e6481b6e137fac02 is opened from its line. Extra: agt_f4c11b165616a7d9 shows 10 landings in one result.
2. A table test of `foldable`; agt_37882cc99cc89a90 from the dump.
3. Command test: words, limits, refusals, fallback mark.
4. A table test of the four cases, `9 of 10`, a rejected `git_test` call, the words "tests passed" with no run, and a stored failure that `git_land` does not take as a receipt.
5. Test: source file deleted, copy served by `agents.image`; session deleted, folder gone. Click checked on the Mac.
6. A plugin restart test: words, a failed run, shots, `open`.
7. `internal/macui`: ⌥⌘R, click, watched at the end, new prompt.
8. Gate view tests on a copy of the user's board: QA and accept runs after the Developer do not change the shown result, a round without `changed` shows Step summary; a golden of the decider prompt for a given thread, unchanged.
9. `make store-contract`; Mac, iPhone and iPad shots.
10. `agents.transcript` and the Mac open, cold and warm, on the 98 MB log, before and after.
11. The design gate.

## 12. Left out

- A result table in plugin storage: a second copy that could disagree with the log.
- A new entry kind in `entries`: a store phone would get rows it cannot draw.
- A new `sessionResult` node: existing nodes do it, and only the shots need a renderer.
- Test runs in the session log: the outcome belongs to the tree, and QA may run the test.
- Evidence from tool text only: it fails for Codex.
- `changed` from the first paragraph of the notes: the notes are for the next agent and tell only the last round.
- `coverage unknown`: it would stand for ever in each repo whose script prints no note.
- A list of UI paths per repo: not worth it for one muted line.

## 13. Not proved

- The Mac's own open time and the 98 MB log (check 10 measures them).
- Two sessions outside a card that write in one linked worktree in the same turn: both count the change.
- Old Codex sessions: their landings are not read from the log, so they show no result.
- The import part of the interface rule.
- An export does not carry the shots; an imported session shows "Image not found".

## 14. Notes of Arch-2 (round 2)

Arch-2 read the round-2 text against the code at 8b86ddcb5 and agrees with it, the `work-tree` record included. His sample confirms the gap: of 66 top-level sessions with a landing since 14 Dec, 44 called `git_worktree_new`. These points change no shape. The developer's plan takes them or says why not.

1. **`work-tree` can come from the event that exists.** `prepareNew` already publishes `git.worktree.created {workspace, repo, worktree, branch}` (`plugins/git/worktrees.go:263`), and `by.session` is in scope there. Option: add an optional `session` to `treeEvent` and let the agents plugin subscribe, as it does for `git.changed` (`main.go:358`). Then there is no `agents.work-tree` command, no cmdid and no `plugin.json` entry; `docs/triggers.md` § `git.worktree.created` gets the field. Take the direct command only when the subscription cannot give the event that came while the agents plugin was down.
2. **`work-tree` needs no `base`.** The git plugin stores the base of each tree (`recordTreeBase`), and `git.worktree-base {path, branch}` answers it (`plugins/agents/base.go:26`). `baseOf` reads `rec.Worktree`; give it a form that takes a path. The payload is `{path, branch}`.
3. **`test-outcome` key has the script sum**, as `receiptKey(repo, tree, script)` has. Else a pass under an older `.clubmate/land-test.sh` reads "Land tests passed" for a tree that `git_land` refuses.
4. **A second read never makes the answer worse by age alone.** Outcomes are pruned after 14 days. When `agents.result-get` reads an unlanded result again and the head is the same as in the stored `result-facts`, an empty answer keeps the stored outcome. A new head with no outcome reads "not run".
5. **A worktree that the session made counts as its own checkout** for the edit rule of §3 (agt_c2156b059bcf91fe edits `.worktrees/fix/demo-voice-mode/…` and is recorded in the main checkout).
6. **Known limit, shown as it is:** a session in the shared main checkout with no worktree of its own that changes files only through Bash gets no result before it lands. It opens on its transcript. That is the safe side.

For the Designer:
- The Merge gate of this board will mostly read `Land tests not run in Clubmate`, because the landing run tests after the gate (§7). Draw that state as the usual one, not as an alarm.
- Draw one result with 10 landings (agt_f4c11b165616a7d9) and one with `Land tests passed for 9 of 10`.
- Draw the fallback (`From the last message`) so that it does not look like the agent's own result words.
- Draw a result line of an older span in the open transcript.
