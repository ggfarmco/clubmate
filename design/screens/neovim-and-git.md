# Neovim and git, Mac

Source: `plugins/editor-nvim/` (`screens.go`, `list.go`, `view.go`, `status.go`, `commands.go`, `reviews.go`, `import.go`, `offer.go`, `plugin.json`); `plugins/internal/tuihost/`; `plugins/editors/internal/reviews/sheet_view.go`; `plugins/git/` (`main.go`, `branches.go`, `worktrees.go`, `kept.go`, `plugin.json`); `plugins/agents/rowmarks.go`; `client/Clubmate/Windows/Workspace/Screens/NvimPane.swift`, `SectionCommand.swift`, `SectionScreens.swift`; `client/ClubmateKit/Sources/ClubmateKit/Worktrees.swift`, `NvimRestart.swift`; `nvim-distro/lua/clubmate/import.lua`; `docs/shortcuts.md`

‹…› is a value. The iPhone and the iPad have neither (`PhoneSections.swift:4`), and a Mac window has neither for a workspace of another computer. Keys inside nvim are in `docs/shortcuts.md` § nvim.

## Neovim: sidebar

| Today | Place |
|---|---|
| Section "Neovim" in the dock | dock |
| Groups "Running", "Exited", "Not started"; a row for each worktree of each folder, by branch or folder name | list |
| Missing folders and worktrees of land gates are left out | list |
| Badge "exited"; amber dot when a session of that worktree needs you | row |
| Click or ↩: show its nvim; a row in "Not started" starts it first | row |
| Menu of a running row: "Quit nvim" | right click |
| + "New session" (⌘N) | header of the sidebar |
| **Empty**: "No worktrees" | list |

## Neovim: page

