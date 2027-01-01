# New Session

On touch devices a failed submission uses the shared danger ink.

Source: `plugins/agents/picker.go`, `firststart.go`, `firstrun.go`, `client/Companion/Plugins/Agents/NewSessionViews.swift`.

| Today | Place |
|---|---|
| New Session, agent and folder, home checkout or a worktree, missing or detached checkout | Title and picker |
| Search branches, more branches, create a worktree, change agent and model, default agent | Picker |
| Phone offer after the first turn: "Answer ‹Claude› on your iPhone" names the agent of the session | First start |
| Tool call gate or unavailable agent, reason and alternative agent, install and sign in | Picker footer and first start |
| Task text, dictation, captured text, photos, videos and files, send, failed start with draft intact | Composer |
| Open an offline copy for the workspace or a folder and queue a first message | New Session |
| Start from a closed report, choose another folder, queue the first message or open an existing continuation | Report and New Session on iPhone and iPad |

## iPhone and iPad

| Today | Place |
|---|---|
| Close (×), and Card, Task or Session. A start from a report has neither: a swipe closes it | top |
| "New session with ‹agent› ⌄" over "in ⑂ ‹worktree or branch› · ‹Mac›". A long branch is cut in its middle. A tap opens the settings; it is off while a message goes out. At accessibility text sizes on an upright iPhone or iPad the title stands above the field and wraps; in landscape it stays in the bar, one line for the agent and one for the place | title |
| Queued starts with Undo, a refused start with its reason, Copy and Dismiss; the name of the source report; the note of the agent ("Codex installs when you send"); an upload error | above the field |
| One row: mic (absent when Voice input is off), "+" with Photos or Videos and Files, the field with the keyboard open, Send; 12 pt to the edge of the screen. On a wide iPad the photo glyph "Attach" stands in place of "+". No voice mode here, since there is no session yet | bottom |
| Attached photos, videos and files, each with remove | above the row |
| One line: why Send is off (the folder is gone, the agent cannot run here, no connection for an upload), "Message not sent. Send the updated draft.", or "The new session includes this report." | under the field |
| Settings: Worktree; Agent, then Model, Mode and Effort when the agent has them; Done | sheet on the iPhone, popover under the title on the iPad |
| Worktree: search, worktrees of each repo ("home", "missing"; a missing one is off), New branch “‹text›”, branches with no worktree ("+ worktree"). A pick closes the settings | page of the settings |
| Agent: every agent with its state; one that cannot run here is off. Search with more than eight agents | page of the settings |

After Done and after the pick of a place the cursor is in the field again. The field stays on during an upload. When the text, a file or a choice changes meanwhile, nothing is sent: the draft stays and the line asks to send it again. A second press on Send starts no second session.

Send closes the sheet and opens the page of the new session as soon as the queue has the message, before the Mac has made the session. When the form is a page (⌘N), the page of the session takes its place, so Back leads to the list. When the Mac refuses the start, the page from before comes back with the reason, and the message stays in the queue. A form that continues a report, and a form with no connection, stay open and wait.

New opens the session, task or card form for the workspace where the user tapped New. Session and task forms use the local copy after a disconnect. The first message and the new task use the shared queue. Cancel returns the draft. Opening a closed report online saves its New Session form for that run. Disconnect before tapping New Session for the first time. The form shows the source folder and accepts a first text message in the same queue. Undo restores the draft to that run, even if another run has the same source. Uploading new files and creating a card need a connection.

At accessibility text sizes the field grows only up to the title, or up to the bar in landscape, and then its text scrolls. It keeps two lines, or one when two would cover "New session with ‹agent› ⌄" and on a phone in landscape. When the hint "What should the agent do?" does not fit there, the empty field says "Describe the task", and in a field of one line "Message". When a long place does not fit above two lines, it goes under the field and a scroll shows it; "New session with ‹agent› ⌄" stays in view. The title takes its other place after a rotation; while the settings are open it waits until they close.

On a phone in landscape the New sheet uses less vertical space around the tabs. The new session editor shows one line and scrolls longer drafts. Attach and Send align with the centre of the text line. At maximum text size, rotate the phone, reopen the draft and edit it. Check that both 44 pt buttons stay entirely above the keyboard suggestions after each change. Rotating back restores the taller editor and keeps the text.

The session draft keeps the checkout, branch, agent, model, effort, mode, text and files. Switching forms, reopening New and undoing a queued start restore those choices. Tool call gates follow the selected agent. Adding a task closes New and opens the task.

On the Mac, Esc throws the session draft away with its unfinished uploads: a file that arrives later goes nowhere and shows no notice. Going to another session keeps the upload, and the file arrives in the draft that it was added to.

If another device has already continued the report, Open Session takes you there. The second message and its attachments stay in Report draft. Opening the existing session sends nothing.

On upgrade from Companion 1.3, Before the update opens once. Copy and Dismiss work on the saved entries. Old problem reports also keep their attachments for Save to Files. They stay in More until dismissed. A graph answer includes the run, node and decision. Recovered entries cannot enter the send queue.

## Mac

⌃⌘N or the + menu opens New Session as a sheet with the title, the message field and one row of chips: the place, the agent, then Model, Mode and Effort when the agent has them. Each chip has the look of the chips in the chat composer (`ChipLabel`, `ComposerChipView.swift`) and shows the label of the choice, never its id. A long place name is cut at its end and has the full path as a tooltip; the chips wrap in the space beside Attach and Send, which stand together at the bottom right. The place chip opens the picker of the app (`FuzzyPickerList`) with folders, worktrees, branches and "New branch ‹name›". A worktree whose folder is gone is faint, and a press says why it cannot be used. Send closes the sheet and opens the page of the new session as soon as the queue has the message, before the core has made the session. When the start is refused, the page from before comes back and the message stays in the queue. A form that continues a report, and a form with no connection, wait as before. Source: `client/Clubmate/SDUI/NewSessionOptions.swift`, `ComposerView.swift`.

On Mac, connect with the workspace open. Without visiting New, disconnect and press ⌘N. Repeat with a fresh workspace and choose **New session in worktree** from ⌘K. Both paths use the forms from `agents.offline`. The folder, checkout, branch, agent and available model, mode and effort choices come from the cached form.

When the selected session uses a linked worktree, the offline index also includes that checkout. After reconnect, the queued session starts in that checkout. The repository root and linked worktrees have separate drafts.

Files that could not be attached have their lines at the foot of the sheet, with ×. The chips show the names of the agent, model, mode and effort ("Codex"), never an id. A guest sees the name of a folder, not its path. Esc drops the files too, also one that still uploads.

Hand off on iPhone and iPad: the title "New session" is in the bar, and the picked values are in the accent colour. For a pointer the title is "Hand off to a new session".
