# Keyboard shortcuts

The single list of every Clubmate shortcut; the app's own keys and the ones plugins declare are also listed, searchable, in Settings › Shortcuts (`ClubmateKit/Shortcuts.swift`, a test checks each is in this file). Any change that adds, removes or rebinds a key updates this file in the same commit.

Plugin keys are declared in each plugin's `plugin.json` (`contributes.shortcuts`) and listed in Settings › Shortcuts; a test checks that every declared key appears here.

## Changing keys (Settings › Shortcuts)

The keys in this file are the defaults. On the Mac you can rebind them in Settings › Shortcuts; a change works at once (the menus show the new key, no restart) and is kept in the app's defaults (`shortcutOverrides`, one entry per changed action: its keys, or none). The ruling is `design/features/settings/rules.md` § Shortcut editor; the code is `ClubmateKit/ShortcutOverrides.swift` (catalog, checks, store) and `App/ShortcutsSettings.swift` (the page).

- **Can change:** the app's menu commands (App · menu commands: New, Open Doc, Command Palette, Toggle Chat, Toggle Sidebar, the font keys, workspace and session steps, Workspace Switcher, Notifications, Keep Awake, Retry and Show log while the core is down) and every key a plugin declares in `contributes.shortcuts`, except the Agents plugin's: its question, permission, Land, connect and open items cards, its trees and the composer (⌘I) read their keys directly, so its rows are locked ("Fixed: the Agents cards and composer read this key directly."). Click the key cap, or move the row cursor with j k (↑ ↓ once the cursor is in the list; a click on a row or ↓ from the search field puts it there, while the Settings sidebar keeps its own ↑ ↓) and press ↩ to record the row's first key, then press a key; ⎋ cancels, ⌫ leaves the action without a key, a click elsewhere keeps the old key. An action holds two keys at most (hover shows + while there is room). "↺ old key" before the cap puts the default back; Reset all in the page header resets every change after an alert that names the actions. "All · Changed N" filters the list, / focuses "Search actions", By key lists every action that uses the next key you press (fixed rows too); ⎋ leaves it.
- **A plugin key** is rebound per plugin and per default key: every node of that plugin that declares the key (a button's `shortcut`, a `keys` node, a tab's `shortcut`, a select's `shortcut`) listens to the new key instead and names it in its tooltip or on its row, and the plugin still receives the declared name (for a `keys` node the submitted value stays the default key). Settings › Shortcuts lists the keys in effect.
- **Locked, cannot change:** the macOS keys ⌘Q, ⌘W, ⌘H, ⌥⌘H, ⌘M, ⌘, (Settings), ⌃⌘F, `` ⌘` `` (next window) and the edit keys ⌘C ⌘X ⌘V ⌘A ⌘Z ⇧⌘Z (rows marked macOS); the standard keys every pane shares — ↑ ↓ J K, ← → H L, ↩, ⎋, ⇥, ⌃J ⌃K ⌃H ⌃L — and every key listed in this file outside App and windows' menu commands and the plugin keys (lists, trees, tables, composer, transcript, Agents panes, permission and question cards, popups, voice, ⌘1–⌘9 and ⌃⌘1–⌃⌘9); they show under "Standard keys · the same in every pane" with a lock. A plugin key whose default is a standard key (e.g. j/k in a plugin list) is locked too; ⌘1–⌘9 and ⌃⌘1–⌃⌘9 lock each of their nine keys. The macOS and the shared standard keys cannot be given to any action, and a menu command (it fires everywhere) cannot take any other locked key; pressing one while recording says why ("⌘Q quits Clubmate (macOS). Press another key.", "↓ moves the selection in every pane. Press another key.", "⌘D is Voice mode: mute or unmute the microphone (voice mode on this Mac), a fixed key. Press another key.").
- **Rules for a new key:** a key that works everywhere (a menu command) needs ⌘ or ⌃, or is an F-key (F1–F12); plain letters are for plugin (pane) keys only. A key that another action already has where both can fire (a menu command against anything, or two keys of the same plugin) opens a conflict card under the row, except when both actions hold that key by default (New ⌘N and a plugin's ⌘N, Open Items Queue ⌥O and the Agents ⌥O): a default pair never conflicts, so taking the default back or "↺ old key" just restores it. Otherwise the card reads: Replace ⏎ gives the key to this action and leaves the other without it, Cancel ⎋ keeps the old key; "↺ old key" whose default was taken meanwhile opens the same card. A key Clubmate's terminal config (`<state>/ghostty.conf`) also binds gets the caption "Ghostty also binds ‹key›." and is still allowed.
- **Not here:** Neovim keys (leader ,) and Ghostty's terminal keys live in their own config; the page footer links to their sections below. The Companion's iPad hardware keys stay fixed.
- Any commit that changes a default key, adds one or removes one still updates this file in the same commit.

## App and windows

| Keys | Action | Where defined |
|---|---|---|
| ⌘N | New: a session with the agent picked in Settings › Agents on the Agents screen, in the worktree of what is on screen (a session, an nvim, a terminal), else in home; the same from the Factory, in home, where the agent adds the card and the + of the screen title opens the New card sheet. In a workspace of another computer it opens the New Session form. Offline, the cached New Session form takes the first message and queues it with the session. On the Wiki and Backlog screens, in the tree and on the page, what the + of the screen makes (a new wiki page (only in a workspace of this Mac), the New task sheet); while the keys are in another plugin's tree, that plugin's "new" (a terminal in Terminals) | `ClubmateApp.swift`, `ClubmateKit/ShellRules.swift` |
| ⌥⌘N | Quick Session: one field over any screen, also over a terminal and nvim; the whole text becomes the first message of a new session (`docs/capture.md`). Again closes it, and gives the keys back when they are elsewhere. It opens also while the core starts and with the Capture plugin off. A menu key | `ClubmateApp.swift`, `Windows/Workspace/QuickFieldView.swift` |
| ⇧⌘N | New Home Terminal | `ClubmateApp.swift` |
| ⌘O | Open Folder | `ClubmateApp.swift` |
| ⇧⌘H | Open Home in this window (File › Open Recent, item 1; also the Home row on Welcome and Open Home in ⌘K; ↩ on Welcome no longer opens Home, it opens the row under the cursor, which starts on Open folder) | `ClubmateApp.swift` |
| ⇧⌘D | Open Doc: fuzzy picker over `docs.list` (agent-written docs first), ↩ opens the doc in the popup | `ClubmateApp.swift` |
| ⌘W | By where the keys are. The chat column (Neovim, Wiki): hides it, as ⌘B. An aside or the context beside a session: hides it (⌘] shows an aside again). A terminal: closes it, asking first while it runs a process. A session, an nvim, a page and the sidebar: nothing. A window with no workspace closes; the popup has its own row | `ClubmateApp.swift` (`CloseKeyOwner`), `App/WorkspaceSession.swift` (`closeKey`) |
| ⌥⌘⌫ | Ends the thing with the keys; the menu entry is named by kind. Close Session: the agent session with its child sessions (asking first while a turn runs or waits, `agents.busy`); one that never got a prompt is deleted. In the chat column on Neovim the column then shows the session list of the worktree. Quit nvim: stops the nvim on screen (`editor-nvim.close`); with unsaved buffers it asks first: Save All and Quit · Discard · Cancel. Its row goes to "Not started" and the main area shows "nvim is not running · ↩ Start", also after `:qa`; a crash shows "nvim exited · ↩ Restart". Close Terminal: the terminal (asking first while it runs a process). A page has nothing to end (a page with its own session runs its plugin's close). ⌘K has "Quit nvim" and "Close terminal" for each running one. With focus anywhere in an aside beside its session (its prompt, a message, a card), that aside (Close without sending? when something is unsent). Off in a workspace of another computer; the menu of the session closes it there. | `ClubmateApp.swift`, `App/WorkspaceSession.swift` (`Ending`), `ClubmateKit/CommandInvocation.swift` (`AgentsSection`) |
| ⌘K | Command Palette: find a session, task, card, wiki page, doc or command by name; `>` first keeps only commands ([⌘K](command-palette.md)) | `ClubmateApp.swift`, `Windows/CommandPaletteView.swift` |
| ↩ | While a pane with no process has the keys: Start on "nvim is not running", Restart on "nvim exited" and Restart on a terminal's "exited". The button names ↩ in its tooltip and is filled with the accent while the key works; a click works from anywhere | `Windows/Workspace/TerminalPane.swift` (`PaneStateView`) |
| ↩, q | In a Clubmate terminal that opened a file or a review in a console program, after the program failed or ended at once: its text stays with the line `vim exited (code 1).  ↩ restart · q close` under it. ↩ runs the program again (a review with the changes of now), q closes the terminal. A normal end (`:q`) closes it by itself; both ways give the keys back to the screen before when the terminal had them | `internal/cli/hold.go`, `ClubmateKit/ScreenRules.swift` (`closed`) |
| ⌘B | Toggle Chat, the chat column at the right, on Neovim (shown at first) and Wiki, and on a card page of Factory (hidden at first; one choice for all cards; nothing on a card with no session on this Mac; while a past session from the route shows, it goes back to the current one), per workspace. Showing it puts the keys in it, hiding it gives them back to the main area. The keys of the page are silent from that moment. On a card page the keys stay in the column when its session changes or the window gets wider or narrower. On Neovim the column is beside the nvim while the nvim keeps 600 pt (from a 1280 pt window with the sidebar shown, 1016 pt with it hidden); in a narrower window it slides over the nvim, which keeps its size. On a card page it is beside the card while the card keeps 560 pt, else it slides over the card. Nothing on the other screens | `ClubmateApp.swift`, `ClubmateKit/WindowShell.swift` (`toggleChat`), `ClubmateKit/ScreenRules.swift` (`column`) |
| ⌃⌘S | Toggle Sidebar (the tree); nothing in the Settings window, whose page list is always there; a shown or hidden state per plugin: each screen comes back with its sidebar as it was left there (kept on this Mac for each window and workspace); with the drawer open in a window of 1000 pt or more it docks the drawer; the same as the hide button in the sidebar header and the show button in the page header (on Terminals and Neovim, which have no header, the window buttons and this button show in the top-left corner while the pointer is there); the dock row stays on screen in every state (`design/features/dock-hidden/rules.md`); in a window narrower than 1000 pt (`SidebarDrawer.narrowBelow`) the tree is a drawer over the main area instead (closed at first, not stored; ⌃⌘S opens it and focuses the tree, ⌃⌘S, Esc from the tree or the empty search field, opening a row, + New and ⌘J close it; a dock click or ⌘1–⌘9 while it is open switches the screen and leaves it open with the new tree, on the plugin in front it closes it; ⌃⌘S and Esc give the keys back to the pane in front, and below 1000 pt opening a row gives them to the pane it shows; in a wider window with the sidebar hidden, going to the tree or its field by key opens it as a drawer, ⌃⌘S docks it, and a switch to a plugin whose sidebar is shown closes it); it never touches the chat panel (in Wiki it ends the one-time ⌘B hint) | `ClubmateApp.swift`, `WindowShell.swift` |
| ⌘= (⌘+), ⌘-, ⌘0 | Font size up, down, reset where focus is: in a terminal or nvim (or with nothing focused) the terminal font for all terminals; in the agent chat (composer) the chat font, shared by every chat; in another pane (e.g. the Backlog sidebar) that plugin's font, both its sidebar and its main pane. The terminal font is Settings › Text and layout › Terminals font, the chat font and a plugin's font are rows of Plugin fonts on the same page; a plugin follows Interface font until zoomed or set there, ⌘0 puts it back (Every plugin on the interface font › Reset puts them all back); sizes are kept across restarts. While the popup shows a doc and has focus it zooms the doc instead, see below | `ClubmateApp.swift`, `WorkspaceLayout.swift`, `WorkspacePanes.swift` (`ClubmateKit/PaneFocus.swift`, `AppSettings.swift`) |
| ⌘1–⌘9 | Go to the Nth plugin in the dock order, the plugins in More counted too, so the key does not change with the sidebar's width (by default Agents ⌘1, Factory ⌘2, Wiki ⌘3, Backlog ⌘4, Terminals ⌘5, Neovim ⌘6 first; a dock order you saved keeps its keys and gets Factory at its end; Dock menu; the order is the saved dock order, else this default with the other plugins in the old `sectionOrder` order, `WindowShell.dockPlugins`; `DockModel`). It switches the whole screen, the sidebar and the main area, and the screen comes back as you left it, with the keys where they were there; on the first visit they are in its tree. While the sidebar is hidden (⌃⌘S) it stays hidden and the keys go to the main area. A dock click does the same, and the dock is on screen also while the sidebar is hidden or a drawer. Hold ⌘ for ½ s to see the digits on the dock slots; a slot's tooltip gives its key (`Windows/Dock.swift`, `Windows/Workspace/KeyHints.swift`). Graphs and Gates are not in the dock: they are docked at the bottom of the Agents sidebar (see § Trees) | `ClubmateApp.swift`, `ClubmateKit/ScreenRules.swift` (`pick`), `ClubmateKit/ShellRules.swift` |
| ⇧⌘W | Close the window | `ClubmateApp.swift` |
| ⌘J | Session and Its nvim. On Agents: the Neovim screen at the nvim of the session's worktree, started when it does not run, with that session in the chat column and the keys in the nvim; on a page with no worktree (a run, a gate) the status line says "No worktree for this page". On Neovim: Agents at the session of the chat column, the keys in its prompt (Agents as you left it when the column shows none). On Terminals: the nvim of the terminal's worktree. On any other screen: the nvim used last, else "No nvim yet". A menu key, so it also works from a terminal or nvim (shadows any ⌘J mapping there) | `ClubmateApp.swift`, `ClubmateKit/WindowShell.swift` (`toggleCode`), `ClubmateKit/ScreenRules.swift` (`code`) |
| ⌥⌘T | The Terminals screen at the terminal of the worktree on screen (with no worktree there, the workspace's home folder), started when there is none; one that exited is restarted. On Terminals: back to the screen that was in front before. A menu key | `ClubmateApp.swift`, `App/WorkspaceSession.swift` (`toggleTerminal`), `ClubmateKit/ScreenRules.swift` (`terminal`), `ClubmateKit/TerminalInstances.swift` |
| ⌥⇧⌘T | One more terminal in the worktree on screen, on the Terminals screen. A menu key | `ClubmateApp.swift`, `App/WorkspaceSession.swift` (`newWorktreeTerminal`) |
| ⌃⌘→, ⌃⌘← | Next, previous workspace | `ClubmateApp.swift` |
| ⌃⌘↓, ⌃⌘↑ | On any screen: next, previous session, the row below or above the selected one among the rows the sidebar shows (search and folded groups apply), wrapping around; the window does it on the rows it shows and opens the session as a click on its row, on Agents with the keys in its prompt, and the step goes on from the session on screen there | `ClubmateApp.swift`, `ClubmateKit/CommandInvocation.swift` (`AgentsSection`), `ClubmateKit/AgentsKeys.swift` (`navigateAgents`) |
| ⌃⌘1–⌃⌘9 | On any screen: open the Nth numbered row of the sidebar: the first nine top-level sessions and graph runs it shows (search and folded groups apply), never asides, graph steps, reviewer rows or inbox copies; a session is opened as a click on its row, a run opens its page. Hold ⌃ for ½ s in Agents to see the digits on the rows (Window › Go to Session) | `ClubmateApp.swift`, `ClubmateKit/CommandInvocation.swift` (`AgentsSection`), `ClubmateKit/AgentsKeys.swift` (`navigateAgents`), `Windows/Workspace/AgentsSessionKeys.swift` |
| ⌥⌘J | On any screen: Answer What Needs You, the decision flow of the workspace: what waits for you, one request at a time, in the whole window (Window menu; also "Answer what needs you, one by one" in ⌘K, ↩ on the Needs you header of the Agents sidebar, folded or not (a click folds it), and a click on "N need you" in the status line). ⎋ returns to the screen, the selection and the pane it was opened from. Its keys: [Decision flow](#decision-flow-the-page-of-j) | `ClubmateApp.swift`, `ClubmateKit/Screens.swift`, `plugins/agents/decide_pass.go` |
| ⌥O | On any screen: show or hide the open items queue in the main pane (`agents.open-toggle`, Window › Open Items Queue) | `ClubmateApp.swift`, `plugins/agents/open_actions.go` |
| ⌃⌘J, ⌃⇧⌘J | From any screen, move to the next or previous request in this workspace’s Needs you list, oldest first, wrapping at the ends. The window opens the session, discussion, graph run, Factory card or settings page for that row. With Neovim in front, a session in the current worktree can open beside it. An ask page opens in Agents. The status bar shows “Nothing needs you” for an empty list. | `ClubmateApp.swift`, `ClubmateKit/AgentsKeys.swift` |
| ⌃⇥ | In Agents, with focus in any Agents pane (the prompt too): the last session, and back with a second ⌃⇥; "no previous session" when it is closed or gone (`agents.last`). Not a menu key: in terminals, nvim and text fields of other sections ⌃⇥ keeps its own meaning | `Windows/Workspace/AgentsSessionKeys.swift`, `plugins/agents/jump.go` |
| Esc, ⌃[ | In Agents (sessions tree, transcript, prompt, cards, aside): step out, prompt → transcript → tree → the prompt you left (an aside's transcript steps to its parent's transcript first; a session with no messages skips its transcript). The step to the tree happens only while the tree is on screen (shown, or the drawer open); with the tree hidden or a closed drawer Esc stays, and it never opens the drawer (⌃⌘S and ⌥⌘← do). In an nvim or a terminal Esc stays theirs. Open things close first (a menu, the palette, a sheet, the / command list, the Always allow confirm, text in the tree's search field). Agents always takes Esc, also where there is nothing to step out of (the status bar then says why, e.g. "No session open · ↩ open · ⌘N new"), so Esc never reaches the window and never ends full screen there; ⌃⌘F, Globe F or the green button do. Other sections keep their Esc | `SDUI/Agents/AgentsFocus.swift`, `SDUI/KeyMonitor.swift` (a fallback monitor that runs after all others), `ClubmateKit/AgentsKeys.swift` |
| ⌥⌘←, ⌥⌘→ | Go to the pane at that side: the sidebar (the drawer while it is hidden or below 1000 pt), the main area, the chat column or the aside. Menu keys, so they work from a terminal and nvim too; in Agents the row below takes them first | `ClubmateApp.swift`, `ClubmateKit/WindowShell.swift` (`walk`), `ClubmateKit/ScreenRules.swift` (`step`) |
| ⌥⌘←, ⌥⌘→, ⌥⌘↑ (⌃K), ⌥⌘↓ (⌃J) | In Agents, also from the prompt: ⌥⌘← goes from the session, and from its aside, to the sessions tree; ⌥⌘→ goes from the session to its aside's prompt (from the tree: to the session); ⌥⌘↑ goes to the transcript of the column you are in; ⌥⌘↓ to the prompt of the column you are in. ⌃K and ⌃J do the same as ⌥⌘↑ and ⌥⌘↓ from the tree, the transcript, the prompt and the tree's search field; an open list keeps them to move its selection (the prompt's / command list, the @ file picker, any picker field), and other text fields (a card's answer field) keep their own ⌃K. ⌃K in the prompt replaces Cocoa's delete to the end of the line there. Other sections, terminals and nvim keep ⌃J and ⌃K | `SDUI/Agents/AgentsFocus.swift`, `ClubmateKit/AgentsKeys.swift` |
| ⌃H, ⌃L | In Agents, also from the prompt: one column left, right (tree ← main pane → aside; with the sidebar on the right, the tree is the rightmost column). A column without messages takes the focus in its prompt. ⌃H in the prompt replaces Cocoa's delete backward there; from the sessions tree they land in the main pane's prompt, as before. Other text fields (a card's answer field, a picker field, the tree's search field) keep their own ⌃H and ⌃L. The keys are physical: they work in any keyboard layout (e.g. Russian). On the iPad, with a hardware keyboard: ⌃H goes to the list, ⌃L into the session | `SDUI/Agents/AgentsFocus.swift`, `ClubmateKit/AgentsKeys.swift`, `CompanionKit/PaneLadder.swift` |
| ⌘/ | From any pane of any plugin: show or hide the keys of the focused pane (View › Pane Keys, a menu key, so it works from a terminal or nvim too). A card at the bottom right: in Agents the `AppShortcuts` groups of that pane (tree, transcript, prompt), in another plugin the tree keys or the pane's own hints. Esc closes it first. The status line prints no pane keys | `Windows/Workspace/WorkspaceLayout.swift`, `SDUI/Agents/AgentsFocus.swift` (`PaneKeysCard`), `ClubmateKit/Shortcuts.swift` (`PaneKeysHelp`) |
| ⌘. | In Agents, from any pane (the prompt too): stop the running turn of the column with focus (Stop at the left of Queue has ⌘. in its tooltip; while the session waits for you, Stop in its menu; in an aside beside its parent, the aside's Stop when focus is in the aside, else the parent's). On a running graph run's page it stops the run (confirmed). With nothing to stop the status bar says "Nothing runs here"; ⌘. never reaches the window | `plugins/agents/view.go`, `plugins/agents/aside_view.go`, `SDUI/InputViews.swift` (`ButtonNodeView`), `ClubmateKit/AgentsKeys.swift` |
| ⌃⌘W | Workspace switcher grid | `ClubmateApp.swift` |
| ⇧⌘I | Notifications inbox (bell popover) | `ClubmateApp.swift` |
| ⌥⌘A | Keep Awake: with no choice active keeps the Mac awake until turned off, with any choice active turns it off (`awake.toggle`). Printed next to Until Turned Off or Turn Off in the status bar's Keep Awake menu and Settings › Keep Awake; ⌥-click on the gourd (in the footer while a choice is active) does the same. Disabled while the awake plugin doesn't answer | `ClubmateApp.swift`, `Windows/KeepAwakeItem.swift`, `ClubmateKit/KeepAwake.swift` |
| ⌘R | Retry: start the core again, and end it first when it runs but does not answer for 5 s (a core that answers keeps running) (Help › Retry Core). Only while the core didn't start or doesn't answer at the start (the window's main column and Welcome show the message with Retry) or stopped after its reconnects gave up (status bar "core stopped"); in those states the menu item exists, so it wins over a plugin's ⌘R (Run now, Open review), which cannot reach the core then. Otherwise the menu item is gone and ⌘R goes to the plugin | `ClubmateApp.swift`, `Windows/Workspace/StartupSkeleton.swift`, `Windows/StatusBar.swift`, `Windows/WelcomeView.swift` |
| ⌘L | Show log: open the core log (`core.log` in the state folder). Only while the core is slow to start (after 15 s, "Still starting core") or didn't start | `Windows/Workspace/StartupSkeleton.swift`, `Windows/WelcomeView.swift` |
| ⌥Space | Voice: hold to talk, release to send; a tap (under 600 ms) starts listening and the next ⌥Space sends. Nothing is sent before that end. With key focus in a text field it dictates instead: the same hold or tap, then the tidied text goes into that field at the cursor or in place of the selection. Only in an agent's message field (the composer) the message is then sent (Settings › Voice › When to send › Send dictation at once off: only inserted). Esc, also while ⌥Space is held, cancels the dictation and the field stays as it was; a password field is not dictated. Taken before terminals, nvim and text fields, so it never types a character there. The mic button in the status bar's right group does the same with a click or a press-and-hold. When the focus moves away before the text is in, nothing is inserted and the text can be copied. While voice is off (Settings › Voice) ⌥Space does nothing in a text field and reaches a terminal and nvim as usual. With Dictation only on (Settings › Voice) it only dictates in a text field and reaches a terminal and nvim as usual; the mic button then shows a note when no text field has the focus. While voice mode is on and focus is not in a text field, ⌥Space goes to the voice mode instead: it stops the speech, opens the mic while Clubmate waits for the agent or after the mic fell asleep, and sends the phrase at once while the mic is open or in the undo window before an automatic send (a tap, no hold); while the mode is muted it opens the microphone again | `Windows/VoiceButton.swift` (`VoiceHotkeys`), `ClubmateKit/Voice.swift` |
| ⌥⇧Space | Voice mode: turn it on for the agent session in view (one session per Mac; on for another session moves it), or off when it is on for that session or no agent session is in view. Clubmate then speaks when a turn of that session ends and opens the mic for the answer. Only while voice is on and Dictation only is off (Settings › Voice); else a terminal and nvim get the key | `Windows/VoiceButton.swift` (`VoiceHotkeys`), `App/AppModel.swift` (`toggleVoiceMode`) |
| ⌘D, ⌥⇧M | Voice mode: mute (close the microphone, the mode stays on and answers are still read aloud) or unmute; the same as Mute in the voice column and the voice panel. ⌘D is the Google Meet key. Only while voice mode is on and this Mac owns it; else the key reaches the focused view (a terminal or nvim) | `Windows/VoiceButton.swift` (`VoiceHotkeys`), `ClubmateKit/Voice.swift` (`toggleMute`) |
| ⌥⇧Q | Voice mode: Text only (nothing is read aloud, answers stay in the chat) or Speak; the same as the button in the voice column and the voice panel. Independent of Mute. Only while voice mode is on and this Mac owns it; else the key reaches the focused view | `Windows/VoiceButton.swift` (`VoiceHotkeys`), `ClubmateKit/Voice.swift` (`toggleQuiet`) |
| Esc | Voice mode: while Clubmate speaks, stop the speech and open the mic; while the mic is open or in the undo window before an automatic send, drop the phrase and send nothing (the mic stays open for the next one). Taken only in these phases, before terminals, nvim and text fields | `Windows/VoiceButton.swift` (`VoiceHotkeys`), `ClubmateKit/Voice.swift` |
| ↩, Esc | In the voice panel's confirmation of a dangerous action: Yes, No. The panel takes key focus when the confirmation shows (↩ is ignored for its first 0.6 s and while held, so a Return typed for a terminal does not approve); once focus moves elsewhere, ↩ and Esc go there again | `Windows/VoicePanel.swift` |
| Esc, ⌥Space | In the voice panel during the 1 s before an utterance is sent ("Sending"): cancel it, nothing reaches the assistant; ⌥Space then starts nothing new. The panel takes key focus only for that second | `Windows/VoicePanel.swift`, `ClubmateKit/Voice.swift` |
| Esc | Close the popup a plugin shows over the workspace (e.g. a doc), in the panel or its popped-out window; focus goes back to where it was. While a doc's diagram is enlarged, Esc closes only the diagram; while the find bar is open, only the find bar | `PopupPanel.swift`, `PopupWindow.swift` (`ClubmateKit/PopupKeys.swift`) |
| Esc | Close an enlarged mermaid diagram from the transcript | `SDUI/MarkdownView.swift` |
| ⌘W | Close the popup over the workspace (or its popped-out window) while it has focus, instead of the terminal or window | `PopupPanel.swift`, `PopupWindow.swift` |
| ⌘= (⌘+), ⌘-, ⌘0 | While the popup or its popped-out window shows a doc or artifact and has focus: zoom the page in, out (×1.25, 50…300%), reset; the popup header shows the level (e.g. `125% ⌘0`, click resets) while it is not 100%. Trackpad pinch magnifies too | `PopupPanel.swift`, `PopupWindow.swift` (`ClubmateKit/PopupKeys.swift`) |
| ⌘F | While the popup or its popped-out window shows a doc or artifact and has focus, or the main area shows a page document (a wiki page, its History diff) and no popup is open over it: open the find bar over the page (again: focus it and select the query). Matches highlight as you type, case-insensitive; the bar counts them (`3/12`). The popup also has a Find button (magnifying glass) beside Pop out | `PopupPanel.swift`, `PopupWindow.swift`, `WorkspaceLayout.swift` (`ClubmateKit/PopupKeys.swift`), `DocumentNodeView.swift` |
| ↩ / ⇧↩, ⌘G / ⇧⌘G, ↓ / ↑ | While the find bar is open: next / previous match, wrapping (↩, ↓ and ↑ only in its field) | `PopupPanel.swift`, `WorkspaceLayout.swift` (`ClubmateKit/PopupKeys.swift`), `DocumentNodeView.swift` |
| Click, + (=), -, 0, Esc | In a Markdown doc wherever the native figure screen does not apply (the Mac popup and main pane, or a phone doc shown inside a scroll): click or tap a mermaid diagram to enlarge it over the page; + and - zoom, 0 fits, Esc closes; drag pans, wheel scrolls, ⌘/⌃+wheel or pinch zooms; the − + Fit ✕ buttons do the same | `ClubmateDocument/Web/document.js` |
| Tap, =, -, 0, Esc, c | iPhone and iPad (doc page, SDUI page, ask doc page): tap a diagram or figure to push the full-screen figure screen; with a keyboard = and - zoom, 0 fits, Esc goes back, c comments (ask doc); the back swipe also goes back | `Companion/Plugins/Agents/TranscriptImages.swift` (`FigureScreen`) |
| ⇧⌘J | Switch Popup Focus: while a popup (e.g. a doc) is open, go from it back to where focus was and back again. The panel over the workspace hides on the way out, keeping its doc, Back stack and zoom, and shows again on the way in; a popped-out popup window stays open and only focus moves between it and the workspace window. `docs.open` while the panel is hidden shows it again. A menu key, so it also works from a terminal or nvim (shadows any ⇧⌘J mapping there) | `ClubmateApp.swift`, `PopupPanel.swift`, `PopupWindow.swift` (`ClubmateKit/PopupKeys.swift`) |
| ⇧⌘O | Pop the popup out into its own window; later popups of that workspace open there until it is closed | `PopupPanel.swift` |

**Where a thing opens.** On its own plugin's screen: a session, a run, a gate and an ask page on Agents, an nvim on Neovim, a terminal on Terminals, a page on its plugin. This holds for a click or ↩ on a sidebar row, the session keys (⌃⌘↑ ⌃⌘↓ ⌃⌘1–⌃⌘9 ⌃⇥), ⌥O, a notification, Open in Neovim (gf, ⌘R), ⌥⌘T, a new terminal and an offer card. The keys go to what opens: the prompt, the nvim, the terminal. The one exception is ⌃⌘J and the other "Needs you" ways (see the ⌃⌘J row). An agent, a cron job, a trigger or the phone never switches the screen. Rules: `design/features/plugin-screens/rules.md`; code: `ClubmateKit/ScreenRules.swift`

Inside terminals, Ghostty's own bindings apply, except ⌘W, which is unbound so the app gets it (`GhosttyApp.swift`). Selecting text copies it to the system clipboard and a middle click pastes the clipboard, as before Ghostty 1.4: Clubmate defaults to `copy-on-select = clipboard` and `middle-click-action = clipboard-paste` (Ghostty 1.4 turned copy-on-select off on macOS, and its `primary` copies nothing here because Clubmate has no selection clipboard); both keys in Clubmate's own `ghostty.conf` override them (`GhosttyConfigReader.swift`). Dropping files on a terminal or nvim pastes their paths, each quoted for the shell (`'my file.txt'`) and separated by spaces; dropped text pastes as it is. A drop is a paste: bracketed paste and Ghostty's paste protection apply, and nothing runs until you press ↩ (`TerminalSurfaceView.swift`, `ClubmateKit/TerminalDrop.swift`).
⇧⌘I, ⇧⌘D, ⇧⌘W, ⌘J, ⇧⌘J, ⌘1–⌘9, ⌥⌘N, ⌥⌘T, ⌥⇧⌘T, ⌥⌘←, ⌥⌘→, ⌘/ and ⌥⌘A are app menu keys, so they shadow any mapping of them in terminals (Ghostty's default ⇧⌘D split) and nvim. None of them is mapped in the bundled nvim config (checked 6 Dec 2026; ⌥⌘N 22 Dec).

A menu key with ⌘ and ⌥ (⌥⌘N, ⌥⌘T, ⌥⌘A, also a rebound one) works by the key's place on the keyboard while a non-Latin layout is on, so ⌥⌘N is the same key on a Russian layout (`App/ShortcutKeys.swift`).

## Settings window

| Keys | Action |
|---|---|
| ⌘F | Search the settings: the field at the top of the sidebar takes the keyboard with the last query selected |
| ↑ ↓ | In the page list: the page above, below. In the search field: the result above, below. On a row: the row above, below. On a focused stepper or segmented control: its value |
| ⇥ ⇧⇥, → ← | The next, previous control of the page. The first ⇥ (or →) goes from the page list into the page |
| ↩, Space | Use the control that has the ring; in the search field ↩ opens the result. On a row where the search has just landed ↩ uses the row's first control and the row prints ↩; a row whose control cuts something off, asks to confirm or starts work at once (Allow connections to this Mac, relay, Neovim, a plugin's switch, Reset, an agent's Install or Sign in, an import) prints none and needs ⇥ first |
| ⎋ | One step back: close the resource limit form, clear the search, or leave the row for the page list. On the workspace page it also goes one level up: an object → its list → the overview |
| On the workspace page | ⇥ goes through the header (back, New) and then into the list of Cron, Graphs, Hooks, Land gates or Processes; there ↑ ↓ choose and ↩ opens. ⎋ or ← leaves the list, the next ⎋ goes one level up |
| In Folders of the workspace page | ↑ ↓ (j k) move, ↩ opens the folder's first session in the window (a folder with no session opens its menu; Add folder: do it), m opens its menu, ⎋ goes back. ⇥ ⇧⇥ go to the header (back, Add folder) and from its end back to the list; while a header button has the ring, ↩ presses it |
| On Secrets | The plugin draws this page (it is there while the plugin is installed). ⇥ or → goes from the page list into its list: ↑ ↓ (j k) choose, ↩ opens, / filters. ⎋ or ← comes back to the page list. Its buttons take ⇥ only with Keyboard navigation on in System Settings |

A text field keeps its own keys until ⎋ or ⇥. The Shortcuts page has its own list keys, see [Changing keys](#changing-keys-settings--shortcuts). The keys are read by the window, so they work with Keyboard navigation off in System Settings. Defined in `App/SettingsView.swift` and `App/SettingsNavigator.swift`.

## Invitation and Edit access (a form with its title and buttons in sight)

| Keys | Action |
|---|---|
| ⇥ ⇧⇥ | The next, previous field, choice, tick, board row or button. The ring shows where the keys are, and the form scrolls to it |
| ← → | On Role or Boards: the option before, after |
| Space | Turn a tick on or off, open or close a board, press a button |
| ↩ | Copy invitation, Save changes |
| ⎋ | Cancel |

They work with Keyboard navigation off in System Settings. Defined in `SDUI/FramedForm.swift`; ↩ and ⎋ stand in the tooltips of the buttons.

## Problem report sheet

| Keys | Action |
|---|---|
| Esc | Cancel: nothing is sent |
| ⌃⇥ | Leave a text field for the next control (⇥ in a text field types a tab) |
| ⇥ ⇧⇥ | Once out of the text fields: move between the file checkboxes, Quick Look buttons, Cancel and Send (with Keyboard navigation on in System Settings; Space presses) |

Send has no key on purpose, so a keystroke meant for the window under the sheet never sends a report. Defined in `App/ReportSheet.swift` (`ReportSheet`).

## Plugin buttons

A plugin button with a `shortcut` presses on it while the button is on screen; the key is in its tooltip and in ⌘/, and no button prints it, also not in a popover, a sheet, a card or a Needs you page; a combo without ⌘, ⌃ or ⌥ does nothing while a text field has focus, app menu keys always win (a menu item that needs fn, like Edit › Emoji & Symbols on fn E, never takes the bare key), and Esc, ↩ and ⇥ without ⌘, ⌃ or ⌥ cannot be plugin shortcuts. On a page with its own keys (a `keys` scope: the Factory's pages) such a combo also does nothing while another pane has the keys, so W in the chat or the sidebar never closes a card. Plugin shortcuts do nothing while a terminal or nvim has focus, except ⌘↩, which presses over them too; a focused agent message field (the composer) keeps ⌘↩ to send its message. A button in a docked form (`form.dock`, the agent's question card) ranks above those: its key beats other buttons and an empty composer, loses to a composer with text, and does nothing while a terminal or nvim has focus. Defined in `SDUI/InputViews.swift` (`ButtonNodeView`) and `SDUI/KeyMonitor.swift`, combos parsed by `ClubmateKit/KeyCombo.swift`. In a plugin's sheet (the `sheet` node) Esc, ↩ and Enter press its cancel button (↩ and Enter not while a text field has focus), which has ⎋ in its tooltip; the sheet's other buttons keep their shortcuts and the page's buttons under it wait (`SDUI/SheetNodeView.swift`). Plugin shortcuts in use:

| Keys | Action | Plugin |
|---|---|---|
| ⌘R | Run the cron job now | cron |
| P | Pause or resume the job | cron |
| ⌘⌫ | Delete the job or task, or Remove run on an ended run's page in Agents (confirmed) | cron, backlog, agents |
| ⌘[ | Back from a run, graph, gate or Time and tokens page in the Agents main pane to the session you came from; in an aside, back to its parent (see [Asides](#asides-agents-section)); in a card session and in the discussion of a card, Back to the card (runs `factory.reveal {card}`, which shows the card page on the Factory screen; printed in the session's menu; see [Card sessions](agents.md#card-sessions)) | agents |
| ⌘↩ | The main button of the task: Start agent opens its sheet (↩ in it starts, ⎋ cancels); Open session, Open discussion or Open card goes to who has the task, and Send to board opens its popover on a task that is Not now; on a graph run held at a round cap Continue it, on a stopped graph run that can be continued Continue run, else open the session of the graph node that needs you, else a running step's output (Open ‹Step› output), else the running or start node's session; run the graph of a definition page with its input (↩ in the Input field too); on an untrusted graph Trust (then Trust in its sheet, where Esc cancels) | backlog, agents |
| ⌘↩ | Send review: opens the Send sheet for the review tab current in Neovim, also while Neovim has focus (status bar button "Send review") | editor-nvim |
| ⌘↩ | Open new session, on a session that was handed off (Agents only) | agents |
| ⌘↩ | Hand off, on the Hand off to a new session sheet (⎋ cancels); Retry, when the handoff stopped half way | agents |
| ⌘↩ | Start with Claude instead (Sign in while Claude is signed out), on the page that says why the picked agent can't start in this repo; Cancel has no key | agents |
| ⌘↩ | Remove the folder, on the Remove folder sheet (⎋ cancels); Close, once the folder left and a worktree stayed | agents |
| ⌘↩ | Archive the task, on the Archive sheet (⎋ cancels); Close, once something stayed | agents |
| ⌘↩ | Remove what is ticked, on the Clean up worktrees sheet (⎋ cancels); Close, once something stayed | agents |
| ⌘↩ | Add the ticked repos, on the Add repos sheet (⎋ cancels) | agents |
| ⌘↩ | Create gate on the New gate sheet, Save on the Edit gate sheet (⎋ cancels) | agents |
| ⌘↩ | Add on the Add secret sheet, Save on the Edit sheet, Save rules on the rules page (Settings › Secrets; ⎋ cancels a sheet) | secrets |
| ⌘↩ | Trust and run on a gate page whose graph changed (the trust card; Mac only) | agents |
| ⌘↩ | Save the resource limit kind's form (Settings › Agents › Resource limits, Edit or Add kind) | agents |
| ⌃⌘N | Open New Session. The menu of the header’s + also opens it. Choose a folder, worktree and agent. In the worktree picker, type to filter folders, worktrees and branches, ↑ ↓ move, ↩ selects, ⌘↩ makes a new branch with the typed name, Esc closes the picker. Send starts the session with the first message. | agents |
| ⌘N | New gate: opens the New gate sheet (on How gates work in Agents; also New gate in the workspace's Settings and New gate in ⌘K) | agents |
| P | Pause or resume the gate open in Agents | agents |
| E | Edit the gate open in Agents: which landings it holds (Into) or, for a Done gate, which sessions (Sessions) and what they wrote (Wrote), the graph that decides, its rounds and whether it is paused | agents |
| ⌘⌫ | Delete the gate open in Agents (confirmed; its verdict history goes too) | agents |
| ⌥1 / ⌥2 | An agent asks to hand its session off to another agent: Hand off / Don’t hand off (the owner only) | agents |
| ⌥1 / ⌥2 / ⌥3 | A graph step waiting for approval: Allow once / Always allow (asks first; only when the step's command can be a rule) / Reject | agents |
| ⌥R | Open review: the land review of this landing. On a lander's page (second header line while its landing is gated) the latest round's reviewer; on a land gate's page the reviewer of the live card or of the selected verdict | agents |
| ⌘[ | Back from a reviewer's page to where it was opened from (the lander, or the land gate's page) | agents |
| ⌥↑ / ⌥↓ | A repo child of a task: the repo before / after it in landing order that has a session, no wrap-around (buttons in the crumb); in a text field they stay caret movement | agents |
| ⌘. | Stop the graph run open in Agents (confirmed) | agents |
| ⌘N | Ask an agent to write a graph (on How graphs work in Agents; also New graph in ⌘K), ↩ on a part row asks for a graph that uses that part | agents |
| D | Mark the task done | backlog |
| T | Discuss: opens the Discuss sheet (what to talk about, the agent); ↩ in it starts the discussion, ⎋ cancels | backlog |
| N | Start work here: the agent of the discussion starts the work, after a text is agreed | backlog |
| X | The way back: End discussion or Keep in backlog in a discussion, Return to backlog on a board, Take back or Release in progress; it asks first when it closes a session or a card | backlog |
| W | Close the task as Won't do: opens a popover with the "Why it won't be done" field, ↩ in it closes the task with that reason | backlog |
| E | Edit the task's description, with the cursor at the end of the text; Esc leaves the text (it is saved), then E again (Done editing) shows it as a page | backlog |
| S / P | Open the task's Status / Priority menu (a `select` with `shortcut`; ↑↓ ↩ pick, ⎋ closes); no Status menu while the task is In progress | backlog |
| F | Send to board: opens the Send popover (the board, what goes with the task); ↩ in it sends the task as a card, ⎋ cancels; only while the Factory has a board | backlog |
| ⌘N | Ask an agent to add a cron job (How cron works; the app menu's ⌘N does the same while the Cron tree has the keys), ↩ on a schedule row asks for a job on that schedule | cron |
| E | Edit the cron job in a sheet; in the sheet, cancel the edit | cron |
| ⌘S | Save the cron job's edit form | cron |
| E | Edit the wiki page open in Wiki, in the workspace's editor | wiki |
| C | Show the cards attached to the wiki page; again (Back to page) shows the page; nothing on a page with no cards | wiki |
| ⌘Y | Show the wiki page's history; again (Back to page) shows the page | wiki |
| ↩ | Edit the task title (title focused); while editing ↩ saves it, Esc cancels | backlog |
| @ | In the empty Attachments field: pick a file to attach | backlog |
| ⌘I | Show the session's context, or back to the transcript; in the chat panel (no header button there) the dashed "Context" or "Transcript" chip at the end of the composer's chip row while it has chips, and "Transcript" while the detail shows and there are no chips, with the key in its tooltip; with no chips and no detail there is no control and ⌘I does nothing (user ruling 2 Dec 2026), while the panel shows a Claude session and no text field outside the panel has focus | agents, `SDUI/ComposerView.swift` |
| ⌥⌘R | A finished session with a result: show its transcript, or hide it and show the result alone; also from the prompt | agents, `plugins/agents/result_view.go`, `SDUI/Agents/TranscriptView.swift` |
| ⌥⌘I | Show the session's time and tokens (the session's menu and the popover of its context ring print it); ⌘[ goes back to the session | agents |
| T | On a session's Time and tokens page: open the menu of turns | agents |
| D / A / M | On the workspace's Time and tokens page: open the menu of days, agents or models. As for every bare key, a text field with the focus takes the letter, and an open menu takes it as its own | agents |
| ↩ | On a row of the tools table: open the chat at the longest call of that tool | agents, `SDUI/CollectionViews.swift` |
| ⌘R | Open the session's review on the Neovim screen (while it opened or received an open review; the header's Open review; the tooltip of the button on that review's card in the transcript names it too) | agents |
| ⇧K | Kill the selected process and its children (confirmed) | processes |
| ⌘N | New hook on the picked event (the app menu's ⌘N does the same while the Hooks tree has the keys, `hooks.new`) | hooks |
| E | Edit the picked hook (a hook of the user, project or local settings, a script of this Mac or an action; nothing on a read-only row or a hook that is off) | hooks |
| P | Turn the picked hook off or on; a project hook asks first in a question at the button | hooks |
| ⌘⌫ | Delete the picked hook (confirmed); nothing on a read-only row | hooks |
| ⌘↩ | Save the hook's form; in the question about turning a project hook off, Turn off | hooks |
| ⇧⌘R | Reveal the picked hook's file in Finder | hooks |
| ⇧⌘R | Reveal the selected process's executable in Finder | processes |
| [ / ] | Previous / next board, on a board page | factory |
| I | Needs you, on a board page | factory |
| ⇧B / ⇧W / ⇧T / ⇧J | The board's Board view / Workflow / team / Journal, on every view of a board (the segmented control in the header does the same); Esc on a view other than Board goes to Board (on Workflow it first goes from the rows of the step to the list, then clears the picked step) | factory |
| ⌘[ , Esc | Back on a card, gate or profile page, on the changes of a card (to the gate or the card that opened them), on the Discussion and on the Memory cleanup of a daily retro: the page before it in this window's history (gate → card → Back is the gate); a page that is gone is skipped | factory |
| T | Check the change: run a trial card along the route (any view of a board: on Workflow by key, on the others in •••; only for a draft or a pending change) | factory |
| C | Ask the Board writer to change the board (Workflow page; also in ••• of each view) | factory |
| j / k, ↓ / ↑ | Next / previous step of the list, or row of the panel after Tab (Workflow page) | factory |
| Tab / ⇧Tab | From the list of steps to the rows of the step (its cards, who works here, where it leads, the merge settings), and back (Workflow page) | factory |
| ↩ | Open the row under the cursor (Workflow page): on a step go to its rows; on a row the card, the role, the step it leads to, the merge settings or the instructions | factory |
| ⇧Z | Full screen picture of the route, and back to the steps; Esc goes back too (Workflow page) | factory |
| click, j / k, ↓ ↑ → ← | On the picture of the route: pick a step, the next one, the previous one, in the order of the route. The picture shows its moves and the strip beside it names them | factory |
| Tab / ⇧Tab | With a step picked: mark its next / previous move; with none picked: pick the first / last step (picture of the route) | factory |
| ↩ | With a step picked (picture of the route): Change who does it, the page of the step's role; on the final step Change who decides, the merge settings; with a move marked: pick the step at its other end | factory |
| M | Merge settings: whether a card merges or opens a pull request, who decides at the final step without you, after how long, and which cards always wait for you (Workflow page, or ••• of any view of the board; only when the board has a final step); the form opens with the keyboard on the first choice: ↓ ↑ move, ↩ chooses, ⇥ goes to the next control; Esc closes the form, or Add a rule in it | factory |
| B | Branches: the branch that the cards of the board merge into, and how their branches are called (Workflow page); the form opens with the keyboard on Merge into; Esc closes the form | factory |
| J / K, ↓ / ↑ | Next / previous row (team page and the page of a role); next / previous choice while the form of a role is open | factory |
| ↩ | Open what the cursor is on (team page and the page of a role): a role opens its page, an agent its page, a step on Workflow, an invitation or a request to join its form, `Give it to ‹agent›` gives the agent the role; in the form of a role: check or uncheck the choice | factory |
| J / K, ↓ / ↑ and ↩ | Next / previous board, and pick it (Move a board to a server, from “Move a board here”) | factory |
| C | Change who has the role under the cursor (team page), or the role of the page | factory |
| E | Open the instructions of the board for the role under the cursor, or the role of the page (team page) | factory |
| ⇧E | Export the board to `<title>.factory.json` in the workspace folder (Workflow page; also in ••• of each view) | factory |
| R | New role: opens the Board writer (team page) | factory |
| N | New agent (team page; for the role whose form is open); add a note (page of an agent) | factory |
| E / R | Edit the agent; run a retro now (page of an agent) | factory |
| J / K, ↓ / ↑ and ↩ | Next / previous row, and open it (page of an agent): a card, a role, a step, its memory, its instructions, its cards in the Journal, Choose who takes over | factory |
| U | Undo the first new or changed retro note (page of an agent and its Memory); a lesson of a daily retro goes from each agent that has it | factory |
| M | Mark all new and changed retro notes read (page of an agent and its Memory), with the copies that other agents have of a lesson of a daily retro | factory |
| J / K, ↓ / ↑ | Next / previous row on Daily retro (problem, card of the open problem, agent of the cleanup), problem in its Discussion, or lesson on its Memory cleanup | factory |
| ↩ | On Daily retro: open or fold the agreed problem under the cursor, open the discussion of another problem, the card or the cleanup of the agent; on Memory cleanup: open or fold the lesson or the group, or show more | factory |
| [ / ] | Older / newer day, on Daily retro | factory |
| T | Open the discussion of the problem under the cursor, or of all problems (Daily retro) | factory |
| U | Undo the cleanup of the day, after a question (Daily retro, only while it can be undone) | factory |
| R | Run the cleanup (Daily retro, only while the nightly cleanup is off) | factory |
| O | Open the session of the picked agent (Discussion of a daily retro) | factory |
| B | Bring the lesson under the cursor back to the agents that had it (Memory cleanup) | factory |
| Esc | On the New agent form of a role: back to the form of that role. On the picture of the route: drop the marked move, then the pick, then go back to the steps. On Workflow with no open form: from the rows of the step to the list, then clear the picked step, then the board. On a card and its Timeline, Description and All steps, Workflow, the team, the page of a role or an agent, a gate, the Journal and New card: close the open form, else go back (the board from Workflow, the team and the Journal, the cards from History, the team from a role or an agent, the card from its pages, the page under the sheet from New card, the page a gate page was opened from: Needs you or the board) | factory |
| J / K, ↓ / ↑ and ↩ | Next / previous row of the Journal, and open it: the card; the transcript on a retro row | factory |
| Esc | Back from a card page with no open form to the page it was opened from (the board, Needs you, a gate or the Journal; the card's board when there is none) | factory |
| H | Show History, the picture of how the cards went through the steps, or go back to the cards (Journal) | factory |
| P | Next period of the Journal and of Time and cost: 7 days, 30 days, all time (not with a card filter). The choice is stored | factory |
| T | Time and cost of the board, or of the card of the filter (Journal, while History shows) | factory |
| ↑ ↓ or j k / ← → | In History: the visit in the step above or below / the card's visit before or after; the picked card is drawn in accent and the box names the visit, its hours and its time | client (`cardpaths` node) |
| ↩ / Esc | In History: open the picked card / drop the pick (Esc without a pick goes back to the cards) | client (`cardpaths` node) |
| ← → / Esc | On the chart of days in Time and tokens (click it first): the day before or after / back to the last day with a stop | client (`timedays` node) |
| F | On a card page: open its Timeline. On the Timeline: moves only, or all entries again (also on the iPad). On the Journal (not in History): show the posts and retros, or hide them again; the other kinds of events stay as they are, and with only posts and retros on F does nothing, since one kind always stays | factory |
| T | Write to the card's thread: opens the thread form and moves the focus to its field (Esc folds it and keeps the text) | factory |
| ↩, ⌥↩ | In a field of a Factory form: send the form, as its main button does (post to the thread, save, move, send back); new line. On New card, which has two ways to send, ↩ is a new line too and ⌘↩ sends | factory |
| ⇧@ | Mention a person, a role or an agent in the card's thread: opens the thread form as T does | factory |
| ↑ ↓, ↩, Esc | While the list of names after `@` is open in a text field (`mentions`): move, take the name, close only the list. With the list closed the keys work as before (↩ sends the form). Also on the iPad | client (`textField` `mentions`) |
| N | Next question of a card page that asks several, after a check list or in Other (a pick in a radio list moves on by itself) | client (`button` `next`) |
| ↩ | On a card page at a gate, or with a gate given back to you: open the gate page to approve, until J or K picks a row | factory |
| D | Move the card to the step of the done column (card page, only while it can move there) | factory |
| E | Edit the card's title and text, and the branch it merges into while its code has not started | factory |
| S | Move the card to a step, also past a gate: j k or ↑ ↓ pick the step, ⌘↩ moves, Esc cancels. On the page of a part only while its step waits for you | factory |
| P | Set the card's priority (j k or ↑ ↓ pick, ↩ sets, Esc cancels) | factory |
| W | Mark the card won't do (card page); while an agent works on it, first the form Stop work on #N?, which Esc cancels. When an agent suggests closing the card: Close #N, with the note in the field. On the page of a part: leave the part out, after a question (only while no open part builds on it) | factory |
| B | On a card page: Keep and restart when an agent suggests closing the card (with the note), Bring back on a closed card | factory |
| H | Wait for a card (card page): pick the card to wait for and the step that waits; on a card that waits, change its waits (↑ ↓ choose, / filters, ↩ takes the card, ⌘↩ saves, Esc cancels) | factory |
| L | Attach the card (card page) to a wiki page, a task or another card: type to search, ↑ ↓ choose, ↩ attaches, Esc cancels | factory |
| ⇧L | Copy `card #N` (card page), the text that links to the card in a task, a wiki page, a document or another card | factory |
| J / K, ↓ / ↑ | Next / previous part (card page, only while the card has open parts or its parts are being put together); next / previous expert, while the page shows the opinions or the votes of the card's step (card page; gate page, for the votes on the card it shows). On a card page one cursor goes on from them through the rows of Documents, then of Decisions, then of Attached to, also the Show N more rows | factory |
| ↩ | Open the part under the cursor, or open and close the finished parts (card page with parts); open or fold the whole opinion or vote of the expert under the cursor; open the version of a document, open or fold a decision, open the page, task or card it is attached to, or show more rows (card page) | factory |
| X | Continue without the expert under the cursor: opens the question, ⌘↩ answers it (card or gate page, only while the experts are awaited); in the form of a role on the team page: the experts of the step under the cursor, else of the step that opened the form | factory |
| O | Open the card's session in Agents, while it has one; on a card or gate page with opinions or votes, the session of the expert under the cursor | factory |
| Y | Make the gate that the Analyst skipped apply to the card (`factory.gate-apply`; card page and its All steps, only while the route has such a gate): the gate opens each time the card next leaves that step | factory |
| R | Open the card's review in the review tool the user chose (card or gate page, only while the card's worktree folder exists and a review tool is chosen; the button and the hint name the tool when it is not the editor); on a card with landed parts: show or hide the list of its reviews; on the page of a landed part: the review of that part. New role, which opens the Board writer's session to add a role (team page) | factory |
| j / k, ↓ / ↑ | While the list of a card's reviews is open: next / previous review (card and gate page) | factory |
| ↩ | While the list of a card's reviews is open: open the picked review in the review tool; the list stays (card and gate page) | factory |
| Esc | Close the list of a card's reviews (card and gate page) | factory |
| A | Press the main button of the gate: Approve, or Start merge at the final gate | factory |
| Q | Ask an agent about the card at the gate: opens the form | factory |
| B | Send the card at the gate back to a step: opens the form with the step picker | factory |
| C | On a gate page, and on the page of a card that waits for you at a gate: Discuss (opens the form: the agent and what to talk about; ⌘↩ starts, Esc cancels), or Open discussion while you talk; it works while the list of reviews is open (R) and closes that list | factory |
| V | Open the first document of the card at the gate (gate page, only when the page lists documents); on a card page while the experts vote: open the gate to decide it yourself | factory |
| ⌘↩ | Ask, send back, move or save in the open form of a Factory page (Cancel closes the form); on the page of a stuck card, with no form open, try again; on a card page that asks you, with no form open, send your answers, or post to the thread while its form has the caret (not while the session beside the card has the keys; ⌘↩ is the only key that sends an answer); on the team page it applies the form of a role or its instructions; with no form open, try a blocked part again (the page of the part; on a card with parts, the part under the cursor), or ask the experts again when none of them gave an opinion; on Workflow it switches the board on, or applies the merge settings or the branches and adds a rule while their form is open; on a card that did not start or merge because of its branch, with no form open, press the main button of that block; in the sheet New card it adds the card | factory |
| ⇧Q | Ask an agent about your comment: Ask again, or Ask when no agent got it (card and gate page, only while the page shows the button) | factory |
| ⌥1–⌥9 | Pick that step in the Send back form of a gate page, or that agent in the list of an Ask form (gate and card page) | factory |
| G | Take back what a fallback decided for you (`factory.give-back`), on the card's page while its approved merge has not happened yet; in the form of a role on the team page: who decides after the step, chosen as with X | factory |
| ⌥D | On a card page that asks you a question with options: Ask in a doc (also while a field of the question has the caret; not while the session beside the card has the keys) | factory |
| ⌥Q | On a card page or in the preview of Needs you, while a doc of the card waits: Open the doc; on the page of that doc: Back to the card, as ⌘[ | factory |
| ⌘Z | On a card page or in the preview of Needs you, while the answers of a doc are held for 5 s: Undo (in a text field it stays the field's own undo) | factory |
| ⌥1, ⌥2 | On a card page or in the preview of Needs you, when no doc came: Ask again, Answer here | factory |
| ⌥1–⌥9 | On a card page that asks you: pick that option of the open question; ⌘↩ sends (the key after the last option opens Other). Also on the iPad for a question with one pick, while the caret is not in the field of Other. A held key does nothing | factory |
| ⇧M | Mark all read on While you were away: the rows that were on the page go, what came later stays | agents |
| ⌥1 / ⌥2 / ⌥3 | More rounds / take it by hand / to the Analyst for the blocked card picked on While you were away | agents |
| V | Open the card's pull request on GitHub or GitLab in the browser (card page, only when the card has one) | factory |
| B | Send the card back to the developer when its pull request has failed checks, a conflict or asked changes, was closed, or did not open (card page) | factory |
| W | Won't do for the blocked card picked on While you were away (confirmed) | agents |
| G | Take back what was decided without you, for the card picked on While you were away: its gate asks you again | agents |
| ↑ ↓ or J K / ← → / ↩ | On While you were away: the row above or below / fold or unfold / open | agents |
| Tab | On Needs you (Mac): move between the list and the preview of the picked card; ↩ on a row picks it, ↩ on the preview's button opens it | factory |

## Quick session

The field ⌥⌘N opens. Its keys work by the key's place, so they are the same on every layout; while an input method composes a word it gets the keys first.

| Keys | Action |
|---|---|
| ↩ | Start a session with the text and go to its prompt |
| ⇧↩ | New line |
| ⌥Space | Dictate into the field: hold, or press at the start and at the end (Voice on) |
| Esc | Cancel the dictation; else close the field. The text stays for the next time, and the keys go back to where they were |

## Materials of a session

The list of the Materials button in the header of a session; "Materials" in the palette (⌘K) opens it too.

| Keys | Action |
|---|---|
| ↑ ↓ | The previous, next row |
| ↩ | Go to the message of the answer, or open the document |
| ⌥↩ | Go to the message that showed the document |
| Esc | Close the list |

## Lists: palette, file picker, pickers, switcher

Pickers are the fuzzy lists: the branch picker, opened by Switch branch in the palette or in a folder row's menu, and Open doc (⇧⌘D). The file picker is the composer's attach list (in a workspace of another computer the composer opens the system dialog), also opened by @ in Backlog's empty Attachments field.

| Keys | Action |
|---|---|
| ↑ ↓ (arrows in the switcher grid) | Move the selection |
| ⌃J ⌃N / ⌃K ⌃P | Move the selection down / up (text fields) |
| h j k l | Move left / down / up / right (switcher grid) |
| ↑ ↓, j k, ⌃J ⌃N / ⌃K ⌃P, ↩ | Welcome screen (a window with no workspace; not while the switcher is open): move the cursor over Open folder, Home and the recent workspaces, ↩ opens the one under it. The workspace picker opened from the switcher's + tile uses the same up and down steps; its ← → and h l no longer move between tiles |
| ⌫ | Close the highlighted workspace (switcher grid), like the × at the top right of the highlighted or hovered tile; it stays in Open Recent |
| ↩, ⌃L | Run, open, or choose |
| Esc | Close |

## Decision flow (the page of ⌥⌘J)

A key acts only on the step that is on the screen: for 0.4 s after a new step comes no key answers, and a key that is held down never does ([agents § Decision flow](agents.md#decision-flow)). A key with ⌥ or ⌘ also works while a field has the keyboard; a bare one then types.

| Keys | Action |
|---|---|
| ⌥1–⌥9 | Press that button (permission, landing, sign-in link, round cap, graph step), or pick that option of the question. With one question and one pick to make, the pick sends the answer; ⌥ and the number of Other opens its field |
| A, C, Q, B | On a card's gate: Approve, Discuss (or Open discussion), Ask in thread, Send back |
| ⇧Q | On a card's gate, when nobody answered your question: Ask again, or Ask |
| R | On a card's gate, when parts of the card landed: show or hide the list of its reviews; ↑ ↓ choose one, ↩ opens it in the review tool. Else: Review changes, the review of the card. Not there while no review tool is chosen |
| ⌘↩ | Send the answers, the text, the question, the send-back or the start of a discussion; in Send back ⌥1–⌥9 picks the step |
| ↩ | Press the marked button on a page with nothing to answer (Next, Review it now, open items, another workspace); in a field with several lines a new line |
| ↑ ↓ | Open the question above or below in a form with several questions; move the mark between the rows of the last page; elsewhere scroll |
| ⌥⌘L | Later: put this request at the end; nothing is answered |
| ⌥⌘O | Open the session, card, run or gate of the request, and leave the flow |
| ⎋ | Close the open form of a gate, its words stay; else leave the flow. In a field: ⌘[ leaves the flow |
| ⌘[ | Leave the flow |

The page of a question to a person takes ⌘↩ (Send), ⌥⌘L (Later: the next question), ⌥⌘O (Open), ↩ (Next) and ⎋. In the form Ask a person ⌘↩ sends and ⎋ cancels.

A step that is an ask doc takes the keys of the [ask doc page](#ask-doc-page-agents-main-pane-the-web-view-has-focus); ⌥⌘L, ⌥⌘O and ⌘[ work there too. Defined in `plugins/agents/decide_view.go`, `client/ClubmateProtocol` (`Decision`) and `client/Clubmate/SDUI/DecisionNodeView.swift`; on the iPad in `client/Companion/SDUI/DecisionKeys.swift`.

## Terminal list (Terminals in a folder's menu)

| Keys | Action |
|---|---|
| j / ↓, k / ↑ | Move the cursor |
| ↩ | Show the terminal on the Terminals screen, with the keys in it |
| m | The row's menu: Show, Rename, Restart, Close; j k, ↩ and ⎋ work in it |
| Esc | Back from the menu to the list; else close the list |

## Trees (sidebar focused)

| Keys | Action |
|---|---|
| j / ↓, k / ↑ | Move the cursor, skipping unfolded section labels (a folded one is a stop, so ↩ or l unfolds it); j past the last tree row steps onto the first docked row (Agents: Time and tokens), k from there back into the tree |
| l / → | Expand the item, then step to its first child; on a docked row, unfold it upward |
| h / ← | Collapse the item, then go to its parent; on "All sessions" (Agents, an open list) go back to all sessions; on a docked row, fold it. Every row with children folds, also one with a session that needs you |
| ↩ | On a row that opens a page (a session, a run, a graph, a gate): select it and focus the main pane, without folding; on a row with children that opens a page (`mirrorOf`, e.g. a wiki folder with its own page): select it and unfold it, never fold (l / h and → / ← fold it); a row with `open` and children unfolds too, except a session (Agents), which opens and never folds or unfolds its child sessions; on a group that has its own page (Needs you) open the page, without folding; else select a leaf item, or expand / collapse an item with children (a docked row unfolds or folds) |
| o | Same as ↩, but an item with children gets selected instead |
| ⌥↩, ⌥-click | Nothing on rows: a click or ↩ follows "Where a thing opens" (§ App and windows) |
| m | Open the menu of the row under the cursor; j k, ↩ and ⎋ work in the menu, which has no letter keys |
| ⌘⌫ | Remove the row under the cursor, always asking first: in Agents a session (Delete Session), an ended run (Remove run) or a gate (Delete gate); the row's menu entry with `key: cmd+delete`. On the iPad the same key in a plugin tree (Graphs, Gates) asks the same way |
| gc, / | Focus the sidebar's first text field, when it has one (Agents and Backlog: the search field); the field shows a `/` key cap while it is empty and not focused |
| g1–g9 | Agents: open the Nth numbered session or graph run, as ⌃⌘1–⌃⌘9; while g waits, the numbered rows show their digit |
| gl | Agents: the last session, and back, as ⌃⇥ |
| gn, gN | Agents: next, previous session that needs you, as ⌃⌘J, ⌃⇧⌘J |
| gt, gi | Agents: stay in the tree, go to the prompt |
| ⌃J, ⌃K | Agents: go to the prompt, the transcript, as ⌥⌘↓, ⌥⌘↑ (see § App and windows); other trees move the cursor as j, k |
| ? | Agents: show or hide the keys of the focused pane, as ⌘/ |
| < / > | Backlog: previous / next tag chip of the sidebar. Free in Agents: the sidebar has no filter row |
| Esc, ⌃[ | Fold the open docked row (also from a row inside it); in an open list of Agents (Board cards, Other runs, Landing, Service, Older) go back to all sessions, with the cursor on the row of that list; elsewhere back to the main pane (in Agents: the prompt you last typed in, see § App and windows) |
| ⌃L (sidebar on the left), ⌃H (sidebar on the right) | Back to the main pane |

`g` waits for the next key; a key that is not listed is swallowed. The Agents chords (g1–g9, gl, gn, gN, gt, gi) work only in the Agents sidebar; the tree sends them to the plugin as `jump`, `last` and `needs` events. In other trees a key with ⇧, ⌘, ⌃ or ⌥ after g ends the wait and goes on to the app. Defined in `ClubmateKit/TreeKeys.swift` (`TreeChord`).

## Sidebar lists (Terminals, Processes, Neovim; list focused)

Focus moving to the sidebar, or a click on a Processes row, focuses the list; a click on an nvim or a terminal shows it and gives it the keys.

| Keys | Action |
|---|---|
| j / ↓, k / ↑ | Move the selection; on Neovim and Terminals only the cursor (an outline), so nothing starts or switches on the way |
| ↩ | Open: focus the main pane on the selected item; on Neovim and Terminals show the row under the cursor, starting an nvim that does not run |
| Esc, ⌃L (sidebar on the left), ⌃H (sidebar on the right) | Back to the main pane |

Other keys pass through. Defined in `SDUI/CollectionViews.swift` (`ListNodeView`), keys from `ClubmateKit/TreeKeys.swift`.

## Tables (plugin table focused)

A click on a row, or focus moving to the main pane, focuses the table; the selected row then shows the accent bar. Group headings are skipped.

| Keys | Action |
|---|---|
| j / ↓, k / ↑ | Move the selection |
| l / → | Expand the row, or step to its first child |
| h / ← | Collapse the row, or go to its parent row |
| ↩ | Follow the selected row's link (Cron's Show log; a click on the link does the same) |

Keys with ⌘, ⌃, ⌥ or ⇧ pass through (⇧K stays the plugin's Kill). Defined in `SDUI/TableView.swift`, rows in `ClubmateKit/TableKeys.swift`.

## Graph diagram (Agents main pane, a run or graph page)

Focus moving to the Agents main pane on a run or graph page focuses the diagram of the run or graph; the focused card gets an accent ring (the node that needs you first, else the first card).

| Keys | Action |
|---|---|
| j / k | Focus the next / previous card: layer by layer from the start, top to bottom inside a layer |
| ↩ | Open the focused card's session (a click on a card does the same); on an agent card whose session is not running or waiting, the first ↩ shows its last finished turn's panel (summary, Open ‹Role›) and the second opens the session; on a graph's definition page cards open nothing. With an edge selected (Tab): open that edge's trigger where it belongs: its session in Agents, Hooks or iPhone and iPad in Settings (a click on the edge does the same; a definition's edges open nothing) |
| Tab / ⇧Tab | Select the next / previous edge, left to right, and show what it does in words (hovering an edge does the same); j/k go back to the cards |
| - / + (=) / 0 | Zoom the diagram out / in (×1.25, 50…200%) / back to fit the pane width (never below 80%); the − + Fit buttons at its top-right do the same |
| o | Open the focused step card's full output in the editor the user chose (Full output in Neovim, named by that editor, in its output panel does the same; the board's ⌘O is Open Folder, so Full output has no ⌘ key) |
| h | Open or close History under the diagram (only when the run has moves) |
| ⇧Z | Show the diagram on the whole window, and leave it again (only on a page that offers Full screen beside the zoom buttons); Esc also leaves it |
| Pinch, ⌘/⌃+wheel | Zoom the diagram |

Keys with ⌘, ⌃ or ⌥ pass through. The zoom level and History stay per run (and the zoom per graph) until the app quits. Defined in `SDUI/GraphNodeView.swift` (`ClubmateKit/GraphViewState.swift`) and `SDUI/GraphFillView.swift` (a diagram that fills its pane: 0 and Fit fit it both ways; its cards are picked, not focused, with the keys of the Workflow page above).

## Drawn views (a `flow`, `lanes` or `runstrip` focused)

Cron's Does, a trigger's chain and empty lists are `flow`s; owners and runs as moves are `lanes`; Cron's runs are a `runstrip`.

When a pane holds several of them (or a table or graph), focus moving to the pane goes to the first one, top to bottom (a ghost-only `flow` takes none); a click on another one gives it the keys. No key moves between them.

| Keys | Where | Action |
|---|---|---|
| j / k | flow | Focus the next / previous card (the focused card gets an accent ring) |
| ↩ | flow | Open the focused card, or the selected edge's target (a click does the same) |
| Tab / ⇧Tab | flow | Select the next / previous edge and show its tooltip |
| ← / → | lanes | Select the previous / next move that opens something (accent ring) |
| ↩ | lanes | Open the selected move (a click on its dot does the same) |
| h | lanes with a title | Open or close the lanes |
| ← / → | runstrip | Select the previous / next run (the newest when none is selected; a click on a run does the same) |
| h | runstrip with a title | Open or close the axis (the Runs · N row with the counts stays; a click on it does the same) |

Keys with ⌘, ⌃ or ⌥ pass through. Defined in `SDUI/GraphNodeView.swift` (`FlowNodeView`, `FlowKeys`), `SDUI/LanesView.swift` and `SDUI/RunstripNodeView.swift`.

## Board columns (a `board` focused)

The Factory's boards are a `board` node: columns side by side, cards in them. The cursor is local (no event per key). A Factory page prints no keys; ⌘/ lists every key of the page, also while the board has the cursor (the board node takes the page's `keys` hints).

| Keys | Where | Action |
|---|---|---|
| j / k | board | Move the cursor to the next / previous card of its column (in the order drawn: groups after each other) |
| h / l | board | Move the cursor to the previous / next column, on the same row (the nearest card when the column is shorter); a rail opens while the cursor is on it |
| ↩ | board | Open the cursor's card: its page at once, then the card's `open` event (a click does the same) |

Keys with ⌘, ⌃, ⌥ or ⇧ pass through (⇧W, ⇧T and ⇧J of a Factory board page are its own). Defined in `SDUI/BoardNodeView.swift` (`ClubmateKit/SDUIBoardCursor.swift`).

## Agent composer (Agents section or Wiki chat panel, prompt focused)

Focus moving to the Agents main pane (switching to the section, Esc or ⌃L/⌃H from the sessions tree, ⌘N's new session, ⌃⌘↓/⌃⌘↑) lands in the prompt when the session shows one; ⌘N and ⌃⌘↓/⌃⌘↑ wait for that session's prompt, not the one shown before (the rules: [SDUI protocol](sdui-protocol.md) § Focus). Switching back to a section returns focus to where it was when you left it (the prompt, the sessions tree, the terminal), unless that sidebar has been hidden since.

| Keys | Action |
|---|---|
| ↩ (or ⌘↩) | Send the prompt; while a turn runs, add it to the running turn (agents that support steering) or queue it for the next turn. While the command list is open ↩ inserts the command instead |
| ⇧↩ / ⌥↩ | Insert a newline |
| Esc, ⌃[ | Agents: step out to the transcript (to the tree when the session has no messages); the turn keeps running. The first 20 times on this Mac that Esc leaves the prompt of a running turn, the status bar says "⎋ left the prompt · ⌘. stops" for 4 s. With the command list open, Esc closes it first. Wiki chat panel: stop the running turn |
| ⌘. | Agents: stop the running turn (see § App and windows) |
| @ (at the start of a word) | Attach a file through the file picker. In a workspace of another computer @ stays text |
| ⌘V | With an image on the clipboard (a screenshot copied with ⌃⇧⌘4, an image copied in a browser) or image files copied in Finder: attach them as images (`Pasted image.png`) instead of pasting; text on the clipboard pastes as usual. A pasted or dropped path to an image file is attached too, and leaves the text when the attachment is saved; when it cannot be attached, it stays. The drop of another file puts its path in the text at the caret; for a workspace of another computer each dropped file is attached |
| / (at the start of the prompt) | List the agent's commands, filtered by what follows |
| ↑ ↓, ⌃J ⌃N / ⌃K ⌃P, ↩ / ⇥ | Move in the command list, insert the command |
| ⌃K | Agents, no command list open: leave the prompt for the transcript, as ⌥⌘↑ (when the session has no messages, for the queue above the prompt; with no queue the prompt keeps the focus; see § App and windows) |
| ⌃H, ⌃L | Agents: one column left, right, straight from the prompt (main prompt ⌃H → sessions tree; see § App and windows) |
| ⇥ | In an empty field that shows a suggested prompt ('Try "…" · ⇥ to use', the first session on a Mac, [First run hints](agents.md#first-run-hints)): put the prompt in the field |

While an input method is composing (marked text), ↩ and Esc go to it. Defined in `ClubmateKit/Composer.swift` (`ComposerKey`, `takePastedImages`) and `SDUI/ComposerPaste.swift`.

The chip under the prompt is one control per part (mode, model · effort, the other options while one is set or in a child session, Finish); with Full Keyboard Access, ⇥ reaches each part and Space opens its list. In the model · effort panel:

| Keys | Action |
|---|---|
| ↑ ↓, j k | Move in the column |
| ← →, h l | Go to the other column (Model, Effort); the cursor starts on its current value |
| ↩ | Pick the value under the cursor and close the panel |
| Esc | Close the panel |

Defined in `SDUI/ComposerChipView.swift` (`ChipColumnsPanel`).

## Agent transcript (Agents section or Wiki chat panel)

In Agents the transcript moves like the tree: the focused block has a 2 pt accent bar at its left edge. Blocks are the prompt, a thought, the plan, an actions group (each action while the group is unfolded), the answer and a card (in-transcript cards and the pending request docked above the prompt); notes and turn lines are not blocks. Focus arrives on the newest block; a click on a block focuses it. While the bar is on an older block, new output does not move the transcript and the status bar says "↓ N new · G" (only blocks below count, not rows Show earlier loads above; the bar on the pending card follows new output like the newest block). The cursor rules are shared with the iPad (ClubmateProtocol `TranscriptCursor`); the Mac's blocks come from ClubmateKit `TranscriptBlocks`.

| Keys | Action | Where defined |
|---|---|---|
| click, Esc from the prompt, ⌥⌘↑, ⌃K | Agents: focus the transcript A click on message text keeps the text selection |
| ⌃J, ⌥⌘↓ | Agents, transcript focused: go to the prompt of its column, the draft kept, as i | `SDUI/Agents/AgentsFocus.swift`, `ClubmateKit/AgentsKeys.swift` |
| j / ↓, k / ↑ | Agents, transcript focused: next, previous block | `SDUI/Agents/TranscriptView.swift`, `ClubmateKit/AgentsKeys.swift` (`TranscriptKey`), ClubmateProtocol `TranscriptCursor.swift` |
| l / →, h / ← | Agents, transcript focused: unfold the block, then step into an unfolded actions group; fold the block, from an action in a group fold the group | same |
| ↩ | Agents, transcript focused: fold or unfold the block; on an [offer card](agents.md#offer-cards), run the offer (from the prompt: ⎋, then ↩ while the bar is on the card); on the pending card docked above the prompt, give the card the keys; on Show earlier, show earlier rows | same |
| gg, G | Agents, transcript focused: first block (when the transcript shows only its newest rows, Show earlier runs too), newest block, the transcript follows new output again | same |
| ⌘C | Agents, transcript focused, no text selected: copy the focused block as Markdown (an action with its diff or output in a fence, a group as a list); the status bar says "Copied as Markdown". A text selection copies as usual | `SDUI/Agents/TranscriptView.swift`, `ClubmateKit/TranscriptBlocks.swift` |
| gf | Agents, transcript focused, on a Read or Edit block (an action that opens a file): open its file in the editor the user chose in Settings › Code and terminal. On other blocks the status bar says "No file on this block". The which-key line after g offers f only on such a block, with the name of the editor; with no editor chosen the action and the f are not there. ⌘O stays Open Folder | `SDUI/Agents/TranscriptView.swift`, `ClubmateKit/AgentsKeys.swift` (`TranscriptChord`) |
| g1–g9, gl, gn, gN | Agents, transcript focused: as in the tree (Nth numbered session, last session, next and previous that needs you) | `ClubmateKit/TreeKeys.swift` (`TreeChord`), `SDUI/Agents/AgentsFocus.swift` |
| gt, gi, gc | Agents, transcript focused: go to the tree, the prompt, the sidebar's search field | same |
| ? | Agents, transcript focused: show or hide the keys of the focused pane, as ⌘/ | `SDUI/Agents/TranscriptView.swift` |
| i, a | Agents, transcript focused: go to the prompt, the draft kept; physical keys, so they work in any keyboard layout | `SDUI/Agents/TranscriptView.swift`, `ClubmateKit/AgentsKeys.swift` (`TranscriptKey`) |
| Space, ⇧Space | Agents, transcript focused: page down, up | `SDUI/Agents/TranscriptView.swift` |
| ⇥ | Agents, transcript focused, messages wait above the prompt: go to the first message of the queue | `SDUI/Agents/TranscriptView.swift`, `ClubmateKit/AgentsKeys.swift` (`TranscriptKey`) |
| ⇥, ⇧⇥ | Queue focused: next, previous message or button of an open message; after the last to the prompt, before the first to the transcript | `SDUI/Agents/WaitingViews.swift`, `ClubmateKit/AgentsKeys.swift` (`WaitingStop`) |
| Space, ↩ | Queue focused: open or close the message, press the button | `SDUI/Agents/WaitingViews.swift` |
| ↑, ↓ | Queue focused, on an open message: scroll its text | same |
| Esc, ⌃J | Queue focused: to the transcript of the same column (to the tree when the session has no messages), to its prompt | `SDUI/Agents/AgentsFocus.swift` |
| ⌃H, ⌃L | Agents, transcript focused: one column left, right, as from the prompt (see § App and windows) | `SDUI/Agents/AgentsFocus.swift`, `ClubmateKit/AgentsKeys.swift` |
| Esc, ⌃[ | Agents, transcript focused: after g, end the wait; else step out to the tree (from an aside's transcript, to its parent's transcript first) | `SDUI/Agents/AgentsFocus.swift` |
| ⌘\ | Ask aside: about the passage selected in an agent message (also the first item of the message's right-click menu), else about the focused answer (the bar on an agent message), else about the whole last answer (also when the bar is on any other block); it opens beside the session (Agents section, a session that can have asides) | `SDUI/Agents/TranscriptView.swift`, `SDUI/MarkdownView.swift` |

After g the status bar shows the which-key line ("g → f file in Neovim · g first · 1–9 session · l last · n needs you · t tree · i reply"); the next key ends the wait, a key that is not listed is swallowed, a key with ⌘, ⌃ or ⌥ goes on to the app. The tooltip of Open in Neovim on an edit card names gf only while its block has the bar; a click works without a key.

## Agent Browser window (during a handoff)

| Keys | Action | Where defined |
|---|---|---|
| ↩ | Done: hand the page back to the agent (only when the page does not have focus and the find bar is closed; closing the window does the same) | `BrowserWindow.swift` (`ClubmateKit/PopupKeys.swift` `browserKey`) |
| ⌘F | Open the find bar over the page (again: focus it and select the query); the same bar as in the docs viewer | `BrowserWindow.swift` (`ClubmateKit/PopupKeys.swift` `browserKey`), `ClubmateDocument/WebPageFinder.swift` |
| ↩ / ⇧↩, ⌘G / ⇧⌘G, Esc | While the find bar is open: next / previous match, wrapping; Esc closes the bar and gives focus back to the page. ↩, ⇧↩ and Esc only in the bar's field, so the page keeps them | `BrowserWindow.swift` (`ClubmateKit/PopupKeys.swift` `browserKey`), `DocumentNodeView.swift` |

## Permission requests (Agents section or Wiki chat panel)

A pending request is docked above the composer.

| Keys | Action |
|---|---|
| ⌥1 ⌥2 ⌥3 | Allow once · Always allow · Reject: the key each option carries (`shortcut`, in the tooltip of its button); works while the prompt has a draft and leaves it untouched. ⌥2 (or a click) opens the Always allow confirm instead of answering. Always reject sits in the card's ••• menu without a key. A request whose options carry no keys keeps ⌥N in button order, "always" options without a key |
| ⌥1–⌥7 | Card of a message to another workspace whose session you pick: send it to that session, in button order; the key after the last session denies. The bare digits do the same under the condition below; y does nothing there, n denies |
| ⌥2 again / ⎋ or ↩ | In the Always allow confirm: store the rule and allow / Cancel (the default); nothing is sent before ⌥2 |
| 1 2 3 | The same without ⌥ (bare 2 opens and confirms Always allow too), only while the session's prompt is focused and empty, the session's transcript is focused (not while g waits), or the request card has focus (click it, or ↩ on its block in the transcript); typed into a prompt with a draft, the digit goes into the draft |
| y / n | Allow once / Reject once, under the same condition as bare digits |

Outside the Always allow confirm, Esc does not answer the request: in Agents it steps out of the prompt and ⌘. stops the turn; in the Wiki chat panel Esc stops the turn. Defined in `ClubmateKit/PermissionKeys.swift` and `SDUI/Agents/PermissionCardView.swift`.

## Repo requests (Agents section or Wiki chat panel)

A connect request (`Connect a repo?`), a Land request (`Land ‹repo›?`) or a Done gate's held-turn card is docked above the composer. The card has the keys as soon as it shows, unless you are typing, and until you click the composer; ⌥1–⌥3 work either way.

| Keys | Action |
|---|---|
| ⌥1 ⌥2 ⌥3 | Connect card: Connect the ticked repos · other folder for the focused repo (not in a workspace of another computer) · Don't connect |
| Space | Connect card: un-tick or tick the focused repo; un-ticked repos are skipped |
| ↑ ↓ | Connect card: move between repos; moving past the third opens the folded ones |
| ⌥1 ⌥2 ⌥3 | Land card: Review (opens the repo's diff, never merges) · Merge · Leave it unlanded (⌥3 again confirms, Esc or ↩ cancels) |
| 1 2 3, y n | Connect card: the same without ⌥ (y Connect, n Don't connect), under the rule of § Permission requests: the card has the keys, the prompt is empty, or the transcript is focused |
| 1 2 3, y n | Land card: the same without ⌥ (y the `allow_once` answer: Review, or Merge on a gate's rounds card; n the `reject_once` answer: Leave it unlanded, which asks to confirm), only while the card itself has the keys (it takes them when it shows, a click, or ↩ on its block in the transcript); never from an empty prompt or the transcript, so a stray digit does not merge |
| ⌥1 ⌥2 ⌥3 | Land review card ("‹graph› still asks for changes after N rounds"): Land anyway · One more round · Stop |
| ⌥1 ⌥2 ⌥3 | Held turn card ("‹graph› still asks for changes after N rounds" / "‹graph› ended without a verdict"): Accept as done · One more round (Check again on "Couldn't check this turn against its gates") · Stop |
| ⌥1 ⌥2 ⌥3 | Held tool call card ("‹graph› still asks for changes after N rounds" / "N gates still ask for changes"): Run anyway · One more round · Stop |
| ⌥1 ⌥2 | Landing queue card ("Land into ‹branch›?"): Land · Not yet |
| ⌥1 ⌥2 ⌥3 | Card of a discussion ("#7 is updated"): Start work here · Send to board (opens its popover; only with a board, else ⌥2 is Keep in backlog) · Keep in backlog; not while a request waits, which has these keys then |
| ⌥1 ⌥2 ⌥3 ⌥4 | Card of a discussion of a Factory card ("Note for #12"): what the agent proposes (Send back or Approve) · the other one · End discussion · Change step, which opens the list of steps and the note (⌥1–⌥9 pick a step, ⌘↩ sends back, Esc closes it). Not while a request of the agent waits, which has these keys then |

## Agent questions (Agents section or Wiki chat panel)

A pending question (AskUserQuestion or an MCP form) is docked above the composer like a permission request.

| Keys | Action |
|---|---|
| ⌥1 ⌥2 ⌥3 ⌥4 ⌥5 ⌥6 ⌥7 ⌥8 ⌥9 | Answer with that option (printed on each option row) when the question has a single list of options; the answer is sent at once, with whatever is typed in Other as a note. The key after the last option (⌥3 with two options) puts the cursor in "Your own answer" and sends nothing |
| ↩ | In a text field of the question (e.g. "Other"): send the form |
| ⌘↩ | Send the form (in the tooltip of Send), also from an empty composer, when something is answered ([Needs an answer](agents.md#needs-an-answer)); until then it does nothing. A composer with text sends its message instead. On a card that a pick answers, Send shows once "Your own answer" has text. Not while a terminal or Neovim has focus |
| ⌥Q | Fold the card to one line, or show it again ([Question card fold](agents.md#question-card-fold)). Folding a card with one question puts the cursor in its answer field, which takes the composer's place; the chat draft stays. Only while a question card is docked |
| ⌥D | Ask in a doc: the button at the left of the card's footer (a card of a top-level session with a choice question) ends the card and sends the same questions to Claude as one ask doc ([Question card as a doc](agents.md#question-card-as-a-doc)). Works with no answer, also while the composer has focus (it does not type ∂); the answers given so far go with it. At a narrow card the button shows its glyph only. Only while a question card waits, and not while it is folded |

The ⌥D row is the card's `headerAction` (`plugins/agents/elicit_view.go`), drawn and keyed by `SDUI/Agents/FormHeaderActionView.swift`.

⎋ stays Stop the running turn and answers nothing; Skip has no key. With 2+ questions the rows have no keys: click them, or Tab to a row and press Space. Defined by the `choice` option `shortcut` props and Send's `shortcut` in `plugins/agents/elicit_view.go`, ranked in `SDUI/KeyMonitor.swift` (`KeyClaim`).

## Repos card (Agents section)

Only while the card has focus (a click in it, its header pill), never in the composer.

| Keys | Action |
|---|---|
| ↑ ↓, J K | Move between repos |
| ↩ | On a failed repo: Ask it to fix. On any other: open or fold the row |

Defined by the `keys` scope in `plugins/agents/repos_view.go`, handled in `plugins/agents/repos.go`.

## Asides (Agents section)

An aside opens beside its parent (at full width when the panes are too narrow for both; under an ask doc page, which stays on screen) or on its own page. Its keys are the `shortcut`s of its header buttons, so they work while the aside is on screen.

| Keys | Action |
|---|---|
| ⇧⌘\ | Full page ↔ Beside: the aside's own page with the parent's question pinned on top, or back beside the parent |
| ⌘[ | From the aside to its parent, scrolled to the option or passage it is about; from the full page the aside goes back beside it |
| ⌘] | From a parent to its aside beside it; again steps through its asides, newest first (Aside / Asides · N in the session's menu) |
| ⇧⌘↩ | Send back: the panel at the end of the aside |
| ⌘↩ / ⎋ | In the Send back panel: send / cancel (while the panel has focus; ⎋ in its text field goes back to the panel) |
| ⇧⌘K | Keep: the aside becomes an ordinary session |
| ⌥⌘⌫ | Close the aside: with focus anywhere in the aside beside its parent, or on its full page (as the selected session); the same as its header's × |

⌘W hides an aside (it stays open; ⌘] shows it again) and never closes it. Defined by the header buttons in `plugins/agents/aside_view.go` and the `keys` scope in `plugins/agents/aside_send.go`.

## Ask doc page (Agents main pane, the web view has focus)

The page is the shared document web view (`client/ClubmateDocument/Sources/ClubmateDocument/Web/ask.js`), the same on the Mac and the iPad; a field takes every key itself. ⌘[ (Back) and ⌥Q (page ↔ transcript) are the host's. The host must not take a bare key while this page has focus (n rejects a permission in the transcript, so the page never reaches it there). On the Mac the web view takes the focus when the page opens, and while it has the focus no key monitor of the app gets a key without ⌘, ⌥ or ⌃, nor ⌘↩ and ⌘\ (`AskDocKeys.host` in ClubmateKit, checked in `SDUI/KeyMonitor.swift`); ⎋ goes to the page too, so ⌘[ or ⌥⌘← leave it.

| Keys | Action | Where defined |
|---|---|---|
| ⌘[ | Back to the session's transcript (the session's name at the left of the page header; also when an aside is beside the page, whose header then has no ⌘[ of its own) | `plugins/agents/askdoc_page.go` |
| ⌥Q | On the page: back to the transcript (the second key of the page's Back, button prop `altShortcut`). In the transcript while a doc waits: open the doc (Open on the bar docked above the composer); while a permission or question card is docked above that bar, the bar has no ⌥Q, so the card keeps it | same |
| ↩, ⌘↩ | In the composer while a doc waits and the composer is empty: Send answers (the composer's Continue); with open questions it opens the page at the first open question with "↑ N left" and sends nothing. With text, ↩ and ⌘↩ send it to Claude as a prompt; the doc keeps waiting | `plugins/agents/actions.go`, `askdoc_page.go` |
| ⌘Z | In the session while the answers are held for 5 s after Send: Undo (the bar above the composer); the doc opens again with every pick, comment and note. While a text field holds text, ⌘Z edits the text and the Undo button still undoes the send | `plugins/agents/askdoc_page.go` (`askDockNode`, button prop `yieldsToText`) |
| ⌥N | In the session while the held or sent bar shows Next waiting: open that session | same |

Keys inside the page:

| Keys | Action | Where defined |
|---|---|---|
| j, k | Move the block cursor over the blocks of the doc (a question is one block; a figure is one block) | `Web/ask.js` |
| 1–9 | Pick that option of the focused question (a multi-choice question toggles it); ⌥1–⌥9 does the same on the iPad | same |
| 0 | None of these (multi-choice question): ticks it and clears the other boxes and Other | same |
| o | Other: open its field in the focused question | same |
| c | On a question: the note on its answer; on any other block: the comment (on a remark, the reply); on a figure it also works in the enlarged view | same |
| a | Ask aside about the focused option (after a hover or a pick), else the focused question, else the block under the cursor | same |
| ⌘\ | Ask aside about the selected passage of a block; with no selection, about the focused question, else the block under the cursor | same |
| n | Next open question (after the page was sent: open the next waiting session) | same |
| ⌥X | Not this approach: close the doc without answers and write the reason in the session (the header button, the first row of ···). Only while the page state offers it. A field of the page takes the key itself. On the Mac it also works with the focus outside the page, but not in a text field | `Web/ask.js`, `SDUI/DocumentNodeView.swift` |
| ↩ | Enlarge the figure under the cursor | same |
| ⌘↩ | Send answers; with open questions it moves to the first one, shows "↑ N left" and sends nothing | same |
| ⎋ | Close the menu; else, in a copy opened by Change answers, Cancel (nothing is sent); else let the focused question fold again | same |
| ↩ or ⌘↩, ⇧↩, ⎋ in a field (comment, reply, note, Other, answer, doc's note) | Save and leave the field; new line; cancel. A field never sends the doc. Blur saves too | same |
| ⌘↩, ⎋ in the Dismiss sheet | Dismiss the doc (the reason is required); cancel | same |
| + (=), −, 0, ⎋, c in the enlarged figure | Zoom in, zoom out, fit; close; comment on the figure (iPhone and iPad: = − 0 ⎋ c on the native figure screen, `FigureScreen`) | `Web/document.js` |

## Open items (Agents section, card or Open queue)

⌥O works on any screen; the rest only while the card or the queue has focus (a click in it, or ⌥O), never in the composer or a text field.

| Keys | Action |
|---|---|
| ⌥O | Open queue: every open item of the workspace, one queue in the main pane; ⌥O again goes back (Window › Open Items Queue) |
| ↑ ↓, J K | Move between items; the offers are walked one by one |
| 1 2 3 4 | Pick that option of the focused decision, or tick that offer |
| X | Tick the focused offer |
| O | Other: opens the focused decision's field; Esc or ↩ in it goes back to the card |
| A, then 1 2 3 4 or O | Ask aside about that option of the focused decision (or its Other), without picking it: A arms the card (the status bar shows "1–4 ask aside about · ⎋ cancel"), the number opens the aside beside the session or reopens it; ⎋ or any other key disarms. Nothing while the session can't have asides |
| ⌘↩ | Send answers; in the queue every answered session's, one turn each |
| L | Later: keep them open and fold the card |
| B | To backlog: one task per open item of the session (not on a night session's card, whose offers never go to the backlog) |
| ⌫ | No to the focused item |
| ⇧⌫ | No to all of the session's open items |
| ↩ | In the queue: open the item's session |

Defined by the `keys` scope in `plugins/agents/open_view.go`, handled in `plugins/agents/open_actions.go`. ⌥O is the Window menu's Open Items Queue (`ClubmateApp.swift`, `AppShortcuts.openItems`), which runs `agents.open-toggle`.

## Companion on iPad / Fold (hardware keyboard)

| Keys | Action |
|---|---|
| ⌥⌘N | Capture (File menu): opens the sheet New on Session (`docs/capture.md` § On the phone). Off while another sheet is open and without the right to write. ⌘N keeps New Session and New Task |
| ↩, ⇧↩ | In the sheet New: send to the picked row, new line (Return of the keyboard on the screen makes a new line) |
| ⇥, ⇧⇥ | In the sheet New: next, previous row |
| ⌥B | In the sheet New: the next board, when more than one is live |
| Esc | In the sheet New: close; the text stays |
| ⌥1 ⌥2 ⌥3 | The pending permission card's keys from the agents plugin (`shortcut` in its `card`): ⌥1 Allow once, ⌥2 opens the Always allow confirm sheet (nothing is stored until its Always allow button), ⌥3 Reject; Always reject in ••• has no key. On the card of a message to another workspace with several sessions: ⌥1 the session on the first button, ⌥2 Deny; the sessions in ••• have no key, and y does nothing |
| ⌥1 ⌥2 ⌥3 ⌥4 | In the chat of a discussion of a card, on the note over the composer: what the agent proposes (Send back or Approve), the other one, End discussion, Change step (a sheet; ⌘↩ sends back there); before the first note only ⌥3 (`CardNoteCard.swift`) |
| ⌘↩ | Send the composer's message (Session menu) |
| ⌥D | Ask in a doc: the "Ask in a doc" capsule in the docked question card's header (`elicitation.askDoc`, `QuestionViews.swift`), also while the composer has focus; the answers picked so far and the composer's text go with it. Only while a question card waits; on the iPhone the same action is the round doc button |
| ⌥X | On an ask doc page that waits: Not this approach (the "Not this approach ⌥X" capsule in the detail bar, from the page state's `reject`; `AskDocViews.swift`). On the iPhone it is the first row of ••• and has no key |
| ⌘Z | In a session while an ask doc's send is held and the composer is empty: Undo (the hold bar's Undo, `askDock` held; `AskDocViews.swift`) |
| ⌥N | In a session while the held or sent bar shows Next: open that session |
| ⎋ | On the copy that Change answers opened: Cancel, nothing is sent (the answer bar's "Cancel ⎋" and the page itself); on the iPhone Cancel is also in ••• (`AskDocViews.swift`) |
| ⌥1 ⌥2 ⌥3 | On a graph run's screen, a step waiting for approval: ⌥1 Allow once, ⌥2 opens the Always allow confirm sheet (only when the step's command can be a rule), ⌥3 Reject |
| ⌘↩ | On a graph run's screen held at a round cap: Continue (Session menu) |
| ⌘F | On an open wiki or doc page: the system find bar (WebKit's find interaction; also Find in Page in the page's •••) |
| ⌥↩, Esc | In the voice panel's confirmation of a dangerous action (any screen): Yes, No. ⌥↩ is ignored for the first 0.6 s, like a tap on Yes |
| Esc | In the voice panel while an utterance waits its 1 s before going to the assistant (any screen): Cancel |
| ⇧⌘F | Focus the current tab's search field: Agents, Factory, Backlog or Wiki (on the iPhone layout it pops to the tab root first); off on More (Edit menu, Search) |
| ↩ | In the Backlog list's search field (iPhone too), with a number that pins a task: open that task on the Backlog stack; typing never opens it |
| ⌃⌘S | iPad: show or hide the current tab's list column (list + detail ↔ detail only), the same as the sidebar button at the edge of the bar; where the detail would keep less than 640 pt (11-inch portrait) the list slides over the open page. Each tab keeps its state; from the reading view it leaves the reading view (View menu, Show List / Hide List) |
| ⌘B | iPad, on a wiki page: show or hide the chat panel (the Chat button in the page toolbar; View menu, Show Chat / Hide Chat). A 400 pt panel beside the page in a window wider than 1000 pt, which hides the list column until it closes; a sheet otherwise. ⌃⌘S while the panel is beside the page closes it. In the picker (focus in the panel) ↩ takes the suggested row, ↑ ↓ j k move, `/` focuses the filter and N starts a new session; All sessions has no ⌘[ on the iPad, ⌘[ stays Back in the detail column |
| ⌃⌘F | iPad: reading view on or off on a wiki page, a doc page or a session: no bars, no columns, prose min(780, width − 56) pt centred (a session: 680 pt), code and tables up to 1060 pt, the wiki margin folded; leaving restores the columns (View menu) |
| Esc, ⌃[ | iPad, in order: leave the reading view → close the list over the open page (11-inch portrait; when the list was the focused pane, the composer then gets focus) → with an Agents session open, step out: composer → transcript → session list → the composer you left → with the Inbox in the list column and no page open beside it, close the Inbox. The focused pane shows a 2 pt accent bar at its leading edge (transcript, list). Empty stops are skipped: a session with no messages steps from the composer to the list; a closed session has no composer stop; the iPhone layout has no list stop. A sheet or dialog over the session, and the voice panel's Cancel or No, take the key first. Never stops a turn (View menu: Close, or Step Out while the list is the focused pane; the ⌃[ item is "… (Alternate)"). Esc in the composer while it holds marked text (an input method) goes to the input method. The list stop ends on a tab switch, a push or pop, and in the iPhone layout |
| ⌘. | Stop the running turn, from the list, the transcript or the composer: opens the same confirmation as Stop in the header, or in ••• in a narrow window. While a turn runs, also when the session waits for you (Session menu, Stop) |
| ⌥⌘← ⌥⌘→ ⌥⌘↑ ⌥⌘↓ | Go straight to a pane, also from the composer: the session list (shows a hidden list), the open session's composer, the transcript (only when it has messages), the composer (Session menu, Go to List / Session / Transcript / Composer) |
| ⌃K, ⌃J | The same as ⌥⌘↑, ⌥⌘↓: the transcript, the composer, also from the composer, where ⌃K no longer deletes to the end of the line (Session menu, Go to Transcript / Composer (Alternate)) |
| ⌃H, ⌃L | The same as ⌥⌘←, ⌥⌘→: the list, the session, also from the composer, where ⌃H no longer deletes backward (Session menu, Go to List / Session (Alternate)) |
| i, a | Transcript focused (2 pt accent bar at its leading edge): focus the composer, the draft is kept |
| Space, ⇧Space | Transcript focused: page down, page up |
| j k ↓ ↑, l → h ←, ↩ | Transcript focused: next, previous block (2 pt accent bar at the block's leading edge; focus arrives on the newest block), unfold, fold, fold or unfold. The same rules as the Mac (CompanionKit `TranscriptCursorRows`, ClubmateProtocol `TranscriptCursor`); on the iPad layout an actions group lists its first 3 actions as blocks and then the row "Show all N", and there l / h show all or 3; a group of up to 3 has only its actions |
| gg, G | Transcript focused: first block (Show earlier runs too), newest block. While the bar is on an older block, new rows do not move the bar and a note "↓ N new · G" shows above the composer for 4 s (rows loaded above by Show earlier are not counted) |
| ⌘C | Transcript focused: copy the focused block as Markdown |
| 1 2 3, y n | Transcript focused: answer the pending permission card, as ⌥1 ⌥2 ⌥3 (y Allow once, n Reject once) |
| g1–g9, gl, gn, gN, gt, gi | Transcript focused: Nth numbered session, last session, next and previous that needs you, the session list, the composer; the which-key line shows above the composer while g waits |
| ?, ⌘/ | Transcript focused (⌘/ while a session is open, Session menu, Transcript Keys, also in the hold-⌘ list): a sheet with the transcript keys |
| Esc (note) | When Esc leaves the composer of a running turn, a note "⎋ left the prompt · ⌘. stops" shows above the composer for 4 s, the first 20 times on this device (count in the app's preferences, `agents.stopHintShown`) |
| ⌘[ | Back (the chevron or the back chip); on the iPad only inside the detail column; with the Inbox in the list column first the page beside it, then the Inbox (Go menu) |
| ⌘↩ | On a session that was handed off: Open new session (the Session menu's Send key takes that label and opens the new session in place while the session is closed, also while the Mac is offline) |
| ⌘1 ⌘2 ⌘3 ⌘4 ⌘5 | Tabs Agents · Factory · Backlog · Wiki · More; a tab that the workspace does not show (Factory without a board, Wiki without the wiki plugin) keeps its number and its key does nothing; on the iPad the tabs are buttons at the bottom of the list column, and the keys also work while the list is hidden; the tab in use closes the Inbox in the list column (Go menu) |
| ⇧⌘I | Inbox, pushed on the current tab; on the iPad in the list column while it stands beside the page (Go menu) |
| ⌃⌘↓, ⌃⌘↑ | Next, previous session among the rows the Agents list shows (asides and steps included, inbox copies skipped), wrapping around (Go menu) |
| ⌃⌘1–⌃⌘9 | The Nth row of the Agents list that `agents.sessions` marks `numbered` (top-level sessions and graph runs), in the order shown, inbox copies skipped (Go menu) |
| ⌃⌘J, ⌃⇧⌘J | Next or previous request in this workspace’s Needs you list, oldest first (Go menu) |
| ⌥⌘J | iPad: Answer What Needs You, the [decision flow](#decision-flow-the-page-of-j) of the workspace with the same keys (Go menu); absent with a Mac that has no flow |
| ⌃⇥ | The last session opened in this window, and back; a closed one drops out (Go menu) |
| ⌘N | New Session on Agents and Factory (the + of the Factory is New Card), New Task on Backlog; nothing on Wiki and More (File menu) |
| ⌥⌘R | A finished session with a result: show its transcript, or hide it and show the result alone (Session menu, Show Transcript / Hide Transcript; `SessionKeys.swift`) |
| ⌥Q | A session with a waiting ask doc: open the doc (the Open button of the bar above the composer, `AskDocViews.swift`); a docked card hides the bar, so a question card's ⌥Q never meets it |
| ⌥Q | A session with a question card: fold the card to one line and back (`ElicitationCard` in `QuestionViews.swift`) |
| ⌥Q | On an ask doc page: back to the session (`AskDocViews.swift`); the page's own keys are in § Ask doc page |

Listed in the iPad menu bar under Session. Defined in `client/Companion/Plugins/Agents/SessionKeys.swift`, key mapping in CompanionKit `PermissionRequest.keyed`, the run card's in `RunRequestCard` (`client/Companion/Plugins/Agents/RunDetailView.swift`); the pane ladder, the ⌥⌘ arrow targets, the ⌃H ⌃J ⌃K ⌃L map (`controlKeys`) and the hint count in CompanionKit `PaneLadder.swift`; ⌘., the ⌥⌘ arrows and ⌃H ⌃J ⌃K ⌃L in `SessionCommands` (`SessionKeys.swift`); Esc, ⌃[, ⌃H, ⌃J, ⌃K and ⌃L in the composer in `ComposerTextView.swift`; the transcript focus, its Esc, ⌃[, i, a, Space and the hint in `client/Companion/Plugins/Agents/SessionDetailView.swift`; the list's focus bar in `AgentsPlugin.swift` (`SessionListView`); the voice keys in `client/Companion/App/VoicePanel.swift`; ⇧⌘F (`TabSearchCommands`) and the per-tab field (`TabSearch`) in `client/Companion/App/TabSearch.swift`; the Backlog search field's ↩ in `client/Companion/Plugins/Backlog/TaskListViews.swift` (`TaskListView`); ⌃⌘S, ⌃⌘F, the iPad Esc and ⌃[ (`AppNavigation.stepOut`), ⌘[, ⌘1–⌘5, ⇧⌘I, ⌘N and the session keys (⌃⌘↓ ⌃⌘↑ ⌃⌘1–⌃⌘9 ⌃⌘J ⌃⇧⌘J ⌃⇥, with CompanionKit `SessionJumps`) in `client/Companion/App/AppKeys.swift` (View, Go and File menus).

## Review (Neovim screen, a review tab current in Neovim)

The review's file panel is the diffview fork's, inside nvim; its keys are in the nvim table below. The app adds:

| Keys | Action | Where defined |
|---|---|---|
| ⌘↩ | Send review: opens the Send sheet for the review in Neovim's current tab (the status bar button "Send review"; also while Neovim has focus, since ⌘↩ never reaches it; only while the review has open comments) | `plugins/editor-nvim/view.go`, `plugins/editors/internal/reviews/sheet_view.go` |
| ⌘↩ | In the Send sheet: send the open comments to the chosen session; on a card's review: Send back with the open comments of all reviews of the card | `plugins/editors/internal/reviews/sheet_view.go`, `SDUI/FormSheet.swift` |
| ⌥↩ | In the Send sheet of a card's review: Post to thread (the card stays, no agent is notified) | `plugins/editors/internal/reviews/sheet_view.go` |
| ⌥1–⌥9 | In the Send sheet of a card's review: pick the step to send the card back to | `plugins/editors/internal/reviews/sheet_view.go` |
| ⎋ | In the Send sheet: cancel | `SDUI/FormSheet.swift` |

## Chat column session picker (Neovim and Wiki, the picker has focus)

The picker keys act only while the picker has focus, so they never reach Neovim, a terminal or the composer. Defined by the agents plugin (`plugins/agents/chat_panel.go`); the client draws the list and its filter.

| Keys | Action | Where defined |
|---|---|---|
| ↩ | Take the focused row (the suggestion when the picker opens); in the filter field, the first match | `plugins/agents/chat_panel.go`, `SDUI/CollectionViews.swift` |
| ↑ ↓, J K | Move between the rows | `SDUI/CollectionViews.swift` |
| N | New session | `plugins/agents/chat_panel.go` |
| / | Focus the filter field; ⎋ clears it | `SDUI/CollectionViews.swift` |
| ⌘[ | In the chat after the pick: All sessions, back to the picker | `plugins/agents/chat_panel.go` |

## nvim (Clubmate distribution, leader `,`)

Defaults of the bundled nvim distribution (`nvim-distro/`). Keys in normal mode unless noted. The user layer (`~/.config/clubmate/lua/user/keymaps.lua`) can add or override any of them.

| Group | Keys | Action | Where defined |
|---|---|---|---|
| Find | ,ff / ,fg / ,fb / ,fh | Files, live grep (plain text; ⌥R in the picker toggles regex), buffers, help tags (snacks picker) | `lua/clubmate/keymaps.lua` |
| Find | ,fr / ,fs / ,fi / ,fd | LSP references, document symbols, implementations, buffer diagnostics | `lua/clubmate/keymaps.lua` |
| Find | ,fy | Registers | `lua/clubmate/keymaps.lua` |
| Find | ,, | Resume the last picker | `lua/clubmate/keymaps.lua` |
| Code | gd / gD | Go to definition, declaration | `lua/clubmate/keymaps.lua` |
| Code | gr | Rename symbol | `lua/clubmate/keymaps.lua` |
| Code | gl | Show the diagnostic under the cursor | `lua/clubmate/keymaps.lua` |
| Code | [d / ]d | Previous, next diagnostic (opens its float) | `lua/clubmate/keymaps.lua` |
| Code | ,cp | Copy the file's relative path | `lua/clubmate/keymaps.lua` |
| Code | ,cb / ,cc | `go build ./...`, `go test -c ./...` | `lua/clubmate/keymaps.lua` |
| Code | ,ci | Toggle inlay hints | `lua/clubmate/keymaps.lua` |
| Code | ,gt | Jump between a Go file and its `_test.go` | `lua/clubmate/keymaps.lua` |
| Code | af / if, ac / ic (visual, operator) | Function, class text objects (outer / inner) | `lua/clubmate/plugins/lang.lua` |
| Code | ⇥ / ⇧⇥, ⌃N / ⌃P, ↩, ⌃E, ⌃Space (insert) | Completion: next / previous, show or next / previous, accept, cancel, show | `lua/clubmate/plugins/editor.lua` |
| Git | ]h / [h | Next, previous hunk | `lua/clubmate/plugins/git.lua` |
| Git | ,gb / ,gB | Blame line, full blame | `lua/clubmate/plugins/git.lua` |
| Git | ,gp / ,gr | Preview hunk, reset hunk | `lua/clubmate/plugins/git.lua` |
| Git | ,gs (normal, visual) | Stage hunk, stage the selected lines | `lua/clubmate/plugins/git.lua` |
| Git | ,lg / ,lf | LazyGit, LazyGit history of the file (needs `lazygit` on PATH) | `lua/clubmate/keymaps.lua` |
| Diff | ,dv | Diffview of the working tree | `lua/clubmate/plugins/git.lua` |
| Diff | ,dm / ,dM | Diff against the merge base with `main`, with a picked branch (recently committed first) | `lua/clubmate/plugins/git.lua` |
| Diff | ,dh / ,dq | File history, close Diffview | `lua/clubmate/plugins/git.lua` |
| Diff | q / e (Diffview) | Close, edit the file; `s` stage, `r` mark reviewed in the file panel | `lua/clubmate/plugins/git.lua` |
| Diff | zc / zt / zg / zr (Diffview file panel) | Show or hide code files, test files, generated files, reviewed files (`h` still folds a folder) | diffview.nvim `config.lua` |
| Diff | t (Diffview file panel) | Show folders nested (where each file sits) or one folder per parent directory (the default); holds for the nvim session | diffview.nvim `config.lua` |
| Diff | ]f / [f (Diffview diff panes and file panel) | Open the next, previous file to review (skips hidden files) | diffview.nvim `config.lua` |
| Diff | ⇥ / ⇧⇥, [F / ]F (Diffview diff panes and file panel) | Open the diff of the next / previous file, the first / last file | diffview.nvim `config.lua` |
| Diff | gf / ⌃w ⌃f / ⌃w gf (Diffview diff panes and file panel) | Open the file in the previous tab, in a split, in a new tab | diffview.nvim `config.lua` |
| Diff | ,e / g⌃x / g? (Diffview) | Focus the file panel, cycle the layout, show the key help (`q` or Esc closes it) | diffview.nvim `config.lua` |
| Diff | j / ↓, k / ↑, ↩ / o / l (Diffview file panel) | Move the cursor; open the entry's diff | diffview.nvim `config.lua` |
| Diff | - / S / U / X (Diffview file panel) | Stage or unstage the entry (as `s`; `-` is not the file tree toggle here), stage all, unstage all, restore the entry to the left side | diffview.nvim `config.lua` |
| Diff | i / f / R / L (Diffview file panel) | Switch between list and tree, flatten single-child folders, refresh the list, open the commit log | diffview.nvim `config.lua` |
| Diff | zo / za / zR / zM, ⌃b / ⌃f (Diffview file panel) | Open, toggle a folder, open all, close all folders; scroll the diff up / down | diffview.nvim `config.lua` |
| Diff | [x / ]x, ,co / ,ct / ,cb / ,ca, dx (Diffview diff panes, a file with conflicts) | Previous / next conflict; choose ours / theirs / base / all, delete the conflict; ,cO ,cT ,cB ,cA dX do it for the whole file (file panel too). In a Diffview diff pane `,cb` is this, not `go build` | diffview.nvim `config.lua` |
| Diff | g! / y / L / X (Diffview file history panel) | Log options, copy the commit hash, show the commit, restore the file from the entry | diffview.nvim `config.lua` |
| Diff | ,b (Diffview) | Show or hide the review panel; in the narrow (inline) layout it opens as a drawer floating over the diff's left edge | diffview.nvim `config.lua` |
| Diff | Esc (review drawer) | Close the drawer | diffview.nvim `scene/views/diff/file_panel.lua` |
| Diff | gS (Diffview review panel) | Send review: the app opens the Send sheet (as ⌘↩ in the app) | diffview.nvim `config.lua` |
| Diff | click, ↩ (review panel header and footer) | A click on a file or folder row opens or folds it; on a filter checkbox, Send, Copy or a comment it does what the item says (a comment: jump to it); ↩ in the header and footer windows does the same as a click. In the narrow strip in the diff pane's winbar a click on ‹ › opens the previous / next file, on ☰ the drawer | diffview.nvim `scene/views/diff/file_panel.lua` |
| Diff | ⌃w j / ⌃w k (review panel file tree) | From the file tree ⌃w j enters the footer and ⌃w k the header; focus stays there (cursorline on) so ↩ works on comment rows and checkboxes; ⌃w k / ⌃w j go back to the tree and do nothing at the panel's edges; ⌃w w still cycles past them | diffview.nvim `scene/views/diff/file_panel.lua` |
| Review | ,rc (normal, visual) / ,rl | Add a review comment (straight to its text, no type to pick: it is saved as a note), list comments | diffview.nvim `nrev` |
| Review | ]a / [a | Next, previous review comment | diffview.nvim `nrev` |
| Review | ,rr | Reply to the comment under the cursor (a reply to a resolved comment reopens it and moves its resolution note into the thread); the agent answers with `nrev reply` | diffview.nvim `nrev` |
| Review | ,rx / ,rd / ,re | Resolve or reopen, delete, export comments to the clipboard | diffview.nvim `nrev` |
| Debug | ,db / ,dB | Toggle breakpoint, conditional breakpoint | `lua/clubmate/plugins/debug.lua` |
| Debug | ,dc / ,do / ,di / ,dO | Continue, step over, into, out | `lua/clubmate/plugins/debug.lua` |
| Debug | ,dr / ,dl / ,dx | REPL, run last, terminate | `lua/clubmate/plugins/debug.lua` |
| Debug | ,dt / ,du | Debug the Go test under the cursor, toggle the DAP UI | `lua/clubmate/plugins/debug.lua` |
| Test | ,tr / ,tf / ,ta | Run the nearest test, the file's tests, all tests | `lua/clubmate/plugins/test.lua` |
| Test | ,td / ,tl / ,tL | Debug nearest, run last, debug last | `lua/clubmate/plugins/test.lua` |
| Test | ,ts / ,to / ,tp / ,tc | Summary, output, output panel, clear the panel | `lua/clubmate/plugins/test.lua` |
| Test | ,tw | Attach to the running test | `lua/clubmate/plugins/test.lua` |
| Test | [t / ]t | Previous, next failed test | `lua/clubmate/plugins/test.lua` |
| Spell | ,ss | Toggle spell checking | `lua/clubmate/keymaps.lua` |
| Spell | ,sn / ,sp | Next, previous misspelling | `lua/clubmate/keymaps.lua` |
| Spell | ,sa / ,sf | Add the word to the dictionary, fix it | `lua/clubmate/keymaps.lua` |
| Buffer | ,bd | Close the buffer | `lua/clubmate/keymaps.lua` |
| Buffer | ,ns | New scratch markdown buffer | `lua/clubmate/keymaps.lua` |
| Buffer | - / + | Toggle the file tree, the symbols tree (neo-tree, right side) | `lua/clubmate/plugins/editor.lua` |
| Buffer | Esc | Clear the search highlight | `lua/clubmate/keymaps.lua` |
| Buffer | ,q | Close the quickfix list | `lua/clubmate/keymaps.lua` |
| Buffer | v / s (quickfix) | Open the entry in a vertical, horizontal split | `lua/clubmate/autocmds.lua` |
| Docs | ,mp (or `:ClubmateDocOpen`) | Open the current Markdown/mermaid/HTML file in the docs viewer | `lua/clubmate/keymaps.lua` |
| Folding | Space | Toggle the fold under the cursor | `lua/clubmate/keymaps.lua` |
| Folding | zV | Close all folds, or open all when none is open | `lua/clubmate/keymaps.lua` |
| Windows | ⌃H / ⌃J / ⌃K / ⌃L | Move to the left, lower, upper, right window | `lua/clubmate/keymaps.lua` |
| Windows | < / > (visual) | Indent and keep the selection | `lua/clubmate/keymaps.lua` |
| Windows | J / K (visual) | Move the selection down, up | `lua/clubmate/keymaps.lua` |

Paths are relative to `nvim-distro/`.

## Ergonomics notes

- The status bar does not name the pane or print its keys: ⌘/ opens the card that does. A note ("⎋ left the prompt · ⌘. stops", "No session open · ↩ open · ⌘N new") shows at its left for 4 s.
- Esc means two things: in Agents it steps out of a pane and ⌘. stops the turn; in the Wiki chat panel Esc still stops the turn. Consider the Agents model there too.

- ⌘W does different things by focus: it hides the chat column and an aside, closes a terminal, a popup and a window without a workspace, and does nothing in a session, an nvim, a page and the sidebar
- ↩ and o in a tree differ only on items with children (↩ toggles, o selects). Consider merging them.
- nvim: `gr` (rename) waits for `timeoutlen` before firing, because nvim 0.12's built-in `grn`/`grr`/`gri`/`gra` start with it.
