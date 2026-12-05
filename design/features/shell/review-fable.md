# Mac shell — review of the final set (Fable, 5 Dec 2026)

Status: a review for the orchestrator and the user. No code and no other file was changed.

Read: `rules.md`, boards SF-1 … SF-6 (PNG and the captions in each `.dc.html`), `design/shell-brief/brief.md`, `design/shell-brief/focus-rules.md`, `docs/shortcuts.md`, `docs/agents.md`, `docs/sdui-protocol.md`, `docs/nvim-integration.md`, `docs/notifications.md`, `CLAUDE.md`, the `clubmate-ui` skill, `design/tokens/roles.json`, and the Swift and Go code named in each finding. Each finding was checked against the code or the doc line it names. A point I could not check is marked "not checked".

Verdict: the model is good and small. It is not ready for a spec. Three points block it (P0): the model has no place for a thing that is not a session, "the current worktree" loses its meaning, and the scratch screen has no rule when the session and the nvim do not match one to one. Ten more points (P1) each change what is built.

Paths: `App/…`, `Windows/…`, `SDUI/…`, `Ghostty/…` are under `client/Clubmate/`; `ClubmateKit/…` is `client/ClubmateKit/Sources/ClubmateKit/…`.

## P0 — settle before the spec

### P0-1. The main area has no rule for a thing that is not a session

- `rules.md:24` and `:109`: the main screen is the selected session's transcript; "the main pane is always a transcript".
- `rules.md:29`: a plain click on a row "shows the thing on the main screen". For a Backlog task, a Wiki page, a cron job, a trigger or a process these two rulings conflict.
- No board shows a plugin other than Agents picked in the dock. SF-1 board 5 says only "Picking Backlog in the dock is a different thing: that changes the sidebar".
- Today the Agents main pane already shows pages that are not transcripts: a run, a graph, a gate, "How graphs work" (`docs/agents.md:235`), the ask doc page (`docs/agents.md:362`), the open items queue (⌥O, `docs/shortcuts.md:37`).
- Sections with no tree: Neovim and VS Code (`"sidebar": false` in `plugins/editor-nvim/plugin.json:8` and `plugins/editor-vscode/plugin.json:10`); lazygit is a TUI section too (its manifest: not checked). Terminals has `autoNew` (`plugins/terminals/plugin.json:8`).

