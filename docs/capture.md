# Capture field

One field for any thought: write or dictate it, and Clubmate proposes what it becomes. ⌥⌘N (File › Capture…, "Capture a thought" in ⌘K) opens it over any Mac screen, also over a terminal and nvim. On the iPhone and iPad it is the sheet New, opened by + in Agents and Backlog (§ On the phone). The keys are in `docs/shortcuts.md` § Capture field.

## What a thought becomes

| Row | Goes to | Call of the client |
|---|---|---|
| Send to board | a live Factory board | `factory.idea {text, board, talk: false}` |
| Add to backlog | Backlog | `backlog.add {title, description}` (the title is the first line, by the rule of `factory.idea`) |
| Start agent | a session in the worktree on screen (↩ before the rows have their answer: the worktree on screen at ↩, or what `agents.place` says when the screen has none) | `agents.new {prompt, worktree, background: true, session}` |

- **The proposal** is `capture.propose {text, kinds}` in the `capture` plugin, a rule with no model: a question (it ends with `?`, or starts with как, почему, зачем, what, why, how) is a session, anything else the first possible one of card, task, session. A row the user picked stays picked until the text is sent, the field closes empty, or the row is gone or blocked.
- **The rows** are `capture.look {board?, worktree?, selected?}`, read when the field opens and every 5 s while it is open. It asks `factory.places` (where a card would go and when it starts, a dry run of the pull loop) and `agents.place` (where a session would start) with 2 s each. A plugin that is off gives no row. A plugin that runs and does not answer is named in `silent`: the client keeps the row it already showed.
- With no answer from `capture` the field shows the rows of its last answer, or Add to backlog and Start agent when it never had one, and it still sends.
- **Only the user chooses to send.** The proposal never sends; ↩ sends the picked row, a click on a row only picks it.

## After sending

The field empties and stays open. Under the rows is the list of what was sent since the field opened, newest first; each row opens its card, task or session. A session starts in the background: the Mac's selection does not move.

Thoughts are sent one at a time, in the order of ↩. One that did not go through keeps its text:

| What happened | What the user sees |
|---|---|
| The plugin refused it, is off or not running, or there is no core | the text comes back into the field with the reason in red; when the field already holds another text, a row "Not sent" with Put back |
| No answer in 12 s, or the plugin stopped during the call | "‹Plugin› did not answer. The card may be on the board already." (the task … in the backlog, the session … running), with a link to the place to look; the client never sends it again by itself |
| The app quit before the thought was sent | "Not sent" with Put back |
| The app quit while it was being sent | the unknown text above |

The unknown outcome comes from the core: the error `-32012` with `data.reason: "unknown"` (a call that reached the plugin). Without that reason the call was never delivered. The id of a session is made by the client (`agt_` and 16 hex digits), so the link opens exactly that session.

The draft (text, picked row, board, thoughts not sent yet) is kept per workspace on the client (`captureDraft.<workspace>` in the app's defaults) and removed with the workspace.

## On the phone

The same model, rows and words. What differs:

- **Opening:** + in Agents opens it with no row picked, a button that says New session or New task and + in Backlog pick that row, ⌥⌘N on a hardware keyboard picks none. "New session in ‹worktree›" and ⌘N keep the full New Session and New Task screens. A Mac whose `hello` has no `capture.look` (older, or the plugin is off) keeps those screens behind + too.
- **Options** (a task or a session) hands the text to New Task or New Session, for the priority, the worktree, the agent or a photo. The field keeps its copy until that screen has sent it.
- **Sending** goes through the outbox (`docs/remote.md` § Phone outbox): at ↩ each thought is stored with its own `requestId` and `target` `capture/<id>`, so a kill or a lost link never loses or doubles it, and they go out in the order of ↩. A session that starts from here does not move the phone to it.
- **Offline** Send to board is off ("‹Mac› is offline"); a task and a session wait: "Goes out when ‹Mac› is back". They are also in More › Queued. Undo there gives the text back to the field.
- **A thought that did not go through** has one owner: it stays in the outbox (More › Queued) and shows as a line with Put back until Put back moves it to the field; an empty open field takes it by itself. Dismiss gives the text back too. For a lost answer the text is "‹Mac› stopped answering. It may have gone through: check before you send it again."
- **A plugin that is off:** the Mac's `hello` lists only the commands of plugins that run, so a plugin that is off, restarts or has not started yet looks the same. A thought for it says "Sending…" and goes out at once when the plugin is there; after 10 s on a live link (`ActionQueue.pluginGrace`, counted again after each reconnect) the text comes back with "‹Plugin› is off or not running".
- The draft is kept per Mac and workspace, and removed with the Mac or when the Mac no longer has the workspace.
- The sheet is native, not SDUI: it works offline, keeps the draft on the phone and inserts dictation at the cursor.

## Dictation

⌥Space or the mic dictates into the field while it is open (`docs/voice.md` § Dictation). The words show in the field at the cursor; they are only inserted, never sent, also when "Send dictation at once" is on. Esc cancels the dictation first and closes the field on the next press. Closing the field while it listens ends the recording and keeps the words in the draft. On the phone the mic of the sheet does the same, with Cancel beside it.

## Code

`plugins/capture` (the rule, the rows), `ClubmateProtocol/Capture.swift` (`CaptureModel`: draft, queue, outcome; shared by the Mac and the phone), `ClubmateKit/CaptureCommands.swift` (the Mac's calls), `Clubmate/App/CaptureField.swift`, `Clubmate/Windows/Workspace/CaptureView.swift` and `CaptureTextView.swift`; for the phone `CompanionKit/CaptureSender.swift` (the outbox, the draft) and `Companion/Capture/`.

No capture command is for agents: an agent adds a card, a task or a session with its own tools.
