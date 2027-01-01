---
name: diffview-fork
description: Use when a task touches diffview in Clubmate's nvim — the fork 0xnorimori/diffview.nvim (sibling checkout ../diffview.nvim), the review panel in nvim, nrev review comments, the host API require("diffview.clubmate") that nvim/client.lua drives, ,dv ,dm ,dM keys, or bumping the diffview pin in scripts/tools.lock — or when asked what diffview can do.
---

# diffview fork

What the bundled diffview can do, where each part lives, and how a fork change reaches Clubmate. Read this instead of re-reading the fork.

## Upstream (sindrets/diffview.nvim)

| Feature | How |
|---|---|
| All changed files in one tab | `:DiffviewOpen [rev] [-- paths]` (`,dv`): working tree, `--cached`, any rev, `a..b`, `a...b` = vs merge-base; `--imply-local` puts the disk file on the right (LSP works); `-uno`, `-- :!path`, `-C<dir>` |
| File history | `:DiffviewFileHistory [paths]` (`,dh` = current file): most `git log` flags (`--range --follow --author --grep --since --no-merges --first-parent --left/right-only -L`), `-g --range=stash` for stashes; panel `g!` options, `y` copy hash, `L` commit details |
| Close / panel | `:DiffviewClose` (`,dq`, `q`), `:DiffviewToggleFiles`, `:DiffviewFocusFiles`, `:DiffviewRefresh` (`R`), `:DiffviewLog` |
| File panel | `<tab>/<s-tab>` next/prev file, `[F/]F` first/last, `s`/`-` stage, `S/U` stage/unstage all, `X` restore to left side (undoable), `i` list↔tree, `f` flatten single-child dirs, `zo h za zR zM` folds, `gf` `<C-w>gf` `e` open file, `g?` help |
| Layouts | `g<C-x>` cycles diff2 horizontal/vertical |
| Merge tool | conflicts get their own section, 3-way (also 4-way, 1-window); `[x/]x`; `<leader>co/ct/cb/ca`, `dx`; capitals = whole file; `1do 2do 3do` |
| Config | hooks `view_opened/closed/enter/leave`, `diff_buf_read`, `diff_buf_win_enter`, `files_staged`; keymaps per context (`false` disables); `default_args`; Mercurial adapter |

## Fork additions

| Feature | Keys / API | Code |
|---|---|---|
| Reviewed marks, keyed by file content | `r` (distro), `]f/[f` next unreviewed | `lua/diffview/review/marks.lua` |
| Review panel = the file panel: header (subtitle, base/changes, progress, `+/−`, comment count, checkboxes), footer (Send, Copy, comments) | `zc zt zg zr` filters, `gS`/⌘↩ send, `,b` show/hide (drawer in inline), `⌃w j/k` header/footer, mouse clicks | `review/panel.lua`, `review/classify.lua`, `scene/views/diff/render.lua` |
| Folder grouping | one folder per parent dir (`group_dirs`), `t` nested tree | `ui/models/file_tree/file_tree.lua` |
| Inline layout (narrow) | `set_layout("inline")`, removed lines drawn inline | `scene/layouts/diff_1_inline.lua` |
| New file in one pane, deleted file filler | a new file (A, ?) uses the inline layout in a split review too (`layout_class` per entry); a deleted file gets `╱` hatching + centred message | `clubmate.lua`, `review/fill.lua` |
| Review tabline | the user's `showtabline` stays; with no user `tabline`, `tabs()` names a review tab `Review · ‹changes›`; inline keeps the tabs and draws its strip in the pane's winbar, the drawer opens under it | `clubmate.lua` (`apply_tabline`, `tabs`, `strip`), `scene/views/diff/file_panel.lua` |
| nrev comments (SQLite `review.db`), threads of replies | `,rc` add, `,rr` reply, `,rl` list, `]a/[a`, `,rx` resolve, `,rd` delete, `,re` copy all | `lua/nrev/init.lua`; the Go CLI is `cmd/nrev` and `internal/nrev` of the Clubmate repo |
| Live refresh | watches `review.db` and the worktree; a path that is not listed and not ignored (`git check-ignore`, at most once a second) reads the file list again | `scene/views/diff/diff_view.lua`, `lua/nrev/diffview.lua` |