Fix: the main pane shows **the page of the row picked last in the sidebar** (a session's transcript, a task, a wiki page, a run page). Each plugin keeps its own picked row. Picking a plugin in the dock changes only the sidebar; the main pane changes when the user picks a row. ⌘J, ⌥⌘T and the session keys act for the selected session, also while the main pane shows a task. Draw one board: Backlog picked, a task in the main pane, a session in the split. Line 109 then reads: "⌘W on the main pane makes the split the main pane only when the split holds a thing that has a page of its own (a session, a plugin page)".

### P0-2. "The current worktree" has no meaning after the picker goes

The boards have no title bar, so the worktree picker (`Windows/Workspace/WorkspaceToolbar.swift:5-11`, `WorktreePickerView.swift`, 776 lines) is gone. `rules.md` does not say so, and it does not say what replaces "current". Today these depend on it:

- ⌘N "start the default agent in the current worktree" (`docs/agents.md:508`).
- The group order: "the workspace's home first (… the current worktree)" and the header word "current" (`docs/agents.md` § Session order, § New session in…).
- The phone's `phoneWord` "current on the Mac" (`agents.places`; a store build reads it).
- The Code chat context `code:<root>` (`docs/agents.md:907`), the nvim shown (`plugins/internal/tuihost/host.go:299-304`, `IsCurrent`), `git.worktree-switch` and `git_worktree_switch`.
- Folder actions that live only in the picker: Clean up worktrees…, Add repos…, Remove from workspace…, Reveal in Finder, "show N stale" (`docs/shortcuts.md:141-149`).

Fix: no folder is "switched" on the Mac any more. "Home" is the folder's own checkout and never changes. ⌘N starts in the worktree of the selected session (the home when none is selected). `phoneWord` keeps its field and says "home". `git_worktree_switch` becomes an offer card (rule 6) or is refused with a clear text. The folder actions move to the menu of the worktree row and to ⌘K; draw the row menu.

### P0-3. The scratch screen is keyed by session, the nvim by worktree; three entries have no rule

`rules.md:30-34` defines the scratch screen only as "the selected session's". These cases have no answer:

1. **A worktree-level entry.** A click on the nvim mark of a worktree with three sessions (`rules.md:38`: "a click on a mark shows it"): whose chat column? The same for Wiki's Edit (E), Backlog's attachments, a graph step's "Full output" (o), `clubmate` CLI `editor.open`, a dropped file.
2. **A selected thing with no nvim.** On the scratch screen the user picks a session whose worktree has no running nvim (drawer click, ⌃⌘↓, ⌃⌘J, a notification). `rules.md:34` lets an nvim start only on ⌘J or the start mark. SF-2 board 6 draws only "just after ⌘J".
3. **A selected thing with no worktree or no pair.** A run page, a gate page, a session whose worktree a landing removed, a closed session, a service session.

Fix: the scratch screen belongs to the **worktree**; its chat column shows the selected session when that session is in this worktree, else the session shown there last, else the session picker that the Code chat panel has today (`docs/agents.md:909-915`). Case 2: the nvim pane says "nvim is not running · ↩ Start" and the chat column works. Case 3: ⌘J is disabled, and the status line says why ("No worktree for this page").

## P1 — each changes what is built

### P1-1. The "Needs you" block does not match what the app and the phone do today

- `rules.md:37`: "newest first", at most 4 rows, "The tree's 'Needs you' chip and group are gone; 'All' and 'Running' stay".
- Today there are no chips at all: "There is no filter: the Mac and the phone show the whole tree" (`docs/agents.md:308`; ruling `design/features/sessions-declutter/rules.md:24`, the user's own pick; `docs/shortcuts.md:168`). The boards draw "All 9 · Running 1" as if it stayed. This brings back a filter the user removed.
- Today the tree already has this block: the "Needs you inbox" of mirror rows, **longest waiting first**, then an "Open" section for open items (`docs/agents.md:328`). The plugin decides membership and order (`inboxKey`), and the phone draws the same (`CompanionKit/AgentsTree.swift:102`). ⌃⌘J is "oldest first" too (`docs/shortcuts.md:38`).
- The design drops the "Open" section and does not say so. ⌥O (open items queue "in the main pane") has no place either.
- `CLAUDE.md`: grouping, headers and counts are the same on the Mac and the phone. Newest first, a cap of 4 and no "Open" section on the Mac only breaks that rule.

Fix: the block is a new look of today's inbox, not a new rule. Keep the plugin's `inboxKey` order (oldest first), keep the "Open" section under it (same cap), remove the chips from the boards. The cap "4, then N more" is a Mac layout value; send it from the plugin as a field of the tree so the phone can take it later. The home row keeps `↑ asks` (`docs/agents.md` § Row words).

### P1-2. The split has no rule for a thing that belongs to one session

- Today the aside column follows the selected session (`ClubmateKit/WorkspaceUIStore.swift:318-320`; `docs/sdui-protocol.md:666`). The Tour pane (⇧⌘M) uses the same slot (`Windows/Workspace/WorkspaceLayout.swift:172`).
- New: the split is a window-level place. Cases with no answer: (a) the split holds A's aside and the user selects C: A's aside stays beside C? (b) ⌘\ in a session that is itself in the split: "opens in the split" replaces its own parent. (c) ⌘\ in the scratch chat column: the aside replaces the chat column, so the parent goes off screen. (d) ⌥Q (ask doc page) and ⌘I (context) of the session in a 360–440 pt split: `AskDocAside.stacked` needs 990 pt (`ClubmateKit/AskDocLayout.swift:4`).
- `docs/shortcuts.md:406`: "⌘W doesn't close an aside"; its × closes it for good (⌥⌘⌫, "Close without sending?"). `rules.md:27`: "⌘W in the split, or its ×" closes the split. One × with two meanings.

Fix: an aside, the Tour and the ask page are **bound** split content: they show only beside their parent in the main pane and hide (not close) when another session is selected; they come back with the parent. A session, a terminal, an nvim and a plugin page are **free** content and stay. ⌘\ works only for the session in the main pane; in the split's session and in the scratch chat column it first makes that session the main one (the user's own key, so rule 2 holds). ⌘W and the split's × only hide; the aside keeps its own "Close aside" in ••• with ⌥⌘⌫.

### P1-3. ⌘J acts for the selected session, not for the pane that has the keys

`rules.md:30`, `:66`. With session B in the split and the keys in B, ⌘J shows A's pair. The user looks at B and gets A's nvim.

Fix: ⌘J acts for the session in the pane with the keys; when that pane is not a session, for the selected session. When it acts for B, B becomes the selected session.

### P1-4. Two user paths have no key

`clubmate-ui` skill: "every action reachable by keyboard" (`.claude/skills/clubmate-ui/SKILL.md:53`).

- **Into the split.** Only ⌥-click (`rules.md:72`). Rule 3 says "a click or ↩ … with ⌥", but the key table has no ⌥↩. Also no key for: the nvim and terminal marks, "N more", "Move to More", the "N need you" list.
- **Between nvim (or a terminal) and the chat.** The ⌥⌘ arrows, Esc and ⌃H ⌃L come from a key monitor that never runs while a terminal or nvim has the focus (`SDUI/KeyMonitor.swift:100`). ⌘B from nvim hides the chat when it is shown (`ClubmateKit/WorkspaceUIStore.swift:348-353`). So on the scratch screen, the main use of this design, no key moves the keys from nvim to the chat column and back. The same in the split with a terminal: the only ways out are ⌘W and ⌥⌘T, and both hide it.

Fix: ⌥↩ on a tree row, and in ⌘K, puts the row in the split. Make ⌥⌘← and ⌥⌘→ menu keys (they then work over nvim and terminals, like ⌘J): the pane to the left, the pane to the right; at the left edge, the sidebar. ⌘B on the scratch screen: chat hidden → show and focus; shown without the keys → focus; shown with the keys → back to nvim. A separate "hide chat" is the column's own button.

### P1-5. Keys marked "in use, same meaning" whose meaning comes from the section today

| Key | Today (evidence) | Missing in `rules.md` |
|---|---|---|
| ⌘N | New item of the current section: a session, a terminal, a Backlog task field, an agent for Cron or Triggers (`docs/shortcuts.md:22`; `App/ClubmateApp.swift:307-310`) | What ⌘N does while Backlog's tree is picked. And the sidebar header has a + and the dock has "New": two + in one sidebar |
| ⌘B | Toggle Chat in Code and Wiki (`docs/shortcuts.md:30`) | The Wiki chat panel: kept or dropped? On the scratch screen: see P1-4 |
| ⌃⌘S | Drawer only in Agents and under 900 pt (`docs/shortcuts.md:31`; `WorkspaceUIStore.swift:296-298`) | New limit 1000 pt and every plugin; ⌘1…⌘9 while the sidebar is hidden or a drawer (does the drawer open?) |
| ⌥⌘ arrows, Esc chain, ⌃H ⌃L | Two columns, main and aside, hard-coded (`ClubmateKit/AgentsKeys.swift:5-7`; `SDUI/Agents/AgentsFocus.swift:122`); Esc from the transcript opens the tree, and under the drawer rule it opens the drawer (`AgentsFocus.swift:20-22`) | Esc Esc in the scratch chat column would open the drawer over nvim. The split's session: where does Esc from its transcript go? |
| ⌃⌘↑ ⌃⌘↓ ⌃⌘1…9 ⌃⌘J ⌥O | Enabled only when the section is Agents (`App/ClubmateApp.swift:239-260`, `290-296`) | They must work with any plugin picked and on the scratch screen. A step onto the session that is in the split: focus goes to the split (as a click), or the main pane changes? |
| ⌘W | The Terminals section, the popup, VS Code, a window with no workspace (`docs/shortcuts.md:27`, `:55`, `:536`) | ⌘W on the scratch screen (nvim or the chat has the keys), in the sidebar, in a VS Code page |

Fix: the spec has one row per key with "where it acts" in the new terms (pane with the keys / selected session / picked plugin). My picks: ⌘N = a new session always, and the picked plugin's own "new" only while its tree has the keys; ⌘W on the scratch screen does nothing; Esc from a transcript goes to the tree only when the sidebar is on screen, else it stays.

### P1-6. Things on screen today that the boards drop and no ruling names

| Thing | Today | In the set |
|---|---|---|
| Notifications bell with its count, ⇧⌘I popover | `WorkspaceToolbar.swift:26-44` | Not drawn. No title bar is left to hold it |
| Workspaces button with the unread count of the other workspaces | `WorkspaceToolbar.swift:47-60` | The dock's switcher is drawn with no badge |
| Docked rows of the Agents sidebar: Service, Land gates (with its count), Graphs | `plugins/agents/dockrows.go:13-15`, `84-106`; `docs/shortcuts.md:155` | Service is drawn as a tree row. Land gates and Graphs: not drawn. A dock under docked rows gives two docks at one foot |
| Status line: the mic button, TREE / READ / TYPE, the core dot, usage, Pair iPhone, the section's status slot | `Windows/StatusBar.swift:34-43`, `64-68`, `73-91`. The status slot holds "Send review" (`plugins/editor-nvim/view.go:97`) | The right part shows only Awake, ⌘/ keys, ⌘K. The user ruled on the left part only |
| Flashed notes and the which-key line ("↓ N new · G", "g → …", "Nothing runs here") | Status line, `docs/shortcuts.md:620` | Not said where they go |
| Drag to reorder sections, reset | `WorkspaceLayout.swift:35-36` | Right-click "Move left / Move right" only (SF-3); no reset |

Fix: one table in the spec, "today → new home", for each row above. My picks: the bell goes next to the search icon in the sidebar header, and into the status line while the sidebar is hidden; the mic and Pair iPhone stay in the status line's right part; the status slot of the pane with the keys shows in the right part (so "Send review ⌘↩" stays); notes and which-key lines take the empty left part for 4 s; Land gates and Graphs stay rows inside the Agents tree, above the dock, with a 1 pt rule between.

### P1-7. Rule 6 ("offered") changes agent tools; the set treats it as a Mac layout rule

- It changes what agent tools do and return. By tool name (each one to check in its `plugin.json`): `editor_open`, `editor_reveal`, `editor_quickfix`, `editor_nvim_review`, `editor_nvim_terminal`, `terminal_new`, `ui_focus`, `git_worktree_switch`, `git_worktree_new` with `switch`, `browser_handoff`. `CLAUDE.md`: `plugin.json` `description` and `details`, the `docs/*.md` section and `internal/mcp/clubmate.md` change in the same commit.
- `browser_handoff` blocks until Done and returns `done` or `no-human` (`docs/browser.md:22`, `:77`). "Replies `offered`" breaks its contract: the agent goes on with no sign-in.
- The offer is a new card in the transcript. The phone reads the transcript, so "the Mac ↔ phone protocol does not change" (`rules.md:3`) is true only if a store build skips a card kind it does not know. Not checked for the native iPhone transcript.
- `rules.md:55` says "Nothing opens and no focus moves" and, in the same rule, "a doc that opens at once". The condition is missing: at once only when the caller's pane has the keys (`focus-rules.md` case 21; today `docs/agents.md:626` says "the session selected on the Mac").
- An automatic handoff moves the Mac to the successor (`docs/agents.md:26`). That is a selection change with no user action. `focus-rules.md` case 24 kept it; `rules.md` does not carry it. Missing: the handed-off session is in the split, or is the scratch chat column.

Fix: a spec section "Offers" with one row per tool: what it does before the user's key, what it returns, what the card's key does. `browser_handoff` keeps blocking: the card says "Take over ↩", the window comes to the front on that key, and the timeout still returns `no-human`. Add the card as a new entry kind and add a store-contract test. Write the doc condition and the handoff case into the focus rules.

### P1-8. "What the user looks at" is one section and one session today; plugins decide by it

- The core keeps `section` per workspace and publishes `ui.section` (`docs/sdui-protocol.md:744`). Plugins read it: `plugins/agents/ui.go:576`, `plugins/agents/graphs/live.go:65`, `plugins/wiki/ui.go:215`, `:674`, `plugins/processes/state.go:106`.
- Banners, "handled" and the doc gate use "the session selected in the sidebar" (`docs/notifications.md:25`; `docs/agents.md:626`).
- New: up to three things are on screen (main, split, scratch column), and the selected session can be off screen (the scratch screen with a terminal in place of the chat, SF-3).
- `CLAUDE.md`: what a notification means is decided once in the plugin; the Mac does not re-derive it.

Fix: the Mac reports "on screen" as a set and "has the keys" as one value (an added field in the UI state; `section` stays and holds the picked plugin). The plugins move from "selected" to "on screen" for banners and "handled", and to "has the keys" for docs. `docs/notifications.md` and `docs/agents.md` change in the same commit.

### P1-9. Terminals: ownership, end of life and the toggle

- "A terminal belongs to the worktree" (`rules.md:35`). The plugin stores a title and a start `cwd` only (`plugins/terminals/main.go:39-40`, `379-380`). The rule for an old terminal, for a terminal that did `cd`, and for the Home workspace (no git) is missing.
- ⌘W and ⌥⌘T only hide. No rule ends a terminal. Today ⌘W closes it and asks first while a process runs (`App/ClubmateApp.swift:329-338`). The mark's count can only grow.
- ⌥⌘T "show or hide": when the split shows the terminal of worktree X and the selected session is in Y, does ⌥⌘T hide X's or show Y's?
- The Terminals list (rename, restart, a terminal an agent made with `terminal_new`) has no place: "No slot for nvim, terminals" (`rules.md:39`).

Fix: a terminal belongs to the worktree that holds its start `cwd` (the folder when there is no git; the plugin sends the field). ⌥⌘T: the terminal of the selected session's worktree is in front → hide; else show it (replacing another worktree's). The short list on the mark (SF-3) is the Terminals list: it opens for one terminal too, and has rename, restart and close; ⌥⌘⌫ closes the terminal that has the keys and asks while a process runs.

