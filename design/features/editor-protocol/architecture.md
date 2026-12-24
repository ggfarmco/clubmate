# Card #56: any editor through a protocol, reviews kept by Clubmate

The behaviour as built is in `docs/editor-protocol.md`, `docs/nvim-integration.md` (§ Editors setting, § Review changes) and `plugins/editors/MODULES.md`; this file keeps the reasons. § 18 wins over § 6, 7 and 17.

**Built differently:**

- `editorapi` holds only payloads and words; the watcher and the one press function `Open` are in `plugins/internal/editorcall`.
- A command is split by `bashcmd.Words`, the parser that Clubmate had. `{file}` and `{root}` are refused in each word with a sign of a script, for every program.
- The old topics are one table in `plugins/triggers/event.go`; `editor-nvim` does not pass them on, else a trigger would fire twice.
- `clubmate hold` gives the program its own foreground process group and turns the suspend key off in the terminal.
- `review/state` is also sent after a mark or a comment, since the file watch can be some seconds late.
- The phone row "now open on your Mac" comes from `toolCards` of `editors.state`; the Factory stores nothing.

`D1`–`D27` are the defaults in the card text, `C1`–`C19` its checks.

## 1. Changed defaults

| Default | Draft / card | Here | Why |
|---|---|---|---|
| D20 | The bus says that a request waits, the bridge fetches it | The bridge asks with a long poll (`agents.wait` works like this, up to 310 s) | No 64 KiB limit, no second round trip, nothing on the bus that agents may read. The poll is also the sign of life, so there is no heartbeat |
| draft | nvim client in the diffview fork | One Lua file in this repo, injected by `editor-nvim` | Open, list, selection and reload have nothing to do with diffview. An nvim that ran through the app update gets it at once, and lazy.nvim cannot drop it from `runtimepath`. Parts 1 and 2 need no fork change |
| D19 | `editor-nvim` relays the Send sheet and its events | `editors` owns the slot `editor-nvim.review` through `contributes.views` | The core has this mechanism (`agents` owns `editor-nvim.chat`). It needs one small core change (§ 8) in place of a relay of trees, events and replies |
| D19 | `editor-nvim` publishes the old topic again | `triggers` has a table of renamed topics | One event, one publisher. A relay publishes twice, and a trigger on both patterns would fire twice |
| draft | `editor.state` of the core gets the choice and the list | New command `editors.state`; `editor.state` keeps its fields and their meaning | The core must not know editors. "Can open" and "can review" become two answers |

## 2. Parts and owners

```
 editor (nvim, VS Code…) ── stdio, JSON-RPC ── clubmate editor (bridge) ── core socket ── plugin editors
 plugin editor-nvim: hosts nvim, injects the client                                        links · launch · reviews
 nrev: store of comments and marks, and the count (`nrev files`)
```

New plugin `plugins/editors`, with its own `MODULES.md`:

| Module | Owns | Decisions (`rules*.go`, pure) | Ports |
|---|---|---|---|
| `internal/links` | Connected editors: id, instance, name, roots, capabilities, session, last active; the requests that wait for each | `pick(links, root, capability)`, `gone(link, now)` | clock |
| `internal/launch` | The choices "Open files in" and "Open reviews in"; the terminals it started (§ 18); the table of known editors; found editors; start through a CLI | `target(choice, nvimOn, found)`, `mayLaunch(caller facts)`, `argv(editor, file, line, col, root)`, `column(text, byteCol)` | links, hosted, terminals (§ 18), disk and processes, storage |
| `internal/reviews` | Review records, counts, comments, people, Send sheet | `next(record, event)`, `reconcile(records, instance, open)`, `totals(rows, filters)` | links, hosted, nrev, git, storage, clock |

- `package main` is wiring: commands, `FSChanged`, bus events, slots.
- Port `hosted` is the only place that knows Clubmate's Neovim: `Start(ws, path|root) → {root, session}` (`editor-nvim.start`), `Instances()`, `Show(root)` (`FocusRoot` on the section). A link is the hosted one when its `CLUBMATE_SESSION_ID` equals the session of an instance. The core sets this variable and `CLUBMATE_WORKSPACE_ID` in each session (`sessionhost/host.go:605`).
- `editor-nvim` keeps: the section, start, close, restart, theme, config import, `code-root`, `terminal`, `reveal`, `stop-root`, `release-root`, **every** unsaved check of its nvim (branch switch, worktree removal, quit, restart: `tuihost`, no code moves), the status bar, the badge for a failed open.
- `git.worktree.removing` must stay on `editor-nvim`: git treats the sessions of each plugin that handles it as "the editor's own" (`plugins/git/consumers.go`, `removingOwners`).
- Shared: `plugins/internal/editorapi` gets the new types and `Watcher`, a cached `editors.state` renewed by `editors.changed`. `agents`, `docs`, `wiki`, `backlog`, `hooks` and `factory` read button words from it, so no render path makes a call.

**The map of modules changes, so the user has to say yes to:** the plugin `editors` with three modules, the ports above, `editorapi.Watcher`, the subcommand `clubmate editor`, `views` on a slot that a section declares (core).

## 3. Protocol v1 (`docs/editor-protocol.md`)

JSON-RPC 2.0, `Content-Length` framing, stdio of `clubmate editor`. Absolute paths; lines and columns from 1; columns in UTF-8 bytes. Unknown fields and notifications are ignored. A new method needs a capability, so v1 grows without a v2.

| Editor → Clubmate | Kind | Content |
|---|---|---|
| `initialize` | request | `{protocol: 1, editor: {name, version}, instance?, roots, capabilities, reviews?}` → `{protocol, app, nrev}` |
| `editor/roots` | notification | `{roots}`: folders were opened or closed |
| `editor/active` | notification | `{path?, review?}`: the file and the review in front |
| `review/state` | notification | `{id, state: open\|closed, worktree, baseName, base, head?, shown?: [category], tests?: [glob], generated?: [glob]}` |
| `review/send` | request | `{id}`: Clubmate opens its Send sheet; the editor never sends (D16) |

