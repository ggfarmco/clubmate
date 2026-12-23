# Session result: implementation plan (card #20)

Dev-1, 22 Dec 2026. Round 2, after Dev-3's challenge (9 points, the answers are in §5). Line numbers are of 8bdd7b37b. Base: `architecture.md` in this folder and the approved pictures `build/factory-design/card-20/final.html`. Where this plan and the architecture differ, the point has the mark **[diff]** and a reason. Where the pictures changed the order of the card, the pictures win.

**Goal.** The user opens a finished session and in a few seconds sees what changed, whether it works and what to check. The transcript is one key away.

## 0. Checked before the plan

- The logs of the accept sessions have the data for old sessions. A `git_land` reply has `commit`, `into`, `source`; a `git_test` reply has `tree`; a `git_worktree_new` call has `branch`. `git_land` with status `failed` is most often "review pending", "queued" or a conflict, so only `completed` counts as a landing.
- The span rule holds on them: agt_e2ca40781370cb61 T4 is the user's answer ("Answers: …", not relayed) after the landing of T3, so 3da6e10ff is the result and 864a94ce1 is an older one. In agt_9ed735ebaa16dcfd the user's answer in T2 comes before the landing, so T1–T3 are one span.
- A turn can have no `turn_end` (agt_e2ca40781370cb61 T4, agt_37882cc99cc89a90 T3: Clubmate restarted). The span and the worked rules must not need it. Only `foldable` reads the last ended turn.
- agt_37882cc99cc89a90 landed c7a397a78 in T3 with mode `index`, and T4 changed nothing. So it has a result, as one line, and opens on its transcript.
- e0dd70cf1 (secrets) landed after the architecture. `session.writeLocked` masks each log record, so `result` and `landed` are masked before they are stored. New paths of agent text outside the log must be masked too, see 3 and 6.
- Bus events reach a plugin in order, one at a time (`pkg/pluginsdk/sdk.go`, `enqueue` and `drain`). When the Mac's connection closes, the core publishes an empty `ui.screen` (`dropScreens`).
- `git log -g` on a branch still names the commit from before an amend (tried in a scratch repo). So a pass on an older tree can be found with no record of our own.
- `bus.db` on 22 Dec: 107 `git.landed`, 32 of them not into main.
- The longest log is 98 MB (agt_0ccd9545854118d7). It is not timed yet: that is step 0 of the build.

## 1. Build order

One session, one branch, no child per part (same files, a chain of steps). One commit per part, squashed at the landing. The visual check is one `ui-check` child after part 6.

**Step 0, before code.** Merge main if the worktree is behind. Free disk space. Time `agents.transcript` cold and warm, and the Mac open, on the 98 MB log, on a copy of the data folder. Write the numbers in the thread.

### Part 1. git plugin: outcomes and who made a worktree

- `plugins/git/landtest.go`
  - A pass is the receipt that exists. `testReceipt` gets `note` (omitempty). `hasReceipt` becomes `receiptOf`, which returns the receipt; its callers read only whether it is there.
  - A failure is a new record `test-fail/<unix>-<receiptKey>` `{outcome: failed|timedOut, note, session, at}`, with the key form, the lookup and the 14-day prune of the receipts (one helper with a prefix). `testRun.once` writes it. A run that did not start, was cancelled or changed its worktree writes nothing. A failed write is logged only.
  - Lookup for a tree: receipt → passed; else failure → failed; else nothing. A flaky tree that failed and then passed reads passed, the same as `git_land`.
  - `testOutput.Write` keeps the last line that starts with `[land-test] `, cut at 80 characters.
  - `testStateCommand`: `git.test-state {path, session}` → `{script, outcome, note, head, before}`. It is about the tree that is there now.
    - A worktree on a branch of its own: the tree of `HEAD`, when no tracked file changed and there is no new file that git does not ignore. Else `outcome` is empty.
    - `before`: `outcome` is empty and an older state of this branch has a receipt. Source: `git log -g --format='%H %T' -n 200 refs/heads/<branch>`, only commits that are not in the target branch (`merge-base --is-ancestor`), since a branch starts on a commit whose tree often has a receipt. Also true when `HEAD` has the receipt and the files changed after it. An amend and a rebase keep it. No record `test-last/`.
    - The folder's own checkout, which many sessions share: never `passed` and never `before`. It returns `failed` only when the failure record has the caller's session and the staged tree is still that tree. All else: `not run in Clubmate` until the landing, then `tested` of the landing.
