# Processes: group list and process table, Mac, iPhone and iPad

Source: `plugins/processes/{view,screens,main,state,history,kill,core,activities}.go`, `plugins/processes/plugin.json`, `client/Clubmate/App/{WorkspaceSettings,SettingsNavigator}.swift`, `client/ClubmateKit/Sources/ClubmateKit/SettingsPage.swift`, `client/Companion/SDUI/{SectionScreen,Collections,Content}.swift`, `client/Companion/Plugins/More/MorePlugin.swift`, `client/Clubmate/App/ClientHost.swift`, `client/Clubmate/SDUI/ScreenPane.swift`, `docs/shortcuts.md`, `docs/sdui-protocol.md`. The Mac rows were looked at in the app; the iPhone and iPad rows were looked at in the simulators.

| Today | Place | Device |
|---|---|---|
| **Ways in** | | |
| Row "Processes" (waveform.path.ecg), caption "CPU, memory and who started each process", value "N running", or "off" / "failed" | Settings › Workspace › Diagnostics | Mac; opens the table directly |
| Row "Processes" (cpu) | More tab, first of the plugin rows | iPhone, iPad; opens the group list |
| "Processes" entry with the detail "Settings"; command "Kill orphan processes" | ⌘K | Mac |
| Settings search finds the Processes row | Settings search field | Mac |
| **Group list** | | |
| The list stands in the left column over More; the table of the picked group is at the right, its row is marked, and a process opens over the table. With the left column hidden or in portrait the list opens over the page | list | iPad |
| Row: icon in a circle, title, detail under it, no arrow. On iPhone and in a narrow window: icon with no circle, arrow | list | iPhone, iPad |
| Bar of the list: system back to More, name of the section, Inbox; on iPad the workspace under the name and no voice button | bar | iPhone, iPad |
| **Nothing picked**: "No Group Selected", "Pick a group to open it." | right part | iPad |
| "All" (list.bullet) with the number of processes | list, first row | iPhone, iPad |
| One row for each session or other owner of processes: icon, title, CPU as "0.0%" | list | iPhone, iPad |
| Row "Clubmate core" with its CPU | list | iPhone, iPad |
| Row icon by owner: terminal, sparkles (agents), `<>` (Neovim), curlybraces (editors), clock (cron), bolt (triggers), cpu (core), gearshape (other) | list row | iPhone, iPad |
| No row menu, no filter, no sort | list | iPhone, iPad |
| The group list is not shown: Settings opens the table with no way to choose a group | — | Mac |
| **Header of the table** | | |
| Back chip with the workspace name | header | Mac; the system back button on iPhone and iPad |
| Title "All processes", or the title of the group; on iPhone and iPad the only title, it moves to the bar on scroll | header | all |
| "N running · M orphans", and "auto-kill on" when it is on | header, second line | all |
| Filter by pid, command, session title and owner while you type; keeps the parents of a match. Mac: field "Filter". iPhone and iPad: the system search "Search processes" under the bar; × gives all rows back; Back from a process keeps the text | header; system search | all |
| **No match**: "No processes match “‹text›”." | table | all |
| "Kill orphans" (trash, danger); disabled with no orphans | header | Mac; in ••• "More Actions" on iPhone and iPad |
| Confirmation "Kill all orphan processes?" (it says "all", also when a group limits it) | dialog | all |
| "Options" / "Hide options" (slider icon, no text) | header | all |
| Switch "Auto-kill orphans" with "every 10 s" | row under the header while Options is open | all |
| Row "Workspace of this page · the window shows ‹other›" with "Show in window" | above the page | Mac |
| **Totals** | | |
| "CPU": x%, "peak N%", line of the last 15 min | under the header | all |
| "Memory": N MB or GB, "avg N", line of the last 15 min | under the header | all |
| **Table** | | |
| PID | column; on the phone the first line of the row, the other values under it with the column names | all |
| CPU% with a bar; warning from 50, danger from 90 | column | all |
| MEM with a bar for the share of the RAM; warning from 10 %, danger from 30 % | column | all |
| TIME: elapsed time that counts live | column | Mac only |
| LAST MIN: small line of CPU | column | all |
| COMMAND, cut in the middle; warning ink for an orphan; suffix " · orphan", " · dup", " · ‹session title›" | column | all |
| Sort: a click on a column title, again to turn it round; first CPU%, high to low | column titles | Mac |
| Sort: menu "Sorted by ‹column›" (also offers TIME, which is not shown) | above the table | iPhone, iPad |
| Groups by owner: Core first, then "Terminals", "Agents", "Neovim", "Other" and others; a group folds | group row | all |
| Folded group: "‹label› · x% · N MB" | group row | all |
| Process tree: a parent opens and closes; a closed parent shows the sum of its children; the tree of the core is closed at first | table rows | all |
| "… N more" after 1000 rows | last row | all |
| **Selected process** | | |
| A click selects the row; a tap opens the page of the process; no row menu | table row | Mac; iPhone, iPad |
| "PID  command"; "child of N · started 15:04" (or "Jan 2 15:04") | strip at the bottom; top of the page | all |
| "Copy command" | strip; page | all; the clipboard of the device in hand |
| "Reveal" (folder): shows the program in Finder; disabled with no full path | strip; page | all; Finder opens on the Mac also from a phone |
| "Kill" (danger) with the confirmation "Kill ‹command› (‹pid›) and its children?"; disabled for processes of the core | strip; page | all |
| After a kill the rows go away at the next refresh, with no message; the page of the process says "Process Ended" | table; page | all; iPhone, iPad |
| **Keys** | | |
| ⇧⌘R Reveal, ⇧K Kill | selected process | Mac |
| ↑ ↓ / j k rows, → ← / l h open and close, ⎋ back to Settings | table | Mac; the exact table keys are `unverified` |
| **States** | | |
| Refresh each second while a device looks at the page, each 10 s in the background | — | all |
| History lives in memory: the lines start empty after a plugin restart | totals, LAST MIN | all |
| No match: "No processes match “‹text›”." | in place of the table | all |
| No process selected: no strip | bottom | Mac |
| Loading: spinner; after 6 s "Processes did not answer", "Check the connection and try again." and "Try again" | page | Mac |
| Loading: spinner | page | iPhone, iPad |
| The plugin refuses the page: "Can't Load Processes", the reason, "Try Again"; the app also tries again by itself. With a kept page the page stays under "Can't Load Processes · ‹reason›" | page | iPhone, iPad |
| Plugin off: "Processes is off", "It doesn’t run. Its commands and agent tools are gone until you turn it on." and "Turn On" | page | Mac |
| Core slow or cut: the page draws at once from the copy on this Mac, also after a restart of the app. A page that this Mac never opened shows the spinner. An action with no core is not queued: the banner says "Can't ‹button› — ‹this Mac› is offline · as of ‹time›" | page | Mac |
| No connection while you type in "Filter": the page, the field and the typed text stay, the list stays as it was, and the banner says "Can't filter — ‹this Mac› is offline". The filtered list comes when the core answers again. With a stopped plugin the same, and its card stands above | page | Mac |
| Plugin stopped or crashed: a card with the plugin, the reason, the last error and one button "Restart" above the last copy of the page; the page stays | page | Mac |
| The selected process ends: the strip goes away | bottom | Mac |
| Workspace closed: "‹name› is not open", "Open it to see its folders, jobs and processes" and "Open ‹name›"; "No workspace is open." | page | Mac |
| Offline: the kept page stays, also after a restart, with "Offline · as of ‹time›"; a destructive action is grey with "Can't ‹verb› — ‹computer› is offline · as of ‹time›", any other one is not queued and gives the same words in an alert; a page with no copy says "Page Not Saved on This iPhone" with "Try Again" | page | iPhone, iPad |
| Plugin stopped: "Processes stopped", the last error, "Restart" over the kept page; with no copy the same words in the middle of the page | page | iPhone, iPad |
| **Outside the screen** | | |
| "Kill orphan processes" with the confirmation "Kill orphan processes in this workspace?"; it kills only in the group that is selected in the view | ⌘K, agent tool | Mac, agents |
| Auto-kill runs every 10 s in each workspace where it is on, also with no page open; no notification | — | — |
| No badge, no notification, no status bar item | — | all |

## Where the view state lives

The server keeps no view state of Processes. The filter and the session are in the route `processes.list`, the selected process in `processes.process {pid, start}`; "Kill" and "Reveal" act on the pid and the start time of that route.

| View state | Where on the Mac |
|---|---|
| Filter, session and selected process | `Place` of the workspace in the storage of the app |
| Filter on the iPhone and the iPad | saved with the page in the pages of the tab: Back, another tab and a restart keep it; it ends when the user leaves the list |
| "Options" open | storage of the app |
| Sort column and direction, folded groups and parents | the client; they do not go to the plugin |

"Auto-kill orphans" (plugin storage `autokill/<workspace>`) is a setting of the workspace and stays on the server.

A filter, a sort or a selection on the Mac no longer changes the page of another device.

## Does nothing or is missing on the phone

- TIME is not shown, but the sort menu offers it.
- "Reveal" opens Finder on the Mac; nothing shows on the phone.
- ⇧⌘R and ⇧K are not bound on an iPad with a keyboard.
- No "Turn On" when the plugin is off.
- Missing on the Mac, not on the phone: the group list with "All" and "Clubmate core".
