# Connection, connection check, send queue, crashed plugin, refused actions

Source: `client/Companion/App/ConnectionView.swift`, `OfflineRow.swift`, `MacIdentity.swift`, `QueueEntryRow.swift`, `BeforeUpdateView.swift`, `Plugins/More/MorePlugin.swift`, `Plugins/More/QueueSection.swift`, `Plugins/Agents/TaskViews.swift` (`QueuedLine`), `Plugins/Agents/AgentsPlugin.swift` (`ConnectionUnavailableView`), `SDUI/ScreenPage.swift`, `SDUI/Placeholder.swift`; `client/CompanionKit/Sources/CompanionKit/ActionQueue.swift`, `ComputerConnection.swift`, `Backlog.swift` (`canResend`); `client/Clubmate/Windows/StatusBar.swift`, `Windows/Workspace/WorkspacePanes.swift`, `App/PluginsSettings.swift`, `App/PluginSettingsPage.swift`, `SDUI/EventBanner.swift`; `client/ClubmateKit/Sources/ClubmateKit/ConnectionSupervisor.swift`; `internal/plugin/supervisor.go`; `client/Clubmate/App/ConnectionCheck.swift`, `App/QueueList.swift`, `App/ClientHost.swift`; `client/ClubmateClient/Sources/ClubmateClient/Link`, `Outbox` (the steps, states and words of all clients); `docs/remote.md` § Phone outbox. What is built, looked at in the apps; the last table was read from the code. ‹…› is a value.

## Connection state, iPhone and iPad

| Today | Place |
|---|---|
| Offline row, after a short grace: "Offline" or "Connecting…", under it the reason and "as of ‹time›"; a tap reconnects. The second line starts under the first. The row also shows when only the line of the new screens is down, for example when the versions do not fit | first row of Agents, Backlog, More and the other lists |
| Stethoscope "Check connection": opens the Connection sheet | right end of the Offline row |
| "Access revoked — pair again" (the Mac refused the access), "Relay access revoked — pair again" or "Pairing lost — pair again" (no access key on this device, the Mac does not recognise it, or a new pairing did not finish), with "Pair again"; opens pairing | the same row |
| "Offline", "This iPhone can't read its access key": before the first unlock, or the key cannot be read; it tries again by itself | the same row |
| Nothing saved yet: "‹Mac› Is Offline", reason or "Check that the Mac is awake and Tailscale is connected.", "Try Again"; "Access Revoked" or "Pairing Lost", "Pair Again"; "Connecting to ‹Mac›…" | whole page |
| "Online", "Offline since ‹time›", "Access revoked", "Relay access revoked", "Pairing lost", with the usage | More › This Mac |
| Connection ›, "Connect through" (Auto, Tailscale, Relay; only when the Mac has both), "Report a Problem…", "Pair a Mac…", "Forget this Mac" | Mac details |

## Connection check, iPhone and iPad

| Today | Place |
|---|---|
| Title "Connection", subtitle "‹Mac› · ‹state›", "Done" | sheet header |
| "Copy as Text" (then "Copied"), "Report a Problem…" | ••• |
| "Path": Tailscale, Relay or "Not connected"; with two paths also the choice, and the line "Change it in ‹Mac›'s details › Connect through." | first section |
| "Run check", "Checking…", then "Run again" | button |
| Tailscale steps: "Tailscale on this phone", "Find ‹name›", "Reach ‹address›", "Clubmate answers", "Live updates" | under the button |
| Relay steps: "Reach the relay", "‹Mac› at the relay", "The Mac's key", "Clubmate answers through the relay", "Live updates through the relay" | under the button; the steps of the active path first |
| "‹Plugin› crashed, restarting" or "‹Plugin› stopped", its last error, "Open ‹Plugin› and choose Restart."; for a plugin with no such page on the phone (Agents, Factory, Terminals and others) "Open Settings › Plugins on ‹Mac› and choose Restart." | after the steps of both paths, one for each such plugin |
| A step: running, pass, fail, skipped; its fact; on a fail what to do. A skipped step says why: "Skipped — no address answered" | row |
| "Checks each step between this phone and ‹Mac› and says what to fix."; then "Everything answered. Reconnecting now." or "Something's off — see the steps above." and "Checked at ‹time›." | footer |
| All steps of one path pass: the app reconnects at once | – |
| "Recent attempts": the last 50, equal ones in a row as one with "‹n›×"; result, path, duration, reason, failures in a row, "background", each address that failed; "No attempts yet" | last section |