- `plugins/git/land.go`: `landGateCall` gets `sourceTree`, `tested`, `note`, `default`; `landCommand` (157) fills them. `tested` is true only when a script exists and the receipt was found. `default` says that `into` is the default branch of the repo (`gitrepo.DefaultBranch`).
- `plugins/git/events.go` (`treeEvent.Session`, omitempty), `worktrees.go:263` (`prepareNew`), `commands.go` (`worktreeNewCommand`): the session is set only for a direct agent call (`c.agentCall && c.caller != ""`). A child's worktree is made through the agents plugin and must not become the parent's branch.
- `pkg/cmdid`, `plugins/git/plugin.json` (`git.test-state` hidden and agentHidden), `.clubmate/land-test.sh` (`[land-test] 3 Go packages, no Swift tests`; `lint only, no Swift tests` when no Go package ran; the Swift part only when `client/` changed).
- Docs: `docs/git.md`, `docs/triggers.md` (`session` on `git.worktree.created`).

The script is read from the tip of the target branch, so the note shows only for landings after this card.

### Part 2. agents plugin: records, rule, facts

- New `plugins/agents/result_state.go`: kinds `landed {commit, into, default, source, repo, sourceTree, tested, note}`, `work-tree {path, branch}`, `result {changed, check, notDone, shots}`, `result-facts`; their `apply` cases. `apply` also collects per turn: landings, edited paths, own `Commits`, result call, `userPrompted`. All of it goes with the log state in `unloadLocked`.
- `plugins/agents/transcript.go`: `turnInfo.userPrompted` in `applyPrompt` (neither relayed nor steered; a later prompt does not clear it); `apply` (734); `applyTool` derives `landed` and `work-tree` from completed Claude calls of old logs, never written back, a recorded event with the same commit or path wins; `hiddenTool` gets `agents_result`.
  - Edit rule: an edit counts when its path is in `rec.Worktree` or in a recorded worktree, and not in a nested `.worktrees/` or `.claude/worktrees/`. It is a path test with no disk read, since `apply` runs under the lock. `noteResult` later drops files that git ignores.
- New `plugins/agents/result.go`, pure: `resultOf(state, rec)` → spans, one result per span, test words; `foldable(rec, state)`. **[diff]** Computed on the first read after a change, kept on the session, dropped by `apply`; O(turns), not O(entries).
- **Landings into another branch** (in `resultOf`):
  - The fact names the target: `In main 37d7b38c4`, `In feat/x 37d7b38c4`.
  - A landing into `feat/x` is part of a later landing of the same span with source `feat/x`. It is not shown or counted again. This is the usual case of a parent that lands its children into its branch and then lands the branch.
  - No landing of the span is into the default branch: `not in main yet` stands beside it. When git says that `feat/x` is in the default branch now (the `landed` verdict that `git.worktrees` caches, read in the background): `in main now`. When the branch is gone or git gave no answer: only the target, with no claim.
  - Subjects of landings into the default branch come first. Test words count only the landings that are shown.
  - An old log has no `default`: the background read of the facts fills it. Until then the line names only the target.
