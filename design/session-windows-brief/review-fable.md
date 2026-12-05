# Session windows — design review (Fable, 5 Dec 2026)

Reviewed: `brief.md` § Round 2, the round-2 rulings, `design/features/session-windows/rules.md`, boards F-1 … F-6, `rex-language.md`, `design/language/`, the `clubmate-ui` skill, `docs/shortcuts.md`, `docs/agents.md`, `docs/nvim-integration.md`, `docs/tui-plugins.md`, `docs/notifications.md`, and the code named in each finding. No code was changed.

## Summary

- The look, the link rule and close-versus-quit are consistent between the rulings, `rules.md` and the boards. The model is buildable.
- The rules stop at the card. They do not say how today's actions that start, move or focus nvim (agent tools, Review changes, the title picker, the rail) work when an nvim can be in another window. Findings H1–H3.
- A chat card has no defined identity (chat panel or Agents pane) and no states for a session that closes, is handed off or is deleted. Finding H4.
- The largest build risk: every session view and every nvim view is one per workspace today. Cards need one view per card. Findings H5–H7.
- Scope: 14 new keys, 6 link states, drag and history for a goal of "N pairs". A two-step build gives the goal after step 1. Finding M12, the user's decision.

Severity: **High** = decide before the design doc; **Medium** = decide in the design doc; **Low** = fix in passing.

## Findings

### H1 · High · Contradiction · An agent starts and moves nvim today
- **Where:** `rules.md` rows "nvim start" and "Not the user"; `docs/nvim-integration.md` § Review changes; `plugins/editor-nvim/plugin.json`.
- **What:** The rules say an agent never starts an nvim, opens no card and takes no focus. Today the agent tool `editor_nvim_review` "moves the editor at once (Code section, that worktree, the review tab current), because the user asked the agent for it". `editor_open` starts Neovim "if needed" and can switch the folder's worktree. `editor_quickfix` shows the Neovim section.
- **Fix:** Rule it. An agent call counts as the user's action only when the calling session is in a card of the key window (the same idea as the doc gate, `docs/agents.md` § Gates, "A doc opens only on the session you look at"). Then the editor card opens beside that chat card. In all other cases: no start, no move, no focus; the transcript keeps a card with "Open review ⌘R" and the tool reply says `queued`. Update the `plugin.json` texts and the docs in the same commit.

### H2 · High · Gap · No target window for "Review changes", "Open review", "Full diff", "Open in nvim"
- **Where:** `rules.md` row "nvim start"; `docs/nvim-integration.md` § Review changes; `docs/shortcuts.md` (⌘R, ⌘D, gf).
- **What:** The rules list these actions only as things that start an nvim. Today each one switches the folder to the session's worktree and shows the Code section. That changes the workspace's current worktree, which is one value per workspace. An action in window 2 would thus change the main window's Code.
- **Fix:** One rule: (1) the nvim is shown in a card: go to that card; (2) it is not shown and the action came from a chat card: open the editor card beside that chat, the current worktree does not change; (3) the action came from the Agents section: as today.

### H3 · High · Contradiction · Showing Code against "one nvim in one card"
- **Where:** `rules.md` rows "Code", "One place"; F-1, F-2 e.
- **What:** Code "is the layout of the current worktree" and "showing Code starts that nvim". The rules do not say what Code shows when that nvim is in a card of another window. If Code takes it, each ⌘-section switch and each title-picker switch moves an nvim out of the window where the user put it. The rules also do not say if the split of F-1 belongs to the window or to the worktree when the title picker changes the worktree.
- **Fix:** Showing Code never moves an nvim. Its editor card then shows the F-2 e placeholder ("shown in ‹window› · Go to it · Bring it here ⌥⌘E"). Only ⌥⌘E, the split picker and a drag move an nvim. Store the Code layout per (workspace, worktree); the title picker changes the full layout.

