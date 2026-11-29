# Terminal apps as plugins

A terminal (TUI) app such as Neovim runs in a Clubmate terminal session and shows in its own section. `plugins/internal/tuihost` holds what every such plugin needs; editor-nvim and lazygit are built on it, and `plugins/internal/tuihost/testdata/tuidemo` is the smallest one (it hosts `cat`).

## What tuihost does

- One session per workspace folder worktree (the folder's selected worktree, as `editorroot` tracks it). The session is found again after a plugin or core restart: `Spec.Owns` says which running session of the plugin belongs to a (workspace, root); the default is a running session with that `Cwd` and `Spec.Title`.
- The main slot (`Spec.MainSlot`) shows "Starting ‹Name›…", then the terminal surface; when the program ends (quit, crash, a killed session) it starts again at once in the same root; when a program that started again this way ends again within 10 s, the slot shows "‹Name› exited (code N)" with Restart instead, so a program that fails at start does not loop (in memory: a plugin restart allows one more start). Only the current root of the workspace (the folder's selected worktree) starts again; another root's program starts when it is shown. A restart, stop-root or worktree removal ends the session on purpose and never counts as an exit; "‹Name› failed to start: …" with Restart; `‹bin› not found in PATH` when the binary is missing (`tuihost.ErrMissing`).
- `tuihost.BaseLaunch(bundled, name)` picks the bundled binary under `Contents/Resources/‹bundled›` when it is executable, else `name` in `PATH`, and sets `COLORTERM=truecolor`, `TERM=xterm-ghostty` with the bundled terminfo, and the bundled tools dir at the end of `PATH`.
- `‹Name› is busy, try again` (`tuihost.ErrBusy`) when stop-root cannot get the instance before its 55 s deadline.
- Restart, stop-root and release-root (the git plugin's worktree removal), the unsaved check and the worktree switch (`code-root`, `workspace.updated`), and the bus topics `ui.opened`, `session.exited`, `workspace.updated`, `workspace.deleted`.
- When the plugin's connection type implements `tuihost.Unsaved` (`Modified() ([]string, error)`), restart, stop-root and guard-switch refuse while it lists files inside the root (`unsaved buffers: …`), unless `force`; a connection that does not answer gives `unsaved buffers: unknown (‹Title› not responding)`.

## Spec

| Field | What |
|---|---|
| `Name`, `Title`, `MainSlot` | the name in views, the session title, the slot of the section's main view |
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
| `<id>.stop-root` | `"handles": ["git.worktree.removing"]`, `"timeout": 60`; `{"root", "force"}` |
| `<id>.release-root` | `"handles": ["git.worktree.released"]`, `"timeout": 60`; `{"root"}` |
| `<id>.unsaved`, `<id>.guard-switch` | optional; `{"root"}` |
| `<id>.code-root` | optional; `"provides": ["editor.code-root"]` only for an editor |

The section's main view is the slot `<id>.main` the plugin passes as `MainSlot`. See `testdata/tuidemo/plugin.json` and `plugins/editor-nvim/plugin.json`.

## lazygit

`plugins/lazygit` hosts the `lazygit` found in `PATH` (Clubmate does not bundle it) in the lazygit section, one per workspace worktree, in the worktree's root. It is off by default: turn it on in Settings → Plugins. Without `lazygit` in `PATH` the section reads `lazygit not found in PATH`. Quitting lazygit (`q`) starts it again at once; quitting it again within 10 s shows "lazygit exited (code 0)" with Restart. It reads your own lazygit config. Its commands are `lazygit.restart`, and `lazygit.stop-root` and `lazygit.release-root` for worktree removal; none is agent-visible. The phone does not list the section (terminal-only, like Neovim).
