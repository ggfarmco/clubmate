# Connection, connection check, send queue, crashed plugin, refused actions

Source: `client/Companion/App/ConnectionView.swift`, `OfflineRow.swift`, `MacIdentity.swift`, `AddComputerView.swift`, `PairingConfirmView.swift`, `ApprovalView.swift`, `QueueEntryRow.swift`, `BeforeUpdateView.swift`, `Plugins/More/MorePlugin.swift`, `Plugins/More/QueueSection.swift`, `Plugins/Agents/TaskViews.swift` (`QueuedLine`), `Plugins/Agents/AgentsPlugin.swift` (`ConnectionUnavailableView`), `SDUI/ScreenPage.swift`, `SDUI/Placeholder.swift`; `client/CompanionKit/Sources/CompanionKit/ActionQueue.swift`, `ComputerConnection.swift`, `Backlog.swift` (`canResend`); `client/Clubmate/Windows/StatusBar.swift`, `Windows/Workspace/WorkspacePanes.swift`, `App/PluginsSettings.swift`, `App/PluginSettingsPage.swift`, `SDUI/EventBanner.swift`; `client/ClubmateKit/Sources/ClubmateKit/ConnectionSupervisor.swift`; `internal/plugin/supervisor.go`; `client/Clubmate/App/ConnectionCheck.swift`, `App/QueueList.swift`, `App/ClientHost.swift`; `client/ClubmateClient/Sources/ClubmateClient/Link`, `Outbox` (the steps, states and words of all clients); `docs/remote.md` § Phone outbox. What is built, looked at in the apps; the last table was read from the code. ‹…› is a value.

## Connection state, iPhone and iPad

| Today | Place |
|---|---|
| For the first 15 s after the app opens or the connection breaks, the app tries again by itself and no screen speaks of a problem: lists and kept pages look as usual, a page with nothing saved and the Inbox say "Connecting to ‹computer›". An access that ended shows at once | every screen |
| Offline row, after those 15 s: "No connection to ‹computer› since ‹time›", the reason and "Retry", or "Connecting to ‹computer›…"; a tap reconnects. The row also shows when only the line of the new screens is down, for example when the versions do not fit | first row of Agents, Backlog, More and the other lists |
| "Was ‹computer› updated? Open Settings › Connections there. It says how to connect this device again.", under the reason, while the pairing comes from an older Clubmate and did not connect since | the same row; Connection sheet |
| The workspace dot is a ring when the screen connection is offline, including a version mismatch | Workspace menu button |
| If the queue or the local storage cannot open, the sheet shows "Can't Open This Mac's Data", the reason, "Try Again" and "Done" | Connection sheet |
| Stethoscope "Check connection": opens the Connection sheet | right end of the Offline row |
| "Access revoked — pair again" (the Mac refused the access), "Relay access revoked — pair again" or "Pairing lost — pair again" (no access key on this device, the Mac does not recognise it, or a new pairing did not finish), with "Pair again"; opens pairing | the same row |
| "No connection to ‹computer›", "This iPhone can't read its access key": before the first unlock, or the key cannot be read; it tries again by itself | the same row |
| Nothing saved yet: "‹Mac› Is Offline", reason or "Check that the Mac is awake and Tailscale is connected.", "Try Again"; "Access Revoked" or "Pairing Lost", "Pair Again"; "Connecting to ‹Mac›…" for the first 15 s | whole page |
| "Online", "Offline since ‹time›", "Access revoked", "Relay access revoked", "Pairing lost", with the usage | More › This Mac |
| Connection ›, "Connect through" (Auto and each path; only when the Mac has more than one), "Verify this computer" (only when this device cannot prove the computer or its own access), "Report a Problem", "Pair a Computer", "Forget this ‹Mac or server›" | Mac details |

## Open invitation, iPhone and iPad

The sheet opens from "Scan code", "Pair a Computer", "Pair again" and an invitation link. Nothing is sent before "Connect".

