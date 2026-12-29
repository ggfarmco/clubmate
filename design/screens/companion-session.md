# Session (chat), iPhone and iPad

The phone opens `agents.session` for the session in the local navigation stack. The same renderer handles `agents.aside` and `agents.beside`. The workspace owns the voice call. Leaving a page closes its screen subscription and keeps the call.

Materials uses caption ink. A file from another device needs an upload reference.

Sources include `client/Companion/Plugins/Agents/SessionDetailView.swift`, `MaterialsView.swift`, `AskDocViews.swift`, `ComposerView.swift` and `client/Companion/SDUI/AgentNodes.swift`.

| Action or state | Place |
|---|---|
| Title and status line | Header. Scrolling by hand uses the Wiki reading rule. The composer and request stay below the transcript. |
| Read an earlier message | Show earlier messages in the transcript. The client asks for another page with ui.rows. |
| Rewind | Long press on a message with a rewind point, then confirm. The returned words appear below the draft. |
| An agent may already have received the message | The server row above the composer offers Send again and Remove. It has no automatic retry. |
| Cancel a message waiting on this device | Queue row above the composer. The shared outbox returns the draft. |
| Needs you with a question document | The embedded document sends the answers. On success the queue shows the next decision. |
| Recover an interrupted answer | Select and copy the draft under its cancelled question on this device. A repeated question opens blank. Answered questions show only the result. |
| Answer a question without a connection | Draft fields and choices stay editable. Instant answer rows, Send and Skip are disabled. The notice explains why Send is unavailable. Reconnecting keeps the answer until you send it. |
| Read and answer an Ask Document | Open on the question card. The document has a count, next question and Send answers. At large text sizes the count can occupy its own line. |
| Resume a question | Reopen the chat to recover picks and Other text. Ask in a doc above the question sends the current answers with the request. |
| Answer a document offline | Leaving the field keeps the answer on this device. After reconnect, tap Send for the draft, then Send answers when ready. |
| Undo a queued document comment | The comment returns to its block. Tap Send or reopen the comment and tap Save, even without editing it. Saving the same queued or accepted comment creates no duplicate. |
| Voice in an aside | Dictation, the call and its controls use the side session. |
| Rotate an iPhone while typing | In landscape the session header hides while the keyboard is open. The editor scrolls the active line into view. The caret, Attach and Send stay above keyboard predictions. Check four lines at Large and two at accessibility XL and maximum, including a restored draft. Rotate back and check all line breaks. |
| Type while a message waits offline | The scrollable queue uses the space above the editor. Undo sits at the top of each row. The row identifies the offline computer, so the duplicate copy status hides while typing. In iPhone landscape the navigation bar also hides when the queue is present or the offline status uses an accessibility size. Drag the queue to dismiss the keyboard and see more rows. At accessibility sizes the active field on a narrow phone shows the line with the caret, also in portrait. Check one and two queued messages, then reconnect and check the newer draft. |
| Navigate an iPad session with a keyboard | Type green grape. Control-H opens the list. Return with Control-L. At the start of the line Control-K focuses the transcript. Control-J returns to the composer. Repeat with Option-Command and the corresponding arrows. Verify the complete draft after each move and relaunch. |
| Resize an iPad chat across the single-column boundary | Place the caret inside a four-line message. Change between a 375 pt window and full width. Type after each change without tapping the editor. Text goes at the same insertion point. Select the last three letters of `melon` with Shift-Left three times. Resize and type X without tapping. Check for `meX` in both directions. Repeat offline after relaunch with a queued message. The queue stays separate from the new draft. |
| Send from the iPad keyboard | Command-Return, Session → Send and the Send button use the current draft and attachments. A second press on an empty field sends nothing. Escape leaves the text intact. |
| Read blocks with a keyboard | Control-K starts on the newest block. Check the marker with j/k, arrows, gg and G. Use h/l or Return to fold, Command-C to copy, Space or Shift-Space to page. On iPad a collapsed group shows up to three actions. |
| Jump across history pages | In a 90-turn chat, one gg loads earlier pages until the first prompt and its marker are visible. A new reply leaves the marker there. G during loading cancels the jump and stays on the newest block. |
| Use transcript shortcuts | ? or Command-/ opens Transcript Keys. After Done, i, a or gi returns to the draft. g shows the session shortcuts. 1–3, y and n apply only to the pending permission. |
| Stop | Session menu or Stop at the composer when the session offers it. |
| Voice on (while a call runs, iPhone) | header |
| Asides pill (two or more asides); opens the list of asides | header |
| Banner for a request that waits in another place | under the header |
| Ask a person… (first, when the workspace lets you ask one): opens the form as a sheet, without a quote | ••• |
| Back to the card (a card's session) | ••• |
| Handoff chain, or Earlier session | ••• |
| To Backlog (open items docked) | ••• |
| Archive Task… (a finished task across repos) | ••• |
| Turn into Items | ••• |
| Materials | Materials button with a waiting dot. Sheet in compact width, popover in regular width. Needs you, Decisions and Documents show counts. Show more expands past three decisions or two documents. Tap a decision or hold a document and choose Show in chat to find its row. A turn without text has its own document row. |
| Time and Tokens of this session | ••• |
| Session Settings, Session Info, Refresh, Close Session… | ••• |
| Ask aside, Ask a person…, Copy, Share… on a message; Ask aside or Open aside on an option | long press |
| Attach (photos, videos, files), Queue, Send, dictation | composer |
| Voice mode; what is missing to send (hint, caption); a suggested prompt that a tap puts in the field; the attached files | composer |
| Cards that wait for the user: permission (Always allow and Always reject only with the right admin), question (with Ask in a doc), ask doc, connect a repo, land request (review, Not now) and land choice, open items (No to all with Undo, Later, Send); "answer on the Mac" for what the phone cannot answer | above the composer |
| Already answered for four seconds when another client answers the docked question or permission request. A rejected answer keeps its inline error and keyboard focus so it can be corrected here. If another device answers after that error, this device shows the notice. A successful local retry shows no notice here. The next question stays usable. | above the composer |
| Couldn't refresh with Retry; a queued message with cancel; queue notes with dismiss | above the composer |
| Closed session | The footer replaces the composer. It keeps dictation and offers Reopen when available. |
| Closed report | Opening the report online also saves the form for this run and folder. New Session can open it for the first time offline. Offline Send queues the first message. Undo restores it to this form. If it has an open continuation, Open new session opens that chat. The Report link in the chat returns to the original run. |
| Closed session with a continuation | The footer keeps dictation and shows the continuation and the action to open it. |
| Started by (opens the parent); Reviewed (button) | start and end of transcript respectively |
| Show earlier rows; docs that wait for an answer; Repos card with its actions and Archive; Working…; held round (opens its run) | transcript |
| Result page of a finished session, folds to the transcript | instead of the transcript |
| Loading; Couldn't Load the Transcript with Try Again; No Messages Yet | centre |
| Aside: Forked from; Full Screen, Beside, Close Aside; Send back and Keep; full screen also the strip "The parent asks" with its options | sheet, column or full screen |
| Failed session: reason and available actions such as Retry or Hand off to a new session | under the transcript |
| Offline answers and permissions | The control is disabled with the reason. Messages can wait in the outbox. Uploading new files requires a connection. |

When a permission has a generic heading and no command, the chat shows its distinct description before and after the decision. An explicit command keeps the code block.

A person without the right to prompt agents sees no message field. A person who only lacks the team key keeps it, and Send says "Sending a message needs the team key."