| Today | Place |
|---|---|
| nvim over the main part; no header | main part |
| **Nothing picked**: "Pick a worktree to open its nvim" | main part |
| **Not running**: "nvim is not running", "Start" (↩) | main part |
| **Starting**: "Starting nvim…"; blank until the state is known | main part |
| **Exited with an error**: "nvim exited", "Restart" (↩) | main part |
| `:q` closes it: the row goes to "Not started" | main part |
| An nvim from before the restart starts again by itself, once | app start |
| The plugin also sends "nvim exited (code ‹n›)" and "nvim failed to start: ‹error›"; the page of the Mac does not draw them | – |
| Open a worktree directly to see its chat picker. ⌘B hides or shows the chat. Each window remembers the session for each worktree | right column; it slides over when the main part would be below 600 pt |
| Use the chat title menu or “All sessions” (⌘[ also works in the composer). Both lists stay on the current worktree after ⌘J and session changes. After ⌘[ or a click on “All sessions”, the list takes ↩, ↑ ↓, J K and N immediately. With 10 or more sessions, / focuses the filter. | chat column |
| "Session and Its nvim" (⌘J): from a session to its nvim and back | keys, View menu |
| **⌘J with no target**: "No worktree for this page", "No nvim yet" | note in the status bar |
| Name of the worktree | status bar, left |
| Path of the file; mode "NORMAL", "INSERT", "VISUAL", "COMMAND", "TERMINAL", "REPLACE"; language servers; branch; hint ",b files" | status bar |
| "light": nvim runs without the full setup | badge in the status bar |
| **A file did not open**: "open failed: ‹text›" | status bar |
| When nvim draws its own status line, only "light", "open failed" and "Send review" stay | status bar |
| "Send review" (⌘↩), off when there is no open comment | status bar |

## Neovim: send a review

| Today | Place |
|---|---|
| Open Send from Neovim | The active Mac workspace hosts the sheet in `editor-nvim.review`. The app reads `editors.review` with the review ID and the selected level of earlier steps. Esc closes only that sheet. |
| "Send review to ‹agent›?", "To the session that made these changes:", choice of the session | sheet |
| The comments; "Anything else for ‹agent›? (optional)" | sheet |
| "Resolved comments stay as notes and aren't sent.", and a line about files that change again | sheet |
| "Cancel", "Send ‹n› comments" (⌘↩). When disconnected, the sheet explains why Send is disabled. The note stays editable and Cancel works. Reconnecting enables explicit submission without sending the draft | sheet |
| Review of a card: "Send the review to ‹card›?", choice of the step (⌥1 to ⌥9) | sheet |
| "Cancel", "Post to thread" (⌥↩; ⌘↩ when there is no step), "Send back with ‹n› comments" (⌘↩); "Posting keeps ‹card› at ‹step› and notifies no agent." | sheet |
| "Earlier steps" in the choice of the step shows more of them, one level at a time | sheet |
| Error in red: "The comments changed. Read them again, then send.", or the reason of the receiver | sheet |
| A comment: "‹type› · ‹file›:‹line›", "old version" for a line of the old side; for a card they are in groups by view | sheet |
| **The review ended**: "it is no longer there" | sheet |

## Neovim: commands and questions

| Today | Place |
|---|---|
| "Reveal file in Finder", "Open terminal here", "Import ~/.config/nvim…", "Restart Neovim"; the first two and Restart act on the nvim that was on the screen when the entry was picked | palette |
| Question at the first start, once: "Bring your ~/.config/nvim keys and plugins into Clubmate?", "Import with an agent", "Not now" | inside nvim |
| Quit with changes: "nvim in “‹name›” has unsaved buffers: ‹files›.", "Quit nvim?", "Save All and Quit", "Discard", "Cancel" | dialog |
| Restart with changes: "Neovim in “‹worktree›” has unsaved buffers: ‹files›. Restart and discard the changes?", "Restart" | dialog |
| nvim waits for a key: "Neovim is waiting for input — press Enter in the editor" | banner |
| "Quit nvim" | File menu (⌥⌘⌫), row menu, palette |
| An agent wants to show a file: a card "Open the scratch screen of ‹branch›", "another worktree · starts its nvim" or "a new worktree · starts its nvim" | transcript of the session |

## Git: where it is

| Today | Place |
|---|---|
| git has no screen. All its actions are in menus, the palette and Settings › Folders | – |
| Menu of a worktree or folder: "Show nvim" or "Start nvim", "Open terminal", "Terminals…" (when one lives), "New session in…" | right click on the group in Agents |
| Same menu, own folder of a repo: "Switch branch…", "New worktree…" | right click |
| Same menu, repo: "Clean up worktrees…"; a folder that is not a repo: "Add repos…" | right click |
| Same menu: "Remove from ‹workspace›…", "Manage folders", "Reveal in Finder" | right click |
| "Switch branch…", "New worktree…", "Remove worktree…" (only when a second worktree exists), "Clean up worktrees…", "Add repos…" | palette |
| Result of an operation that runs in the background | banner or note |

## Git: switch branch

| Today | Place |
|---|---|
| "Switch branch", or "Switch ‹folder› to branch": search, latest branches first, at most 200 rows, "remote" on the ones that exist only there; "‹folder› ▸ ‹branch›" with several folders | picker |
| "Loading…", "No matches" | picker |
| Branches that another worktree has are not in the list. When one got a worktree while the list was open: the Mac goes to the nvim of that worktree; no `git switch` runs | – |
| Another branch: `git switch` in the worktree that this Mac shows | – |
| **Unsaved files in nvim**: "Save or discard unsaved changes first: ‹names›" | banner |
| **A new folder that you did not look at yet**: refused, with a text that points to "Seen" on the note | banner |
| Commits that no branch holds: "you are leaving ‹n› commits behind…" | note |

## Git: new worktree

| Today | Place |
|---|---|
| "New Worktree in", choice of the folder, "Continue"; only with several folders | dialog |
| "New Worktree", a name, "Create"; it is made in `.worktrees/‹name›` and becomes the active worktree of the folder | dialog |
| **Wrong name**: "'‹name›' is not a valid worktree name"; **taken**: ".worktrees/‹name› already exists" | banner |
| **origin did not answer**: "Started from the local ‹branch›: couldn't update it from origin: ‹reason›" | note |
| "New session in…": "worktree or branch" field, worktrees, "Branches without a worktree", "New branch…" / `New branch "‹text›"`; ↩ start, ⌘↩ new branch, ⇥ agent, ⎋ close | sidebar of Agents |
| Its agent view: "Filter agents", "Use ‹agent›"; ↩ pick, ⌘↩ pick and start, ⎋ back | sidebar of Agents |

## Git: remove and clean up

| Today | Place |
|---|---|
| "Remove Worktree", choice of the worktree, "Continue" | dialog |
| "Remove worktree ‹name›? Its branch is kept." or "Remove detached worktree ‹commit›?", "Remove" | dialog |
| What is lost: "Terminals still in it: ‹names›", "Deletes ignored ‹files›.", "Loses ‹n› commits on no branch." | dialog |
| Second question: "Worktree ‹name› has unsaved buffers: ‹files›. Remove it and discard the changes?" | dialog |
| **Refused**: "cannot remove the main checkout", "worktree has uncommitted changes", "it is locked", "cannot remove the checkout of the workspace folder" | banner |
| **Worktree deleted outside Clubmate**: "Worktree ‹name› no longer exists — back on main" | note |
| Clean up: "Grouped by what removing them costs. Live worktrees and any open in Code are never listed."; "Filter by folder, branch or task", "all folders", a check box on each | sheet |
| Its button: "Nothing ticked", "Remove ‹n›", "Remove ‹n› · lose ‹what›" (⌘↩); "Cancel" / "Close"; "Show ‹n› more · ‹m› left" | sheet |
| Its progress: "Reading ‹n› of ‹m›…", "Removing ‹n› of ‹m›…", "Cleaned up ‹what›", "‹n› stayed" | sheet |
| **Nothing to clean up**: "Nothing to clean up: no merged, idle or hand-made worktree is left." | sheet |

## Folders of a workspace

| Today | Place |
|---|---|
| "Add repos from ‹folder›": "Filter ‹folder›", "Repos · ‹n›", "Add ‹n› to ‹workspace›", "Cancel" | sheet |
| "Looking for repos in ‹folder›…", "Adding ‹n› of ‹m›…"; **none**: "No repos left to add: …"; **slow disk**: "Stopped looking after a few seconds: …" | sheet |
| "Remove ‹folder› from ‹workspace›?", "The folder and its files stay at ‹path›" | sheet |
| What it touches: "Sessions", "Worktrees", "Graphs", "Worktree hooks", "Agent instructions", "Kept", "Cron jobs", "Untouched"; "Also remove the worktrees" | sheet |
| "Remove from ‹workspace›" or "Remove · lose ‹what›"; "Removing…"; "Cancel" / "Close" | sheet |
| **Refused**: "A workspace keeps at least one folder.", "Refused while a session runs or waits in the folder." | sheet |

## Where the state lives

| State | Where |
|---|---|
| Worktree on the screen | Mac: `Place` of the workspace in the storage of the app, one root for each folder; each command sends it. Until the sessions and the boards move to routes the Mac also tells it to the core (`workspace.worktree.set`), for Agents and Factory only |
| nvim that is on the page of the Mac | Mac: the route `editor-nvim.pane {root}`, open while the pane is on the screen |
| Which worktrees have an nvim | nvim storage `instances/<workspace>`; read to start them again |
| Status line | nvim plugin: a part of the pane of each root, so two clients on two worktrees each see their own |
| Send sheet of a review: the choice of the session or the step, the note | each window: the screen `editors.review {review, level}`; a press names what it was drawn from, so a second window cannot send twice |
| Open review of each worktree; reviews that were sent | memory, and nvim storage `reviews-handed` |
| Answer to the import question | nvim storage `nvimImport` |
| Kept worktrees after a landing | git storage `kept/<workspace>/<path>`; removed when no client looks at the workspace, and that also stops their nvim (`plugins/git/kept.go:31`) |
| One git operation at a time for each workspace | memory of the git plugin |
| "Reveal in Finder" | runs on the computer of the core (`plugins/agents/rowmarks.go:207`) |

On the Mac only, in memory: the list of worktrees, the text in a picker.