What it tells apart, on each path: Tailscale off; no answer; port refused; access revoked by the Mac; relay access revoked; no access key on this device, or it cannot be read now ("This iPhone can't read its access key now.", "Unlock this iPhone and open Clubmate again. If it stays like this, pair again."); the Mac does not recognise the key of this device; the port opens but Clubmate is silent; relay down; the Mac not at the relay; the versions do not fit ("‹Mac› uses an older version.", "Update Clubmate on ‹Mac›."; "This app is too old to connect to ‹Mac›.", "Update Clubmate on this iPhone."); a crashed plugin.

## Send queue, iPhone and iPad

The rows have the words, details and questions of the panel "Queued" of the Mac (below).

| Element | Place |
|---|---|
| "Queued": every waiting or failed action, for all Macs, oldest first; an action that goes out as usual shows only after 1 s | first section of More |
| Clock; a warning mark when the row needs an answer, in the danger colour when it was refused; the action, then ‹Mac› and the time, then the change or the typed text | row |
| "Undo" alone. The text goes back to its page or to the sheet New; the text of a prompt from an open chat does not go back to the composer | end of the row |
| Other buttons ("Copy", "Send again", "Keep ‹value›", "Send now", "Queue again", "Report", "Dismiss") | under the text; one below the other when they do not fit |
| "Report" of a refused action | More only |
| Actions of the sessions, of Capture and of the screens not yet moved: the same row, "Send again" and "Dismiss" when they failed | More; on top of Backlog; under the task; above the composer; in the Agents list |
| "‹action› waits: this Mac's Clubmate is too old for it. Update Clubmate, or Undo." | note in More |
| "Can't Save Drafts": the storage of this device did not open; what is at risk and what to do; "OK" | alert at the start |
| "Couldn't Do That", "The action could not be saved on this device"; the text stays in the form | alert after the button |
| "This device could not save it": an action of the sessions was not taken, or its Undo was not (the row stays); in New: "Not sent: …" over the text, which is back in the field | where the action shows its errors |
| "‹action› didn't go through", "Access to ‹Mac› was revoked.", the typed text with "Copy"; "Report", "Dismiss": the Mac refused the access while the action waited. Pairing again does not send it. With "Relay access revoked" or "Pairing lost" the action stays waiting | row |
| "‹Mac› was paired again. Send now?" (offline "Send when connected?"), "Send now" (offline "Queue again"), "Undo": at the new pairing the app could not find out if the old access was still good, it had lost the old pairing or its access key, or the new pairing did not finish. With good access the action goes out with no question | row |
| "Couldn't Pair", "This device could not save it": the pairings or the queue cannot be read or written now; nothing changed | alert after pairing |
| "‹Mac› is being paired already. Wait until that ends.", "‹Mac› was forgotten meanwhile. Show a new pairing code on the Mac and scan it again." | alert after pairing |
| "Can't Forget the Mac": nothing was removed; or the app cannot read which Mac it was to forget, and connects to none | alert after "Forget"; alert at the start; under a new pairing, which is refused then |
| "1 item that was not sent is deleted too.", "‹n› items that were not sent are deleted too." | question of "Forget this Mac" |

### Before the update

What the queue and the new-task drafts of the older app held. It opens by itself one time, when no other sheet is open; "Done" leaves it in More.