| Clubmate → editor | Capability | Content | Deadline |
|---|---|---|---|
| `editor/open` | `open` | `{path, line?, col?}` | 5 s, then "still opening", no error |
| `editor/locations` | `locations` | `{title, items: [{path, line, col?, text?}]}` | 5 s |
| `editor/selection` | `selection` | → `{path, startLine, endLine, text}` or null | 2 s |
| `editor/unsaved` | `unsaved` | `{root}` → `{paths}` | 3 s |
| `editor/reload` | `reload` | `{root}`, notification | - |
| `review/show` | `review` | `{id, worktree, baseName, base, head?, scope?, layout?, labels, about}` | 15 s |
| `review/about` | `review` | `{id, about}`, notification | - |
| `review/layout` | `review` | `{id, layout: inline\|split}`, notification: the window became narrow or wide | - |
| `review/close` | `review` | `{id}` | 5 s |

- `base` is the commit to compare with, `baseName` is what the user asked for (`main`, or the same commit).
- `instance`: an id of the editor **process**. It must stay the same when the plugin of the editor or the bridge starts again, and be new when the editor starts again. Without it the bridge makes one for its own life.
- `reviews`: all reviews open at this moment, each as in `review/state`. Left out = "I do not know" and ends nothing; `[]` = none is open. A client that fails to read its list leaves it out.
- `review/show`: the editor sends `review/state open` before its reply.
- How a large file opens is the editor's own matter.
- Comments, marks and the file list go through the binary `nrev` from `initialize` (D14).
- An editor that ends does **not** send `closed`. The document says so in its first section, since the whole rule "a review is not lost" stands on it.
- Another major `protocol`: an error that names both versions.
- Workspace: `CLUBMATE_WORKSPACE_ID`, else the workspace that holds the first root, else the error `Open this folder in Clubmate first`.

## 4. Bridge and link commands

`clubmate editor` (`internal/cli/editor.go`, framing in `internal/editorbridge`) holds the **present state** of its editor and no history: `initialize`, the last `editor/roots`, the last `editor/active`, and the set of open reviews (a `closed` takes one out).

| Hidden command, `agent: false` | Does |
|---|---|
| `editors.link-open {instance, editor, roots, capabilities, active, reviews}` | registers the link with that whole state → `{link, app, nrev}` |
| `editors.link-next {link, after}` | waits up to 20 s for requests with a number above `after`; `after` confirms the earlier ones. Manifest timeout 30 s |
| `editors.link-reply {link, id, result \| error}` | the editor's answer |
| `editors.link-notify {link, method, params}` | a notification or `review/send`; the plugin answers before slow work (a count, the Send sheet) starts |
| `editors.link-close {link}` | stdin closed |

- **Agents (C7).** The core knows an agent's process tree by the peer pid of the socket and refuses each command without `agent: true` on such a connection, also without `CLUBMATE_AGENT_SESSION` (`internal/rpc/caller.go`). So the five commands need no check of their own.
- **Limit of C7.** The core looks at the process group and the ancestors (`core/roots.go`). A process that left the agent's tree passes, as for each user-only command today. The docs say "from the agent's process tree".
- **Order.** The core and the plugin run each call in its own goroutine, so the bridge has one queue for `link-notify` and `link-reply`: one call at a time, the next after the reply. Only `link-next` runs beside it.
- **Restart (D4).** A failed or timed out call, or the answer "unknown link", means: drop the queue of notifications, call `link-open` again (0.2 s to 5 s apart) with the present state. Nothing is sent twice, and a lost `closed` shows as a review that is not in the list. The editor sees nothing. A request in flight fails for its caller.
- **Death.** `kill -9` of the editor closes stdin: the bridge sends all it has read, then `link-close`. A killed bridge: no poll for 30 s, the link is gone.
- A bridge of the old app version may run after an update. The five commands only grow (new optional fields).

## 5. nvim client

`plugins/editor-nvim/client.lua` (embed), run through msgpack at attach, as `hookLua` today. It has a version: the same one does nothing, a newer one replaces the older and its bridge. When the bridge dies, the client starts it again (0.2 s to 5 s apart).

- `vim.lsp.rpc.start({clubmate, "editor"}, dispatchers)` has the framing and the requests from the server.
- It takes over `openLua` (with the rule for files over 5 MiB, `lightFile`), `quickfixLua`, `selectionLua` and `checktimeLua`. `editor-nvim` keeps msgpack only for what it hosts, and that includes `modifiedLua`.
- It does **not** announce `unsaved`: `editor-nvim` guards its own nvim, so one nvim is asked in one way.
- The `instance` id is made once per nvim process and stays when a newer client replaces this one.
- Reviews go through the host API of the fork, version 4 or later. `initialize` has each open review with worktree, base and head (C8).
- **`:qa` is not a close.** Probe with the bundled nvim and the fork: `:qa`, `:qa!`, `:wqa` and SIGTERM send no `view_closed`; `:tabclose` does. The client also skips `closed` when `vim.v.exiting` is set. `,dq` and then `:qa` at once: the bridge drains stdin, so `closed` arrives. Not probed: `:DiffviewClose`.
- A failed open goes back as an error, and a `User` autocmd keeps the badge of today in the status bar.

## 6. Open a file

`editors.open` (provides `editor.open`): `{path, line?, col?, focus?, from?: "mac"|"phone"}`.

**Target**, from the stored choice (none is stored until the user picks):

| Choice | Neovim on | Neovim off |
|---|---|---|
| nothing | Neovim | none: no "Open in…" buttons (D24) |
| Neovim | Neovim | none |
| editor or own command (its own window, or a Clubmate terminal: § 18) | that one | that one |
| editor that is not on the Mac any more | error `VS Code is not on this Mac. Choose another editor in Settings › Code and terminal.` (D25) | the same |

