# New Session

On touch devices a failed submission uses the shared danger ink.

Source: `plugins/agents/picker.go`, `firststart.go`, `firstrun.go`, `client/Companion/Plugins/Agents/NewSessionViews.swift`.

| Today | Place |
|---|---|
| New Session, agent and folder, home checkout or a worktree, missing or detached checkout | Title and picker |
| Search branches, more branches, create a worktree, change agent and model, default agent | Picker |
| Phone offer after the first turn: "Answer ‹Claude› from your iPhone when you step away." names the agent of the session | First start |
| Tool call gate or unavailable agent, reason and alternative agent, install and sign in | Picker footer and first start |
| Task text, dictation, captured text, photos, videos and files, send, failed start with draft intact | Composer |
| Open an offline copy for the workspace or a folder and queue a first message | New Session |
| Start from a closed report, choose another folder, queue the first message or open an existing continuation | Report and New Session on iPhone and iPad |

## iPhone and iPad

New opens the session, task or card form for the workspace where the user tapped New. Session and task forms use the local copy after a disconnect. The first message and the new task use the shared queue. Cancel returns the draft. Opening a closed report online saves its New Session form for that run. Disconnect before tapping New Session for the first time. The form shows the source folder and accepts a first text message in the same queue. Undo restores the draft to that run, even if another run has the same source. Uploading new files and creating a card need a connection.

On a phone in landscape the New sheet uses less vertical space around the tabs. The new session editor shows one line and scrolls longer drafts. Attach and Send align with the centre of the text line. At maximum text size, rotate the phone, reopen the draft and edit it. Check that both 44 pt buttons stay entirely above the keyboard suggestions after each change. Rotating back restores the taller editor and keeps the text.

The session draft keeps the checkout, branch, agent, model, effort, mode, text and files. Switching forms, reopening New and undoing a queued start restore those choices. Tool call gates follow the selected agent. Adding a task closes New and opens the task.

On the Mac, Esc throws the session draft away with its unfinished uploads: a file that arrives later goes nowhere and shows no notice. Going to another session keeps the upload, and the file arrives in the draft that it was added to.

If another device has already continued the report, Open Session takes you there. The second message and its attachments stay in Report draft. Opening the existing session sends nothing.

On upgrade from Companion 1.3, Before the update opens once. Copy and Dismiss work on the saved entries. Old problem reports also keep their attachments for Save to Files. They stay in More until dismissed. A graph answer includes the run, node and decision. Recovered entries cannot enter the send queue.

## Mac

⌃⌘N or the + menu opens New Session as a sheet with the title, the message field and one row of chips: the place, the agent, then Model, Mode and Effort when the agent has them. Each chip has the look of the chips in the chat composer (`ChipLabel`, `ComposerChipView.swift`) and shows the label of the choice, never its id. A long place name is cut at its end and has the full path as a tooltip; the chips wrap in the space beside Attach and Send, which stand together at the bottom right. The place chip opens the picker of the app (`FuzzyPickerList`) with folders, worktrees, branches and "New branch ‹name›". A worktree whose folder is gone is faint, and a press says why it cannot be used. Send closes the sheet and opens the page of the new session as soon as the queue has the message, before the core has made the session. When the start is refused, the page from before comes back and the message stays in the queue. A form that continues a report, and a form with no connection, wait as before. Source: `client/Clubmate/SDUI/NewSessionOptions.swift`, `ComposerView.swift`.

On Mac, connect with the workspace open. Without visiting New, disconnect and press ⌘N. Repeat with a fresh workspace and choose **New session in worktree** from ⌘K. Both paths use the forms from `agents.offline`. The folder, checkout, branch, agent and available model, mode and effort choices come from the cached form.

When the selected session uses a linked worktree, the offline index also includes that checkout. After reconnect, the queued session starts in that checkout. The repository root and linked worktrees have separate drafts.
