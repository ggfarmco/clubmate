# Question card as doc — rules (decided 2 Dec 2026)

Direction **B · Header**, picked by the user (the designer's recommendation) in Claude Design round 1, canvas "Clubmate · question card as doc" (https://claude.ai/artifact/KGDG9cnfUdAUVFNvPXDsB4, page Round 1; chat https://claude.ai/chat/98a5377f-70ee-4cdd-9956-8e4741890cdf). Boards: `R1-B-Header.dc.html` (Mac 1280 Mate dark + iPhone dark), `R1-B-iPad.dc.html`, a PNG next to each, both in `boards.html` (built from `boards.json`). Rejected A · Footer and C · ··· menu with a note: `rounds/`. Brief, real shots of today, the round page and the designer's full reply: `design/question-card-as-doc-brief/`. Backlog: #1549.

The user's answers (2 Dec 2026), as written: "B · Header (Recommended)"; on no note, no "next time" line, no confirm or undo and the "No doc came" fallback: "Accept all (Recommended)"; on the words: "OK, finalize (Recommended)".

The feature: an agent asks with a question card (AskUserQuestion, 1–4 questions). The user thinks a doc is better. One press moves the whole card to one ask doc: the plugin ends the card and tells the agent to ask the same questions again with `agents_ask_doc`, with the evidence. The fold of the card (⌥Q, peek, bar) is the ruled `design/features/question-card-fold/` design; this design is drawn on it.

## Ruling

| Point | Ruling |
|---|---|
| Place | In the card **header**, left of Fold ⌥Q. It changes how the question is asked, not the answer, so it sits with Fold and not in the footer (the answer row). The header shows in full, peek and bar on all three platforms, on any question. |
| Available | At once, with no answers given (user's hard rule). Never disabled while the card waits. |
| Mac | A quiet button "Ask in a doc" with a doc glyph and the key hint ⌥D. At 640 the glyph only, with the tooltip and the key. The folded bar carries it. Status bar hint: "⌥D ask in a doc". |
| iPhone | A round doc glyph button left of the fold chevron, in full, peek and bar. Never behind a page. |
| iPad | A labelled capsule "Ask in a doc", ⌥D with a hardware keyboard. |
| Key | ⌥D (same kind as ⌥Q; does not touch ⌘↩ send or ⎋ stop). It works while the card is folded and while the composer has focus (the same intercept as ⌥Q, so it does not type ∂). Not ⇧⌘D (Desktop / Duplicate on the Mac). ⌥D is already Go deeper of a guide step (`docs/shortcuts.md` § guide steps); the step controls hide while a question is open, so ⌥D goes to the card only while a card waits and to Go deeper otherwise. `docs/shortcuts.md` gets the card's ⌥D with the build and says so. |
| Tooltip | "Claude asks these 2 again in a doc, with the diff and the numbers." With an answer given, a second line: "Your answer to Backoff cap goes with it · ⌥D". The phone's VoiceOver hint says the same. |
| Partial answers | The answers given so far go with the press, and text typed in the composer (the current question's Other) goes as an Other answer. In the doc each such answer is the built folded answered block with the mark "from the card" and Change; it counts toward "1 of 2 answered"; the doc opens on the first open question. |
| Note | None. One press; the plugin's instruction already asks for the diff, the numbers and the reasons per option; the doc has comments and a note for the user who wants more. |
| Feedback line | None on the card. One press does not change the rule; a "next time" line promises what the nightly run may not keep. If it is shown at all, it is in the nightly run's report of what it changed. |
| Confirm / undo | None. The worst case is a doc in place of a card, and the answers are kept. |
| After the press | The card turns into a record, like today's "Skipped · …": **"Asked for a doc · Two decisions on PR #212 · 1 answer goes with it"**. Its second line, **"Claude is writing the doc · 0:18"** (a running timer), stays until the agent's `agents_ask_doc` call lands, then goes away, and the ask doc card ("Claude is asking in a doc") shows below with one extra line "1 answered · from the card". The session leaves "waiting for you" and Stop comes back. |
| No doc comes | The agent ends its turn without a doc: the second line becomes **"No doc came · Claude ended its turn without one"** with **Ask again** and **Answer here** (the card comes back with the given answers still picked), as the user accepted in round 1. The designer's later advice to drop Answer here is not taken (ruled 2 Dec 2026, § Open). |
| A card again | The agent asks with a card again: the plugin sends it back once. A second time the card shows as usual, still with Ask in a doc. |

## The designer's last changes (after the pick, 2 Dec 2026)

Sent as text after the user's pick; no new boards. The build follows changes 2 to 4; the boards still show the older state. Change 1 is ruled: Answer here stays.

1. Drop "Answer here" from the "No doc came" fallback and keep only Ask again: once the card has ended, the plugin cannot reopen that question, so bringing the card back needs new plugin logic. Not taken: ruled on 2 Dec 2026, Answer here stays (§ Open).
2. ↩ opens the doc only when the doc card has focus; otherwise it clashes with the composer's ↩.
3. iPhone at larger text sizes: when the header runs out of room, drop the "2 of 2" text first. The dots and VoiceOver still give the count; the doc button never goes.
4. The "from the card" mark becomes "changed" when the user changes that answer in the doc. Remove the "⌥D asked for this doc" text from the Mac status bar while the doc is written.

## What the plugin sends and decides

The plugin decides each word and state and sends them as fields; the Mac, the iPhone and the iPad only draw them (CLAUDE.md: one behaviour on all clients).

| Tag | Part |
|---|---|
| (c) plugin content | The label, the tooltip / VoiceOver hint, the record, the waiting line, the fallback line, "from the card" / "changed", the ask doc card's "1 answered · from the card" line. |
| (c) plugin content | The steer to the agent: "The user wants these questions as an ask doc. Answered: Backoff cap = 30 s. Call agents_ask_doc now with the same questions, the evidence (diff, numbers, reasons per option), and the answers pre-filled." (`askChainWarning`-style block in `plugins/agents/askdoc.go`, #1549.) |
| (b) new SDUI prop | A header action slot on the question card node: id, label, glyph, key, help. The bar and the native clients draw the same field. A store-build phone does not show it (`docs/remote.md` § Compatibility). |
| (b) new SDUI prop | A pending line on the record node: tone running, a start time for the timer. |
| (a) renderer | ⌥D in the Mac renderer and as an iPad hardware key command, also while folded and while the composer has focus. iPhone: the label collapses to a glyph when the header is narrow. |
| (d) plugin logic | End the card on the press (decline) with the answers given so far and any Other text from the composer. Pre-fill the doc's answered questions by question id. Watch the turn: bounce a repeat card once; a turn with no doc turns into the fallback line. Store each press for the nightly card-or-doc run (session, workspace, card id, question count, answered count, rule version, and the fields #1549 lists). |

## Open

- **Answer here** in the "No doc came" fallback: ruled on 2 Dec 2026. The user's answer, as written: "Answer here → Keep it". The fallback has Ask again and Answer here. The plugin shows the stored card again as a new local card with the given answers picked; its Send goes to the agent as one prompt (`docs/agents.md` § Question card as a doc).
- ⌥D is also the guide step's "Go deeper". Step controls hide while a question is open, so ⌥D goes to the card only while a card waits, and to Go deeper only while no question is open; `docs/shortcuts.md` says so next to both rows.
- The ask doc card while it waits ("Claude is asking in a doc" before an answer) is drawn from the answered record's style, as the ask doc boards show only the answered and dismissed records. Check it against the built card (427966aee) when building; the built card wins.
- The boards draw the fold (peek, bar, ⌥Q, the composer as Other) as ruled on 19 Nov; it is not built yet. Where the fold is not built, the action sits in today's card header.

## Not done here

- No product code: the build is #1549.
- Design language: the header action slot is a new pattern; adding it to the language boards and `.claude/skills/clubmate-ui/references/design-language.md` / `companion.md` is a separate step (design/README.md step 6).
- The designer did not render the boards; the boards were checked only in a headless Chrome render (`R1-B-*.png`).
