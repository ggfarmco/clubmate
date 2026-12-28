# Card #64: implementation plan

Round 2: the six blocking points and N1 to N8 of Dev-3 are in (list in § 9).

Remote workspace, 1 of 4. Base `feat/remote-workspace` (`58d659fa0`). Written by the Developer for the builders of the parts and for the challengers.

Read in this order: the card, your part (§ 4), § 2 and § 3 of this page, then the sections of `architecture.md` (version 5) that your part names. Where the card text and `architecture.md` differ, version 5 wins ("a window of 3 frames" and "version 3" in the card are old; the gate has five points). Design: `final.html`. Facts about screens: `passports/`.

## 1. Summary

- 17 parts, about 30,000 lines, 2,000 of them moved. Growth of 1.4 to 1.75 gives 42,000 to 52,500, under the 60,000 of a card. The longest chain is 12,450 lines (42 %).
- `entries`, then `delta` and `stream` beside each other, are the "first part" of the card text. They give all four proofs of acceptance 0. **No other part starts before the gates of all three pass.**
- Then eight parts (the board starts five at most), then the Mac shell and the phone shell, then the other sections, connection and queue on each.
- Between the Go parts and the shells, the moved sections are blank in the shared branch. The user does not see this branch. Agents, Factory and Inbox must work in it all the time.

### Gate

| | What | Part | Pass |
|---|---|---|---|
| a | The core knows the app by its program path; `cm`, the MCP tool and a detached process of an agent are not the app | entries | each row of the table in § 2.6, started for real |
| b | A duplex stream through the relay | stream | 10 minutes, both directions, one forced cut, nothing lost or repeated |
| c | A paired phone signs in with its present token | stream | a copied state folder, no new pairing; a wrong Mac key is refused |
| d1–d3, d5 | `architecture.md` D3, "Ранняя проверка", points 1, 2, 3, 5 | delta | the numbers there |
| d4 | the same, point 4: a slow phone through the relay beside a fast one | the one of `delta` and `stream` that lands second (both ready at once: `stream` waits) | the numbers there |
| e | Can the core stop keeping a copy of the screen (user, 25 Dec) | delta | § 2.3 |

A gate that fails: the part does not land. The builder posts the numbers and the commands to the thread. The card goes to the architect. When only the processor fails and the cause is clear, the user gets the number and the cause. Nobody changes the limit of 10 %.

Baseline and new version are measured in one series on one commit base, with a fresh session for each run and the same tail in both. The stand is the branch `spike/v2-chat-screen` (`58e2cdf2b`): make a throwaway branch from the part, take `spike/v2chat/`, `Spike.swift` and `plugins/agents/spike_screen.go` over, and never land it. The stand held 180 rows against 60 of today: use one number for both. `Spike.swift` speaks the old protocol (it acks frames and reads the old operations): `delta` first writes a throwaway client for the stand that reads the new frames without acks, about 300 lines, not in its number.

Gate e compares: today = the chat on its present slot path; new = the chat on the new store. In both runs Factory is open on the old store, so its cost is the same on both sides.

## 2. Approach

### 2.1 Contracts that all parts use

`entries` writes these as types with stubs. A later part fills its stub and does not change a signature; a change of a signature is a post to the thread first.

Wire (Go in `pkg/contract/client.go`, Swift in `ClubmateProtocol/Client.swift`, one JSON fixture for both in `pkg/contract/testdata/client/`):

```
client.sign-in {app:{build,protocol,caps[]}, ticket?}
  -> {computer:{id,name}, core:{version,protocol,minProtocol}, subject:{person,device,local,rights[]},
      plugins:[{id,version,state,lastError}], caps[]}
client.grant {device, person} -> {ticket}                    plugin `remote` only; one use, 10 s
client.where {device?} -> [{device, workspace, route, params}]   open subscriptions of live connections
ui.open {workspace, route, params, env, presence, have?} -> {sub, epoch, rev, reset? | ops?}
ui.frame (notification) {sub, epoch, base, rev, ops | reset}
ui.rows {sub, list, before|after|ids, have, count} -> {rev, rows, gone}
ui.read {workspace, env, screens:[{route, params, have?}]} -> {screens:[{same | ops | reset | gone | large, rev}], next?}
ui.act {workspace, route, params, node, action, item?, value?, state?, seen?, requestId}
  -> {ok, nav?, offered?, code?, message?, current?}
ui.blob / ui.blob.put                                        256 KB chunks, kept 24 h
client.open {workspace, route, params, node?} -> {delivered | offered}     § 2.7
nav (notification) {workspace, route, params, node?}         to the client of the subject
```

`ui.read` is new against `architecture.md`. Reason: the phone must fetch 33 wiki pages and 981 open tasks in advance. One `ui.open` for each breaks the relay limit of 20 calls a second and the limit of 32 open screens. It makes no subscription; the plugin draws and forgets; a reply is at most 256 KB, `next` says how many entries were answered. A screen that alone is larger than 256 KB (a wiki page may have 4 MiB, one `document` node) is answered as `{large: true, rev}` and **counts as answered**, so each reply moves on by at least one entry. The client then takes that screen alone: `ui.open` with `presence: false` and `have`, stores the first frame, `ui.close`; one at a time, after the small ones, and paused while the user opens a page. One message larger than the queue limit may enter an empty queue (`architecture.md` D3), and `pkg/tunnel` splits a message into records of 64 KiB already. A page over 4 MiB is refused by the wiki as today; the prefetch notes it and goes on.

Go, for a plugin:

```go
ev.By                      // Subject{Person, Device, Local, Kind}: app | cli | agent | plugin
ev.Through                 // id of the plugin that passed the call on; set by the core
ev.May(right)              // bool
ev.IsOwner(plugins...)     // the owner, from any of the own devices; not through another plugin, except the named ones
ev.IsOwnerHere(plugins...) // the same, and By.Local
h.Route(id, fn)            // a screen on the new store; h.Screen stays for routes with `legacy`
ev.RequestID   // also in CommandRun
```

Swift, in `ClubmateClient/Contracts/`:

```swift
struct WorkspaceRef { computer, workspace }        struct ScreenRef { workspace: WorkspaceRef, route, params }
protocol CoreChannel      // call(method, params), notifications: AsyncStream, close(); one connection
protocol ClientStorage    // screen(ref), apply(ref, ops, rev), drafts, outbox entries; all of one change in one transaction
@Observable ScreenModel   // tree: SDUINode? (materialised), revision, status: loading | live | copy(since) | missing | stopped(PluginStop) | gone
                          // set(key, value), send(node, action, item, value)
protocol ActionQueue2     // enqueue, cancel, entries, answer; name to be chosen by `entries` without the "2"
```

### 2.2 Screens

- The renderers stay. `ScreenModel` **materialises** the tree: it applies `showIf`, `bind`, optimistic operations and folds, and gives a plain `SDUINode`. No renderer learns an expression.
- A combined `revision` counts frames and local changes, because `SDUIView ==` compares only `rev`. Each screen has its own key, because `SDUIDispatch ==` does not compare the sink.
- Expand, collapse, sort, drop and menu have no key in `on` today. `delta` adds them to `onKeys` (`internal/sdui/compile_action.go`); fold and sort run in the client only.
- A form is a route with a local object of at most 64 KB. Submit carries all values and `seen`.
- `root` is a route parameter. Agents and Factory read `workspace.worktree.set` until #65: so the Mac keeps `root` in `Place`, and in **one** marked place also calls `workspace.worktree.set`. No section of this card reads it.
- An unknown id is `gone`. Today `resolve` (`plugins/internal/automation/selection.go:90`, `help.go:61`) turns an unknown id into the **first** job. This must not come back in any plugin.

### 2.3 Two stores, and experiment e: no copy in the core

`factory.home`, `factory.page` and today's `cron.*` are screens of the present `ScreenStore`, through the adapter (`internal/sdui/adapter.go`), and `factory.page` has its own page for each device by `ScreenKey.Viewer` and `vary`. So `delta` does **not** strip this store. It writes a new one beside it (`internal/sdui/live.go`):

- A route **with** `legacy` in the manifest → old store, adapter, `Viewer`, `vary`, `Ack`, `minInterval`: no line changes. All of it goes in #65 with Factory.
- A route **without** `legacy` → new store. A Go part takes `legacy` out of the manifest in the same landing (`cron.*` in `go-automation`).
- `plugins/remote/ui2.go` is an unfinished phone path that no phone build reads (`docs/remote.md:150`): `entries` deletes it with its fields in `events.go`, `server.go`, `backend.go`, before `delta` and `stream` start.

For the new store try B first. Everything stays behind the new store and the SDK, so other parts do not depend on the result.

| | B (first) | A (fallback, version 5 as written) |
|---|---|---|
| Keeps the tree | SDK in the plugin, keyed | plugin and core |
| Makes operations, fingerprints, `ui.rows`, `ui.read` | SDK, once for each key env + caps + rights | core |
| Core keeps | revision, subscriptions, map node id → `right` | the same and the tree |
| Check of the screen | SDK before it sends; the core checks new nodes in the operations | core |

B passes when all are true; else A is taken and the user gets the numbers before any other part starts:
1. gates d1, d2, d3, d5 pass;
2. opening a screen: p95 not more than 10 % slower than today, for a screen that another client has open and for one that nobody has open;
3. a tree that the check refuses today is refused also in B: run all negative cases of the present compile tests against the SDK path, and one broken operation against the core;
4. a node with `right` and a client without it: the node is in no operation, no `ui.rows` and no `ui.read`; `ui.act` on it is refused. `internal/access` decides in the core, never the SDK;
5. `ui.act` that runs a command or a core primitive: the core asks the SDK for the action of `{rev, node, action}`, then does its own check of right and `needs`;
6. plugin killed while the screen is open: a client keeps its copy; a client without one sees `stopped`.

