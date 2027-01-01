# Backlog, Mac

Source: `plugins/backlog/{screens,actions,list,view,page,forms,top,place,places,board,cards,discuss,attachments,commands,task,activities,names}.go`, `plugins/backlog/plugin.json`; `plugins/internal/backlogapi/form.go`, `agentpick/agentpick.go`, `agentpick/talk.go`, `cardcall/open.go`; `client/Clubmate/Windows/Workspace/Screens/{SectionScreens,SectionCommand,ListDressing,ScreenView}.swift`, `client/Clubmate/SDUI/ScreenPane.swift`, `client/Clubmate/SDUI/FormSheet.swift`, `client/Clubmate/Windows/PageHeader.swift`; `docs/shortcuts.md`, `docs/backlog.md`.

‹…› is a value.

## List

After scrolling, collapse a group with its pinned heading. The heading stays visible and a second click reopens the group, also offline. The selected task keeps its note.

When you switch tasks, the previous task keeps its own address and fields until the next task is ready to draw.

| Today | Place |
|---|---|
| Screen Backlog in the dock (⌘4 by default) | dock |
| + with the words "New task" (⌘N); it opens the New task sheet with the cursor in the title | header of the sidebar |
| "New backlog task" in ⌘K; each task by number or title in ⌘K, with its state word when it is not Todo | palette |
| Search field "Search, or a #number"; it filters while you type (250 ms); `/` cap while it is empty and has no focus; `/` or gc puts the cursor in it | top of the sidebar |
| Search finds title, description, note, tags (any case) and the number (`12`, `#12`); it works together with the tag filter | list |
| Tag row: "All" with the count of open tasks, the most used tag with its count, and the picked tag; only when an open task has a tag | under the search |
| "+N" menu of the other tags, each "‹tag› ‹count›"; a pick makes the tag a chip | end of the tag row |
| < and >: previous and next tag chip | list with the keys |
| Groups in this order: In progress, Todo, Idea, Not now, Done, Won't do; each with its count at the right; an empty group is not shown | list |
| Fold and unfold a group (click, ↩, h, l); Done and Won't do start folded; Not now starts open | group header |
| While the search has text, each group is open and cannot fold | list |
| Sort: open tasks by priority, then by number; Done and Won't do by last change, newest first. The user cannot change the sort | list |
| 100 rows in a group, then "Show 100 more · ‹N› left" or "Show ‹N› more"; the selected task stays visible below that limit; a fold resets the count | end of a group |
| Row: title in at most two lines; under it "#‹n›", "High" or "Low" (nothing for Normal), then the first tag | row |
| Row of a task in a discussion or on a board: the word "discuss" or "board" in place of the tag; tooltip "‹title› · In a discussion" or "‹title› · On a board" | row |
| The same row when it waits for the user: amber badge "discuss" or "board"; tooltip "In a discussion, and it asks you" or "On a board, and it asks you" | row |
| A row does not show the owner of an In progress task, the note, or the count of links | row |
| Click or ↩: select the task and show its page; ↑ ↓ j k move | row |
| A number of a task in the search: group "Task #‹n›" with that task first, its status word added; the task is selected at once while you type; it leaves its own group; the tag filter does not hide it | top of the list |
| A number with no task: "No task #‹n› · last is #‹m›" | top of the list |
| Row menu (right click, m): the ways of the task (table below), Status ▸ Todo, Idea, Not now; Priority ▸ High, Normal, Low; Done; Won't do; Delete. The present value is off | row menu |
| Row menu: Status is not there while the task is on a board. On another In progress task a pick in Status releases it to that status | row menu |
| Row menu: a way with a form or a question opens it as a sheet for that task; the open page stays | row menu |
| Delete from the menu of a task with no board and no discussion: sheet "Delete #‹n›?", "Cancel", "Delete"; with a board or a discussion the same sheet says what stops | row menu, ⌘⌫ |
| No drag of rows, no multiple selection, no manual order (no such event in the plugin) | list |
| No badge or count on the dock for Backlog: the plugin sends none (what the dock then draws: unverified) | dock |
| Search field: a clear button is unverified; Esc in the list goes back to the main pane | sidebar |

## Task page