`nrev` CLI: `add|list|reply|resolve|reopen|delete|reviewed|sent|files|prune`, flags `--db --file --rev --side --type --text --note --author --status --scope --json --md`. `--scope` (an opaque string, `add` and `list`) says to which review of the worktree a comment belongs; a review draws and counts only its own. `sent <id>@<updatedAt>… --to <name>` (ids before the flag) closes open comments that did not change since; reopen and a user reply clear it. `files --json --base <rev> [--head <rev>] [--scope <s>]` lists the changed files with category, content id, reviewed and stale; the panel of a host review and `editors.review-progress` count from it, so a change of `classify.lua` goes into `internal/nrev/files/kind.go` of the Clubmate repo too (`nrev_files_spec.lua` compares them). Agents add comments with `nrev add` and answer one with `nrev reply <id> --text` (author `agent` by default; nvim passes `--author user`, which reopens a resolved comment and turns its resolution into an agent reply). `list --json` carries `replies` (omitted when none).

## Host API (`require("diffview.clubmate")`, `version = 5`)

`open(opts)` (`scope` for one of several reviews of a worktree) `info` `entries` `comments` `select(path)` `set_reviewed(path, want)` `toggle_reviewed` `next_unreviewed(dir)` `set_excludes(globs)` `set_meta(tab, {subtitle, base, changes, recipient, sent, title, about, tab, card, others})` `filters` `set_filter(name, shown)` `set_panel(visible)` `set_layout(layout)` `close` `reviews()` `subscribe(chan)`; the tab is an optional last argument (first for `set_meta`); calls return errors instead of echoing. Caller: `nvim/client.lua`; a fork older than v4 is refused, and one older than v5 for a review with a scope. Behaviour of the review: `docs/nvim-integration.md` § Review changes.

## Settings of the bundled copy

`nvim/fork.lua` sets up the copy that Clubmate ships (side labels, checkboxes, `q`/`e`/`s`/`r`); a fork in the user's own config keeps the user's settings. Every key is in `docs/shortcuts.md`.

## Landing a fork change

Pinned now: `81fe46465a69456c46d50d198b32a07ba94b3bb5`

1. Fork worktree on a branch (`git -C ../diffview.nvim worktree add ../diffview.nvim-<slug> -b <slug>`); spec in `lua/diffview/tests/functional/*_spec.lua`; `NREV=<file> make test` with `go build -o <file> ./cmd/nrev` of this repo (without `NREV` it takes `nrev` from `PATH`; the fork has no Go code; specs run one file at a time; unset `CLUBMATE_*` first). Busted traps: wrap a call that may return nothing in parentheses inside `assert.falsy((…))`; `.` in Lua patterns is one byte, write glyphs literally.
2. Squash into the fork's `main`, `git push origin main` (the pin fetches the GitHub archive).
3. In a Clubmate worktree: `scripts/tools.lock` line `diffview.nvim <rev> <sha256> <url>/archive/<rev>.tar.gz` with sha = `curl -sfL <url>/archive/<rev>.tar.gz | shasum -a 256`; same rev in `scripts/licenses/diffview.nvim/VERSION` and the `### diffview.nvim <rev>` heading of `THIRD_PARTY_LICENSES.md`, and the `Pinned now` line above.
4. `make app`, then open a review in your own nvim in a Clubmate terminal of the dev app: the copy in `Contents/Resources/nvim/diffview.nvim` is used when your config has no fork.
5. One squashed Clubmate commit naming `old → new` pin; update `docs/shortcuts.md`, `docs/nvim-integration.md` and this skill in it.