`pkg` does not import `internal`: what the SDK needs of the compile moves to `pkg/sdui`. The text of an agent's answer while it streams is not written to `internal/bus`: prove it with the size of `bus.db` before and after a run.

### 2.4 Order traps, known before the code

| Trap | Way | Part |
|---|---|---|
| `server.go:207` runs each request in its own goroutine: a request after `client.sign-in` in one batch can run first | sign-in is handled inline, before the async handler | entries |
| A queue that never blocks removes the backpressure of the bus backfill and `forwardUI` | backfill waits for room; a slot has at most one frame in flight | entries |
| "Sent" now means "queued" (`notifyClients` count is read by the CLI launch) | the CLI launch asks for a signed-in app, not for a count | entries |
| The queue drops data at close | drain up to 1 s, one writer, copy of the buffer | entries |
| `commit` in `plugins/backlog/store.go` stores the change mark before the task | task first, with `applied` in the same write | go-backlog |
| Relay: 16 streams for a Mac, 20 calls/s with burst 100, at most 1,024 records waiting for one phone (`streamQueue`, `internal/tunnelrelay/route.go:32`: more cuts the stream as slow), 34 MB; the line counts as dead after 55 s with no byte (`plugins/remote/tunnel.go:52`) | one call upward at a time, records batched; ping counts in it and keeps the line alive; no reopening by a timer. Frames of one 50 ms step go into one record. A cut as slow is the same case as the full queue of the core: open again with `have` | stream |
| WebSocket reads 32,768 bytes at most by default | `SetReadLimit` | stream |
| A hijacked connection is not in the hub: "access off" does not close it | register it; revoke closes it at once | stream |
| Strict record counter breaks over the relay | strict on WebSocket; over the relay the window of 65,536 stays, with an own sequence | stream |
| `plugin.changed` is silent on backoff and failure (`supervisor.go`, `settle`) | publish with `state` and `lastError` | entries |
| Wiki marks a page read when it draws it; prefetch and `ui.read` would mark all pages | an explicit `opened` action of the client | go-docs |
| Two views with one id (Agents tree names terminals and Neovim roots) | stays the old slot until #65 | mac-sections |

| The old `ActionQueue` loads `queue.json` and sends what is in it; a Backlog entry would be shown as unsent and also sent | import before the old queue loads: store in `kept.db` in one transaction (key = entry id), then write `queue.json` without these entries by an atomic rename, then make `ActionQueue`. A crash between is harmless: the same id is not stored twice | client-store writes it, phone-shell calls it |
| A route list of `client.where` does not know Neovim: a timer closes a saved Neovim and removes its folder | the Neovim pane opens the route `editor-nvim.pane {root}`, a terminal pane `terminals.terminal {id}` | go-roots, go-processes, mac-sections |

### 2.5 Limits and defaults that the approved design does not name

| What | Value |
|---|---|
| `ui.read` | 16 screens in a call, 256 KB in a reply, 2 calls in flight |
| Prefetch | starts 3 s after sign-in, recent first, stops when the user opens a page and goes on after it; again when the index changes; not in low power or low data mode; iPhone and iPad only |
| Prefetch index | manifest field `offlineIndex`: `backlog.offline`, `wiki.offline`, rows `{params, rev}`, opened with `presence: false` |
| Copies of screens | 64 MB for each workspace, oldest first out; estimate for today's data about 10 MB; `phone-shell` measures it and gives the user the number |
| A draft is stored | 300 ms after a key and when the app goes to the background |
| Queue | 7 days; journal in the core 9 days, own table |
| Client ping | 5 s; 10 s with no answer closes the line; reopen after 0.5, 1, 2, 4, 8 s, then each 15 s, at once on a network change or Retry |
| Stopped plugin | nothing for the first second, then the reason |
| Start | page from disk with its stored time; no wait for the core |
| Drafts and outbox database cannot be opened | the file is renamed, never deleted; the app says so |
| Screens database cannot be opened | deleted and made again |
| Capture and entries of Agents in the old `queue.json` | stay on the old queue until #65 |
| The task card in the chat (`TaskAgreedCard`) | writes through the new outbox: one order for each task |
| Paired devices without a person | belong to the owner |
| Row order while offline | as in the copy; a queued change shows on the row as "Queued" |

### 2.6 Who is on the line (gate a)

| Caller | How the core knows | `kind` | `local` | Result |
|---|---|---|---|---|
| The app of the same bundle | program path of the pid | app | yes | everything |
| `cm` of the user in a terminal | no agent above it; terminal, `login` or `sshd` | cli | yes | every command of today; not the app: no answer to `ui.confirm`, no `client.grant` |
| `cm` from cron or tmux | none of the rows | cli | yes | as the row above, as today (one person on the computer) |
| `cm` or the MCP tool under an agent | agent above it or its group; checked first | agent | no | rules of the agent as today; `needs` is not asked, so `editor_open` works and answers `offered` |
| A `cm` that an agent started and that detached | none of the rows; known gap of D1 | cli | yes | as `cm` from cron; **never** the app |
| A phone with a ticket | ticket of `remote` | app | no | a command with `needs: local` is refused with the name of the computer |
| A plugin that opens a socket with no ticket | pid is a plugin of this core | plugin | no | `core.ping` and `client.sign-in` only |
| A line with no pid (`peerPID` gives 0, `ServeConn`) | nothing to look up | cli | yes | as `cm` from cron; **never** the app |
| Any line to a core that is not in an `.app` (Go test, core started by hand) | no bundle to compare with | cli or agent | as its row | **never** the app. A Go test that needs an app gives the server its own lookup function in code; no environment variable or setting does this |

- `needs` is asked only for `kind: app`. A plugin's stdio calls keep their present rules.
- Nobody can ask for it: `client.sign-in {local: true, kind: "app"}` from each row gives the same subject as without these fields.
- **A line without `client.sign-in`.** Who the caller is comes from the core, not from the sign-in; the sign-in adds build and capabilities. So a `cli` or `agent` line without it gets its subject from the table and no capabilities. Reason: an MCP process of a running agent session lives through an update of Clubmate; a refusal would take all tools from every running agent. An app or a plugin line without it is refused: "Clubmate was updated. Quit it and open it again." This is softer than D1 for these two kinds and weakens no check.
- The new `cm`, the MCP tool, `CoreClient`, the test harness and the e2e helper do sign in.

**`ByUser` → new calls.** The rule keeps the answer of today for each of the 51 places:

| Today | New | Places |
|---|---|---|
| `ByUser()` | `IsOwnerHere()` | `secrets/main.go:297`, `secrets/view.go:140`, `metrics/main.go:109`, `metrics/view.go:56`, `remote/main.go:309`, `editors/open_wire.go:67`, `editors/settings_view.go:41`, `cardcall/open.go:26`, `backlog/places.go:102`, `backlog/ui.go:562,728`, `wiki/macpage.go:156`, `wiki/ui.go:528,672,704` |
| `ByUser(ViaRemote)` | `IsOwner()` | all other places |
| `ByUser(factory, agents, wiki)` | `IsOwnerHere(` the same names `)` | `backlog/commands.go:264`, `wiki/commands.go:154` |
| `ByUser(ViaRemote, wiki, backlog)` | `IsOwner(wiki, backlog)` | `factory/pins.go:123,148` |
| `From` in `editorcall/open.go:46` | `IsOwnerHere` → Mac, else `IsOwner` → phone | |

The core sets `Through` from the plugin that calls; the forwarded subject never hides it. A call through `/v1` comes from `remote` for a device: subject = that phone, `Local: false`, `Through` empty. Later changes, each on purpose: `go-backlog` and `go-docs` replace the places that only move the view (`backlog/places.go`, `backlog/ui.go`, `wiki/macpage.go`, `wiki/ui.go:528,704`) by `nav`, which goes to the client that pressed. New page of the wiki stays `IsOwnerHere`.

### 2.7 Links from Agents, Factory and agents into a moved section

`client.open {workspace, route, params, node?, target?}` in the core (`internal/rpc/open.go`, by `entries`) answers `{delivered, offered}`. Who gets the `nav`:

| Subject of the call | Target |
|---|---|
| app (the Mac, a phone) | its own client, the line that shows the workspace |
| cli on this computer | the app on this computer |
| agent, cron | nobody: `offered`, as `offerPlace` today; `OfferArgs` gets `route` and `params` beside `section` and `slot` |
| a plugin alone (a goroutine, a bus event) | refused with an error |
| the plugin `agents`, `editor-nvim`, `editors` or `docs` with `target: "local"` | the app on this computer, whatever the forwarded subject is |

- The list of the four plugins stands in the core and not in a manifest. The core knows the plugin by its pipe. Any other caller with `target` is refused.
- The Mac has two lines until #65 (the old `CoreClient`, the new channel); both have one device id, and `nav` goes to the new one.
- `delivered: false` = no app of the target is there. It is never a silent success: `docs.open` returns it to its caller.
- **When the Mac follows a `nav`.** A page (section, pane, Settings page): only within 2 s of an act of the user, as `userActed` today (`WorkspaceUIStore.swift:690`, `:1503`); `direct` for a `cm` call stays. **The document popup has no such limit today**: it opens when its slot gets a document (`WorkspaceUIStore.swift:981`), not by `ui.focus`. So a `nav` to `docs.doc` always opens the popup; with the limit, the queued document and the document of an agent would stay closed.

