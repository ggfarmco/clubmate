# Mac shell: focus rules (Fable, 5 Dec 2026)

Status: a proposal for the user. Mac only. No code was changed.
Base: `brief.md` (rulings of rounds 1 and 2), boards `S2-6-Rules`, `S3-1`, `S3-6-Rules`. The round-3 ask (`ask/round-3-ask.html`, 8 questions) has no answers in `brief.md`; where a rule below depends on one, § 4 says so.

## Words

- **Thing:** an agent session, a terminal, the nvim of a worktree, a plugin screen (a Backlog task, a Wiki page, a run).
- **Pane:** shows one thing. **Screen:** the panes shown together (a tab). **Window:** a sidebar with the dock, and screens.
- **Go:** you move to the thing. **Bring:** the thing moves to you.
- **On screen:** the pane is on the screen in front of the key window, the app is active, and zoom does not hide the pane.

## 1. The rules

1. **One place has the keys.** The keyboard is in one pane or in the sidebar of the front window, and only that place has the accent edge.
   *Why: you see where the next key goes before you press it.*
2. **Only you move things.** Focus, the screen in front, the window in front and the layout change only on your click or key on this Mac, and then focus goes to the thing you opened or went to.
   *Why: a key typed for the composer must never land in nvim or in a doc; and "open" has one result, with no preview state.*
3. **Plain goes, ⌥ brings.** A click or ↩ takes you to the thing (to its screen when it is on one, else to a new screen); with ⌥ the thing comes to you as a split beside the focused pane.
   *Why: two verbs cover rows, tabs, ⌘K, New, links and buttons, for a thing on a screen or on none.*
4. **One thing, one pane.** A session, a terminal and an nvim each show in one pane across all windows, so "bring" moves the pane and never makes a copy.
   *Why: nvim needs it (a terminal has one size); the same rule for all kinds means no placeholder and no question "which copy is live".*
5. **Close gives focus back.** When you close or leave a pane, a screen, a popup, a sheet, the drawer or the palette, focus returns to the place it was in before, and nothing stops running.
   *Why: a close is the undo of an open; you land where you came from, not on a neighbour.*
6. **Others ask in their own pane.** An agent, a cron job, a trigger, a graph or the phone can only write in its own session: a card in its transcript and a mark on its row, its tab and the dock; a doc opens over the pane only when that pane has the focus at that moment.
   *Why: you find each request where the agent is, and nothing appears where you type.*
7. **A restart changes nothing.** After a restart the windows, screens, panes and the focus are where you left them; nothing new starts, and an nvim comes back only on the screen in front.
   *Why: the app after a restart is the app before it.*

Details that follow from the rules (not more rules):

- Each screen remembers its last focused pane; each window remembers its screen in front. A window that is not key shows its remembered pane with a grey edge. When the sidebar has the keys, the pane that gets them back has the grey edge.
- "Your action" = a click, a key, a spoken voice command, or a click on a notification, on this Mac. A call that carries an agent session, a cron job, a trigger, a graph node or the phone as its caller is not your action (the caller rule of `CLAUDE.md`).
- What a plugin does inside its own pane while that pane has the focus (a quiz that takes the keys, a card with ⌥1 ⌥2 ⌥3) is the plugin's matter, as today. Rule 2 is about the pane, the screen and the window.
- A pane closes only when you close it or quit its program (`exit`, `:qa`). When its thing ends in another way, the pane stays and says so.
- No banner for a session that is **on screen**. A doc opens by itself only for the pane that **has the focus**. These are the two meanings of today's "the session you look at".

## 2. Cases