### P1-10. Restart and "what is kept per what" are not defined

- `rules.md:44`: the selected session, the split and the screen come back. SF-2: "Going back to a session shows its pair as it was left" and "Selecting a session never changes the screen". So the screen is per window, but the pair's state is per session or per worktree. Not said: the split's width, the chat column's width (one `chatWidth` today), terminal in place of chat, chat hidden.
- An nvim that was in the main screen's split at quit: `rules.md:44` starts an nvim only "when its scratch screen is in front, else on ⌘J", and ⌘J moves it out of the split.
- `CLAUDE.md`: state a user relies on survives a restart, with a test.

Fix: per window: the screen, the picked plugin, the split's content and width. Per worktree: chat or terminal in the scratch column, the column's width, chat hidden. After a restart an nvim in the split shows "↩ Start" in the split. Stored through `ui.state.patch` as today.

## P2

| # | Finding | Evidence | Fix |
|---|---|---|---|
| 1 | ⌘1…⌘9 reach "only the slots shown". The count of slots follows the sidebar's width, so ⌘5 works or not by width | `rules.md:68`; sidebar 200…320 pt, `Windows/Workspace/WorkspacePanes.swift:61` | ⌘N picks the Nth plugin of the dock order, More included |
| 2 | Three width limits change with no note: drawer 900 → 1000, chat stacked 1100 → 1000, ask page 990 | `ClubmateKit/AppSettings.swift:34`, `:54`; `AskDocLayout.swift:4` | State each new limit in the spec; keep 1100 for the stacked chat (at 1000 the nvim is 608 pt wide) |
| 3 | At 1280 the scratch nvim is 864 pt, under the 900 pt limit, so a review is always in the one-pane layout there. SF-2 draws it so, but no rule says the two-pane diff needs ⌘B | `ClubmateKit/AppSettings.swift:12-20`; `docs/sdui-protocol.md:317` | Say it; or lower the review limit to 860 |
| 4 | The boards say a 256 pt sidebar; the default is 248 | `WorkspacePanes.swift:61` | Keep 248 or change the default on purpose |
| 5 | ⌘J while the popped-out doc window is the key window | `App/ClubmateApp.swift:128-129`, `194-196`; `ClubmateKit/PopupKeys.swift` | ⌘J is off there. `PopupKeys` and its tests move to ⇧⌘J |
| 6 | ⌥-click on the selected session (it would leave the main pane) | `rules.md:26`, rule 4 | Swap the main pane and the split |
| 7 | ⌘W on the main pane changes the selected session. It reads as "close" and does "promote" | `rules.md:28` | Keep it, and flash "Now: ‹title›" in the status line |
| 8 | The scratch chat column's header has no Stop, Context or Review changes; today's chat panel has Stop and ⌘I | SF-2, SF-5; `docs/agents.md:917` | Stop while a turn runs; ⌘I as today; the rest stay on the main screen |
| 9 | VS Code (a section, off by default) and lazygit have no place. VS Code takes ⌘W ⌘N ⌘O ⌘P itself | `docs/shortcuts.md:536-539`; `plugins/editor-vscode/plugin.json:10` | Both are plugin pages (P0-1). The scratch editor is nvim only in this version |
| 10 | A doc cannot go in the split; it stays a popup over the workspace. On the scratch screen it covers nvim | `rules.md:25`, `:55` | Keep the popup now; add "doc in the split" to the backlog |
| 11 | `rules.md:48` keeps the tab-model cases table "where it still fits" | `focus-rules.md` § 2 | Replace it with the table below |
| 12 | ⌥⌘T is the usual macOS key for Show/Hide Toolbar. The app has no such menu item (no `ToolbarCommands` in `client/Clubmate`). Ghostty's own default for it: not checked; a menu key wins over the terminal because `TerminalSurfaceView` has no `performKeyEquivalent` | `Ghostty/TerminalSurfaceView.swift:280-287` | Keep ⌥⌘T |

