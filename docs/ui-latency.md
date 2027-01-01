# UI latency

The goal: every reaction of the Mac app to the user's input is instant. This file gives the rule, the patterns that keep it, the tools that measure it, the numbers, and what is not at the budget yet.

## The rule

1. **10 ms to the local state.** From an input event (a click, a key) to the end of the main-thread pass that commits its visible result, the app uses at most 10 ms. The visible result is the local state: the highlight, the screen that opens, the overlay that shows, a placeholder.
2. **No wait between input and local state.** The handler does not wait for the core, a plugin, git, a file or a GPU read before the local state changes. A reply can only correct the local state later.
3. **Content comes after, in its own pass.** Content that only a plugin has arrives after the local state. Until then the place shows the last tree the client has (stale) or the loading state. Slow content may stay slow, but it never holds the input path. Main-thread work is made small by structure (build only what is on screen, prepare off the main thread, read state in leaf views), never by timers, delays or builds cut into timed steps (the user, 7 Dec 2026: «не должна достигаться хаками а должна достигаться правильной архитектурой»). The only timers are the two of the loading state (§ Session switch), which the user chose.
4. **The plugin's event path has no git and no blocking I/O.** A UI event or a screen change is answered from memory. State the user relies on is written behind the event.

`InteractionTrace.budget` (ClubmateKit) holds the 10 ms.

## Patterns

### Local echo (Mac)

- The Mac's local state only echoes the user's own action. It never decides a plugin rule (worktree, grouping, needs you). The plugin's tree stays the truth and replaces the echo when it arrives.
- **Select:** `WindowShell.pickRow` changes the screens at once; the tree keeps its own `selected` state for the highlight.
- **New session:** `WindowShell.openNewSession` makes the session id (`agt_` and 16 hex digits), shows it on Agents (⌘N and the sidebar +) and returns an `OpeningSession`. The id goes to the plugin (`agents.new` arg `session`, or the value `{"session": id}` of a button with `opens: "session"`). If the plugin refuses, `done(false)` brings back what was on screen and the banner shows the reason. The title is "New session" and its body the spinner until the plugin's tree comes.
- **Ask doc page:** a pick, None, Other, a note and a comment change the page at once (`change` in `ask.js`, on the Mac and the phone). The page keeps each change until a state with a higher `rev` that holds it arrives, so an older state does not undo it; an event the plugin refuses is taken back. `DocumentAsk.post` sends the events of a page one after the other, each after the reply to the one before, because the core handles each request on its own and a Send could pass the pick before it; Back, Next and the opening of an aside or a file do not wait. The words and counts of the footer come only from the plugin. A state that arrives while the mouse button or a finger is down is drawn after the release, so the option under the pointer is not replaced and the click is not lost.
- **Workspaces switcher:** `WindowRouter.toggleSwitcher` only sets `switcherWindow`. It takes no picture.

### Session switch (Mac + plugin)

- A click on a session row changes the screens at once (local echo). The main area shows the last tree the client has for that session view, in the pass of the click.
- **Kept views (data only).** When a page leaves the screen, `ClientWorkspace` keeps its model and its copy on disk, and `WindowShell` keeps the session's `TranscriptStore` (`TranscriptStores`, 48 MB). No view of that session stays mounted. The live answer replaces the copy in place. The copy names the build of the core that it came from (`build`). When the connected core is another build (the first visit of a page after an update), its labels can be old, so `LiveScreen` does not draw the copy at once: the page waits for the live answer, and shows the copy after 500 ms, or when the line is lost or the page does not open. Without a line the copy shows at once.
- **Loading state (the calm spinner).** A session view with no tree (never shown, or a new session whose start is pending) shows its frame at once and an empty content area. After 200 ms a small centered spinner shows (`LoadingGate`, test node `<slot>.loading`), and it stays at least 300 ms; then the content comes with a 150 ms fade (no fade with Reduce Motion). The fade is a cover in the background colour that fades out over the content. The content itself gets no transition and no opacity: a view in an insertion transition does not take the keyboard focus (the prompt must take it when the view comes), and an opacity modifier on the whole session view made the pass of a switch 138 ms in place of 84. Content that is ready in 200 ms shows with no spinner. `LoadingPhase` (ClubmateKit) holds the two timings; the user chose them on 7 Dec 2026, and they are allowed only here. The transcript area uses the same gate while its first rows are prepared.