| Today | Place |
|---|---|
| "#‹n›" with a chevron: menu with the same entries as the row menu | page header |
| State words after the number: "‹Status› · saved" on a task that nobody has; "‹Status› · not saved" while a field has an error or a text that is not sent (no connection, an edit that the plugin refused); "Saving" while an edit has no answer yet | page header |
| Without a connection, Done, Start agent and Save are disabled. The page shows the reason before a click. Text stays editable and survives restart. After reconnect, press Save to send the draft | beside the ways |
| State on a board: "‹board› · card #‹n› · ‹card state›", amber when it asks the user; "Factory is off" when the Factory has no board | page header |
| State in a discussion: "Discussion · ‹agent› · open", "… · working", "… · asks you" (amber), "… · stopped, ‹reason›" (red), "… · task updated ‹time›" | page header |
| State In progress: "In progress · You · since ‹time›"; "‹Agent› · working since ‹time›"; "‹Agent› · asks you" (amber); "‹Agent› · stopped, ‹reason›" (red); "‹Agent› · turn done"; "‹Agent› · session closed"; for a graph the title of the run in place of the agent | page header |
| State after a failed session: "Last attempt · ‹Agent› · stopped, ‹reason›" in red, on an open task that nobody has | page header |
| Done (D) and Won't do (W) at the right; in a narrow window they become icons or go into ••• | page header |
| Done on a task on a board asks first: "Mark #‹n› done?" with "This stops the agent and closes card #‹n› on ‹board›." or "This closes card #‹n› on ‹board›."; "Work that has not landed stays on the branch ‹branch›."; button "Stop and mark done" or "Mark done" | popover |
| Done on a Won't do task: possible. A Done task has no Done and no Won't do button; a Won't do task has no Won't do button | page header |
| Won't do: "Won't do #‹n›?", field "Why it won't be done", Cancel, "Close" (off until there is a reason); in a discussion also "This ends the discussion." and "The chat stays in Agents, under Closed."; on a board the stop words, button "Stop and close" or "Close". The reason goes into the note as "Won't do: ‹reason›" | popover |
| Delete (⌘⌫): "Delete #‹n›?", "Delete"; on a board the stop words, "The card stays in the board's journal." and "Stop and delete" or "Delete"; in a discussion "This ends the discussion." | •••, the # menu, the key; popover |
| After Delete the page shows "Select a task" | main pane |
| Title, whole, on as many lines as it needs; click or ↩ edits it, ↩ or a click outside saves, Esc cancels; error under it: "Title must not be empty", "Title must be one line", "Title must be at most 200 characters" | under the header |
| Buttons of the ways; the main one is filled; the tooltip has the longer words | under the title |
| Status: menu Todo, Idea, Not now, Done (and Won't do on a Won't do task); S opens it; plain text "In progress" while somebody has the task. This menu is also the way to open a closed task again | property row |
| Priority: "!! High", "Normal", "↓ Low"; P opens it | property row |
| Tags: one field, hint "Tags — comma-separated words"; errors "A tag must be one word of letters, digits, - _ . or /", "A tag must be at most 32 characters", "A task takes at most 10 tags" | property row |
| Note: "Add a note" while it is empty, then a field "Note — progress or result, from you or an agent"; the label stands on the first line of the text | separate form after the description |
| Description, drawn from Markdown (tables, code, diagrams); web links open the browser; `#n` opens the task; `card #n` opens the card | body |
| "Edit" (E) changes the description into a text field with the cursor at the end; "Done editing" (E) goes back; both only when there is a description | right of the word Description |
| Empty description: the field "Description — markdown" stands open. One Description heading stays above it. The first autosave keeps the caret in the field. Typing d continues the description and leaves the task status unchanged | body |
| Online, fields save 600 ms after the last key or when focus leaves. Save appears for an unsent edit | page |
| Links · ‹N›: rows "#‹n› ‹title›" with "blocked by · done", "blocks · …" or "relates to · …" and the status icon; click opens that task; row menu "Remove link" | body |
| "Link" (+) opens the field "Link a task — blocks #3, blocked by #5, relates #7"; ↩ adds and closes it; error "Write a link as blocks #3, blocked by #5 or relates #7", also for a task that does not exist, a link to itself, and more than 20 links | right of the word Links |
| Wiki pages that the title, description or note names: "‹title›", "Wiki · ‹project›"; click opens the page; no Remove | in Links |
| Sessions of the task (discussion, owner, last owner, maker): "‹title›", "Session · ‹state›" or "Session · closed"; click opens the session or its run; no Remove | in Links |
| Cards · ‹N›: cards of the task with state and icon; the first can be "Made from this task · ‹state›"; click opens the card; a card that cannot open is off; row menu "Detach", not on the card made from the task | body, only when there is one |
| Attachments · ‹N›: title or path with "worktree", "image", "artifact" or "link"; row menu "Remove attachment" | body |
| Click on an attachment: a web link opens the browser; Markdown, Mermaid and HTML open the docs viewer; an image opens Preview; another file opens the editor | body |
| Attachment field "Drop files, paste a link, or @ a file": ↩ adds a path or a URL; drop files from Finder; @ in the empty field opens the file picker; a dropped web link fills the field. In a workspace of another computer a dropped file is refused: "This field takes files of the other computer. A file of this Mac can't be dropped here." | under Attachments |
| Attachment errors under the field: a file outside the first folder of the workspace, a folder, more than 20, a bad path | under Attachments |
| Owners: lanes of who had the task (you, other people by name, sessions, runs; the last 8), each step with "created", "Start agent", "claimed", "released", "done", "taken back", "stopped", "won't do", "sent to a board", "returned" or "failed → back" in red, and the time; tooltip with who, how and when; click or ← → ↩ opens the session or run; it folds | end of the page, from two steps |
| The page does not show who made the task, and it does not show when it was made or changed, except as the first step in Owners | page |

