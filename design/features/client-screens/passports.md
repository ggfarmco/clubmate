# Screen passports for card #63 (trial of the new design order)

A passport says what a screen has today, so that a redesign loses nothing by accident. Source: the code of main on 25 Dec 2026, not the prototype. When the code and this file differ, the code is right: fix this file and say so in the thread.

Column "r2": `named` = the page `r2/round-2.html` names it in a frame or in its action table; `not named` = a text search of the page finds nothing (icons with no label can be missed: look at the frame). `not named` does not mean "removed": the page must say which it is.

## 1. Agents list (iPhone tab, iPad list column)

Source: `client/Companion/Plugins/Agents/AgentsPlugin.swift`, `client/Companion/App/WorkspaceCapsule.swift`, `InboxTray.swift`, `client/CompanionKit/Sources/CompanionKit/AgentsTree.swift`, `plugins/agents/rules_closed.go`.

| Today | Place | r2 |
|---|---|---|
| Workspace capsule: Mac Details, Pair a Mac, Other Macs | top, leading | named |
| Inbox with an amber dot | top, trailing | named |
| Voice | top, trailing | not named |
| New Session (+) | top, trailing | named |
| Search sessions, results and empty or error states | under the title | named |
| Needs you | first group | named |
| Open (open items); "Answer all" opens the queue | after Needs you | group named, "Answer all" not named |
| Group per worktree with "New session in ‹folder›" | group header | replaced (My sessions; folder in the form of +): list it under Moved |
| Starting: a session that is being made, cancel; dismiss queue notes | own section | not named |
| Paused until ‹time› | own group | named (in the row) |
| Folded parent: count of children, "N need you" | row | child count named |
| Runs including live graphs | after worktree groups | not named |
| Service | after closed groups | named |
| Closed · ‹board›, one group per board | from the Mac | not named |
| Closed · graphs & cron, including triggers and hooks | from the Mac | not named |
| Closed, Older with Retry | below | named |
| Hold pill ("1 new") when rows wait to move | top | not named |
| Pull to refresh; list age line | list | not named |
| End rows: Land gates, Graphs, Time and tokens | end | named |
| Offline row with Try Again; "Access Revoked" with Pair Again | under the title | not named |
| Empty list with New Session | centre | named (no requests); no sessions at all: not named |
| iPad, nothing selected: "No Session Selected", Open the oldest waiting, New session | detail | not named |

## 2. Session (chat)

Source: `client/Companion/Plugins/Agents/SessionDetailView.swift` (toolbar from line 584), `ComposerView.swift`, `SessionBars.swift`, `AsideViews.swift`.