## Cases with no answer now (replaces `focus-rules.md` § 2 for this model)

Cases that `rules.md` answers are left out. "Pick" is my proposal.

| # | Event | Open point | Pick |
|---|---|---|---|
| 1 | Plain click or ↩ on a row of another plugin (task, page, job) | P0-1 | Its page in the main pane; the keys go there |
| 2 | Plain click on a row while the scratch screen is in front (drawer) and the row is not a session | Does the screen change to main? | Yes: the user's own click; the main screen shows the page |
| 3 | ⌥-click or ⌥↩ on a row while the scratch screen is in front | The scratch "split" is the chat column | It replaces the chat column; ⌘B brings the chat back. Not for a second nvim |
| 4 | ⌥-click on the selected session | P2-6 | Swap |
| 5 | Select another session while the split holds an aside, the Tour or an ask page | P1-2 | Bound content hides and comes back with its parent |
| 6 | ⌘\ in the split's session or in the scratch chat column | P1-2 | That session becomes the main one first |
| 7 | ⌘J with the keys in the split's session | P1-3 | That session's pair; it becomes selected |
| 8 | ⌘J on a run, gate or task page, or a session with no worktree | P0-3 | Disabled, with a reason in the status line |
| 9 | Select a session on the scratch screen; its worktree has no running nvim | P0-3 | "nvim is not running · ↩ Start"; the chat works |
| 10 | A click on a worktree's nvim mark; the worktree has several sessions or none | P0-3 | The scratch screen of the worktree; chat = the session shown there last, else the picker |
| 11 | ⌃⌘↓ ⌃⌘↑ ⌃⌘1…9 ⌃⌘J land on the session that is in the split | P1-5 | As a plain click: the keys go to the split |
| 12 | The same keys while the main pane shows a task or a page | P0-1 | The session shows in the main pane |
| 13 | ⌘1…⌘9 while the sidebar is hidden, a drawer, or on the scratch screen | P1-5 | The drawer opens on that plugin's tree |
| 14 | Esc from the transcript while the sidebar is hidden or the scratch screen is in front | P1-5 | Stay; no drawer opens |
| 15 | ⌘W on the scratch screen; ⌘W while the sidebar has the keys | P1-5 | Nothing |
| 16 | ⌥⌘T while the split shows another worktree's terminal | P1-9 | Show the selected session's worktree terminal |
| 17 | A terminal or an nvim ends by itself; the plugin or the core restarts | `focus-rules.md` case 25, not carried | The pane stays and says "exited · ↩ Restart"; the mark goes |
| 18 | A session is handed off, closes, or a landing removes its worktree, while it is selected, in the split, or its scratch screen is in front | `focus-rules.md` case 24, not carried | The successor shows in the same place. A closed session says "closed". A removed worktree: the scratch screen goes back to main with a note |
| 19 | A permission or a question for the selected session while a terminal covers its chat on the scratch screen | The session is selected but not on screen | Marks only: the status line count and the sidebar; no pane opens |
| 20 | An agent's doc; the caller is on screen but another pane has the keys | P1-7 | The doc waits as a card |
| 21 | A notification click or a voice command for a session, on the scratch screen | It is the user's action | Select it; the screen stays scratch (case 9 applies) |
| 22 | Restart with an nvim in the split | P1-10 | "↩ Start" in the split |
| 23 | Under 1000 pt: the split covers the main pane and the user selects another session | Which pane is in front? | The main pane comes to the front; the split's content stays for ⌥⌘→ |
| 24 | The "Needs you" block grows or goes while the pointer is over the sidebar | Today's `hold` covers only the tree (`docs/agents.md` § Session order) | The block is in the same hold |

