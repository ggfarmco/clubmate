# VS Code integration

VS Code is its own plugin, `editor-vscode`, with its own VS Code page, next to Neovim (`editor-nvim`); Neovim has a dock slot (its sidebar lists the worktrees); the VS Code page has none, ⌘K opens it. It is off by default: turn it on in Settings › Plugins or with the palette's "Turn on VS Code…" (see [Editors setting](#editors-setting)); Settings › Plugins › VS Code (a group under the plugin list while the plugin is on) holds its own settings. When both editors are on, Settings › Code and terminal › Default editor picks which one `editor.open` (agents, `clubmate open`, tool cards) uses; the core resolves the capability, the editors never decide between themselves.

Both editors can run at once: VS Code's server and each worktree's Neovim are separate, and neither stops the other.

## Editors setting

First start asks nothing about an editor: Neovim is on for every new install and VS Code is off. An install that still has the old first-launch key (`core` / `onboarding` = `pending`) gets the same: the core no longer reads the key, so it keeps Neovim, silently. Existing installs keep their switches.

Settings › Code and terminal has the Neovim switch, the Neovim config row (shown while Neovim is on and its config is not imported; Import… starts the import in the front workspace, see [nvim integration](nvim-integration.md#import-your-nvim-config)), the VS Code switch, Default editor while both are on, and one caption for the state. The palette has the same switches as "Turn on VS Code…" (it also shows the VS Code section, where the licence and Accept & Download wait), "Turn off VS Code", "Turn on Neovim", "Turn off Neovim", and "Open Settings › Code and terminal". A switch has no confirmation: it is one switch back.

The core decides what this means once: `editor.state` (clients and plugins) returns `{enabled, review, nvimImport, importRow, caption, commands}`. `review` is `diffview` while Neovim is on, `vscode` with VS Code only, `hidden` with both off. `nvimImport` (`unasked`, `imported`, `declined`) is read from editor-nvim's storage. `importRow` says whether Settings shows the Neovim config row, `caption` is the line under the group, `commands` the palette entries. The Mac renders these fields and decides nothing; it reloads them on `plugin.changed` and `editor-nvim.import`.

With both editors off there is no editor page, and the agents plugin hides Full diff and Open in nvim; edit cards keep their inline diff. With VS Code only, Open in nvim stays (it opens VS Code, the `editor.open` default) and Full diff is hidden too, because only Neovim shows a review today.

## What it runs

Clubmate bundles no VS Code. It uses the user's installed `code` CLI, looked up on `PATH`, then at `/Applications/Visual Studio Code.app/Contents/Resources/app/bin/code`. Without it the VS Code section reads "VS Code not found — install it or turn VS Code off in Settings › Plugins".

- **Download, once per server version.** `code serve-web --host 127.0.0.1 --port 0 --connection-token-file <f> --accept-server-license-terms --cli-data-dir <cli> --server-data-dir <server>` runs only to fetch the VS Code server (about 600 MB unpacked). editor-vscode loads its page once, which starts the download, waits for `<cli>/serve-web/<commit>/bin/code-server` and stops it.
- **The server.** editor-vscode then runs the newest downloaded `bin/code-server` itself, as a plain child process (not a terminal session): `--host 127.0.0.1 --port <p> --connection-token-file <f> --accept-server-license-terms --server-data-dir <server>`. One server serves every workspace; each root is its own `?folder=`.
- **Port.** The first start picks a free loopback port and stores it (`vscode.port`); later starts reuse it, because the web view keeps the workbench's state (open editors, layout, hot-exit backups) per origin. Only when that port is taken does it pick and store a new one, which drops that state.
- **Token.** A fresh random token per start, in a 0600 file passed with `--connection-token-file`, never on the command line. The server listens on `127.0.0.1` only.
- **Lifetime.** It starts once the plugin runs and a workspace is open in a window, and stops when the plugin shuts down (VS Code turned off, the core quitting). Its pid is kept in `server.pid`: when the plugin was killed and left a server running, the next start stops that one (only if its command line names this server data dir) so the stored port stays free. If the server exits it is restarted once; a second exit within 30 s shows the error with Retry.
- **Settings.** Before each start, and on every theme change, editor-vscode merges into `<server>/data/Machine/settings.json` (other keys are kept): `workbench.colorTheme` Default Dark Modern or Default Light Modern from the app theme's `dark` flag (editor-vscode follows `theme.changed` itself and keeps the last flag in its kv as `theme.dark`), `chat.disableAIFeatures: true` and `workbench.secondarySideBar.defaultVisibility: "hidden"` (no Copilot chat; Clubmate's chat lives there), and `task.allowAutomaticTasks: "off"`, so a repo's `tasks.json` never runs on folder open, trusted or not. A theme change also bumps the webview's `rev`, which reloads the workbench.

- **Workspace trust.** Workspace trust stays on: the first time a folder opens, VS Code asks whether to trust it, and an untrusted folder opens in Restricted Mode (its `.vscode/settings.json` and `launch.json` settings meant for trusted folders, debugging and extensions that need trust stay off). That matters for PR branches pr-walkthrough checks out under `.worktrees/walkthrough/*`. Clubmate pre-trusts nothing: `--disable-workspace-trust` is server-wide, and VS Code keeps the trusted-folder list in the workbench's own storage in the web view, with no setting or flag to seed it per root.

## Where data lives

Under the plugin state dir, `plugin-data/editor-vscode/vscode/`:

| Path | What |
|---|---|
| `cli/` | `--cli-data-dir`: downloaded servers under `serve-web/<commit>/` (each new server version is a new download; old ones stay until removed) |
| `server/` | `--server-data-dir`: `data/Machine/settings.json`, user data and extensions installed from the Extensions view |
| `token`, `server.pid` | the current connection token and server pid |

Nothing goes to `~/.vscode` or the desktop VS Code's settings and extensions.

Before the split this lived under `plugin-data/editor-nvim/vscode/`. On start, editor-vscode moves that dir to its own when it has none yet, so downloaded servers, extensions and settings are kept.

## Extensions from your VS Code

The VS Code in Clubmate starts with no extensions; it never reads `~/.vscode/extensions`. Settings › Plugins › VS Code › Extensions → **Import from VS Code** (or `editor-vscode.import-extensions`) lists the desktop VS Code's extensions (`code --list-extensions`) and installs every one the server doesn't have yet with `code-server --install-extension <id> --server-data-dir server/`, one by one, from the Marketplace, so each gets the build that fits the server's VS Code version. The row shows "Installing N of M…" while it runs and then "Installed N · K failed: <ids>" (or "All your VS Code extensions are installed."); the VS Code section reloads when something was installed. The server must be downloaded first. Extensions added to the desktop VS Code later come over with the next import; removing one there doesn't remove it here. The command is destructive: an agent that calls it waits for your approval, since it installs code from the Marketplace.

## Consent and download

The VS Code server is under Microsoft's VS Code Server License Terms. The first time the VS Code section shows it explains that ("VS Code needs Microsoft's VS Code Server: about 600 MB, downloaded once per version, under the VS Code Server License Terms."), links the [terms](https://aka.ms/vscode-server-license) and offers Accept & Download. Only that button sets the consent, stored as `{"accepted": true}` under `settings` in editor-vscode's kv, after a confirmation; `editor-vscode.settings` reads it (`{accepted}`) and nothing else sets it. The button has `confirm`, so the core refuses an agent's `ui.event` on it, and editor-vscode takes `vscode-accept` only from its main slot of a workspace it shows or from its app-scoped settings slot (`editor-vscode.settings`, workspace `""`: Settings › Plugins › VS Code). Users who accepted before the split keep it: the core copies `vscodeAccepted` from editor-nvim's old `settings` key. An agent cannot accept for the user. Clubmate passes `--accept-server-license-terms` only after it. Accepting starts the download at once, even when no workspace shows VS Code. Settings › Plugins › VS Code › VS Code server reads Not downloaded (Accept & Download, or Download once accepted), Downloading the VS Code server…, Downloaded., or the failure with Retry; without a desktop VS Code it reads "VS Code isn't installed on this Mac…" and there is no Extensions row. While the server downloads, every workspace showing VS Code reads "Downloading the VS Code server…"; a failure shows its message and Retry. The failure stays until Retry or a restart (`editor-vscode.restart`).

## In the VS Code section

The main slot `editor-vscode.main` is a `webview` node (key `vscode`) at `http://127.0.0.1:<port>/?tkn=<token>&folder=<root>`, for the shown root: the worktree of the nvim on the Mac's Neovim screen (`ui.screen` `scratchRoot`), else home (a folder's own checkout, the first that exists, or the folder `editor.code-root` picked), the same rule as Neovim's (`editorroot.Roots.Follow` in `plugins/internal/editorroot`). It never switches a folder's worktree. The Mac keeps the page alive while the section is hidden; a root change navigates it to the new folder.