### Transcript (Mac)

The transcript follows four rules: a row model with a stable id, made off the main thread; a list that builds only the rows on screen and reuses them; updates by id; a stream that touches only the rows that changed.

- **`TranscriptStore`** (ClubmateKit, one for each session's transcript): the rows (`TranscriptRow`: id, item, content revision, prepared height), the scroll position as a row id and an offset in that row, and the heights measured so far (valid for one content revision and one width). `submit` prepares off the main thread (`transcript.prepare`): it groups the nodes into rows, keeps each row whose node did not change, parses the markdown of the others, makes their attributed text and lays it out with a stand-alone TextKit stack (`ProseStore`, a byte-limited cache that is safe from every thread). One prepare runs for each store; a newer tree replaces the waiting one. `apply` is the only main-thread step and tells the list which rows were added, removed or changed.
- **`TranscriptList`** (app): one `NSTableView` for each pane (`TranscriptHost` in `SlotPane`). A cell hosts the SwiftUI row and is reused. A session switch gives the list another store; the list is not built again, and the old session's position stays in its store. Rows get a fixed list of environment values from the transcript's view (`TranscriptRowShared`, `TranscriptRowRoot`); the whole environment is never passed on, because it holds the outer view's focus system and a card in a row could then not take the keys. A value that a row view reads from the environment and that is set above the transcript must be in that list.
- **Heights.** A row's height comes from, in this order: the height measured when the row was on screen; the height the prepare step computed (an agent message that is only prose: exact); the height learned from a row of the same shape (a folded action line); a guess. A row that comes on screen is measured in the same pass, before it is drawn, and the list holds the first row on screen whose height was already exact. Scroll math uses a row id and an offset, never an absolute offset.
- **Forms in a row.** A row that leaves the screen gets `onDisappear`, but its views can stay alive and come back as they were. `ComposerDrafts.left(form:)` then keeps a weak reference to the form, so the views that come back and the form that sends use the same `FormState`.
- **Pin.** The list follows the end while it is pinned (at the end, within one row height). The user's scroll, a reveal and the page keys change the pin; a new tree, a row that grows and a pane that changes its size do not.
- **Wheel.** A row's sideways scroll view (a code block) takes only a sideways gesture. The list takes a vertical one that starts over it, and keeps that gesture to the end of its momentum. A scroll view in a row that can move vertically keeps its own wheel.
- **Actions group.** A folded group of tool calls is one row. An unfolded group is its header row and one row for each call: `submit` takes the fold state (`ToolExpansionState`) and `transcriptItems(tools:)` makes the rows, so a fold or an unfold inserts or removes rows like a new tree, and the list holds the anchor row. A call row keeps the group's indent and its smaller spacing (`TranscriptMetrics.insets`); the group's bar runs down its call rows. A group of 50 calls builds only the call rows on screen.
- **Size.** `TranscriptList` gives SwiftUI its size (`sizeThatFits`: the size it is offered). Without it SwiftUI asks the AppKit host for its fitting size in each layout pass of the window, and Auto Layout reads the constraints of every row view (about 10 ms a pass with 30 rows on screen).
- A row is the unit: one message of 40 paragraphs is one row and is built whole (#1759).

### Small SwiftUI updates (Mac)

A window holds a large tree (the sidebar, the transcripts), so one wrong dependency makes SwiftUI check tens of thousands of attributes in the pass of a click. Three rules keep an update small:

- **A view high in the tree reads no state that changes with the selection or the focus.** `WorkspaceView` and `WorkspaceLayout` read the screens, the place, the focus request and slot trees only in leaf views: `WorkspaceWatch` (the `onChange` handlers), `WorkspaceBody`, `BottomBand`, `DockBand`, `PageFindKeys`. A view takes a focus request with `onFocusPending(router)`, a leaf that reads `FocusRouter.pending`, not with `onChange(of: router?.pending)` in its own body.
- **An environment value is `Equatable` and equal from one body evaluation to the next.** A closure is never equal, so each evaluation of the view that sets it makes every view below check again. `ClientAction` (equal by key), `SidebarRowPick` (equal by store), `TranscriptReveal` (equal by owner) and `AsideQuote` (action and dispatch) replace closures.

### The plugin's event path (agents)

- **Write-behind UI state:** `uistate.Store` (`plugins/agents/internal/uistate`) takes `selected/`, `previous/` and `collapsed/`. `Set` keeps the value in memory and returns; one goroutine writes the keys in the order of their first pending write, the newest value of each key only. `Get` answers from a pending value first. The plugin's stop flushes the queue (`shutdown`), so a plugin or core restart keeps the state; a crash can lose the writes of its last milliseconds. Session records, queues, holds and verdicts are not write-behind.
- **Views first:** a `ui.screen` event that changes the views renders the session views that have no slot yet at once (`throttle.now`, `viewsDue`, `renderNewViews`), then the list. It does not wait for the 100 ms render throttle that a streaming session keeps busy.
- **No git in "new session":** `repocache.Folders` (`plugins/agents/internal/repocache`) holds each workspace folder's worktree list. A use returns the cached list (up to 10 minutes old) and refreshes it in the background when it is older than 5 s; the workspace's open event warms it. "This worktree belongs to the workspace" is taken from the cache; "it does not" is checked again with a fresh `git worktree list` before the plugin refuses. The primary checkout of a worktree (for the Tool call gate check) is kept while the worktree exists. All checks still run before the session exists.

### Closed sessions cost little (agents)

- **Rows only for what shows:** a redraw and `agents.sessions` read all session records and build the rows that the screen or the reply holds ([agents.md](agents.md#older-sessions), "What is built"). Records are shared between the lists, not copied; whoever changes a row changes its own copy. The folder of a worktree is remembered until `git.changed` or until the worktree appears or goes.
- **Numbers** on a copy of real records (3395 sessions, 3340 of them closed; `go test -c` binaries of the main commit before and of the change in turns, 40 runs, medians of 3): a redraw 21 → 8 ms and 27.6 → 12.0 MB, `agents.sessions` with `since` 71 → 25 ms and 41.7 → 16.5 MB, with `session` 43 → 4.4 ms and 34.3 → 4.2 MB. The first call with `since` after the update writes each older session's new mark once: 0.5 s.

### The first list after a start (agents)

- **Files, not git:** the first list needs the branch and the primary worktree of each worktree that exists. `gitrepo.Branch` reads `HEAD` from the worktree's git directory and `gitrepo.PrimaryRoot` reads `commondir`; git runs only when the files do not say it (a detached head, reftable, a submodule). With one git process or more for each worktree, the first list waited until its 10 s limit on a loaded Mac.
- **Where a slow start went:** the log of the agents plugin has one line for each stage of its start (`agents: start: <stage> took … ms, … ms since the start`) and a line `agents: slow render` for a render that takes 1 s or more, with the part that built the list.

### Work that leaves the interaction (Mac)

- **Launch cache:** `LaunchCache` (the skeleton of the next start) changes in memory with the screens and writes its file 300 ms later on a background queue; the app's quit writes it at once (`flush`). The file of an older app version stays in use, so the first start after an update has a skeleton too; a file that does not decode is dropped.
- **Switcher pictures:** `WindowRouter.keepThumbnail` takes the picture of the key window's workspace when the user has given no input for 1 s and the window changed (an input or a slot update) since the last picture, at most once in 2 s, and when the app goes to the background. The picture is drawn at tile size (`WindowImage.bitmap(scale:)`), not at full size and then made small. The switcher shows the last picture.

## Measure

- **The probe:** `InputLatency` (app) feeds `InteractionTrace` (ClubmateKit) from an event monitor and a run-loop observer, in every build. One sample per input event: `commit` (ms from the event's timestamp to the end of the pass that handled it), `marks` (name, `at`, and `shown`: the end of the pass in which it happened; `screen` is the local state, `slot <name>` a tree that arrived), `stalls` (each later pass over 10 ms in the next 2 s). A sample over the budget goes to the unified log, category `latency`.
- **Day after day:** the same event monitor and observer also time starts, screen opens, sessions, clicks and keys into one file a day, and a wiki page shows what became slower ([Speed](metrics.md)). It has times only, no marks or stalls: use it to see that something changed, and the probe to find out why.
- **Test mode:** `ui.latency` (`cm ui latency`, `testapp.call`) returns the samples and clears them. A transcript on screen has the layout node `<session>/transcript.rows`; its label gives `rows` (rows of the transcript), `live` (row views that exist), `built` and `bodies` (row views configured and row bodies evaluated since the app started), `corrected` (rows whose height changed when they came on screen), `pinned`, and `cost` (for each row kind: count × mean ms to configure and measure one row). `ui present core.delay:<seconds>` holds each answer of the core that long, so the loading state can be looked at.
- **Signposts** (Instruments, subsystem of the app, category Points of Interest): `slot.decode`, `slot.apply`, `transcript.prepare` (never on the main thread; a debug build asserts it), `transcript.apply`, `row.configure`.
- **Guard:** `TestALongTranscriptBuildsOnlyItsRowsOnScreenAndComesBackWhereItWas` (`internal/macui`) has no clock (docs/testing.md rule 2). It checks the structure the rule needs: a transcript of 61 rows has at most 16 live row views, and after a switch away and back the same row is at the same offset. The other rows of the rule are measured, not tested.
- **The bench** is local, on an `-O` build (a Debug build is much slower and says little): a test instance on a scratch repo with 60 worktrees, 150 short sessions and 4 sessions of 40 messages and 40 tool cards (a tree of about 620 KB), driven with `ui.pointer` and `ui.key`, read with `ui.latency`. `CLUBMATE_TEST_PROBES=rows` (passed on by `scripts/test-app.sh`) leaves out the per-node probe views of test mode. The scripts are in clubmate-notes `research/2026-12-07-ui-latency/` (`ab.sh` runs it all; `sw.sh` runs only the switches, `rows600.sh` the 600-row case).

## Numbers

Measured 7 Dec 2026 on the bench above (M5 Pro, load 3–9). "Main" is main at 80743514b with only the probe added (`InputLatency`, `InteractionTrace`, `ui.latency`), run in turn with this branch by the same script, two to four app starts each. Times are medians in ms from the input event.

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

### 8 Dec 2026: the transcript list (#1753)

The same bench, with the workspace on a worktree of the Clubmate repo (56 worktrees) and `CLUBMATE_TEST_PROBES=rows`. "Before" is main at 22a767359; both `-O` builds ran in turn, two app starts each, 16 warm switches for each start (M5 Pro, load 2–6). Medians of a start in ms; a range in brackets is min–max of all switches.

| Session switch (warm) | Before | After |
|---|---|---|
| Content shown, from the click | 177–194 (146–210) | 83–84 (49–92), in the pass of the click |
| Pass of the click | 75–82 | 83–84 |
| Pass that applies the session's fresh tree | 63–109 | 2–3 |
| Longest later pass | 67–89 | 22–23, none of it the transcript |
| Sum of the later passes over 10 ms | 104–140 | 35–37 |
| First show of a session after the app start: content shown | 182–200 | 97–104 |

The step that changed each number: the list and the kept views moved the content into the pass of the click and made the fresh tree's pass small; the text prepared off the main thread removed the height corrections for rows not yet seen (`corrected` stays at its count after the first screen while the user scrolls up), and did not change the pass of the click.

One row, configure and measure (the `cost` counters, the bench's long sessions and a 600-row session):

| Row kind | ms |
|---|---|
| Agent message, prose (6–12 paragraphs) | 0.6–0.9 |
| Folded action line | 0.6–0.9 |
| User message | 1.6–2.0 |
| Offer card | 1.6 |
| "Earlier" button | 2.1 |

A screen is about 8 rows, so about 6 ms; native cells for the two hot row kinds (step 6 of the design) are not needed. The cost follows the screen, not the data: a transcript with 61 rows and one with 601 rows (all "earlier" pages loaded) both have 8 live row views, and the pass of the click is 68 (52–81) and 77 (63–81).

### 8 Dec 2026: an actions group of 50 calls (#1759)

A session with one group of 50 read calls on the worktree of the Clubmate repo, `CLUBMATE_TEST_PROBES=rows`; the transcript is focused with the bar on the group, and `l` unfolds it, `h` folds it (`ui.key`, 10 of each). "Before" is main at 88a6c1e7d; both `-O` builds ran in turn, two app starts each (M5 Pro, load 3–5). Medians of a start in ms from the key; "total" is the pass of the key and every later pass over 10 ms.

| Key | Measure | Before | After |
|---|---|---|---|
| Unfold (l) | total | 71–72 | 36–49 |
| | longest pass | 64–67 | 27–38 |
| Fold (h) | total | 39–45 | 26–38 |
| | longest pass | 26–28 | 14–20 |

An unfold builds about 26 rows (the screen), 0.3 ms each. What is left of a toggle is the window's SwiftUI update (about 20 ms, no transcript view hot in it, #1745) and, when the folded transcript is shorter than the pane, the tile of the new content insets.

### 22 Dec 2026: the command palette

⌘K on a copy of real data (2906 sessions, 2230 tasks, 26 cards, 33 wiki pages, 925 docs), Debug build, load 130–165, `cm ui latency`, ms from the input event to the commit:

| Interaction | Median | Worst |
|---|---|---|
| ⌘K opens with recents and commands (20 times) | 28 | 31 |
| First letter of a text, rows of every kind (20 texts) | 48 | 79 |
| Every letter (99 keys) | 47 | 79 |
| First opening after an app start, then 3 letters | 53 | 57 |

The names are asked for when the window connects, so the first opening has them. A plugin that hangs changes nothing: 40–59 with `backlog` and `wiki` stopped.

Not at the budget yet:

- ⌘K compares the text with every name on the main thread: 47 for a letter with 6100 names. #2248.
- The pass of a session-row click is 50–90 with the content in it. A switch between two empty sessions costs the same, 68 (43–82), so the transcript is 6–15 of it. The rest is the build of the session view outside the transcript (header, composer), the sidebar and the focus: the main SwiftUI graph update is about 65–75 for each switch. #1745.
- Later passes of a switch: the sidebar tree, 11–16; a pass 1 s after the input, 17–22; the switcher picture when it is taken, 58–69 (`WindowRouter.keepThumbnail`). #1745.
- The click on + New shows the new session in its own pass, 60–75 (measured with the tabs, before one plugin was one screen).
- The plugin renders the whole list before it answers a UI event and before it answers "new" (15–125 with 160 sessions), #1747.

The backlog tasks with these numbers are tagged `ui-latency`: #1745 (the pass of the click outside the transcript), #1747 (the plugin's render before the reply), #1748 (the Companion), #1759 (what is left in the transcript list), #1760 (the nightly bench and the lints).

## Add a new interaction

1. Change the local state in the handler, from what the client knows. Send the request after.
2. If the result needs a plugin: show the last tree or a spinner; apply the reply when it comes; undo the local state if the plugin refuses.
3. In the plugin: answer from memory. Put git and file reads in a cache that a background refresh keeps warm, and keep every refusal before the action. Write UI state through `uistate.Store` (`a.saved()`).
4. Do not put a closure or a value that changes with the selection into the environment of a large view tree. Pass an object that the few readers follow.
5. Measure with `cm ui latency` on an `-O` build. A pass over 10 ms is a bug or a backlog task with its number.