| Today | Place |
|---|---|
| "Scan QR code", "Paste", where to find the code on the computer | first state |
| "Damaged pairings": the ids of saved pairings that cannot be read; the chosen one is replaced by the next invitation from that computer | first state, only when there are some |
| "For: My own device", "Computer", "Access: Owner · all workspaces"; "One use · 5 min · No call needed"; the relay and the addresses, with "New" and "Removed" when the computer is known; that its access is replaced; that its key changed | after a scan, a paste or a link |
| "Connect", "Connecting", then "Try again"; "Stop" in the header while it waits | bottom |
| "No network", "Too many tries" and other failures before the computer got the invitation: the same invitation can go again | above the details |
| "Invitation already used", "Invitation expired", "This invitation is damaged", "This isn’t a Clubmate invitation", "This invitation is from another computer", "Another computer answered", "Choose the saved computer first", "‹computer› refused this invitation", "The other computer needs an update", "Update Clubmate on this iPhone": what to do; only a new invitation helps | above "Scan QR code" |
| "‹computer› didn’t confirm the connection": the computer may hold the new access and did not answer. The typed work stays, nothing is sent and the computer stays offline until a new invitation is opened | the same place |

"Verify this computer" in Mac details opens a sheet with "Scan QR code" and "Paste" for the code that the original computer shows. A code of another computer changes nothing.

## Approval of a command, iPhone and iPad

| Today | Place |
|---|---|
| "Approval", "Allow agent to ‹action›?", "Denied in ‹m:ss› without an answer." | sheet above any other sheet, only while the app is in front |
| Computer, workspace, command, session, who asked; then every argument and the text in full. Marks that hide or turn text are written out. A command that is too long to show in full is refused with no sheet, as on the Mac | list |
| "Deny", "Allow" | bottom |
| The sheet closes by itself when the time ends, the computer takes the question back, the connection ends or the app goes to the background; no answer never allows | – |

## Connection check, iPhone and iPad

| Today | Place |
|---|---|
| Title "Connection", subtitle "‹Mac› · ‹state›", "Done" | sheet header |
| "Copy as Text" (then "Copied"), "Report a Problem" | ••• |
| "Path": Tailscale, HTTPS, Relay or "Not connected"; when not connected also what is wrong and what to do; with two paths the line "Change it in ‹Mac›'s details › Connect through." | first section |
| "Retry", while the line is offline; dimmed while the app connects. It connects again and sends what waits | first section, under the reason |
| "Run check", "Checking", then "Run again". It only checks | button |
| Tailscale steps: "Tailscale on this phone", "Find ‹name›", "Reach ‹address›", "Clubmate answers", "Live updates" | under the button |
| Relay steps: "Reach the relay", "‹Mac› at the relay", "Key of ‹computer›", "Clubmate answers through the relay", "Live updates through the relay" | under the button; the steps of the active path first |
| "‹Plugin› crashed, restarting" or "‹Plugin› stopped", its last error, "Open ‹Plugin› and choose Restart"; for a plugin with no such page on the phone "Open Settings › Plugins on ‹Mac› and choose Restart". Both go on with "or run “clubmate plugin restart ‹id›” on ‹Mac›." | after the steps of both paths, one for each such plugin |
| A step: running, pass, fail, skipped; its fact; on a fail what to do. A skipped step says why: "Skipped — no address answered" | row |
| "Checks each step between this phone and ‹Mac› and says what to fix."; then "Everything answered." or "Something's off — see the steps above." and "Checked at ‹time›." | footer |
| "Live updates" passes only when the core of the computer answered; else "Clubmate's core didn't answer." and "Check that Clubmate is running and up to date on ‹Mac›." | row |
| "Recent attempts": the last 50, equal ones in a row as one with "‹n›×"; result, path, duration, reason, failures in a row, "background", each address that failed; "No attempts yet" | last section |

What it tells apart, on each path: Tailscale off; no answer; port refused; access revoked by the Mac; relay access revoked; no access key on this device, or it cannot be read now ("This iPhone can't read its access key now.", "Unlock this iPhone and open Clubmate again. If it stays like this, pair again."); the Mac does not recognise the key of this device; the port opens but Clubmate is silent; relay down; the Mac not at the relay; the versions do not fit ("‹Mac› uses an older version.", "Update Clubmate on ‹Mac›."; "This app is too old to connect to ‹Mac›.", "Update Clubmate on this iPhone."); a crashed plugin.

