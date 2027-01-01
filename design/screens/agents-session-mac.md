# Agents: a session (chat), Mac

Source: `plugins/agents/{view,rules_chatlog,transcript_view,transcript_groups,result_view,composer_chip,header_facts,object_menu,context_view,code_step,failure,compaction}.go`; `client/Clubmate/SDUI/Agents/`, `client/Clubmate/SDUI/{ComposerView,ComposerChipView,ComposerPaste,SessionHeaderRow}.swift`; `docs/shortcuts.md`. Read from the code before the chat moved to the route `agents.session`. `‹…›` is a value. The iPhone and iPad are in `companion-session.md`.

On `agents.session` the device keeps the draft, folds, scroll position and current page. The Mac remembers the first visible row and its offset for each computer, workspace and transcript. Scrolling near either edge loads the next page. **To the latest** returns to the live tail. A group of tool calls stays together. Large outputs have a preview and **Show all** loads the full file. After Rewind the device saves the returned text before it acknowledges receipt. For the first minute only the device that requested Rewind can acknowledge it. When delivery to an agent is uncertain, **May have been sent** offers **Send again** and **Remove** to the user.

| Before the move | Place |
|---|---|
| **Above the header** | |
| A repo child of a task: the task, the repo, its place in the landing order, previous and next repo (⌥↑ ⌥↓) | crumb |
| A reviewer that was opened from a session: back to that session | back bar |
| **Header** | |
| Status glyph, title ("New session" with none) | header |
| Words after the title: status, worktree. No "Running" while the live line of the chat says it | header |
| Badges, the most urgent first: needs you, asks, the failure, landing held, not checked by gates, review, open items | header |
| Review round: label of the round in place of the title | header |
| Repos of a task across repos (pill) | header |
| Reviewed (after a turn that waits for a look) | header button |
| Open review (⌘R), while a review is open | header button |
| Context ring with "‹n›%": tokens used ÷ the whole window. Warning ink at 80% of the way to the nearest boundary (the handoff, or the end of the window). For Claude and for Codex, after the agent reports its first numbers; before that an ⓘ in its place. A narrow header drops the % | header |
| Hand off: opens the sheet Hand off to a new session. Off, with the reason in its help, while the session can't be handed off. Absent once the session was handed off | header |
| Details, a row only when it has a value: Card, Step, Board, Activity with the start, Branch and worktree, Landing (place in the queue) | popover of the ring |
| Details, Context: "60% · 155k / 258k" with a bar; "155k tokens · Window unknown" until the agent tells the size | popover of the ring |
| Details, Handoff (not in a child session, not in a discussion): "at 250k, when a turn ends", "at 80% (207k), when a turn ends", "Waiting for the window size", "at 250k, when this turn ends", "at 250k or after landing", "after landing", "the 200k window ends first", "off", "off (limit Never in Settings)", "after landing (limit Never in Settings)" | popover of the ring |
| Details, Limits: this session's share, "5 h ≈6% · 7 d ≈3% · resets Mon". Only Claude: Codex reports none, so the row is absent | popover of the ring |
| Buttons Context (⌘I, only Claude) and Time and tokens (⌥⌘I) | foot of the popover |
| Full log (⇧⌘L): a scroll, filled and in accent ink while the log shows. After Materials, before the ring, also in a narrow column. Absent on the pages Context and Result and in a chat with no message | header button |
| Materials groups waiting items, decisions and documents. A document offered without reply text has its own row in the transcript. | header button |
| Landing line: branch and the state of its landing | under the header |
| Installing the agent: a line with its size | under the header |
| **Session menu** (header, and a row of the list) | |
| Stop (⌘., only while it waits for you) | menu |
| Ask a person (header only; first, when the workspace lets you ask one): opens the form without a quote | menu |
| Hand Off to New Session: opens the sheet; closes nothing by itself. Also in ⌘K and in the menu of the row | menu |
| **Not allowed**: the entry is grey with the reason under its name: "Hand off when this turn ends.", "Hand off when the background subagents finish.", "This reviewer must finish the review in this session.", "Keep this Aside first, then hand it off.", "Start the work or end the discussion first." and the others of `handoffWhys` | menu, help of the header button |
| Open review (⌘R), Close reviews (asks first) | menu |
| Folder of the session, with the actions of the folder | submenu |
| Context or Transcript (⌘I; only Claude, since Codex has no such page), Time and tokens (⌥⌘I) | menu |
| Show full log or Hide full log (⇧⌘L), in the header only | menu |
| Back to the card (⌘[), From ‹parent›, Forked from ‹session›, Handoff chain or Earlier session, Aside or Asides · ‹N› (⌘]) | menu |
| Notifications: the policies that are not on now | menu |
| Close Session (asks first when it stops work), Archive Task, Restore, Delete Session (⌘⌫, asks first) | menu |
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
| Message on its way ("Sending") | last row |
| Rewind to Here, with a question; the message goes back into the composer | context menu of your message |
| Answer: Markdown, links to docs, code, tasks and cards, doc cards, images, handoff text | row |
| ⌘C | Copy the selected text, including a draft under a cancelled question. With no selection, copy the focused block as Markdown. |
| Ask aside on selected text | row |
| Ask a person on an agent message, right after Ask aside: opens the form with the selected passage, else the message | context menu |
| Long message: Show all ‹N› lines, Show less | row |
| Live line while a turn runs, full log hidden: "Working · ‹time› · ‹what it does now›" | under the last message |
| Thought with its time, folds. In the full log only, except one that opens by itself | row |
| Plan with done rows hidden, Show done. After its turn in the full log only | row |
| In the full log only. Tool call: title, status, body (diff, terminal, text), Show all, Open in ‹editor›, Full diff, Open output in ‹editor›, Open (doc), Stop (subagent) | row |
| In the full log only. Tool calls one after another: one line "‹N› actions: …", folds, with the number of failed ones | row |
| Call held by a gate, its reviewer and its findings; call that waits for a slot, and who holds it | row |
| Permission, question, ask doc, open items, offer, connect request, after an answer | row |
| Compaction of the context | row |
| Notice ("‹title› — ‹text›") | row |
| End of a turn: "Turn ‹N› · ‹files› changed · Stopped by ‹who›"; without the full log also "Turn ‹N› · No reply" | row |
| Result of a turn: line that opens, or in full on the newest turn; Hide transcript | row |
| Held round, repos of the task | last rows. The window keeps the cursor and folds. Return targets the highlighted repository. A new landing state restores the default disclosure. |
| To the latest, when the end is off screen | over the transcript |
| **Under the transcript** | |
| Failure: its line and one way out: Sign in, or Hand off to a new session (opens the sheet; only when the agent cannot resume the session), or Retry | under the header |
| Usage limit reached: badge "Stopped · resumes ‹time›" or its word, the line "Stopped by the Claude 7d limit · resumes ‹time›", "Continue now", "Don't continue", "Hand off". The notice in the transcript: "Stopped by the usage limit; continuing at ‹time›" | under the header |
| Many failure lines say "Claude" in a Codex session too ("Claude is temporarily rate limited.", "The connection to Claude was lost.") | under the header |
| Permission (Always allow and Always reject only with the right admin), question, connect request, land request that waits for you | card above the composer |
| Discussion card (Send to board opens the boards in a popover for the owner, and the sheet of Backlog with their own boards for another person); ask document that waits (card or bar); pinned answer of the parent (aside) | above the composer |
| Queue of messages for the agent: see § Queue above the composer | above the composer |
| Send back (aside) | above the composer |
| Handed off: "Continued in a new session · ‹state›", "Continued in “‹title›” · ‹state›", "Continued after ‹n› handoffs · ‹state›" and "Open new session" (⌘↩; plain when that one is closed); "The new session was deleted." with no button | in place of the composer |
| Handed off by itself: notices "Handed off to a new session" and "Continues a session handed off by itself" with "context 250k" or "landed into ‹branch›"; "Not handed off, this session goes on" with the reason and the next try, only for a card | rows of the transcript |
| Handoff not finished: "Your messages are saved. Retry to finish the same handoff." and Retry | under the header |
| An agent asks for another agent (only the owner sees it): "Hand off “‹title›” to Codex?", provider and account, folder and branch, what goes along, what closes, a limit or a reason; Hand off or Hand off anyway (⌥1), Don’t hand off (⌥2) | card above the composer |
| Sheet Hand off to a new session: Agent, Model, Effort, provider and account, what goes along, "This session closes. Its transcript stays here.", a limit ("The Claude 7d limit is reached. The new session will wait until Thu.") or a refusal ("Sign in to Codex on the workspace’s computer before handing off."); Cancel (⎋), Hand off or Hand off anyway (⌘↩) | sheet |
| Closed: "The session is closed; its transcript stays readable." or "Closed after it finished", Reopen; worktree gone: its line with no button | in place of the composer |
| **Composer** | |
| Placeholder by state: message, answer, queue, landing hint, aside; "/ commands, @ files" before the first message | field |
| Suggested prompt (⇥ takes it) | field |
| Text given back by a rewind, an aside or a taken-back document | field |
| `/` lists the commands of the agent, `@` files | list over the field |
| Attach: File, Editor Selection; paste or drop an image; a chip for each with ×. A path in returned text stays literal. A pasted path of an image stays in the text until the image is attached, and stays for good when it cannot be. File uploads finish before Send. The message carries the uploaded file reference. In a workspace of another computer: File opens the system dialog with the files of this Mac, any file can be pasted or dropped, Editor Selection is left out; a cut line shows "‹file› waits for the connection." and the upload goes on for 30 s | under the field |
| Chips of the open file, selection or page, with × | under the field |
| Agent: a locked word, "Chosen when the session started. For another agent, use Hand off in the header.". Then Mode; Model and effort; options of the agent. A value that is not the default stands out. The mode has no list for a person without the right admin | chip row |
| Finish: opens Finish (Ask, Merge to main), Handoff (Off, After landing, Over 250k or Over 80%, Either; "Over the limit (Never in Settings)") and AFK. Absent in a child session and a discussion | chip row |
| Send (↩), Queue while a turn runs and the agent takes no steering, Stop (⌘.) | right end. Offline, Send queues the message and Stop is disabled with a connection hint |
| Send to an ask document that waits; words of what is missing | right end |
| **Kept** | |
| Draft, editor selections and uploaded attachment references of each session | saved on this device across restarts and restored on queue cancellation |
| The full log shows or not, for each session | on this Mac |
| What is unfolded, the page Context, the place of the scroll | on the computer of the workspace, the same for all its windows |