- `editor-vscode.open` (`editor.open` when VS Code is the default editor) switches no worktree: it loads the workbench of the shown root with `&payload=[["openFile","vscode-remote://127.0.0.1:<port><path>:<line>:<col>"],["gotoLineMode","true"]]`. This reloads the workbench. Later re-renders of that root keep the same URL, so they don't reload it again; a root change drops it. It focuses the VS Code section only when `focus: true` is passed by the user, like Neovim's open. Called by an agent it loads and focuses nothing: the reply is `{offered: true}` and the caller's transcript gets an [offer card](agents.md#offer-cards) whose key shows the VS Code page.
- The status slot `editor-vscode.status` reads `VS Code` and the branch. The agent chat panel (⌘B on a Wiki page) is not in the VS Code section.
- `editor-vscode.terminal` opens a terminal in the root (an agent's starts off screen with an [offer card](agents.md#offer-cards)); `editor-vscode.restart` restarts the server and clears a shown failure.
- Quickfix, Full diff (diffview, nrev comments), the chat's attach selection and Reveal in Finder are Neovim's and open in the Neovim section. `editor-nvim.unsaved` and the worktree switch guard see only Neovim's buffers; VS Code's hot exit keeps its own unsaved edits.

## Keys

While VS Code has focus, ⌘W, ⌘N, ⌘O, ⌘P and ⇧⌘P go to it; every other app menu key stays with Clubmate, so VS Code's ⌘K chords, ⌘B sidebar and ⌘J panel are shadowed (⌃` opens its panel). See [shortcuts](shortcuts.md#vs-code-vs-code-section).

The phone never shows the VS Code section.
