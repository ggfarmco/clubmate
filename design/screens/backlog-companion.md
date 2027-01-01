# Backlog, iPhone and iPad

Source: `plugins/backlog/{screens,actions,list,view,page,forms,top,place}.go` (the screens, the same as on the Mac); `client/Companion/SDUI/{ScreenPage,SidebarList,ScreenForm,TaskWays,Collections}.swift`; `client/Companion/Plugins/Backlog/{BacklogPlugin,TaskAgreedCard}.swift`; `client/Companion/Capture/CaptureSheet.swift`; `client/Companion/App/{PluginUI,TabSearch,OfflineRow,SectionLine,AppKeys,ActionFailure}.swift`; `client/ClubmateClient/Sources/ClubmateClient/Screens/{ClientRoutes,ScreenTexts,RowRules}.swift`; `docs/backlog.md`, `docs/shortcuts.md`, `docs/capture.md`.

‹…› is a value. The rows, their order, the counts, the menus and the words come from the plugin. A row says when iPhone and iPad differ.

## List

| Today | Place |
|---|---|
| Tab Backlog, when the workspace has the section; it stays while the plugin restarts. iPad: the tabs are buttons at the end of the list column | tab bar |
| Workspace capsule; Inbox tray; voice button when a voice target exists | header |
| Title "Backlog". iPhone: the large title moves into the top bar on scroll. At accessibility text sizes the workspace menu, Inbox and + remain available. iPad: no title | header |
| + "New Task": the sheet New; off when no workspace is open or the access is revoked; not there for a person who may not add a task. New Task has one close button, ✕ | header |
| Usage line of the Claude account, when there is one; a tap opens the usage sheet (`usage.md`) | top of the list |
| Offline row: "Offline" or "Connecting" with "‹reason› · as of ‹time›"; a tap connects again; stethoscope "Check connection" | top of the list |
| Search field "Search, or a #number"; it asks the plugin 250 ms after the last key; it hides when the list scrolls | under the title |
| Search ⏎ with a number of a task: opens that task | search |
| Section "Queued" with each action of the Backlog that waits or failed; not while a search is on | list, above the tags |
| Tag chips: "All ‹count›", the most used tag, the picked tag, and "+N" with the others; only when an open task has a tag; works offline | list |
| Groups: In progress, Todo, Idea, Not now, Done, Won't do; an empty group is not shown | list |
| Group header: "‹name› · ‹count›" with a chevron; a tap folds or unfolds; Done and Won't do start folded; while a search is on each group is open | group |
| Sort comes from the plugin: priority, then number; closed tasks newest first | list |
| Row: round status icon; title in at most two lines | row |
| Row, second line: "discuss" or "board" (amber when it asks the user); "!!" or "↓"; "#‹n›"; then for In progress the owner ("you", a person's name, "Former member", "‹agent› · ‹session title›"), else the first line of the note | row |
| iPad: the open task is marked. iPhone: chevron | row |
| Pull to refresh | list, task page |
| Number in the search: group "Task #‹n›" with the task, a ring round it; footer "Return opens #‹n›"; the text matches stay below | list |
| Number with no task: "No task #‹n› · last is #‹n›"; no match: "No tasks match" | list |

## Row actions

| Today | Place |
|---|---|
| Swipe left: "Done", "Won't do" (it asks for the reason); not on a closed task | swipe |
| Swipe right on Todo or Idea: "Start agent"; it starts at once with the default agent, no form | swipe |
| Swipe right on In progress: "Take back" while a session has the task, "Release" while the user has it | swipe |
| Long press: the ways of the task in the plugin's words (Start agent, at once, no form; Discuss, Send to board, Open discussion, End discussion, Start work here, Keep in backlog, Open card, Return to backlog, Open session, Take back, Release) | menu |
| Long press: "Status" ▸ and "Priority" ▸ with the present value greyed out; "Done"; "Won't do"; "Delete", red, which asks first | menu |
| An entry that takes a choice or asks first opens its sheet | menu, swipe |

## Task page

| Today | Place |
|---|---|
| "#‹n›" as the title, then Back. Opened from another tab: a line "Backlog · ‹workspace›" under the title | header |
| "More" (•••): "Show in Backlog" when the page is open in another tab; "Done", "Won't do", "Delete", "Status" ▸, "Priority" ▸ | header |
| The queued and failed actions of this task | top of the page |
| Title, can be selected | page |
| State line: place in bold and words, the same words as on the Mac ("Discussion", "‹agent› · asks you"), amber or red; nothing when nobody has the task | under the title |
| Ways of the task: the main one filled, the others under it with icon and one or two lines of help; a way that takes the task back stands alone as quiet text when it is the only other one. iPhone: a wide button and rows. iPad: one line when they fit | under the state |
| Status with its icon, "!! High" or "↓ Low"; "Edit" at the right | under the ways |
| "Reopen" on Done and Won't do, "Move to Todo" on Not now | under the status |
| "Tags" and the tags, only to read | page |
| Tap "Add a note" once to open the empty field and start typing, online or offline. You can also edit an existing note. Note saves separately from Edit. Undo returns the text to this task, also after a restart. When the queue row appears or disappears, the page scrolls only as needed to keep the focused note above the keyboard. | task page after the description |
| Description, drawn from the HTML of the plugin; `#n` opens the task; `card #n` opens the card; web links open the browser; a link to a document opens it in the app | page |
| "Links · ‹N›": tasks ("#‹n› ‹title›", "blocked by · done"), wiki pages and sessions; a tap opens each | page |
| "Cards · ‹N›": icon, "#‹n› ‹title›", state; a tap opens the card | page |
| "Detach" on a card that was not made from this task | long press |
| "Attachments · ‹N›": a web link opens the browser; a document opens in the app; an image or another file says "This file opens on the Mac that runs Clubmate." It never moves the Mac | page |
| "Remove attachment" | long press |
| "Owners · ‹N›": who, how, when, oldest first; red for a failure; a tap on a session opens it | page |
| "Added ‹when› by ‹who› · updated ‹when›" | end of the page |
| iPad: text at most 720 pt wide | page |

## Forms

| Today | Place |
|---|---|
| Sheet New (+ in Backlog) with Card, Task and Session, open on Task: `docs/capture.md` § On the phone | sheet |
| New Task (from Options, from "New Task" of the empty list, ⌘N): "Title" with the cursor in it, "Description (Markdown)", Priority, Status (Todo, Idea, Not now), "Agents pick up Todo tasks; Idea and Not now wait for you.", "Add". After Add it shows the new task. The same open form follows a slow reply while the connection stays up. Leaving, reopening, starting another draft or replaying after reconnect does not move the page. The text stays after Back and after a restart of the app, the plugin or the core | page of the tab |
| New Task and Edit at accessibility text sizes | The description hint wraps. Priority and Status show their values below their labels. Scroll with the keyboard open to reach Status and read Not now in full. |
| Edit: the same fields; Status also has Done; "Cancel", "Save". The text stays after a restart | sheet |
| Start agent: Agent, Model, Effort, Mode, Where, Prompt with a summary and "Edit"; the line about the owner; "Cancel", "Start" | sheet |
| Discuss: Agent, Model, Effort, Where, "What would you like to discuss? (Optional)"; "Cancel", "Discuss". Then the new chat opens | sheet |
| Send to board: each board with its first step; "Includes"; what the card does not get; "Cancel", "Send" | sheet |
| Won't do: "Why it won't be done" with the cursor in it; "Cancel", "Close"; off without a reason | sheet |
| Return to backlog, End discussion, Delete and Done on a board: the question, "Cancel" and the button in the plugin's words | small sheet |
| A long title stands above the form, not in the bar | sheet |
| Progress in place of the button while the answer is on its way | sheet, page |

## Discussion card in the Agents chat

| Today | Place |
|---|---|
| "#‹n› is updated" with "See changes" (opens the task); "Start work here", "Send to board", "Keep in backlog"; the queued actions of the task | above the composer |
| While the user types, or an action of the task waits, the ways are not shown | above the composer |

## Empty, loading, failed

| Today | Place |
|---|---|
| Loading: a spinner until the copy or the first answer comes | list, page |
| "No Tasks", "Add a task here or in Clubmate; agents pick up Todo tasks.", "New Task" | list |
| iPad: "No Task Selected", "‹N› open tasks in ‹workspace›." (In progress and Todo only), "New task" | detail column |
| "Task Not Found", "It was deleted or moved out of this workspace.", also when the task is deleted while its page is open | page |
| "Couldn't Do That" with the reason, "OK" | alert |
| The plugin is stopped or failed: what happened, "Restart" when it can; the last page stays | list, page |

## Keys

| Today | Place |
|---|---|
| ⌘3: Backlog tab | iPad and iPhone with a keyboard |
| ⌘N: New Task, the whole form, not the sheet New | File menu |
| ⌥⌘N: the sheet New with no row picked | keyboard |
| ⇧⌘F: the search field; ⏎ opens the pinned task | Edit menu |
| ⌘[: Back; ⌃⌘S: show or hide the list (iPad) | Go menu, View menu |

## Offline

The list, every open task and the newest closed ones are in the copy on the device, also a task that nobody opened there. Only a new task and a changed Note wait in the queue. A waiting row says "‹action› · ‹task›", "‹Mac› is offline · queued · ‹when›" and "Undo"; the list, the form New Task and More › Queued show it. Undo is there until the first try.

| Today | Place: what happens with no connection |
|---|---|
| Open the tab, open a task | The copy, with "Offline · as of ‹time›" |
| A task that is not in the copy | "Page Not Saved on This ‹device›"; no buttons. Its row menu works |
| Tag filter, folds | Work |
| Search | The last list stays, with "Search needs ‹Mac›. This is the last list." |
| New Task | Open; Add waits in the queue |
| Edit | Opens for an open task; Save is grey with "Can't save — ‹Mac› is offline · as of ‹time›", and the text stays as a draft |
| Status, Priority, Reopen, Move to Todo, the title in place | Grey, with the reason in the menu |
| Done, Won't do, Release, Take back, Keep in backlog, Start work here, Detach, Remove attachment | Grey, with the reason in the menu |
| Start agent of a row (swipe, menu) | Grey, with the reason |
| Send to board, Return to backlog, End discussion | Grey, with the reason |
| Start agent and Discuss of the page, Delete, Open discussion, Open session, Open card | Grey on the page and on the card over the composer; a form that is open keeps its fields and says "Can't ‹action› — ‹Mac› is offline"; refused from a row: "Can't do “‹action› · ‹task›” — ‹Mac› is offline · as of ‹time›" |
| A form is open again when its earlier action goes out | The form stays open |
| Order | A new Note of the same task takes the place of the one that waits |
| The answer was lost | The same request goes out again and runs once |
| The Note changed on the Mac before it went out | The row says "Note #‹n› didn't go through" and that the task changed, with the text, "Copy" and "Dismiss"; the newer Note stays |
| The card was attached again before Detach went out | The new attachment stays |

## Differs between Mac and Companion

| Today | Place |
|---|---|
| Not on Companion: edit tags in place, add links and attachments | page |
| Not on Companion: keys for the actions of a task | – |
| Not on the Mac: swipes, pull to refresh, "Reopen" and "Move to Todo" as buttons | row, page |
| Not on the Mac: owner or note in the row | row |

A person who may only read sees the task as text, with no swipe, menu or button that changes it. The page ends with "Edited by ‹name› · ‹time›" when somebody edited the task. The field Note stays over the keyboard when a queue row appears.
