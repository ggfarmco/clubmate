# Companion shell, iPhone and iPad

Source: `client/Companion/App/RootView.swift`, `ClientHost.swift`, `AppKeys.swift`, `DecisionLaunch.swift`; `client/Companion/Plugins/` (Inbox, More, Agents pages); `client/Companion/App/PluginUI.swift`; `client/Companion/SDUI/ScreenPage.swift`, `Collections.swift`, `PageHeader.swift`; `client/CompanionKit/Sources/CompanionKit/Layout.swift`, `TabNavigation.swift`, `PhoneSections.swift`, `LaunchRule.swift`, `LaunchWatch.swift`; `plugins/remote/ui.go`; `internal/sdui/legacy_select.go`; `docs/remote.md`, `docs/shortcuts.md`

‹…› is a value. Read from the code; the tabs, More, a section and the demo were also looked at in the simulator. The content of Agents, Factory, Backlog and Wiki has its own passports. ConnectionView, OfflineRow, MacIdentity and AddComputerView are in another passport; here are only the places that open them.

## Layout

| Today | Place |
|---|---|
| iPhone, and iPad in a window below 600 pt: one column, tab bar at the bottom | screen |
| iPad: list column of 360 pt and a page beside it | screen |
| iPad, no room for a page of 640 pt: the list slides over the page | screen |
| With the iPad keyboard open in a session, rotate from 834 to 1210 pt and back. Also resize from 375 × 765 pt to 1210 × 834 pt and back. The active chat keeps focus and the insertion point or the full selection across both changes for the same unchanged draft. An unfocused editor stays unfocused. | session |
| iPad above 1000 pt: room for a third column on some pages | screen |
| The tab bar gets small when you scroll down | iPhone, bottom |
| The tab bar is hidden on a session, a request, a card of the Factory and an ask document | iPhone |
| Tabs as icon and word at the bottom of the list column | iPad |
| Each visited tab stays alive with its own pages | both |
| "Show List" / "Hide List" (⌃⌘S) | iPad, button and View menu |

## Reading a page

| Action | Result |
|---|---|
| Scroll a page | The header stays; see `page-bars.md`. |
| Hide the list on iPad | The page uses the available width. A decision page has 28 pt margins. Document text is at most 780 pt wide. |
| Close and reopen the Wiki chat in the same workspace | The draft stays with the workspace after a failed send and a restart. A successful send clears only the text that was sent. |

## Tabs

| Today | Place |
|---|---|
| Agents, Factory, Backlog, Wiki, More (⌘1 to ⌘5) | tab bar, or list column on iPad |
| The first board adds the Factory tab. Removing the last leaves Factory in More. | tab bar |
| Wiki is a tab only when the Mac has the Wiki section | tab bar |
| A person who may not read the sessions of the workspace has no tab Agents. A question to them opens in the tab that shows | tab bar |
| **An old Mac app** without the commands of a tab: the tab is not there; if none can work, only Agents shows | tab bar |
| **Before the Mac answers**: the tabs that this workspace had last time | tab bar |
| Tap on the current tab: back to its first page; on iPad it also closes the Inbox | tab |

## First run and pairing

| Today | Place |
|---|---|
| **No computer paired**: "Pair a Computer", "On your computer, choose Clubmate › Pair iPhone or iPad, then scan the code.", "Works over Tailscale, or through the relay without it." | whole screen |
| "Scan code" (opens AddComputerView) | welcome |
| "‹workspace› · Waiting for ‹name›" for each request to join; opens its page | welcome |
| "Try demo", when the build has it | welcome |
| "No Clubmate on your Mac yet?" and a link to the project | welcome |
| What the invitation gives, "Connect", "Connecting" (AddComputerView) | sheet "Open invitation" |
| The link of a person: "From ‹name›", ‹workspace›, "‹computer› · ‹access›"; "Across ‹workspace›", "All boards" or a board by its name, each with "You can …" or "No access"; "‹name› will check your code on a call before you join."; "Request access" | sheet "Open invitation" |
| **Waiting for ‹name›** (also after a restart): Workspace, Computer, Access, "Your code" with 12 characters, "Read all 12 characters to ‹name› on a call. …", "Only ‹name› can approve your request.", "Cancel request", which asks first | sheet |
| The request ended: the reason and "Paste another invitation". An old board link: "Shared boards are gone", "Ask for an invitation to the workspace." | the same sheet |
| **Pairing failed**: what is wrong and what to do; "Try again" when the same invitation still works | the same sheet |
| Open Agents or Factory in the demo | A sample session and a product board open without a network connection. |
| **Demo**: "Demo · sample data, no Mac connected", "Exit Demo" | bar at the top |
| **Paired, nothing loaded yet**: "Connecting", "Waiting for your Mac's workspaces." | whole screen |
| The system asks for notifications after the first pairing | system dialog |

