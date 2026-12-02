# Claude Design, round 1 reply (2 Dec 2026)

Chat https://claude.ai/chat/98a5377f-70ee-4cdd-9956-8e4741890cdf. Four boards on page Round 1: `R1-A-Footer`, `R1-B-Header`, `R1-B-iPad`, `R1-C-Menu`. Each direction: Mac 1280 Mate dark and iPhone dark in three states (the card with 1 of 2 answered, after the press, the doc arriving), PR #212, Backoff cap answered 30 s, Backport open. Built on the ruled fold (⌥Q, peek, bar). The designer did not render the boards.

## Recommendation
- **A · footer**: easiest to find, but the footer is the answer row; a third button reads like a third answer, one tab stop from Send. Not recommended.
- **B · header, next to Fold (recommended)**: it changes how the question is asked, not the answer, so it belongs with Fold. The header is the one part of the card shown in full, peek and bar on all three platforms. iPad board drawn for B.
- **C · ··· menu with a note**: the card stays clean and there is room for a note, but people do not press what they cannot see, and the nightly run learns from presses. Keep the menu as B's fallback at narrow widths.

## Words
- Action: "Ask in a doc"; tooltip "Claude asks these 2 again in a doc, with the diff and the numbers."
- Record: "Asked for a doc · Two decisions on PR #212 · 1 answer goes with it" (mirrors "Skipped · …").
- Waiting: "Claude is writing the doc · 0:18".
- Doc card: "Claude is asking in a doc". Answered mark in the doc: "from the card".

## Answers
1. Place: Mac, a quiet button in the header left of Fold ⌥Q; at 640 the glyph only, with the tooltip and the key; the folded bar carries it. iPhone: a round doc button left of the fold chevron, in full, peek and bar. iPad: a labelled capsule, ⌥D with a keyboard. Key ⌥D (same kind as ⌥Q; not ⇧⌘D, the usual Desktop/Duplicate key); ⌥D needs the same composer intercept as ⌥Q.
2. Partial answers: before the press the Mac tooltip and the phone's VoiceOver hint say "Your answer to Backoff cap goes with it"; after the press the record says "1 answer goes with it". In the doc the answer is the built folded block with a "from the card" mark and Change; it counts toward "1 of 2 answered"; the doc starts on question 2. Text typed in the composer (question 2's Other) goes along as an Other answer.
3. Note: no. One press; the plugin's instruction already asks for the diff, the numbers and the reasons; the doc has comments and a note. C shows what a note popover would cost.
4. Feedback line: say nothing. One press does not change the rule; "next time" promises what the nightly run may not keep. If visible at all, in the nightly run's report of what it changed.
5. After the press: the card turns into the record; its second line ("Claude is writing the doc · 0:18") runs until the doc tool call lands, then the doc card shows below. The session leaves "waiting for you" and Stop comes back. No confirm, no undo. No doc comes: the second line becomes "No doc came · Claude ended its turn without one" with Ask again and Answer here (the card comes back with 30 s still picked). Claude asks with a card again: the plugin sends it back once; a second time the card shows as usual, still with Ask in a doc.
6. Same behaviour everywhere: Mac header button with ⌥D, iPhone header glyph button, iPad labelled capsule with ⌥D.

## Handoff
- (c) Words: label, tooltip / VoiceOver hint, record, waiting, fallback, "from the card".
- (c) Tool result to the agent: "The user wants these questions as an ask doc. Answered: Backoff cap = 30 s. Call agents_ask_doc now with the same questions, the evidence (diff, numbers, reasons per option), and the answers pre-filled."
- (c) One extra line on the ask doc card: "1 answered · from the card".
- (b) A header action slot on the question card node: id, label, glyph, key, help; the bar and the native clients draw the same field.
- (b) A pending line on the record node: tone running, a start time for the timer.
- (a) ⌥D in the renderer, also while folded and while the composer has focus (same intercept as ⌥Q).
- (a) iPhone: the label collapses to a glyph when the header is narrow.
- (d) End the card on the press with the answers given so far and any Other text from the composer.
- (d) Pre-fill the doc's answered questions by question id.
- (d) Watch the turn: bounce a repeat card once; a turn with no doc turns into the fallback line.
- (d) Log each press for the nightly card-or-doc run: card id, question count, answered count, rule version.

Designer's caveat: the R4 boards show only the answered and dismissed records, so the waiting ask doc card was drawn from the answered record's style; check it against the built card.

## After the pick (text only)

1. Drop "Answer here" from the No doc came fallback; keep only Ask again (the plugin cannot reopen an ended card without new logic).
2. ↩ opens the doc only when the doc card has focus; otherwise it clashes with the composer's ↩.
3. iPhone at larger text sizes: drop the "2 of 2" text first when the header runs out of room; the dots and VoiceOver keep the count; the doc button never goes.
4. "from the card" becomes "changed" when the user changes that answer in the doc; remove the "⌥D asked for this doc" text from the status bar while the doc is written.
