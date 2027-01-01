# Mac window shell

Source: `client/Clubmate/App/ClubmateApp.swift`, `AppModel.swift`, `WorkspaceSession.swift`, `ClientHost.swift`; `client/Clubmate/SDUI/ScreenPane.swift`; `client/Clubmate/Windows/PageHeader.swift`, `FolderList.swift`; `client/Clubmate/Windows/Workspace/WorkspaceView.swift`, `WorkspaceLayout.swift`, `WorkspacePanes.swift`, `StartupSkeleton.swift`, `Screens/ScreenView.swift`; `client/Clubmate/Windows/Voice/`; `client/ClubmateKit/Sources/ClubmateKit/WindowShell.swift`, `ShellState.swift`, `Plugins.swift`; `client/ClubmateClient/Sources/ClubmateClient/Place/`; `internal/rpc/methods_ui.go`; `internal/sdui/legacy_select.go`; `cmd/clubmate-core/main.go`; `docs/shortcuts.md`

‹…› is a value. Read from the code. Only the rows about Cron, Processes, the document window and a stopped plugin were looked at in the app; how the others look is `unverified`. The content of each plugin has its own passport. Settings pages are left out; only the ways in are listed. The connection to another computer (ConnectionView, OfflineRow, MacIdentity, AddComputerView) is in `connection-and-queue.md`, with the panels "Connection" and "Queued".

## Window

| Today | Place |
|---|---|
| Several windows; each window holds several workspaces and shows one; all come back at the next launch | window |
| Title "‹worktree›" or the workspace name, or "Clubmate"; the title bar is hidden; default 1100×700, minimum 800×500 | window |
| Full screen: a capsule with the window buttons and the sidebar button | top left |
| Drag area; a double click zooms or minimises as macOS is set | header |
| Pages without a header (Terminals, plugin sections): the window buttons and the sidebar button show only when the pointer rests in the top left corner | top left corner |
| Sidebar, main part, and one optional column beside the main part | window |

## Start, failure, lost connection

| Today | Place |
|---|---|
| **Starting**: a skeleton of sidebar, main part, dock and status bar, from the last layout; its dock icons work and pick the section to open | whole window |
| **Slow start**, after 5 s: "Starting core" or "Connecting to workspace"; after 15 s: "Still starting core" and "Show log" (⌘L) | skeleton |
| **Start failed**, or the core runs but does not answer ("Clubmate isn't answering.", after about 8 s): the message (you can select the text), "Retry" (⌘R), "Show log"; the status bar says "core didn't start" with "Check connection" | main part, status bar |
| **Section not loaded yet**: a skeleton in each pane | pane |
| **No sections**: "No plugins provide sections", or the text of the failure | main part |
| **Load failed** after the start: a banner over the page | top of the main part |
| **Connection lost** (after 500 ms), or the core does not answer: "core reconnecting", "Retry now" and "Check connection"; the page stays. "Retry now" waits 5 s for an answer: a core that answers keeps running and the line opens again; a silent one is ended and a new one starts | status bar |
| **Core stopped**: "core stopped", "Retry" (⌘R) and "Check connection"; the tooltip of the text is the reason, the tooltip of the button is "Retry ⌘R" and the reason under it; Help › "Retry Core" shows only in this state | status bar, menu bar |
| **Actions wait to be sent**: "Queued ‹n›", in the warning colour when one needs an answer; nothing with an empty queue | status bar |
| An action with no core: alert "Clubmate is not connected to its core yet." | alert |
| **The app crashed last time**: "Clubmate quit unexpectedly last time, after ‹time›" (it adds "with voice capture on"), "Send report", "Dismiss" | bar at the bottom |
| **A screenshot was taken with Clubmate in front**, and a workspace has a folder `clubmate`: the picture, "Send this screenshot to a new session in ‹workspace›?", "New session" (opens the New Session sheet of that workspace with the picture attached), "Dismiss"; it goes away after 20 s (`docs/agents.md` § Screenshot to a new session) | bar under the dock, in its own place |
| **Each section, the plugin pages of Settings and the document window** draw their last page from the disk of this Mac before the core answers | page |
| **No connection and no copy of the page**: "Page Not Saved on This Mac", "Reconnect to ‹computer› to open this page.", "Try again" | page |
| **Plugin of the page stopped**: the reason, the last error and one button "Restart"; the last page stays under it | page |
| **Plugin crashed, a terminal or nvim is open**: the terminal surface stays and works | main part |
| An action of a crashed plugin: banner with "plugin unavailable" | band at the bottom of the window, 3 s |
| **Plugin turned off**: its section leaves the dock and the window goes to the home section | dock, window |
| Error of an action: a red band with the text; it goes away after 3 s, there is no button to close it. With no connection: "Can't ‹action› — ‹computer› is offline · as of ‹time›" | bottom of the window; of the Settings window when that one has the keys |
| A workspace of another computer has no Terminals in the dock, no voice button, and ⌘K leaves out folders, branches, worktrees, terminals and each command that works only on the computer itself (a cron job, a trigger, a graph, Keep Awake). A key for one of them says "‹Terminals, Neovim, Worktrees…› open only in a workspace of this Mac"; voice says "Voice works only in a workspace of this Mac" | dock, ⌘K, the red band |
| In a workspace of another computer + and ⌘N on Agents open the New Session form, never a session at once; "Ask an agent" in Settings opens the same form with its text. "Close Session" is off in the menu bar; the menu of the session has it. The workspace's Settings show no "New job" and no "New graph" | page, menu bar, Settings |
| Rename, folders and Remove of a workspace of another computer are off in the menu; elsewhere the alert "This workspace is on another computer", "Open Clubmate on that computer to change its folders or its name." | File menu, alert |