| Element | Place |
|---|---|
| "Before the update", "Done"; "Nothing here sends automatically. Unsent items stay in More." | sheet |
| "‹Mac› · ‹workspace›" | heading of each group |
| "Add a task", "Edit #‹id›", "Detach #‹id›" and others: "Not sent" and the reason; the change, the typed text; "Copy", "Send", "Dismiss" | row |
| "New task draft": "Copy", "Dismiss" | row |
| "Older draft", "Not sent · ‹page›", the text; "Copy", "Dismiss": this device had two texts for one page, and the newer one is in the page | row |
| Sent before with no answer: "‹action› may have run", "Check it on ‹Mac› before trying again."; no "Send" | row |
| "Send" goes out one time: "‹Mac› · sending", then the row goes away. No answer: "may have run" | row |
| "Dismiss" asks "Delete your text?" or "Delete “‹action›”?" (Cancel, Delete) | alert |
| Offline: "Send" is off, "Can't send — ‹Mac› is offline · as of ‹time›" | under the group |
| "Before the update", ‹n› | More, a section of its own while a row is left |
| "Saved drafts and actions" in place of "Before the update", while an "Older draft" is in the list. Such a row never opens the sheet by itself | sheet and More |

## The Mac

With the computer online and an empty queue the status line shows nothing about either.

| Element | Place |
|---|---|
| Core lost for 0.5 s, or it does not answer: "● core reconnecting", "Retry now", "Check connection"; the page stays. "Retry now" waits 5 s for an answer: a core that answers keeps running and the line opens again; a silent one is ended and a new one starts; terminals keep running | status line |
| Core stopped, or 10 tries failed: "● core stopped", "Retry" ⌘R, "Check connection"; the reason in the tooltip | status line |
| First start failed, or the core does not answer at the start (after about 8 s): "core didn't start", "Check connection"; the message, "Retry" ⌘R, "Show log" | status line; main part |
| "Queued ‹n›" with a clock: only while the queue of this workspace is not empty; an entry that goes out as usual shows only after 1 s. In the warning colour when an entry needs an answer | status line, after the check |
| Not enough room: the name of the section and the usage go first, then "Check connection" is its stethoscope and "Queued ‹n›" is the clock and ‹n› | status line |
| "Check connection" also with a good connection | Help (off with no workspace window), palette (⌘K) |
| "Queued" also with an empty queue | palette (⌘K) |

### Panel "Connection"

A popover above the status line, 460 pt wide, at most 400 pt of content, then it scrolls. Tab and ⇧Tab move, ↩ presses, Esc closes.

