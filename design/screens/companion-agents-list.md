# Agents list, iPhone and iPad

Counts are grey. Needs you uses the shared warning colour for its count, glyph and question text. A completed session has a quiet checkmark. Use danger ink for a failed row and for the "1 failed" of its group.

Source: `client/Companion/Plugins/Agents/AgentsPlugin.swift`, `client/Companion/App/WorkspaceCapsule.swift`, `client/Companion/App/InboxTray.swift`, `client/CompanionKit/Sources/CompanionKit/AgentsTree.swift`, `client/Companion/Plugins/Agents/ClosedRowViews.swift`, `plugins/agents/rules_phonelist.go`.

| Action | Place |
|---|---|
| Workspace capsule: the current workspace and whether its Mac is online; on iPad with two or more computers also the name of the computer. Its menu switches the workspace: the workspaces of this Mac with their state, and of each other computer (Other Computers, with Mac Details or Server Details); Pair a Computer | top, leading |
| Agents title | On iPhone the large title moves into the top bar on scroll. At accessibility text sizes the workspace name can shorten. Agents stays readable and the workspace menu, Inbox and + remain available. |
| Inbox with an amber dot | top, trailing |
| Mic: starts the assistant ("Talk to Clubmate"). Absent while Voice input is off or Dictation only is on on the Mac; crossed out while the Mac is offline | top, trailing, between Inbox and + |
| New Session (+) | top, trailing |
| Search all sessions of the workspace, with no connection only the loaded ones, and show matches or no results | under the title |
| Usage line (`usage.md`), for the owner; a tap opens the limits of each Mac | under the search, trailing, above the groups |
| Needs you, oldest requests first, each its own card with the question first (`companion-needs-you.md`); for the owner also "Hand off to Codex?" of a session whose agent asks for another agent | First group. Keep the question visible with its glyph. After an answer the row moves to its current group with the new status glyph. |
| Close Session, the only swipe action; it asks first when work would stop. A closed session has no swipe | swipe left on the row |
| No Reply Needed on a session that waits only by its text or an ask doc; Put Back in Needs You after it | long press on the row |
| Last sentence of a finished session that you have not opened, muted | row, second line |
| Colour at the right edge of a session row: it runs (accent), it waits for you outside Needs you (amber), it failed (red) or is done (teal) and you did not open it since. It goes when you open the session on any device. A quiet row has none (`design/features/session-edge/rules.md`) | row, the right end of the card |
| Open items with the live count, Answer all | After Needs you and before My sessions. First if Needs you is empty. Hidden at zero. |
| Waiting messages and session starts, including starts from reports | Above the groups, even with My sessions collapsed. Undo here or in More restores the same draft. |
| My sessions with children, paused time, waits and links back to source reports | Second group |
| Active runs, including live graphs | Runs |
| Fold a group with a header (Needs you, My sessions, Runs): `‹name› · ‹count›`, the arrow at the end | header, the whole line |
| Open Closed or Background in place, and in Background Scheduled, Board cards, Other runs or Service, in Closed Older: icon, name, one grey text (the count, or the words of the Mac: "2 working", "1 failed" in danger ink; Background has no count and sums the failed of its groups), arrow | rows of one card after Runs, the whole row; the inner groups stand one level in, Older under the rows of Closed |
| Recently closed sessions | Closed |
| Menu of a row: the menu of the session (`agents-session-mac.md` § Session menu); Hand Off to New Session opens the sheet | long press |
| Scheduled jobs, time of each run, failed runs, ten runs and Show more | Scheduled, in Background |
| Boards, cards and their sessions | Board cards, in Background |
| Graphs and triggers by source with their previous runs | Other runs, in Background |
| Service sessions and older history | Service in Background, Older in Closed |
| Queued first messages, cancel and retry | Shared queue in More |
| New session in a folder, choose the agent and folder | New Session |
| New Session from a closed report and link to the current continuation | Report |
| Hold pill ("1 new") when rows wait to move; a press on a fold or on Show more takes them too | top |
| Pull to refresh | list |
| End row: Time and tokens. Land gates and Graphs are in More (`companion-shell.md`) | end |
| Offline row with Try Again; "Access Revoked" or "Pairing Lost" with Pair Again | under the title |
| Empty list with New Session; No Workspaces; loading | centre |
| iPad, select a session after leaving a graph node with Back or ×, or while the node is open | The first tap opens the selected chat, including a session with no local copy |
| iPad, nothing selected: "No Session Selected", Open the oldest waiting, New session | detail |

| iPhone: `›` at the end of a row that opens a page. The iPad has none | row |
| Fold or open the children of a session, a card or a job: the arrow at the end, 44 × 44 pt. A tap on the rest of a session row opens the session | row |
| "Report · ‹title›", "Continued in a new session", "Report draft", "New Session from Report" (off with no right to write) | own lines under the session |

## Alignment

One card holds the two folded groups, Closed and Background, so they have no space between them. When My sessions or Runs is folded, its header stands directly on the card. Every row has a 28 pt place for its icon, also when the Mac sends none, so the titles of one level start on one line. Children stand 24 pt further in for each level. "Show 10 more", "Not loaded. Try again", the spinner and the lines under a session start on the title line of their level. The arrow is one symbol that turns by 90° in 0.2 s; with Reduce Motion it does not move. At accessibility text sizes the count of a group stands under its name.

The sessions tree supplies the groups and their counts. Each device saves folds and page sizes for this computer and workspace on each change, including before the app goes to the background. The first list contains the sessions with work, and the counts of all groups. A group, a card or a source loads its rows when it is opened. While they load it shows a spinner. With no saved rows, a failed load shows "Not loaded. Try again". Previously loaded rows open from the device copy while offline. Search asks the computer and covers all sessions. Each press of Show 10 more reveals up to ten more rows. After 1,000 rows the last line says how many are left and names search. At most 12 groups, cards and sources are open at once: one more folds the one that was opened first. A run opens its own page. Its session rows open the corresponding conversations.

The app reads the notices of each paired Mac on its own Inbox screen. Opening a notice records the read mark on that Mac. Each read mark waits silently if the link is down. Clear hides the current notices on this device across refreshes and restarts. A Factory request without a conversation opens its card.

- A computer that no longer takes this device says so in place of its counts.
- While the computer does not answer, the rows of the last list are dim (55 %); the queue and the row Offline are not.
- + and New session do not show for a person who may not start a session.
- A session opened by search, a link, a notice or a jump unfolds the rows above it, and they stay open.
- No sessions: "New session" is a normal glass button with its text. The tall green bar of #2652 was not seen again (5 of 5, #69).
