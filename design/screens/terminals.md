# Terminals, Mac

Source: `plugins/terminals/{main,screens,view,instances}.go`, `plugin.json`; `client/Clubmate/Ghostty/TerminalSurfaceView.swift`, `SurfaceDeck.swift`; `client/Clubmate/App/WorkspaceSession.swift`; `client/Clubmate/Windows/Workspace/` (`TerminalList.swift`, `TerminalPane.swift`); `client/Clubmate/Windows/Workspace/Screens/{SectionScreens,SectionCommand,ListDressing,ScreenView}.swift`, `client/Clubmate/SDUI/ScreenPane.swift`.

‹…› is a value. The iPhone and the iPad have no Terminals (`PhoneSections.swift:4`), and a Mac window has none for a workspace of another computer.

## Sidebar

| Today | Place |
|---|---|
| Section "Terminals" in the dock | dock |
| + "New terminal" (⌘N while the keys are in this list) | header of the sidebar |
| Row: title; "Terminal ‹n›" when it has no name | list |
| "idle ‹n› min", "h" or "d", after 1 minute without work; "exited" | right end of a row |
| Badge "bell": the terminal rang and you did not look at it | row |
| Badge "exit ‹code›": the program stopped with an error | row |
| Badge "lost": the core does not have the process any more | row |
| Click or ↩: show it and give it the keys; j k move | row |
| A row has no menu; rename, restart and close are in the list of the worktree | row |
| Amber dot: a session of the worktree where this terminal's editor works needs you; its tooltip: "A session in this worktree needs you" | row |
| Tooltip of an nvim's name: the full name and the path of its worktree | row |
| A terminal of a file or a review is named by its program: "nvim · ‹branch›", "vi agents/offer.go", "git diff turn 3 · ‹worktree folder›"; an older one of the same name gets ", old": "git diff turn 3, old · ‹folder›" (`launch/rules_name.go`) | row |
| **Empty**: "No terminals" | list |
| Core slow or cut: the page draws at once from the copy on this Mac, also after a restart of the app; a page that this Mac never opened shows the spinner | list |
| Plugin stopped or crashed: a strip "‹plugin› crashed, restarting" or "‹plugin› stopped" with "Restart" above the last copy; the pages that this Mac has can still be opened | list |

## Page

| Today | Place |
|---|---|
| The terminal over the main part; no header | main part |
| Chat column: a session of the worktree where the terminal works now, or the picker of its sessions, also when that session is closed. Shown at first beside an nvim that Clubmate started, hidden beside every other terminal; the choice and the session are kept for each terminal, also after a restart of the app. It closes when the window is too narrow | right |
| Chips above its message field: the file open in the editor ("notify.go") and, during a review, "Review ‹branch›"; × takes one off | chat column |
| A review in nvim: one pane when the main part is narrower than 900 pt, else two | main part |
| Name of the terminal | status bar |
| ⌘B shows or hides the chat column. ⌘J goes to the session beside the terminal | keys |
| ⌘↩ while nvim shows a review with open comments: the sheet "Send review" ([git](git.md#send-a-review)) | keys |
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
| "Terminals" in the menu of a worktree in Agents, only when it has a live terminal | menu |
| List "Terminals · ‹worktree›" | popover above the workspace button in the dock |
| Row: name, "on screen", "by agent", then the running program, "idle" or "exited" | popover |
| "Rename", "Restart", "Close" | icons on the row |
| ↩ shows it; m opens the menu "Show", "Rename", "Restart", "Close" (j k ↩ ⎋) | popover, keys |
| **Empty**: "No terminals here" | popover |

## Ways in

| Today | Place |
|---|---|
| ⌘J "Session and Editor" on a session: the terminal whose nvim works in its worktree, started when there is none, with the session beside it. **No worktree**: "No worktree for this page"; **no editor**: "No editor open yet" | keys, View menu |
| "Open in editor" of a file, a review, a list of places or a worktree, when Neovim or a console command is the program: its terminal | everywhere ([words](editor-words.md)) |
| ⌥⌘T "Terminal": the last used shell of this worktree (an nvim that Clubmate started does not count); it starts one when there is none and restarts one that exited; on Terminals it goes back to the page before | keys, View menu |
| **⌥⌘T on a page with no worktree**: "No worktree for this page" | note in the status bar |
| ⌥⇧⌘T "New Terminal in Worktree" | keys, View menu |
| ⇧⌘N "New Home Terminal" | keys, File menu |
| "Open terminal" of a worktree | row menu in Agents, palette |
| "New terminal"; "Close terminal", which closes the terminal that was on the page when it was picked | palette |
| An agent opens a terminal: it starts behind and moves nothing; a card "Show the terminal “‹title›”", "started by this agent · into the split" | transcript of the session |
| Close: ⌘W with the keys in the terminal, or ⌥⌘⌫ "Close Terminal" | keys, File menu |

## Confirmations

| Today | Place |
|---|---|
| Rename: "Rename Terminal", a field, "Rename" | dialog |
| Close while a program runs: "“‹program›” is running. Close the terminal?", "Close" | dialog |
| Restart while a program runs: the same words, "Close the terminal?", with the button "Restart" | dialog |
| Close with unsaved files in nvim: "Close “‹title›”?", "You’ll lose changes to this file." or "… these ‹n› files.", the files in a list that scrolls, "Discard and close", "Cancel". Restart: "This will open a shell." first, "Discard and restart" | dialog |
| nvim does not say: "Clubmate couldn’t check for unsaved changes. You may lose changes.", "Close" | dialog |
| nvim with nothing unsaved: no question | – |
| An nvim of the version before: a terminal "nvim, old · ‹branch›" and one notification "An editor from before the update is open", "Save your changes in ‹title› and quit it. New files open in your own nvim." | list, notification |

## Where the state lives

| State | Where |
|---|---|
| Terminal on the page | Mac: `Place` of the workspace in the storage of the app; the server keeps no selection, and each action names its terminal |
| Each terminal: id, worktree, title, last used, by an agent, who opened it, for one program | server: terminals storage `terminal/<session>` |
| Last used: from what the Mac says is on the screen | the same record; ⌥⌘T opens the terminal with the latest time |
| Bell seen | server: terminals storage `bellSeen/<session>`; set when a client opens that terminal |
| Processes and their text | core; the Mac attaches with its own `clubmate attach ‹session›`, so it needs a core on the same computer |
| Font size, scroll position, selected text | Mac only |
| Chat column of each terminal: shown or hidden, and its session | Mac: `chatHidden` and `besides` of the `Place` |
| The worktree where the terminal works (`workRoot`) | server: `terminals.instances`, from the connected nvim, else from the folder |