## Send queue, iPhone and iPad

The rows have the words, details and questions of the panel "Queued" of the Mac (below).

| Element | Place |
|---|---|
| "Queued": every waiting or failed action, for all Macs, oldest first; an action that goes out as usual shows only after 1 s | first section of More |
| Clock; a warning mark when the row needs an answer, in the danger colour when it was refused; the action, then ‹Mac› and the time, then the change or the typed text | row |
| "Undo" alone. The text goes back to its page or to the sheet New. In an open chat it returns to the empty composer. With a newer draft, Undo keeps both texts and asks you to send or clear the draft first. | end of the row, at the top in the scrollable chat queue |
| Other buttons ("Copy", "Send now", "Queue again", "Report", "Dismiss") | under the text; one below the other when they do not fit |
| "Report" of a refused action | More only |
| Actions of the sessions, of Capture and of the screens not yet moved: the same row, "Send again" and "Dismiss" when they failed | More; on top of Backlog; under the task; above the composer; in the Agents list above its groups. Agents and More share one entry. Undo in either place restores the text to its original form, including the specific report run. |
| "‹action› waits: this Mac's Clubmate is too old for it. Update Clubmate, or Undo." | note in More |
| "Can't Save Drafts": the storage of this device did not open; what is at risk and what to do; "OK" | alert at the start |
| "Couldn't Do That", "The action could not be saved on this device"; the text stays in the form | alert after the button |
| "This device could not save it": an action of the sessions was not taken, or its Undo was not (the row stays); in New: "Not sent: …" over the text, which is back in the field | where the action shows its errors |
| "‹action› didn't go through", "Access to ‹Mac› was revoked.", the typed text with "Copy"; "Report", "Dismiss": the Mac refused the access while the action waited. Pairing again does not send it. With "Relay access revoked" or "Pairing lost" the action stays waiting | row |
| "‹action› didn't go through", "Not sent. A newer Clubmate saved it.", the typed text with "Copy"; "Dismiss": a newer Clubmate left it in a state that this one does not know. After a send had started: "‹action› may have run". It is never sent, and the newer Clubmate finds it as it was | row |
| "‹Mac› was paired again. Send now?" (offline "Send when connected?"), "Send now" (offline "Queue again"), "Undo": at the new pairing the app could not find out if the old access was still good, it had lost the old pairing or its access key, or the new pairing did not finish. With good access the action goes out with no question | row |
| "Couldn't connect", "This device could not save it": the pairings or the queue cannot be read or written now; nothing changed | sheet "Open invitation" |
| "‹Mac› is being paired already. Wait until that ends.", "‹Mac› was forgotten meanwhile. Show a new pairing code on the Mac and scan it again." | sheet "Open invitation" |
| "Can't Forget the Mac": nothing was removed; or the app cannot read which Mac it was to forget, and connects to none | alert after "Forget"; alert at the start; under a new pairing, which is refused then |
| "1 item that was not sent is deleted too.", "‹n› items that were not sent are deleted too." | question of "Forget this ‹Mac or server›" |

### Before the update

What the queue and the new-task drafts of the older app held. It opens by itself one time, when no other sheet is open; "Done" leaves it in More.

| Element | Place |
|---|---|
| "Before the update", "Done"; "Nothing here sends automatically. Unsent items stay in More." | sheet |
| "‹Mac› · ‹workspace›" | heading of each group |
| "Add a task", "Edit #‹id›", "Detach #‹id›" and others. "Not sent", reason, change and text. "Copy" when there is text and "Dismiss". No imported entry sends automatically or has a Send button. | row |
| "New task draft", "Copy", "Dismiss" | row |
| "Problem report" keeps its own attachments after restart. Each file opens the system share sheet with Save to Files. Missing files show "Attachment unavailable". The current report draft stays separate. | under the old report |
| "Older draft", "Not sent · ‹page›", text, "Copy", "Dismiss". The page keeps the newer text. | row |
| Sent before with no answer. "‹action› may have run", "Check it on ‹Mac› before trying again." | row |
| "Dismiss" asks "Delete this report and its attachments?", "Delete your text?" or "Delete “‹action›”?". Cancel keeps the entry. Delete removes it and its files after the device saves the decision. | alert |
| "Before the update", ‹n› | More, a section of its own while a row is left |
| "Saved drafts and actions" in place of "Before the update", while an "Older draft" is in the list. Such a row never opens the sheet by itself | sheet and More |

