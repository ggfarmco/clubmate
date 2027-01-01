# Ask document

Source: 68479776a, plugins/agents/askdoc_{page,card,view,hold,aside}.go and internal/askdoc.

| Today | Place |
| --- | --- |
| Waiting, progress and remaining questions, Open, Continue, next document | Session card, bar and page header |
| Outline, excerpts, open file, copy, figures and errors, links, comments on passages, reply to a remark | Document body |
| One or many choices, none, other, free text, note, skip remaining, ask aside and open existing aside | Question and passage controls |
| Ask a person (when the workspace lets you ask one), first: the form with the document and the selected text | Context menu of a question or passage; ••• on iPhone and iPad |
| Document note, Send, reject with reason, dismiss, Back and Next | Page footer and composer |
| Held answers, countdown, Undo, Send now, restore queued text | Session and document |
| Sent, changed, cancelled, withdrawn, replaced or dismissed, reopen, change and cancel change | Transcript record and document |

## The page on the iPhone and the iPad (`LiveAskDocument`, `AskAnswerBar`)

| Today | Place |
| --- | --- |
| Back, "Ask doc", microphone, ••• (Ask a person, Skip the rest, Not this approach; off when offline) | System bar. It never hides on scroll. |
| Title of the document, status line, questions, figures, text | Web page. The text runs under the top bar and under the answer bar. After the last line there is room for the bar and the rows over it. |
| Turn of the device | The text that was at the top stays at the top. |
| Answer bar, waiting: "3 of 5 answered", dots, ↓ to the next open question, Send answers (dim until all are answered; a press then goes to the open question, "↑ 2 left" in warning ink) | Opaque `surface1` with a thin `border` line, radius 30 pt, at least 60 pt high. iPhone: as wide as the page less 12 pt at each side. iPad: as wide as the text column, at most 780 pt. |
| All answered: "5 of 5 answered", Send answers in full green. "All 5 answered" or "1 skipped · Claude decides" on the iPad | Same bar |
| Sent: "✓ Sent", "Nothing else waits for you" or "Next waiting: ‹session›"; Done (iPhone) or Back; Next → when another waits. The iPad says "Sent · 5 answers · 1 comment" | Same bar |
| Change of sent answers: Cancel (⎋) next to Send answers | Same bar |
| Offline: "Connect to send answers."; the buttons of the bar are off, also ↓ and Done | Own row over the bar, with the ground and line of the bar, radius 22 pt |
| Messages in the outbox with Undo; a comment draft that was not sent, with Send, in place of the bar | Rows of the same look, over the bar or in place of it |
| Keyboard open: the answer bar and the draft row hide; outbox rows and the offline row stay | – |
| Large text (accessibility): two rows, radius 22 pt; "Send answers" at up to 75% of its size | Same bar |
| Rejected, cancelled or withdrawn document: no footer, so no bar | – |

The same page opens inside a decision (Needs you); there Back and Done do not close it.
Bars of all pushed pages: `page-bars.md`.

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

Text in a field that you have not saved stays on this device while you type: the answer field, Other, a question note, a comment and the document note. After Back, another session, the background or a kill, the document opens with the field open and the text in it. It is no answer: the count, the draft row and the agent do not see it. Save, Return and leaving the field save it, Cancel drops it, and Send answers and Skip the rest save it first. A pick in a single-select question drops the text of Other.

On Mac, Back in the header (click, ⌘[ or ⌥Q) saves the focused field before returning to the previous page, including offline. On Mac, Send answers first saves the pending answers shown in the document. If an edit fails, the draft stays on this device and the agent receives no final answer. This also applies to a document opened from a card or Needs you.

Change answers, Ask again and Answer here are not there for a person without the right to prompt agents. A person who only lacks the team key keeps them, and a press names the key.

After reconnect, selecting None of these in a multi-select question replaces the offline Other answer for that question once the server accepts the selection. A regular multi-select option keeps Other. A refused selection or a late reply cannot erase a newer edit.

On iPhone and iPad a long press (0.4 s) opens only the menu of the document; it stays above the answer bar. The page and the card name the agent of the session ("Codex"), not always Claude.