**Documents that an agent opens: the rule of today stays** (`docs/agents.md`, "A doc opens only on the session you look at"):
1. `docs.open` asks `agents.doc-gate` as today. Queued → the note, nothing opens. Not queued, also a call with no session that `agents` knows → `docs` calls `client.open` with `target: "local"`.
2. A stored document (`openOnSelect`, a Done gate, "+N" of the header): `replayDocs` runs `docs.open` with `gated: false`; `docs` opens it with `target: "local"`.
3. `delivered: false` in `replayDocs`: the document is not `settled` and not `missed`; it stays in the record (one of a Done gate goes to `keepUnseen`) and its row "▤ doc" stays. It is tried again at the next selection, at `docs.ready` and at a start, as today when the plugin is down.
4. `,mp` in Neovim (`editor-nvim/status.go:51`): `docs.open` comes from `editor-nvim` alone, `docs` opens with `target: "local"`; `delivered: false` shows in the status line by `setOpenError`.
5. A press of the user (Mac, phone) keeps the subject app and goes to that client.

| Link today | Place | Changed by |
|---|---|---|
| a document from chat, Factory, memory | `docs.open` (`plugins/docs/main.go:240`) | go-docs |
| a wiki page from a card or a task | `wiki.reveal` (`factory/view_attach.go:518`) | go-docs |
| a task from a card, a session, a page | `backlog.reveal` (`factory/view_attach.go:524`, `agents/tasklinks.go`) | go-backlog |
| Neovim and terminals from the folder menu | `agents/rowmarks.go:199,203` | go-roots |
| the code button of a cross-repo task | `agents/repos.go:141` | go-roots |
| a file or a list of places in Neovim (`editor.open`) | `editors/hosted.go:87` | go-roots |
| a review in Neovim | `editors/review_wire.go:163` | go-roots |
| a terminal that `editors` started | `editors/launch_wire.go:115` | go-roots |
| a stored document, a Done gate, "+N" | `agents/docs.go` `replayDocs` | go-docs |
| `,mp` in Neovim | `editor-nvim/status.go:51`: no change there, `docs` handles it | go-docs |
| a new terminal | `terminals.new` (`terminals/main.go:148`) | go-processes |
| a cron job from "While you were away" | `agents/away_events.go:183` | go-automation |
| a trigger from a graph | `agents/graphs/main.go:590` | go-automation |

`Focus`, `FocusRoot` and `FocusNode` into Agents and Factory themselves stay, also `editor-nvim/import.go:87` (into Agents). Calls inside a section that moves (`terminals/main.go:227`, `backlog/ui.go`, `wiki/ui.go:534`, `wiki/cards.go:86`, `tuihost/roots.go:89`) go with that section. The Send sheet of `editors` opens by its slot and not by a focus: it stays an old slot until #65 and only its submit changes (§ 4.11). A phone gets a document, task or page today by the `open` field in the reply of `/v1`: the field stays, `phone-shell` maps it to the new route (`SlotOpen.swift`). `mac-shell` handles `nav`. Proof: each row pressed on the Mac and, where it exists today, on a phone; an agent's call moves nothing, except the document of the session that the user looks at. The three documents: queued, then the session is selected; `,mp`; `docs_open` for the session that has the keys. Then the first again with a plugin restart while the document is in the queue, and with the Mac app closed: the document is still in the queue.
End check: `git grep -nE "Focus(Root|Node|For|Field)?\(" plugins` shows no target in a moved section.

## 3. Rules for each part

- Module map: the user agreed on 25 Dec to `client/ClubmateClient`, `internal/access` and `internal/people`. The shared tool `pkg/pluginsdk/applied.go` (§ 4.1) is asked at the gate after `structure-plan`; if the answer is no, `go-automation` and `go-backlog` each write the rule in their own package. No other new module, port or shared tool.
- The lines **Structure (Keeper)** in § 4 are conditions of the part. They win over the rest of the part's text.
- `plugins/agents`: archlint refuses more than 1,807 functions that take or hang on `*app` or `*session`, and any rise of `locks`, `loose` and `outside`. The base has 1,804. So `go-automation`, `go-backlog`, `go-docs` and `go-roots` add no such function net: new logic is a plain function or stands in a module package. Run `go run ./tools/archlint -base <merge base>` before `git_test`.
- Files: a part changes only its list. Another file is needed → post to the thread, wait for the owner's word.
- Send independent reads, greps and `git` queries together in one message.
- Run subagents only in the foreground. Never end a turn to wait for a background subagent.
- Before a build or a full test run, look at the free disk. Under 40 GB: delete only your own build output; still under: say it once and stop. A part takes about 10 GB.
- Tests are scaffolding: delete them before the landing except those § 5 names. `git_test` once at the end.
- Stop and post at 3,000 lines for a part planned under 1,700, else at 1.75 times its number.
- A part that changes a view is done only after `make app` and a look; a check of 40 calls or more is an own `ui-check` child after the commit.
- Personal details never go into a file or a commit: placeholders of `docs/testing.md`. A test app works on a **copy** of the state folder and never on the user's own.
- Each handler checks all arguments before it writes. An empty or unknown id: `invalid_params` or `gone`, nothing changed.
- `right`, `needs` and `repeat` of each command and action stand in the manifest that the part owns.
- Go parts delete the slots, keys and server state of their section in the same landing; no second path stays.
- `internal/macui`, one owner for each file while the Go parts run: `backlog_test.go` go-backlog; `wiki_test.go`, `chatpanel_test.go` go-docs; `agents_test.go`, `sessionkeys_test.go`, `app_test.go` go-processes (they open terminals); `screens_test.go`, `worktrees_test.go` go-roots. The owner takes out only the steps that its section breaks and names them in its result. `mac-sections` puts them back in the new form.
- A change to what an agent-visible command does carries its texts in `plugin.json` **and** its section in `docs/` in the same commit, by the Go part. Only common pages wait for § 4.17.

## 4. Parts

Order: `entries` → {`delta`, `stream`} → {`client-screens`, `client-store`, `client-link`, `go-automation`, `go-processes`, `go-backlog`, `go-docs`, `go-roots`} → {`mac-shell`, `phone-shell`} → {`mac-sections`, `mac-connection`, `phone-backlog`, `phone-connection`}.

| Part | Lines | After |
|---|---|---|
| entries | 2,600 | |
| delta | 2,450 | entries |
| stream | 1,900 | entries |
| client-screens | 2,000 | delta, stream |
| client-store | 1,700 | delta, stream |
| client-link | 1,500 + 2,000 moved | delta, stream |
| go-automation | 850 | delta, stream |
| go-processes | 700 | delta, stream |
| go-backlog | 1,700 | delta, stream |
| go-docs | 1,000 | delta, stream |
| go-roots | 1,200 | delta, stream |
| mac-shell | 2,200 | client-*, go-automation, go-processes, go-docs |
| mac-sections | 1,700 | mac-shell, go-backlog, go-roots |
| mac-connection | 1,000 | mac-shell |
| phone-shell | 2,200 | client-*, go-automation, go-processes, go-docs, go-backlog |
| phone-backlog | 1,700 | phone-shell |
| phone-connection | 1,600 | phone-shell |

### Stubs: one owner each

| Stub made by `entries` | Filled by |
|---|---|
| `ClubmateClient/Sources/ClubmateClient/Screens/` | client-screens |
| `…/Storage/`, `…/Place/`, `…/Outbox/` | client-store |
| `…/Link/` | client-link |
| `client/Clubmate/App/ClientHost.swift` | mac-shell |
| `client/Companion/App/ClientHost.swift` | phone-shell |
| `plugins/<plugin>/screens.go` with each route that answers "not built" | the Go part of the plugin |
| `plugins/remote/stream.go` | stream |
| `internal/rpc/methods_rows.go` (`ui.rows`, `ui.read`), `internal/sdui/live.go`, `h.Route` | delta |

The package product, targets in `client/project.yml` and `client/companion.yml`, all manifests' `screens`, command ids in `pkg/cmdid` and the fields `right`, `needs`, `repeat`, `offlineIndex` are complete after `entries`. A Go part may correct its own `plugin.json`.

### 4.1 entries