A person without the right to prompt agents sees no message field and none of its chips. A person who only lacks the team key keeps the field, and Send says "Sending a message needs the team key."

With the busy composer focused, Esc leaves the turn running and shows the stop hint. Press ⌘. in that composer to stop its session. A graph run has its own Stop run confirmation.

## Queue above the composer

Source: `queueView`, `promptsHead` in `plugins/agents/view.go`; `rules_prompt_row.go`, `internal/hub/rules_authored.go`; `client/Clubmate/SDUI/Agents/WaitingViews.swift`, `client/Companion/Plugins/Agents/WaitingViews.swift`. The plugin decides the words, so the Mac, the iPhone and the iPad get the same words and order. Absent when nothing waits.

| What | Place |
|---|---|
| Order: uncertain messages, then one head line, then the waiting messages in the order they go | top to bottom |
| Head "Queued, sent when the turn ends": a turn runs and at least one message waits for its end. Absent when all wait for a tool call | head line |
| Head "Queued, not sent" and the button "Send queued" (sends the queue): no turn runs | head line |
| Head "Queued after your answers": one of the messages waits for the answers of an ask document; it replaces both heads above | head line |
| A message: one line for any length. The arrow, who wrote it ("from ‹session› → agent", "from another agent → agent", "Clubmate", nothing for a person), how it starts, "‹n› attached", "After the tool call". An address at the start is left out of the line and stays in the open text | row |
| A person's message whose whole text fits: the same row with no arrow | row |
| A press on the row opens the text in place: the full name on the left, the whole text under it, 7 lines at most, then it scrolls. The user's own open message is called "Message". The words that Clubmate added for the agent are not in it | open row |
| "Send now": only on the user's own message that waits for the tool call, while the turn runs. It stops the turn and sends this message first | right of the text |
| "Remove" on the user's own message | right end |
| "Remove" on a message of an agent or of Clubmate, with "If you remove this message, the agent won’t receive it." | last line of the open row |
| "Remove" deletes the message at once, with no question and no undo. The text does not go back to the composer. The sender is not told | – |
| "May have been sent before the connection was lost" above the row; "Send again" (sends it as a new message) and "Remove". On a message of an agent both are in the open row, under "Sending again may create a duplicate. Remove won’t recall a sent message." | uncertain row |
| "Sending a message needs the team key." above the row, with the same two buttons: the author lost the right to start agents | uncertain row |
| A voice-mode message shows 🎙 and the heard words | row |
| The queue takes at most 45% of the chat, then it scrolls as one area | above the composer |
| Narrow chat (column beside a terminal or Wiki): "→ agent" and "After the tool call" are only in the open row; the buttons stand under the text | row |
| A click keeps the draft, the caret and the focus of the composer. Tab from the transcript goes to the first message, Tab and ⇧Tab go through the messages and the buttons, Space or ↩ opens or presses, ↑ ↓ scroll the open text, Esc goes to the transcript, ⌃J to the composer | keys |
