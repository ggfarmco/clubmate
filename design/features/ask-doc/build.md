# Ask doc — build contract (#1485)

1 Dec 2026. The contract between the build tasks. Design: `rules.md` (rounds 1 to 4, § Left open has the rulings of 1 Dec). Concept: `design/features/ask-doc/concept.md` § B, § Round 2. Where this file and `rules.md` differ on a word or a state, `rules.md` wins; where they differ on a field name or a shape, this file wins.

**Goal.** An agent calls `agents_ask_doc` with one HTML file. The user answers it as a document on the Mac, the iPhone and the iPad (questions, remarks, comments, notes, figures, code excerpts, asides). One Send starts one turn of the agent with all answers.

## The split

| Task | Owns | Depends on |
|---|---|---|
| A · parser | `pkg/docrender/ask*.go`, `go.mod` (`golang.org/x/net`), `THIRD_PARTY_LICENSES.md` | this contract |
| B · plugin core | `plugins/agents/askdoc*.go`, `plugin.json`, the log kinds, the record field, the state, the events, the read command `agents.ask-doc`, the card / bar / record / composer-role fields in `agents.transcript` and `agents.sessions`, the composer's text as the doc's note, the new aside anchors and Send back into the doc, `pkg/sdui` document kind `ask`, `internal/sdui/catalog.go`, `docs/agents.md` § Ask doc, `docs/sdui-protocol.md`, `internal/mcp/clubmate.md`, `askUserFormat` | A's types (stubbed in `pkg/docrender/ask.go`) |
| C · page | `client/ClubmateDocument` (`Web/document.js`, `document.css`, Swift bridge, tests, and the tests wired into `make test` and CI) | the markup and the state below; fixtures `client/ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures/askdoc-*` |
| D · Mac | the Mac SDUI in `plugins/agents` (the `ask:` page route, the card, bar and record nodes, the composer chip, the aside slot on an `ask:` page) and `client/Clubmate` (`DocumentNodeView` passes `ask` and events, the width rule, the composer role) | B, C |
| E · Companion | `client/Companion`, `client/CompanionKit`: transcript card, bar, composer role, the native doc page, the native glass answer bar, aside sheet and iPad column, list row | B, C |

A, B and C run at the same time. D and E start after B and C landed.

## 1. The agent's file (A)

One `.html` file in the doc scope (`docs/docs-viewer.md` § Scope), at most 4 MiB. Plain HTML for the text, plus:

