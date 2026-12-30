# Usage limits

Source: `client/ClubmateShared/Sources/ClubmateShared/{UsageReport,UsageBoard}.swift` (the words and the merge, for all devices); `client/Clubmate/Windows/{UsagePanel,StatusBar}.swift`, `client/ClubmateKit/Sources/ClubmateKit/{SubscriptionUsage,FooterFit,CommandPalette}.swift`, `client/Clubmate/App/{ClientHost,ConnectionCheck}.swift`; `client/Companion/App/{UsageViews,PluginUI}.swift`, `client/Companion/Plugins/More/MorePlugin.swift`; `plugins/agents/quotas.go`, `plugins/agents/internal/limits`

‹…› is a value. Looked at in a test app and in the simulator. Which limit is the nearest, its colour and the order of the accounts come from the Mac; no device works them out.

## Mac

| Today | Place |
|---|---|
| Button with a gauge: "Claude · 7d 100%", the nearest limit of the computer of the open workspace. Quiet ink below 75%, warning ink from 75%, danger ink when it is reached. A short name after the service when that computer has two or more accounts of it: "Codex · alexandria…1 · 7d 75%" | status bar, right |
| "Usage limits" in quiet ink: nothing current is known, the computer is offline, or it is the computer of another person | the same |
| **Narrow window**: the words go and the percentage stays ("100%"); without a percentage only the gauge. The button never goes | the same |
| Tooltip: account, window, use, reset, "Seen ‹age›" | hover |
| A click, or "Usage limits" in the command palette (⌘K), opens the panel; a second click or Esc closes it, and Esc gives the keys back to where they were. ↑↓ go through the accounts, ↩ refreshes | panel above the button |
| "Usage limits" and the computer of the workspace: "This Mac", "‹Mac›", "‹Mac› · Offline" | head |
| Each account of that computer: service (and the name of the limit), "Seen 2 min ago"; email; a row for each window: "7d", "100% used", "Resets Thu at 09:00" | list |
| Then the other computers, each under its name. An account that two computers have stands once, under the first one, with the newest numbers | list |
| "Claude updates after each turn." and Refresh ("Refreshing…"); after a failure "Couldn't refresh ‹Mac›. Try again." | foot |

Refresh, and the opening of the panel, ask each connected computer of the owner. They start no turn. Claude has no such question, so its numbers come only with its turns. Codex is also read without a click: after the start of Clubmate and after each Codex turn, at most once in 30 s.

## iPhone and iPad

| Today | Place |
|---|---|
| Line, right-aligned: "Codex · 7d 20%"; near the limit "Codex · 7d 84% · resets Mon" in warning ink; "Claude · 7d limit reached · resets Thu" in danger ink; "Usage limits" when nothing current is known. It wraps at large type | above the list of Agents and of Backlog |
| No line: the Mac tells no limits, which is so for a guest | the same |
| The same words after "Online · usage" | More › This Mac, second line |
| Sheet "Usage limits", half or full height, × at the left, Refresh at the right. A tap on the line opens it | sheet |
| A section for each account: "Claude · ‹email›", "‹Mac›, ‹Mac› · Seen 2 min ago"; rows "7d", "100% used · resets Thu at 09:00". At a large type or 320 pt the value stands under the label | first the accounts of this Mac |
| "Your other Macs" | then the other accounts |
| "Each limit is separate. Claude updates after each turn."; offline "Reconnect to ‹Mac› to refresh."; after a failure "Couldn't refresh ‹Mac›. Try again." | foot |

## States of an account

| State | Text |
|---|---|
| Never told a number | "Signed in"; "No data yet. It appears after Claude's next turn." |
| No sign-in | "Not signed in"; "Sign in on ‹Mac› to see your limits." |
| Its reset has passed | "—", "Reset passed · Awaiting update". Never 0% |
| Offline | the last numbers, "Last report · resets Thu", "Seen ‹age›" |
| The read failed | the last numbers; without any "Unavailable", "Couldn't refresh." |
| The person is not the owner of that computer | Mac: "Only the owner of ‹Mac› sees its limits."; phone: no line and no sheet |
| An old Mac without quotas | the two windows of Claude from the old fields |

## Where usage stands beside these screens

| Today | Place |
|---|---|
| "Limits": the share of a session | details of a session, Mac (`agents-session-mac.md`) |
| "Stopped by the usage limit · resumes ‹time›", "Continue now", "Don't continue" | a stopped session, all devices |
| "Paused until ‹time›" in place of the state | second line of a session row, all devices |
| Stops by a limit | Time and tokens (`agents-times.md`), Journal |
| "This week: ‹n›% of Claude’s limit on this board" | Factory, spend (`factory-history.md`) |

## Rights and state

| State | Where |
|---|---|
| The numbers of each account, kept across restarts | the agents plugin, one state for the computer |
| Who gets them, with the emails | only the owner |
| The last report of each other computer; it goes when the access is revoked or the person is a guest | the device, on its disk |
| Which panel or sheet is open | the device |