| Today | Place | r2 |
|---|---|---|
| Title and status line | header | named |
| Stop: iPad header button, iPhone ••• | header / ••• | named |
| Voice on (while a call runs, iPhone) | header | not named |
| Asides pill (two or more asides) | header | not named |
| Back to the card (a card's session) | ••• | not named |
| Handoff chain, or Earlier session | ••• | not named |
| To Backlog (open items docked) | ••• | not named |
| Archive Task… (a finished task across repos) | ••• | not named |
| Turn into Items | ••• | not named |
| Docs | ••• | named |
| Time and Tokens of this session | ••• | not named (only the entry at the end of the list is) |
| Session Settings, Session Info, Refresh, Close Session… | ••• | named |
| Ask aside, Copy, Share… on a message; Ask aside or Open aside on an option | long press | not named |
| Attach (photos, videos, files), Queue, Send, dictation | composer | named |
| Other requests; Already answered; Couldn't refresh with Retry | header / composer | request banner named, the rest not named |
| Started by (parent), Reviewed (button) | start and end of transcript respectively | not named |
| Failed session: reason and available actions such as Retry or Hand off to a new session | under the transcript | not named |
| Offline: answers off, with the reason | card and composer | not named |

## 3. Factory pages list and board

Source: `plugins/factory/view_board.go`, `view_boardmenu.go`, `docs/factory.md` § Screen ("Board menu", "Board page").

| Today | Place | r2 |
|---|---|---|
| Needs you, Daily retro, boards with "N working", New board, Open a team link | pages list | named |
| New Card (+) | top | named |
| Board · Team · Workflow · Journal | under the header | named |
| Columns; an empty column and Done are rails | board | named |
| Blocked: Stuck and Waiting for a card when both kinds occur | board | check: name the groups in a frame |
| Board •••: Cards from automation (tick and limit), Change the board, Merge settings, Branches, Check the change, Invite a person, Export, Switch it off | ••• of all four views | not named, the whole menu |

## 4. Card, its Timeline and pages

Source: `plugins/factory/view_card.go` (`cardHeader`), `view_attach.go`, `docs/factory.md` § Screen.

| Today | Place | r2 |
|---|---|---|
| Number, state, title, board | header | named |
| Review changes or Open ‹editor›, depending on editor and availability | ••• | not named |
| Open in Agents, Timeline | ••• | Timeline named, Open in Agents not named |
| Move, Edit, Priority, Wait for a card | ••• | only Edit named for certain |
| Attach, Copy link (not on a part) | ••• | not named |
| Revert…, Won't do; Leave out… on a part (a part has no Move, Priority or Won't do); Bring back only on an eligible Won’t do card (not Done, not a deleted task) | ••• / state block | not named |
| Question: options, Other, Next, Send, Ask in a doc | body | named |
| Gate: Open to approve, Discuss / Open discussion, Send back | body and gate page | not named: Discuss, Send back |
| Doc states: Undo and Send now for 5 s, Ask again, Answer here | body | not named |
| Documents, Decisions, Description, route and time (All steps), thread field | body; the field is pinned at the bottom. iPhone with an open question: the answer row stands there and the field is not shown. iPad: the field stays, the answer buttons are in the question | All steps not named, iPad field not drawn beside Send, the rest named |
| Thread on the card: Show all on a long post, Open timeline; Documents: Show N more files / Show all files and versions | body | not named |
| Opinions, Parts, Attached to, the pull request block | body, only when there is one | not named |
| Timeline: All entries / Moves only, Show earlier / Show later, Ask… / Ask again / Ask someone else… | page | not named |

## 5. Journal

Source: `plugins/factory/view_journal.go`, `view_history.go`, `docs/factory.md` § Journal.

| Today | Place | r2 |
|---|---|---|
| One row per card, days, Show N earlier cards | body | named (rows) |
| Filter: agent, card, kinds; the active filter in words | beside the counts | Filter named |
| History, then Time and cost, with a period picker | beside the counts | named |
| The board ••• of section 3 | header | not named |

## 6. Team, Workflow, agent page

Not drawn action by action in r2. The new header and the full width apply; content and actions stay as today: Edit, and in ••• Add a note and Run a retro, on the agent page; the board ••• on Team and Workflow.

## The page the user approves

Keep the frames. Put this first, before all frames, in Russian, short:

1. **Появилось**: each new element or action, with its frame.
2. **Исчезло**: each action of sections 1–6 that will not be there, with the reason. When there is none, write «Ничего».
3. **Переехало**: from where to where.
4. **Новый паттерн**: something no Clubmate screen has today, with the reason. A pattern that another screen has is not new: name that screen.

Then one line: «Всё остальное остаётся как сейчас» and the full table folded under it, with every `not named` row of this file resolved to stays, moved or gone. Before and after stand side by side for each changed screen, on data as large as the real board has, with placeholder names.

The "yes" covers this list. What the list does not name may not change in the code.

## After the build

QA puts a shot of the built screen beside each approved frame (acceptance check 18) and goes through sections 1–6 by hand on the simulator. A difference that is not on the approved list, or an action that is not reachable, is sent back to dev, or stands at the top of the notes for Merge in plain words. It is never left for the user to find.