**Who may start a foreign editor** (`mayLaunch`, closed by default):

| Caller | Answer |
|---|---|
| `Via` empty, no agent, no `Caller`: the Mac, `clubmate open` in the user's terminal | yes |
| `Via` is `agents`, `docs`, `wiki`, `backlog`, `hooks` or `factory`, **and** `from: "mac"` | yes |
| The same `Via`, **and** `from: "phone"`; or `Via` is `remote` | a Clubmate terminal: yes, quietly (§ 18). Its own window: refusal `offer.go opens in VS Code. Open it on the Mac.` |
| `Agent` with a session | an offer card `Open x.go:42 in Zed` |
| `Agent` without a session: cron, trigger, graph step (`automation.Executor` and `graphs/steps.go` set `Agent: true`) | refusal `offer.go opens in VS Code. Open it on the Mac.` |
| All others: unknown plugin, no `from` | the same refusal, also for a terminal |

- A plugin sets `from` out of its own event: `mac` when `ev.ByUser()` holds without `ViaRemote`, `phone` when it holds only with it. A caller that forgets it gets a refusal, not a window over the user's work.
- `from` is `agentHidden`, and a call with `Agent` never gets past the first check, so a `from` in the args of a cron job or a graph step does nothing. The button "open output" on a graph's page is `Via: agents` without `Agent` and sets `from` out of its event.
- With Neovim chosen nothing changes for any caller (D26).
- **Phone:** builds 1.0–1.3 show an event's error text in an alert (`SectionScreen.swift`, read in all four commits; 1.3 keeps it inside a decision page). No phone change.
- An offer card of `editor_open` must not move the Mac to the Neovim screen when the target is another editor (`offer.go`, `moveFor`): new move kind `none`.

**Start** (`launch/start.go`)

| Editor | Command |
|---|---|
| VS Code, Cursor | `code [<root>] --goto <file>[:line[:col]]` |
| Zed | `zed [<root>] <file>[:line[:col]]` |
| JetBrains | `open -na <app> --args [<root>] [--line N] [--column N] <file>` |
| Own command | split as shell words **once**, then put values into the words; no shell runs. `{line}` and `{col}` default to 1; a word that is only `{root}` goes away for a file outside a worktree |

- Found = the CLI in the app bundle (`/Applications`, `~/Applications`), else in `PATH`. A launcher in `PATH` whose app is gone does not count.
- Our column is in bytes. For a foreign CLI it is turned into characters from the text of the line.
- No `CLUBMATE_*` or `ELECTRON_*` in the environment, own process group, output to a small file and not a pipe. Exit code other than 0 → error with the last line of output. **Still running after 10 s → counts as opened and is not killed**: an own command may be the editor itself.
- No shell and an absolute path as one word, so spaces, Cyrillic and a file named `-x` are safe.

A chosen editor that is connected with `open` gets `editor/open` instead of its CLI. Its link is found by the name in `initialize` (table of known names).

**List of places** (`editors.locations`, provides `editor.quickfix`): the chosen editor when connected with `locations`, else Neovim when on, else the agent reads `No editor can show a list of places. Name them in your reply.` and no card is made (D22).

**Settings.** `editors` renders the slot `editors.settings` (SDUI), as other plugins of this page do (`PluginSlot`). In Swift only `SettingsPage.code.plugins` gets the id. The caption says that Clubmate does not see unsaved files in an editor without a link (D11). `captionNone` of the core loses "Open in editor are hidden", which is no longer true.

`editors.state` → `{open: {id, name} | null, review: {name} | null, choices, caption, problem?}`; topic `editors.changed`. Buttons: `open` null hides "Open in …", else `Open in ‹name›`; `review` null hides Full diff and the review buttons.

## 7. Reviews

### Record

`review/<id>` in the storage of `editors`:
`{id, workspace, worktree, baseName, base, head, scope, opener, recipient, titles, sent, card, shownBy, shown, tests, generated, usedAt}`

