# Ask doc against agterm's annotate-document

30 Nov 2026. The user: "А пусть фейбл сравнит и подумает что мы можем лучше сделать". Analysis only: no product code, no designer round. Backlog #1498 (this result), #1485 (the build).

**Read:** agterm PR 1152 at its head `a7f04e2` (merged 30 Nov 2026): `cookbook/annotate-document/SKILL.md`, `README.md`, `scripts/webrev.py`, `assets/page.html`, the plan `docs/plans/completed/20261130-annotate-document-notes.md`; the text of the share page (https://share.umputun.dev/TXSCl8nSTT_xFLV4425Lfw/); Radio-T 1040, 00:53–01:03. Ours: `design/features/ask-doc/rules.md`, `concept.md` in this folder, `docs/agents.md` (§ Open items, § Needs you, § Asides, § Quiz questions), `design/features/nrev-comments/rules.md`, `docs/docs-viewer.md`. The agterm recipe was read, not run.

## 1. Side by side

| | agterm annotate-document (webrev) | Clubmate ask doc (as designed) |
|---|---|---|
| Authoring | The doc stays as it is (`plan.md`, or a context doc the agent writes). The cards are a separate JSON file, `--notes FILE`; each card is pinned to `"N"`, `"N-M"` or the whole file. | The agent writes one HTML file for this ask. `<cm-ask>`, `<cm-remark>` are inline, under the part they are about. `agents_ask_doc {path}`. |
| Doc format | Markdown (raw HTML off) or plain text. Highlighted code. No diagrams, no charts. | HTML against an allowlist: text, tables, `<details>`, code, charts from data, mermaid, inline SVG, local images. |
| Card kinds | question (red, must be answered) · remark (blue) · change (green: what the agent edited after the last review). | question (amber) · remark (outlined, grey). No change kind. |
| Question | Any number of options, a description each, at most one `recommended` (a tag, nothing preselected). `multi` for checkboxes. No options: a free answer. | 2–4 options, a description each, a header chip, `recommended` (a tag, nothing preselected), `multi`, `text` only. Other is always the last row. |
| Answer model | Single: a pick or the user's own text; one replaces the other. Multi: picks and a text together, "none of these" (the page adds it), "select all". | A pick or Other. Multi: answered with one tick. Skip the rest fills the open questions with "Claude decides". No "none of these", no text next to a pick. |
| The user's comments | A note on any block or code line and a note on the whole file. Edit and delete. Each goes back with its source line range. | A comment on a paragraph, list item, table row, code block or figure. Not on a remark; on a question block: not settled. No note on the whole doc. Goes back with the first 60 characters of the block. |
| Replies to the agent | A remark and a change take an optional reply. | None: a remark has no controls. |
| Navigation, keys | `j`/`k` blocks, `a` or Enter annotates, `f` file note, `t` headings with fuzzy search, `m` notes, `n`/`p` next and previous note, `i` Inbox (each card, open questions first, search), `u` next open question. | `j`/`k` blocks, `↑`/`↓` questions, `1`–`4` pick, `o` Other, `c` comment, `N` next unanswered; the outline "In this doc" (each question with its state, the note, the comments); the footer's "Next: 4 Backport". No search. |
| Submit rule | Refused while a question is open: the button shows "N unanswered", the first open one gets the focus. `⌘↵` needs a second press when notes exist, because `⌘↵` also saves a note. | Send answers is dimmed until each question has an answer. Comments never block. Nothing says what `⌘↩` does while it is dimmed. |
| Cancel | `Esc`, `Q` or Cancel: exit 2, "stop, change nothing"; a second press when notes would be lost. | None. The composer is the focused question's Other, so the user has no way to say "stop, wrong direction" but to stop the session. |
| Back to the agent | One JSON object: `{path, notes: [{lines, text}], replies: [{id, lines, picks, text, none?}]}`. Ids are `A1…` in file order. | One prompt that starts one turn: `Answers to "‹title›" (ask-3): Approve → …; Comments: on "…": "…"`. Ids come from the agent (`id="approve"`). |
| How the agent waits | A foreground Bash call, at most 600 s; then Claude Code moves it to the background. A backup file and `result <page-id>` recover a lost call (20 lines of the skill). | The tool returns `pending` at once and the turn ends. No limit, nothing to recover. |
| Figures | None. Markdown images load from the network. | Chart, diagram, drawing, image; a frame with "Figure n", Enlarge, a comment on a figure, "↑ Figure 2" on a question. No network. |
| Where it lives | A floating panel over one agterm session, one per session. The session blinks "blocked". One Mac. | A page in the Agents main pane, a card and a bar in the transcript, a pushed page on the iPhone, the detail column on the iPad. A row in Needs you. |
| Many sessions | The user goes to each blinking session. | Needs you, oldest first; a child's ask goes to its parent; AFK and night sessions get `declined`. |
| State | In the page. `⌘W`, a theme change or a move to the other Mac drops the unsent notes and answers. The outcome is kept by agterm for the last 32 pages of one run. | In the session log: each pick and comment as it is made; the pending id on the session record. Survives a plugin and a core restart. |
| Round 2 | A new page. The agent edits the doc and pins change cards; the user's old answers are not on it. | Later: a new version with the same `id`s keeps the answers. |
| Rule for agents | The page when the user cannot answer from the question alone; else the chat or the question dialog. A layout rule: heading, 2–4 lines of context, the card, then the details. | The doc for 3 or more questions, dependent answers, or a question that needs context. No layout rule. |

## 2. What they do better

| # | Their thing | Take it? | Cost |
|---|---|---|---|
| 1 | **Cards on an existing doc** (a plan, a spec), pinned to lines; the user's notes come back as `plan.md:12-15`. Ours needs a copy of the plan in HTML, and the comments are on the copy. | Yes, as a second input after the first build: `agents_ask_doc {path: "plan.md", cards: "cards.json"}`, the same model, the same page. It is the useful part of the rejected direction C without its XL cost: the store, Needs you and the page stay in the agents plugin, and the snapshot is taken when asked, so no anchor has to survive an edit. `pkg/docrender` does not send source lines today (goldmark has them). | M |
| 2 | **Reply to a remark.** Their remark is "a doubt or a reason", a soft question that does not block. | Yes, first build: a remark takes a comment, as a paragraph does. | S |
| 3 | **Change card.** | Not as a card in the first build. It belongs to round 2, and Clubmate can do it better (§ 3.4). The first build only prepares the ids. | S now |
| 4 | **"None of these"** on a multi-choice. | Yes: an empty set is a real answer, not a skip. The plugin adds the row; the agent never lists it. | S |
| 5 | **A text next to the picks** ("these two, but the third needs its own PR"). | Yes: it settles "a comment on a question block" from § Left open. A comment on a question is a note on its answer and goes back with that answer. | S |
| 6 | **A note on the whole file** ("split this into two PRs"). | Yes: when no question is open, the composer is the note for the whole doc, as it is the note of an open items answer today. | S |
| 7 | **Cancel.** | Yes: "Dismiss…" in the ··· menu closes the doc as cancelled and sends the typed reason as the prompt. | S |
| 8 | **A refused submit says why.** | Yes: `⌘↩` with open questions moves to the first one and shows "2 left". `⌘↩` in an open comment field saves the comment and never sends (their second-press guard exists for this slip). | S |
| 9 | **The layout rule:** short context, the question, then the details. | Yes, in the rule for agents (§ 3.6). On a phone the first question must be on the first screen, not after 50 lines. | S |
| 10 | Inbox with search, `u`. | No: the outline, `N` and "Next:" do this. A doc of 5–8 questions needs no search. | – |
| 11 | Select all. | No: we have 2–4 options. | – |
| 12 | A draft reviewed before it is posted (commit message, PR body), with line notes. | Not as line notes. Later: a `text` question with a start value, which the user edits in place. | S later |

## 3. Where we can do better than both

### 3.1 Many agents, Needs you

- **Already ours:** no blocked tool call, the Needs you row "Asks: 5 questions · PR #212", a child's ask goes to its parent, the answers survive a restart. agterm has a blinking session and a 600 s call.
- **Send and next.** After Send answers the page offers the next thing that waits: "Next: ‹session› · 3 questions". The plugin sends `next` from the Needs you order. This is the "frog on lily pads" complaint from the podcast; neither tool answers it. S–M.
- **A doc that does not wait.** `wait: false` (in the concept) must have `recommended` on each question; the agent goes on with those picks and the row is in Open, not in Needs you. The user answers when he gets to it; an answer that differs starts a turn. S on top of `wait: false`.
- **No chain of cards.** The rule in agterm is only words in a skill. The plugin can count: a second question card in one turn or in two turns in a row gets a steering line, "put the rest in one ask doc". S.

### 3.2 The phone

- agterm has no phone. Ours is designed; the gain is in two rules for the build.
- **Start on the phone, finish on the Mac.** Each pick and comment is stored when made (planned). Add the test: two clients on one doc see each other's picks.
- **Question first.** The agent's layout rule (§ 3.6) puts the first question on the first screen and the evidence in `<details>`.

### 3.3 Review of a PR or a plan

- **Real excerpts.** In both tools the agent types the code it shows. `<cm-code src="sync/client.go" lines="40-62">`: the plugin reads the lines from git, as the quiz does (`plugins/agents/quiz.go`), stores them, shows `path:40` in the header and opens the file in nvim. The user decides on the real code. M. Later `<cm-diff>` the same way.
- **Ask back before you answer.** In agterm a note with `??` goes to the agent only after the submit, with all picks already sent. Clubmate has asides, and an aside can be anchored to an option of a pending question today. "Ask Claude about this" on a question or a block opens an aside; the doc stays open and unanswered. M.
- **A plan or a spec:** § 2 item 1.
- Code line comments stay in nrev. A link "Open the review in Code" on a diff block is enough for the first build.

### 3.4 Round 2 that keeps the answers

agterm: a new page, new ids, the old answers are gone, and the user trusts the agent's change cards. Ours (the later build):

- The same request with a new file. A question whose text and options did not change stays folded with its answer. A changed question opens again and shows "you said: …" (the nrev "code changed" pattern).
- **The plugin marks what changed**, from the two stored snapshots: a mark on each changed block and "3 blocks changed" in the outline. The agent cannot leave out a change.
- **A thread, not a card.** The user's comment from round 1 stays under its block; the agent's reply is under it ("↳ Claude · changed to…", "↳ Claude · not done, because…"), the nrev reply look. A `<cm-change>` on its own is only for a thing that has no block left (a deleted section).
- What the first build needs for this: `id` required on each `<cm-ask>`, an id on each comment, and both in the answer prompt (§ 4 item 6).

### 3.5 Figures

Ours are ahead: agterm has none. Small later steps: `about` on an option (the option points at its figure), two screenshots side by side for a UI review. No change to the first build.

### 3.6 Card or document: the rule

> Can the user answer from the question text alone, on a phone, without the transcript? Then AskUserQuestion (up to 4 questions). If not, or the answers depend on each other, or there are more than 4: one ask doc. For each decision: a heading, 2–4 lines that say what is asked and why, the `<cm-ask>`, then the evidence in `<details>`. List your pick first, mark it `recommended`, give the reason in its description. At most 8 questions. What needs no decision is a `<cm-remark>`. Never ask questions one after another.

- The test is the reader, not the count: three short questions are still a card.
- The plugin holds the rule too: it refuses a doc with more than 8 questions or with a question that has no text before it, returns `warnings` with `pending` (one question and no context: "use AskUserQuestion"), and steers after a chain of cards (§ 3.1).

## 4. Recommended changes to the first build (#1485)

| # | Change | Where | Cost |
|---|---|---|---|
| 1 | A remark takes a comment (a reply) | rules (c), the block list in the concept | S |
| 2 | "None of these" on a multi-choice | plugin, question block | S |
| 3 | A comment on a question is a note on its answer | settles § Left open | S |
| 4 | The composer is the doc's note when no question is open; "Dismiss…" with a reason in ··· | plugin, footer | S |
| 5 | `⌘↩` with open questions goes to the first and shows the count; `⌘↩` in a comment field only saves | keys | S |
| 6 | The answer prompt: one line per answer and per comment, each with its id (`approve:`, `c2 on b14 "…":`); `id` required on `<cm-ask>` | plugin | S |
| 7 | The rule for agents of § 3.6, the tool's `warnings`, the steering after a chain of cards | `internal/mcp/clubmate.md`, `askUserFormat`, plugin | S |
| 8 | `<cm-code src lines>`: excerpts read from git | plugin, `pkg/docrender` | M |
| 9 | "Ask Claude about this": an aside from a question or a block | plugin, page | M |
| 10 | Send and next | plugin field, footer | S–M |

Items 1–7 together are about one S–M task spread over tasks 1–4 of the split; none needs a designer round (1, 3 and 4 use the comment band; 2 is one more option row). Items 8–10 are one M each and can be the build after.

Later, not in the first build: cards on an existing `.md` (M), round 2 as § 3.4 (L), `<cm-diff>` (M), a `text` question with a start value (S), `about` on an option (S).

## Decisions

Ruled by the user on 1 Dec 2026: "Extras → Items 1–10; Round 2 → Ids now, round 2 next (Recommended)".

- **Extras:** all ten changes of § 4 go into the first build (#1485): items 1–7 (about S–M) and items 8–10 (`<cm-code src lines>`, "Ask Claude about this", Send and next; one M each).
- **The agent's follow-up:** the first build keeps the ids only (§ 4 item 6); round 2 as § 3.4 is the next build.

- **Review of an existing plan or spec** (cards pinned to its lines, § 2 item 1): after the first build, as its own M build. The user: "Plan review → After the first build (Recommended)".
- **"Ask Claude about this" (§ 4 item 9) uses the existing asides** (`docs/agents.md` § Asides: a read-only fork anchored to an option or a passage, Send back as answer or draft). The user: "У нас сайд сессии уже есть кстати можно их использовать". The ask doc adds anchors to a question block, an option and any block of the doc; Send back prefills the question's answer or the block's comment.
- The user: "Ну и дизайнера спрашивай совета тоже": the ten changes go to Claude Design for a round before the build.
