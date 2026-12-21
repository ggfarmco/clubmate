Designer's reply, round 7 (the Factory as built + Codex's design review), summary. Chat 17f62415-6a02-3abf-85ca-72f4381a7730, canvas page "r7 · the look" (boards r7-V, r7-A, r7-B, r7-C). Inputs: build/factory-shots/ (15 Mac shots, codex-review.md, codex-r2/*.png, the Codex profile mockup).

## Verdicts on Codex's changes
- C1 hierarchy: take, with a change. Title one step up (17 pt, not a poster heading); the key line stays the one legend in the pane header (r5: four keys and ⌘/). "Only the actions that apply" also removes Switch it on from a live board.
- C2 decisions easy to find: take. Already the r5 ruling (time chip first, oldest first) and r6's one list. Adds separate glyphs for a question and an approval, both amber.
- C3 width for active columns: take. An empty Backlog becomes a rail; automation shows once, with its limit.
- C4 gate split: take, with a change. Thread before the actions; Approve names the card ("Approve #4"). The user's own open question shows "open, no answer yet" (under r5 an open question stops the timer).
- C5 readable details: take. Posts wrap, a skipped step is a dashed ring (not a check), the profile has two columns. The route becomes a new SDUI node.
- R1 Blocked opens as a column: take (its cards are decisions you owe). Waiting for merge and Done stay rails.
- R2 three-line sidebar rows: change. Two lines: the title, then the time chip and the board; role and state go into the glyph. Three lines push Boards off the sidebar at six cards.
- R3 card width: take (see below).
- R4 template steps and clock: change. The route uses the board's own step names ("Requester", not "Merge · Requester"), each gate marked under its step. Keep r5's countdown chip "59 min → Fable (model)"; the clock "at 00:00" only on the card and the gate.
- R5 phone gate order: take, with a change. Actions pinned at the bottom of the screen; the queue last as "Next at this gate".
- R6 nested choices, agent beside its role: take both. "Won't do" is plain text: red means only failed or blocked.
- Profile mockup: take, with a change. Instructions left, settings right, plus "0 of 1 card". Its buttons print E, N, R, Esc: those move to the legend. Empty sections all read "none yet"; code in instructions is plain mono, not accent green.

## R3: card width beside the session chat
40% of the width after the sidebar, 320–540 pt. At 320 the card cuts what it is for: the reason a card came back (shot 13), the gate summary, the posts. The session needs no more than about 80 mono characters. Window 1280 pt: card 410, session 614 (about 79 characters); 1440 pt: card 474, session 710. Below an 800 pt main area the card stays 320; dragging the divider overrides it for that window.

## Directions
- A · Same rooms, clearer: today's screens with all the verdicts applied.
- B · Decisions first: Needs you is a strip above the board's columns; a gate page shows one decision at a time; Needs you shows the picked item's decision beside the list; the morning is Needs you after you come back. Breaks the r5 ruled Needs you column (marked on the board). Old phone: the strip falls back to a section of rows.
- C · The route is the spine: the board drawn as lanes in route order; Team and the steps, gates and moves of How this board works merge into one "Route & team" page. Breaks the r5 Needs you column (marked).
- No direction needs a new key. The only new SDUI node is the route; on a store-build phone it falls back to one row per step (drawn on A's board).

## Problems in today's build the review missed
- Raw prompt on screen: the card's session shows the factory prompt as is, with ids, factory_verdict and factory_step_done JSON, and UTC times next to local ones. All three directions fold it into a "Factory brief" with local times and no ids.
- Fable is not deciding #4: its session says "Model fable is not available", so the default model makes the decision the gate attributes to Fable. It also started while the user's 23:00 question was open.
- Keys printed on buttons: "Add as a card as it is ⌘↩", "Fill ⌘↩", "Make ⌘↩".
- Raw model id: the fill form shows "model:claude/opus" instead of "Opus (model)".
- Two names for one state: the same two cards are "Blocked" on the board and "Broken" in the sidebar and the morning list.

## Pick
A: it fixes all of the above without undoing an r5 or r6 ruling, and it is a pass over screens that exist. To rule: whether A also takes C's "Route & team" page.