- New `plugins/agents/result_facts.go`: `noteResult(s)` beside `markReview` (`turn.go:585`, `turngate.go:679` `doneTail`), no lock held, deadline `checkpointLimit`. `landingFacts(commit)`, `branchFacts(path)`, `editedFacts`, `uiChange(paths)`. Totals count distinct files over the landings of the span (the approved picture: 45 files for agt_f4c11b165616a7d9, not 84). **[diff]** from the sum in the architecture.
  - Tests: `git.test-state` for the path of the work, with the session.
  - Old sessions: read once in the background on first open, single flight per session, kept in a runtime field beside the log state, so an unload does not start the read again. A failure or a timeout is not kept.
- `plugins/agents/base.go`: `baseOfPath(path, branch)`; `baseOf(rec)` calls it.
- `plugins/agents/landgate.go`: `landGateArgs` (272), `landDoneCommand` (2045): `landed` on the lander, on the top-level session of `builderOf`, and on sessions of the same card with `record.HasResult`. The same commit twice is one landing.
- `plugins/agents/main.go` (335–): subscribe `git.worktree.created`, use `ready.Seq`, act only with `session`. An event lost while the plugin was down: for Claude the tool call in the log gives the same fact.
- `plugins/agents/record.go`: `HasResult`, `ResultFold`.

### Part 3. The command and the copies of shots

- New `plugins/agents/result_command.go`: `agents.result {changed, check?, notDone?, shots?}` → `{turn}`; `agents.result-get {session}` → `{result, node, landed}` (hidden, agentHidden); `agents.result-fold {session, open}` (user only, `remote: true`). Limits: `changed` 400 characters, `check` and `notDone` 3 × 200, 6 shots, 8 MiB each.
  - Order: check all arguments, caller, state; read and check all images; copy to `uploads/<session>/shots/<sha256>.<ext>`; record. A failed copy removes only the new copies and records nothing. After the record, copies that no `result` of the log names are removed.
  - Refused: child, service session, aside, another session's id, closed session, agent in a card session (text: pass them with `factory_step_done`). The Factory plugin may call it for a run of the card.
  - Labels and words are masked by `writeLocked`; the pixels of a shot are not. `docs/secrets.md` § Where it applies gets that limit.
- `plugins/agents/images.go`: `imageCommand` serves a file in `uploads/<session>/shots/` after `EvalSymlinks`, with the pattern of `uploadedImage`, without the log.
- `plugins/agents/finish.go` (`resultText` beside `openItemsText`), `install.go` (`sessionInput`): only for a top-level session with no card. Two rules from the design go in the text: when the code is not in main, first what the user can check now, later items start with "after it lands"; crop a shot to the part that changed.
- `plugins/agents/commands.go`, `plugin.json` (command texts, shortcut), `internal/mcp/clubmate.md`, `docs/agents.md` § Session result.

### Part 4. Fold state and the Mac

- **[diff] Fold state.** The fold is decided once, at the first draw after the user opens the session, and never by a fact that comes later. `record.ResultFold {opened, shown}`, both a turn number.
  1. **Opened** is an event of the screen, not of the selection. New pure function `newlyShown(saved, screen)` in `ui.go`: the sessions in the new `views` that are not in the saved ones, or all of them when `launch` is another. `presenceEvent` (662) for `ui.screen` and `setPresent` (692) call it and set the runtime mark `foldDue` on each session. It covers a click, keys, a notification, ⌘K, the card page, `restore`, `successor`, `leave` and the dock.
     - `saved` is `{launch, views}` per workspace in the plugin's storage, written by the event handler and never by a render. An empty screen (the Mac's connection closed) does not change it.
     - `launch` is one new optional field of `contract.UIScreen`: an id that the Mac app makes once per process (`ScreenStore.swift:38`, `WorkspaceUIStore.swift:1474`; `pkg/contract/event.go`, `sameScreen` in `internal/rpc/methods_uistate.go`, and each doc that lists the fields of `ui.screen`). Without it a restart of the plugin or the core looks like a start of the app, and a transcript that the user watched would fold (accept 6). With it: a new app start opens the session, a plugin or core restart does not.
  2. **Settled** in `renderPanes` for a session view, before the tree is built, with the log loaded: `settleFold(s)`. Mark set: `opened = result turn` when `foldable`, else 0; the mark goes. No mark: `opened` becomes 0 when the session is not `foldable` now. So a session that was opened while it waited or worked never folds when it ends, a result that git finds later never folds the page, and a page that opened for a child's run does not fold again. The record is saved after the render, outside its locks, as `openOnSelect` does.
  3. **Folded on the Mac** = `foldable && opened == result turn && shown != result turn`.
  4. **⌥⌘R, the row, a click.** Show: `shown = turn`. Hide on the Mac: `shown = 0, opened = turn`. Hide on the phone: `shown = 0` only. `anchorTurn` and a jump set `shown`.
