# UI latency

The goal: every reaction of the Mac app to the user's input is instant. This file gives the rule, the patterns that keep it, the tools that measure it, the numbers, and what is not at the budget yet.

## The rule

1. **10 ms to the local state.** From an input event (a click, a key) to the end of the main-thread pass that commits its visible result, the app uses at most 10 ms. The visible result is the local state: the highlight, the part that opens, the overlay that shows, a placeholder.
2. **No wait between input and local state.** The handler does not wait for the core, a plugin, git, a file or a GPU read before the local state changes. A reply can only correct the local state later.
3. **Content comes after, in its own pass.** Content that only a plugin has arrives after the local state. Until then the place shows the last tree the client has (stale) or a spinner. Slow content may stay slow, but it never holds the input path. Main-thread work is made small by structure (build only what is on screen, read state in leaf views), never by timers, delays or builds cut into timed steps (the user, 7 Dec 2026: «не должна достигаться хаками а должна достигаться правильной архитектурой»).
4. **The plugin's event path has no git and no blocking I/O.** A UI event or a screen change is answered from memory. State the user relies on is written behind the event.

`InteractionTrace.budget` (ClubmateKit) holds the 10 ms.

## Patterns

### Local echo (Mac)

- The Mac's local state only echoes the user's own action. It never decides a plugin rule (worktree, grouping, needs you). The plugin's tree stays the truth and replaces the echo when it arrives.
- **Select:** `WorkspaceUIStore.pickRow` changes the container at once; the tree keeps its own `selected` state for the highlight.
- **New session:** `WorkspaceUIStore.openNewSession` makes the session id (`agt_` and 16 hex digits), opens it in a new tab (⌘N and the sidebar +, `ContainerRules.showNew`, decision 27 of the container rules) and returns an `OpeningSession`. The id goes to the plugin (`agents.new` arg `session`, or the value `{"session": id}` of a button with `opens: "session"`). If the plugin refuses, `done(false)` closes the part again and the banner shows the reason. The part's title is "New session" and its body the spinner until the plugin's tree comes.
- **Workspaces switcher:** `WindowRouter.toggleSwitcher` only sets `switcherWindow`. It takes no picture.

### Session switch (Mac + plugin)

- A click on a session row changes the container at once (local echo). The part shows the last tree the client has for that view slot, or a centered spinner (`SlotPane`, test node `<slot>.loading`) until the plugin's tree comes. The spinner has no timer: it shows only while the slot has no tree. A slow build may stay slow; it must not block input.
- The old session's view is torn down and the new one is built in full when its tree comes. That build is the cost of a switch now (see Numbers).
- The structural fix is backlog #1753: a virtualized transcript (only the rows on screen are built) and a client cache of the last tree of each session view, so a switch builds a screenful from a tree the client already has. Hidden mounted panes and timed partial builds are not used: they change the architecture without saying so (the user, 7 Dec 2026).

### Small SwiftUI updates (Mac)

A window holds a large tree (the sidebar, the transcripts of the parts), so one wrong dependency makes SwiftUI check tens of thousands of attributes in the pass of a click. Three rules keep an update small:

- **A view high in the tree reads no state that changes with the selection or the focus.** `WorkspaceView` and `WorkspaceLayout` read the container, the place, the focus request and slot trees only in leaf views: `WorkspaceWatch` (the `onChange` handlers), `WorkspaceBody`, `BottomBand`, `DockBand`, `PageFindKeys`. A view takes a focus request with `onFocusPending(router)`, a leaf that reads `FocusRouter.pending`, not with `onChange(of: router?.pending)` in its own body.
- **An environment value is `Equatable` and equal from one body evaluation to the next.** A closure is never equal, so each evaluation of the view that sets it makes every view below check again. `ClientAction` (equal by key), `SidebarRowPick` and `SidebarRowDrag` (equal by store), `TranscriptReveal` (equal by owner) and `AsideQuote` (action and dispatch) replace closures.

### The plugin's event path (agents)

- **Write-behind UI state:** `uiStore` (`plugins/agents/uistore.go`) takes `selected/`, `previous/` and `collapsed/`. `set` keeps the value in memory and returns; one goroutine writes the keys in the order of their first pending write, the newest value of each key only. `get` answers from a pending value first. The plugin's stop flushes the queue (`shutdown`), so a plugin or core restart keeps the state; a crash can lose the writes of its last milliseconds. Session records, queues, holds and verdicts are not write-behind.
- **Views first:** a `ui.screen` event that changes the views renders the session views that have no slot yet at once (`throttle.now`, `viewsDue`, `renderNewViews`), then the list. It does not wait for the 100 ms render throttle that a streaming session keeps busy.
- **No git in "new session":** `folderCache` (`plugins/agents/foldercache.go`) holds each workspace folder's worktree list. A use returns the cached list (up to 10 minutes old) and refreshes it in the background when it is older than 5 s; the workspace's open event warms it. "This worktree belongs to the workspace" is taken from the cache; "it does not" is checked again with a fresh `git worktree list` before the plugin refuses. The primary checkout of a worktree (for the Tool call gate check) is kept while the worktree exists. All checks still run before the session exists.
- **No git in "suggest" (editor-nvim):** `editor-nvim.suggest` ranks from the worktree list of the last activities publish and the live nvim instances. A suggest for a root that is not in the list publishes the activities again in the background. Only a suggest before the first publish reads git.

