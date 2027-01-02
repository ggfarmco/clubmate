# Inbox

Source: `client/Clubmate/Windows/InboxView.swift`, `client/ClubmateKit/Sources/ClubmateKit/NotificationInbox.swift`, `client/Companion/App/InboxTray.swift`, `client/CompanionKit/Sources/CompanionKit/Inbox.swift`, `plugins/agents/inbox.go`.

| Today | Place |
|---|---|
| Bell, unread dot and count, system notification status | Toolbar and footer |
| Needs you, expand a group, open a request, answer | Top of Inbox |
| Stuck, Mark read | After Needs you |
| Kind filter, days, time, workspace, title, message, open the destination, more, empty history | Notification history |
| A row says workspace, session and how long it waits (25 min), oldest first; no word of the action. The count is amber on the Mac, neutral on the iPhone and iPad. An answered row shows a check mark and Answered. Sessions, cards, gates and runs ask the owner | Both lists |
| Each person has an own Inbox: the questions to them and the gates that name them, oldest first, age on the right, with no right to see sessions needed. A question row says the question, and under it the asker's name first, then the place ("Nori · Orders · #48"); it opens the page of the question. An answer stands in the Inbox of the one who asked, also of the owner: who replied, the place and the answer. The count and the notifications are of the same rows, and nobody else gets them | Both lists |
| A question to a person in a thread of a document: the text, and under it who asks and the name of the document. On the Mac it opens the passage in the document panel; on the iPhone and iPad its page. The row goes after the first reply, Resolve or Take back | Both lists |
| "‹computer› · offline since ‹time›" with "Retry now", one row for each other computer with no line; its older rows stay | Mac, above the footer |
| Merge computers on the phone and on the Mac, keep read marks for the same person across devices, queue read marks offline | Inbox and bell |

On Mac the bell subscribes to `agents.inbox` for the whole computer, even with no workspace window open. The live event can arrive before or after history. Only the live event can show a banner. A row of another computer names it after the workspace, and opens on that computer. A session visible in the active window suppresses its banner. Opening a destination uses the window's page address. The quiet queue sends read marks when the connection returns.

A Factory approval opens the gate for the card and request named in the
waiting row or notification. A row with an open discussion goes to its
session. If another gate replaces the request, the old link cannot approve it.

On iPhone and iPad, Inbox shows “Answered” for the request accepted from
this device and “Answered elsewhere” on the other device. The result follows
the request within the session, including when the row leaves before the
reply arrives. It is the same for an answer on the page of the request and on Needs
you. Later, Discuss and a refused answer do not claim the row.

On the iPad the list fades under the tab bar, with no edge and no ground behind it.

An execute request shows “Run make first?” once. A tool title can include the verb. A literal command keeps its first word.

After an answer on this device the row says "Answered", also for a question to a person. An open question is not in Earlier today on iPhone and iPad.
