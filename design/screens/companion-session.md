# Session (chat), iPhone and iPad

The phone opens `agents.session` for the session in the local navigation stack. The same renderer handles `agents.aside` and `agents.beside`. The workspace owns the voice call. Leaving a page closes its screen subscription and keeps the call.

Materials uses caption ink. A file from another device needs an upload reference.

Sources include `client/Companion/Plugins/Agents/SessionDetailView.swift`, `MaterialsView.swift`, `AskDocViews.swift`, `ComposerView.swift` and `client/Companion/SDUI/AgentNodes.swift`.

| Action or state | Place |
|---|---|
| Title in one line and under it the status glyph in its tone, the state, the place and the time of the turn ("Running · shop · 2 min"). A part that does not fit the line is left out whole, from the end; Session details has all of them | System bar, between Back and Voice on, •••, Materials. In the centre on the iPhone, at the left on the iPad. It never hides on scroll. |
| Session details, with the whole title first | A tap on the title, always. How full the context is stands only here (the bar in warning ink near the handoff or the end of the window). |
| Badges: Needs you or what it asks, error, landing, review, "‹n› open", "Ungated", countdown of held answers | First row under the bar, only when there is one. |
| Card and step, AFK, notifications, access and, after a jump from another section, that section. Two lines at most | Next row under the bar, only when there is one. An older Mac sends no such field: then the whole `meta` line stands here. |
| Buttons of the header: Reviewed, Open review, the repos pill, and Stop only in a session with no ••• | Next row, only when there is one. |
| Space between the rows and the chat: a line under the last row, then the text of the chat fades in over 14 pt. With no row the chat goes under the bar | Top of the transcript. |
| The chat goes on under the field, the cards and the rows over the field, to the end of the screen. It fades there, so the words under the field stay readable. At its end the last message stands over them and is not faded, also when the queue is scrolled | Bottom of the transcript. |
| The rows hide while the user types on a landscape iPhone, or on any device when a message waits in the outbox | Under the bar. |
| Read an earlier message | Show earlier messages in the transcript. The client asks for another page with ui.rows. |
| Rewind | Long press on a message with a rewind point, then confirm. The returned words appear below the draft. |
| Queue of messages for the agent: words, order, buttons and states as on the Mac (`agents-session-mac.md` § Queue above the composer) | Above the composer, over the rows of messages that wait on this device ("Undo"). The whole row, 44 pt high, opens the message; the arrow stands at the right. Buttons of your own message stand at the right on an iPad, else under the text. On an iPhone "→ agent" is only in the open row; "After the tool call" stays in the closed one. Opening a message keeps the keyboard and the draft. |
| Height of a question or a permission of this session | At most 60% of the chat with the keyboard closed; a short card takes only its own height. Its text scrolls, and the row with the answers under it stays in view, also over the keyboard. While the text continues, a soft edge of 24 pt stands over that row. The field "Your own answer" stays in view as it grows. The queue under the card keeps one message in view and scrolls apart from the card. When the height is too small for the row and one line of text (an iPhone on its side with the keyboard, the largest text with the keyboard), the whole card scrolls. |
| Height of the other cards and rows between the transcript and the composer | At most 45% of the chat, and less when two lines of the chat would not stay in view over them (counted with a field of one line), then it scrolls as one area. It never gets less than one row (56 pt, or 45% when that is less). A longer draft takes its place from the chat, not from this area. With the keyboard open the chat is lower, so the area is too. An open message shows 7 lines, fewer with the keyboard, then its text scrolls. |
| Width on the iPad | The transcript, the cards, the queue and the field stand in one column in the middle: 780 pt, or the pane without 28 pt at each side when that is less. Text of the agent is at most 80 characters wide, from the left edge of the column. |
| An agent may already have received the message | The server row above the composer offers Send again and Remove. It has no automatic retry. |
| Cancel a message waiting on this device | Queue row above the composer. The shared outbox returns the draft. |
| Needs you with a question document | The embedded document sends the answers. On success the queue shows the next decision. |
| Recover an interrupted answer | Select and copy the draft under its cancelled question on this device. A repeated question opens blank. Answered questions show only the result. |
| Answer a question without a connection | Draft fields and choices stay editable. Instant answer rows, Send and Skip are disabled. The notice explains why Send is unavailable. Reconnecting keeps the answer until you send it. |
| Read and answer an Ask Document | Open on the question card. The document has a count, next question and Send answers. At large text sizes the count can occupy its own line. |
| Resume a question | Reopen the chat to recover picks and Other text. Ask in a doc in the card sends the current answers with the request. |
| Answer a document offline | Leaving the field keeps the answer on this device. After reconnect, tap Send for the draft, then Send answers when ready. |
| Undo a queued document comment | The comment returns to its block. Tap Send or reopen the comment and tap Save, even without editing it. Saving the same queued or accepted comment creates no duplicate. |
| Voice in an aside | Dictation, the call and its controls use the side session. |
| Rotate an iPhone while typing | In landscape the session header hides while the keyboard is open. The editor scrolls the active line into view. The caret, Attach and Send stay above keyboard predictions. Check four lines at Large and two at accessibility XL and maximum, including a restored draft. Rotate back and check all line breaks. |
| Type while a message waits offline | The scrollable queue uses the space above the editor. Undo sits at the top of each row. The row identifies the offline computer, so the duplicate copy status hides while typing. In iPhone landscape the navigation bar also hides when the queue is present or the offline status uses an accessibility size. Drag the queue to dismiss the keyboard and see more rows. At accessibility sizes the active field on a narrow phone shows the line with the caret, also in portrait. Check one and two queued messages, then reconnect and check the newer draft. |
| Navigate an iPad session with a keyboard | Type green grape. Control-H opens the list. Return with Control-L. At the start of the line Control-K focuses the transcript. Control-J returns to the composer. Repeat with Option-Command and the corresponding arrows. Verify the complete draft after each move and relaunch. |
| Resize an iPad chat across the single-column boundary | Place the caret inside a four-line message. Change between a 375 pt window and full width. Type after each change without tapping the editor. Text goes at the same insertion point. Select the last three letters of `melon` with Shift-Left three times. Resize and type X without tapping. Check for `meX` in both directions. Repeat offline after relaunch with a queued message. The queue stays separate from the new draft. |
| Send from the iPad keyboard | Command-Return, Session → Send and the Send button use the current draft and attachments. A second press on an empty field sends nothing. Escape leaves the text intact. |
| Read blocks with a keyboard | Control-K starts on the newest block. Check the marker with j/k, arrows, gg and G. Use h/l or Return to fold, Command-C to copy, Space or Shift-Space to page. On a wide iPad a closed group shows up to three actions; with more, the marker also stops at "Show all ‹n›". |
| Jump across history pages | In a 90-turn chat, one gg loads earlier pages until the first prompt and its marker are visible. A new reply leaves the marker there. G during loading cancels the jump and stays on the newest block. |
| Use transcript shortcuts | ? or Command-/ opens Transcript Keys. After Done, i, a or gi returns to the draft. g shows the session shortcuts. 1–3, y and n apply only to the pending permission. |
| Stop while a turn runs, also while the session waits for the user (permission, question). A tap asks "Stop ‹agent›?": "The current turn ends now. The session stays open for your next message." and Stop; a tap beside it changes nothing. The text and the attachments of the draft stay. Grey when the computer is not connected; not there with no turn. The question points at the control that asked | Wide iPad: button with a square in the header, before ••• and Materials. iPhone and narrow iPad: first in •••. Never in both, and never above the field |
| Stop of an aside, with the same question, also while the aside waits | its header, before Full page or Beside |
| Stop from the keyboard: ⌘. from the list, the transcript and the field; Session menu › Stop. It opens the same question | iPad |
| Chat beside a wiki page | no Stop |
| A review of this session is open on the Mac: the badge "Review ‹n›/‹m› · ‹k› comments", and the Review card with its comments. No "Open review", in the header or on the card | header, transcript |
| Voice on (while a call runs, iPhone) | header |
| Asides pill (two or more asides); opens the list of asides | header |
| Banner for a request that waits in another place | under the header |
| Ask a person (first, when the workspace lets you ask one): opens the form as a sheet, without a quote | ••• |
| Back to the card (a card's session) | ••• |
| Hand Off to New Session: opens the sheet Hand off to a new session, the same as on the Mac (`agents-session-mac.md`); grey with the reason under its name when the session can't be handed off now. In a window under 375 pt with large text the button of the sheet stands under the form, so "Hand off anyway" is not cut. An app from before the sheet hands off at once, to the same agent | ••• |
| Handoff chain, or Earlier session | ••• |
| All other entries of the Mac session menu (`agents-session-mac.md` § Session menu): the phone draws the `titleMenu` of the same header. Each entry has its icon. Archive Task or Restore stands under Session Settings, and Close Session is last under its own line, not red. With an older Mac there are no icons and Session Settings is last | ••• |
| Materials | Button at the right of •••, amber dot while something waits. It opens `materials.md`. Not there while the session has no materials; it comes with the first one. |
| Time and Tokens of this session | ••• |
| Session Settings, under a line, before the entries that end the session: Mode, then each picker of the composer: Model, Effort, options of the agent, and in a session with no parent Finish, Handoff (Off, After landing, Over ‹250k›, Either) and AFK. For the owner then Agent roles: a sheet "Agent roles" with "Change these roles in Settings › Agents on ‹computer›." and a row for new sessions and each role; it only reads. Disabled when the computer is not connected | ••• |
| Ask aside, Ask a person, Copy, Share on a message; Ask aside or Open aside on an option | long press |
| One row, in this order: mic (dictates into this field), wave button (starts voice mode), Attach (photos, videos, files), the field, Queue or Send | composer |
| Wave button "Start voice mode": only for a session that exists, while no call runs and the Mac allows it (Voice input on, Dictation only off). New Session has none | composer |
| What is missing to send (hint, caption); a suggested prompt that a tap puts in the field; the attached files | composer |
| Cards that wait for the user: permission (Always allow and Always reject only with the right admin), question, ask doc, connect a repo, land request (review, Not now) and land choice, open items (No to all with Undo, Later, Send); "answer on the Mac" for what the phone cannot answer | above the composer |
| Row of answers of a question: Ask in a doc at the left; "Skip ends the turn", Skip and Send at the right. In a narrow card the words stand over the row, and at large text Ask in a doc is only its icon. With no connection the buttons are off and "Connect to send answers." stands over them | in the card, pinned |
| Row of answers of a permission: Allow once, under it Always allow and Reject; in one row on an iPhone on its side, one under another at the largest text. The words for the first permission stand under the command | in the card, pinned |
| Words of the empty field: "Queue a message" while a turn runs and the message would wait, also with an open question; "Answer ‹agent›" when the turn ended with a question. The same as on the Mac | composer |
| Already answered for four seconds when another client answers the docked question or permission request. A rejected answer keeps its inline error and keyboard focus so it can be corrected here. If another device answers after that error, this device shows the notice. A successful local retry shows no notice here. The next question stays usable. | above the composer |
| Couldn't refresh with Retry; a queued message with cancel; queue notes with dismiss | above the composer |
| Closed session | No message field. "The session is closed; its transcript stays readable." with "Hand off to a new session" or Reopen, and under it, at the right, a mic. This mic starts the assistant; it does not dictate. With Dictation only on the mic and its row are absent. |
| Closed report | Opening the report online also saves the form for this run and folder. New Session can open it for the first time offline. Offline Send queues the first message. Undo restores it to this form. If it has an open continuation, Open new session opens that chat. The Report link in the chat returns to the original run. |
| Closed session with a continuation | "Continued in a new session · ‹state›" with "Open new session", and under it, at the right, an assistant mic. With Dictation only on the mic and its row are absent. |
| A session with no composer (no right to prompt, or not loaded) | An assistant mic alone under the chat, at the right; with Dictation only on no row at all. |
| Started by (opens the parent); Reviewed (button) | start and end of transcript respectively |
| Group of calls: on the iPhone and a narrow iPad one row "‹n› actions" with the last or the running call; a tap opens it. On a wide iPad no header: up to three calls stand alone, more are the first three and "Show all ‹n›" / "Show less", with "‹n› failed" and "Running" for the hidden ones and a red border when a hidden call failed | transcript |
| Words between backticks in the title of a call are drawn as code | transcript |
| Tool call: icon, title, change counts, status; a tap unfolds the text (diff, terminal, text), "Output truncated", then the buttons Stop, Open (document), Show all (the whole output in the sheet Output on the device). The buttons of the editor are on the Mac only. No text and no buttons: no chevron | transcript |
| "Full diff" as plain text under a diff of more than 12 lines: opens the sheet Diff on the device | unfolded tool call |
| Offer of an agent to open a file, places or a review, or to change the editor: one quiet line in every state, "Offered on the Mac" and what was offered ("Open total.go", "Another editor for files"), with no name of an editor | transcript |
| Offer of an agent (place, worktree, terminal, secret, browser): a card with "offer", the text, the detail and "‹button› · On the Mac"; the button does nothing. After use: one line with the time; gone: the reason | transcript |
| Show earlier rows; docs that wait for an answer; Repos card with its actions and Archive; Working; held round (opens its run) | transcript |
| Result page of a finished session, folds to the transcript | instead of the transcript |
| Loading; Couldn't Load the Transcript with Try Again; No Messages Yet | centre |
| Aside: Forked from; Full Screen, Beside, Close Aside; Send back and Keep; full screen also the strip "The parent asks" with its options | sheet, column or full screen |
| Failed session: the reason and one way out: Sign in, or Hand off to a new session (opens the sheet; only when the agent cannot resume the session), or Retry. "Handoff not finished" with Retry | under the header, part of the same node as on the Mac |
| Stopped by a usage limit: "Stopped by the Claude 7d limit · resumes ‹time›", Continue now, Don't continue. Hand off | the same place |
| An agent asks for another agent: the card of the Mac, only for the owner | above the composer |
| Offline answers and permissions | The control is disabled with the reason. Messages can wait in the outbox. Uploading new files requires a connection. |
| Attachment uploading | The field keeps its text, the keyboard and the caret, and takes more text and more attachments. Only Send and the row of attachments wait. When the upload fails, the reason stands under the field and the attachment stays. A file over the limit of a message, or one that cannot be read, is not attached, and its name and the reason stand there too. |

When a permission has a generic heading and no command, the chat shows its distinct description before and after the decision. An explicit command keeps the code block.

A person without the right to prompt agents sees no message field. A person who only lacks the team key keeps it, and Send says "Sending a message needs the team key."
