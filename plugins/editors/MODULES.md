# Modules of `plugins/editors`

The map names the owner of each piece of data and of each file, so new code has one place to go. Rules: `docs/code-structure.md`.
A new row, or a port between two modules, needs the user's yes first.
Package main is wiring: it builds the three modules, decodes the arguments of the commands and connects the ports. It holds no lock and no state of its own. `links` imports neither of the other two; `launch` takes the type of a link from `links`; `reviews` takes types from both.

## Modules

| Module | Owns | Sections | Packages | Files |
|---|---|---|---|---|
| links | Which editors are connected: roots, capabilities, the requests to them, which one is the user's own Neovim | - | links | link_wire.go, linked.go |
| launch | The chosen editor and review tool, the start of an editor, the terminals it opened, the settings | - | launch | main.go, open_wire.go, launch_wire.go, settings_view.go, unsaved.go, worktree_open.go, code_root.go, finder.go |
| reviews | The reviews and their records: state, counts, offers, Send | - | reviews | review_wire.go |