- **Table of the fold** (it is also the test of `settleFold` and `newlyShown`):

| Case | Transcript or result |
|---|---|
| Finished session, opened by any way of point 1 | result |
| The Mac app starts on a finished session | result |
| Turn ends while the session is on screen, also closed by Clubmate after it | transcript, result below |
| The same, then a plugin or core restart | transcript |
| The same, then the user goes to another screen and comes back | result |
| Opened while it waits, runs or has a running child; then it ends | transcript |
| Opened before git told that the turn worked; the fact comes | transcript; the next open: result |
| Folded, then a child runs and ends | transcript from the child's start on |
| The user showed the transcript; any restart or reopen | transcript, until a newer result |
| New prompt | transcript, the old result is one line |

- `plugins/agents/view.go` (`mainView`), `transcript_view.go` (`transcript`, `openItemsLast`, `turnNotes`), new `result_view.go`. Order of the result: row `Show transcript`, title (Mac, folded), words, facts, `For you to check`, `Not done`, open-items card, shots. Fallback: landing and subject first, then the quote with `From the agent's last message`, whole paragraphs up to 600 characters. Open transcript: the result under the last message of its turn; older results are one line. The note `Turn N · K files changed` goes where a result stands.
  - **[diff]** The folded page has its own node id `<session>/result`, so its scroll position does not mix with the one of the transcript.
  - The chat column of Neovim is in `views` too. It does not use up the mark; only a session view does.
  - Chat columns beside nvim, the wiki and a card (`sc.Code != nil`) never fold: the result stands under the last message. They are for talk, and the architecture does not name them.
- `pkg/sdui/shots.go`, `older.go` (`typesAfterStore`), `internal/sdui/catalog.go`, `docs/sdui-catalog.json`, `docs/sdui-protocol.md`, `client/Clubmate/SDUI/GalleryFixture.json`, `SDUIAccessors.swift` (`newerTypes`). `shots {session, items}` is the one new node, with a `fallback` list. **[diff]** Two optional props on `stack`: `wrap` (the facts line on the Mac; the phone wraps today) and `labelled` (the first child is a label column, above the text in a narrow pane). A build that does not know them draws a plain stack.
- `client/Clubmate/SDUI/SDUIView.swift` (394–466), new `ShotsNodeView.swift` (from `ImageThumbnail` and `ImageViewer` in `MessageImageViews.swift`: one row height, real aspect, ← → through all, Before/After, Esc).
- `client/Clubmate/SDUI/Agents/TranscriptView.swift`, `TranscriptList.swift`:
  - **[diff]** The `transcript` node carries `foldAction` and `foldShortcut`, read with `.keyMonitor(active:handle:)` and `ShortcutOverrides.combos`, as the chips do (`CollectionViews.swift:72`). There is no new `NSEvent` monitor. It is off while a terminal or nvim has the keys, and chat columns do not carry it. A shortcut on a button works only while the button is mounted, and the row leaves the list when the user scrolls. The user can rebind it.
  - **Scroll: the anchor that exists, no `tail`.** `st.anchor` = the last agent message, `anchorRev` + 1, in two cases: a settled open that shows a transcript with a result, and the first draw of a new result turn in an open transcript. An anchor of a jump on this turn wins. `reveal(id, .top)` stops at the end of the content, so it gives "the end, but never past the first line of the last message" (frame 03b, and rule 1 of the Designer in the thread).
  - One optional prop, `anchorPinned`: `scrollToAnchor` (`TranscriptView.swift:278`) then moves only a list that is pinned, and marks the anchor as seen either way. Without it a result that arrives, or a return to the session, would pull a user who scrolled up. The pin rule of `TranscriptList` does not change.
  - Top alignment for the folded page.
