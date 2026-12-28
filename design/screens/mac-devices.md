# Phone and iPad: the devices page of Settings, Mac

Source: `client/Clubmate/App/DevicesSettings.swift`, `client/ClubmateKit/Sources/ClubmateKit/{RemoteDevices,NativeSetting}.swift`, `plugins/remote/{main,ui,settings_view}.go`, `plugins/remote/plugin.json`. Read from the code. The page is only on the Mac: `remote.settings` has `needs: ["local"]`.

| Today | Place |
|---|---|
| Open iPhone and iPad | The Mac reads `remote.settings`. The plugin supplies the rows and confirmations. Pair Device opens the native QR sheet in Settings. |
| Change Push while offline | The page explains why settings are unavailable. The switch keeps its confirmed value through reconnect. |
| **Allow and pair** | |
| Switch "Allow companion devices"; under it a line with a dot: what the Tailscale path says ("Listening on ‹host:port›", "Off", or why it does not listen), green, faint, amber or red by its severity | first group |
| Row "Pair a device", caption "Shows a code to scan with Clubmate on your iPhone or iPad.", button "Pair Device…": turns access on and opens the sheet with the code | first group |
| "Paired ‹device›" in green after a phone took the code | under the first group |
| The error of the last action in red, text can be copied | under the first group |
| Search words: Remote, QR code, scan, revoke, remove a device, tailscale, tunnel | Settings search field |
| **Pairing sheet** (native: no node draws a QR code) | |
| "Pair an iPhone or iPad", what to do, link to the App Store | sheet |
| QR code of the link; faint when it is too old | sheet |
| "Connects over Tailscale" with the host, or "Tailscale off on this Mac"; "This Mac" with its name; "Code: Expires in m:ss"; "Code expired" with "New code" | sheet, beside the code |
| The error, and why no phone can be paired now | sheet |
| "Done" (⎋, ↩): the code stops working. The sheet closes by itself when a phone took the code or access goes off | sheet |
| **Paired devices** (hidden when there are none) | |
| Icon iphone or ipad, name (else model, else id) | row; newest pairing first |
| Dot (green while connected) with "Connected", "Last seen ‹ago›" or "Never connected", the model, "Paired ‹date›" | under the name |
| "Revoke…" with "Revoke this device's access to Clubmate?" | row |
| **Push to phone** (hidden when there is no workspace) | |
| One switch for each workspace, by name; the first says "Questions, finished turns and stopped runs" | group |
| Spinner until the state is known; the error of one workspace in red under its row | row |
| **Relay** (only while access is on) | |
| Fold "Relay" with its state: "On, for when Tailscale can’t reach this Mac", "Off", or the failure | group, starts folded |
| Switch "Connect through Clubmate relay", "Phones reach this Mac through Clubmate’s relay when Tailscale can’t. End‑to‑end encrypted." | in the fold |
| "Relay server" with the host: only a relay that was set by hand | in the fold |
| The state of the relay path with a dot: green connected, amber connecting or signing up, red error, else faint | in the fold |
| "Relay key", button "Make a new relay key" with "Make a new relay key? Phones switch to it when they next connect." | in the fold |
| **Else** | |
| Link "Name and colour your devices see" to the page This Mac | bottom |
| Plugin off: row with "Turn on"; plugin stopped: card with why; no answer: "Companion devices don’t answer" with "Retry" | in place of the page |
| Port of the companion | command `remote.set-port` only, not on the page |
