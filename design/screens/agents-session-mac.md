# Agents: a session (chat), Mac

Source: `plugins/agents/{view,transcript_view,transcript_groups,result_view,composer_chip,header_facts,object_menu,context_view,code_step,failure,compaction}.go`; `client/Clubmate/SDUI/Agents/`, `client/Clubmate/SDUI/{ComposerView,ComposerChipView,ComposerPaste,SessionHeaderRow}.swift`; `docs/shortcuts.md`. Read from the code before the chat moved to the route `agents.session`. `‹…›` is a value. The iPhone and iPad are in `companion-session.md`.

On `agents.session` the device keeps the draft, folds, scroll position and current page. The Mac remembers the first visible row and its offset for each computer, workspace and transcript. Scrolling near either edge loads the next page. **To the latest** returns to the live tail. A group of tool calls stays together. Large outputs have a preview and **Show all** loads the full file. After Rewind the device saves the returned text before it acknowledges receipt. For the first minute only the device that requested Rewind can acknowledge it. When delivery to an agent is uncertain, **May have been sent** offers **Send again** and **Remove** to the user.

| Before the move | Place |
|---|---|
| **Above the header** | |
| A repo child of a task: the task, the repo, its place in the landing order, previous and next repo (⌥↑ ⌥↓) | crumb |
| A reviewer that was opened from a session: back to that session | back bar |
| **Header** | |
| Status glyph, title ("New session" with none) | header |
| Words after the title: status, worktree | header |
| Badges, the most urgent first: needs you, asks, the failure, landing held, not checked by gates, review, open items | header |
| Review round: label of the round in place of the title | header |
| Repos of a task across repos (pill) | header |
| Reviewed (after a turn that waits for a look) | header button |
| Open review (⌘R), while a review is open | header button |
| Context ring: how full the context is; amber when near the limit | header |
| Details: Card, Step, Board, Activity with the start, Branch and worktree, Landing (place in the queue), Context, Handoff, Limits | popover of the ring |
| Materials groups waiting items, decisions and documents. A document offered without reply text has its own row in the transcript. | header button |
| Landing line: branch and the state of its landing | under the header |
| Installing the agent: a line with its size | under the header |
| **Session menu** (header, and a row of the list) | |
| Stop (⌘., only while it waits for you) | menu |
| Ask a person… (header only; first, when the workspace lets you ask one): opens the form without a quote | menu |
| Hand Off to New Session | menu |
| Open review (⌘R), Close reviews (asks first) | menu |
| Folder of the session, with the actions of the folder | submenu |
| Context or Transcript (⌘I), Time and tokens (⌥⌘I) | menu |
| Back to the card (⌘[), From ‹parent›, Forked from ‹session›, Handoff chain or Earlier session, Aside or Asides · ‹N› (⌘]) | menu |
| Notifications: the policies that are not on now | menu |
| Close Session (asks first when it stops work), Archive Task…, Restore, Delete Session (⌘⌫, asks first) | menu |
| **In place of the transcript** | |
| Node is missing or too old | whole page |
| Sign-in in a terminal: a line and the terminal; sign-in in the browser: a line and Cancel | whole page |
| Context: groups Instructions, Skills, MCP servers, Hooks, Subagents, Tools, Deferred tools; a row opens its text beside the list; a line with the context and the handoff; no log yet | page (⌘I) |
| Result alone, of a finished session: Show transcript with the number of turns, title, the result, open items, held round, repos, Earlier in this session, screenshots | page (⌥⌘R) |
| Chat column with no message yet: New chat in ‹branch›, the open file, three starters | chat column |
| A step of a graph that has not run: the steps and their states, Open run, New chat; the composer is off | chat column |
| **Transcript** | |
| Show ‹100› earlier · ‹N› left | first row |
| Aside: Forked from | first row |
| Your message: text, attachments, time; spoken in voice mode, with what was heard; from another session; findings of a gate | row |
| Message on its way ("Sending…") | last row |
| Rewind to Here…, with a question; the message goes back into the composer | context menu of your message |
| Answer: Markdown, links to docs, code, tasks and cards, doc cards, images, handoff text | row |
| ⌘C | Copy the selected text, including a draft under a cancelled question. With no selection, copy the focused block as Markdown. |
| Ask aside on selected text | row |
| Ask a person… on an agent message, right after Ask aside: opens the form with the selected passage, else the message | context menu |
| Long message: Show all ‹N› lines, Show less | row |
| Thought with its time, folds | row |
| Plan with done rows hidden, Show done | row |
| Tool call: title, status, body (diff, terminal, text), Show all, Open in ‹editor›, Full diff, Open output in ‹editor›, Open (doc), Stop (subagent) | row |
| Tool calls one after another: one line "‹N› actions: …", folds, with the number of failed ones | row |
| Call held by a gate, its reviewer and its findings; call that waits for a slot, and who holds it | row |
| Permission, question, ask doc, open items, offer, connect request, after an answer | row |
| Compaction of the context | row |
| Notice ("‹title› — ‹text›") | row |
| End of a turn: "Turn ‹N› · ‹files› changed · Stopped by ‹who›" | row |
| Result of a turn: line that opens, or in full on the newest turn; Hide transcript | row |
| Held round, repos of the task | last rows. The window keeps the cursor and folds. Return targets the highlighted repository. A new landing state restores the default disclosure. |
| To the latest, when the end is off screen | over the transcript |
| **Under the transcript** | |
| Failure: its line, and Retry, Sign in, Hand off to a new session, Stop waiting | under the header |
| Permission (Always allow and Always reject only with the right admin), question, connect request, land request that waits for you | card above the composer |
| Discussion card (Send to board… opens the boards in a popover for the owner, and the sheet of Backlog with their own boards for another person); ask document that waits (card or bar); pinned answer of the parent (aside) | above the composer |
| Queue: "Queued, sent when the turn ends", "Queued, not sent" with Send queued, "Queued after your answers"; each message with Remove; "After the tool call" with Send now. An uncertain delivery shows **May have been sent before the connection was lost**, **Send again** and **Remove** | above the composer |
| Send back (aside) | above the composer |
| Handed off: its line and Open new session (⌘↩) | in place of the composer |
| Closed: "The session is closed; its transcript stays readable." or "Closed after it finished", Reopen; worktree gone: its line with no button | in place of the composer |
| **Composer** | |
| Placeholder by state: message, answer, queue, landing hint, aside; "/ commands, @ files" before the first message | field |
| Suggested prompt (⇥ takes it) | field |
| Text given back by a rewind, an aside or a taken-back document | field |
| `/` lists the commands of the agent, `@` files | list over the field |
| Attach: File…, Editor Selection; paste or drop an image; a chip for each with ×. A path in returned text stays literal. A pasted path of an image stays in the text until the image is attached, and stays for good when it cannot be. File uploads finish before Send. The message carries the uploaded file reference. In a workspace of another computer: File… opens the system dialog with the files of this Mac, any file can be pasted or dropped, Editor Selection is left out; a cut line shows "‹file› waits for the connection." and the upload goes on for 30 s | under the field |
| Chips of the open file, selection or page, with × | under the field |
| Agent; Mode; Model and effort; options of the agent; Finish with Handoff and AFK. A value that is not the default stands out. The mode has no list for a person without the right admin | chip row |
| Send (↩), Queue while a turn runs and the agent takes no steering, Stop (⌘.) | right end. Offline, Send queues the message and Stop is disabled with a connection hint |
| Send to an ask document that waits; words of what is missing | right end |
| **Kept** | |
| Draft, editor selections and uploaded attachment references of each session | saved on this device across restarts and restored on queue cancellation |
| What is unfolded, the page Context, the place of the scroll | on the computer of the workspace, the same for all its windows |

A person without the right to prompt agents sees no message field and none of its chips. A person who only lacks the team key keeps the field, and Send says "Sending a message needs the team key."

With the busy composer focused, Esc leaves the turn running and shows the stop hint. Press ⌘. in that composer to stop its session. A graph run has its own Stop run confirmation.
