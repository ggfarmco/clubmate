# Inbox

Source: `client/Clubmate/Windows/InboxView.swift`, `client/ClubmateKit/Sources/ClubmateKit/NotificationInbox.swift`, `client/Companion/App/InboxTray.swift`, `client/CompanionKit/Sources/CompanionKit/Inbox.swift`, `plugins/agents/inbox.go`.

| Today | Place |
|---|---|
| Bell, unread dot and count, system notification status | Toolbar and footer |
| Needs you, expand a group, open a request, answer | Top of Inbox |
| Stuck, Mark read | After Needs you |
| Kind filter, days, time, workspace, title, message, open the destination, more, empty history | Notification history |
| "‹computer› · offline since ‹time›" with "Retry now", one row for each other computer with no line; its older rows stay | Mac, above the footer |
| Merge computers on the phone and on the Mac, keep read marks for the same person across devices, queue read marks offline | Inbox and bell |

On Mac the bell subscribes to `agents.inbox` for the whole computer, even with no workspace window open. The live event can arrive before or after history. Only the live event can show a banner. A row of another computer names it after the workspace, and opens on that computer. A session visible in the active window suppresses its banner. Opening a destination uses the window's page address. The quiet queue sends read marks when the connection returns.

A Factory approval opens the gate for the card and request named in the
waiting row or notification. A row with an open discussion goes to its
session. If another gate replaces the request, the old link cannot approve it.

On iPhone and iPad, Inbox shows “Answered” for the request accepted from
this device and “Answered elsewhere” on the other device. The result follows
the request within the session, including when the row leaves before the
reply arrives. A refused answer does not claim the row.

An execute request shows “Run make first?” once. A tool title can include the verb. A literal command keeps its first word.