- **Id** as today, by the same function: hash of worktree, base **name** and head (`reviewID`, `review.go`). A merge of main does not change it. With a scope (#57): worktree and scope. A record is found by its id only.
- `shownBy` is the `instance` that last reported the review open.
- The base commit is fixed while an editor shows the review and resolved again at the next show. A record whose base commit is gone gives the error of today.

### States

`shown` = an editor reports it open. `kept` = no editor shows it. `ended` = the record is gone.

| Event | shown | kept |
|---|---|---|
| Show (button, offer, Full diff) | bring to front | start the editor, `review/show` → shown |
| Reported open (`review/state`, or in the list of `link-open`) | update filters, `shownBy` | → shown, `shownBy` |
| `closed` from the instance in `shownBy` | → ended, topic `closed` | → ended, topic `closed` |
| `link-open` of the instance in `shownBy`, the review is not in its list | → ended | → ended |
| `closed`, or a list without it, from another instance | ignored | ignored |
| Link gone (`:qa`, Quit, Restart, `kill -9`) | → kept, no `closed` | - |
| Plugin or core restart | → kept until the bridge reports again | kept |
| Worktree removed | → ended, `review/close` | → ended |
| 30 days since `usedAt` | not while shown | → ended |
| `editors.review-end` (the user) | `review/close`, → ended after the editor's reply | → ended |

- A record begins when a review is **shown**, never before.
- **`editors.review-end {id}`**: only the user, an agent is refused. When the editor does not close the review, the record stays and the user reads why; else the next report of that editor would bring it back. Marks and comments stay in `review.db`. The Designer decides if the badge gets "Close review".
- **No owner:** a record with no opener, no card and nothing sent ends when `shownBy` has had no link for 30 s. The time also runs from the start of the plugin, so a restart inside the 30 s does not keep the record for 30 days. No button in the app leads to it. Today this is the review of a landing from "While you were away". Its marks and comments stay in `review.db`. Full diff has an opener (the session, `commands.go:190`), so it stays, as D15 says.
- Not covered: the bridge is dead, the user presses `q`, and nvim quits before the bridge is back. Then the review stays with its badge; `Open review` and `q` end it.
- `usedAt` moves on show, mark, comment and Send. A recount does not move it.
- Nothing opens by itself when nvim starts (D15).
- A review reported open with an unknown id, whose id fits worktree, base name and head, makes a record. This is how reviews open at the update are taken over.
- `editors.ready {reviews: [id]}` at start replaces `editor-nvim.ready` for `agents`: `reviewBoard.closeAll()` goes, and the board drops only ids that are not in the list.

### Count: `nrev files`

The contract is § 4 of the design of #57 (`design/features/review-parts/architecture.md`): arguments, fields, `contentId` made by `git hash-object --stdin-paths` or the blob id, the words `deleted` and `directory`, the vendored patterns in the built-in list. Who lands first builds it, the other uses it. This card adds two demands: it opens `review.db` for reading only and makes none when there is none; and the reply is an object `{schema: 1, files: [...]}`, not a bare list. `reviews` refuses another `schema` with an error that names both numbers. #57 has a post about it.

- In the fork a review opened by the host takes list, category, id and marks from it. `,dv` and file history keep their Lua (D13).
- `totals(rows, filters)` in Go uses `shown` of the review, so `reviewed/total` equals the panel also when tests are shown (C5).
- **When to count again:** `FSChanged` for `review.db`, for a file inside the worktree of a record, or for its HEAD. The core's watch covers all worktrees of a workspace, so this works without nvim. A change of `review.db` is an action of the user: count after 150 ms, as today. A change in the worktree: at most one count in 2 s for one review, the last change always gets one. One count at a time per review, 10 s deadline. A failed count keeps the old numbers and is not stored.
- Counted on file changes: each `shown` record, and for each visible session the one `kept` record with the newest `usedAt`. All others when asked. So 10 old Full diffs of a session cost one count, not ten.
- The badge and `Open review` of a session take the same record: the topic carries `usedAt`, and `reviewBoard.progress` picks the newest by it. Today it picks by the order of the events, so a recount of an old review would take the badge.
- The count runs outside every lock. Rendering reads the last result.

### Offer from an agent (D27)

`editors.review` resolves base and head, counts files with `nrev files` and open comments with `nrev list`, and answers `offered`. **It stores nothing**: an offer that nobody presses leaves no badge. `OfferArgs` gets the optional `base` and `head`; `root` is the worktree of the review and `review` its id, as today. The press calls `editors.review-show {id, worktree, base, head, session}`, which makes the record with that session as the opener and starts nvim. An agent cannot give a scope, so the card has none. A new card can open its review again after a close. Neovim off: refusal with the reason, no record, no card (C10).

### Show

Editor = a link with `review` whose roots hold the worktree, last active first; else `hosted.Start` and up to 15 s for its link. Then `hosted.Show` when it is the hosted one and the call came from the user on the Mac.

### Send

`review_send.go` moves with its views. `agents.send-review`, `factory.review-send`, `factory.review-card` and `factory.thread-post {quiet}` accept `Via == "editors"` in place of `editor-nvim`. The Send button in the status bar of `editor-nvim` calls `editors.review-send-open {root}`.

## 8. Names

| New | Old, kept as an alias |
|---|---|
| `editors.open` (provides `editor.open`) | `editor-nvim.open` |
| `editors.locations` (provides `editor.quickfix`) | `editor-nvim.quickfix` |
| `editors.review`, `.review-show`, `.diffview` | the same with `editor-nvim.` |
| `editors.review-end` | none, it is new |
| `editors.selection` | the same |
| `editors.reload` (handles `git.worktree.switched`) | `editor-nvim.checktime` |
| `editors.guard-switch` (handles `git.worktree.switching`) | none: `editor-nvim.guard-switch` and `editor-nvim.unsaved` stay real commands of `editor-nvim` |
| `editors.review-progress` (#57) | `editor-nvim.review-progress`, when #57 lands first |
| topics `editors.review`, `editors.file`, `editors.review.current` | table in `triggers` |

- A real id wins over an alias, so `editor-nvim` drops its own in the same commit. The MCP server serves aliases without listing them, so a running agent may still call `editor_nvim_review`.
- `triggers`: a pattern matches a topic also by its old name; `fromOwner` checks the real one. Payload fields stay. Raw `bus` subscribers of the old topic get nothing; there are none in the repo.
- **Core:** `manifest.go` (view check) and `ViewDefs` accept a view on a slot that a section lists in `slots`. `SlotOwner` already looks at `views` first. The Mac and the phone see the same slot id.
- Stay for good: the section `editor-nvim`, its slots, activity ids `editor-nvim:<root>`, the offer value `editor_nvim_review`.
- `docs/nvim-integration.md` gets the two lists of C9, and a test holds them: names of `editor-nvim` outside the plugin, against the list.

**Guard of unsaved files.** git asks all handlers of `git.worktree.switching`, and one refusal stops the switch. `editor-nvim` answers for its nvim, also with `editors` off or down. `editors` answers for connected editors that announce `unsaved`; one that does not reply in 3 s refuses the switch with its name. In v1 this is only the test client of C6. Worktree removal does not ask foreign editors in v1.

## 9. Move of stored data

1. `editor-nvim` at start sends its `review/<id>` states (and `review-send/*` of #57) to `editors.reviews-import`, which takes them only from `editor-nvim`, and marks `reviews-handed` after success. It fails → again at the next start.
2. They have no base and head, so they are kept as "people of id X" for 30 days. When a record with that id comes (an open tab, or the same review asked again), it gets opener, recipient, sent and card.
3. The old keys stay, so a step back to the older app finds them.
4. Old offer card (no `base`): the id has a record → opens; else `The review was closed.` (D18).

## 10. Failures

| What | What the user sees |
|---|---|
| `editors` crashed | "Open in…" and reviews answer with the core's "unavailable"; nvim goes on; the bridge comes back by itself |
| `editors` turned off | No open, no review, no reload after a switch. Unsaved files in nvim still stop a branch switch |
| nvim did not connect in 15 s | `Neovim did not answer. Run Restart Neovim from ⌘K.` The record stays |
| `nrev files` failed | Old numbers; without any, the badge has the name and no numbers, never `0 files` |
| Storage failed on a change | The change is refused, memory stays as stored |
| Two links for one worktree | The one that was active last |

## 11. Order of work

Three parts on the card's branch. The app works after each.

| Part | Content | Files | Lines, about |
|---|---|---|---|
| 1. Link | plugin, `links`, bridge, client, open, locations, selection, reload, active file, the guard for foreign editors, aliases | `plugins/editors/{main,commands}.go`, `internal/links`, `internal/cli/editor.go`, `internal/editorbridge`, `plugins/editor-nvim/{client.lua,lua.go,quickfix.go,offer.go,commands.go,status.go,plugin.json}`, `pkg/cmdid`, `plugins/internal/editorapi`, `plugins/agents/{turn,actions,main}.go`, `docs/editor-protocol.md` | 1,300 |
| 2. Any editor | `launch`, `editors.settings`, `editors.state`, `Watcher`, words, `from` | `internal/launch`, `internal/plugin/editors.go`, `SettingsPage.swift`, callers: `agents/{offer,actions,askdoc,askdoc_page,askdoc_view,transcript_view,editor_review}.go`, `agents/graphs/stepview.go`, `docs/popup.go`, `wiki/ui.go`, `backlog/attachments.go`, `hooks/{screen,view}.go`, `factory/view_askdoc.go`, `Shortcuts.swift`, `docs/shortcuts.md` | 1,000 |
| 3. Reviews | fork: `nrev files`, host views read it (lands first, then the pin); `reviews`, Send, import, `views` in the core, topics | fork `nrev/internal/files`, `lua/diffview/…`; `internal/reviews` (from `editor-nvim/review*.go`, 1,650 lines with their views), `internal/plugin/manifest.go`, `triggers/{event,help}.go`, `agents/{review_progress,review_prompt,chat_panel,away_events}.go`, `factory/{review_send,thread}.go` | 2,600, of which about 1,400 move |

Part 1 keeps reviews on the old path: until part 3 the client has no `review` capability.

Docs in the same commits: `ARCHITECTURE.md`, `docs/{editor-protocol,nvim-integration,sdui-protocol,agents,code-structure}.md`, `internal/mcp/clubmate.md`, skill `diffview-fork`.

## 12. Traps

- `editor.state.review` in `transcript_view.go:680` decides two things. After part 2 "Open in" reads `open`, Full diff reads `review`.
- The alias of a command that `editor-nvim` still has does nothing and gives no error.
- `reviews` must not write storage or run `nrev` under the lock that rendering takes: store first, then show the copy.
- An empty list of reviews ends reviews. The client may send `[]` only when the host API answered.
- `closed` counts only from the instance in `shownBy`; a second nvim of the same worktree must not end it.
- `ev.Via` of an event from the phone is `remote`, but a command that `docs` runs for it has `Via: docs`. Only the handler of the event knows.
- #23 changes `offer.go`, #47 `chat_panel.go`, #57 the review files and the fork. Who lands second merges main.

## 13. Checks

| No. | How |
|---|---|
| C1, C2 | test app, nvim on: the list of the card; 1,000 places in one `editor/locations` |
| C3 | table test of `argv` with a stub CLI; then one real start of VS Code and Zed with `--user-data-dir` |
| C4 | six ways to end nvim, the plugin and the core with a review shown; state before = after. Also `q` while the plugin is stopped and while the bridge is killed: the review ends after the link is back |
| C5 | copy of a `review.db` with old marks: ids of the Lua = ids of `nrev files`, file by file, before the fork change lands. After a change of a file the check waits for the number (up to 3 s) |
| C6 | a client of about 80 lines in Python, written by an agent that gets only the document |
| C7 | `env -u CLUBMATE_AGENT_SESSION clubmate editor` from an agent's shell |
| C8 | trigger on the old topic; old ids; an old state imported with and without the open tab |
| C9 | the test of § 8 |
| C10, C11, C13 | test app with Neovim off, with a removed app, with an own command |
| C12, C15 | table test of `mayLaunch`; one event with `Via: remote` through `docs` and `wiki` |
| C14 | an agent's offer with nvim stopped: number of files, no nvim process |

Tests to keep: `next` (states), `mayLaunch`, `argv`, one bridge test through a plugin restart, `nrev files` against the Lua on one repo, the list of C9.

## 14. Not verified

- No foreign editor was started: the commands of § 6 come from `--help` of `code` and `zed`, and from the JetBrains documentation. JetBrains editors and Cursor were checked with a stub only.
- Whether Zed counts its column in bytes or characters.
- The 201 old marks were not compared with `git hash-object`; the one local mark matches a blob.

## 15. Not taken

- **Editor as a server with a lock file** (Claude Code, Gemini CLI): each plugin author writes a server, a token and discovery.
- **An id of a review made from the resolved base**: a merge of main would make a second record.
- **The guard of the hosted nvim in `editors`**: a guard against lost text must not depend on a plugin that can be turned off.
- **Clubmate counts with its own Go code**: a second formula beside `nrev`, and 201 marks depend on it.
- **Launch and links inside `editor-nvim`**: the plugin that the user turns off to leave nvim would hold the way to other editors.
- **`editors` in the core**: the core must not know editors, and a crash there takes the app down.

## 16. Changed after the review of Arch-2

1. The id uses the base name, as in the code; `identity` is gone.
2. `instance`, `shownBy` and the full list of open reviews, so a close is not lost while the link is down.
3. One queue in the bridge; it replays the state, not events.
4. All unsaved checks of the hosted nvim stay in `editor-nvim`.
5. An offer stores nothing. A review without an owner ends with its editor.
6. `baseName`, `review/layout`, large files in the client, a floor of 2 s between counts, `schema` in `nrev files`.
7. `editors.review-end`; one kept review per session is counted, and the badge picks by `usedAt`; the 30 s of a review without an owner run from the plugin's start too.

## 17. Added after the user's answer at the design gate (23 Dec)

The user wants to ask an agent inside Clubmate to set up an own command. Written by Designer-3; the shape follows `secrets.request` (an agent asks, only the user's press stores). No new module: it belongs to `launch`.

- **`editors.choose {command | editor}`**, `agent: true`. One of the two. From an agent it stores nothing: it checks, then makes an offer card (`agents.offer`, new tool `contract.OfferEditor`) and replies `{offered: true, name}`. From the user it sets the choice at once.
- **Refused to the agent, with the reason, and no card:** no `{file}`; the program is not found; an unknown placeholder; a line break, a control character or a bidi character; both or neither argument; an editor that is not on this Mac.
- **The press** (`agents.offer-take`, the user only) checks again, then stores the choice. The same check as the field in Settings. Program gone → card `gone`, "subl was not found.". A newer offer in the same session makes the older one `gone`, "A newer command is below.".
- **The command is shown whole.** `toolOffer` gets an optional prop `code`: monospace, wraps, never cut. It is the text that runs later without a permission card, so a cut is not allowed. The line "Instead of Neovim." is made when the card is drawn.
- **`editors.ask-agent`** (user only, in ⌘K as "Ask an agent to set up an editor command") = the button "Ask an agent" in Settings: `agentcall.Ask` with a prompt that asks for the editor, finds its command, calls `editors_choose` and then offers one file with `editor_open` as a test. No open workspace → the same banner as Import ~/.config/nvim.
- The choice is for all workspaces, as in Settings. The agent never starts the editor (C15).
- Phone: the card is "Offered on the Mac", as for each offer today. Nothing new.
- **Check for QA (C16):** ask an agent in a chat for an own command: the card shows it whole, files still open in the old editor; after the press they open in the new one. An agent that calls `agents.offer-take` is refused. A bad command makes no card.

## 18. Own command in a Clubmate terminal, and a console tool for reviews (user's answer at the gate, 23 Dec)

Where this section differs from § 6, 7 and 17, this section wins. It replaces D23 ("reviews only in Neovim"). Read in main 15574f12b; no app run, console programs were measured in a pty.

### Choices (module `launch`)

| Choice | Stored | Default |
|---|---|---|
| files | Neovim, an editor, or `{command, terminal: bool}` | Neovim while it is on |
| reviews | Neovim or `{command}` | Neovim while it is on |

- **A review command always runs in a Clubmate terminal.** For a program with its own window Clubmate cannot tell when the review is over.
- `editors.choose {for?: "files"|"reviews", editor? | command?, terminal?}`; `for` is `files` when absent; `terminal` with `reviews` is refused. The rest as in § 17, one offer card for each call, and the card names what it sets.
- `terminal` absent: true when the program is in the table of console editors (`vi vim nvim hx kak nano micro joe`, `emacs` with `-nw`), else false.
- **A console program with "its own window"** (a program of this table, `terminal: false`):
  - from an agent: `editors_choose` refuses, no card: `vi needs a terminal. Leave terminal out or set it to true.` Exception: nvim with `--server` or an argument that starts with `--remote`;
  - from the user in Settings: allowed, with the amber line `vi needs a terminal. Set Runs in to Clubmate terminal.`;
  - at a press: standard input is `/dev/null`. vi and vim end at once with exit 1, but nvim and nano hang (measured), so a program of this table that still runs after 10 s is stopped. Error of the press: `vi needs a terminal. In Settings › Code and terminal, set Runs in to Clubmate terminal.` This is the exception to "not killed" in § 6: without a terminal it shows nothing to the user.
- `editors.state`: `open {id, name, terminal}`, `review {id, name, counts}`. `counts` is false for a command. The name is made from the program (`tig …` → `tig`, `git …` → `git`); for `git -c core.pager=<x>` it is the pager only when that is `delta` or `diff-so-fancy`. The line of `hold` always names the program that ended (`git`). `review` also has `comparesItself`: then each button says `Open lazygit`, never `Review in lazygit`, and is not the primary button.

| Review target | Neovim on | Neovim off |
|---|---|---|
| nothing or Neovim | Neovim | none: buttons, badge and Full diff are hidden |
| command | the command | the command |

It holds for each review: Full diff, an agent's offer, a card, "While you were away". A list of places (D22) does not change.

### Placeholders

| | Files | Reviews |
|---|---|---|
| `{file}` | must be there | refused |
| `{line}`, `{col}` | 1 when unknown; may stand inside a word (`+{line}`) | refused |
| `{root}` | the worktree | the worktree |
| `{base}` | - | the resolved commit |
| `{head}` | - | the head commit; for a working tree the snapshot commit |
| `{range}` | - | `<base>..<head>`, so `{base}..{head}` is the same and is **not** refused |

- **Snapshot of a working tree** (only for a review with no head, and only when the command has `{range}` or `{head}`). `git diff <base>` hides new untracked files; `<base>..<snapshot>` shows them. `gitrepo.Snapshot` takes the tree with a copy of the index, so the user's index does not change; ignored files stay out. Tree equal to the tree of HEAD → HEAD itself, no commit. Else `gitrepo.CommitTree`, parent HEAD, subject `Uncommitted changes`, no ref. Without a ref git may remove it after two weeks (`gc.pruneExpire`); a new start makes a new one. Own deadline 10 s, no lock held; an error goes to the button, and no terminal starts. Measured in this repo (3,776 files): 0.3 s.
- **`{range}` is the one to advise, for nvim too.** `nvim -c 'DiffviewOpen {base}'` compares with the files on disk and is live, but it does **not** list new untracked files; with `{range}` it does (both run 23 Dec with our diffview fork, `show_untracked` in its git adapter). `{base}` stays allowed for one who wants the live side. The text of `editors_choose` says both.
- A review command with neither `{base}`, `{head}` nor `{range}` is allowed (`lazygit`), and the choice has `comparesItself: true`: the program gets the folder only and does not know what to compare. The rule looks at the placeholders, never at a list of names. The caption says so.
- **A placeholder inside the script of a shell (`sh -c "… {file}"`, also `bash zsh fish dash`) is refused**: a file name from the repo would run as code. Advice in the error: `sh -c 'vi "$1"' sh {file}`. This holds for § 6 too.
- Works without a shell: `vi +{line} {file}`, `hx {file}:{line}:{col}`, `git -c core.pager=delta diff {range}`.

### Start

Port `terminals` in `launch`: `New`, `Close`, `Instances`, `Show` over the commands of the terminals plugin.

- **The user-only check** of `command` looks at `Agent` and `Caller` (`terminals/main.go:205`). `editors` calls as a plugin: `Via: editors`, both empty, so it passes, as `agents/setup.go:508` does today. The check stays as it is. The gate is `mayLaunch` (§ 6) before the call: agent → offer card; cron, trigger, graph step → refusal.
- **Phone: a terminal starts, quietly.** One rule for files and reviews: a target inside Clubmate opens from the phone, a program with its own window is refused. It is the user's own press, and the phone sends no command, only "open". But the phone never moves the Mac (`CLAUDE.md`, `docs/shortcuts.md` § Where a thing opens), so `launch` passes `quiet: true` to `terminals.new` (the option exists): the terminal is in the list, the badge `Review` is there, and the screen on the Mac stays. For an existing terminal the phone's press does nothing more. On the phone the row "Review changes" of a card then says `… · now open on your Mac` in place of `… · on your Mac`; a press on a file in a document gives no sign, as with Neovim today. The next press on the Mac shows it. With Neovim it stays as now (D26); there the phone's press does move the Mac today, see the backlog.
- **Trap: an ended terminal has no text today.** The session host goes with the program, `session.read` answers `ErrNotRunning` (`internal/session/io.go`), and the screen is replaced by "Terminal exited (code N)" with Restart and Close (`terminals/view.go`, `mainView`). An error could not be read. So the program runs under a small wrapper in the same terminal: hidden subcommand **`clubmate hold -- <program> <args…>`** (`internal/cli/hold.go`). It gives the terminal to the program and waits:
  1. exit 0 after 2 s or more → `hold` ends with 0, the terminal closes;
  2. **`vi` with exit 1 after 2 s or more is a normal end, as case 1.** `/usr/bin/vi` returns 1 after an ordinary `:q` when the user mistyped a command or a search found nothing before. Only for a program with the name `vi`: vim, view and nvim return 0 there (measured 23 Dec on this Mac), so their exit 1 is `:cq` and stays an error. A list in `hold`, with one row;
  3. another exit code → the text stays, and under it one line, red: `vi exited (code 1).  ↩ restart · q close`;
  4. exit 0 in less than 2 s → the same line without a code, `git finished.  ↩ restart · q close`: `git diff` with a short diff ends at once and would only flash.
  `q` ends `hold` with 0; ↩ runs the program again, the same key and word as Restart on a terminal that exited (`docs/shortcuts.md`). ⌘W closes with no question there: `terminals.busy` must not count a `hold` that waits on this line, and while the program runs it names the program, not `clubmate`. The program and `hold` share the process group, so ⌃C reaches the program; `hold` ignores it.
- **↩ runs a review again with the changes as they are now.** For a review the start is `clubmate hold --review <id> -- <argv>`. The first run takes the ready argv, so an error of the first start is on the button. On ↩, `hold` asks `editors.review-argv {id}` (hidden, not for agents; the terminal is the user's), which makes a new snapshot and fills in the command **stored with the record**, not the present choice. No answer in 15 s or an error → `Couldn't read the changes: <error>` and the same `↩ restart · q close`; the old argv never runs silently. `hold` cannot make the snapshot itself: `internal/cli` may not import `plugins/internal`, and the placeholders belong to `launch`. For a file ↩ runs the same argv.
- `terminals.new` gets the optional `once: true` (`agentHidden`, only with `command`), stored in the terminal's record: **exit 0 closes the terminal.** The terminals plugin does it itself, since it owns the record; one that ended while the plugin was down is closed at its start. Any other end is as today. Without `once` nothing changes, the setup terminals of `agents` too.
- **Back to the screen before:** new topic `terminals.closed {workspace, activity}`, when `once` closed a terminal. The Mac does what ⌥⌘T does on the Terminals screen (`ScreenRules`, `.back(screens.back)`), only when this terminal is on screen and has the keys. Else nothing moves. Model: `editor-nvim.closed` → `WorkspaceUIStore.nvimClosed`. It is the user's own `:q`, so the rule "background work never moves the Mac" holds.
- Working folder: the worktree; for a file outside a worktree the default of `terminals.new` (first folder of the workspace). Title: `vi agents/offer.go` (with the parent folder), `git · any-editor`, `git turn 12 · any-editor`.
- `PATH` is the one of the login shell: the core loads it at start (`internal/shellenv`).
- **Same thing twice:** `launch` stores `terminal/<id> → {file | review}`. The same file or review shows its terminal; vi would else warn about its swap file. The line is not moved in this case. After an error the user sees the text and the line of `hold`, and ↩ runs it again. Two presses at once start one terminal. **Exception:** a review by snapshot is frozen, so a press first takes the tree; when it differs from the tree in the record, a new terminal starts and becomes the record's `terminal`. The old one stays as a plain terminal, renamed with `terminals.rename` to `git turn 12, old · any-editor`, so the list has no two equal names; the new one gets the plain title, the badge and "Close review" (its program is never killed, it can hold unsaved text), and its end ends no review. Another file → another terminal.
- Terminals plugin off: `Terminals is off. Turn it on in Settings to open files in vi.`
- Unsaved text in vi: Clubmate does not see it, as in each editor without a link. Before a worktree is removed git already lists the terminals that run in it (`git.worktree-sessions`).

### Review in a tool with no link

**It lives as long as its terminal is in the list.** The record gets `terminal: <id>`, `command` (the template) and `tree` (of the last snapshot; `editors.review-argv` updates it).

| Event | Then |
|---|---|
| The terminal is in the list, also while `hold` shows an error | the record is there; `Open review` shows the terminal |
| `hold` ended with 0 (a normal end, or `q` after an error), or the user closes the terminal | ended, topic `closed` |
| "Close review" | while the program runs, the same question as ⌘W (`“vi” is running. Close the terminal?`, menu `Confirm` as "Close Session"); then the terminal is closed with the program in it, ended. Neovim reviews: no question. "Close 3 reviews" asks once when at least one program runs |
| `editors`, terminals plugin or core restart | the record stays while `terminals.instances` has the id |
| Worktree removed | ended |

- **Not `kept` after exit 0** (the default of Designer-3). In Neovim `q` in the panel ends a review and `:qa` does not, because the panel tells them apart. A tool has one way out, and `q` in tig means "I am done". Kept would leave a badge with no number for each Full diff, for 30 days, and there is nothing to keep: no recipient, no count. Marks and comments are in `review.db` anyway. The way back is the button that opened it: Full diff, Review on the card, the agent's offer card.
- **A review that Neovim has shown** (`shownBy` is set) keeps its people: after the tool it goes back to `kept`, never to ended.
- A review that is open in Neovim now is brought to front there, also when the choice is a tool. Else the present choice decides.
- A terminal id that is missing in one event ends nothing: `reviews` asks `terminals.instances` first, since an older list can come late.
- **No count:** `editorapi.Review` gets `counted: false`; `agents` writes "Review". `nrev files` does not run for it, except for the number of files on an agent's offer.
- **No Send:** the Send sheet is on the Neovim screen, and a tool cannot ask for it. Comments that a tool writes with `nrev` are in `review.db`: agents read them, and the same review opened in Neovim shows and sends them. The gate of a card takes a comment as text, as now.

### The user's own nvim in a terminal

A plain program in this card. The client is put into an nvim over the socket that `editor-nvim` opened itself, and an nvim in a terminal has none. So it opens files and has no unsaved guard, no selection and no review panel. Loading the client into the user's own nvim is #2471. As "Open reviews in" it works as any tool: `nvim -c 'DiffviewOpen {range}'` shows all changes, new files too, as of the start; it is one word with a placeholder, which is allowed, since nvim is no shell and `{range}` holds only commit ids.

### Failures

| What | What the user sees |
|---|---|
| Program is gone at the press | `vi was not found. Choose another command in Settings › Code and terminal.` Nothing else opens |
| Program ends with an error | its text, and under it, red, `vi exited (code 1).  ↩ restart · q close` |
| Snapshot fails or takes over 10 s | the error on the button; no terminal, no record |
| Terminal could not start | the error on the button; no record is made |

### Work, map and checks

- Files, on top of § 11: `plugins/editors/internal/launch/{choice,placeholders,terminal}.go`, `internal/reviews/rules_state.go`, `internal/cli/hold.go`, `plugins/terminals/{main,instances}.go`, `plugins/terminals/plugin.json`, `client/ClubmateKit/…/WorkspaceUIStore.swift`, `ScreenRules.swift`, `docs/{shortcuts,agents,nvim-integration}.md`. About 530 lines: files in a terminal go into part 2, reviews in a tool into part 3.
- **Map (for the user's yes):** no new module. New are the port `launch` → terminals plugin, the option `once`, the topic `terminals.closed`, the hidden subcommand `clubmate hold` and the hidden command `editors.review-argv` that it calls.
- **C17:** `vi +{line} {file}` in a terminal: right line; `:q` closes the terminal and the user is back on the screen before; a typo `:Q` or a search with no match and then `:q` closes it too; `vim` with `:cq` leaves `vim exited (code 1).`, `q` closes it, ↩ starts vim again; the same file twice gives one terminal; an agent, cron, a trigger and a graph step start none; a press on the phone starts it and the Mac stays on its screen; the same press with an editor in its own window starts nothing and shows the refusal.
- **C18:** Neovim off, reviews in `git -c core.pager=delta diff {range}` or `lazygit`: Full diff, the card's Review and an agent's offer open it; the badge has no number; it goes after `q`; a restart of `editors` with the tool open keeps it; a review with a recipient from Neovim still has it after the tool. A new untracked file is in the `git diff {range}`, and `git status` is the same before and after; after an edit ↩ shows it, and so does a new press of Full diff; a review with a head shows that head.
- **C19 (table test):** each refusal of § Placeholders, an agent's `vi` with `terminal: false` refused and `nvim --server … --remote` accepted, among them a file named `$(touch x)` with `sh -c`.
- Tests to keep: the placeholder table and the state rule of a tool's review.
- Measured in a pty on this Mac: exit codes of vi, vim, view and nvim, and the four programs with no terminal. Not verified: how other console tools behave.