## Keys: `rules.md` against `docs/shortcuts.md` and the handlers

| Key | Check | Result |
|---|---|---|
| ⌘J | `AppShortcuts.switchPopupFocus` is `cmd+j`, a menu key (`ClubmateKit/Shortcuts.swift:54`; `App/ClubmateApp.swift:194-196`) | Free to move. Open: P1-3, P2-5 |
| ⇧⌘J | Not in `docs/shortcuts.md`; no binding in `client`, `plugins`, `nvim-distro` (only two tests name it) | Free. It is one modifier from ⌃⇧⌘J (previous that needs you) |
| ⌘1…⌘9 | The Section menu (`App/ClubmateApp.swift:275-281`); locked in Settings → Shortcuts (`docs/shortcuts.md:13`) | Can move. Open: P2-1, case 13. The Companion uses ⌘1…⌘4 for its tabs: the same idea |
| ⌥⌘T, ⇧⌥⌘T | No binding found in the repo | Free. They must be menu keys to work from nvim. P2-12 |
| ⌘W | `CloseKeyOwner` and `closeTerminal` (`App/ClubmateApp.swift:88-121`, `329-338`); Ghostty's ⌘W is unbound (`Ghostty/GhosttyApp.swift:181`) | Works from nvim and terminals. Open: P1-5, P1-9 |
| ⌃⌘S | Menu key (`Shortcuts.swift:58`) | Meaning grows: P1-5 |
| ⌃⌘1…9, ⌃⌘↑↓, ⌃⌘J, ⌃⇧⌘J | Menu keys, gated by section | P1-5 |
| ⌘\, ⇧⌘\ | A transcript key and a plugin button key, not menu keys (`docs/shortcuts.md:289`, `:398`) | They do not work from nvim or a terminal. Open: P1-2 |
| ⌥⌘ arrows | Key monitor; off while a terminal has the focus (`SDUI/KeyMonitor.swift:100`) | Not "same meaning": P1-4 |
| ⌘B | Menu key; hides the chat when it is shown | Not "same meaning": P1-4, P1-5 |
| ⌘K, ⌘N, ⌃⌘N, ⌘, ⌥⌘A ⌘/ | As listed | ⌘N: P1-5. ⌘/ is an Agents key monitor today, so it does nothing from nvim |
| ⌥↩ in a tree | Not in `rules.md` | Add (P1-4). Free in trees (`docs/shortcuts.md:151-170`) |

