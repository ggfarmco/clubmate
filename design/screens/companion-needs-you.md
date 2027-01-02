# Needs you, iPhone and iPad: three places

Each request is its own card, 8 pt apart, with the question first. The same request can stand in all three places. The Mac keeps its rows.

Source: `client/Companion/App/RequestLabel.swift` (the card of all three places). Factory: `plugins/factory/view_needs.go` (`needPhoneItems`), `client/Companion/SDUI/Collections.swift` (`ListNode`, `RowGroup`). Agents: `plugins/agents/maclist.go` (`needs`, `asker`), `rules_phonelist.go`, `client/Companion/Plugins/Agents/ClosedRowViews.swift`. Inbox: `plugins/agents/rules_flow.go` (`needCardOf`), `client/Companion/Plugins/Inbox/InboxPlugin.swift`, `client/Companion/App/SidebarView.swift` (`NeedsYouRow`), `client/CompanionKit/Sources/CompanionKit/NeedLines.swift`.

‹…› is a value.

## The card

| Line | What |
|---|---|
| Icon | amber circle with a dark sign, by the kind of the request (a crossed circle for a card that an agent suggests closing); red for Stuck |
| First, strong | the question, whole, any length. A command of `Run ‹command›?` is in mono |
| Second | `#N title` of a Factory card, or the name of the session, whole |
| Third, small | the facts that are known, with dots between them. A dot never starts or ends a line, and an age never breaks |
| Right | › where a tap opens a page over the list (iPhone); none on the iPad |
| Largest text | the icon and › stand over the text, and the text has the full width |

A wait with no known start has no age.

## The three places side by side

| | Factory › Needs you | Agents, group Needs you | Inbox, Needs you |
|---|---|---|---|
| What is in it | cards of all boards of this workspace | cards, sessions, graph runs, gates of this workspace | the same of all workspaces and all Macs, and notifications that ask |
| Who | `‹role› asks`, `‹role› suggests closing`, `Only you decide`, amber `‹model› decides at ‹time›`; `Replied` first after an answer in the talk; then the board, with two or more boards | the agent of a session, `Graph` for a run, `Review round ‹n›` for a landing; for a card `Only you decide` or the amber deadline | the same as in Agents |
| Age | yes | yes | yes |
| Word at the end | amber Answer, Decide, Chat or Open; red Open for Stuck | none | `Chat` for a talk |
| More | – | – | the other workspace; with two or more Macs the Mac and the workspace on their own line |

## Factory › Needs you

| Today | Place |
|---|---|
| "Needs you", "‹n› cards", with two or more boards "‹n› cards on all boards"; no line at zero | header |
| Order: the longest wait first, then the card number (`needOrder`) | list |
| Kinds: question of an agent (`‹text› +2` when it has more), expert's question, gate (`Move to ‹step›?`, `Merge into main?`), gate given back, `Out of rounds at ‹step›. Pick the next step`, closing a card, the list of cards of an epic (`Make #‹n› an epic with ‹m› cards?`), question document, talk, pull request closed without a merge | card |
| A tap opens the page that has the request (card or gate); a talk opens its session | card |
| "Stuck", no count, after the requests: the reason (`Merge refused twice`), `#N title`, the board, red icon, red word Open. A tap opens the card, or the page of a stuck epic | second section |
| No request, some stuck: the page starts at the heading Stuck. The header has no count | list |
| "Nothing waits for you" | centre |
| No menu, no swipe, no answer button. An answered request goes away at once | card |
| Offline: the kept page stays, "Offline · as of ‹time›" | page |

## Agents, group Needs you

| Today | Place |
|---|---|
| Header with the count; the user folds it, the device keeps it. Not there at zero | list |
| Oldest first. A request stands only here while it waits | list |
| Child sessions of a request unfold in its card | arrow of the card |
| Hold: menu of the session, with No Reply Needed or Put Back in Needs You when it applies. Swipe left: Close Session, nothing else | card |
| Tap: the session, the run, the gate, or the card in Factory. iPad: the picked card is tinted | card |
| New requests wait behind the pill "‹n› new" while the user scrolls | top |
| A Mac with an older version sends no words for the cards: the rows are as in the other groups | list |

## Inbox

| Today | Place |
|---|---|
| "Needs you" and a neutral count | section header |
| Requests that came only as a notification: the title ("Permission needed"), the message, the age; no › | after the other cards, one card each |
| An answered request stays with a check and "Answered" or "Answered elsewhere" until the user leaves | its place |
| "Nothing else needs you" with the last answer | in place of the section |
| "‹Mac› is offline" (for the first 15 s "Connecting to ‹Mac›"), cards at 60 %, "Answer when it's back." | own section for each Mac |
| "Stuck ‹n›", "Mark read"; swipe right "Mark as Read"; one block, not cards | next section |
| While you were away, days, Clear, empty page | `companion-shell.md` § Inbox |
