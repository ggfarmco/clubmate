# Ask document

Source: 68479776a, plugins/agents/askdoc_{page,card,view,hold,aside}.go and internal/askdoc.

| Today | Place |
| --- | --- |
| Waiting, progress and remaining questions, Open, Continue, next document | Session card, bar and page header |
| Outline, excerpts, open file, copy, figures and errors, links, comments on passages, reply to a remark | Document body |
| One or many choices, none, other, free text, note, skip remaining, ask aside and open existing aside | Question and passage controls |
| Ask a person… (when the workspace lets you ask one), first: the form with the document and the selected text | Context menu of a question or passage; ••• on iPhone and iPad |
| Document note, Send, reject with reason, dismiss, Back and Next | Page footer and composer |
| Held answers, countdown, Undo, Send now, restore queued text | Session and document |
| Sent, changed, cancelled, withdrawn, replaced or dismissed, reopen, change and cancel change | Transcript record and document |

Open agents.askdoc with session and doc. The device keeps its page and position.
Saved picks and notes follow the document across devices. Only comment and note
can wait offline. A change of answers has a separate document id.

## Live actions

The document node is `ask:<session>/<doc>`. Send an operation with its
arguments on change (`ask`). Use submit (`comment`) for a passage comment
and tap (`note`) for a question or document note. The request id comes from
the action envelope. Send answers from the chat bar with its submit action
(`askSend`). An empty chat message cannot send answers.

For a comment, question note or document note the editor sends the original
field text in `previous`. Two additions from an empty field keep both texts.
Replacing or clearing a changed field fails. Retry the same request id to
recover a lost reply. The receipt check precedes the field check.

After Undo, open the comment on its paragraph. Save or Return submits the
restored text even if you have made no changes. Leaving the unchanged field
keeps the draft. Saving the same queued or accepted text creates no duplicate.
Return also works for a restored question note or document note.

Open `agents.materials` with `session`. The material action takes the item id.
A report stays on its turn and in Materials after reading. If the turn has no reply text, the report row is the target of Show in chat. A press on its
chat card or list item clears the waiting mark for the file in the workspace.
The destination is `docs.doc` with separate `path` and optional `anchor`.
For a decision or a message jump, use the returned row id in `ui.rows`
on the session transcript, including for rows above the live tail.

On Mac the Materials popover uses `agents.materials`. Select a document to open it. Use ⌥↩ to show its message in the transcript. Selecting a decision goes straight to its message. The transcript loads earlier rows when the message lies above the current window.

On Mac, each unsent comment and note has its own draft in the document. Comments use the document submit action. Question notes and document notes use the tap action. Both actions can wait in the queue. Cancel restores the draft. Answers use the change action and require a connection.

On Mac, Back in the header (click, ⌘[ or ⌥Q) saves the focused field before returning to the previous page, including offline. On Mac, Send answers first saves the pending answers shown in the document. If an edit fails, the draft stays on this device and the agent receives no final answer. This also applies to a document opened from a card or Needs you.

Change answers, Ask again and Answer here are not there for a person without the right to prompt agents. A person who only lacks the team key keeps them, and a press names the key.

After reconnect, selecting None of these in a multi-select question replaces the offline Other answer for that question once the server accepts the selection. A regular multi-select option keeps Other. A refused selection or a late reply cannot erase a newer edit.
