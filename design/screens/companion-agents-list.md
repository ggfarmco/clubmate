# Agents list, iPhone and iPad

Use the shared accent for group counts. Needs you uses the shared warning colour for its count, glyph and question text. A completed session has a quiet checkmark. Use danger ink for a failed row.

Source: `client/Companion/Plugins/Agents/AgentsPlugin.swift`, `client/Companion/App/WorkspaceCapsule.swift`, `client/Companion/App/InboxTray.swift`, `client/CompanionKit/Sources/CompanionKit/AgentsTree.swift`, `client/Companion/Plugins/Agents/ClosedRowViews.swift`, `plugins/agents/rules_phonelist.go`.

| Action | Place |
|---|---|
| Workspace capsule: the current workspace and whether its Mac is online; on iPad with two or more computers also the name of the computer. Its menu switches the workspace: the workspaces of this Mac with their state, and of each other Mac (Other Macs, with Mac Details); Pair a Mac | top, leading |
| Agents title | On iPhone the large title moves into the top bar on scroll. At accessibility text sizes the workspace name can shorten. Agents stays readable and the workspace menu, Inbox and + remain available. |
| Inbox with an amber dot | top, trailing |
| Mic: starts the assistant ("Talk to Clubmate"). Absent while Voice input is off or Dictation only is on on the Mac; crossed out while the Mac is offline | top, trailing, between Inbox and + |
| New Session (+) | top, trailing |
| Search all sessions of the workspace, with no connection only the loaded ones, and show matches or no results | under the title |
| Usage line (`usage.md`), for the owner; a tap opens the limits of each Mac | under the search, trailing, above the groups |
| Needs you, oldest requests first; for the owner also "Hand off to Codex?" of a session whose agent asks for another agent | First group. Keep the question visible with its glyph. After an answer the row moves to its current group with the new status glyph. |
| No Reply Needed on a session that waits only by its text or an ask doc; Put Back in Needs You after it | swipe left on the row |
| Last sentence of a finished session that you have not opened, muted | row, second line |
| Open items with the live count, Answer all | After Needs you and before My sessions. First if Needs you is empty. Hidden at zero. |
| Waiting messages and session starts, including starts from reports | Above the groups, even with My sessions collapsed. Undo here or in More restores the same draft. |
| My sessions with children, paused time, waits and links back to source reports | Second group |
| Active runs, including live graphs | Runs |
| Recently closed sessions | Closed |
| Menu of a row: the menu of the session (`agents-session-mac.md` § Session menu); Hand Off to New Session opens the sheet | long press |
| Scheduled jobs, time of each run, failed runs, ten runs and Show more | Scheduled |
| Boards, cards and their sessions | Board cards |
| Graphs and triggers by source with their previous runs | Other runs |
| Service sessions and older history | Service and Older |
| Queued first messages, cancel and retry | Shared queue in More |
| New session in a folder, choose the agent and folder | New Session |
| New Session from a closed report and link to the current continuation | Report |
| Hold pill ("1 new") when rows wait to move; a press on a fold or on Show more takes them too | top |
| Pull to refresh | list |
| End rows: Land gates, Graphs, Time and tokens | end |
| Offline row with Try Again; "Access Revoked" or "Pairing Lost" with Pair Again | under the title |
| Empty list with New Session; No Workspaces; loading | centre |
| iPad, select a session after leaving a graph node with Back or ×, or while the node is open | The first tap opens the selected chat, including a session with no local copy |
| iPad, nothing selected: "No Session Selected", Open the oldest waiting, New session | detail |


The sessions tree supplies the groups and their counts. Each device saves folds and page sizes for this computer and workspace on each change, including before the app goes to the background. The first list contains the sessions with work, and the counts of all groups. A group, a card or a source loads its rows when it is opened. While they load it shows a spinner. With no saved rows, a failed load shows "Not loaded. Try again". Previously loaded rows open from the device copy while offline. Search asks the computer and covers all sessions. Each press of Show 10 more reveals up to ten more rows. After 1,000 rows the last line says how many are left and names search. At most 12 groups, cards and sources are open at once: one more folds the one that was opened first. A run opens its own page. Its session rows open the corresponding conversations.

The app reads the notices of each paired Mac on its own Inbox screen. Opening a notice records the read mark on that Mac. Each read mark waits silently if the link is down. Clear hides the current notices on this device across refreshes and restarts. A Factory request without a conversation opens its card.
