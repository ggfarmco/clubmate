# Where the Mac app uses a path or a socket of its own disk

Source: the last message of the chat spike's session (25 Dec 2026), lines at main `4ae9ace6f`. "Seen" = it failed in the spike; the rest comes from reading. Arch-1 checked only `CoreLauncher.swift`. Paths are under `client/`; `Kit` = `ClubmateKit/Sources/ClubmateKit`.

| Place | What | Way |
|---|---|---|
| `Clubmate/App/AppModel.swift:249` | opens the local `core.log` | goes |
| `PaletteModel.swift:71` (Kit) | hides recent docs that are missing on this disk | goes |
| `Clubmate/Windows/Workspace/WorkspaceView.swift:187` | looks for `.git` (seen) | the core sends the field |
| `Clubmate/App/AppModel.swift:384`, `CoreLauncher.swift:16` (Kit) | starts and stops a core (seen: start) | only `local` |
| `Security.swift:50` (Kit) | needs a local `run/s` (seen) | only `local` |
| `Clubmate/App/WorkspaceSession.swift:223` | Reveal in Finder | only `local` |
| `Clubmate/App/WorkspaceActions.swift:48` | the home terminal uses this Mac's home path | only `local` |
| `Clubmate/Ghostty/TerminalSurfaceView.swift:233`, `SurfaceDeck.swift:75` | terminals attach by a local socket (seen); Neovim probably the same | only `local` in this work |
| `Composer.swift:162` (Kit) | a pasted image path stays text (seen) | `ui.blob.put`, done in #66.15 |
| `Clubmate/SDUI/ComposerPaste.swift:15`, `TerminalSurfaceView.swift:507` | pasted or dropped files send a local path | `ui.blob.put`: the composer is done in #66.15 (also its File…, which listed the files of the other computer); the terminal is only `local` |
| `Clubmate/SDUI/InputViews.swift` | a file dropped on the attachment field of a task sends a local path | refused with a banner, #66.15 |
| `Clubmate/SDUI/Agents/MessageImageViews.swift:206,234` | transcript images, result shots | `ui.blob`, done in #66.15: this disk is never read for a page of another computer |
| `Clubmate/App/WorkspaceActions.swift:110`, `RequestCardViews.swift:292` | folder pickers | only `local`; the connect card leaves the button out, #66.15 |
| `Clubmate/App/AppModel.swift:395` | board render | nothing to do: `board.render` reaches only a client of the same computer and the reply is the PNG |
| `BrowserTab.swift:80` (Kit) | browser screenshots | nothing to do: `browser.call` reaches only a client of the same computer; a screenshot in a transcript is a transcript image |
| `Clubmate/App/Diagnostics.swift:29`, `ReportSheet.swift:82` | diagnostics, reports | the core gives its own part |
