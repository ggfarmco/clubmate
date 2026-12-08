# Terminal apps as plugins

A terminal (TUI) app such as Neovim runs in a Clubmate terminal session and shows in its own section. `plugins/internal/tuihost` holds what every such plugin needs; editor-nvim and lazygit are built on it, and `plugins/internal/tuihost/testdata/tuidemo` is the smallest one (it hosts `cat`).

## What tuihost does

- One session per worktree. The shown root (the main slot's, the status line's and the review send's) is `ui.screen` `scratchRoot`, which the Mac fills from its container (the nvim with the keys), else home: a folder's own checkout (`editorroot.Roots.Follow`); the folder's selected worktree is never changed. The session is found again after a plugin or core restart: `Spec.Owns` says which running session of the plugin belongs to a (workspace, root); the default is a running session with that `Cwd` and `Spec.Title`.
- The main slot (`Spec.MainSlot`) shows "Starting ‹Name›…", then the terminal surface; when the program ends (quit, crash, a killed session) it starts again at once in the same root; when a program that started again this way ends again within 10 s, the slot shows "‹Name› exited (code N)" with Restart instead, so a program that fails at start does not loop (in memory: a plugin restart allows one more start). Only the shown root's program starts again; another root's program starts when it is shown. An instance never depends on the shown root to stay: every instance keeps its state, and a Mac that draws several roots (`ui.screen` `views`) mounts each by the session id in the instances list. A host with `Spec.OnDemand` (editor-nvim) is different: it starts nothing on open or on show, never starts an ended program again, and reads "‹Name› is not running" with Start until the program is started. With `Spec.CleanExitCloses` (editor-nvim) an exit with code 0 is a close: the instance reads "not running" (it leaves the instances list), never starts again by itself and `Spec.OnClosed` runs; another code still shows "exited". A restart, stop-root, close or worktree removal ends the session on purpose and never counts as an exit; "‹Name› failed to start: …" with Restart; `‹bin› not found in PATH` when the binary is missing (`tuihost.ErrMissing`).
- `tuihost.BaseLaunch(bundled, name)` picks the bundled binary under `Contents/Resources/‹bundled›` when it is executable, else `name` in `PATH`, and sets `COLORTERM=truecolor`, `TERM=xterm-ghostty` with the bundled terminfo, and the bundled tools dir at the end of `PATH`.
- `‹Name› is busy, try again` (`tuihost.ErrBusy`) when stop-root cannot get the instance before its 55 s deadline.
- Restart, stop-root and release-root (the git plugin's worktree removal), close (quit the program of a root without marking it, as stop-root does: a later start starts it again; `save` first writes through a connection that implements `tuihost.Saver` (`SaveAll() error`); `Spec.OnClosed` runs after it stopped a running program), the unsaved check, `code-root`, and the bus topics `ui.opened`, `ui.screen`, `session.exited`, `workspace.updated`, `workspace.deleted`.
- When the plugin's connection type implements `tuihost.Unsaved` (`Modified() ([]string, error)`), restart, stop-root and guard-switch refuse while it lists files inside the root (`unsaved buffers: …`), unless `force`; a connection that does not answer gives `unsaved buffers: unknown (‹Title› not responding)`.

## Spec

| Field | What |
|---|---|
| `Name`, `Title`, `MainSlot` | the name in views, the session title, the slot of the section's main view |
| `OnDemand` | optional: instances start only on `<id>.start` or a command that needs them, and are listed: `<id>.instances` returns `[{root, session, state}]` (`starting`, `running`, `exited`), each change is published on the bus topic `<id>.instances` as `{workspace, instances}`, and the listed roots are stored under `instances/<workspace>`, so the list survives a restart |
| `Launch` | the program: `Path`, `Args`, `Env`, `Unset`, `PathAppend`, `Addr` passed to `Attach`, and `Prepare`, run right before the session is created (nvim removes its stale socket) |
| `Owns` | optional: whether a session is this (workspace, root)'s, and its attach address |
| `Attach` | optional: connect to the program (nvim: RPC over `--listen`); without it the instance holds the zero connection (`tuihost.NoConn` is a ready one) |
| `OnEnsure`, `OnAttach`, `Refresh`, `OnReset`, `OnWorkspace` | optional hooks: before a start, after a connect, after a show, restart, exit or workspace change, when an instance loses its session (under the instance's lock, together with dropping the connection: it must not call `Connected` or `SessionID`), when the workspace is read |

`Instance[C, X]` is one (workspace, root): `ID`, `Root`, `X` (the plugin's own per-instance state), `Connected()`, `SessionID()`, `Lock()`.

## Minimal plugin

`main.go` creates the host with `tuihost.New(spec)` and wires it into `pluginsdk.Main`: `Init` publishes `<id>.ready` and calls `host.Init(ctx, h, ready.Seq)`, `BusEvent` calls `host.BusEvent`, `UIEvent` calls `host.UIEvent`, `Command` calls `host.Command` with the command id without the `<id>.` prefix. Each returns whether it handled the event, so the plugin can add its own topics, actions and commands.

`plugin.json` contributes the section, with `"sidebar": false` since the terminal is all it shows, and the commands tuihost answers:

| Command | Manifest |
|---|---|
| `<id>.restart` | `{"force": boolean}`; restarts every running instance of the workspace |
| `<id>.instances`, `<id>.start` | only with `OnDemand`; `start` takes `{"root"}` (empty: the shown root), `"timeout": 60` |
| `<id>.stop-root` | `"handles": ["git.worktree.removing"]`, `"timeout": 60`; `{"root", "force"}` |
| `<id>.release-root` | `"handles": ["git.worktree.released"]`, `"timeout": 60`; `{"root"}` |
| `<id>.close` | optional, `"timeout": 60`; `{"root", "force", "save"}`; editor-nvim publishes `editor-nvim.closed` `{workspace, root, activity}` from `OnClosed` |
| `<id>.unsaved`, `<id>.guard-switch` | optional; `{"root"}` |
| `<id>.code-root` | optional; `"provides": ["editor.code-root"]` only for an editor |

The section's main view is the slot `<id>.main` the plugin passes as `MainSlot`. See `testdata/tuidemo/plugin.json` and `plugins/editor-nvim/plugin.json`.

## lazygit

`plugins/lazygit` hosts the `lazygit` found in `PATH` (Clubmate does not bundle it) in the lazygit section, one per workspace worktree, in the worktree's root. It is off by default: turn it on in Settings → Plugins. Without `lazygit` in `PATH` the section reads `lazygit not found in PATH`. Quitting lazygit (`q`) starts it again at once; quitting it again within 10 s shows "lazygit exited (code 0)" with Restart. It reads your own lazygit config. Its commands are `lazygit.restart`, and `lazygit.stop-root` and `lazygit.release-root` for worktree removal; none is agent-visible. The phone does not list the section (terminal-only, like Neovim).