## The Mac

On loss of the local core connection, page buttons that require a reply dim immediately. A strip on the page explains why. The same rule applies to buttons in the separate page header. Queued actions remain available.

With the computer online and an empty queue the status line shows nothing about either.

| Element | Place |
|---|---|
| Core lost for 0.5 s, or it does not answer: "● core reconnecting", "Retry now", "Check connection"; the page stays. "Retry now" waits 5 s for an answer: a core that answers keeps running and the line opens again; a silent one is ended and a new one starts; terminals keep running | status line |
| Core stopped, or 10 tries failed: "● core stopped", "Retry" ⌘R, "Check connection"; the reason in the tooltip of the text, and under "Retry ⌘R" in the tooltip of the button | status line |
| First start failed, or the core does not answer at the start (after about 8 s): "core didn't start", "Check connection"; the message, "Retry" ⌘R, "Show log" | status line; main part |
| "Queued ‹n›" with a clock: only while the queue of this workspace is not empty; an entry that goes out as usual shows only after 1 s. In the warning colour when an entry needs an answer | status line, after the check |
| Not enough room: the name of the section and the usage go first, then "Check connection" is its stethoscope and "Queued ‹n›" is the clock and ‹n› | status line |
| "Check connection" also with a good connection | Help (off with no workspace window), palette (⌘K) |
| "Queued" also with an empty queue | palette (⌘K) |

### Status line

| Element | Place |
|---|---|
| "core stopped" with Retry, "core reconnecting" with "Retry now": the core of this Mac | status line |
| "‹computer› · offline since ‹time›" with "Retry now", in a workspace of another computer; it dials only that computer | the same place |
| "text not saved" with Retry: this Mac got a new connection and the disk did not take the unsent text. Nothing is sent, and Retry does the same steps again | the same place |

### Panel "Connection"

It shows the computer of the workspace in the window.

A popover above the status line, 460 pt wide, at most 400 pt of content, then it scrolls. Tab and ⇧Tab move, ↩ presses, Esc closes.

