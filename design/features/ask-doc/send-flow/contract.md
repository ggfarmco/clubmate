# Ask doc round 5 · contract between the plugin, the doc page and the Companion

Source of truth for the UI: `README.md` (ruling) and `boards/R5-*.png` in this folder. User answers of 5 Dec 2026: hold 5 s; Next waiting in the hold bar; Change answers queues during a turn; ⌥X kept (designer's pick, no answer given).

Rules that hold for every part: the plugin decides every word and state and sends it as a field; clients render, never re-derive. All protocol changes are additive (docs/remote.md § Compatibility with store builds): a store-build phone that knows only `askBar`, `askDoc.card|record` and the ops `send`/`dismiss` must keep working.

## 1. Plugin state (plugins/agents, Go) — owner: plugin task

- `askDocState.State` gains `held` and `rejected`. Stored in the log (`ask-doc/closed` with the new states, plus `holdUntil`), so a plugin and a core restart keep them. After a restart a hold has at least 2 s left.
- **Send** (op `send`, also from an old phone): the doc goes to `held` with `HoldUntil = now + 5 s` (`askHold = 5 * time.Second`, overridable by `CLUBMATE_ASKDOC_HOLD_MS` for tests). When the hold ends the plugin submits the prompt as today (askDeliver) and the state becomes `answered`. Nothing pauses the hold.
- **Undo** (op `undo`): `held` → `waiting`, nothing sent, every pick, comment, note kept. A user prompt sent during the hold is queued behind the answers; Undo drops it from the queue and puts its text in `askDraft` (below), unsent.
- **Send now** (op `sendNow`): ends the hold at once.
- **Reject** (op `reject`): `waiting` → `rejected`, no answers sent, the Mac page goes back to the session and focuses the composer. The next user prompt of that session is sent as `[Clubmate] The user rejected your ask doc ‘‹title›’ (ask-3) and sent no answers. Their reason follows.\n\n‹message›` and the doc becomes `dismissed` with that message as reason (record: "no answers sent · reason sent"). While `rejected` and nothing typed, the session stays in Needs you with `pendingSummary` "write why".
- **Reopen** (op `reopen`): `rejected` → `waiting`.
- **Change answers** (op `change` on an `answered` doc, while the session lives and no newer doc replaced it): a new doc `ask-N` with `changeOf: ask-3`, the answers, comments and notes of ask-3 copied, state `waiting`, mode changing; the page opens on it. Its `send` holds 5 s like any send and then sends only the difference: `[Clubmate] The user changed answers in ask doc ‘‹title›’ (ask-3) after you got them: 4 Backport: 0.9.4, 0.8 LTS → 0.9.4. Note on 4: …`; mid-turn it queues like a message. Op `cancelChange` closes the copy `cancelled` with no record row. ask-3's record then reads "… · changed 09:44". No Change answers on rejected, dismissed, cancelled/replaced or held docs.
- Op `dismiss {reason}` stays as it is, for store-build phones; the new page no longer offers it.
- The agent-visible text (`plugin.json` agents.ask-doc `details`, docs/agents.md § Ask doc) says what the agent gets for a reject and for changed answers.

## 2. `agents.transcript` fields — owner: plugin task; read by the Companion and drawn as SDUI on the Mac

- `askDoc.record` adds (all optional):
  - `state`: the new values `held`, `rejected` (clients that don't know them fall back as today).
  - `holdUntil` (RFC 3339 with ms) and `holdMs` (5000) while `held`; the head reads "Sending in ‹n› s…" — the client formats `n = ceil((holdUntil − now)/1 s)` into the plugin's `holdLine` ("Sending in %d s…").
  - `actions: [{op, label, key?}]`: held → `[{op: "undo", label: "Undo", key: "⌘Z"}]`; answered → `[{op: "change", label: "Change answers"}]`; rejected → `[{op: "reopen", label: "Reopen doc"}]`. A client sends `op` through `agents.ask-doc-event {session, request, event: {"op": op}}`.
- New top-level `askDock` (beside `askBar`; while it is set `askBar` is absent, so a store-build phone simply shows no bar):
  - `{kind: "held", request, title: "Sending your answers in %d s", holdUntil, holdMs, next?: {session, label: "Next waiting →", key: "⌥N"}, actions: [{op: "undo", label: "Undo", key: "⌘Z"}, {op: "sendNow", label: "Send now"}]}` — the ring drains from `holdMs` to 0.
  - `{kind: "sent", request, title: "Sent · Claude has your answers", next?: {session, label: "Next waiting: Rate-limit notices · 1 question", key: "⌥N"}, close: true}` until the agent's next message or ✕ (op `sentSeen`).
  - `{kind: "reason", request, title: "Doc closed · Claude waits for your reason", actions: [{op: "reopen", label: "Reopen doc"}]}`.
- New `askComposer` (optional): while `rejected` `{request, chip: "Why not this approach · goes to Claude", send: "Send to Claude"}` (the chip's ✕ sends op `reopen`); while `held` `{request, send: "Queue", caption: "Queued after your answers · Undo keeps it here, unsent"}`.
- New `askDraft {request, text, id}` once after an Undo dropped a queued prompt: the client puts `text` into the composer once per `id`.
- `agents.sessions`: `askHoldUntil` on a session whose doc is held; the row reads "sending ‹n› s" (Mac row words from the plugin; the phone formats the same `holdLine`-style word `askHoldWord` "sending %d s").
- Toast after Undo: `askNotice {id, text: "Send undone · nothing went to Claude"}` (once per id).

## 3. Page state (`askState`, askdoc_view.go → ask.js) — owner: plugin task adds fields, doc-page task draws them

- `reject: {label: "Not this approach…", key: "⌥X"}` while the doc waits and is not a change copy; `menu` gets `{op: "reject", label: "Not this approach…"}` first and drops the Dismiss… row.
- Change copy: `change: {badge: "changing", banner: "Changing your answers. Claude already has the first ones; only changes are sent.", cancel: "Cancel", cancelKey: "⎋"}`; per question `changed: "changed · was 0.9.4, 0.8 LTS"` when its answer differs from the original; `footer.send.label` "Send changes" with `footer.count` "1 change".
- After `send`, `reject` or `undo` the plugin moves the Mac selection (the user's own action): send/reject → the session; undo → the doc page. The phone pops/pushes its doc page on the same events from the client side.

## 4. Keys (docs/shortcuts.md, same commit as the binding)

- ⌥X on the doc page: Not this approach (doc-page task, Mac host keys in ClubmateDocument/Clubmate AskDocKeys).
- ⌘Z in the session while a doc is held and no text field holds text: Undo. ⌥N while the held or sent bar shows Next: open that session. (plugin task: Mac SDUI keys.)

## 5. Who does what

- **Plugin task** (Go + Mac SDUI): `plugins/agents/askdoc.go` (askDeliver, askNew, events), `askdoc_state.go` (states, log, restart), `askdoc_card.go` (record, bar, dock, composer fields), `askdoc_page.go` (Mac SDUI cards/bars/composer chip, navigation), `askdoc_view.go` (page state fields), `askdoc_prompt.go` (reject + change prompts), the hold timer, `agents.sessions` fields, Needs you; `plugin.json`, `docs/agents.md` § Ask doc, `docs/sdui-protocol.md` if SDUI props change, `docs/shortcuts.md` (⌘Z, ⌥N). Tests with a restart.
- **Doc-page task**: `client/ClubmateDocument/Sources/ClubmateDocument/Web/ask.js`, `ask.css`, `DocumentAsk.swift` and the Mac key route for ⌥X (`client/Clubmate/SDUI/DocumentNodeView.swift` AskDocKeys), `docs/shortcuts.md` (⌥X): header ghost button (Mac width), ··· first row, change-copy mode, no Dismiss sheet when `reject` is present (keep it for state without `reject`). Shared by the Mac and the phone web view.
- **Companion task**: `client/CompanionKit/Sources/CompanionKit/AskDoc.swift`, `AgentsModels.swift`, `SessionScreen.swift` (dock: held/sent/reason), `client/Companion/Plugins/Agents/AskDocViews.swift`, `SessionDetailView.swift` (composer chip, Queue label, draft, toast, pop the page on send/reject), the iPad capsule in the detail bar, fixtures `client/Companion/App/AskDocFixture.swift`, tests in `CompanionKitTests/AskDocTests.swift`.

## 6. Addendum after the UI check (5 Dec 2026) — fields added for the boards

All additive and optional; the plugin decides the words, clients format `%d` only.

- `agents.sessions` row: `askHeaderWord` — held: "Sending in %d s" (formatted with `askHoldUntil` like `askHoldWord`), rejected: "Write why". The Mac session header badge and the phone header subtitle show it in place of the usual state word.
- `askDock` held: `line` (already sent: "5 answers · 3 comments · 2 notes"; for a change copy "1 change") and `short: "Sending in %d s"` for narrow bars (the phone); sent: `next.line: "Next: ‹session title›"` for narrow bars (the phone shows `line` under "Sent" and a "Next →" button).
- `askComposer` rejected: `caption: "Sends with a line that you rejected the doc · × on the chip reopens it"`.
- Change-copy `footer`: `comments` "Claude already has your first answers"; `left` "Claude is mid-turn: sends after it" only while a turn runs (phone: "Sends after Claude's turn" — the plugin sends `footer.short` for the phone).
- The reason prompt: the transcript echo shows the user's message as typed; only the agent gets the `[Clubmate] …` wrapper.
- `cancelChange` moves the Mac selection back to the session (the user's own action), like send and reject; the phone pops the page.