## Welcome page

| Today | Place |
|---|---|
| Shows in a window with no workspace, and behind "Open" of the switcher grid: "Clubmate", "Your workshop, set up your way." | whole window |
| Bell | header |
| "Open folder" (⌘O): the folder panel of macOS, disk of this Mac only, button "Open" | page |
| Agent setup row: title, detail, a button that fixes it; only when a setup step is left | page |
| Home row "Home · agents across all projects" (⇧⌘H), with "open" when a window has it | page |
| "Recent": name, folders, "open"; on hover a trash button "Remove workspace". A workspace of another computer has the glyph of that computer (server, laptop, desktop) before the name, under the house of Home, and "‹workspace› · ‹computer›" with the computer in a quieter ink; it has no trash button. A long name of the workspace and of the computer are cut each by itself; the tooltip has both in full | list |
| **Starting**: placeholder rows | list |
| ↑ ↓ j k ⌃J ⌃N ⌃K ⌃P choose, ↩ opens, ⇧⌘N new terminal | keys |

## Header

| Today | Place |
|---|---|
| Only Agents, Factory, Backlog and Wiki have a header | top of the main part |
| Sidebar button (⌃⌘S), only while the sidebar is hidden | header, left |
| Title of the page; it is a menu when the page gives one; on a session it is the session menu, with "New session" | header |
| +, only while the sidebar is hidden | header |
| "Materials" with an amber count of the waiting ones; session page only | header, right |
| Materials popover: "Needs you", "Decisions" (first 3), "Documents" (first 2), "Show ‹n› more"; click or ↩ opens; "Show in chat" (⌥↩); ↑ ↓, ⎋ | popover |
| Materials, **empty**: "Nothing here yet. Your answers and the documents that the agent shows appear here."; **loading**: "Loading" after 300 ms; **failed**: "Agents did not answer." with "Try again" | popover |
| A one-time hint about the chat column | header of the page with the chat |

## Sidebar

| Today | Place |
|---|---|
| Section title | sidebar, top |
| Bell with the count (⇧⌘I) | sidebar, top |
| + with the words "New session" (Agents), "New card", "New task", "New page", "New terminal"; other sections have no +. ⌘N does the same as +, but on Factory it starts a session, as on Agents. In a workspace of another computer + is not there when the person has no right to add, and ⌘N says "Your access here does not include this. Ask an owner of the workspace." | sidebar, top |
| No sidebar when the person may not see the list of the section, for example beside a question to an Observer who does not see sessions | column |
| A section that the other computer no longer lists for this person (their access changed, or they answered a question in it) | the window goes to the section before it, or to the first one; an open question stays |
| Right click on + in Agents: "New session in worktree" (⌃⌘N) | menu |
| Hide button "Hide the sidebar" / "Show the sidebar" (⌃⌘S); each section remembers its own choice | sidebar, top |
| The list of the plugin; its order does not change while the pointer is over it | sidebar |
| Drag the edge to change the width; one width for all sections | splitter |
| **Drawer**: in a window below 1000 pt, or when hidden, the sidebar slides over the page; a pick closes it; a click on the front icon in the dock closes it | over the page |
| The sidebar is at the left or at the right, from a setting; a drawer slides from the same side | window |

