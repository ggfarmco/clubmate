# Quick session and the capture field

On the Mac ⌥⌘N opens one field that starts an agent session (§ Quick session on the Mac). On the iPhone and iPad + in Agents and Backlog opens the sheet New for a card, a task or a session (§ On the phone).

## Quick session on the Mac

⌥⌘N (File › Quick Session, "Quick session" in ⌘K) opens the field over any screen, also over a terminal and nvim. Start shows the same field with the same draft, and Continue under it: the session, the task and the wiki page the user opened last (nothing opened: no rows). ⌥⌘N on Start puts the keys in that field and opens no second one. The keys are in `docs/shortcuts.md` § Quick session.

- **↩ starts a session** with the whole text as its first message: `agents.new {prompt, worktree, session}`. The client makes the id (`agt_` and 16 hex digits). The line under the text names the worktree and the agent, from `agents.place` for the worktree on screen; with no answer yet the line is empty and the session starts in the worktree on screen at ↩. In a workspace of another computer they come from the New Session form (`agents.new`), read only. Without the right to start a session there is no field, and ⌥⌘N says why. The page of the new session opens at once, as with ⌘N, and stays while the session is still being made or the message waits for the other computer.
- **The message goes through the outbox** of the client: the field is empty as soon as the message is on the disk, and the same request id goes out again after a lost answer or a restart, so a session never starts twice.
- **It needs the core and the Agents plugin**, not the Capture plugin. While one of them does not answer, the message waits in the outbox.
- **The draft** is one per workspace (`captureDraft.<workspace>` in the app's defaults). It survives a restart and is removed with the workspace.

| What happened | What the user sees |
|---|---|
| The start is refused | the page before comes back, and the field opens with the text and the reason. Text typed since stays; the refused text goes to "Not sent" with Put back. It also comes back after a restart. When it is not known whether the start ran, the text stays in Queued |
| The computer is offline | the page of the new session stays, with Queued in the status bar; the session starts when the computer is back |
| The message cannot be written to the disk | the text stays in the field with the reason |
| Thoughts that an older version did not send are there | "Not sent" with Put back and ×; nothing is sent by itself. A row whose session was started after all goes away when the field looks for it again |

## On the phone

+ in Agents and in Backlog opens the sheet New with Card, Task and Session above the form. + in Agents opens it on Session, + in Backlog on Task, ⌥⌘N on a hardware keyboard on Session.

- **Each form is a live screen:** Card is `factory.idea`, Task is `backlog.new`, Session is `agents.new` (`docs/agents.md` § New session in worktree). The sheet adds only the switch and one Cancel on the left, which is there also while a form loads, fails or is offline. The title names the picked thing: New card, New Task or New Session.
- **The draft** belongs to the form: it stays after a swipe down of the sheet, after a switch to another form and after a restart. Cancel drops the text of Card and Task and keeps the text of Session.
- **Offline** a task and a session wait in the outbox (`docs/remote.md` § Phone outbox) with Undo. Card says "Connect to create a card".
- **No sheet:** without the right to write, + is off.

`capture.look` and `capture.propose` of the `capture` plugin (the rows of an older sheet and the rule that picked one) are for older Companion builds. The app of today does not call them.

## Dictation

⌥Space dictates into the field while it is open (`docs/voice.md` § Dictation). The words show in the field at the cursor; they are only inserted, never sent, also when "Send dictation at once" is on. Esc cancels the dictation first and closes the field on the next press. Closing the field, or leaving Start, while it listens ends the recording and keeps the words in the draft. On the phone each form has the mic of its own field.

## Code

`ClubmateProtocol/Capture.swift` (`CaptureDraft`); for the Mac `ClubmateKit/QuickPrompt.swift` (the states), `ClubmateKit/CaptureCommands.swift` (the calls), `Clubmate/App/CaptureField.swift`, `Clubmate/Windows/Workspace/QuickFieldView.swift`, `CaptureTextView.swift` and `Screens/StartScreen.swift`; for the phone `Companion/Capture/CaptureSheet.swift`; `plugins/capture` for older Companion builds.

No capture command is for agents: an agent adds a card, a task or a session with its own tools.