nvim and terminals: every key above that is a menu key shadows the same chord in nvim and in a TUI. New shadows: ⌥⌘T, ⇧⌥⌘T, ⇧⌘J, and ⌥⌘← ⌥⌘→ if P1-4 is taken. No key of the bundled nvim table uses them (`docs/shortcuts.md` § nvim).

## `CLAUDE.md` rules

| Rule | State |
|---|---|
| `needsYou` is decided in the plugin | Holds for membership. The order, the cap and the lost "Open" section do not: P1-1. The status line's "N need you" list must draw the plugin's rows in the plugin's order |
| Only the user's action moves selection, focus or section | Holds as written. Not carried: the automatic handoff (P1-7), cases 17–21 |
| The same behaviour on the Mac and the phone | Breaks in P1-1. Asides and transcript folding do not change |
| SDUI for plugin screens | Holds if the block, the row marks and the dock's "needs you" dot are fields the plugin sends. The marks' four tones mix plugin facts (runs, count) with client facts (in front, has the keys): the spec must say which side owns which |
| Store builds | Holds if the offer card (P1-7) and `phoneWord` (P0-2) only add. Needs a store-contract test |
| Agent-visible command texts | Rule 6 changes ten tools: P1-7 |
| State survives a restart | P1-10 |
| `docs/shortcuts.md` in the same commit | Four changed keys and two new ones; most rows of "App and windows" name a section and need new text |

