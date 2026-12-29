# Terminals, Mac

Source: `plugins/terminals/{main,screens,view,instances}.go`, `plugin.json`; `client/Clubmate/Ghostty/TerminalSurfaceView.swift`, `SurfaceDeck.swift`; `client/Clubmate/App/WorkspaceSession.swift`; `client/Clubmate/Windows/Workspace/` (`TerminalList.swift`, `TerminalPane.swift`); `client/Clubmate/Windows/Workspace/Screens/{SectionScreens,SectionCommand,ListDressing,ScreenView}.swift`, `client/Clubmate/SDUI/ScreenPane.swift`.

‹…› is a value. The iPhone and the iPad have no Terminals (`PhoneSections.swift:4`), and a Mac window has none for a workspace of another computer.

## Sidebar

| Today | Place |
|---|---|
| Section "Terminals" in the dock | dock |
| + "New terminal" (⌘N while the keys are in this list) | header of the sidebar |
| Row: title; "Terminal ‹n›" when it has no name | list |
| "idle ‹n› min", "h" or "d", after 1 minute without work; "exited" | second line of a row |
| Badge "bell": the terminal rang and you did not look at it | row |
| Badge "exit ‹code›": the program stopped with an error | row |
| Badge "lost": the core does not have the process any more | row |
| Click or ↩: show it and give it the keys; j k move | row |
| A row has no menu; rename, restart and close are in the list of the worktree | row |
| **Empty**: "No terminals" | list |
| Core slow or cut: the page draws at once from the copy on this Mac, also after a restart of the app; a page that this Mac never opened shows the spinner | list |
| Plugin stopped or crashed: a strip "‹plugin› crashed, restarting" or "‹plugin› stopped" with "Restart" above the last copy; the pages that this Mac has can still be opened | list |

## Page

| Today | Place |
|---|---|
| The terminal over the whole main part; no header, no column | main part |
| Name of the terminal | status bar |
| **Loading**: blank | main part |
| **Nothing picked**: "Pick a terminal"; **none**: "No terminals" | main part |
| **Exited**: "exited", "Restart" (↩) | main part |
| A terminal for one program closes by itself at exit 0, and the window goes back to the page before | main part |
| **That program failed**: its text stays, with "‹program› exited (code ‹n›).  ↩ restart · q close" | last line of the terminal |
| The connection to the terminal ends while the program lives: the Mac connects again by itself | main part |
| The plugin also sends a page with "Terminal exited (code ‹n›)", "Restart", "Close", "Create a terminal"; the Mac does not draw it | – |

## Inside the terminal

| Today | Place |
|---|---|
| Type, input methods, mouse for programs that ask for it, scroll back | terminal |
| Select copies; ⌘C, ⌘V, ⌘A; middle click pastes | terminal |
| Drop a file or text: it types the path or the text | terminal |
| **Risky paste**: "Paste potentially unsafe text?", "Paste", "Cancel" | sheet |
| A program may write the clipboard; it may not read it | terminal |
| Font size ⌘= ⌘- ⌘0; colours follow light and dark | terminal |
| Open a link: `unverified` | terminal |
| There is no right click menu and no search in the text | – |

## Terminals of a worktree

| Today | Place |
|---|---|
| "Terminals…" in the menu of a worktree in Agents, only when it has a live terminal | menu |
| List "Terminals · ‹worktree›" | popover above the workspace button in the dock |
| Row: name, "on screen", "by agent", then the running program, "idle" or "exited" | popover |
| "Rename…", "Restart", "Close" | icons on the row |
| ↩ shows it; m opens the menu "Show", "Rename…", "Restart", "Close" (j k ↩ ⎋) | popover, keys |
| Hints "↩ show · m menu", then "j k move · ↩ run · ⎋ close" | footer |
| **Empty**: "No terminals here" | popover |

## Ways in

| Today | Place |
|---|---|
| ⌥⌘T "Terminal": the last used terminal of this worktree; it starts one when there is none and restarts one that exited; on Terminals it goes back to the page before | keys, View menu |
| **⌥⌘T on a page with no worktree**: "No worktree for this page" | note in the status bar |
| ⌥⇧⌘T "New Terminal in Worktree" | keys, View menu |
| ⇧⌘N "New Home Terminal" | keys, File menu |
| "Open terminal" of a worktree | row menu in Agents, palette |
| "New terminal"; "Close terminal", which closes the terminal that was on the page when it was picked | palette |
| An agent opens a terminal: it starts behind and moves nothing; a card "Show the terminal “‹title›”", "started by this agent · into the split" | transcript of the session |
| Close: ⌘W, or ⌥⌘⌫ "Close Terminal" | keys, File menu |

## Confirmations

| Today | Place |
|---|---|
| Rename: "Rename Terminal", a field, "Rename" | dialog |
| Close while a program runs: "“‹program›” is running. Close the terminal?", "Close" | dialog |
| Restart while a program runs: the same words, "Close the terminal?", with the button "Restart" | dialog |

## Where the state lives

| State | Where |
|---|---|
| Terminal on the page | Mac: `Place` of the workspace in the storage of the app; the server keeps no selection, and each action names its terminal |
| Each terminal: id, worktree, title, last used, by an agent, who opened it, for one program | server: terminals storage `terminal/<session>` |
| Last used: from what the Mac says is on the screen | the same record; ⌥⌘T opens the terminal with the latest time |
| Bell seen | server: terminals storage `bellSeen/<session>`; set when a client opens that terminal |
| Processes and their text | core; the Mac attaches with its own `clubmate attach ‹session›`, so it needs a core on the same computer |
| Font size, scroll position, selected text | Mac only |
