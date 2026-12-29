# Terminal apps as plugins

A terminal (TUI) app such as Neovim runs in a Clubmate terminal session and shows in its own section. `plugins/internal/tuihost` holds what every such plugin needs; editor-nvim is built on it, and `plugins/internal/tuihost/testdata/tuidemo` is the smallest one (it hosts `cat`).

## What tuihost does

- One session per worktree. A start, a restart and the view name their root (`host.Given` checks it: an absolute path of a folder or worktree of the workspace that is still there); no call falls back to a root on screen. The session is found again after a plugin or core restart: `Spec.Owns` says which running session of the plugin belongs to a (workspace, root); the default is a running session with that `Cwd` and `Spec.Title`. `code-root` still follows `ui.screen` `scratchRoot`, else home (`editorroot.Roots.Follow`).
- `host.View(ctx, h, workspace, root)` is the view of one root, for the plugin's route (`Spec.Route`, e.g. `editor-nvim.pane {root}`): "Starting ‹Name›…", then the terminal surface; "‹Name› is not running" with Start (action `start`) before the first start and after a close; "‹Name› exited (code N)" or "‹Name› failed to start: …" with Restart (action `restart`); `‹bin› not found in PATH` when the binary is missing (`tuihost.ErrMissing`). The host draws the route again (`Invalidate`) after each change of an instance. It starts nothing on open and never starts an ended program again. With `Spec.CleanExitCloses` (editor-nvim) an exit with code 0 is a close: the instance reads "not running" (it leaves the instances list) and `Spec.OnClosed` runs; another code still shows "exited". A restart, stop-root, close or worktree removal ends the session on purpose and never counts as an exit.
- `tuihost.BaseLaunch(bundled, name)` picks the bundled binary under `Contents/Resources/‹bundled›` when it is executable, else `name` in `PATH`, and sets `COLORTERM=truecolor`, `TERM=xterm-ghostty` with the bundled terminfo, and the bundled tools dir at the end of `PATH`.
- `‹Name› is busy, try again` (`tuihost.ErrBusy`) when stop-root cannot get the instance before its 55 s deadline.
- Restart (of the given root only), stop-root and release-root (the git plugin's worktree removal), close (quit the program of a root without marking it, as stop-root does: a later start starts it again; `save` first writes through a connection that implements `tuihost.Saver` (`SaveAll() error`); `Spec.OnClosed` runs after it stopped a running program), the unsaved check, `code-root`, and the bus topics `ui.opened`, `ui.screen`, `session.exited`, `workspace.updated`, `workspace.deleted`.
- When the plugin's connection type implements `tuihost.Unsaved` (`Modified() ([]string, error)`), restart, stop-root and close refuse while it lists an unsaved file (`unsaved buffers: …`), unless `force`; guard-switch refuses while a file inside the root is unsaved (`Save or discard unsaved changes first: …`) and has no `force`; a connection that does not answer gives `unsaved buffers: unknown (‹Title› not responding)`.

## Spec

| Field | What |
|---|---|
| `Name`, `Title`, `Route` | the name in views, the session title, the route that shows one root |
| `Launch` | the program: `Path`, `Args`, `Env`, `Unset`, `PathAppend`, `Addr` passed to `Attach`, and `Prepare`, run right before the session is created (nvim removes its stale socket) |
| `Owns` | optional: whether a session is this (workspace, root)'s, and its attach address |
| `Attach` | optional: connect to the program (nvim: RPC over `--listen`); without it the instance holds the zero connection (`tuihost.NoConn` is a ready one) |
| `OnAttach`, `Refresh`, `OnReset`, `OnWorkspace` | optional hooks: after a connect, after a restart, exit or workspace change, when an instance loses its session (under the instance's lock, together with dropping the connection: it must not call `Connected` or `SessionID`), when the workspace is read |

`Instance[C, X]` is one (workspace, root): `ID`, `Root`, `X` (the plugin's own per-instance state), `Connected()`, `SessionID()`, `Lock()`.

Instances start only on `<id>.start` or a command that needs them. `<id>.instances` returns `[{root, session, state}]` (`starting`, `running`, `exited`), each change is published on the bus topic `<id>.instances` as `{workspace, instances}`, and the listed roots are stored under `instances/<workspace>`, so the list survives a restart.

## Minimal plugin

`main.go` creates the host with `tuihost.New(spec)` and wires it into `pluginsdk.Main`: `Init` publishes `<id>.ready` and calls `host.Init(ctx, h, ready.Seq)`, `BusEvent` calls `host.BusEvent`, `h.Route` of the pane calls `host.View`, its actions `start` and `restart` call `host.Start` and `host.Restart` with the route's `root`, `Command` calls `host.Command` with the command id without the `<id>.` prefix. Each returns whether it handled the event, so the plugin can add its own topics, actions and commands.

`plugin.json` contributes the section, with `"sidebar": false` since the terminal is all it shows, and the commands tuihost answers:

| Command | Manifest |
|---|---|
| `<id>.restart` | `{"root", "force"}`, `root` required; restarts the instance of that root, or starts it |
| `<id>.instances`, `<id>.start` | `start` takes `{"root"}` (required), `"timeout": 60` |
| `<id>.stop-root` | `"handles": ["git.worktree.removing"]`, `"timeout": 60`; `{"root", "force"}` |
| `<id>.release-root` | `"handles": ["git.worktree.released"]`, `"timeout": 60`; `{"root"}` |
| `<id>.close` | optional, `"timeout": 60`; `{"root", "force", "save"}`; editor-nvim publishes `editor-nvim.closed` `{workspace, root, activity}` from `OnClosed` |
| `<id>.unsaved`, `<id>.guard-switch` | optional; `{"root"}` |
| `<id>.code-root` | optional; `"provides": ["editor.code-root"]` only for an editor |

The manifest declares the pane as a screen with the param `root` and the actions `start` and `restart`. See `testdata/tuidemo/plugin.json` and `plugins/editor-nvim/plugin.json`.