- `docs/shortcuts.md` (⌥⌘R).

### Part 5. iPhone and iPad

- `plugins/agents/commands.go:738` (`transcriptCommand`). **[diff]** One optional field `result {turn, foldable, shown, node, lines: [{turn, node}]}` instead of `result` and `turns[].resultLine`: one absent field is one case for an older Mac. Agents that read a transcript do not get it.
- `client/CompanionKit/.../AgentsModels.swift` (`AgentTranscript.result`, read with `try?`), `client/Companion/Plugins/Agents/SessionDetailView.swift` (folded page, native `Show transcript`, result under the last message, `scrollTo` the last message with `.top`), `SessionKeys.swift` (⌥⌘R on the iPad), `SDUI/SDUINodeView.swift` and new `ShotsView.swift`, `App/FixtureTransport.swift` (demo).
- The phone folds on `foldable && !shown`; `shown` says that the user chose the transcript for this result. `opened` belongs to the Mac's screen and is not sent. The phone decides once, from the first fresh transcript after the screen appears, not from the cached one. A result that comes while the screen is open does not fold. The choice of the user goes to the Mac with `agents.result-fold`; without that command in `hello.commands` the choice is local.
- Why native: the session page of the phone is native today, and only the block of the result is SDUI. The commit says so.
- Fixture `agents-transcript-result.json` and `shots` in `sdui-rows.json`, `StoreContractTests.swift`, `docs/remote.md` § Compatibility.

### Part 6. Factory

- `plugins/factory/step.go`: `stepDoneArgs` gets `changed`, `check`, `notDone`, `shots`; allowed only on `developerStep(b)`; `stepPrompt` names them only there. All checks of today run first, then `Executor.PutResult`, then the move. A refused field fails the call and the card stays. No answer from the agents plugin: logged, and the step goes on.
  - The post is `notes`, then `Changed:`, `Check:`, `Not done:`. The whole post keeps the limit `maxText`; a longer one is refused before anything is written. No text reaches the thread by a new path, so it is stored as `notes` are today.
- `model.go:170` `Card.ResultRun`, written in the `prep` of the same move: the run after a good `PutResult`, empty when the Developer's step ends without one.
- `executor.go`, `executor_local.go`: `PutResult`, `Result(card)`, a cache with a background refresh like `Diff` (459, `refreshDiff` 963).
- `view_gate.go:208` `gatePicked`: a `Final` gate with a cached result draws it in place of `summaryNodes` and of the `Diff ·` line; else both as today. `Not in main yet` has no branch name here. `Land tests run after Approve · it lands only if they pass` shows only when the script exists and this tree has no outcome.
- `plugin.json`, `docs/factory.md`.

## 2. Tests

Each test proves one rule. "Never" and "always" rules run over all forms: folded, open, older line, several landings, gate, phone.

