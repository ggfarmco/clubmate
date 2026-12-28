# Quick session and the capture field

On the Mac ⌥⌘N opens one field that starts an agent session (§ Quick session on the Mac). On the iPhone and iPad + in Agents and Backlog opens the sheet New, which proposes what a thought becomes (§ On the phone). Both keep their draft in the same format (`CaptureDraft`).

## Quick session on the Mac

⌥⌘N (File › Quick Session…, "Quick session" in ⌘K) opens the field over any screen, also over a terminal and nvim. Start shows the same field with the same draft, and Continue under it: the session, the task and the wiki page the user opened last (nothing opened: no rows). ⌥⌘N on Start puts the keys in that field and opens no second one. The keys are in `docs/shortcuts.md` § Quick session.

- **↩ starts a session** with the whole text as its first message: `agents.new {prompt, worktree, session}`. The client makes the id (`agt_` and 16 hex digits). The line under the text names the worktree and the agent, from `agents.place` for the worktree on screen; with no answer yet the line is empty and the session starts in the worktree on screen at ↩. The new session opens at once, as with ⌘N.
- **It needs the core and the Agents plugin**, not the Capture plugin. Without them ↩ sends nothing, the text stays and the field says why; the reason goes away with the next edit, or when the plugin answers.
- **The draft** is one per workspace (`captureDraft.<workspace>` in the app's defaults). It survives a restart and is removed with the workspace.

| What happened | What the user sees |
|---|---|
| The agent refuses (an RPC error) and the session does not exist | the text comes back into the field with the reason; Manage folders (the Folders page in Settings) when the reason is about a folder |
| No answer in 12 s, or the call broke | Clubmate looks the session up in `agents.sessions`. Found: it opens and the draft is empty. Not found: the text comes back with "Agents did not answer…", Send again and Open Agents |
| The first call succeeds later | the field closes and the session opens; a text edited since then stays in the draft |
| Send again | the lookup first; while the first call still runs, no second call. The same id goes out again, so a session never starts twice. A text edited meanwhile stays in the draft; an emptied field cancels it |
| The user went to another screen meanwhile | a banner with the reason; the field does not open over that screen, the text is in the draft |
| The app quit during the call, or old thoughts of the capture field are there | "Not sent" with Put back and ×; nothing is sent by itself. A row whose session was started after all goes away when the field looks for it again |

## On the phone

+ opens the sheet New: write or dictate a thought, and Clubmate proposes what it becomes.

### What a thought becomes

| Row | Goes to | Call of the client |
|---|---|---|
| Send to board | a live Factory board | `factory.idea {text, board, talk: false}` |
| Add to backlog | Backlog | `backlog.add {title, description}` (the title is the first line, by the rule of `factory.idea`) |
| Start agent | a session in the worktree on screen (before the rows have their answer: what `agents.place` says) | `agents.new {prompt, worktree, background: true, session}` |

- **The proposal** is `capture.propose {text, kinds}` in the `capture` plugin, a rule with no model: a question (it ends with `?`, or starts with как, почему, зачем, what, why, how) is a session, anything else the first possible one of card, task, session. A row the user picked stays picked until the text is sent, the field closes empty, or the row is gone or blocked.
- **The rows** are `capture.look {board?, worktree?, selected?}`, read when the field opens (`selected` with no `worktree` means the session that the asking device has open: `capture` asks the core for that device's screens, and with none or several open it takes home) and every 5 s while it is open. It asks `factory.places` (where a card would go and when it starts, a dry run of the pull loop) and `agents.place` (where a session would start) with 2 s each. A plugin that is off gives no row. A plugin that runs and does not answer is named in `silent`: the client keeps the row it already showed.
- With no answer from `capture` the field shows the rows of its last answer, or Add to backlog and Start agent when it never had one, and it still sends.
- **Only the user chooses to send.** The proposal never sends; ↩ sends the picked row, a click on a row only picks it.

### Sheet

- **Opening:** + in Agents opens it with no row picked, a button that says New session or New task and + in Backlog pick that row, ⌥⌘N on a hardware keyboard picks none. "New session in ‹worktree›" and ⌘N keep the full New Session and New Task screens. A Mac whose `hello` has no `capture.look` (older, or the plugin is off) keeps those screens behind + too.
- **Options** (a task or a session) hands the text to New Task or New Session, for the priority, the worktree, the agent or a photo. The field keeps its copy until that screen has sent it.
- **Sending** goes through the outbox (`docs/remote.md` § Phone outbox): at ↩ each thought is stored with its own `requestId` and `target` `capture/<id>`, so a kill or a lost link never loses or doubles it, and they go out in the order of ↩. A session that starts from here does not move the phone to it.
- **Offline** Send to board is off ("‹Mac› is offline"); a task and a session wait: "Goes out when ‹Mac› is back". They are also in More › Queued. Undo there gives the text back to the field.
- **A thought that did not go through** has one owner: it stays in the outbox (More › Queued) and shows as a line with Put back until Put back moves it to the field; an empty open field takes it by itself. Dismiss gives the text back too. For a lost answer the text is "‹Mac› stopped answering. It may have gone through: check before you send it again."
- **A plugin that is off:** the Mac's `hello` lists only the commands of plugins that run, so a plugin that is off, restarts or has not started yet looks the same. A thought for it says "Sending…" and goes out at once when the plugin is there; after 10 s on a live link (`ActionQueue.pluginGrace`, counted again after each reconnect) the text comes back with "‹Plugin› is off or not running".
- The draft is kept per Mac and workspace, and removed with the Mac or when the Mac no longer has the workspace.
- The sheet is native, not SDUI: it works offline, keeps the draft on the phone and inserts dictation at the cursor.

## Dictation

⌥Space dictates into the field while it is open (`docs/voice.md` § Dictation). The words show in the field at the cursor; they are only inserted, never sent, also when "Send dictation at once" is on. Esc cancels the dictation first and closes the field on the next press. Closing the field, or leaving Start, while it listens ends the recording and keeps the words in the draft. On the phone the mic of the sheet does the same, with Cancel beside it.

## Code

`plugins/capture` (the rule, the rows), `ClubmateProtocol/Capture.swift` (`CaptureDraft`, which the Mac reads too, and `CaptureModel` of the phone); for the Mac `ClubmateKit/QuickPrompt.swift` (the states), `ClubmateKit/CaptureCommands.swift` (the calls), `Clubmate/App/CaptureField.swift`, `Clubmate/Windows/Workspace/QuickFieldView.swift`, `CaptureTextView.swift` and `Screens/StartScreen.swift`; for the phone `CompanionKit/CaptureSender.swift` (the outbox, the draft) and `Companion/Capture/`.

No capture command is for agents: an agent adds a card, a task or a session with its own tools.