| Element | Place |
|---|---|
| "‹computer› · online" or "‹computer› · offline since ‹time›"; "Path This Mac" | first line |
| "Run check", "Checking…", then "Run again" | button |
| "Clubmate answers", "Live updates"; a step for each plugin that crashed or stopped, with what to do | steps: running, pass, fail, skipped |
| A fail and what to do: "The core stopped. Use Retry to start it again."; "Clubmate isn't answering. Use Retry to restart it."; "An older Clubmate is running on this Mac. Use Retry to restart it."; "Clubmate was updated. Quit it and open it again." (the app's files were replaced while it ran) | under the step |
| "Checks each step to Clubmate on this Mac and says what to fix."; then "Everything answered." or "Something's off — see the steps above." and "Checked at ‹time›." | under the steps |
| "Recent attempts": result, path, duration, time, "‹n›×"; "No attempts yet". The list survives a restart of the app | last part |
| "Copy as Text" (then "Copied"), "Report a Problem…" (offline: "Can't report — ‹computer› is offline") | ••• |

### Panel "Queued · ‹workspace›"

| Element | Place |
|---|---|
| ‹computer› | header, right |
| Waiting: "‹action› #‹id›", "‹computer› is offline · queued · ‹when›", "Priority → High", "Note → ‹text›", "Note cleared" or the typed text, "Undo". Only the fields that the person changed, also when the form sends all; the name is the short name of the field; a new task is "Add “‹title›”" | row |
| "Undo" while the page holds newer text: "This page has newer text. Send or clear it first, then undo." | row, warning colour |
| The old value put back over an edit that waits is an edit of its own: "Priority → High", then "Priority → Normal". The last one wins | row |
| A page or a form that is opened again shows the values of the edits that wait; after Undo the value under it. An edit that is undone, or that asks, does not go out inside a later one | Backlog task page, edit form |
| The new-task form is empty after Add, and the reason form after its button, also while the first one waits | Backlog new-task form, reason form |
| Changed elsewhere: "Changed on ‹computer›", "Priority on ‹computer› · Normal", "Your change · High", "Send again", "Keep Normal"; for typed text "Copy", "Send again", "Keep current"; for text that the person cleared "Your change · cleared", with no "Copy" and no question about lost text | row |
| An edit of the same field that waits behind one that was changed elsewhere asks too | row |
| "Send again" asks "Change priority from Normal to High?" (Cancel, Set High), or for text or more than one field "Replace the newer version on ‹computer› with yours?" (Cancel, Replace) | alert on the window; then the panel opens again |
| "Keep current" and "Dismiss" of typed text ask "Delete your text? This is its only copy." (Cancel, Delete) | the same alert |
| Refused: the reason in the danger colour, "Copy" for typed text, "Report", "Dismiss" | row |
| Older than 7 days: "Send now" (offline "Queue again"), "Undo" | row |
| "Nothing queued" | in place of the rows |

### Refused actions

| Element | Place |
|---|---|
| "Can't ‹action› — ‹computer› is offline · as of ‹time›", from the menu of a row "Can't do “‹action› · ‹row›” — …", 3 s; the same words as on iPhone and iPad | band at the bottom of the window; in the Settings window when that one has the keys |
| "‹computer› stopped answering. Check there whether it did run: ‹action›." | the same band |
| "The action could not be saved on this device": the core did not take it either; the text stays in the field | the same band |
| "Can't Save Drafts": the storage of this Mac did not open; what is at risk and what to do; "OK" | alert at the start |

Paired devices and the relay are in Settings › iPhone and iPad; nothing there shows a connection from this Mac to another computer.

## A plugin crashed

| Today | Place |
|---|---|
| The core starts it again after 1, 2, 4, 8 s: state `backoff`. At the 5th crash in one minute it gives up: state `failed` | core |
| Mac, Backlog, Wiki, Terminals, Neovim, Cron, Processes, the document window: "‹Plugin› crashed, restarting" or "‹Plugin› stopped", the last error, "Restart"; a page that was read before stays under it. The other sections stay in the dock and **their panes are empty with no text**. An open session, terminal and nvim stay | main window |
| Mac: "‹Plugin› crashed, restarting" (warning) or "‹Plugin› stopped" (danger), the last error, "Restart" | card in the settings page of the plugin; in Plugins only the stopped one |
| Mac: "restarting" or the badge "failed" on the row; "‹n› failed" on Plugins in the settings sidebar | Settings › Plugins |
| iPhone, iPad, nothing saved: "‹Plugin› Stopped", the last error, "Restart" | whole page |
| iPhone, iPad, with a saved page: "‹Plugin› stopped", the last error and "showing saved page", "Restart"; the page stays | line above the page |

## An action that this device or computer cannot do

| Today | Place |
|---|---|
| Terminals, Neovim, VS Code and lazygit are not listed | iPhone, iPad: More |
| "Drawn on the Mac" for a diagram; "Terminal — open it on the Mac" for a terminal | iPhone, iPad: in place of the node |
| "‹node› isn't supported on the phone", "Update Clubmate on this phone to see it." | iPhone, iPad: in place of the node |
| "Answer on the Mac" for a question that the phone cannot draw | iPhone, iPad: card |
| "Can't ‹answer› — ‹Mac› is offline · as of ‹time›"; "Can't ‹answer› — access revoked" | iPhone, iPad: next to controls that are off |
| "‹Mac› stopped answering — it may have gone through, check before trying again" | iPhone, iPad: after a failed action |
| "Reveal in Finder" opens Finder on this Mac. On iPhone and iPad it is grey, with "Open Wiki on ‹computer› to use Finder." | Mac: menus; iPhone, iPad: wiki menus |
| Wiki "Edit", "New page" and a link to a code file open the editor on this Mac. On iPhone and iPad they are off, with "Open Wiki on ‹computer› to edit this page.", "… to add a page." or "… to open this file." | wiki |