| Accept | Proof |
|---|---|
| 1 | `go test -overlay` dump of the 5 logs, read only: commits, files, tests against `git show --numstat`. Table: a landing into `feat/x` alone, then with the landing of `feat/x`, a branch that is gone, an old log with no `default`. Mac shots at 1280×800 |
| 2 | Table test of `foldable`; the dump of agt_37882cc99cc89a90; a waiting session shows the question first |
| 3 | Command test: words, limits, refusals, and that a refused call writes no file and no record; the mark of the fallback |
| 4 | Table: passed, failed, failed then passed, not run, passed then changed (new commit, amend, unsaved change, new branch on a tested commit), 9 of 10 with one landing into another branch, the shared checkout (another session's pass, own failure), rejected `git_test` call, the words "tests passed" with no run. A stored failure is no receipt for `git_land` |
| 5 | Source deleted, copy served; session deleted, folder gone; a path outside `shots/` and a symlink refused |
| 6 | Plugin and core restart: words, failed run, shots, `ResultFold`; a watched transcript stays open with the same `launch` and folds with a new one |
| 7 | Table of the fold (part 4) on `newlyShown` and `settleFold`. `internal/macui`: key also after the row scrolled away, off in a terminal, click, a turn that ends while watched, new prompt, a user who scrolled up is not moved |
| 8 | Gate view on a sample board; a QA run after the Developer; a round without `changed`; golden of the decider prompt for a fixed thread |
| 9 | `make store-contract`; the new phone with a transcript without `result`; shots of the Mac, iPhone and iPad |
| 10 | The same timing as in step 0, on the same log |
| 11 | Done: the user approved on 22 Dec |

Before the hand-over: `go test` of the four plugins, `internal/sdui`, `pkg/sdui`, `make lint-tests`, `make store-contract`, `make app`, `make companion`, full `make mac-ui-test` (`TranscriptList` is shared by all chats), one heavy run at a time.

## 3. Risks

1. **Scroll.** The pin rule that all chats share does not change. After a tall result the list is not pinned, so a later relayed prompt does not scroll by itself; a prompt of the user does, as today.
2. **Speed (accept 10).** The result adds no git, disk or log read to the open. `applyTool` gets one more JSON parse for three tool names only.
3. **Old Codex sessions** show no result: their landings are not in readable tool calls.
4. **Two sessions outside a card in one worktree** both count the change.
5. **The shared main checkout.** Edits only through Bash: no result before the landing. A pass before the landing reads `not run in Clubmate`. Both are the safe side.
6. **The interface rule** can be wrong. A wrong hit costs one muted line, `No screenshots`.
7. **Agents may not call the command.** Then the user sees the marked fallback. After the landing, count the calls over a week of sessions.
8. **`plugins/agents` tests are slow and can fail under load.** A failure is run again alone and is named in the notes.
9. **Main moves fast** (e0dd70cf1 alone changed 107 files in these plugins and the clients). Merge main after each part, not only at the end.

10. **A slot behind keeps its last picture.** A session that comes back to the front can show the old transcript for a moment before the folded page. The `ui-check` child looks at it; if it can be seen, the plugin draws the folded page when the session goes behind.

## 4. Not in this card

Rating of the work, sending a result out, results for the time away (#21), the decisions screen (#17). `agents.result-get` is the way in for both. Shots in a session export: a backlog task at the end of the dev step.

## 5. Answers to the challenge

| Point | Answer |
|---|---|
| 1. `opened` from the screen | Taken. Added `launch`, because "not in the old views" alone folds a watched transcript after a plugin restart: the plugin starts with no old views |
| 2. "Not active" | Taken: `settleFold` uses `foldable` itself, so there is one list of states |
| 3. Late facts | Taken: one decision at the first draw after the open |
| 4. Phone | Taken: `foldable && !shown` |
| 5. No `tail` | Taken. One small flag stays, `anchorPinned`: the anchor of today moves also a user who scrolled up |
| 6. Other branches | Taken, with one more rule: a landing into `feat/x` is part of the later landing of `feat/x` |
| 7. A pass is the receipt | Taken. `test-last` goes too: the branch reflog and the receipts give `before` |
| 8. Shared checkout | Taken for a pass and for `before`. Own failure on the staged tree is still shown: accept 4 asks for it, and it cannot look like success |
| 9. `.keyMonitor` | Taken |
