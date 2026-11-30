# Ask as a document — concept

30 Nov 2026. Source: Radio-T 1040, 00:53–01:03 (`clubmate-notes/research/radio-t-1040/rt1040.md`, lines 107–125). No product code yet.

## Problem

- An agent asks questions one by one, with two words of context. "Delete both or keep both?" About what?
- The user wants one place with all the context, all the questions and all the answers, to see how the answers work together.
- The host's fix ("web-rev"): at a decision point the agent writes about 50 lines of Markdown. Under each part that needs a decision there is a question block (radio, checkbox or free text). The agent's own remarks are grey. The user can comment on any other part. Submit is blocked until each question has an answer.
- Use case: the morning review of contributor PRs. "Approve?" without context is useless.

## What Clubmate has today

| Thing | What it does | Gap |
|---|---|---|
| Question card (AskUserQuestion) | 1–4 questions, 2–4 options each, Other. Blocks the turn, amber, Needs you. On the Mac all questions are open at once; the phone pages them. Fold: full, peek, bar (⌥Q). | The context is the agent's message above the card, not next to each question. No remarks. No comment on the context. At most 4 questions. |
| Open items | Decisions and offers at the end of a turn. Nothing waits. Each item quotes one sentence of the report. | One sentence of context. |
| Quiz card | A blocking question with a code excerpt, stored in the session log. | For guided reading only. |
| Docs viewer | `docs_open`, `docs_present`: a rendered Markdown file or an artifact. Read-only. | No input goes back to the agent. |
| nrev | Comments on code lines in nvim, sent to the agent as one review. | Code only, in nvim only. |

## Directions

### A · Context on the card

The question card gets one more field.

- **Tool:** `agents_ask {questions: [{header, question, context, options, descriptions, multiSelect}], note?}`. `context` is Markdown, at most 20 lines. Up to 8 questions.
- **Where:** the question card of today. On the Mac each question has its context above its options. On the phone the context is a fold on each page.
- **Answer:** the options and Other of today. No comment on a line.
- **Back to the agent:** as the tool result, as AskUserQuestion does now.
- **Stored:** the session log, as an elicitation.
- **Cost:** S–M. Plugin: one tool. Mac: a `choice` row with a `document` of `size: fit`. Phone: one more row.
- **Weak points:** the context is cut into one piece per question, so the user does not see the whole. No remarks, no comments. The dock above the composer is too small for 50 lines.

### B · Ask doc in the session (recommended)

The agents plugin owns a new kind of question: one document with the questions in it. The user chose this direction; § Round 2: HTML changes the file from Markdown to HTML with charts and diagrams.

- **Tool:** `agents_ask_doc {path, title?}`. The agent writes one Markdown file (a normal Write call) and calls the tool. The file holds plain Markdown plus two fenced blocks:

  ````markdown
  ## PR #212 · retry on 429
  What the PR does, the diff summary, the precedents…

  ```ask id=approve header="Approve"
  Approve PR #212?
  - Approve (recommended) — it fixes the retry loop, the tests cover it
  - Request changes — the backoff has no cap
  - Close — out of scope, see #180
  ```

  ```remark
  The author skipped the changelog. I can add the line after the merge.
  ```
  ````

  An `ask` block is one question: `header` (a chip of up to 12 characters), the question, 2–4 options with a description each, `multi` for checkboxes, `text` for a free answer only. Other is always offered. `(recommended)` marks the agent's own pick. A `remark` block is a grey note from the agent that asks nothing. The plugin parses the file and refuses a bad block with a message that says what to fix. It stores the text as it was when asked (as the quiz stores its excerpt), so a later edit of the file does not change the question.