## Top of a list

| Today | Place |
|---|---|
| Workspace capsule: dot in the colour of the Mac (a ring when offline), name, chevron when space permits; on iPad with two or more computers the name of the computer under it | top left; on iPad also over the page when the list is hidden |
| Large tab title that moves into the top bar on scroll | iPhone. At accessibility text sizes in a compact tab root, the workspace menu keeps the status dot and fits the workspace name to the window. It omits the chevron and shortens the name if needed to leave room for the title. Tap for the full workspace name. |
| Inbox tray, amber dot when something waits, no number (⇧⌘I). It never goes into the "…" of the bar: a long workspace name is cut first (iPad: 96 pt; 56 pt from the text size xLarge up. iPhone and a narrow window: at most 96 pt, less in a window under 402 pt) | top right; on iPad also in the list of a section of More |
| Voice button (starts the assistant), only while Voice input is on and Dictation only is off on that Mac | iPhone and a narrow window: top right, between Inbox and +. iPad with two columns: only in the bar of the right part, also with nothing picked |
| +: "New Session" (⌘N), "New Task" (⌘N) or "New Card" (no key); Wiki and More have none | top right |
| When the Mac can do it, + in Agents and in Backlog opens the Capture sheet, with the matching row picked; else the form of the tab | top right |
| Usage line, the nearest limit of the Mac or "Usage limits"; a tap opens the sheet (`usage.md`). In Agents and in Backlog, for the owner | above the list |
| Offline line (OfflineRow): "Retry" reconnects, "Check connection" opens ConnectionView, "Pair again" opens AddComputerView | first row of the list |

## Workspace menu (tap on the capsule)

| Today | Place |
|---|---|
| Section "‹Mac› · online", "connecting", "offline", "access revoked", "relay access revoked" or "pairing lost": its workspaces, Home first, a check on the current one | menu |
| Row: icon of the state (needs you, failed, running, idle); under the name "‹n› waiting · ‹n› failed · ‹n› running" or "idle · ‹age›" | menu |
| **Mac offline**: the same line starts with "as of ‹time›" | menu |
| A long name is cut at 18 characters | menu |
| "Other Computers": a submenu for each with its workspaces and "Mac Details" or "Server Details"; also its last workspace as one row | menu |
| "Waiting": a row "‹workspace›", "Waiting for ‹name›" for each request to join; opens its page | menu |
| "Mac Details" or "Server Details", "Pair a Computer" | menu |

## Pages and going back