## Build risk — the five hardest parts, and what the spec must settle first

1. **Several live terminal surfaces, and moving one.** A window has one `SurfaceDeck` that shows one surface (`Ghostty/SurfaceDeck.swift:101`; "one terminal per window", `SDUI/SurfaceHost.swift:19`). The scratch screen needs two at once (nvim and a terminal), and ⌘J moves an nvim between the split and the scratch screen. Settle: one deck per pane or one deck that places many views; a surface stays mounted while hidden (so ⌘J is instant and nvim does not redraw); the review layout must not flip between one pane and two panes on each move (P2-3).
2. **More than one session on screen from the agents plugin.** The plugin keeps one selected session per workspace and renders `agents.main` and `agents.aside` (`plugins/agents/ui.go:833-861`). The new model needs the main session, a second session in the split and the scratch chat column. Settle: a slot per pane with the session as a parameter (the SDUI v2 screens that Cron already has, `plugins/cron/plugin.json:17`) or more fixed slots; who owns "selected"; drafts and the transcript cursor per pane; the linked chips for a chat that is no longer `editor-nvim.chat`.
3. **The focus and key layer is built on sections and two columns.** `AgentsColumn` is main or aside (`ClubmateKit/AgentsKeys.swift:5-7`), the Esc chain runs only when the section is Agents (`AgentsKeys.swift:151-153`), focus is kept per section (`WorkspaceUIStore.swift:459-468`), and the menu keys are gated by `selectedSection`. Settle: one pane model (sidebar, main, split, scratch editor, scratch column) with one "has the keys" value that the menu keys, the monitors and the accent edge all read; which monitors run over terminals.
4. **Window chrome.** Today the window has a system toolbar (`.windowToolbarStyle(.unifiedCompact)`, `App/ClubmateApp.swift:46`; `FullScreenTitlebar.swift`). The boards put the traffic lights in the first pane's header, which is the sidebar, the main pane or nvim by state, over 80 % glass with opaque rounded panes and an 8 pt gap. Settle: hidden title bar with full-size content; where the window drags from; full screen; rounded corners and the drawer's scrim over a Metal terminal view (not checked: a SwiftUI overlay above the Ghostty surface with a blur).
5. **Per-worktree state across plugins and the Mac.** nvim is already one per worktree in the plugin (`plugins/internal/tuihost/instance.go:26-29`; `ARCHITECTURE.md:75`), but the Mac shows only the "current" one (`host.go:299-304`). Terminals have no worktree (P1-9). The row marks need the nvim and terminal facts in the agents tree and the "in front / has the keys" facts from the Mac. Settle: P0-2 first; then the fields each plugin sends, and the migration of stored UI state (`sectionOrder`, `sidebarHidden`, `chatHidden`, `section`), the test-app node ids and the nightly design-check boards, which are all named by section.

Order: P0-1, P0-2 and P0-3 change the data model of items 2 and 5, so the spec starts there.

## Questions only the user can answer

1. **A Backlog task, a Wiki page or a run page: where does a plain click show it?** Pick: in the main pane, in place of the transcript; the session stays selected for ⌘J and ⌥⌘T (P0-1).
2. **The worktree picker goes. Where does ⌘N start a session, and where do Clean up worktrees… and Add repos… live?** Pick: ⌘N in the selected session's worktree; folder actions in the worktree row's menu and ⌘K (P0-2).
3. **The "Needs you" block: newest first with no "Open" section (the boards), or today's order (longest waiting first, then "Open"), the same as the phone?** Pick: today's order and the "Open" section; no "All / Running" chips, as you ruled in sessions-declutter (P1-1).
4. **An aside when you select another session: does it stay in the split, or hide and come back with its parent?** Pick: hide and come back (P1-2).
5. **⌘J with the keys in the split's session: that session's pair, or the selected session's?** Pick: that session's pair (P1-3).
6. **The status line and the old toolbar: where do the bell, the mic, Pair iPhone and "Send review" go?** Pick: the bell in the sidebar header; the mic, Pair iPhone and the status slot of the pane with the keys in the right part of the status line (P1-6).