### H4 · High · Gap · What a chat card is, and its end states
- **Where:** `rules.md` rows "Session pick", "Close a card"; `docs/agents.md` § Chat panel, § What agents can do (Selection); `docs/shortcuts.md` § Ergonomics notes.
- **What:** Two session views exist today. The chat panel has the picker (⌘[ All sessions), Esc stops the turn, no header actions. The Agents main pane has Esc = step out, the transcript cursor, asides, the ask doc page, Review changes. The rules do not say which one a chat card is. The row "Session pick" says a pick exists; "a chat card is one agent session" says it does not. No board shows a card whose session is closed (today the panel shows the picker), handed off (today the Mac follows to the successor) or deleted.
- **Fix:** A chat card is the chat panel's tree bound to a session: same subset, same keys, ⌘[ opens the picker in the card and a pick replaces the card's session. Closed session: the picker with its suggestion. Handoff: the card follows to the successor. Deleted: the card closes. Asides, the ask doc page and the open items queue stay in Agents. Add one board with these states.

### H5 · High · Implementation · One view per workspace today
- **Where:** `docs/agents.md` § Chat panel (`{session, picking}` under `chat/<workspace>`, slot `editor-nvim.chat`), § Long transcripts ("the plugin keeps the first row shown per session"); `agents.main` draws the selected session; `rules.md` § What the plugin decides.
- **What:** N chat cards need N instances of the session view, each with its own view state (first row shown, picker, context detail, focus). `rules.md` says the core works out the link, but the plugin builds the chips (`ctx/file`, `ctx/review`) and attaches the file at Send, so the plugin must know the link per card.
- **Fix:** Use the SDUI v2 screens (`internal/sdui/screens.go`: one instance per workspace, route and params) with the session and the card as params. The Mac sends the linked editor root (or none) with the card. Keep `agents.main`, `editor-nvim.chat` and `wiki.chat` as they are, so the iPad and store builds read what they read now. Check this plan before the design doc.

### H6 · High · Implementation · nvim lifetime against `tuihost`
- **Where:** `plugins/internal/tuihost/lifecycle.go` (`Exited`, `autoRestartGuard`); `docs/tui-plugins.md`; `ARCHITECTURE.md` (`clubmate-session`); `rules.md` rows "nvim stop", "Quit nvim".
- **What:** Today a program that ends in the current root starts again at once (a second end within 10 s shows "exited" with Restart). So `:qa` restarts nvim; the rules say it closes the card. "Current root" is one per workspace folder; the rules need many shown roots. `:qa` typed in nvim cannot show the app's sheet: nvim refuses by itself with unsaved buffers, and `:qa!` discards. An nvim survives an app and a core restart, so "running, not shown" nvims stay until the Mac restarts, each with its own LSP servers. No board shows a crash.
- **Fix:** Replace "current root" by "roots that have a card". A quit by the user closes the card. A crash keeps the card with "nvim exited (code N) · Restart" (the view exists) and never restarts in a loop. Say in the rules that `:qa` shows nvim's own message, or add a quit hook in the distribution. Show the count of nvims that run with no card in the status line, with Quit in its menu, because Code has no sidebar by default.

### H7 · High · Gap · Card windows in the window model, and restore
- **Where:** `client/ClubmateKit/Sources/ClubmateKit/WindowLayout.swift`, `client/Clubmate/App/WindowRouter.swift` (`moveToNewWindow`, `restore`); `rules.md` row "Other windows".
- **What:** Today a window holds workspaces and shows one; a workspace is in one window. The rules do not say: if a card window belongs to one workspace, if cards of two workspaces can mix, what ⌃⌘←/→, ⌃⌘W, ⌘1…⌘9, ⌘N and ⌃⌘N do there, and what happens when the workspace closes. Windows are restored from `windowLayout`; the card layout (splits, sizes, pin, zoom) has no store and no rule. Restore also meets "an nvim starts only by the user's action".
- **Fix:** A card window belongs to one workspace and closes with it. Workspace and section keys act on the main window or show a status note. ⌘N starts a session on the focused card's worktree as a card beside it and does not change the selection in Agents. Store the card layout in the client next to `windowLayout`. On restore, an nvim that still runs attaches again; one that does not run starts only for the key window, other cards show "nvim is not running · ↩ Start".

### M1 · Medium · Contradiction · "Never two cards for one"
- **Where:** `rules.md` § What the plugin decides (Kind, object) against row "One place"; F-2 e.
- **What:** The placeholder is a second card for the same editor. A session can also show in the Agents main pane or the Wiki chat and in a chat card of another window at the same time.
- **Fix:** "One live card per object; an nvim can have placeholder cards; the Agents pane and the Wiki chat are not cards."

### M2 · Medium · Contradiction · Three keys marked "in use, same meaning" change meaning
- **Where:** `rules.md` § Keys; F-6; `docs/shortcuts.md` rows ⌘B, ⌃⌘S, § Trees.
- **What:** ⌘B today toggles one panel per workspace in Code and Wiki. As "the chat card for the focused editor's worktree" it is not defined with focus in a chat card, with two chat cards on the worktree, or when that session's card is in another window. ⌃⌘S: "Code has no sidebar" today. ↩ on a tree row today selects the session in the main pane; in the same tree in another window it splits or goes to another window. F-6 still prints the two marks that `rules.md` corrected (⌘W, ⌥⌘ arrows).
- **Fix:** Mark the three keys "changed". Define ⌘B: it acts on the chat card linked to the focused editor that was shown last; from a chat card it hides that card and focus goes to the editor. Remove the key table from F-6 or correct it.

### M3 · Medium · UX · ↩ on a sidebar row has three results
- **Where:** `rules.md` row "Sidebar content"; F-3.
- **What:** Select (Agents), add a card (each ↩ adds a split, so the layout grows), or go to another window. No row action shows a session in the focused chat card.
- **Fix:** ↩ on a session row: go to its card when it has one in this window, else show it in the focused chat card (today's meaning). A split is always explicit: the split keys, ⌥↩ or a drag. ↩ on an nvim row: go to its card, else open it beside the focused card.

### M4 · Medium · Gap · Rows and keys of Agents in other windows
- **Where:** F-3, F-4 (inbox, Service, Land gates, Graphs, search, +); `docs/shortcuts.md` rows ⌃⌘↓/↑, ⌃⌘1…⌃⌘9, ⌃⌘J, ⌃⇥.
- **What:** A run, graph or gate row opens a page in the Agents main pane; no card kind holds a page. The session keys say "In Agents". The new nvim rows must not get a number or be a stop of ⌃⌘↓/↑.
- **Fix:** In other windows the sidebar shows only the worktree groups (sessions and nvim rows). ⌃⌘J goes to the card of the session when it has one, else to Agents in the main window. The other session keys stay in Agents.

### M5 · Medium · UX · An nvim row in each worktree group
- **Where:** `rules.md` row "Sidebar content"; F-3 (the dim "nvim" row under `main`).
- **What:** Each group gets a permanent row, also for "not running", also in the Agents section. The tree is long already.
- **Fix:** Show the nvim row only while the nvim runs or has a card. ⌥⌘E, the split picker and "Open editor" start one.

### M6 · Medium · Gap · "The session you look at"
- **Where:** `docs/notifications.md` ("the session is on screen … or the session selected in the sidebar"); `docs/agents.md` doc gate ("the session selected on the Mac").
- **What:** With cards, more than one session is on screen. The rules do not say which ones count, or in which window a doc popup or a sheet opens.
- **Fix:** The Mac sends the plugin the sessions that have a card on screen (Mac to plugin only). "Looked at" = a card in the key window that zoom does not hide. A popup opens in that card's window. Update both docs in the same commit.

### M7 · Medium · Gap · Widths and resize
- **Where:** `docs/shortcuts.md` (chat under the editor below 1100 pt; Agents drawer below 900 pt); `docs/nvim-integration.md` (inline review when the editor is narrower than 900 pt); `rules.md` row "Densities" (1000 pt).
- **What:** Four thresholds. At 1280 with an editor and a chat, the editor is narrower than 900 pt, so a review in a card layout is always the one-pane layout (F-1 and F-3 draw it); the two-pane diff needs zoom. Not ruled: the default pair's direction by width (F-1 side by side, F-4 stacked), what a layout made by the user does when the window gets smaller, the smallest window size.
- **Fix:** One threshold table in `rules.md`. Smallest window = the layout's smallest size. A layout made by the user never changes by itself. The default pair stacks below 1100 pt as today. Say that ⌥⌘↩ gives the two-pane review.

### M8 · Medium · Gap · States with no board
- **What and where:** A worktree removed while its cards are open (`git.worktree.removing` → `stop-root`, which refuses with unsaved buffers; a child's landing removes worktrees without the user). The core down in a card window (today a message with Retry ⌘R in the main column). Full screen: the traffic-light slot of the first card is empty. "Go to it" when the window is on another Space or display, or is minimised. Window names: F-2 says "Window 2", F-5 says windows "are listed by what they hold". macOS Reduce transparency.
- **Fix:** One states board and rows in `rules.md`. Name a window by its first card. A removed worktree: the chat cards stay, the editor card shows "Worktree removed · Close".

### M9 · Medium · Keys · ⌘W order
- **Where:** `docs/shortcuts.md` rows ⌘W (`CloseKeyOwner`), ⌥⌘⌫, § Asides ("⌘W doesn't close an aside").
- **What:** ⌘W is a locked key with a meaning per focus: popup, VS Code, the selected terminal, a window with no workspace. The rules add "the focused card" and do not give the order. ⌥⌘⌫ (Close Session, which stops it) is one modifier away from ⌘W (the session runs on).
- **Fix:** Write the order: popup, then card. Show "Card closed. The session keeps running." for a chat card as F-5 does for nvim.

### M10 · Medium · Keys · Too many keys for the goal
- **Where:** `rules.md` § Keys; `docs/shortcuts.md` (app menu keys shadow terminals and nvim).
- **What:** 14 new chords. Back and history get a fourth family (⌘[ ⌘], ⌃⇥, `` ⌘` ``, now ⌥⌘[ ⌥⌘]). N gets a fourth chord (⌘N, ⇧⌘N, ⌃⌘N, ⌥⌘N). "Zoom" is also the green button. Each menu key is taken away from nvim user maps.
- **Fix:** First set: ⌘W, ⇧⌘W, ⌥⌘E, ⌥⌘\ and ⌥⇧⌘\, ⌥⌘↩, ⇧⌘T, ⌥⌘N. Leave ⌥⌘[ ⌥⌘] and ⌥⇧⌘ arrows out (the move menu and the drag do it). Name ⌥⌘↩ "Maximise card".

### M11 · Medium · Keys · ⌥⌘ arrows
- See § Open, answer 4.

### M12 · Medium · UX · A simpler first step gives the goal
- **What:** The goal is several pairs at the same time. Four of the six link states, the placeholder, the move menu, the drag targets and the pin exist only because a chat can sit in a window without its nvim. A window that shows one worktree's default pair (today's Code with its chat) gives both stated cases with no link states, about three keys, and a much smaller H5 (one chat view per window, keyed by the worktree, which is today's context key). It does not give two chats on one worktree side by side, a chat of B beside the editor of A, or free splits. The user ruled for splits of any card, so this is not a change of the model.
- **Fix:** Build in two steps. Step 1: more windows, each with the default pair of a worktree, the card look, ⌥⌘E, ⌘W, ⇧⌘W. Step 2: splits of any card, move, drag. Step 1 meets the goal and proves H5–H7 with a small UI. The user decides.

### L1 · Low · Contradiction · 6 seconds
- F-5 keeps the status note for 6 s. Each status note in `docs/shortcuts.md` shows for 4 s. Use 4 s.

### L2 · Low · Implementation · Glass is new
- No view in `client/Clubmate` uses a visual-effect or glass material today (searched). The rail, the top row, the status line and the pinned sidebar put text on an 80 % tint: check the inks at 4.5:1 on a white and a black desktop picture. Make the tint a role in `design/tokens/roles.json`, as its own change (`clubmate-ui` skill). No board shows Agents or Backlog in the card look, so the main window changes its look between sections: draw one, or rule "cards and glass only in Code".

### L3 · Low · Gap · Quit sheet and reviews
- "A review whose nvim exits is gone" (`docs/nvim-integration.md`). The sheet says only "tabs and place". Add: "Open reviews close; comments and marks stay."

### L4 · Low · Contradiction · Old text in the brief
- `brief.md` § Round 2 "Kept" says "⌘W closes the focused session's cards"; the rules say the focused card. The constraint about two nvims on the same files is void. Mark both in the brief.

### L5 · Low · Implementation · Moving a terminal surface (not verified in code)
- Moving an editor card to another window moves a live terminal surface. Attach the PTY session again in the new card (`clubmate-session` supports this for restarts); do not move the view between windows. The nvim gets a new size on each move, and a review can change between the two-pane and one-pane layouts at 900 pt.

## Answers to `rules.md` § Open

1. **⌘W on the last card.** Another window closes; ⇧⌘T brings it back with the card. The main window stays and Code shows an empty state with "⌥⌘E editor · ⌘B chat". Reason: macOS closes a window with its last tab, and the main window has other sections.
2. **Two chat cards on one nvim.** Keep today's rule: the chips show the nvim's current file and tab. Add ⌘R on a chat card: make its review's tab current. Reason: a chip must say what the next message carries, and a tab change by focus breaks "a pick never moves the editor".
3. **Pin in compact.** No pin; the drawer only, with no pin button. Reason: a 248 pt column leaves less than 752 pt, and today's Agents drawer below 900 pt is not kept open.
4. **⌥⌘ arrows.** Keep today's meaning in Agents (user ruling of 26 Nov 2026; the iPad has the same keys). Make it one rule of direction: the tree is at the left; in a chat card ↑ is the transcript and ↓ the prompt; the next press in that direction goes to the adjacent card. Reason: today's targets are already in these directions, so nothing changes in Agents.
5. **Carried over.** ⌥⌘[ / ⌥⌘]: leave out; `` ⌘` ``, the arrows, the sidebar and ⌃⇥ do this. ⇧⌘T: keep, a stack for the app run, not stored; it protects against a wrong ⌘W. Status line after a close: 4 s, as each other note. Split picker order: keep; it is the chat picker's "Suggested first".