- **Where, Mac:** a page in the Agents main pane in place of the transcript (as a run page or a gate page: crumb, Back to the session ⌘[). The document is at reading width. Question blocks are warning-tone cards in the text. Remarks are grey bands. A docked footer reads "3 of 5 answered", shows one chip for each question (a click scrolls to it) and has Send answers ⌘↩, disabled until each question has an answer. In the transcript the ask doc is one card "Claude asks · 5 questions · ‹title›" with Open; the dock above the composer shows the question card's bar with the same count. The designer rules on page, side pane or popup.
- **Where, iPhone and iPad:** a page pushed from the session (as the doc page). The same footer. The session screen shows the bar above the composer with Open. On the iPad the page is in the detail column.
- **Answer and comment:** pick an option or type Other. Each block of the text (paragraph, list item, table row, code block) takes a comment: a + in the left margin on hover (Mac), a long press (phone). A comment is a tinted band under its block, the nrev Band look. Comments are optional and are counted in the footer.
- **Back to the agent:** the tool returns at once with `{request, status: "pending"}` and the agent ends its turn (as `agents_connect_repo` does: a tool call times out, a request has no limit). One submit starts one turn: `[Clubmate] Answers to "‹title›" (ask-3): Approve → Approve; Backoff → Other: "cap it at 30 s". Comments: on "The author skipped…": "add it now".` A new version of the file with the same `id`s keeps the answers already given (round 2: the user comments, the agent sends a better version).
- **Status:** the session is `waiting` and `needsYou`, with `pendingSummary {kind: "askDoc", text: "5 questions · ‹title›"}`. `wait: false` posts it as open (the Open group; nothing waits). AFK and night sessions get `declined` and go on with their own picks. A child's ask doc goes to its parent, as a child's question does today.
- **Stored:** in the session log: `ask-doc` (id, title, the text, the parsed blocks), `ask-doc/picked` (each pick and comment as it is made, so a half-answered doc survives a restart), `ask-doc/closed` (answers, or skipped, or cancelled). The pending id is on the session record, as `connectRequests` is, so Needs you survives a restart and the session is not auto-closed. A test restarts the plugin and checks.
- **Rendering:** one `document` node of kind `ask`. `pkg/docrender` renders the text, the question blocks and the block ids; the shared `ClubmateDocument` web view draws them and sends `answer {question, …}` and `comment {block, text}` events to the plugin. The Mac, the iPhone and the iPad use the same web view, so the behaviour is the same on all three. The plugin decides every state (`answered`, `needsAnswer`, counts, labels).
- **Afterwards:** the answered doc is a record in the transcript ("Answered · 5 of 5 · 2 comments") and opens read-only with the picks shown.
- **Cost:** L, about 4 tasks: (1) plugin: parser, store, status, prompt, tests with a restart; (2) `docrender` + `ClubmateDocument`: question blocks, remark, comment band, events; (3) Mac page, footer, transcript card, dock bar, keys; (4) Companion page and bar. Plus the rule in `internal/mcp/clubmate.md` and the docs.

### C · Review any doc (the web-rev clone)

The docs viewer gets an annotation layer for every document.

- **Tool:** `docs_review {path, annotations: [{anchor, kind: question | remark, …}]}`. Any Markdown doc (a plan, a spec, a report) opens for review. The agent sets question and remark annotations; the user sets comment annotations on any selected text.
- **Where:** the docs popup on the Mac, the doc page on the phone, with a Submit bar.
- **Back to the agent:** a prompt with the answers and the comments, each with its quote. The agent edits the doc and opens round 2.
- **Stored:** in the docs plugin, per path and round. Needs you goes through a new call into the agents plugin (as `agents.doc-gate` does).
- **Cost:** XL. All of B, plus text-range anchors that survive edits, an annotation store in a second plugin, a cross-plugin Needs you, and the popup as a place where a session waits (it is modal and belongs to the workspace, not to a session).
- **Strong point:** it also covers "comment on any plan or spec", which B does not.

## Recommendation: B

- It gives the full use case (context, questions, remarks, comments, one submit) with one owner, the agents plugin, where Needs you, the log and the restart rules already live.
- A is cheap but does not solve the problem: the context stays in pieces.
- C is B plus a second feature. B's block ids and comment band are made in `docrender`, so "comment on any doc" can reuse them later.

## How it relates to the rest

| Existing | Relation |
|---|---|
| Question card | Stays for one short question that needs no context. The ask doc reuses its words (`labels`), its bar and ⌥Q, and its rule that the composer is the answer and never a plain prompt. |
| Open items | Stay for what the agent leaves at the end of a turn. `wait: false` puts an ask doc in the Open group. |
| Guided reading | No change. The ask doc follows its precedents: the text is stored when asked, the plugin decides each state. |
| nrev | Stays for code in nvim. The comment on a block uses the nrev Band look. |
| Docs viewer | An ask doc is a file, so it has a doc card and opens read-only in the viewer after it is answered. |

## Card or document: the rule for agents

For `internal/mcp/clubmate.md` and the system prompt (`askUserFormat` in `plugins/agents/finish.go`):

> One short question that stands alone: AskUserQuestion. Three or more questions, questions whose answers depend on each other, or a question the user cannot answer without context (what a change does, a diff, the precedents): write one Markdown file with the full context, put each question in an `ask` block right under the part it is about, put what you only want to say in a `remark` block, and call `agents_ask_doc`. Never ask questions one after another.

## Decisions of round 1 (the user, 30 Nov 2026)

1. **Direction.** B, and the doc is HTML with charts and diagrams: "Я думаю что это должен быть какой-то html а не только маркдаун. В идеале чтобы графики и схемы для объяснения прикладывал". Round 2 below.
2. **Skip.** "Skip the rest only", as drawn in round 1. No "You decide" on each question.
3. **Scope of the first build.** "Questions, remarks, comments". A new version of a doc that keeps the answers comes later.
4. **Mac place.** A page in place of the transcript, as Claude Design ruled (`design/features/ask-doc/rules.md`).
5. **Input.** Not ruled as such (#1486): the ruling says HTML. Round 2 below keeps a file and gives its format.

## Round 2: HTML

30 Nov 2026. Direction B stays. The parts of round 1 that do not change: the tool `agents_ask_doc {path, title?}`, `pending` and one turn for the answers, the status and Needs you, the page, the card, the bar, the footer, the log entries. This section replaces "a Markdown file with `ask` and `remark` fenced blocks".

### The format the agent writes

| | H1 · Markdown with more blocks | H2 · HTML file, cleaned by the plugin (recommended) | H3 · Free artifact |
|---|---|---|---|
| The agent writes | Markdown, fences `ask`, `remark`, `chart`, `mermaid` | One `.html` file: plain HTML for the text, `<cm-ask>`, `<cm-remark>`, `<cm-chart>`, `<pre class="mermaid">`, inline `<svg>` | Any HTML page with its own CSS and JS, and `<cm-ask>` placeholders |
| Agent script and CSS | None | None: the plugin refuses them | Yes |
| Charts | A `chart` fence that Clubmate draws | `<cm-chart>` with a data table that Clubmate draws, mermaid, inline SVG | Any library from the 4 CDNs |
| Who draws the questions | Clubmate | Clubmate | Clubmate, inside a page it does not control |
| Fits the ruling | No: "not only Markdown" | Yes | Yes |
| Cost against round 1 | +S | +M | +L, and the guarantee is weak (below) |

Recommended: **H2**. The file is HTML, so the agent has tables with spans, `<details>`, `<figure>`, inline SVG and data charts. Clubmate still owns each pixel that takes an answer.

```html
<title>PR #212 · Retry on 429</title>
<h2>What the PR does</h2>
<p>When GitHub answers 429, the sync client now waits and retries instead of failing.</p>
<pre class="mermaid" title="The flow #212 changes">
flowchart LR
  req[Request] --> r429{429?}
  r429 -- before --> fail[Sync fails]
  r429 -- after --> idem{GET or HEAD?}
</pre>
<cm-ask id="approve" header="Approve">
  <p>Approve #212?</p>
  <cm-option recommended label="Approve and merge">Squash-merge once these answers are in</cm-option>
  <cm-option label="Request changes">Send mira-o your comments and the cap</cm-option>
  <cm-option label="Close">Out of scope, as #180 was</cm-option>
</cm-ask>
<cm-remark>The author skipped the changelog. I can add the line after the merge.</cm-remark>
<h2>Release</h2>
<cm-chart type="bar" title="Syncs that failed on 429 · last 4 weeks" unit="syncs">
  <table>
    <tr><th></th><th>0.9</th><th>0.8 LTS</th></tr>
    <tr><th>W45</th><td>9</td><td>1</td></tr>
    <tr><th>W46</th><td>14</td><td>2</td></tr>
  </table>
  <figcaption>From the nightly sync logs.</figcaption>
</cm-chart>
<cm-ask id="backport" header="Backport" multi>…</cm-ask>
<cm-ask id="note" header="Release note" text>One sentence for the release notes, in your words.</cm-ask>
```

- `<cm-ask>`: `id`, `header` (a chip of up to 12 characters), the question as its text, 2–4 `<cm-option label recommended?>` with the description as text, `multi` for checkboxes, `text` for a free answer only. Other is always offered. The rules of round 1 stay.
- `<cm-remark>`: a note from the agent that asks nothing.
- `<cm-chart type="bar|line" title unit>`: the data is a `<table>` (the first row names the series, the first column names the categories; up to 4 series), with an optional `<figcaption>`. The table is the fallback and the text that find and the stored snapshot hold.
- **File, not tool arguments** (#1486): 50–150 lines of HTML with a chart are not readable as escaped JSON in a tool call. A file has a doc card, opens in nvim and can get a new version. The scope and the size limit are those of a doc (`docs/docs-viewer.md` § Scope).
- **One format.** The plugin takes `.html` only, so agents have one rule. Taking a round 1 `.md` too is possible (render it with `pkg/docrender`, then the same model; +S) and is an open decision.
- **Allowed HTML:** `h1`–`h4`, `p`, lists, `dl`, `table` (with `colspan` and `rowspan`), `pre` and `code` (highlighted from `class="language-…"`), `blockquote`, `details`, `figure`, `figcaption`, `hr`, `br`; inline `a`, `b`, `strong`, `i`, `em`, `code`, `kbd`, `mark`, `sub`, `sup`, `del`, `ins`, `span`; `img` of a local file in scope (inlined as `data:`, with the limits of a doc); the classes `num`, `muted`, `good`, `warn`, `bad`; the SVG subset below. Links follow the rule of a Markdown doc.
- **Refused, with a message that says what to fix:** `script`, `style`, `link`, `iframe`, `object`, `embed`, `form` and its controls, an `on…` attribute, a `style` attribute, a `javascript:` URL, an external image. A refusal, not a silent drop: the agent must know that a part of its doc is gone.

### Charts and diagrams

| Kind | The agent writes | Who draws it | Theme |
|---|---|---|---|
| Diagram | `<pre class="mermaid">` | The client, with the mermaid 11.17 that `ClubmateDocument` bundles. Markdown docs do this today on the Mac, the iPhone and the iPad. | The client themes it. |
| Chart | `<cm-chart>` with a data table | The plugin checks the table and sends it as data. The shared page script (`document.js`, one file for the Mac, the iPhone and the iPad) draws the SVG at the column's width, and again when the width changes. | The SVG uses the theme's CSS variables, so it follows dark and light. Round 2 of the design gives the series tokens. |
| Drawing | Inline `<svg>` | The agent. The plugin lets through `svg g path rect circle ellipse line polyline polygon text tspan title desc defs marker linearGradient stop` and local `use`; no `foreignObject`, no `script`, no `image`, no external `href`. | The rule for agents: `currentColor` and the tokens `--bg --text --muted --accent --border --success --warning --danger` (`docs/docs-viewer.md` § Artifacts) only. A hex colour is kept, but it can lose contrast in the other theme. |
| Image | `<img>` of a file in scope | The plugin inlines it. | None. |

- Clubmate draws the chart from data, not a JS library: one implementation for the three clients (about 200 lines for grouped bars and lines), and the stored snapshot holds the checked data. A fixed SVG that only scales is not enough: at 361 pt on the phone its text gets too small, so the designer ruled that a chart is drawn again for the width. The first build has grouped `bar` and `line`; a bad table is refused with a message.
- A chart library from a CDN is not possible in the app's own page (CSP `script-src 'self'`) and needs agent script. A bundled library (Chart.js, Plot) adds 200 KB or more, draws again on each client and theme change, and takes a config that is almost code. Mermaid's `xychart-beta` and `pie` work with no extra code, but have no legend and no grouped bars; they stay available as mermaid.
- Size, as the designer ruled: a figure stays at the reading width and is at most 360 px high. A diagram scales down while its text is 8 px or more; on the iPhone it is a fitted preview that a tap opens full screen. The enlarge view of today's mermaid diagram (`document.js`: fit, pan, pinch, − + Fit ✕) opens for each figure.
- The plugin cannot check a mermaid diagram (the parser is in the client). A diagram that fails shows its error and its source in the figure frame; the client reports the error and the plugin passes it to the agent with the answers.
- A question can name the figure it is about (`<cm-ask about="…">`, the id of the figure): the block then reads "↑ Figure 2". Whether this is a field or comes from the order of the blocks is an open decision.

### Who draws the question blocks, and how the answers get out

The rule: the agent's content must not be able to send an answer, change what an answer means, or send data out.

| Way | How | Can the agent's content send answers? | Can it mislead the user? | Data out | Cost |
|---|---|---|---|---|---|
| **1 · Cleaned HTML in the app's own page (recommended)** | The plugin parses the file against the allowlist. The result is the body of the `document` node of kind `ask` in the app's page (`clubmate-document://`). The template draws the question blocks, the remarks, the comment bands and the figure frames, and posts `answer` and `comment` on the `clubmate` handler that a Markdown doc has today. The footer is a native part of the page, as in round 1. | No. No agent script runs. Two locks: the allowlist, and the page's CSP `script-src 'self'`, which stops an inline script that the allowlist missed. | Only with its words and its pictures, as any agent text does. It has no CSS and no position rules, so it cannot cover, move or copy a question block. An SVG can draw a thing that looks like a question, but it is in a figure frame and takes no click. | None: `default-src 'none'`, `img-src data:`. | The lowest. It is the renderer of round 1 with a different parser. |
| 2 · Free artifact, a script in an isolated world | The page runs as an artifact. A client script in its own `WKContentWorld` draws each `<cm-ask>` in a closed shadow root and owns a message handler that only that world has. It takes only events with `isTrusted`. | Not directly. | Yes. The page and the script share one DOM. The page can move, hide, restyle or cover a block, put an option under the pointer, or change the context after the user has read it. No test can show that this is closed. | The artifact CSP holds (`connect-src 'none'`); links stay blocked. | +M to +L. The stored text is not what the user saw. A comment "on any block" has no stable block. |
| 3 · Free artifact, a native overlay | The client draws the questions as native views over the web view, at the place of each placeholder. | No. | The page controls where a placeholder is and what is around it. | As 2. | XL: native views that follow the scroll and zoom of a web view, three times. |
| 4 · Way 1 plus sandboxed figures | As 1. A `<cm-figure>` with script runs in an `<iframe sandbox="allow-scripts">` on its own `clubmate-artifact://` origin with the artifact CSP. | No, if the handler takes messages from the main frame only (`frameInfo.isMainFrame`; WebKit shows a page-world handler to subframes too) or moves to an isolated world. | Only in its own box. | The artifact CSP; a CDN script is code from the network. | +M on top of 1: the frame scheme, the height, the theme in the frame, a stored snapshot that is not what the user saw. |

Recommended: **way 1** for the first build. Way 4 is the path to a chart with the agent's own script, if `<cm-chart>`, mermaid and SVG are not enough; it is an open decision. Ways 2 and 3 are rejected: an artifact has no script message handler today for this reason (`docs/docs-viewer.md` § Artifacts).

### What counts as a block for a comment

The plugin gives each block an id in document order (`b1`, `b2`, …) when it cleans the file and stores the ids with the snapshot. An element with the agent's own `id` keeps it, so a new version can keep its comments.

| Takes a comment | Does not |
|---|---|
| `p`, a `li` (its own text), a body row of a `table`, `pre`, `blockquote`, a `dt` with its `dd`, a `details` | A heading, `hr`, a remark |
| A figure as a whole: a chart, a diagram, an SVG or an image, with its caption | One bar, one node, a text selection (later) |
| A question block: left for the build to settle, as in round 1 | |

In the prompt a comment on text quotes the first 60 characters of its block; a comment on a figure names its kind and title (`on the chart "Syncs that failed on 429 · last 4 weeks"`).

### Answers back, and what is stored

- One submit starts one turn, as in round 1: `[Clubmate] Answers to "PR #212 · Retry on 429" (ask-3): Approve → Approve and merge; Backoff cap → Other: "Cap at 30 s, but keep the jitter"; Backport → 0.9.4; Release note → you decide (skipped). Comments: on "time.Sleep(c.retry.Wait(res, try))": "…"; on the chart "Syncs that failed on 429 · last 4 weeks": "…".`
- The session log: `ask-doc` (id, title, path, the file as asked, the cleaned body with the block ids and the checked chart data, the questions), `ask-doc/picked` (each pick and comment as it is made), `ask-doc/closed`. The pending id is on the session record. A test restarts the plugin and checks a half-answered doc.
- The body has no script, so the read-only record draws the same page from the snapshot on each client.

### Cost against round 1

Round 1: L, 4 tasks. Round 2: **L, 5 tasks** (one more M task).

1. Plugin: the tool, the store, the status, the prompt, tests with a restart. As round 1.
2. New: the ask HTML in `pkg/docrender`: the parser (`golang.org/x/net/html`, a new direct dependency), the allowlist, the block ids, the `<cm-ask>` model, the `<cm-chart>` data check, the figure numbers, the SVG subset. Tests with hostile input (`script`, `on…`, `style`, `foreignObject`, a `javascript:` URL, an external image). It replaces the fenced-block parser of round 1 (S).
3. `ClubmateDocument`: question blocks, remark, comment bands, events (as round 1), plus the figure frame, the chart drawing, the enlarge view for each figure, the fit rule and the failed diagram.
4. Mac: the page, the footer, the transcript card, the bar, the keys. As round 1.
5. Companion: the page and the bar. As round 1.

### The rule for agents (replaces the round 1 wording)

> One short question that stands alone: AskUserQuestion. Three or more questions, questions whose answers depend on each other, or a question the user cannot answer without context: write one HTML file with the full context, put each question in a `<cm-ask>` right under the part it is about and what you only want to say in a `<cm-remark>`. Where a picture explains better than words, add a diagram (`<pre class="mermaid">`), a chart (`<cm-chart>` with a data table) or an inline SVG in the theme tokens. No script and no style. Then call `agents_ask_doc`. Never ask questions one after another.

### Open decisions for the user (round 2)

1. **Agent script in the doc.** None: Clubmate draws charts from data, plus mermaid and SVG (recommended) · sandboxed figures with script in the first build (way 4, +M) · a free artifact page (way 2, weak guarantee).
2. **Input.** HTML only (recommended) · HTML, and Markdown with the round 1 fences (+S).
3. **The tie "↑ Figure 2" on a question.** A field the agent sets (`about`) · from the order of the blocks · no tie label.
4. The designer's small points (series 3 and 4 hatched, the 8 px and 360 px thresholds, a click enlarges charts too): `design/features/ask-doc/rules.md` § Left open.

The design ruling of round 2: `design/features/ask-doc/rules.md` § Round 2.