### Work that leaves the interaction (Mac)

- **Launch cache:** `LaunchCache` (the skeleton of the next start) changes in memory with the container and writes its file 300 ms later on a background queue; the app's quit writes it at once (`flush`).
- **Switcher pictures:** `WindowRouter.keepThumbnail` takes the picture of the key window's workspace when the user has given no input for 1 s and the window changed (an input or a slot update) since the last picture, at most once in 2 s, and when the app goes to the background. The picture is drawn at tile size (`WindowImage.bitmap(scale:)`), not at full size and then made small. The switcher shows the last picture.

## Measure

- **The probe:** `InputLatency` (app) feeds `InteractionTrace` (ClubmateKit) from an event monitor and a run-loop observer, in every build. One sample per input event: `commit` (ms from the event's timestamp to the end of the pass that handled it), `marks` (name, `at`, and `shown`: the end of the pass in which it happened; `container` is the local state, `slot <name>` a tree that arrived), `stalls` (each later pass over 10 ms in the next 2 s). A sample over the budget goes to the unified log, category `latency`.
- **Test mode:** `ui.latency` (`cm ui latency`, `testapp.call`) returns the samples and clears them.
- **Guards in CI** have no clock (docs/testing.md rule 2). They check the structure the rule needs: `InstantUITests` (ClubmateKit: the part of a new session is there before any reply and goes when the start fails; the trace), `TestUIStoreWritesBehindInOrderAndReadsItsPendingValue`, `TestFolderCacheAnswersAMemberWithoutGitAndConfirmsAMissFresh`, `TestSelectedAndPreviousSessionSurviveARestartAfterFastSwitches`, `TestNewSessionTakesTheIDTheMacChose` (agents), and `TestAPickedSessionAndANewSessionShowBeforeThePluginAnswers` (`internal/macui`: in the samples of a row click and of ⌘N the `container` mark comes before any `slot` mark).
- **The bench** is local, on an `-O` build (a Debug build is much slower and says little): a test instance on a scratch repo with 60 worktrees, 150 short sessions and 4 sessions of 40 messages and 40 tool cards (a tree of about 620 KB), driven with `ui.pointer` and `ui.key`, read with `ui.latency`. `CLUBMATE_TEST_PROBES=rows` (passed on by `scripts/test-app.sh`) leaves out the per-node probe views of test mode. The scripts are in clubmate-notes `research/2026-12-07-ui-latency/` (`ab.sh` runs it all).

## Numbers

Measured 7 Dec 2026 on the bench above (M5 Pro, load 3–9). "Main" is main at a4745b4cc with only the probe added (`InputLatency`, `InteractionTrace`, `ui.latency`), run in turn with this branch by the same script, two to four app starts each. Times are medians in ms from the input event.

| Interaction | Measure | Main | This branch |
|---|---|---|---|
| Click a session row | content shown | 157–208 or 265–280 | 172–212 or 260–285 |
| | longest pass | 74–98 or 162–180 | 74–124 or 160–200 |
| ⌘N | part opens | 63 | 2–3 |
| | content shown | 230–236 | 118–153 |
| + New | part opens | 75–80 | 13–22 |
| | content shown | 237–239 | 81–87 |
| Workspaces switcher | pass of the click | 289 | 35–37 |

A session switch has two modes on both builds: an app start lands in the fast or the slow one and keeps it for the whole run (slow in 3 of 6 starts of main, in about half of the starts of the branch). The slow mode adds one pass of about 80 after the transcript build; its cause is not found. The branch does not change a session switch: the old view is torn down and the new one built in full in the pass after its tree arrives.

Not at the budget yet:

- A session switch: the click's pass is 45–85 and the build of the transcript 75–160. The structural fix is #1753 (a virtualized transcript and a client cache of the last tree).
- The click on + New opens the new tab in its own pass, 60–75 (the part is built in that pass).
- The plugin renders the whole list before it answers a UI event and before it answers "new" (15–125 with 160 sessions), #1747.
- The sidebar tree costs a pass of 10–25 for each new sidebar tree.

The backlog tasks with these numbers are tagged `ui-latency`: #1753 (the session switch), #1747 (the plugin's render before the reply), #1748 (the Companion).

## Add a new interaction

1. Change the local state in the handler, from what the client knows. Send the request after.
2. If the result needs a plugin: show the last tree or a spinner; apply the reply when it comes; undo the local state if the plugin refuses.
3. In the plugin: answer from memory. Put git and file reads in a cache that a background refresh keeps warm, and keep every refusal before the action. Write UI state through `uiStore`.
4. Do not put a closure or a value that changes with the selection into the environment of a large view tree. Pass an object that the few readers follow.
5. Measure with `cm ui latency` on an `-O` build. A pass over 10 ms is a bug or a backlog task with its number.