- `<cm-ask id header [multi | text] [about]>`: the question text (the element's own text and inline markup), then 2–4 `<cm-option label [recommended]>description</cm-option>`. `id` is required: `[a-z0-9-]{1,32}`, unique. `header` is required, at most 12 characters. `text`: a free answer only, no options. `about`: the `id` of a figure in the doc. Other is always offered (not for `text`). Never an option named "None of these" (Clubmate adds it to `multi`).
- `<cm-remark>`: a note from the agent that asks nothing; inline and block text inside.
- `<cm-chart type="bar|line" title unit [id]>` with one `<table>` (first row: an empty cell, then the series names, 1–4; each next row: the category in `th`, then one number per series) and an optional `<figcaption>`.
- `<pre class="mermaid" [title] [id]>`: a diagram. A `<figure>` round it takes its `<figcaption>`.
- inline `<svg>` (the subset of concept § Round 2), `<img>` of a file in scope (inlined as `data:`, the doc limits).
- `<cm-board src [width] [height] [id] [title] [alt]>`: an `.html` file in scope (a boards page, a mock-up; a raw Claude Design `.dc.html` board is refused, since it loads its CSS and icons from the canvas's `/_blob/` URLs and draws as bare markup: build its page with `scripts/design/boards-page/build.mjs`) drawn once, when the agent calls `agents.ask-doc`, and stored in the parsed body as `<img src="data:image/png;…">` in a figure of kind `image` (the same figure as `<img>`: caption, `about`, zoom; inside a `<figure>` or alone). `src` is resolved and scope-checked like `<img>`. The app draws it in WebKit (`WKWebView`, the engine every Mac has; headless Chrome is not needed) at `width` px (320–4000, default 1260) and takes the whole page, or its top `height` px (at most 8000; a taller page is refused with that hint), at 2× but at most 2520 px wide (a wide board scales down; a PNG over 2 MiB is scaled down again, then refused). Scripts and web fonts run and the draw waits for fonts and images; the network is blocked (`http(s)`, `ws(s)`, `ftp`), WebRTC, media devices and DNS prefetch are off, the page reads only files in its own folder, a board that does not settle frees the queue after 20 s, and it is drawn in the light appearance. A board that cannot be drawn is refused with the reason (no app, an app too old to draw boards, a load error, a board that takes longer than 45 s to draw or waits more than 75 s behind other boards; the core waits 85 s and the call's timeout is 600 s, which covers 6 boards); images that did not load stay blank and give a warning. At most 6 boards a doc. The stored doc keeps the picture when the file changes, and a store-build phone shows a plain image.
- `<cm-code src lines [ref] [title]>`: an excerpt read from git. `src` is relative to the session's worktree; `lines="40-62"`; `ref` a git ref (default `HEAD`).
- Allowed and refused HTML: concept § Round 2 "Allowed HTML" and "Refused". A refusal is an error with every problem listed, never a silent drop.
- The markup of § 2 belongs to Clubmate, so the agent cannot fake it: a `data-*` attribute in the source is refused; `class` takes only `num`, `muted`, `good`, `warn`, `bad`, `language-…` on `code` and `mermaid` on `pre`; an `id` of the form `b‹n›`, `f‹n›`, `x‹n›` or `cm-…` is refused. The hostile tests cover each.
- A `<pre>` (typed code or a mermaid source) holds text only: a link, an image or a `<cm-…>` element inside it is refused (not shown as text). A chart table holds plain text and numbers: no attribute, no `<caption>`, no markup in a cell. A drawing's `id`, or a diagram's, goes to its figure; an `id` on both the `<figure>` and the figure's content is refused. Put the agent rule of these in the tool's `description` (B).
- The question's text, an option's label and description, a header and a title are plain text: inline markup in them becomes its text. The page writes every string of the state with `textContent`.

Refused at the call (an `AskError` with all problems): any refused element or attribute; no `<cm-ask>`; more than 8 `<cm-ask>`; a bad `id`, a duplicate `id`, a missing or long `header`; an option count out of 2–4 (not `text`); a `multi` with an option "None of these"; `about` that names no figure; a bad chart table (not numbers, more than 4 series, no rows); a `<cm-ask>` with no text block before it in the doc (agterm-compare § 3.6). Warnings (returned with `pending`): more than 3 figures; one question and no other text ("use AskUserQuestion"); an excerpt that cannot be read (the doc shows the not-found frame).

## 2. Parser output (A → B)

`pkg/docrender/ask.go` (the types are in the stub; A fills `ParseAsk` and may add fields, never rename):

- `ParseAsk(src []byte, opts AskOptions) (AskDoc, error)`; `opts.Excerpt(src, ref string, from, to int) (Excerpt, error)` is the plugin's git reader (B gives it, as `quiz.go readExcerpt` does).
- `AskDoc.Body` is the cleaned HTML that the page shows. It is static: it changes only with a new file. Everything that changes while the user answers is in the state (§ 3).

### The body markup (A writes it, C reads it)

| Part | Markup |
|---|---|
| A block that takes a comment | the element gets `data-b="bN"` (N from 1 in document order): `p`, a `li` (its own text), a body `tr`, `pre`, `blockquote`, `dt`, `details`, a figure, an excerpt, a remark. An agent's own `id` stays as `id`. |
| Heading | `id` (the agent's or a slug), no `data-b` |
| Question | `<section class="cm-ask" data-q="‹id›" data-b="bN"></section>`, empty: C draws it from the state |
| Remark | `<aside class="cm-remark" data-b="bN">‹cleaned content›</aside>` |
| Chart | `<figure class="cm-figure" data-b="bN" data-fig="fN" data-kind="chart" data-label="Figure 2" data-kind-word="chart" data-title="…" data-chart='{"type":"bar","unit":"syncs per week","series":["0.9","0.8 LTS"],"categories":["W45","W46"],"values":[[9,14],[1,2]]}'>‹the table›<figcaption>…</figcaption></figure>` (`values[series][category]`) |
| Diagram | `<figure class="cm-figure" … data-kind="diagram" data-kind-word="diagram"><pre class="mermaid">‹source›</pre><figcaption>…</figcaption></figure>` |
| Drawing, image | the same frame, `data-kind="drawing"` (inline `svg`) or `"image"` (`img`) |
| Excerpt | `<figure class="cm-excerpt" data-b="bN" data-x="xN" data-path="sync/client.go" data-abs="/abs/path" data-line="40" data-title="sync/client.go:40" data-range="lines 40–62 · 3f9c2e1"><pre class="chroma"><code><span class="line" data-n="40">…highlighted…</span>…</code></pre></figure>`; not found: `data-missing="Couldn't read sync/client.go:40–62 at 3f9c2e1."`, `data-reason="The file has 48 lines at this commit."` and no `pre` |
| Typed code | `<pre class="chroma cm-typed" data-b="bN">` highlighted by chroma from `class="language-…"` |

Only the outermost block takes `data-b`: a `p` in a remark, a `li`, a `blockquote` or a `details` gets none; a `li` takes it for its own text, and a nested list's items take their own. Golden test: A writes `Fixtures/askdoc-source.html` (the agent's file for the PR #212 example) and its test turns it into exactly `Fixtures/askdoc-body.html` (with a fixed excerpt reader); if A's output must differ from the fixture, A changes the fixture in the same commit and says so in its report. Figure numbers count charts, diagrams, drawings and images in document order. `AskDoc` also lists `Blocks` (id, kind, the first 60 characters or the label), `Questions`, `Figures`, `Excerpts`, `Warnings`; B uses them for the prompt and the outline, never re-parses the body.

## 3. The state (B → C, D, E)

One JSON object, the same on every client. B builds it (`askState`) and sends it as the `ask` prop of the Mac's `document` node and in `agents.ask-doc` for the phone. C draws everything in the page from it; no client derives a word, a count or a state. Fixture: `client/ClubmateDocument/Tests/ClubmateDocumentTests/Fixtures/askdoc-state.json` (the PR #212 example, 3 of 5 answered) with `askdoc-body.html`. B's test checks that its state for the same example has the fixture's keys.

Top level: `v` (1), `request`, `rev` (grows on each change), `state` (`waiting` · `answered` · `dismissed`), `readOnly`, `title`, `badge {text, tone}`, `meta`, `status` (a line under the title, or null), `labels` (every fixed word the page shows), `questions`, `blocks`, `figures`, `excerpts`, `docNote`, `outline`, `fold`, `footer`, `menu`, `dismiss`, `asides`.

- `questions[]`: `id, number, header, text, kind (single|multi|text), about ("↑ Figure 2" or null), block, options[] {value, label, description, recommended, picked, aside}, none (multi only: {picked}), other ({picked, text}; null for text), answer (text kind: the text), answered, skipped, folded ({prefix, text, tag} or null; prefix "Other:", text quoted for a free answer), note (text), aside ({id, state} or null)`. `value` is the 1-based option number as a string.
- `blocks`: only the blocks that have something: `{"b5": {"comment": {"id": "c1", "head": "You · comment on sync/client.go:40", "text": "…"}, "aside": {"id", "state"}}}`. On a remark the comment is the reply ("You · reply to Claude's note").
- `figures`: `{"f1": {"error": null}}`: only what changes; a reported mermaid error.
- `excerpts`: `{"x1": {"stale": "PR updated since 3f9c2e1" or null}}`.
- `docNote {label, placeholder, text}`.
- `outline[] {kind (heading|figure|excerpt|question|remark), text, target, state?, number?, note?, mark?}` and the comments group as `outline` rows of kind `comments` / `comment`. `fold`: the one-row "In this doc · …" line.
- `footer` (null on a dismissed or cancelled doc: no client draws a Send bar there) `{bars[] (answered|skipped|open), count, comments, next {label, short, target} or null, left, leftUrgent, moved, skip, send {label, ready, a11y}, all, skipped, sent}`. `sent` after Send: `{line, nextLabel, next {label, session} or null, none, back}`.
- `menu[] {op, label, tone?}`: Skip the rest, Dismiss…. `dismiss {title, body, field, cancel, confirm}`.
- `asides {count, label, next}`: the header's Aside button (⌘]).

## 4. Events (C → host → B)

The page posts `{type: "ask", event: {...}}` on the `clubmate` handler; the host (D: the Mac's `DocumentNodeView` sends ui action `ask` with the event as a JSON string; E: the Companion calls the command) passes the event unchanged. B handles it in `agents.ask-doc-event {session, request, event}` (user only, `CLUBMATE_AGENT_SESSION` refused) and returns `{state}`; the Mac gets the new state through the slot.

| `op` | Fields | Effect |
|---|---|---|
| `pick` | `q, value` | single: set; multi: toggle; clears None |
| `none` | `q` | multi: tick None, clear the others and Other |
| `other` | `q, text` | set Other (`""` clears it); single: replaces the pick |
| `text` | `q, text` | the free answer |
| `note` | `q, text` | the note on the answer (`""` deletes) |
| `comment` | `b, text` | the comment on a block, the reply on a remark (`""` deletes) |
| `docNote` | `text` | the doc's note |
| `aside` | `q?, value?, b?, quote?` | open (or reopen) the aside on an option, a question, a block, or a passage selected in a block (⌘\: `b` and the selected text as `quote`) |
| `asideOpen` | `session` | show that aside |
| `send` | | Send; refused with open questions (C moves to the first open one itself, from `footer.leftUrgent` and `moved`) |
| `skipRest` | | each open question → skipped ("Claude decides") |
| `dismiss` | `reason` | close with no answers; the reason is required |
| `next` | | after Send: open `footer.sent.next.session` |
| `back` | | back to the session |
| `mermaidError` | `fig, message` | stored, sent to the agent with the answers |
| `openFile` | `x` | Mac: open the excerpt's file in nvim at its first line; B resolves the path from the snapshot |
| `copy` | `text` | the host copies (C has no clipboard in the page) |

Each pick, comment and note is stored when made (`ask-doc/picked`), so a half-answered doc survives a restart and two clients see each other's picks. A text (Other, a free answer, a note, a comment, the doc's note) is posted when its field is saved (↩, Save, blur), never on each key.

## 5. Plugin (B)

- Tool `agents.ask-doc {path, title?}` (`agent: true` → `agents_ask_doc`). Returns at once `{request, status: "pending", next, warnings}` or an error with the parser's problems. Night, AFK and child sessions get `{status: "declined", next}` ("put your picks in your reply" / "ask your parent in your final message"). `request` is `ask-N`. A child's doc that goes to its parent (concept § B) is a later build (backlog); the first build declines it.
- Read command `agents.ask-doc {session, request}` (hidden, remote, user only): `{title, path, html, rev, state}` for the phone and for a read-only record. `agents.transcript` carries, for each ask doc entry, `askDoc {request, card | record}` (the words of rules (f), (w), (6)(7) and the dismissed record, with `prompt`: the exact text sent, for "What Claude got"), and while a doc waits `askBar {request, title, line, open}` and `composerRole {chip: "Note for the doc", line, request}`. While a doc waits, the session's composer text is the doc's note (B handles the composer's submit as `docNote`, and ⌘↩ as `send`); it never starts a prompt.
- Asides: new anchors `{askDoc: request, question, option}` (option or question) and `{askDoc, block, quote?}`; Send back targets of `rules.md` § Round 4 (`to: answer | note | comment | reply | docNote`), each saved at once into the doc, appended after a blank line, never sent to the agent. The aside stays shown beside an `ask:` page (`ui.go` clears the aside slot on pages today).
- Log kinds: `ask-doc` (request, title, path, the file as asked, the `AskDoc`), `ask-doc/picked` (each event that changes an answer), `ask-doc/closed` (`answered` · `dismissed` · `cancelled`, the exact prompt text sent). The pending ids are on the record (`AskDocs []string`), so Needs you and the auto-close rule survive a restart. A test restarts the plugin (`f.restartPlugin`) and checks a half-answered doc.
- Status: `needsYou` once the turn ended; `pendingSummary {kind: "askDoc", lead: "Asks:", text: "5 questions · PR #212"}`; the Mac row word "5 questions" in amber; the row counts once in Needs you.
- The prompt on Send (one turn, as `connect.go finishConnects`):

```
[Clubmate] Answers to "PR #212 · Retry on 429" (ask-3):
- approve: Approve and merge
- backoff: Other: "Cap at 30 s, but keep the jitter"
- changelog: Fixed
- backport: 0.9.4, 0.8 LTS
  note: "these two, but 0.8 needs its own PR"
- release-note: "Sync retries on 429 with backoff, capped at 30 s."
Comments:
- c1 on b5 (sync/client.go:40): "time.Sleep ignores ctx …"
- c2 on b14 (Figure 2): "0.8 polls 7 times less often …"
- c3 reply to b9 (Claude's note "The author skipped the changelog…"): "Yes, add it after the merge."
Note for the doc: "Merge only after mira-o confirms the 30 s cap on the PR."
```

  None of these → `- backport: none of these (empty list)`; skipped → `- release-note: skipped, you decide`; a diagram error → `Diagram errors:` lines. Dismiss → `[Clubmate] The user dismissed your ask doc "‹title›" (ask-3) and sent no answers. Reason: "‹reason›"`.
- Excerpts: read at the call with `git show ‹ref›:‹src›` in the session's worktree, stored in the snapshot; `stale` when `ref` resolves to another commit than the stored one while the doc waits.
- Next after Send: the first other session in the Needs you order (`jump.go needsOrder`).
- The rule for agents (concept § Round 2 "The rule for agents", agterm-compare § 3.6) goes into `askUserFormat` (`finish.go`) and `internal/mcp/clubmate.md`; the tool's `description` in `plugin.json` holds the format of § 1.

## 6. The page (C)

- `DocumentKind.ask`; `DocumentContent.ask` (the state JSON as a string). A new `ask` with the same `rev` of the body calls `window.clubmate.setAsk(json)`, never a reload, and never resets an open field, its text, the focus, the block cursor or the scroll. `DocumentWebView(… onAsk: ((String) -> Void)?)` gets each event JSON. `mermaidError` goes through `onAsk` as an event for an ask doc. The host can call `window.clubmate.askFocus(target, urgent)` (the touch bar's Next and its Send with open questions).
- Tokens: the page has no `cm.css`; the boards' `--ac-i` is `--accent`, `--t3` is `--muted`, `--t2` is `--text-2`, `--bd` is `--border`, `--bd2` is `--border-strong`, `--s2` is `--code-bg`, `--fg` is `--text`.
- C draws from the state, in the page, on all clients: the title row (title, badge, meta, ···, Aside button), the outline (the margin column when the page is 990 px or wider; else the `fold` row), question blocks, None of these, Other, the note on an answer, remarks with a reply, comment bands, the doc's note block, figure frames with Enlarge (charts drawn by `document.js` from `data-chart` at the column's width, again on resize; diagrams; drawings), the excerpt frame (git mark, title, range, Open in nvim on the Mac only, stale line, not-found state), the aside marks and the aside button at a block's right edge, the ··· menu, the Dismiss sheet, the long-press menus on touch, the read-only states. The Mac's docked footer is in the page too (`html.dock`, set by the Mac host); on touch the page has no footer: E draws the native glass bar from `state.footer` and leaves room for it (a bottom inset the host sets).
- Keys in the page (when the web view has focus): j / k block cursor, 1–4 pick, 0 None of these, o Other, c comment (on a question: the note), a Ask aside, ⌘\ Ask aside on the selected text, n Next, ↩ enlarge a figure, ⌘↩ Send (with open questions: move to the first, `leftUrgent`), ⎋ cancel a field; in a field ↩ and ⌘↩ save, ⇧↩ new line. ⌘[ and ⌥Q are the host's. Check each against `docs/shortcuts.md` (bare `n` rejects a permission in the transcript; check that no monitor takes it on the page) and add the page's keys there.
- Tests: `client/ClubmateDocument/Tests` (XCTest with a real `DocumentController`), from the fixture (declared as a test resource): each question state, None clears, the events posted, `setAsk` keeps an open field, the chart drawn at two widths, a failed diagram, the excerpt frame and its not-found state, read-only after Send. C adds the package's tests to `make test` and CI.

## 7. Mac (D) and Companion (E)

- D: the page is `agents.main` with the selected id `ask:‹session›/‹request›` (`pageID`, `pageView`: the Back bar ⌘[ and the crumb, then the `document` node of kind `ask`, `size: fill`); ⌥Q switches between the page and the transcript; the web view takes the focus when the page opens. The transcript (SDUI nodes from B's fields): the card where the agent asked, the bar docked above the composer while the doc waits (new: the question-card fold is not in this tree), the record after Send or Dismiss with "What Claude got" (the exact prompt). The composer chip "Note for the doc" (`composer_chip.go`). Asides beside a doc page: the width rule of `rules.md` § Round 4 (under 990 the aside goes under the doc; 990–1429 aside 400; 1430+ aside 440; the doc never under 590; the drag edge stays); one ⌘[ only (the page's Back), not a second one in the aside's header.
- E: the transcript card, the bar and the composer role from `agents.transcript`; the doc page (a native screen that hosts `DocumentWebView` with the state from `agents.ask-doc`, as `DocPageView` does: the page belongs to the native Agents screen, so it is native; no SDUI node can host it) with the native glass answer bar (rules (u), (g), (5), (10); Send that looks dim but acts, with a VoiceOver label from `footer.send.a11y`); the list row "Asks: 5 questions · PR #212"; the aside sheet (iPhone, iPad portrait; large detent) and the 400 pt trailing column (iPad landscape; the 11" list hides while it is open); after Send, Next opens the next session.