| Element | Place |
|---|---|
| "‹computer› · online" or "‹computer› · offline since ‹time›"; "Path This Mac" | first line |
| "Run check", "Checking", then "Run again" | button |
| "Clubmate answers", "Live updates"; a step for each plugin that crashed or stopped, with what to do; for another computer also “clubmate plugin restart ‹id›” | steps: running, pass, fail, skipped |
| A fail and what to do: "The core stopped. Use Retry to start it again."; "Clubmate isn't answering. Use Retry to restart it."; "An older Clubmate is running on this Mac. Use Retry to restart it."; "Clubmate was updated. Quit it and open it again." (the app's files were replaced while it ran) | under the step |
| "Checks each step to Clubmate on this Mac and says what to fix."; then "Everything answered." or "Something's off — see the steps above." and "Checked at ‹time›." | under the steps |
| "Recent attempts": result, path, duration, time, "‹n›×"; "No attempts yet". The list survives a restart of the app | last part |
| "Copy as Text" (then "Copied"), "Report a Problem" (offline: "Can't report — ‹computer› is offline") | ••• |

### Panel "Queued · ‹workspace›"

| Element | Place |
|---|---|
| ‹computer› | header, right |
| Waiting: "‹action› #‹id›", "‹computer› is offline · queued · ‹when›", the typed text, "Undo". A new task is "Add “‹title›”", a changed Note is "Note #‹id›". Only a message to an agent, a new session, a new task and a comment (a Note, a post on a card, a comment in an ask document) wait here; each other action is refused with its reason | row |
| "Undo" while the page holds newer text: "This page has newer text. Send or clear it first, then undo." | row, warning colour |
| The new-task form is empty after Add, and the reason form after its button, also while the first one waits | Backlog new-task form, reason form |
| "Dismiss" of typed text asks "Delete your text? This is its only copy." (Cancel, Delete) | the same alert |
| Refused: the reason in the danger colour, "Copy" for typed text, "Report", "Dismiss" | row |
| A second Note of the same task takes the place of the one that waits. A Note that changed on the computer meanwhile is refused; the row keeps the text | row |
| Older than 7 days: "Send now" (offline "Queue again"), "Undo" | row |
| "Unsent text from previous connections", under it that it can be read and copied only; for each text the workspace, the text and "Copy". Nothing sends it. It shows also offline and with no entry in the queue | under the rows |
| "This Mac has a new connection", "Your unsent text is kept. You can read and copy it: open the command palette and choose “Queued”." | alert, once, when such text appears |
| "Nothing queued" | in place of the rows, when there is no old text too |

### Refused actions

| Element | Place |
|---|---|
| "Can't ‹action› — ‹computer› is offline · as of ‹time›", from the menu of a row "Can't do “‹action› · ‹row›” — …", 3 s; the same words as on iPhone and iPad | band at the bottom of the window; in the Settings window when that one has the keys |
| "‹computer› stopped answering. Check there whether it did run: ‹action›." | the same band |
| "The action could not be saved on this device": the core did not take it either; the text stays in the field | the same band |
| "Can't Save Drafts": the storage of this Mac did not open; what is at risk and what to do; "OK" | alert at the start |

Paired devices, the relay and the computers that this Mac uses are in Settings › Connections (`mac-devices.md`). The windows already show the workspaces of the computers that this Mac is paired with.

## A plugin crashed

| Today | Place |
|---|---|
| The core starts it again after 1, 2, 4, 8 s: state `backoff`. At the 5th crash in one minute it gives up: state `failed` | core |
| Mac, Backlog, Wiki, Terminals, Cron, Processes, the document window: "‹Plugin› crashed, restarting" or "‹Plugin› stopped", the last error, "Restart"; a page that was read before stays under it. The other sections stay in the dock and **their panes are empty with no text**. An open session, terminal and nvim stay | main window |
| Mac: "‹Plugin› crashed, restarting" (warning) or "‹Plugin› stopped" (danger), the last error, "Restart" | card in the settings page of the plugin; in Plugins only the stopped one |
| Mac: "restarting" or the badge "failed" on the row; "‹n› failed" on Plugins in the settings sidebar | Settings › Plugins |
| iPhone, iPad, nothing saved: "‹Plugin› Stopped", the last error, "Restart" | whole page |
| iPhone, iPad, with a saved page: "‹Plugin› stopped", the last error and "showing saved page", "Restart"; the page stays | line above the page |

## An action that this device or computer cannot do

| Today | Place |
|---|---|
| Terminals, VS Code and lazygit are not listed | iPhone, iPad: More |
| "Terminal — open it on the ‹Mac or server›" for a terminal; a diagram is left out with no words | iPhone, iPad: in place of the node |
| "‹node› isn't supported on the phone", "Update Clubmate on this phone to see it." | iPhone, iPad: in place of the node |
| "Answer on the ‹Mac or server›" for a question that the phone cannot draw | iPhone, iPad: card |
| "Can't ‹answer› — ‹Mac› is offline · as of ‹time›"; "Can't ‹answer› — access revoked" | iPhone, iPad: next to controls that are off |
| "‹Mac› stopped answering — it may have gone through, check before trying again" | iPhone, iPad: after a failed action |
| "Reveal in Finder" opens Finder on this Mac. iPhone and iPad do not have it | Mac: menus |
| Wiki "Edit", "New page" and a link to a code file open the editor on this Mac. iPhone and iPad have no Edit and no New page; a tap on such a link says "Open Wiki on ‹computer› to open this file." | wiki |

A queued action with no title of its own is "Message", "Comment", "Note", "Post" or "Action"; its code name never shows.
