# Connections: the page of devices and computers in Settings, Mac

Source: `client/Clubmate/App/{DevicesSettings,ConnectionSheets,Connecting}.swift`, `client/ClubmateKit/Sources/ClubmateKit/{RemoteDevices,NativeSetting}.swift`, `plugins/remote/{access,main,pair}.go`. Boards and rules: `design/features/connect-computer/`. The page is only on the Mac and is native: the list of computers belongs to this Mac alone. The people of a workspace are on their own page (`settings-pages.md` § People of a workspace).

| Today | Place |
|---|---|
| "Open invitation" (primary, envelope); "Invite my device" (plus), off until this Mac is confirmed | top |
| "Find a person, device or computer", with a magnifier; it finds the name of a person too; "Nothing matches “‹text›”." It is there when a list has a row | under the buttons |
| "Added ‹computer›", "Paired ‹device›", "This Mac is confirmed. Your devices can connect again.", "This Mac is a new computer now. Invite your devices again." in green; the error of the last action in red, text can be copied | under the buttons |
| "Can't change these settings — ‹this Mac› is offline": the settings of this Mac are off and its devices are dimmed, the list of computers works. The frame has a yellow bar for this; the page uses its own line | under the buttons |
| Search words: Remote, iPhone, iPad, QR code, scan, revoke, disconnect, server, tailscale, https, relay, push, notifications, alerts; "push" finds Push to phone, and ↩ opens that fold | Settings search field |
| **Nothing connected** | |
| "No connections yet", "Open an invitation from your own computer, or invite your phone, iPad or another computer." | card in place of the lists |
| **Who can use this Mac** (hidden when empty) | |
| "You on ‹device›", "Access to ‹Mac› · Owner"; of a guest "‹name› on ‹device›", "Access to ‹Mac› · ‹role›", or "· ‹n› workspaces" when the access differs; "Connected", "Last seen ‹ago›" or "Never connected"; newest pairing first | row |
| "Revoke": "Revoke access for ‹device›?", "‹device› will lose access to every workspace on ‹Mac›. Your other devices will stay connected." Cancel has the ring | row |
| **Computers I use from this Mac** (hidden when empty) | |
| ‹computer›, "All workspaces · Owner", "Connected", "Connecting", "Last seen ‹time›", "Not connected"; "Access revoked", "Connection lost", "Not finished", "Not readable" in red | row |
| Why the line is down and what to do; "Open new invitation" when only a new pairing helps | under the row |
| "Disconnect": "Disconnect this Mac from ‹computer›?", the workspaces that go away here and stay there, "Your other devices stay connected.", how many unsent items are deleted | row |
| A computer of another person: the names of the workspaces that this Mac may open; "Access not known yet" before the first answer; "No workspaces now". Your own computer: "All workspaces · Owner" | row |
| **A request that waits** (also after a restart) | |
| "‹computer›", "Requests access to ‹workspace› · ‹access›", "Pending"; the code of 12 characters, "Read all 12 characters to ‹name› on a call. Someone else may have seen the invitation in chat.", "Only ‹name› can approve your request." | row |
| "Cancel request": "Cancel your request to join ‹workspace›?", "Keep waiting", "Cancel request" | row |
| It ended: "Not joined", the reason, "Paste another invitation" | row |
| **Open invitation** (in place of the buttons and lists) | |
| Field with "Paste", ✕ or ⎋ closes it. A click on a `clubmate://pair`, `clubmate://invite` or old `clubmate://board` link opens it filled | card |
| For, Computer, Access; "One use · 5 min · No call needed"; "Cancel", "Connect" ("Connecting"). A note when this Mac is connected to that computer already; a warning when that computer has another key | card |
| "Invitation already used", "Invitation expired", "This invitation is damaged", "This isn’t a Clubmate invitation", "This invitation is from this Mac", "… from another computer", "Another computer answered", "Choose the saved computer first", "The other computer needs an update", "‹computer› refused this invitation", "‹computer› didn’t confirm the connection": "Paste another invitation". "Update Clubmate on this Mac": "Check for updates". "Too many tries", "‹computer› needs an update" and a line that fails: "Try again" | card |
| The link of a person: "Join ‹workspace›?"; Invited by, Computer, Access; "Across ‹workspace›", "All boards" or a board by its name, each with "You can …" or "No access"; "‹name› will check your code on a call before you join."; "Cancel", "Request access" ("Requesting") | card |
| Of a person: "Invitation already used", "Invitation expired", "Invitation revoked", "Request refused", "Nobody answered in 24 h", "‹computer› has another key": "Paste another invitation". An old board link: "Shared boards are gone", "Ask for an invitation to the workspace." | card, or the row that waited |
| **New invitation** (sheet; also from Clubmate › Pair iPhone or iPad and the palette, in that window) | |
| For, Computer, Access; QR code; "One use · ‹m:ss› left"; "Scan or paste this invitation on your own device. No call needed."; "Copy invitation" ("Copied"); link to the App Store; "Keep this private. Anyone with it gets owner access." Tab and ⇧Tab go over Copy invitation, the App Store link and ✕; Space or ↩ presses | sheet |
| "Invitation expired", "New invitation"; the code is faint | sheet |
| ✕ or ⎋: the code stops working. The sheet closes by itself when a device took the code or access goes off | sheet |
| Not confirmed yet: why, and "Open Connections" | sheet in a window |
| **This Mac is not confirmed** (card; the list of devices and the settings of this Mac are hidden) | |
| Each state says that no device connects, the name and colour can't change and problem reports can't be sent | card |
| "Confirm this Mac": "Confirm with a phone", "Set up as a new computer" | card |
| "Waiting for your phone": "Show code", "Set up as a new computer" | card |
| "This isn’t the Mac that your devices know": "Set up as a new computer", "Check again" | card |
| "Connect your devices again" (this Mac has no key, as after an update from an older Clubmate): why, "Set up as a new computer", "Check again" | card |
| "Clubmate couldn’t verify this Mac", the reason: "Check again" | card |
| "Set up ‹Mac› as a new computer?": every paired phone and computer must be paired again, workspaces and sessions stay. "Its name, colour and port start again." | alert |
| "Confirm this Mac": QR code with the time that is left, "Code expired" with "New code" | sheet |
| **‹Mac›** (fold, "This Mac · Tailscale on · HTTPS on" or "This Mac · Incoming connections off", "Edit") | |
| "Name and colour" to the page This Mac | open fold |
| Switch "Allow connections to this Mac", "Your other devices." | open fold |
| "Tailscale" with a dot and what it says; "HTTPS address" with the address. Both are read only: Tailscale has its own app, the address is set for the core | open fold, while access is on |
| "Invitations include both. Clubmate uses the first one that answers." | open fold, when both work |
| "A phone lost the key of this Mac": "Show code", a QR code with no time limit that gives no access | open fold, when a device is paired |
| **Push to phone** (fold, "‹workspace› on · ‹workspace› off"; hidden when there is no workspace) | |
| "Questions, finished turns and stopped runs" once above the list; one switch for each workspace of this Mac. Spinner until the state is known; its error in red | open fold |
| Offline the switch keeps its confirmed value through reconnect | open fold |
| **Relay** (fold, phones only, while access is on): "On, for when Tailscale can’t reach this Mac", "Off", or the failure; no failure while the switch is off | |
| Switch "Connect through Clubmate relay"; "Relay server" with the host of a relay that was set by hand; the state with a dot; "Make a new relay key", which asks first | open fold |
| **Else** | |
| Plugin off: row with "Turn On"; plugin stopped: card with why; no answer: "Clubmate can’t read who uses this Mac" with "Retry". The list of computers stays | in place of the devices |
| Port of this Mac | command `remote.set-port` only, not on the page |
