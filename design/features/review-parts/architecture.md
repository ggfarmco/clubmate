# Card #57: review of a big card by its parts

The behaviour as built is in `docs/factory.md` § Review in Neovim and `docs/nvim-integration.md` § Review changes; this file keeps the reasons.

**Built differently:**

- The cursor of the list lives in the Factory (list prop `keyCursor`), and the decision flow draws the same rows as its own buttons, so no list node is shared.
- The last row is called `Changes after the parts`, its review `#48 after its parts`.
- `Scope` is `{id, title, about, tab, left, right}`: the Factory makes the words, editor-nvim only passes them.
- `nrev files` replies `{schema, files}`. The panel takes the category and the content id from it; reviewed and stale stay the rule of the Lua on the marks list.
- `nrev sent` takes `<id>@<updatedAt>`, so a comment that changed while the send ran stays open.
- A "no" of the lookup of a send is final only a minute after the press, or at once when the Factory answered with an error of its own.
- "Outside the parts" compares each part with the merge-base of its own parent, not of HEAD, so a later merge of main does not count.
- The line under the numbers says `N files changed outside the parts. Open Whole card to see them.`
Goal: the user opens any landed part and sees only its changes; the assembly is last; one Send takes each comment to the card once, with its part named.

## 1. Words

- **View**: one way to look at the card. `""` = the whole card, `<card>.<n>` (`agentsapi.PartID`) = a landed part, `assembly` = what came after the parts.
- **Scope**: the id of the view as `nrev`, the fork and `editor-nvim` keep it. For them it is an opaque string; only the Factory knows what it means.

## 2. What is compared

| View | Left | Right | Title (left / right of the panel) |
|---|---|---|---|
| Whole card | merge-base of `diffBase(b, c)` and HEAD (no change) | working tree | as today |
| Part | first parent of `Landing.Commit` | `Landing.Commit`, read-only | `#48.2 against #48.1`; first part: `#48.1 against main` (`landsIn`) |
| Assembly | the carried commit (below) | working tree, untracked files too | `Assembly against #48.2` |

**Carried commit** = the last landed part with the newer work of the target branch put on it, and nothing else:

1. `U = git merge-base <diffBase> HEAD` (the same base as the whole-card review, so the two agree on what is foreign).
2. `T = git merge-tree --write-tree <last part> U`. Exit 1 (conflict) is a good result here; its first line is the tree. Any other failure is an error.
3. `git commit-tree T -p <last part>` with `gitrepo.Identity` and the fixed dates `@0 +0000`, so the same input gives the same sha. The object has no ref. It is made again at each open, so a `git gc` does no harm.

New function `gitrepo.CarriedCommit(ctx, repo, last, upstream)` in `plugins/internal/gitrepo`, with the `mergePins` that `landed.go` uses. `gitrepo.Identity` stays as it is; the dates are extra env of this call.

Probe (scratch repo, 3 parts that change one file, 3rd lands before 2nd, git 2.54):

| Case | Result |
|---|---|
| main merged, nothing written after | empty diff (against the last part itself: 3 files) |
| own file + one line of the shared file, uncommitted | exactly these 2 files |
| main merged again, conflict in a line of a part | the diff shows the resolution; the left side has git's conflict markers |
| card rewritten on main as one squashed commit | same tree, so the last part need not be an ancestor of HEAD |
| time on `factory/48-card` | merge-tree 17 ms |

Conflict markers on the left are on purpose (git does the same in `--remerge-diff`). With `-X ours` a resolution that threw main's line away would show nothing, and that is the mistake to look for.

**Order of landing** comes from git, not from `Landing.At`: after a restart the landings are replayed and `At` is the time of the replay. `git rev-list --topo-order --reverse <commits> ^<diffBase>` (21 ms). A commit that git does not give goes by `At`, after the others.

**Changes outside the parts.** Code can reach the card's branch before the first part or between two parts (the card went back to the plan, a developer worked, new parts landed). No part and no assembly has it. For each landed part compare the carried commit of the one before it (for the first: the merge-base) with this part's parent. When a file differs, the list has one muted line: `N files changed outside the parts. See them in the whole card.` The commits do not change, so the answer is kept in memory. On #48: none.

## 3. Rows of the list: `plugins/factory/rules_review.go` (pure)

`reviewViews(card, parts, order, assembly)` gives the rows `{View, Name, Title, Against, Rev, Head, Total, Reviewed, Hidden, Known}`:

