# Tab model · round 1 · Fable review (8 Dec 2026)

Input: `../concept.md` (model and the 8 rulings of ask-1), `notes.md`, the four pages `round-1-tm1-{a,b,c}.html` and `round-1-tm2-6.html`, `design/features/workspace-container/rules.md`, `design/features/tab-keys/rules.md`. Each page was rendered with headless Chrome and read as pictures: TM1-2…TM1-6 at full board size (each 1280 frame at 1:1), TM1-1 A, B, C at 2x. Two findings were checked against the code on `main` (22ccef934); the place is named there. No code and no board was changed.

Counts: **P0 2 · P1 5 · P2 9**. Two of them (P0-1, P1-1) come from the concept text, not from the designer: the boards draw the text as it was given.

## 1. Findings

### P0 — breaks a user ruling or the model

**P0-1 · TM1-2 "The order a to g", TM1-6 "Where a thing goes", TM1-2 f4.** The order gives the result that the user rejected in ask-1 question 4.
- Case: the pad is in front and holds only an nvim. The tab under it has no session and no page (for example an empty tab, or a terminal only). The user clicks a session row or presses ⌃⌘J.
- By the order: a no, b no (the keys part holds an nvim), c no, d no (the tab has no reading part), e no, **f: a new part at the right of the nvim, on the pad**. This is option 2 of question 4 («Сессия открывается на pad рядом с nvim»). The user took option 1: the pad hides and the session shows in the tab.
- f4 draws only the case where the tab has a reading part, so the gap does not show.
- Fix (new step between d and e, on the two boards and in `concept.md` § 1): "X is a session or a page, the pad is in front and the pad has no reading part: X goes to the tab under the pad (its reading part that had the keys last, else its empty part, else a new part at the right of its part with the keys) and the pad hides. At 4 parts in that tab: refused." Other kinds keep steps e and f on the pad (a terminal below the pad's nvim is the use that question 8 names).
- Add one frame to TM1-2: pad in front with only an nvim, the tab under it empty, a click on a session row → the pad hides, the session is in the tab's part.

**P0-2 · TM1-5 f7 (the pad with one empty part).** The list in the empty pad part has "nvim · feat/login-lockout … ↩ Show" as the first Suggested row. The tab under this pad holds that nvim (its tile is in the chip; f8 shows it in the right part). Ruling 3: a thing is in a tab once, parts and pad together. So the list offers what the desk holds, and ↩ would hide the pad (step a), not fill the part.
- Fix: the list of an empty part leaves out each thing that the desk holds (the tab's parts and its pad), in the two layers. `rules.md` § Three ways, rule 1 ("An activity already in the tab is left out") becomes "already on the desk". Redraw f7 with a first row that is not on the desk (for example the not-started terminal).

### P1 — a user will misread it, or the build cannot follow it

**P1-1 · TM1-3 f1, f5, f10 and "Kind × key"; TM1-6 "Close and hide".** The note "nvim keeps running · ⌥⌘⌫ quits it" (and "terminal keeps running · ⌥⌘⌫ closes it") names a key that acts on a different thing at that moment.
- After ⌘W the keys are in the part next to the closed one (f1: "the session has the room and the keys"; code: `ContainerRules.closePart` ends with `take(next, near)`). ⌥⌘⌫ acts on the part with the keys (`ClubmateApp.closeSession` reads `store.container.active.keysPart?.activity`).
- So a user who reads the note and presses ⌥⌘⌫ closes the session "Review feat/login-lockout" (f1), not the nvim. A session with no turn in progress closes with no question.
- Fix: the note names no key that the user cannot use now. Text: "nvim keeps running · ⌘K Quit nvim" / "terminal keeps running · ⌘K Close Terminal". ⌥⌘⌫ stays in the part menu and can go into the × tooltip of an nvim part ("Close Part ⌘W · Quit nvim ⌥⌘⌫"), where the keys are still in that part. This changes the words of ruling 5, so it is question 2 below.

**P1-2 · TM1-1 A, B, C ("The pad in front · tab 1", "A session on a hidden pad needs you · tab 2"); TM1-5 f2, f4, f6; TM1-2 f5; TM1-6 chip strip.** The state dot goes to 45 % together with its tile. A "needs you" dot on a hidden pad is dull brown, not amber; the dot of the session under a pad in front is the same. Ruling 2 says the dot of a session on a hidden pad is seen. It is seen, but at the lowest strength in the case the user asked for (concept P6).
- Fix: 45 % applies to the tile's fill and glyph only. The state dot keeps full ink in each layer and in each theme. Say it in the TM1-1 notes and on TM1-6.

**P1-3 · TM1-5 "The pad" notes, TM1-6 "The pad in the tab chip", TM1-1 (state not drawn).** Two rules disagree about a tab that is not in front and whose pad was left in front.
- TM1-5 and TM1-6: "A click on the rest of that chip shows the tab with the pad hidden."
- `rules.md` § Scratch pad: "Each tab keeps its pad and whether it is shown: go to another tab and back, and its pad is there as you left it" (code: `ContainerRules.goToTab` hides the pad only for the tab in front).
- No frame shows the chip of such a tab, so the build does not know if its pocket is raised.
- Fix (my default; question 3 below): a click picks the layer: the chip body shows that tab's parts, the pocket shows that tab's pad. The tab keys (⌘1…⌘9, ⇧⌘[ ⇧⌘]) bring a tab back as it was left. The chip of each tab draws its own state: a tab not in front whose pad is in front has the raised pocket, dim part tiles and the pad part's title. Add this state to TM1-1 and one frame to TM1-5.

**P1-4 · TM1-5 f5 (a part header over the pocket).** The drop target is the pocket: 22 pt high and, with one tile, about 22 pt wide. The dashed chip that it replaces was a wide target with words. Three things are not said:
- the hit area during a header drag;
- if the pocket of a tab that is not in front takes the drop;
- what the chip takes while the pad is in front.
- Fix: during a part header drag the pocket of each tab that draws one is a target at least 44 pt wide and as high as the bar (the pocket can grow to show it). A drop on the pocket of a tab not in front moves the part to that tab's pad; that tab comes in front with its pad shown (`rules.md` § Move a part: "the tab or pad it went to is in front"). While the pad is in front the bar takes no drop of a pad part, as today (decision 14; a pad part goes to a tab with the menu). Draw the grown pocket in f5.

**P1-5 · TM1-1 "9 tabs · tabs not in front show tiles only".** The sample is light: one or two part tiles for each tab and few pockets. The worst case is not drawn and does not fit: 9 tabs, each with 4 part tiles (65 pt) and a pocket with 2 tiles and "+N" (about 50 pt), are about 1 230 pt with no title at all, and the bar at 1280 with the sidebar shown is about 980 pt (my estimate from the board's sizes). Before this round the worst case was about 730 pt and did fit.
- Fix: complete the give-way order (the designer's addition 1) after "tabs not in front lose their title": then the pocket of a tab not in front shows one tile (the thing that needs you first, else the first) and "+N"; then the part tiles of a tab not in front show at most 2 and "+N". The tab in front never gives way. Draw the worst case at 1280 and at 800.

### P2 — polish

1. **TM1-5 f7.** With an empty pad in front the chip title is "Empty", so a tab that holds a session and an nvim reads as an empty tab. Fix: when the pad's part with the keys is empty, the chip keeps the title of the tab's part with the keys.
2. **TM1-1, all variants: the empty-pad tile is a pencil.** A pencil next to a tab title reads as "rename" or "edit", and tabs have no names to type (`rules.md` § Tabs). Not checked: which glyph today's `GlyphTile(mark: .pad)` draws. If it is this pencil, the risk is there today too. Fix: a dashed tile with a pad glyph (a sheet), or a dashed tile with no glyph.
3. **TM1-1 B: 16 pt tiles.** The "+N that needs you takes the place of the second tile" rule is text only: draw it. Give the dot size on a 16 pt tile (7 pt covers too much of it). Draw one chip with the real model logos at 16 pt (#1704); the letters C, O, G hide the problem.
4. **TM1-1 B: the pocket in Mate dark.** I agree with the designer's own note: one step more edge contrast while the pad is hidden. Also "in front" in Mate dark is mostly an edge change; give it the fill step of the tab in front, as the Mate light frame has.
5. **Names.** TM1-5 f5 says "Drop to move to the pad". The tooltip, the part menu and the status lines say "scratch pad" (`rules.md` § Move a part; today's text is "Drop to move to the scratch pad"). Use one name: "Drop to move to the scratch pad". The tooltip on the pocket of a tab that is not in front must not say ⌘J (⌘J acts on the tab in front): "Scratch pad" only.
6. **More drift (the designer's three items are correct; these are added).** TM1-4 "At 4 parts" notes also say "⌥⌘D and ⌥⇧⌘D": ⌥⌘\ and ⌥⇧⌘\. TM1-6 keys has no row for ⇧⌥⌘T (a new part below; at 4 parts refused) and for ⌘N at 9 tabs with 4 parts (refused; concept § 2 row 13).
7. **TM1-3 "Kind × key", ⇧⌘W column; TM1-6 the same table.** "Its things run on" lacks the exception of decision 27: a session that never got a prompt and that no other desk holds is deleted.
8. **TM1-4.** In f1–f4 the split buttons look as they do on the other boards; only the inset shows them dim. In f4 the nvim sidebar says "main · in 1 tab", but no chip holds that nvim. Say on TM1-6 that the "in N tabs" mark counts a desk (parts or pad).
9. **TM1-2 f4, f5.** Only the result is drawn; the state before is in the caption. For the two frames where the layer changes, add a small "before" chip above the frame (the pad in front → hidden; hidden → in front).

## 2. TM1-1: A, B or C

**B, the pocket** (I agree with the designer), with P1-2, P1-4 and P2 items 2–4 fixed.
- The pad tiles are a control now (a click is ⌘J, a header drops there). B is the only variant that shows where that control starts and ends, and "raised = in front" is the grammar the tab in front already has.
- A is the literal reading of the ruling («после тонкого разделителя, как ещё один сплит») and keeps one tile size, but its dim pad tiles read as dim parts and "in front" is ink only. C is out: tiles and dots cover each other.

Because A is closer to the user's words, the choice goes to the user (question 1).

## 3. The designer's 7 questioned rules

| # | Rule | Answer |
|---|---|---|
| 1 | A page and a session are one kind | **Keep.** It is the user's ruling (ask-1 question 1), and it is no new surprise: today a page also replaces the session in the part with the keys. Two kinds would make more parts and reach the limit of 4 sooner. The session that leaves stays in "Needs you" |
| 2 | Step c, "had the keys last" | **Keep.** No other tie-break is better known to the user, and a drop is the way to choose. P0-1 adds a step but does not change c |
| 3 | Refused at 4 parts while the pad has room | **Keep.** The user chose "refuse" over "open on the pad" (ask-1 question 7) |
| 4 | The ⌘W note is for an nvim and a terminal, not for a session | **Keep the split, change the text** (P1-1). A session shows that it runs in the sidebar and by its dot; an nvim and a terminal do not. No "only the first few times": that needs a counter and a second behaviour |
| 5 | A click on the pocket of a tab not in front does two things | **Keep**, as part of P1-3: the body shows the parts, the pocket shows the pad, for each tab. One rule, one click |
| 6 | "Move to Scratch Pad" in the part menu | **Keep.** The ruling removes the label from the bar only. Use the same name in the drop label (P2 item 5) |
| 7 | One pad per tab | **Keep.** Decision 4 of `rules.md` (the user, 7 Dec 2026); only the WCF-6 board is old |

The designer's additions 1–6 (`notes.md`) are accepted, with P1-5 for addition 1 and P2 item 3 for addition 2.

## 4. Вопросы пользователю

1. **Как показать scratch pad в чипе таба.** Сейчас pad в чипе не виден. Дизайнер нарисовал три варианта.
   - **(рекомендую) «Кармашек».** Плитки pad меньше плиток частей (16 pt) и лежат в маленькой рамке справа от них. Рамка — одна кнопка: клик по ней = ⌘J, на неё же падает часть при перетаскивании. Когда pad открыт, рамка поднята, как активный таб.
   - «Черта». Тонкая черта, за ней плитки pad того же размера, что и плитки частей. Это ближе всего к вашим словам «как ещё один сплит». Но чип шире, не видно, где кнопка, и открытый pad отличается только яркостью.
   - «Слой». Плитки pad лежат поверх угла последней плитки. Плитки и точки состояния закрывают друг друга.

2. **Подсказка после ⌘W на части с nvim.** Вы выбрали текст «nvim keeps running · ⌥⌘⌫ quits it». Но после ⌘W курсор уже в соседней части. Поэтому ⌥⌘⌫ закроет сессию в этой части, а не nvim.
   - **(рекомендую)** Текст «nvim keeps running · ⌘K Quit nvim». Клавиша ⌥⌘⌫ остаётся в меню части и в подсказке кнопки ×, то есть там, где курсор ещё в nvim.
   - Только «nvim keeps running», без подсказки, как завершить.
   - Оставить текст как есть, и 4 секунды после ⌘W клавиша ⌥⌘⌫ завершает скрытый nvim, а не соседнюю часть.

3. **Клик по табу, который не впереди, если его scratch pad остался открытым.** Сейчас таб возвращается таким, каким вы его оставили: с открытым pad.
   - **(рекомендую)** Клик выбирает слой. Клик по чипу таба показывает части этого таба. Клик по кармашку pad показывает pad этого таба. Клавиши ⌘1…⌘9 и ⇧⌘[ ⇧⌘] возвращают таб таким, каким вы его оставили.
   - Оставить как есть: клик по чипу тоже возвращает таб с открытым pad. Клик по кармашку всегда открывает pad.

## 5. What the final set must change

1. **Order a–g (TM1-2, TM1-6):** add the step of P0-1; add the frame "pad in front with only an nvim, empty tab under it".
2. **TM1-5 f7:** no row for a thing that the desk holds; the chip title is not "Empty" (P0-2, P2 item 1).
3. **⌘W note (TM1-3 f1, f5, f10, the two tables):** the text that the user picks in question 2; no ⌥⌘⌫ in a note that shows after the keys moved.
4. **State dots:** full ink on a 45 % tile, in each frame that has a dim tile (P1-2).
5. **TM1-1:** only the picked variant (question 1). Add the states: a tab not in front with its pad in front; "+N" with a thing that needs you; the worst case of 9 full tabs with the give-way order (P1-3, P1-5, P2 item 3); real model logos at the pad tile size.
6. **TM1-5 f5:** the grown drop target; the pocket of a tab not in front as a target; the label "Drop to move to the scratch pad" (P1-4, P2 item 5).
7. **TM1-5 and TM1-6 text:** the chip-click rule as the user picks it in question 3; the tooltip of a pocket on a tab not in front has no ⌘J.
8. **Pocket in Mate dark:** one step more edge contrast when hidden; the fill of the tab in front when raised (P2 item 4). The empty-pad glyph is not a pencil (P2 item 2).
9. **Keys and tables:** ⌥⌘\ ⌥⇧⌘\ on TM1-6 and in the TM1-4 notes; ⌘1…⌘9 for tabs; ⌥O in the reading row; rows for ⇧⌥⌘T and for ⌘N at 9 tabs with 4 parts; the decision 27 exception in the ⇧⌘W column (the designer's drift list and P2 items 6, 7).
10. **TM1-4:** dim split buttons in the full frames; a correct "in 1 tab" sample; the mark counts a desk (P2 item 8).
11. **TM1-2 f4, f5:** a "before" chip above the frame (P2 item 9).

For the orchestrator, not for the designer: `concept.md` § 1 (order a–g) and § 5 (the note text) need the same two changes, and `rules.md` § Scratch pad needs the chip-click rule after question 3.