## Main part and column

| Today | Place |
|---|---|
| Main part: the main tree of the plugin, a terminal or nvim | middle |
| Column: aside of a session (Agents), chat (Factory card, Wiki, a terminal), voice transcript | right |
| Toggle the column (⌘B, "Toggle Chat") | menu bar, palette |
| The column goes beside the main part, below it, or slides over from the right, as the window has room; some pages show it alone | column |
| Drag the splitter: only the aside of a session and the chat of Factory. The others have a fixed width | splitter |
| The pane that has the keys has an accent edge | pane |
| Focus: ⌥⌘← ⌥⌘→, ⌃H ⌃L; ⎋ or ⌃[ goes out one step: prompt, transcript, tree | keys |
| Find in page: ⌘F, ⌘G, ⇧⌘G, ⎋ | bar over the page |
| Card with the keys of this pane (⌘/) | bottom right |
| **Nothing picked**: "Pick a terminal"; "No terminals"; other sections use their own text | main part |
| Start page of Agents: "What’s next?", quick field, "Continue" list with "Session", "Backlog", "Wiki", "Factory" or "Document", #‹n› and state | main part |
| ⌘W: in the main part it closes a terminal only; in the column it hides the column; in the sidebar it does nothing; in a popup it closes the popup | keys |

## Dock

| Today | Place |
|---|---|
| Switcher button: name of the workspace ("‹workspace› · ‹computer›" on another computer, with the glyph of that computer before it and room for twice as many letters), a dot in the colour of the Mac (only for its own workspaces), a chevron, amber dot when a section in More needs you; the tooltip says the same in words | bottom left |
| Its menu: "Home", "Start"; the open workspaces with a check, the glyph of the computer for one of another computer, and "‹n› need you" or "‹n› run"; "All workspaces" (⌃⌘W); "New workspace"; "Workspace settings"; "More" | menu |
| "More" submenu: sections that are not in the dock, with "needs you" and keys; "Show in dock" | submenu |
| Icons of the sections; default order Agents, Factory, Wiki, Backlog, Terminals; keys ⌘1 to ⌘9 | dock |
| Icon: tooltip "‹title› ⌘‹n›"; line under the front one; amber dot when it needs you; the digits show while ⌘ is held for 0.5 s | dock |
| Right click on an icon: "Move to More" | menu |
| There is no icon for folders; folders are a page in Settings | – |

## Status bar

| Today | Place |
|---|---|
| Section name; + when the sidebar is hidden and there is no header | left |
| Name of the terminal (Terminals) | left |
| Message line: next keys, a problem, a short note | middle |
| New folders: "New folder ‹name› · added while you were away" or "‹n› new folders · added while you were away"; a click opens the folder settings; "Seen" removes it | middle |
| The status tree of the front plugin | middle |
| "1 needs you" / "‹n› need you"; a click answers them one by one (⌥⌘J) | right |
| Bell, only while no sidebar shows | right |
| Usage limits: a button with the nearest limit of the computer of the workspace, "Claude · 7d 100%", or the quiet "Usage limits"; a click opens the panel (`usage.md`). It is always there | right |
| Keep Awake icon: menu with the choices of the plugin and "Keep Awake Settings"; ⌥ click toggles it (⌥⌘A) | right |
| Voice button, a mic. Only while Voice input is on and the workspace is on this Mac; else it is absent. A click or a hold does the same as ⌥Space: with the cursor in a text field it dictates, else it starts the assistant (or acts on voice mode while that is on). Tooltip: "Talk to Clubmate: click, or hold ⌥Space; in a text field it dictates; ⌥⇧Space turns voice mode on for the agent session in view" | right |
| **Dictation only is on** (Settings › Voice): the mic stays and only dictates; tooltip "Dictate in a text field (⌥Space)". A click with no cursor in a text field starts nothing and shows the note "Click a text field, then click the mic" over the mic for 3 s | right |
| **It listens**: filled mic in accent with a ring that follows the level; tooltip "Stop dictating (⌥Space)" or "Stop listening (⌥Space)" | right |
| **Voice mode on**: the voice shape and the name of the session (accent; muted when asleep or muted), × "Turn voice mode off (⌥⇧Space)"; own tooltips for on, text only, muted, asleep | right |
| **Narrow window**: the section name goes first; then the usage button loses its words and keeps the percentage; then the name of the worktree goes; then "Check connection" and "Queued" lose their words | status bar |

## Menus of the menu bar

| Today | Place |
|---|---|
| "About Clubmate", "Check for Updates", "Install “‹cli›” Command…", "Keep Mac Awake Until Turned Off" / "Turn Off Keep Awake" (⌥⌘A), "Pair iPhone or iPad", Settings | Clubmate |
| "New" (⌘N), "Quick Session" (⌥⌘N), "New Home Terminal" (⇧⌘N), "Open Folder" (⌘O), "Open Recent" (Home, at most 10 workspaces, each of another computer with the glyph of that computer, "Clear Menu"), "Open Doc" (⇧⌘D), "Switch Popup Focus" (⇧⌘J) | File |
| "Add Folder to Workspace", "Rename Workspace", "Close Workspace", "Remove Workspace" | File |
| "Close Session", "Close Terminal" or "Close Page", by what is open (⌥⌘⌫); "Close Pane" or "Close Window" (⌘W); "Close Window" (⇧⌘W) | File |
| "Command Palette" (⌘K), "Toggle Chat" (⌘B), "Toggle Sidebar" (⌃⌘S), "Session and Editor" (⌘J), "Pane on the Left", "Pane on the Right" (⌥⌘← ⌥⌘→) | View |
| "Terminal" (⌥⌘T), "New Terminal in Worktree" (⌥⇧⌘T), "Pane Keys" (⌘/), "Increase Font Size" (⌘=), "Decrease Font Size" (⌘-), "Reset Font Size" (⌘0) | View |
| "Next Workspace", "Previous Workspace" (⌃⌘→ ⌃⌘←); "Next Session", "Previous Session" (⌃⌘↓ ⌃⌘↑); "Next Session That Needs You", "Previous Session That Needs You" (⌃⌘J ⌃⇧⌘J) | Window |
| "Answer What Needs You" (⌥⌘J), "Open Items Queue" (⌥O), "Go to Session" with "Session 1" to "Session 9" (⌃⌘1 to ⌃⌘9), "Workspace Switcher" (⌃⌘W), "Notifications" (⇧⌘I) | Window |
| Each section (⌘1 to ⌘9) | Dock |
| "Check connection", "Collect Diagnostics", "Retry Core" (⌘R, only when the core stopped) | Help |
| Keys with no menu item: ⌃⇥ last session, ⌘. stop the turn, ⌃J ⌃K in Agents, ⌃⌘N "New session in worktree" | keys |

## Palette (⌘K)

| Today | Place |
|---|---|
| One field; `>` shows commands only; recent commands come first; ↑ ↓ ↩ ⎋ | overlay |
| Commands of each running plugin that are not hidden | rows |
| "Go to ‹section›", "Toggle chat", "Toggle sidebar", "Quick session", "Materials", "Open doc", "Pair iPhone or iPad", "Check connection", "Queued", the items of the session menu | rows |
| "Open folder", "Open Home", "New home terminal", "Rename workspace", "Close workspace", "Remove workspace", "Move workspace to new window" (a window with two or more), "Switch to ‹workspace›" | rows |
| "Folders of ‹workspace›", "Add a folder to ‹workspace›"; per folder "Clean up worktrees" (a repo) or "Add repos", "Remove ‹folder› from ‹workspace›", "Reveal in Finder" | rows |
| "Switch branch", "New worktree", "Remove worktree"; per worktree "Open in editor", "Open terminal", "New session in worktree" | rows |
| "Close terminal" for the running ones | rows |
| Sessions, backlog tasks, cards, wiki pages, documents by name | rows |
| "Hide chat column" is in the code and never shows; "Toggle chat" does it | – |
| A folder that is missing on the disk is left out here; only the folder settings show it | – |

## Pickers and popups

| Today | Place |
|---|---|
| Switcher grid (⌃⌘W): a thumbnail of each open workspace, "‹workspace› · ‹computer›" with the glyph of the computer for one of another computer, a house for Home, unread count, × "Close from this window", last tile "Open"; arrows or h j k l, ↩, ⎋, ⌫ closes one | overlay |
| Plugin popup, 80 % of the window: "Find" (⌘F), "Pop out" (⇧⌘O) to its own window, zoom in % (⌘= ⌘- ⌘0), "Close" (⎋, ⌘W); a click outside closes; ⇧⌘J moves the keys between popup and page | popup |
| Graph over the whole window | popup |
| File picker "Attach file": "Indexing", "No files", "No matches", "More results — keep typing", "Index capped at 200 000 files" | overlay |
| Picker for "Open doc", "Switch branch", "Switch ‹folder› to branch": "Loading", "No matches" | overlay |
| Quick session (⌥⌘N): field "What should the agent do?", line with folder, label and agent, "Speak", "Start session" / "Starting" / "Send again"; ↩, ⇧↩ new line, ⎋ closes and keeps the text | overlay |
| Quick session, **problem**: the reason with "Open Agents" or "Manage folders"; "Not sent" list with "Put back" and "Delete this text" | overlay |
| Pair iPhone or iPad, a sheet (details in another passport) | sheet |

## Notifications (⇧⌘I)

| Today | Place |
|---|---|
| "Notifications"; filter "All" and the kinds "Needs input", "Permission needed", "Question", "Done", "Stuck", "Info" | popover |
| "Needs you" with a count: first 4, then "‹n› more" / "Show 4"; "newest ‹age›" when folded; the icon says the kind of the request, a crossed circle for "Close this card?" | popover |
| "Stuck" with "Mark read" | popover |
| Earlier ones by day; a day folds; "×‹n›" for the same one repeated; a click opens the place | popover |
| **Empty**: "No notifications" | popover |
| **macOS notifications are off**: "macOS notifications are off", "Open System Settings" | footer |

## Answering what needs you (⌥⌘J)

| Today | Place |
|---|---|
| Whole window, one request after the other; the page behind it stays as it was | window |
| ⌥1 to ⌥9 pick, ⌘↩ sends, "Later" (⌥⌘L), ⌥⌘O opens the source, ⎋ or ⌘[ leaves; on a gate A, C, Q, B, R, ⇧Q | keys |

## Voice

| Today | Place |
|---|---|
| Start a voice turn | The Mac sends the route and parameters of the page visible in the front section at the press. Wiki sends its page, Factory its card, and Agents its session. A change of page applies to the next turn. |
| Command panel: "‹title› · ‹status›", level meter, what it heard, the plan, "✓ ‹result›"; "Open Voice session"; × "Cancel" or "Close" (⎋) | bottom, over the page |
| Question: "Yes" (↩), "No" (⎋) | panel |
| **Failed**: the reason; "Open Privacy Settings" when macOS blocks the microphone | panel |
| Voice mode panel: "Voice mode ·" and the session title (a click shows the session), mute, "Text only" / "Speak", × "Turn voice mode off (⌥⇧Space)" | bottom, over the page |
| Its states: "Loading the voice", "Opening the mic", "Speaking", "Sending", "Agent is working", "Waiting for ‹title›" | panel |
| Voice column: "Voice · ‹title›", × "Turn voice off (⌥⇧Space)", log of both sides, "Turn on voice interrupt", the state: "Voice is off", "Hearing you", "Sending to the session", "Speech paused · deciding" and others | right column |
| **Clubmate is not in front**: "Clubmate is not active · microphone closed" | voice column |
| **Voice is on the phone**: "Voice is on your phone · this Mac neither listens nor speaks" | voice column |
| Dictation bubble: "Not inserted: focus moved" with "Copy"; "Clubmate cannot use the microphone" with "Open Privacy Settings"; close | near the field |
| Dictation bubble while it runs: "Release to send" / "⌥Space to send" ("insert", "replace" where nothing is sent), "Cleaning up", "Esc to cancel", the words. In the field of ⌥⌘N the words show in the field itself | near the field |
| Notes of the same bubble, 3 s, warning icon: "Passwords are not dictated"; "Open a workspace to dictate" | near the field |
| The same note over the voice button: "Click a text field, then click the mic", only with Dictation only | over the mic in the status bar |
| **Voice input off**: no mic, no panel. In a text field ⌥Space does nothing and types nothing; a terminal and nvim get ⌥Space and ⌥⇧Space. Turning it off stops what runs | keys |
| **Dictation only is on**: no assistant panel, no voice mode panel or column. ⌥Space works only in a text field; elsewhere a terminal and nvim get ⌥Space and ⌥⇧Space. Turning it on stops the assistant and voice mode, a dictation goes on | keys |
| Keys: ⌥Space, ⌥⇧Space, ⌘D or ⌥⇧M mute, ⌥⇧Q quiet, ⎋. The rows of ⌥Space and ⌥⇧Space in the list of shortcuts say "While voice is on; with Dictation only, in a text field" and "While voice is on and Dictation only is off" | keys, list of shortcuts |

## Sheets and confirmations

| Today | Place |
|---|---|
| "Remove “‹name›”?", "Its terminals, editors and agents will stop, and it will be removed from Clubmate.", "Remove" | dialog |
| "Rename Workspace", a field, "Rename" | dialog |
| Plugin command that asks: its text and "Run" | dialog |
| Approval of an agent action (a sheet on the window) | sheet |
| "Bring your Ghostty settings into Clubmate?", "Import", "Not Now"; asked once | dialog |
| "Send a problem report": "Goes to ‹host›", "Your words", "Agent's summary", "Files" with a check box and a preview each, "Cancel" (⎋), "Send" (no key, on purpose) | sheet |
| "Add Folder to Workspace": the folder panel of macOS, disk of this Mac only, button "Add" | panel |
| "Remove ‹folder› from ‹workspace›", "Add repos", "Clean up worktrees": see the git passport | sheet |

## Ways into Settings

| Today | Place |
|---|---|
| Settings in the app menu; "Workspace settings" in the switcher menu; "Folders of ‹workspace›" in ⌘K and the note about new folders; "Keep Awake Settings" | – |
| Places that moved (Cron, Triggers, Graphs, Gates and more) open their Settings page | links |

## Kept on the server today

| Today | Place: field, and what reads it |
|---|---|
| Which sections need you | core memory (`ui.needs.set`), set by the plugins |
| Trees and the picked row of each plugin list | core storage `legacy/<workspace>/<slot>` for the Mac, with `@<device>` for each phone (`legacy_select.go:17`) |
| Picked session of the Mac | agents storage `selected/<workspace>` (`plugins/agents/ui.go:50`); read by new session, the pickers and the jump keys |
| Folded groups in Agents | agents storage `collapsed/` |
| Active worktree of each folder | the workspace record in the core; read by branch switch, the nvim start and the worktree list |
| "Seen" of a new folder | the workspace record in the core |
| Move of the screen from the server (`ui.focus`, and `client.open` of the new line) | obeyed only within 2 s of an act of the user; a document opens always |

On this Mac only, for each window and workspace (`Place`, in `client` of the state folder): the section in front, the page of each section with the page under it and its open sheet, which part has the keys, the page to go back to, the dock order, the recents, the widths, the folds of the sidebar, the chat and the aside, and the page beside a page. Also on this Mac only: windows and their workspaces, the last layout for the skeleton, the notification list, font sizes, side of the sidebar, changed shortcuts, drafts of the quick session, an open drawer or popup, folds of cards. Also in `client`: a copy of each page that was open, the forms New task and New session before they are opened the first time, drafts of forms and of prompts.

Files that could not be attached have their own strip under the status line, with ×; it stays until × or Send. "New page" and + in the Wiki are only in a workspace of this Mac.