| # | Event | Gets focus | Moves | Does not move |
|---|---|---|---|---|
| 1 | Click or ↩ on a sidebar row; the thing is on no screen | Its new pane (composer, terminal, list) | A new screen comes to the front. An nvim that does not run starts (your action) | The other screens; the picked plugin |
| 2 | Click or ↩ on a row; the thing is on a screen (this window or another) | Its pane | That screen comes to the front; its window becomes key | No second pane. The window you left keeps its screen and its remembered pane |
| 3 | ⌥-click on a row (keys: ⌥⌘\ or ⌥⇧⌘\ with the row selected); on no screen | The new pane | A split beside the focused pane | The screen in front |
| 4 | The same; the thing is on another screen or window | The pane, here | The pane moves here. The screen it left keeps its other panes; if it was the last pane, that screen closes (a pinned one stays as a closed pin) | The screen in front. The other window does not become key |
| 5 | j k ↑ ↓ in the sidebar tree | Stays in the tree | The cursor | No pane opens. No preview |
| 6 | Pick a plugin in the dock; ⌃⌘S shows the sidebar or the drawer | The sidebar tree | The sidebar content | Screens and panes. Esc, ⌃⌘S or opening a row gives focus back (rule 5) |
| 7 | ⌥⌘ arrows | The pane in that direction; at the left edge, the sidebar | Nothing | The layout |
| 8 | Click a tab; ⌘1…⌘9 (a pin); ⌃⇥ | The pane that screen had focused last | That screen comes to the front. A closed pin opens again | The other screens |
| 9 | New: ⌘N, ⌥⌘T, the New menu, Backlog's Start agent | The new pane (composer or terminal) | A new screen comes to the front; with ⌥ (⌥⌘N) a split beside the focused pane | The other screens |
| 10 | A button or a link inside a pane: Review changes, Open review ⌘R, Full diff ⌘D, a file link, a task link | The target pane | As cases 1 and 2; with ⌥ as cases 3 and 4 | The other panes. No folder switches its worktree |
| 11 | ⌥⌘P (pin or unpin) | Stays | Nothing | Everything |
| 12 | ⌘W on the focused pane | The pane of this screen that had focus before | The pane closes; its neighbours fill the space | The session and the nvim run on |
| 13 | ⌘W on the last pane of a screen | The screen that was in front before (not the neighbour tab), its last pane | The screen closes; a pinned one stays as a closed pin | The last screen of a window: the window stays, empty, focus in the sidebar |
| 14 | ⇧⌘W; `` ⌘` `` | The remembered pane of the window that becomes key | The window closes (⇧⌘W) | Nothing stops |
| 15 | Esc or ⌘W on a popup, a sheet, the palette | The place it was in before | The overlay closes | The pane under it |
| 16 | ⌥⌘↩ (zoom) | Stays in the pane | The other panes hide | Hidden panes are not "on screen" |
| 17 | Click a notification; ⌃⌘J | As cases 1 and 2 | As cases 1 and 2. With no key window, the window that was key last | — |
| 18 | An agent starts a child; a cron job, a trigger, a graph or the phone starts a session | Stays | A row comes into the tree (not under the pointer, as today's `hold`) | No screen, no pane, no tab |
| 19 | A permission or a question; the session is on screen | Stays. The card's keys work when that pane has the focus | The card docks above that pane's composer | No banner |
| 20 | The same; the session is on a screen that is not in front, or on no screen | Stays | Marks only: the row, the tab, the dock dot; a banner | No screen comes to the front. No pane opens |
| 21 | An agent calls `docs_open`; its pane has the focus | The doc; it stays in the composer while the composer has text | The popup opens over that window | The layout |
| 22 | The same; its pane does not have the focus | Stays | A doc card in the transcript; "▤ doc" on the row, the tab and the pane header | It does not open when focus comes there later; ↩ on the card or the chip opens it |
| 23 | An agent asks for a review, a file, a quickfix list, a terminal, `ui_focus`, a worktree switch, a browser handoff | Stays | A card in its transcript with one key (as "Open review ⌘R" today); the tool answers `offered` | No nvim starts. No nvim tab or file changes. No window comes to the front |
| 24 | A session is handed off, closes, or a landing removes its worktree | Stays | The pane's content: the successor shows in the same pane; a closed session says "closed" | The pane does not close and does not move |
| 25 | An nvim or a terminal ends by itself; a plugin or the core restarts | Stays | The pane shows "exited · ↩ Restart" | No restart loop takes the keys |
| 26 | The app restarts | The pane that had it at quit | Nothing | An nvim starts only on the screen in front of the key window; the other nvim panes show "↩ Start" |

## 3. Dropped or changed, and why

Against the boards and rulings:

- **S3-6 "Picking a plugin never moves focus out of the panes"** — changed. Picking a plugin puts the keys in its tree (rule 2: focus goes to what you went to). Otherwise the proposed dock key (⌥⌘1…⌥⌘9) needs a second chord before j k work. § 4 Q4.
- **S3-1 "⌥-click brings its pane here"** — kept, and made the general rule 3 for all kinds and all sources. It is not hard for focus under three conditions: focus goes with the pane (case 4); the screen it leaves never comes to the front; a pin is a screen that ⌘W cannot remove, not a locked layout. The user has not ruled on it. § 4 Q1.
- **Session windows "One place: the old card stays and says where it went"** — dropped. A brought pane leaves no placeholder. The only nvim pane with no live nvim is "↩ Start" after a restart.
- **Session windows "⏎ opens that card beside the focused one"** — dropped. The round-1 ruling stands: plain = a new screen. A plain click never changes a layout.
- **No preview tabs.** A click on 9 rows gives 9 tabs. I keep the ruling and add no preview state; rule 5 makes ⌘W cheap (you land where you were).
- **Restore (round 1)** — kept; added that focus comes back too, and that only the key window's front screen starts its nvim.

Against today's behaviour (each checked in the named doc):

- **"The selected session" goes away.** Today the doc gate reads "the session selected on the Mac" (`docs/agents.md` § Done gates) and banners read "the session selected in the sidebar" (`docs/notifications.md` § In the app). New: the pane with the focus (docs), a pane on screen (banners, handled, the "Waiting for you" pin).
- **A kept doc opens when you select the session** (`docs/agents.md` § Done gates) — changed. With panes, focus passes through a chat pane many times a minute; a popup on each arrival takes the keys you sent to the pane. § 4 Q3.
- **Agent tools move the UI today**, against the `CLAUDE.md` rule "only the user's own action does": `ui.focus` "is open to any caller" and "shows the section at once" (`docs/sdui-protocol.md`); `terminals.new` "open … and focus it"; `editor-nvim.quickfix` "show the Neovim section"; `editor-nvim.open` starts Neovim and switches the folder's worktree; `editor-nvim.review` "moves the editor at once … because the user asked the agent for it" (`docs/nvim-integration.md`); `git.worktree-switch` (these four are agent commands in their `plugin.json`; `ui.focus` is an agent tool in the core's table in `docs/sdui-protocol.md`); `browser_handoff`: "the Agent Browser window comes to the front" (`docs/browser.md`). New: each becomes an offer card with one key (case 23). § 4 Q2.
- **Review changes, Open review, Full diff** today "switch the folder to that worktree" and "show the Code section with nvim focused" (`docs/nvim-integration.md`). New: go or bring (case 10); no folder has a current worktree to switch.
- **⌘W** today depends on the section: the popup, VS Code, the selected terminal, a window with no workspace, else nothing (`docs/shortcuts.md`). New: the popup when it has the focus, else the focused pane.
- **Handoff** today: "the Mac follows to its successor" when it shows the session (`docs/agents.md`). Kept as case 24: the same pane, no focus change.
- **Kept as they are:** a new session you start gets the composer focus; ↩ on a row opens and focuses, the tree cursor alone opens nothing; rows do not move under the pointer; the drawer takes focus when it opens and gives it back; Esc on a popup gives focus back; a permission card needs no focus (⌥1 ⌥2 ⌥3); the voice confirmation panel (it follows your spoken command).

## 4. Open questions for the user

1. **⌥ on a thing that is on another screen: bring it here, or go to it?** (round-3 ask, question 2, not answered.)
   Recommended: **bring**, for sessions, terminals and nvim alike. nvim must move (one pane), the keyboard path ⌥⌘\ already brings, and "plain goes, ⌥ brings" is one sentence. The simpler rule, if you do not want panes to leave screens: ⌥ only splits a thing that is on no screen, each click on an open row goes to it, and a move is a drag of the pane.
2. **An agent asks for a review, a file or a terminal: act at once, or offer?** Today it acts at once and takes the focus.
   Recommended: **offer** — a card with one key, no exception. The other choice: act at once when the calling pane has the focus, but then a split appears while you type and an nvim tab changes under your cursor.
3. **A doc that waited: open when focus comes to its pane, or only on your key?** Today it opens when you select the session.
   Recommended: **only on your key** (↩ on the card, or the "▤ doc" chip). And a doc that opens at once does not take the keys while the composer has text, as the quiz does today. The other choice: open it also when you go to the session by its row, ⌃⌘J or a notification, but not when focus comes by ⌥⌘ arrows, a tab or a click in the pane; that is two kinds of arrival to remember.
4. **Picking a plugin in the dock: focus to its tree, or focus stays in the pane (S3-6)?**
   Recommended: **to its tree**; Esc gives it back. One rule for every "go".

## Other tools (from my knowledge of them; not re-checked today)

- **VS Code:** a single click opens a preview tab that the next click replaces; many users turn it off (`workbench.editor.enablePreview`). A file already open in another group opens a second time (`workbench.editor.revealIfOpen` is off by default). Tasks, the debug console and the terminal can take the focus when they print. → Rules 2, 4 and 6 are the opposite on purpose.
- **Zed:** preview tabs too; an item that is open in the pane is activated, not opened twice.
- **tmux:** no program can move the focus or a pane; activity is a flag in the status line; `join-pane` and `break-pane` are always the user's commands. → The model for rule 6.
- **Browsers:** a background tab cannot focus itself, it can only change its title or icon; a closed tab gives focus to a neighbour, which is often not where you came from. → Rule 5 uses "before", not "neighbour".
- **Rex:** the reference in `design/session-windows-brief/rex-language.md` covers only the look of the active pane, so nothing is taken from it here.