**Structure (Keeper)**
- `pkg/pluginsdk/applied.go` (after the user's yes): one type for the list `[{id, state, at}]` on a stored object, with pure functions: is this request there and in which state, start, done, drop entries older than 9 days or over the limit of 64 (the limit only for changes with `seen`); `now` is an argument. Beside it one function that makes `seen` from the values of the fields that a change writes. Users: `go-backlog` and `go-automation` here, Factory and Agents in #65.
- The computer id is the id that `remote` has today (`plugins/remote/identity.go:118`). Move it to the core once and let `remote` read it from there; a new id is made only when there is none. The Keychain item of the tunnel key has this id in its name (`plugins/remote/main.go:265`), and so do pushes: a second id would make every phone pair again.
- `internal/people` keeps its records in the present `internal/kv` under a namespace of the core. It opens no database of its own. The journal has its own table, but takes the open database of `kv.Store` (one accessor): `Open` stands three times already (`internal/kv/kv.go:41`, `internal/workspace/store.go:122`, `internal/bus/bus.go:70`), write no fourth.
- A device has one owner for each field: `people` has id, person and public key; `remote` keeps name, model, token, push and last seen. So no `name` in `people` in this card.
- `internal/access` alone decides. `ev.May` only reads the rights that the core sent with the subject.
- `pluginsdk` gets one call for `client.open` with its `{delivered, offered}` and one error for `gone`; the Go parts write neither themselves.
- No `screens.go` in `plugins/editors`: it has no route here, and its map refuses an unlisted file.

Module: core (`internal/rpc`, `internal/proc`, `internal/plugin`), new `internal/access`, `internal/people`.
- `internal/rpc/signin.go` (new): `client.sign-in`, inline; Principal on the connection. `caller.go`, `caller_scope.go`, `viewer.go`: `By` instead of `Device`/`ByUser`. Agent check first, then the program path. `methods_act.go`, `methods_ui.go` (`commandRun`), `offer.go`, `approval.go` (`pickClient`: only a signed-in app).
- `internal/proc/exe_darwin.go` (new): path of a pid by `proc_pidpath`; beside `usage_darwin.go`. App = `Contents/MacOS/<CFBundleExecutable>` of the `.app` that holds this core.
- The other ends of the line: `internal/cli/root.go` `dial` (also the MCP tool), `client/ClubmateKit/…/CoreClient.swift`, `ConnectionSupervisor.swift:111` (sign-in, then `client.register` for what it handles), `client/Clubmate/App/TestHarness.swift:37`, `internal/testutil/harness.go:118`, `scripts/companion-e2e/helper/main.go:115,263`. Table and rule for a line without sign-in: § 2.6.
- `internal/rpc/open.go` (new): `client.open`, `nav`; `offer.go` `offerPlace` with a route. § 2.7.
- `plugins/remote`: `ui2.go`, `ui2_test.go` and their fields go (§ 2.3).
- `internal/access` (new): `Check(subject, right, needs) error`; pure, no store. `internal/people` (new): owner, device `{id, person, publicKey}`; kept in `internal/kv`; methods `Device`, `SetDevice`, `Remove`, `Owner`.
- `internal/rpc/grant.go`: `client.grant`, `remote` only. `internal/core`: constant computer id, taken over from `remote` and kept in the core store.
- `internal/rpc/outqueue.go` (new): 4 MB or 10 s without a byte closes the line; replaces `boundedConn` in `server.go`; backpressure in `broadcast.go`, `subscriptions.go`, `methods_bus.go`.
- `internal/rpc/journal.go` (new): own SQLite table, key person + device + request id, fingerprint, `running` before the start, 9 days. `plugins/remote/requests.go` keeps serving `/v1` until #65.
- `internal/plugin/supervisor.go` `settle`: `plugin.changed` with `state`, `lastError`. `client/ClubmateKit/…/CoreLauncher.swift`: also compares the bundle path when versions are equal.
- `pkg/contract`, `pkg/pluginsdk` (`actions.go`, `args.go`, `sdk.go`), `internal/schema`, all `plugin.json` of the card, `pkg/cmdid`.
- Mechanical change of the 51 `ByUser` calls by the table of § 2.6: the answer of each place stays as today.
- Copies `architecture.md`, `selection-inventory.md`, `local-paths.md`, this plan and `final.html` into `design/features/remote-workspace/`; no personal detail (`scripts/check-private.sh`).

Proof: gate a: each row of § 2.6, the detached `cm` by `nohup` and by `setsid`; the fields `local` and `kind` in the request change nothing; an MCP process of the build before this one keeps its tools after the core is replaced. The 51 places: one table test over subject × `Through` with the old and the new function, deleted before the landing. A phone is still refused in Secrets, Metrics and editor settings. The core restarted between `running` and the reply of a safe and of a keyed command: one effect. The same request id with another body: refused. A stopped reader: the others keep their pace. Agents, Factory and Inbox on the Mac and on a store-build phone work as before.

### 4.2 delta

**Structure (Keeper)**
- The compile and check that the SDK needs is moved to `pkg/sdui`, not copied; `internal/sdui` calls it there. When A wins, what moved for B goes back in the same landing.
- The new store takes nothing from the old one by copy. What both need (`prune.go`) is one function with two callers.
- `internal/testutil/screenclient.go` is the only test client of screens; the Go parts use it and write none.

Module: `internal/sdui`, `pkg/sdui`, `pkg/pluginsdk`. D3 of the architecture.
- `pkg/sdui/patch.go`: `RowOp` with `before` and `after`; `trim`, `changed`, `gone`; more than 256 KB or more than the tree → `reset`. `keyed.go`: SHA-256, first 8 bytes, canonical JSON, in place of the process seed of `maphash`. `fingerprint.go` (new): parts = each row with an id, root child (one level down when there is only one), `state`, `meta`.
- `pkg/pluginsdk/screens.go`: deltas `{base, ops}`; first render at once, then one in 50 ms, no wait after `ui.act`. `host.go` `renderOwned`.
- `internal/sdui/live.go` (new): the store for routes without `legacy`: no ack, no interval, no windows, no viewer; one delta for each key, the same bytes for all. `screens.go`, `adapter.go`, `window.go` do not change (§ 2.3). `prune.go` is the filter of both. `methods_screens.go` picks the store by the manifest.
- `internal/rpc/methods_screens.go`, `methods_rows.go`: `ui.open` with `have`, `ui.frame`, `ui.rows`, `ui.read`, `client.where`, `presence`.
- `internal/sdui/compile_action.go`: new `on` keys; `offline: "queue"` without `safe` or `keyed` is refused; `routes.go`: presentations `popover`, `settings`, `status`.
- `ui.blob`, `ui.blob.put`. Common vectors in `pkg/sdui/testdata/frames/`: random list changes against windows, read by Go here and by Swift in `client-screens`.
- A small Go client `internal/testutil/screenclient.go` that opens, acts and compares: the Go parts prove their sections with it.

Agents stays on slots (`forwardUI`), Factory on the old store with its adapter: neither changes.
Proof: gates d1, d2, d3, d5 and e, with the table of runs in the thread; d4 when it lands second. Factory on the Mac and on a phone at the same time, with two pages and two half-written forms, 30 s with changes from outside: each keeps its own.
`ui.read` with a screen over 256 KB: `large` (§ 2.1). Proof: a page of 300 KiB, then a small one: two entries answered, `next` moves, the large one comes by `ui.open`.

### 4.3 stream

**Structure (Keeper)**
- One function joins "call up, stream down" to a duplex channel; the WebSocket and the relay path differ only in the carrier and the rule of the counter (strict or window), given as one argument.
- The id of the computer comes from the core (§ 4.1), the name of a device stays here.

Module: `plugins/remote`, `pkg/tunnel`. D6.
- `plugins/remote/stream.go` (new): `GET /v2/stream`, `github.com/coder/websocket` v1.8.14; JSON-RPC through to the core socket, `client.grant` for the subject. `server.go` registers it in the hub. `/v1` stays for Agents, Factory and Inbox and for store builds.
- `pkg/tunnel/wire.go`, `record.go`, `crypto.go`: channel id for WebSocket; the first sealed record carries the Ed25519 signature over `label ‖ h2 ‖ device id`; strict counter there, window over the relay.
- `plugins/remote/tunnel_session.go`, `tunnel.go`, `relay.go`: call up, stream down, own sequence; the relay server does not change.
- Key for paired phones: nonce, then the Mac key with `HMAC(SHA256(token), nonce ‖ key)`; `devices.go`, `identity.go`, `tunnel_key.go`, `pairing.go` write to `internal/people` through the core. The phone answers with its public key; it is stored once.
- Swift side for the proof only: a test client in Go in `pkg/tunnel/cmd`; the app's transport comes in `client-link`.

Runs beside `delta`: no common file.
Proof: gates b, c; d4 when it lands second. Revoke and "access off" close a line within 1 s. A replayed or reordered record is refused.

### 4.4 client-screens

**Structure (Keeper)**
- One owner of texts and rules for both apps: the title and lines of a stopped plugin (`PluginStop`: stopped, crashed and restarting, last error of at most 3 lines) and the line "as of ‹time›" of a copy. `mac-shell`, `phone-shell` and `phone-connection` draw them and type none.
- One function maps a `nav` to a `ScreenRef`; the shells only decide where it opens.

Module: `ClubmateClient/Screens`. Files: `client/ClubmateClient/Sources/ClubmateClient/Screens/`, its tests, `pkg/sdui/testdata/exprs` (read only).
`ScreenModel`, `FrameApplier` (all operations; a gap or an operation that does not apply → `ui.open` with `have`), `Expression` (the functions of `pkg/sdui/expr_fns.go`, same vectors), `Materialiser`, `LocalState`, `ListWindow` (own windows, `ui.rows`), `Fingerprint`, optimistic overlay from the outbox, `ClientWorkspace` (opens, closes, joins storage, place and outbox by their protocols).
Proof: the common vectors, also random changes against windows; a tap to the changed state in at most 16 ms on a tree of 1,000 rows with the channel cut; the tree after a cut equals the tree of a new client.

### 4.5 client-store

**Structure (Keeper)**
- The words of a queue entry have one owner here: title, line and detail for each state, "Queued ‹n›", the two answers of a conflict and `needsAnswer`. Take the texts of `QueuedAction.line` and `detail` (`CompanionKit/ActionQueue.swift:111`) and `change` (`CompanionKit/Backlog.swift:558`). `mac-connection`, `phone-connection` and `phone-backlog` draw them. § 4.16 "Reuse" means these, not the ones in `CompanionKit`, which the Mac cannot import.
- `Place` answers which wiki page the chat beside it gets: the open page, or none after the chip was removed for that page. `mac-sections` and `phone-shell` both call it for the chip **and** for the send.

Module: `ClubmateClient/Storage`, `Place`, `Outbox`.
- `Storage`: system `SQLite3`, one actor, WAL. `screens.db` (may be deleted) and `kept.db` (drafts, place, outbox; never deleted), schema version in each. A frame and its revision: one transaction. An older revision of the same epoch never overwrites a newer one; `seen` decides for an object.
- `Place`: route stack, local state, focus, drafts, `root` for each folder; for each window or tab.
- `Outbox`: order for each object, cancel before the first try only, states waiting, sending, trying again, refused, changed, may have run, too old, asks; `needsAnswer` is decided here once. The merge of a conflict: only the fields that this device changed. A refusal of the core to a revoked device keeps the text.
- `LegacyImport.run(queueFile:)`: moves the entries of the sections of this card and the drafts once into `kept.db`, in the order of § 2.4; they are never sent by themselves; a sent one can only be copied. Entries of Agents, archive, reports and Capture stay in `queue.json` and behave as today until #65.
Proof: the app killed 100 times in a write: queue and draft whole, no half frame; the outbox against the real core with the reply cut: one effect; telephone sets Done, reply lost, Mac sets Todo, telephone repeats: Todo stays.

Which old entry goes where, in this order, the first row that fits:
| Entry of `queue.json` | Goes |
|---|---|
| `isCaptured` (target of Capture), also when its command starts with `backlog.` | stays |
| every other `backlog.*` command: target `task/‹id›`, **and `backlog.add` with target `add/‹uuid›`** (`BacklogStore.swift:238`) | `kept.db`, never sent |
| `factory.detach` with target `task/‹id›` | `kept.db`, never sent |
| commands of Docs | `kept.db`, never sent |
| all others: Agents, archive, reports, Factory | stays |
Proof: one old queue with each row, each waiting and attempted: a new task from the form, a captured task, an edit, a Detach, an Agents entry. After reconnect the Mac gets the captured one and the Agents one, and no other; the rest is shown once.

### 4.6 client-link

**Structure (Keeper)**
- `presence`, `blocked(verb)`, `clock` and the text under the check (`checkFooter`, today private in `Companion/App/ConnectionView.swift:123`) move here. `ComputerConnection` calls them until #65 and keeps no copy.
- Also one function for an action that needs the other computer (`needs: local`): whether it is off and the line that names the computer. The shells draw it.

Module: `ClubmateClient/Link`. Moves out of `CompanionKit`: `Transport`, `Tunnel*`, `HostPolicy`, `PathSelector`, `SSE`, `SystemProbe`, `PairingLink`, `Computers`, `ConnectionLog`, `dict-v1.bin`, `CZlib`. Split: `ConnectionCheck`, `RemoteClient`, `ComputerConnection` (the part that Agents and Factory use stays in `CompanionKit` until #65).
- New: `UnixChannel` (Mac), `WebSocketChannel`, `RelayChannel`, `Reconnect` (§ 2.5), `Connection` with one status line and `blocked(verb)`: "Can't ‹verb› — ‹computer› is offline"; check steps with the results of acceptance 5, also "open but silent" and versions in both directions.
- Must not change: Keychain service `com.clubmate.companion.token`, accounts `<id>` and `<id>#relay`, `computers.json`.
- `client/CompanionE2ETests/RelayPathTests.swift:37` counts one relay stream for a device: now two.
Proof: check matrix of § 5 row 5 on the real `remote` plugin and a local relay; a stopped process (SIGSTOP) shows "does not answer" within 15 s.

### 4.7 go-automation

**Structure (Keeper)**
- The rule of `applied` and `seen` comes from `pluginsdk` (§ 4.1). Cron and Triggers share the store of a job in `plugins/internal/automation`: list, `gone` and the check of `seen` stand there once, not in both plugins.

`plugins/cron`, `plugins/triggers`, `plugins/internal/automation`.
`plugins/agents/away_events.go:183`, `plugins/agents/graphs/main.go:590` (links, § 2.7). The manifest of cron loses `legacy`.
Routes `cron.list`, `cron.job {id}`, `cron.run {id, run}`, `cron.edit {id?}`, `triggers.list`, `triggers.trigger {id}`, `triggers.run {id, run}`. `selection.go` and the selection half of `help.go` go; folds go to the client. Commands need `id`; unknown → `gone`. `cron` save takes agent, model and effort from the submit, not from the draft (`edit.go:243`). `triggers` `openSession` takes the session. Keys deleted once: `selected/`, `run/`, `json/`, `edit/`, `runJson/`.
Proof: `screenclient`: A and B open in two clients, run A: only A runs; edit with an old `seen` is refused and the text comes back.

### 4.8 go-processes

**Structure (Keeper)**
- One function answers "is this still the process pid + start", for the target, its children and the row. The old keys are deleted at each start with `StorageDeletePrefix`; no "done" mark is stored (the same in every part that has keys in § 6).

`plugins/processes`, `plugins/terminals`.
Routes `processes.list {session?}`, `processes.process {pid, start}`, `terminals.list`, `terminals.terminal {id}`. Row id = pid + start; `kill {pid, start}`: start is read again before the signal, also for the children; core session refused. `processes.kill-orphans {session}` or `all: true`, not both and not none; agents see the new schema (`description`, `details`, docs). `terminals.close {sessionId}`, `terminals.restart {id}`, `terminals.busy {id}`: an empty id is refused, today it is silent. `LastUsed` and `bellSeen` from an `opened` action. Keys: processes `selected/`, `sort/`, `options/`; terminals `selected/`. `autokill/`, `terminal/`, `bellSeen/` stay.
Proof: a pid used again by another process is not killed; two clients with other selections, close and restart: the named one.

### 4.9 go-backlog

**Structure (Keeper)**
- `applied` and `seen` from `pluginsdk` (§ 4.1).
- Agents: the ids that have arrived and the ids closed for good belong to the module `sessions`, in a new package `plugins/agents/internal/starts` with its own lock and storage key. The answer of `settle` (`exists`, `preparing`, `absent`, closed) is one plain function in its `rules.go`. Add `starts` to the Packages of `sessions` in `plugins/agents/MODULES.md`: this part owns that file and that folder too. A map and a lock in `app` are refused by archlint (tried on a copy of the branch).
- The mark "not saved yet" is a field `json:"-"` in `turnQueueSection`, since it holds the queue. Only two operations in `queue.go` write it (hold, release). `notifier.go` belongs to `asking` and may only call the release: a write from there is refused.
- The outcome table of recovery is one plain function in Backlog, for Start and Discuss and for "with a repeat" and "without".
- `once.go` stays as it is; `backlog.start` does not go through it, so one start has one record.

`plugins/backlog`, `plugins/voice/context.go`.
Routes `backlog.list`, `backlog.task {id}`, `backlog.new`, `backlog.edit {id}`, `backlog.start {id}`, `backlog.discuss {id}`, `backlog.offline`. `workspaceUI` goes: tag filter, noting, pick, send, selected. `linkField`, `attachField`, `drop`, `unlink`, `detach` take `{task}`; **detach takes the reference, not the index** (`refAction`, `ui.go:706`). `Task.applied [{id, state, at}]`, not in replies and exports. `store.go`: `commit` writes the task first; `fresh` compares the revision of the fields that change; `add` gets the number from the request id when repeated. Search and filter: the filter is local, the text search is a parameter of the list. `backlog.reveal` and `backlog.new` end in `client.open` (§ 2.7). Voice: `fallbackSelection` loses the backlog half; the client passes the task.
Proof: kill the plugin between the writes of `add` and `commit`: one task, no false "Changed"; a note of an agent does not refuse a status set offline; attach with A selected on one client and B on the other.

**One start for each request** (`backlog.start`, `backlog.discuss`). Today Agents makes the session before Backlog writes the task, and `store.reserve` is only in memory. New order:
1. Under the lock of the task: `Task.starting {session, kind, request, at}` is written, with a session id that Backlog makes. **The id belongs to the request**: a repeat of the same request, also after a recovery, uses the same id. `starting` is not in replies, exports or copies.
2. `agents.new {session, task}`. `plugins/agents/commands.go:490` lets a call that comes from the plugin `backlog` name the id, also when an agent pressed Start: Backlog makes the id, the agent cannot give one. The session record stores the task. In Agents:
   - The check "is there a session with this id" at `spawn.go:84` is too early for this. It is made again **under `spawnMu`, together with `createSession`**. Same id, workspace and task → the existing session; any other match → `errSessionID`.
   - `notes.mark` only schedules a save (`notifier.go:174`). For a call with `task`: after `spawnMu` is free, `notes.save` (`notifier.go:668`, returns the error) stores the record with its queue, then `submit` runs, then the reply goes out. The write is not under `spawnMu`, since other requests take that lock.
   - **Not saved yet** is a mark on the session, only in memory, set before `addSession` registers it (`main.go:796` registers the session before the prompt is queued or saved) and cleared by the first good `notes.save`, whoever calls it: this call, a repeat, or the batch of the notifier. A session read from storage never has it. While it stands:
     - no prompt leaves the queue. The check is in `dequeueLocked` (`queue.go:112`), since `turn.go:240`, `turn.go:173` and `turn.go:595` all take from there, and with `runQueuedLocked` also `watchdog.go:330`, `askdoc_hold.go:194`, `callhold.go:1342`, `handoff_auto.go:249`. `turn.go:173` and `:595` drop the second result today: both must read it, and a held queue starts no turn there (no `beginTurnLocked`, so no empty prompt). At `:173` the answer is refused before anything changes; at `:595` the turn ends as with an empty queue;
     - `settle` answers `preparing`, never `exists`.
   - Who clears the mark publishes one `agents.changed` for the session and starts the queue, both once and only after the good save. At this event Backlog asks again. An event that comes before it (`created`) finds `preparing` and changes nothing.
   - A failed save: error, the mark and the prompt stay. A repeat finds the session, saves again, and replies with success only after a good save. A repeat during the first save waits on `saveMu`.
3. Owner or discussion and `applied` are written, `starting` is cleared, in one write.

**Recovery without a repeat** (start of Backlog, `agents.ready`). `agents.new` gets an `agentHidden` argument `settle`, only for the plugin `backlog`; no new command:
| `settle` | Answer of Agents |
|---|---|
| `find` | `exists`: a session with this id, workspace and task whose record **and first prompt are on disk**; `preparing`: a call with this id is in Agents and has not reached `spawnMu` (ids are noted at the entry of `agents.new`), or the session is not saved yet; `absent` |
| `close` | under `spawnMu`: `exists` or `preparing` as above, or the id is closed for good (stored, 9 days) and a late `agents.new` with it is refused |

| Found | Backlog does |
|---|---|
| `exists` | step 3 |
| `preparing`, or no answer | nothing; asks again when the session appears (the event of Agents for a new session) and at the next start |
| `absent` | keeps `starting` with its id, but the task no longer reads as busy. **`absent` is not final**: a call can still be on its way. If the session appears later, its event leads to step 3 |
Another request for the same task, while an old `starting` is there: `settle: close` first. `exists` → step 3 for the old one, and the new request is refused as today for a started task. Closed → `starting` is replaced by the new request with its own id; a late repeat of the old request is refused. No answer or `preparing` → refused as busy.
Closed or deleted task meanwhile: the session keeps running, `starting` is cleared, the reply says so (as `endTalk` for a discussion).
Files in Agents: `plugins/agents/{commands,spawn,record,notifier,session,turn,queue}.go`, `plugins/agents/plugin.json`. `archlint` refuses a loose field in `session`: the mark goes into the section that it names.

Proof, for Start and for Discuss:
| Case | Sessions |
|---|---|
| Backlog killed before the dispatch, restart, no repeat | 0, the task is free |
| the same, then the client repeats | 1, with the id of the first try |
| Backlog killed after the dispatch, restart, no repeat | 1, the task names it |
| the same, then the client repeats | 1 |
| Agents killed after the save, before the reply; with and without a repeat | 1 |
| the first `agents.new` held before `spawnMu`, Backlog restarted and recovered, then the first one let go; with a repeat and without | 1 |
| the first call is held inside Agents (`preparing`), another request comes | the other one is refused as busy; 1, of the first request |
| the first call has not reached Agents (`absent`), another request comes, `close` succeeds | 1, of the new request; the late first call is refused |
| the save fails once, then the client repeats | first an error and no prompt sent, then 1 |
| the first save blocked, Backlog restarted, `find` and `close` asked, then the save fails; the watchdog and a second prompt run meanwhile | `starting` stays, no owner, no `applied`, no prompt; after a good repeat 1 |
| the same, Agents restarted in place of the repeat | 0, the request can be repeated, then 1 |
In each case with a session: one first prompt in its transcript.

**Detach of a card from a task** is `factory.detach`, queued by the phone under `task/‹id›`. `plugins/factory/pins.go`: `factory.detach` takes `at`, the time of the pin that the user saw (`pin.At`; `attach` always writes a new one, so no new stored field). A pin with another `at` stays and the reply is "attached again meanwhile". No `at` → as today, for Factory's own page until #65. The list of cards of a task sends `at`: `factoryapi.CardRef` gets the field, and `pinnedRef` (`plugins/factory/refs.go:131`) sets it **after** `ref = a.cardRef(…)`, which replaces the whole value; so also for a card that is gone. `backlog/commands.go:312` passes it on. `plugins/factory/plugin.json` has the argument. An own card (`Own`) has no pin and no `at`, and cannot be detached.
Proof: detach on the phone, reply lost, core restarted, attached again on the Mac, the phone repeats: the new link stays. The `at` in the reply of `backlog.get` is the one that Detach sends, read from the real reply.

### 4.10 go-docs

**Structure (Keeper)**
- The check of the wiki page name and its title comes from the wiki through `wikiapi`; Agents keeps no list of pages.

`plugins/wiki`, `plugins/docs`.
Routes `wiki.list`, `wiki.page {page}`, `wiki.history {page, change?}`, `wiki.offline`, `docs.recent`, `docs.doc {path, anchor?, grant?}`. Wiki delete `{page}`, restore `{page, change}`; `opened {page}` sets the read mark; search stays in the plugin as a parameter. New page only on the Mac. Docs: the stack of open documents goes to the client; two documents on two devices are independent. `root` and `from` open Factory documents today and are **not** taken from a client: the plugin gives an opaque `grant` for a named document, checked in `scope.go`. Folder roots: all worktrees of the workspace, not the current one (`scope.go:44`, `list.go:180`, `ui.go:378`). Images by `ui.blob`. `docs.open` and `wiki.reveal` end in `client.open`; for documents of an agent, the queue and `,mp` the five rules of § 2.7 hold, so `docs_open` does what it does today. `plugins/agents/docs.go` (`replayDocs`, `openLaterDoc`): `delivered: false` keeps the document.
Proof: a path outside the workspace, also by a symlink, is refused with and without a false grant; prefetch marks nothing read; the three documents of § 2.7 and the restart.

**The page in the chat beside Wiki.** Today Agents keeps one page for each workspace (`wikiPages`, topic `wiki.page`) and builds chip and attachment from it. The chat slot itself stays shared until #65, so its tree must not hold the page of one client:
- `wikiPages`, `setWikiPage`, `panelPage` and the topic `wiki.page` go. For the wiki the tree has no page chip.
- The client puts the chip into the composer from its own open page, and keeps its removal in its local state for that page (another page shows the chip again, as `contextOff` does today).
- `send` of this slot carries `page {page, title}`, or nothing when the chip was removed. `actions.go` builds the attachment from this value only, with the present text `pageNote`; no value → no page, never another source. The page name is checked against the wiki, the title is taken from the wiki.
Files in Agents: `plugins/agents/{chat_panel,main,actions,ui}.go`. The Mac side is in `mac-sections`, the iPad side in `phone-shell` (`client/Companion/SDUI/ChatPanel.swift`). An iPhone has no chat beside Wiki.
Proof with `screenclient`: two clients on pages A and B, each sends: each prompt names its own page. The full proof is in the shells: Mac on A, iPad on B, the page changed while the chat stays open, chip removed on one of them, a send from each, both prompts read.

### 4.11 go-roots

**Structure (Keeper)**
- The check of a given `root` stands once for Neovim and editors, in `plugins/internal/editorroot`; git keeps its own by its index of worktrees (`errNotWorktree`, `plugins/git/index.go:44`), since it knows more folders. `Roots.Current` is never a fallback for a missing `root`.
- The rule when a kept worktree goes (last seen, sessions, 10 minutes, now) is a plain function; the timer is `pluginsdk.Every`.

`plugins/git`, `plugins/editor-nvim`, `plugins/editors`, `plugins/internal/tuihost`, `plugins/internal/editorroot`. `plugins/internal/slots` is not touched here: Backlog and Wiki import it until they move (§ 4.17).
`git.branch-switch {repo, root, branch}`; a branch that another worktree has: the reply names that `root`, the client goes there. `git.worktree-switch` stays for Agents and Factory only. `editor-nvim.restart`, `.terminal`, `.reveal`, `start` need `{root}`; `editors` `open` needs an absolute path or `root`; `sendReview {review, seen}`; `editors.review` needs `cwd`; `editors.selection` names the client. Status `send` too. Route `editor-nvim.pane {root}`: small, state and Restart; the Neovim pane of the Mac opens it for as long as it is on screen. Links of § 2.7 to `client.open`: `plugins/agents/rowmarks.go:199,203`, `plugins/agents/repos.go:141`, `editors/hosted.go:87`, `editors/review_wire.go:163`, `editors/launch_wire.go:115`. The Send sheet of `editors` stays the old slot `editor-nvim.review` until #65, so the manifest of `editor-nvim` keeps its section with this one slot (exception to § 3, "delete the slots"). Kept worktrees (`kept.go`): a timer, each minute; removal after 10 minutes in which `client.where` shows no screen with this `root` and no screen of a session that works there. Only then the timer calls `sweepOne` with `stopEditors: true`; the calls after a session's end keep `false`. The checks of `sweepOne` stay (a running terminal in the folder refuses already today); `ui.idle` goes. Until #65 the sessions of Agents are not routes: `sweepOne` also keeps its present check. Key: `layout/` of editors; proof: `editors` restarted alone with the window at split width, then a review opened: right layout. If not, the Mac sends the layout again when `editors` is ready.
Proof: switch in root A with root B open on another client; a kept worktree whose Neovim, with all files saved, is the only thing open for 12 minutes stays, and Neovim still runs; closed on all clients it goes after 10 minutes, also after a core restart.

### 4.12 mac-shell, then mac-sections

**Structure (Keeper)**
- Texts of a stopped plugin, of the line, of an action that needs the other computer and the page of the wiki chat come from `ClubmateClient` (§ 4.4 to § 4.6).
- One function gives a command of ⌘K, of the menu and of a key its object. `mac-sections` writes no second one for the menu.

The sum by task is 3,900, so the Mac is two parts.

| mac-shell | Lines | mac-sections | Lines |
|---|---|---|---|
| `App/ClientHost.swift`: channel, storage, start from disk | 300 | Backlog: list, page, three forms, note, popups, keys | 500 |
| `SDUI/ScreenPane.swift`: host, sink, keys, focus, drafts | 450 | Wiki: page, history, search, margin | 400 |
| `WorkspaceSection` and `WorkspaceUIStore`: both paths | 300 | Terminals: list, titles, close, restart | 300 |
| `nav` from § 2.7, to the pane, popup or Settings page, with the 2 s rule | 150 | Neovim: pane, route, restart | 250 |
| stopped plugin (`PaneStateView`) | 120 | `root` in `Place`, the bridge to `workspace.worktree.set` | 150 |
| harness: open screens, set state, cut the line, delay of the core | 200 | | |
| Cron with its form 250, Processes 150, Docs popup 280 | 680 | | |
| | | commands with their object, page chip of the chat | 100 |
| **2,200** | | **1,700** | |

`mac-shell`: `client/Clubmate/App/{ClientHost,WorkspaceSettings,WorkspaceSession,WorkspaceActions,AppModel,PopupWindow,TestHarness}.swift`, `Windows/Workspace/`, `SDUI/`, `ClubmateKit/{WorkspaceUIStore,LaunchCache,PaletteStore}.swift` (`paletteContext` reads the open document from the slot `docs.popup`; now from `Place`).
`mac-sections`: `App/WorkspaceSession.swift` (`:309` picks a terminal, `:423` sends `new` to `wiki.sidebar`; `mac-shell` has landed by then), `Windows/Workspace/{WorkspacePanes,TerminalList,TerminalPane,PopupPanel}.swift`, `Windows/Workspace/Screens/`, `SDUI/{ScreenPane,CollectionViews,FormSheet,DocumentNodeView,ComposerView}.swift`, `ClubmateKit/{WorkspaceUIStore,Worktrees,TerminalInstances,NvimInstances,NvimRestart}.swift`, `internal/macui/`. It runs beside `mac-connection`: `WorkspaceLayout.swift`, `WorkspaceView.swift` and `SDUI/EventBanner.swift` belong to that part.

`ScreenPane` hosts `ScreenModel` for the present renderers; pane names such as `backlog.main` stay. The chat beside Wiki and code stays an Agents slot. Code: the Mac tells it the `root` in `open`, as today. Wiki: `open` carries **no** page; the page goes only with a send (§ 4.10). Paths of this Mac: the "goes" and "only local" rows of `local-paths.md` for these sections. Stopped plugin: `PaneStateView` gets a second line; title "‹Plugin› stopped" or "‹Plugin› crashed, restarting", last error of at most 3 lines, one button; ↩ only when the pane has the keys. Start draws from disk. Own computer: a failure is only in the status line, the page does not go pale.
Proof, both: action lists and picture pairs of their passports; start, open and click against the main commit under +10 %. `mac-shell`: core delayed by 3 s, the last page is there before the answer; each link of § 2.7 whose target it has. `mac-sections`: the other links; the `internal/macui` steps that the Go parts took out are back in the new form.

**Commands from ⌘K and menus.** `WorkspaceSession.run(command:)` sends `{}` today, so a command that now needs an object would be refused. `mac-sections` adds the object from the page in front, read once at the press: `editor-nvim.restart`, `.terminal`, `.reveal` → `root`; `terminals.close` → `sessionId`; `processes.kill-orphans` → the session that Processes of this window has selected (kept in `Place`, also when its page is closed), as today; **`all: true` only when that list is on "All" or nothing was ever selected**. The object is read before the question, and the question names it: "Kill orphan processes of ‹session›?" or the present "Kill orphan processes in this workspace?". The core session kills nothing, as today. `ClubmateKit/NvimRestart.swift` takes `root` as a parameter, as `NvimQuit` does, and uses the same one in both calls and in the text of the question.
Proof: root A with unsaved text and root B open; Restart Neovim on A, change to B while the question is up, confirm: only A restarts. Orphans in sessions A and B, A selected, ⌘K, the selection changed to B while the question is up, confirm: the orphans of A are gone, those of B live. Each command of these sections that ⌘K lists is run once.
**The chat beside Wiki on the Mac:** chip and send from the page of this window, § 4.10.

### 4.13 phone-shell

**Structure (Keeper)**
- The same texts and the page of the wiki chat come from `ClubmateClient` (§ 4.4 to § 4.6). Start from disk, open, close and reconnect are in `ClientWorkspace`; `ClientHost.swift` of the phone and of the Mac only makes it.

`client/Companion/App/{ClientHost,RootView,Navigation,PadLayout,SidebarView}.swift`, `SDUI/{SectionScreen,SDUINodeView,WikiPage}.swift`, `Plugins/Docs`, `CompanionKit/{TabNavigation,CompanionModel,PhoneSections,Docs,WikiLocation,WorkspaceUI,StackPruning}.swift`, `ClubmateClient/Prefetch.swift` (new).
Also `App/{FixtureTransport,DemoMode}.swift` and a folder `App/Fixtures/`: the demo answers the v2 methods here, with one data file for each section; `phone-backlog` and `phone-connection` add `BacklogFixture.swift` and `QueueFixture.swift` and do not touch the transport. `CompanionModel.swift:40`: `LegacyImport` before `ActionQueue`. `SlotOpen.swift`: `open` of `/v1` → route (§ 2.7).
`Destination.screen(route, params)`. Wiki, Cron, Triggers, Processes and Docs from their screens. A button that needs `local` stays grey and names the computer. "Drawn on the Mac" for a trigger stays. Prefetch as in § 2.5, its requests with `presence: false`. A page that the device never had says so.
Proof: iPhone and iPad simulator: prefetch, app and network off, start, read a page that was never opened, with the time of the copy; size of the copies on data as large as the user's; voice mode as before.
Large pages of the prefetch: § 2.1. Proof: a page of 300 KiB followed by a small one, both never opened; app off, network off, start: both can be read, and neither has a read mark from the prefetch.
The chat beside Wiki on the iPad (`SDUI/ChatPanel.swift`): chip and send from the page that this iPad shows, § 4.10.

### 4.14 phone-backlog

**Structure (Keeper)**
- Rows, order, counts and actions come from the screen of the plugin; nothing of `BacklogStore` decides them again.

`client/Companion/Plugins/Backlog`, `CompanionKit/{Backlog,BacklogStore,TaskCards}.swift`, `Plugins/Agents/{SessionDetailView,TaskViews}.swift` (only the task card and its queue section), `SDUI/{Collections,SidebarList,Inputs}.swift`.
The native Backlog becomes the screens of the plugin with: swipe actions, submenus, task row, foldable list, sheet, ways to start, form with a draft and a conflict, search, pull to refresh, queued rows. `BacklogStore` is cut to what the chat needs and goes in #65. A task that was never opened, offline: no page buttons, the row menu stays.
Proof: passport `backlog-companion.md`, each action on iPhone 375 and 320 pt and iPad; the offline cases of acceptance 4 from a real phone build in the simulator.

### 4.15 mac-connection

**Structure (Keeper)**
- This part and `phone-connection` run beside each other. Steps, causes, advice and words of the check and of the queue are in `ClubmateClient/Link` and `Outbox`; a missing word goes there after a post to the thread, not into a view.

`client/Clubmate/App/{ConnectionCheck,QueueList}.swift` (new), `ClubmateApp.swift` (Help), `Windows/Workspace/{WorkspaceLayout,WorkspaceView}.swift` (status line, palette), `ClubmateKit/{CommandPalette,ConnectionSupervisor,StatusLine}.swift`, `App/SettingsView.swift` (error strip), `SDUI/EventBanner.swift`.
Check in Help, in ⌘K and, on a failure, in the status line as a `StatusAction` through `FooterFit`. "Queued ‹n›" only when the queue is not empty; `warningInk` only when an entry needs an answer. Conflict: "Keep current" and "Keep ‹value›" through `Confirmation.ask`. Refusals in `EventBanner`, which must also show in the Settings window.
Proof: frames of `final.html` at 1280 and 640 pt, font +4; each state by a real cause, not by a fixture.

### 4.16 phone-connection

**Structure (Keeper)**
- As § 4.15. `QueuedAction` words stay only for Agents and Capture entries until #65.

`client/Companion/App/{ConnectionView,OfflineRow,DeferredView,CompanionApp}.swift`, `App/Fixtures/QueueFixture.swift`, `Plugins/More`, `CompanionKit/{ActionQueue,ComputerConnection}.swift`.
Check gets the two missing cases, versions and plugin. Stopped section "‹Plugin› Stopped" with the last error and Restart. Queue rows. "Before the update": opens once, Done keeps it in More. `Offline` row: the second line is left-aligned.
Reuse: `presence`, `queuedLine`, `blocked`, `clock`, `QueuedAction.line`/`change`, `checkFooter`, `AttemptRow`.
Proof: check matrix direct and through the relay; old `queue.json` with a waiting Backlog entry, a sent one and an Agents entry: the two of Backlog are shown once and the Mac gets no request for them, the Agents entry goes out as today; the app killed during the import gives the same result.

### 4.17 After the parts (one developer, not a part)

1. Merge the shared branch and main; bring sections that main changed.
2. Docs: `ARCHITECTURE.md` (module table, `:51`), `docs/remote.md` (also § Compatibility: the user dropped store builds for the moved sections), `docs/sdui-protocol.md`, what the parts left open in the section pages, `docs/shortcuts.md`, `CLAUDE.md`, three lines in `.claude/skills/clubmate-ui/references/design-language.md` § Patterns (stopped part, queue on this device, not from here).
3. Passports, new in `design/screens/`: `mac-shell`, `backlog-mac`, `backlog-companion`, `wiki`, `cron`, `triggers`, `processes`, `docs`, `terminals`, `neovim-and-git`, `companion-shell`, `connection-and-queue`, each from `passports/` and corrected to the result. `companion-session.md` changes for the task card and the queue rows.
4. `tools/archlint`: refuses a storage key with a name of a selection or a device; it is built from the merge base, so it guards from the next landing.
5. `scripts/macui`, `capture-mac.sh`, `shoot.sh`: slot names.
6. `plugins/internal/slots`: only Backlog and Wiki import it, so it goes when both have moved.
7. One parity document for the user: "action, where it is now", picture pairs, numbers. All tests. The full table of § 5 on one core with the Mac test app and both simulators.

## 5. Acceptance, decisions, stored fields: who and how it is proved

"Stays" = the only tests that remain after the landing.

| Point | Part | Proof |
|---|---|---|
| 0 | entries, delta, stream | § 1 Gate; numbers and commands in the thread |
| 1 | mac-shell, mac-sections, phone-shell, phone-backlog; end | three clients on one core, other page, filter and form in each section, 30 s with changes from outside; two documents |
| 2 | client-screens; shells | 300 ms and no network; time from input to state at most 16 ms, 50 runs, Mac and simulator; page never held |
| 3 | client-store; shells; end | the draft of a new task, of an edit, of a Cron job and the open page × cut, app restart, core restart, plugin restart × Mac, phone |
| 4 | entries, client-store, go-backlog; end | exchange log after a cut shows only changes; tree equals a new client; cancel; reply lost; core restarted; newer change stays. **Stays:** repeat with a lost reply (Go), frames vectors (Go and Swift) |
| 5 | client-link, mac-connection, phone-connection | 6 cases × Mac local, phone direct, phone relay: all right; no answer; open but silent; Tailscale off; revoked; versions, both directions; plugin crashed |
| 7 | the Go parts; end | `selection-inventory.md`; the six named actions with A on one client and B on the other. **Stays:** one test over all manifests: a mutating command of these sections has a required id |
| 8 | the Go parts; end | list of keys on a copy of the state before and after; grep for the deleted names; Agents, Factory, Inbox by hand on three clients; Factory with two pages and two forms already in `delta`; the links of § 2.7 |
| 9 | shells, phone-backlog; end | parity document; voice on iPhone and iPad |
| 13 | entries, mac-shell; end | no question, no connection mark; start, open, click against main ≤ +10 %, 10 runs; the table of § 2.6 with `local` and `kind` in the request. **Stays:** the test of that table |
| 17 | go-*, stream, client-store; end | copy of the state folder: counts of tasks, pages, jobs, reviews, devices before = after; phone signs in; `run/` of secrets and graphs unchanged; old queue shown once |
| 18 | end | docs, passports, archlint with one bad key |
| Storage (user, 25 Dec) | client-store | 100 kills in a write; two files; revision and change in one transaction |
| Start from disk | mac-shell, phone-shell | core delayed 3 s; start time before and after |
| Prefetch | phone-shell | never opened page and task offline after a restart, with the time |
| 64 MB | phone-shell | measured size to the user |
| No copy in the core | delta | § 2.3 |
| Answer text not in the bus | delta | size of `bus.db` |

| Stored field | Owner | Survives |
|---|---|---|
| computer id | core store | rotation of the key, restart |
| `people` owner, devices, public key | `internal/people` | restart; removed with revoke |
| request journal | `internal/rpc`, own table | 9 days |
| `applied` on a task, a job | the plugin, in the object | 9 days; not in replies, exports, copies |
| `screens.db`, `kept.db` | `ClubmateClient/Storage` | app restart; `kept.db` also an update |

| Promise of the architecture | Part |
|---|---|
| D1 subject, `local`, one-time ticket | entries, stream |
| D2 `right` in manifests; closed by default | entries. In this card only the owner exists; people and grants are #67 |
| D3 | delta, client-screens |
| D4 ids, `root`, timer for kept worktrees, exact list of keys | Go parts, go-roots |
| D5 journal, `applied`, `seen`, compile refusal | entries, go-backlog, go-automation, delta |
| D6 stream, relay, signature, key for paired phones | stream, client-link |
| D7 package, disk, computer removed → its data removed after a warning | client-*, phone-connection |
| D8 local paths, only for these sections | mac-shell, phone-shell |

## 6. Deleted keys

| Owner | Deleted once, exact | Stays |
|---|---|---|
| terminals | `selected/` | `terminal/`, `bellSeen/` |
| processes | `selected/`, `sort/`, `options/` | `autokill/` |
| cron, triggers | `selected/`, `run/`, `json/`, `edit/`, `runJson/` | jobs, history |
| editors | `layout/` | `draft/` (text of a refused command), reviews |
| core | `legacy/` rows of the moved slots; `ui.state` of the moved sections | `legacy/`, `@client` and `ui.state` of Agents, Factory and Inbox: #65 |
| wiki, secrets, graphs | nothing | `read/`, `run/` |

Seen in the user's folder (read only): terminals 7, triggers 9 and 1, cron 1, processes 2, core `legacy/` 3, 2 paired devices. Never delete by one prefix for all plugins.

## 7. Risks

| Risk | What holds it |
|---|---|
| B costs more than A or weakens the check | it is decided in `delta`, with A behind the same interface |
| The processor gate fails | nothing else has started; the user gets the number |
| 30,000 lines grow | stop rule of § 3; a part over its limit is cut again before more code |
| The shells wait for six or seven parts | these do not depend on each other; the longest chain is five parts |
| Two stores stand beside each other until #65 | one rule picks the store: `legacy` in the manifest; #65 deletes the old one whole |
| Two parts change one file | lists of § 4; shared entries are finished in `entries` |
| Sections are blank between the parts | known; the shared branch is not shown to the user; nobody lands it in main before the last card |
| Main changes a moved section | merged each day by the developer of the running part; the change is made again in the new form |
| Prefetch loads the plugin | 2 calls in flight, recent first; measured on 981 tasks: processor of `backlog` and the core in the run |
| The old and new path of a phone live side by side | two relay streams for a phone; 16 for a Mac are enough for 8 phones; the check says it when the limit is reached |

Not checked by me: the numbers of the gates (nothing was run in this step), a real network, background limits of iOS.

## 8. Handed over

- #65: the old screen store with the adapter, `vary` and `Viewer`; the `legacy` index; the native Agents and Inbox, `once.go`, Capture and Agents entries of the old queue, `/v1`, `workspace.worktree.set`, the rows of the inventory that belong to agents, factory, hooks and secrets (also the ones marked "not confirmed" there).
- #66: prefetch on a Mac for another computer; the band and the pale copy for another computer; HTTPS errors.
- #67: a notification only to the person who is named by @nick, the owner too; "ask a person" ports; rights of other people.
- Backlog: simple editing of a wiki page on the phone.
- #65: the Send sheet of a review (slot `editor-nvim.review`, `editors/internal/reviews/sheet.go`), one for each workspace; only the Mac shows it.

## 9. Round 1 of Dev-3, point by point

| Point | Result |
|---|---|
| B1 two stores | taken: § 2.3, § 4.2; `ui2` goes in `entries`, not in `delta`, so `delta` and `stream` have no common file |
| B2 links | taken: `client.open`, § 2.7 |
| B3 sign-in | files taken: § 4.1. **Not** a "restart" text for an old MCP process: it gets its subject without a sign-in, § 2.6 |
| B4 gate a | taken: table § 2.6 |
| B5 timer | taken, first way: Neovim opens a route. A running terminal in the folder already refuses today |
| B6 `ByUser` | taken: table § 2.6; two functions and the calling plugin, so no answer changes |
| N1 | taken. Chain 12,300 of 29,150 |
| N2 | taken: 3,800 by task, two parts |
| N3, N4, N5, N6, N7, N8 | taken: § 3, § 4.13, § 2.4 and § 4.5, § 2.4, § 1, § 3 |

## 10. Round 2 of Dev-3, point by point

| Point | Result |
|---|---|
| B1 target of an open with no subject | taken: table and five rules in § 2.7; exceptions `agents`, `editor-nvim`, `docs`. Added: the popup must not get the 2 s limit of N2, today it has none |
| B2 four links | taken: § 2.7, § 4.11; `agents/repos.go` in `go-roots` |
| N1 no pid, core not in an `.app` | taken: § 2.6, never the app |
| N2 2 s after an act of the user | taken for pages: § 2.7, § 4.12; not for the document popup |
| N3, N4, N5 | taken: § 4.12, § 4.15 and the stored cut |

## 11. Round 1 of Astra-Plan, point by point

| Point | Result |
|---|---|
| 1 Start and Discuss run twice | taken: stored `starting`, § 4.9; Agents files in `go-backlog` |
| 2 page of the wiki chat | taken: the page comes with the send, § 4.10, § 4.12, § 4.13 |
| 3 Detach in the old queue, repeat of a new one | taken: table in § 4.5, `at` of the pin in § 4.9. Added: a captured Backlog task stays |
| 4 large wiki page | taken: `large`, § 2.1 |
| 5 Restart Neovim | taken: § 4.12. Added: the other commands that ⌘K sends with no object |

## 12. Round 2 of Astra-Plan, point by point

| Point | Result |
|---|---|
| 1 kill orphans from ⌘K | taken, my fault: the selected session, named in the question; `all` only for "All", § 4.12 |
| 2 `backlog.add` with `add/‹uuid›` | taken: § 4.5 |
| 3 recovery of Start and Discuss | taken: one id for a request, check with creation under `spawnMu`, save before submit, `settle`, table of outcomes, § 4.9. The save itself is outside `spawnMu` |
| 4 `pinnedRef` | taken: § 4.9 |
| 5 no page in `open` | taken: § 4.12 |
Sum now 30,000 (go-backlog 1,700), longest chain 12,450 (42 %).

After the cut was stored, Astra-Plan added one rule: a session that is not saved is not reported as existing, and no prompt leaves its queue. Taken: § 4.9, with `session.go`, `turn.go`, `queue.go`.

## 13. Structure check of the plan (Keeper)

Added: three lines in § 3 and the block **Structure (Keeper)** in § 4.1 to § 4.16. Parts, order and lines stay as cut.