## Ways to go on, by state

| Today | Place |
|---|---|
| Todo, Idea: "Start agent" ⌘↩ (main), "Discuss" T, "Send to board" F | ways |
| Not now: "Send to board" only; to start an agent, change Status first | ways |
| Discussion with no agreed text: "Open discussion" ⌘↩ (main), "End discussion" X | ways |
| Discussion with an agreed text: "Open discussion" ⌘↩ (main), "Start work here" N, "Send to board" F, "Keep in backlog" X | ways |
| On a board: "Open card" ⌘↩ (main), "Return to backlog" X; with the Factory off only "Return to backlog" | ways |
| In progress, session open: "Open session" or "Open run" ⌘↩ (main), "Take back" X | ways |
| In progress, session closed: "Start agent" (main), "Send to board", "Take back" X | ways |
| In progress by the user: "Start agent" (main), "Send to board", "Release" X | ways |
| In progress by an agent that is not a Clubmate session: "Take back" X | ways |
| Done, Won't do: no ways | ways |
| "Send to board" is not there when the Factory has no board | ways |
| Take back: the user has the task and it stays In progress; it does not stop the session. Release: the task goes to the status it had before. No question for either | ways |
| A session that closes gives its task back: the status before the start | automatic |
| When an agent writes the agreed text, it goes above the user's text as "Agreed on ‹date›"; the user's text stays | description |

## Discussion card in the Agents chat

| Today | Place |
|---|---|
| "#‹n› is updated" with "Start work here" ⌥1, "Send to board" ⌥2, "Keep in backlog" ⌥3 | above the composer of the discussion |

## Forms

| Today | Place |
|---|---|
| Start agent: "Start agent on #‹n›"; Agent (button "‹agent› · ‹model or Default› ⌄"); Mode, "Last used" first; Where: "this worktree" or "a new worktree · ‹branch›"; Prompt: a summary (for example "description, 1 link, 1 file", or "the title") with "Edit", which opens the whole text; "The session owns #‹n› until it ends or you take it back."; "Cancel", "Start" | sheet |
| Agent control: columns Agent, Model, Effort; "can't run here" on an agent that is off, with the reason below; "Models and efforts as ‹agent› reported them in its latest session." or "‹agent› hasn't run here yet, …"; "Use ‹agent›'s defaults" when a model or an effort is picked | popover in the sheet |
| Discuss: "Discuss #‹n›"; Agent; Where; "Start with" with the hint "What would you like to discuss? (Optional)"; "‹agent› reads the task and asks you. It changes no files until you agree."; "Cancel", "Discuss" | sheet |
| Send, one board: "Send #‹n› to ‹board›?", Includes, First step, "The board takes over the task. You can return it to the backlog.", "Cancel", "Send" | popover on the button |
| Send, more boards: "Send #‹n› to a board", a radio for each board with "First step · ‹step›", "Send to ‹board›" | popover on the button |
| Send, long text: "The card gets the first ‹n› of ‹m› characters … and a link to the full task." | same form |
| Send to a board that is gone: "this board is gone: open Send to board again" | error banner |
| End discussion: "End the discussion of #‹n›?", "The description is unchanged. The task stays in ‹status›.", "The chat stays in Agents, under Closed.", "End discussion" | popover on the button |
| "Keep in backlog" and "Start work here" run at once, with no question | button |
| Return: "Return #‹n› to ‹status›?", the stop words with "The task stays open.", "What is written so far stays on the branch ‹branch›.", "Stop and return" or "Return" | popover on the button |
| New task: "Title" with the cursor in it, "Description (Markdown)", Priority, Status, "Agents pick up Todo tasks; Idea and Not now wait for you.", "Cancel", "Add"; the new task is selected and the list scrolls to it. The same open form follows a slow reply while the connection stays up. Leaving, reopening, starting another draft or replaying after reconnect does not move the page. The sheet opens without a connection too, and the text in it stays after a restart of the app, the core or the plugin | sheet |
| A form that is slow to come: after 0.4 s the sheet opens with a spinner; Esc closes it | sheet |
| A form that cannot open, or that goes away without a press of its own button: the sheet closes and a banner says why: "The task moved on: this is not possible any more", "The task is gone", "Can't open the form: ‹reason›" | banner of the window |
| In each form ↩ sends and Esc closes; a click outside closes a popover. From the row menu each form is a sheet | sheet, popover |