- Whole card, then the parts with state done and a commit in landing order, then the assembly. A part left out, open, or without a commit is not there.
- No such part: no list. `R` opens the whole card, as today.
- The assembly row needs `Split.Done` (every part closed, or the plan step ended and one developer builds the rest) and at least 1 file of any category. When the count failed, the row shows without a number, so work is never hidden by an error.
- **Selected**: the first part or assembly that is not fully reviewed; when all are, the whole card. The whole card itself is never "the first not reviewed": it is first in the list and would win each time. Before the numbers come: the first part. New numbers move the selection only while the user did not move it.
- A view with 0 counted files (only tests, only generated) counts as reviewed for the selection, but prints what is hidden (`12 tests`).

## 4. One count: `nrev files`

`nrev files --base <rev> [--head <rev>] [--scope <s>] [--generated <glob>]… [--tests <glob>]… --json`
→ `[{path, oldPath?, status, additions, deletions, category, contentId, reviewed, stale, comments}]`. This is the contract in the draft of #56 plus `scope`. Who lands second uses it.

- No `--head`: working tree + untracked (`ls-files --others --exclude-standard`, not when `status.showUntrackedFiles` is `no`). Flags as in the fork's `GitAdapter:tracked_files` (`--ignore-submodules --name-status`, the user's rename setting). An unmerged path is listed and never reviewed.
- `contentId` must be what the Lua writes today, or old marks are lost with no word: `git hash-object --stdin-paths` for files on disk (it applies the clean filters; do not hash in Go), the blob id for a commit, `deleted`, `directory`.
- `category`: the rules of `review/classify.lua`. The header `Code generated … DO NOT EDIT` is also read from the blob when the right side is a commit; the Lua reads it only from disk, so today a generated file would be code in a part and generated in the whole card.
- The nine vendored-folder patterns of `nvim-distro/lua/clubmate/plugins/git.lua` move into the built-in list of the fork, so a count with nvim closed knows them.
- **The panel of a host review reads this too**: in `diff_view.update_files` and `marks.refresh`, a view opened by the host takes `review_kind`, `content_id`, `reviewed` and `stale` from `nrev files`, by path. `,dv`, the index and file history keep their Lua (#56 says the same). A path that the reply does not have, or a failed call, falls back to the Lua and is logged.

New hidden command **`editor-nvim.review-progress`** `{items: [{cwd, scope, rev, head?}]}` → `{items: [{total, reviewed, tests, generated, files, open, error?}]}`, only for the factory plugin. The plugin owns the `nrev` path, so the count is there. When the view is open in nvim, it answers from the open review with that panel's filters; else from `nrev files` with the default filters (code shown, tests and generated hidden). So the row and the panel are equal also after the user shows tests. Items run one after another, 3 s each, 8 s for the call; an item that fails has `error` and no numbers.

## 5. Comments: `scope` and `sent` in `nrev`

Schema 4: `comments` gets `scope TEXT NOT NULL DEFAULT ''` and `sent TEXT NOT NULL DEFAULT ''` (two `ALTER TABLE`). An older `nrev` still works with the file: it names its columns and does not touch a newer version. Old comments are of the whole card.

- `add --scope`; `list --scope X` filters when the flag is given, also when it is empty; without it the list has all, each with `scope`.
- `nrev sent <id>… --to "#48"`: in one transaction, each comment that is open gets `status = resolved` and `sent`. `reopen` and a reply of the user clear `sent`, so a comment the user opened again goes with the next Send, with the user's replies in its text.
- Lua shows `✓ note · sent to #48 · …` in place of `resolved`.

**What a review shows** is the comments of its own scope: in the text, in the counters of files and folders, in the header, in the list of the panel, in `,rl`, in Copy and `,re`. Filter in `M.list`, `marks.refresh`, `marks.counts`, `clubmate.load_counts`, `refresh_counts`, `comments`, `pick`, `export`. In the text the present rule on side and rev stays, inside the scope.

**One buffer, two reviews.** The whole card and the assembly show the same working-tree buffer, and two neighbouring parts the same commit buffer. Comments are drawn on the buffer, so the scope is the one of the review in the current tab, and `TabEnter` draws them again. A buffer outside a review has scope `""`, as today.

Probe with a patched copy of the fork in the app's nvim: 5 reviews open at once and one comment in each (new line of part 1, removed line in the next part, part 2, assembly and whole card on the same line). Each showed only its own, in the text, the counters and the panel list, also after going back and forth.

**A fault the probe found.** To remove a mark, the Lua deletes the marks of *all* versions of the file (`marks.sync`). So `r` twice in part 3 removed the mark of the same file in part 1. Rule: when the right side is a commit, set and unset only that content id, and never show `changed since`. With a working tree on the right it stays as now, so to take a mark away in the whole card also takes it from the parts.

## 6. Opening

`factory.review-open {card, view?, request?}`:

- `card` is a landed part → the parent's worktree, `view` = the part (the phone's row on the part's page needs nothing new). A part at work → its own worktree, as today.
- `view` empty → the whole card. An unknown view, or a part that did not land, is refused before anything changes.
- It calls `editor-nvim.diffview {cwd, rev, head?, card, scope: {id, name, against}}`. `card` is always the reply of `factory.review-card` for the **parent**.

In `editor-nvim`:

- `reviewKey` gets `Scope`. With a scope the id is the hash of worktree + scope only; without one it is as today, so stored ids stay valid. One review per view: when the assembly is asked with another `rev` (main was merged), the old tab closes and a new one opens with the same id and stored state.
- `reviewTabHost` (kept in the tab) and `reviewState` (storage) get the scope, so after a plugin restart the open tab is adopted with its card and part. The adopt check uses the same id function.
- The host API becomes version 5 (`open` takes `scope`). Calls without a scope still accept 4: an nvim that ran through an app update answers `Restart Neovim to review a part` only for a part or the assembly.
- `editorapi.Review` gets `scope`; the topic keeps its fields. `Open` counts the own scope.

**The button and `R`.** New `reviewable(card)`: a landed part asks its parent; else the path is known **and the folder exists** (`os.Stat`, as `changeOf` does). It replaces `hasWorktree` at `view_card.go:295`, `view_gate.go:305, 334, 478`, `view_parts.go:543`, `decision.go:128`. `needsBase` keeps `hasWorktree` and its meaning, so the start of cards does not change. When it is false, the key `r` and the words `R open review` / `R review` leave the key lists and hints too (`cardKeys`, `gateKeys`, `partPageKeys`, `cardKeyHints`, `gateKeyHints`, `partKeyHints`, `partKeyLine`).

**Where the list is.** Mac only (`mac` of the event), as a page form of the kind `review` beside `formMove`, on the card page and the gate page. The final gate is also answered in the decision flow of the agents plugin (`decide_view.go`, `flowView.review`): `agentsapi.Decision` gets `Reviews`, and the flow on the Mac shows the same list. One function in `plugins/internal/agentsapi` beside `ReturnList` builds the node for both. The iPhone and the iPad keep their one row, which sends no `view`.

**Reading.** `R` starts a read when it opens the list. A mark or a comment in Neovim, the end or the question of an agent's turn on the card and a landing make the last result old. An old result is read again at once when a page shows the list or the card waits at a gate, else when the page or the decision flow next shows it. There is one read at a time for a card, in the background, outside every lock, on the pattern of `diffLater`. Rendering uses the last result, so names show at once and old numbers stay until new ones come. New executor method `ReviewBases(ctx, card, base, commits)` → order, parents, carried commit, files outside the parts (`noExecutor` answers `errWatchOnly`).

## 7. Send

- The sheet of a card review has the open comments of the whole worktree, under one heading for each view in list order. It opens also when the current review has none but another has. The names come from the card: `factory.review-card` also returns `views: [{id, name, title}]`. A scope with no name is `Another part`; its comments still go.
- A review with no card (sent to an agent session) sends only the comments of its own scope, as today.
- `factory.review-send` comments become `{file, line, text, view?, lineText?, old?}`. `old`: the comment is on the left side; `editor-nvim` works it out (`side = old`, and in a part also: `rev` is not the part's commit, compared as a prefix, since `rev` is short).
- The post has a heading for each view with its commit, and for each comment the file, line, the line's text (160 characters, safe in a code span) and `(old version)` for the left side:

```
Review: 3 comments

**#48.1 Stops are stored** · 764ac34a8
- plugins/agents/limits.go:41 `stop := s.last()`: why the last one?
**Assembly**
- docs/agents.md:310 `Stops are kept`: say for how long
**Whole card**
- …
```

A send with no `view` in any comment (a card with no parts) has no headings, only the line's text is new.

**Once only.** Post and mark are in two stores, so a crash or a timeout between them would send twice.

1. A press while a send runs does nothing (the sheet is busy).
2. Before the call `editor-nvim` stores `review-send/<worktree>`: `{key, card, ids}`. The key goes with `factory.review-send` and is stored on the thread entry (`Entry.Send`), also when it is a gate verdict.
3. Success → `nrev sent <ids>`, then the record is deleted. If `nrev` fails, the record stays with `done`, those ids do not count as open, and the mark is tried again.
4. A refusal of the Factory → the record is deleted, the comments stay open, the sheet shows the reason (as today).
5. No answer (timeout, restart) → the record stays. When a card review opens, when the sheet opens and before a new send, `factory.review-card {card, send: key}` says if an entry with that key exists: yes → step 3, no → delete the record. Clubmate never sends again by itself.

The record goes away with the worktree or after 30 days, with the other review state.

## 8. Files

| Where | What |
|---|---|
| fork `nrev/internal/store` | schema 4, `scope`, `sent`, `Sent(ids, to)` |
| fork `nrev/internal/files` (new), `cli` | `nrev files`, `nrev sent`, `--scope` |
| fork `lua/nrev/init.lua`, `lua/nrev/diffview.lua`, `lua/diffview/review/{marks,classify,panel}.lua`, `scene/views/diff/diff_view.lua`, `clubmate.lua` | scope filter, `TabEnter`, host views read `nrev files`, one-version unset, `sent to`, API 5 |
| `plugins/internal/gitrepo` | `CarriedCommit` |
| `plugins/internal/{editorapi,factoryapi,agentsapi}`, `pkg/cmdid` | scope, progress, comment fields, `Decision.Reviews`, the list node |
| `plugins/editor-nvim` | `review.go`, `review_open.go`, `review_send.go`, `review_client.go`, `review_lua.go`, `commands.go`, new `review_progress.go`, `plugin.json` |
| `plugins/factory` | new `rules_review.go` and `review_parts.go`, `review_send.go`, `executor.go`, `executor_local.go`, `viewer_lens.go`, `view_card.go`, `view_gate.go`, `view_parts.go`, `decision.go`, `timeline.go`, `plugin.json` |
| `plugins/agents` | `decide_view.go`, `decide_actions.go` |
| docs, same commit | `factory.md` § Review in Neovim, `nvim-integration.md`, `sdui-protocol.md` (diffview args), `shortcuts.md`, skill `diffview-fork` |

About 1,500 lines of code with the fork, so no parts. No new module, no new SDUI node. The fork lands first, then the pin.

## 9. Traps for the plan

- `entries()` of the host API gives only the files that the filters show (45 of 49 for 48.1: 4 are tests). `files` in the progress reply needs `filters()` counts too.
- Two open Neovim windows of one worktree do not exist, but two workspaces can show it: the send record is by worktree, not by review.
- The Lua filter is `scope and ((new and new) or (old and old and rev))`. Without the outer brackets part 1 shows the comments of part 2; my first patch had exactly this fault.
- The verdict entry is built in `gate.go:346` from the `Verdict`, so the key has to go through `Verdict` to reach `Entry.Send`.
- #56 moves this code to a plugin `editors`, #47 and #54 change the gate and the card page. Who lands second merges main.

## 10. Checks

The numbers are those of "Готово, когда".

| No. | How |
|---|---|
| 1, 2 | test card with 3 parts, as in the probe of § 2; also a second merge with a conflict |
| 3 | one Send over 4 views; then kill `editor-nvim` between the post and the mark: the next Send does not repeat |
| 4 | the probe of § 5, both ways, plus tab switching between the whole card and the assembly |
| 5 | row = panel for a part, the assembly and the whole card, also with tests shown; a copy of a real `review.db` with old marks gives the same marks before and after |
| 6 | a Done card with no folder: no button, no `R` in the keys or hints; a landed part while the card is open |
| 7, 9 | no list for a card without parts, a part at work, the phone |
| 8 | restart the plugin with a part's review open, then Send |

Tests to keep: the row rules (`rules_review.go`), `CarriedCommit` with a conflict, one send after a lost reply, and in the fork the scope filter and `nrev files` against the Lua on one repo.

## 11. Not taken

- **A database for each part**: one Send and the shared marks (decision 16) would need a merge of databases.
- **Telling the part from `rev`**: the Analyst's probe shows it is not possible.
- **Cherry-picking the parts on the merge-base for the assembly**: conflicts in the middle, and slower; `merge-tree` gives the answer in one step.
- **Counting in the Factory with git**: a second way to count, with other categories.
- **A status `sent`**: the `CHECK` on `status` means a rebuild of the table, and an older `nrev` would not know the value.