| Today | Place |
|---|---|
| Back chevron; swipe from the edge (⌘[) | top left |
| Back button of the app when the page came from another tab, the Inbox or a notification: only the arrow on iPhone and a narrow iPad, with a name (at most 12 characters) on a wide one. VoiceOver and the menu always say the name | top left |
| Long press on back: the list of the pages below | menu |
| Line under the title: "‹tab› · ‹workspace›", "Wiki · ‹page›" or "File · ‹file name›"; its menu has "Show in ‹tab›" | page header |
| Banner after a screenshot of the app, when a workspace has a folder `clubmate`: the picture, "Send to a new session", "Screenshot · ‹workspace›", ×; a tap opens the New Session sheet with the picture attached; it goes away after 12 s (`docs/agents.md` § Screenshot to a new session) | top of the screen, also over a sheet |
| **Unknown page**: "Not Found" | page |
| **Nothing picked**: a text for each tab | iPad, page |

## Inbox

| Today | Place |
|---|---|
| "Inbox", "All Macs": one list for all paired Macs | iPhone: a page; iPad: in place of the list, the page stays beside it |
| "Needs you" with a count; each request is its own card (`companion-needs-you.md`) | list |
| **The Mac of a request is offline**: "‹Mac› is offline", "Answer when it's back." | row |
| "Stuck" with "Mark read" | list |
| "While you were away"; the row of another workspace opens over the Inbox, the workspace in use stays | row |
| Open a row of another workspace or Mac | It opens over the Inbox. Back returns to the Inbox, then to the page before; the tabs and the name of the workspace do not change |
| Earlier ones by day; a day and a group fold, the arrow turns; "×‹n›" for the same one repeated; what you answered | list |
| "Nothing else needs you" | under the last request |
| Swipe: "Mark as Read" | row |
| "Clear"; asks first: "Clear Inbox" | ••• menu |
| **Empty**: "Nothing Needs You", "Questions, permission requests and finished runs from your Macs land here while the app is open." | list |
| **Nothing picked**: "Nothing Open", "Pick a row of the Inbox." | iPad, page |

## Opens by itself

| Today | Place |
|---|---|
| Back after 30 minutes or more with one request waiting: the app opens it | app start |
| Back with several requests: the Inbox opens on iPhone; on iPad the first request opens beside the list | app start |
| It stays where it was when: you touched the screen, there is unsent text, a sheet is open, voice is on, it is the demo, a link or a notification opened the app, or the list came later than 1 s | app start |
| Before opening a question or Inbox, check the draft of the restored page in its workspace. A message, attachment, answer or card comment keeps that page open. A cleared field or a draft on another page does not block automatic opening. | iPhone and iPad, even if the request list arrives before the field appears |
| A request opens by itself only once; the phone keeps the last 200 | app start |
| After an answer the next request of the same workspace comes, also after an answer on a card, a typed reply in a session and a question to a person. Where the person has no decision page, it comes on its own page. After the last one the page closes, and the page from before is back (the Inbox). A request that comes while a session is open never takes the user out of it | request page |
| Tap on a notification opens the specified route in its workspace. Back returns to the previous workspace. Route parameters survive a restart. While the app is in front, a push does not show | system |

## More tab

| Today | Place |
|---|---|
| "Queued": actions that wait for the Mac or need an answer; notes that you can dismiss (see `connection-and-queue.md`) | top of the list |
| "Before the update", ‹n›: what the older app did not send ("Saved drafts and actions" when an older draft is among it); opens its sheet. The sheet also opens by itself one time | under "Queued" and the Offline row |
| "People": the people of the workspace (`settings-pages.md`); only for a person who may manage them | list, above the sections |
| A row for each section that has no tab (see the next table) | list; on iPhone each row that opens a page ends in an arrow |
| A tap on Processes, Cron, Triggers, Graphs, Land gates, Secrets audit or Factory (with no tab of its own) puts the list of the section over More: system back arrow, name of the section with the workspace under it, Inbox, list button. The arrow or a second tap on the tab More gives More back. The picked row is marked; People and This Mac leave More in the column | iPad, left column |
| **Section open, nothing picked**: icon of the section, "No Job Selected" / "Pick a job to open it."; the same with Trigger, Graph, Gate, Group, Record; Factory: "No Card Selected" | iPad, page |
| "This Mac": "Online · usage Codex · 7d 84%"; opens the details of the Mac | list |
| **Loading**: a spinner; **failed**: "Can't Load Sections" | list |
| **No other section**: "Nothing Else Here", "Plugins with their own screens on the Mac show here." | list |
| **No workspace**: "No Workspaces", "Open a workspace in Clubmate on ‹Mac›." | list |
| **Nothing picked**: "No Section Selected", "Pick a section to open it." | iPad, page |

## Which sections the phone has

| Today | Place |
|---|---|
| Agents, Backlog: native screens | tabs |
| Wiki: the plugin's screens on the phone's own line, in a list with search | tab |
| Factory: a tree from the Mac, with a native list with search | tab, or More |
| Cron, Triggers, Processes: the plugin's screens on the phone's own line | More |
| Secrets audit: the plugin's screens on the phone's own line | More |
| A section of another plugin that has a place in the dock of the Mac | More |
| Docs: no section; a document opens as a page from a session, a card or a link | page |
| Graphs, Land gates: the plugin's screens on the phone's own line, between Triggers and Secrets audit. The Mac has them in the settings of the workspace | More |
| Time and tokens, While you were away: not in More; links in Agents and the Inbox open them | page |
| **Absent**: Terminals. The phone cannot draw a terminal (`PhoneSections.swift:4`) | – |
| **Absent**: VS Code, lazygit. They run in a window of the Mac (`PhoneSections.swift:4`) | – |
| **Absent**: Hooks. The plugin says `phone: false` | – |
| **Absent**: branch switch, new worktree, remove worktree, clean up, add folder. No screen asks for them; the new session page picks a worktree or a branch | – |
| **Absent**: command palette, workspace switcher grid, dock, popups, open and rename workspace | – |

## A screen on the phone's own line (Wiki, Cron, Triggers, Processes, Secrets audit, a document)

| Today | Place |
|---|---|
| Each device has its own open page; nothing moves the page of another device | page |
| Title: the page's own name, never the name of its section. A page that says its name in its text has it only there, and the bar shows it after it left the page; a list has a large title on iPhone | text, bar |
| Long press on a row: its menu; swipe: its actions. An action that cannot run is grey, with the reason under it | row |
| A form opens as a sheet; what was typed stays on the device until Save or Cancel | sheet |
| **Loading**: a spinner; a page with a copy shows at once | page |
| **Offline**: "Offline · as of ‹time›" with the kept page; no copy: "Page Not Saved on This iPhone", "Reconnect to ‹Mac› to open ‹page›.", "Try Again" | page |
| **Only on the Mac**: grey button and "Open ‹section› on ‹Mac› to …" | page |
| **Plugin stopped**: "‹Section› stopped", the last error, "Restart" | page |
| **Gone**: "Not Found"; a wiki page "Page Not Found" | page |
| **The plugin refuses the page**: "Can't Load ‹title›" ("Can't Open Document" for a document or a wiki page), the reason, "Try Again"; a kept page stays under these words | page |
| **Action failed**: "Couldn't Do That", the reason, "OK" | alert |

## A section from the Mac (Factory, other plugins)

| Today | Place |
|---|---|
| The sidebar tree is the list, the main tree is the page; a section with no sidebar tree shows the main tree at once | page |
| Long press on a row: its menu; swipe: its actions | row |
| **Loading**: a spinner; **failed**: "Can't Load ‹title›" | page |
| **Action failed**: "Couldn't Do That", the reason, "OK" | alert |
| **The screen is not connected yet**: "this screen isn't connected to the Mac yet; try again, or reopen it" | alert |
| The section goes away on the Mac: the page closes | page |

## Offline

| Today | Place |
|---|---|
| Lists and pages that were read stay readable, with the time of the data | all tabs |
| An action goes to the queue and runs when the Mac is back; you see it in More › "Queued" | all tabs |
| **No data and no Mac**: "‹Mac› Is Offline", "Check that the Mac is awake and Tailscale is connected.", "Try Again" | page |
| **Connecting, no data**: "Connecting to ‹Mac›…" | page |
| **Access revoked**: "Access Revoked", "Pair Again" | page |
| **No access key on this device, or a new pairing that did not finish**: "Pairing Lost", "Pair Again" | page |

## Capture and voice

| Today | Place |
|---|---|
| Capture sheet: Card, Task, Session, and the live form of the picked one (`docs/capture.md`). One button "Cancel" on the left, also while the form loads, fails or is offline; the title names the thing: "New card", "New Task", "New Session" (⌥⌘N) | sheet. The code of the sheet has no mic of Clubmate; the user dictates with the keyboard of iOS |
| "Put back “…”", "Not sent", "Sent"; "Open Settings" when the microphone is blocked | sheet |
| Assistant mic in the top bar: tab roots, a card, a wiki page, a document, a backlog task, a graph run, the queue of open items and each other page with no mic of its own | pages, top right |
| Dictation mic: the first button of the message field of a session and of New Session. These pages have no mic in the bar | message field |
| **Mac offline**: the mic is crossed out; a tap shows "Mac offline" for 2 s | each mic |
| **Voice input off on that Mac**: no mic and no way to start voice mode on any page. A change on the Mac shows at once, with no restart | all pages |
| **Dictation only is on on that Mac**: only the mic of a message field; no other mic, no way to start voice mode. A change on the Mac shows at once and ends a call and the assistant | all pages |
| Voice panel: status, what it heard, "Yes" / "No", countdown before it sends, "Open Voice session", "Cancel" / "Close", "Open Settings"; it goes away after 4 s | over the page, above the tab bar |
| Voice mode: a full screen like a call: mute, "Unmute", "Wake", "Continue", "Minimise", end | full screen |

## iPad only

| Today | Place |
|---|---|
| Chat beside a wiki page: "Chat", "Close Chat" (⌘B) | right column |
| **Old Mac app**: "Chat Isn't on This Mac Yet", "Update Clubmate on your Mac to chat here." | right column |
| "Reading View" / "Leave Reading View" (⌃⌘F) | page |
| Column beside a session for side questions, in a window of 1100 pt or more | right column |
| Menu File: "New Session" (Agents and Factory) / "New Task" (⌘N), "Capture" (⌥⌘N) | menu bar, keys |
| Menu Edit: "Search" (⇧⌘F) | menu bar, keys |
| Menu View: list, chat, reading view, "Close" / "Step Out" (⎋ or ⌃[) | menu bar, keys |
| Menu Go: "Back" (⌘[), tabs (⌘1 to ⌘5), "Inbox" (⇧⌘I), "Answer What Needs You" (⌥⌘J), next and previous session (⌃⌘↓ ⌃⌘↑), the same for the ones that need you (⌃⌘J ⌃⇧⌘J), "Last Session" (⌃⇥), "Session 1" to "Session 9" (⌃⌘1 to ⌃⌘9) | menu bar, keys |
| Session menu | Send (Command-Return) follows the active composer. Stop opens confirmation. Transcript Keys (Command-/) opens the keyboard guide for the session. |
| Move between the list, transcript and composer | Session menu, Control-H/K/J/L or Option-Command and arrow keys. A 2 pt accent bar marks the list or transcript. The list is skipped in a compact window. |
| Menu Session: the actions of the open session | menu bar, keys |

## Kept on the server today

The phone keeps each stack entry as a route, its parameters, the origin and the workspace. An app-wide screen opens without a workspace. The following entries describe the native pages during the transition.

| Today | Place: field, and what reads it |
|---|---|
| Slots that this phone looks at | memory of the remote plugin, per connection and device (`ui.watch`); an event from a slot that is not in it is refused (`plugins/remote/ui.go`, `uiEvent`) |
| Tree and picked row of each section, per device | core storage `legacy/<workspace>/@<device>/<slot>` (`internal/sdui/legacy_select.go:17`); a revoke deletes them |
| Page, form and place in the history of Factory, per device | factory plugin |
| Picked row of the other sections: Graphs and more, not Wiki, Cron, Triggers and Processes | storage of each plugin, one for the workspace; the Mac and all phones share it, so one moves the other |
| When a phone page comes to the front it sends its `select` again, so the server follows the phone | `PageFollow` in `SectionScreen.swift` |
| Request page open or closed | agents plugin, slot `agents.decide` |

On the phone only: tab, pages of each tab, list column, known tabs, last workspace of each Mac, folds, the queue, saved lists, unsent text, copies of the read and the loaded screens, drafts of forms, which requests opened by themselves, the paired Macs (keys in the Keychain).

- After pairing the first workspace is one where something waits, then the last active one, then Home. The same choice is made once when the kept workspace is gone; work in other workspaces never moves the person.
- More, when its sections were never loaded and the computer does not answer: the Offline row over People and This Mac, and nothing drawn over the rows.
- A back button names the page that it opens: over a page of a card, the card. A long title of a card or a task gives its number (`#4`), not the start of the title.
