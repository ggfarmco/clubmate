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

The agents plugin owns a new kind of question: one document with the questions in it.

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

## Open decisions for the user

1. **Submit rule.** Blocked until each question has an answer (the podcast) · the same plus "You decide" on each question, which counts as an answer · one key "Accept all recommended" for the rest.
2. **Mac place.** Ruled by Claude Design on 30 Nov 2026: a page in place of the transcript (`design/features/ask-doc/rules.md`). Rejected: a pane beside the transcript, one long card in the transcript. The user confirms.
3. **Input.** A Markdown file with `ask` and `remark` blocks (recommended) · tool arguments (`blocks: [...]`) with no file.
4. **Scope of the first build.** Questions and remarks only · plus comments on a block · plus round 2 (a new version keeps the answers).