## Empty, loading, failed, changed

| Today | Place |
|---|---|
| No tasks: "No tasks yet" | sidebar |
| No tasks: "Nothing in the backlog"; "Tasks are ideas and todos, for you or for an agent. Start agent hands a task to a session; it owns the task until it ends or you take it back." (in Home: "… outside your projects, …") | main pane |
| No tasks: field "New task" with "Add"; "A task moves through" Idea → Todo → In progress → Done; "or parks in" Not now "· In progress is owned by you or a session" | main pane |
| No match: "No tasks match" | sidebar |
| No task selected, or the selected one was deleted elsewhere: "Select a task" | main pane |
| Loading: blank, then a small spinner, until the first drawing comes | each pane |
| A refused or failed action: a banner with the reason, for example "task #‹n› is already getting an agent or a card; try again in a moment" | banner of the window |
| Core slow or cut: the page draws at once from the copy on this Mac, also after a restart of the app; a page that this Mac never opened shows the spinner | each pane |
| Plugin stopped or crashed: a strip "‹plugin› crashed, restarting" or "‹plugin› stopped" with "Restart" above the last copy; the pages that this Mac has can still be opened | list and page |
| Changed since you looked: a field that you did not change takes the new value; a field that you changed and somebody else changed too is not written: the page says that the task changed, and your text stays in the field | page |
| A priority, a status or a title that was changed shows in the row and on the page when the core has it | list and page |
| No connection to the core: a changed Note and a new task wait in the panel "Queued" with "Undo" (`connection-and-queue.md`); each other change is refused with its reason | – |
| A task that an agent or the phone adds or changes redraws the lists; it does not move the selection | list and page |
| An agent session cannot use the page to change a task ("is the user's; agents use the backlog commands") | all actions |

## Where the view state lives

The server keeps no view state of Backlog. The list, the page and each form name their object in the route (`backlog.list`, `backlog.task`, `backlog.new`, `backlog.edit`, `backlog.start`, `backlog.discuss`, `backlog.ask`), and each action sends the id of its task.

| View state | Where on the Mac |
|---|---|
| Open task; open form | `Place` of the workspace in the storage of the app, so it is there after a restart |
| Search text and tag filter | the route of the list |
| Folded groups, extra pages of 100 | the list; memory of the app |
| Description in edit mode, link field, note field | the open page |
| Text that is not saved yet, picks in a form | one draft for each task; another task has its own |
| Versions of the note and of the agreed text | sent back with Save, so an old save is refused or merged |

## Differs between Mac and Companion

| Today | Place |
|---|---|
| Only on the Mac: edit tags | property row |
| Only on the Mac: add and remove a link | Links |
| Only on the Mac: add an attachment; open an image or a source file | Attachments |
| Only on the Mac: keys for each action | all |
| Only on Companion: dictation and the proposal of the sheet New | form |
| Only on Companion: owner or first line of the note in the row; "Added ‹when› by ‹who› · updated ‹when›" | row, page end |
| Only on Companion: "Reopen" and "Move to Todo" as buttons; the Mac uses the Status menu | page |
| Different start: a Mac Start always opens the form; on Companion the swipe and the row menu start at once with the defaults | row |
| Different fold: Not now starts open on the Mac and folded on Companion | list |

- In a workspace of another computer the hint of Attachments is "Paste a link or type a path on ‹computer›", and @ is a letter.
- A person who may only read sees the task as text: no fields, no Start, Send to board, Done, Link and no row menu. The page ends with "Edited by ‹name› · ‹time›" when somebody edited the task.
