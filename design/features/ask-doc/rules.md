# Ask doc — rules (Claude Design rounds 1 to 4, 30 Nov and 1 Dec 2026)

Ruling by Claude Design in four rounds, canvas "Clubmate · Ask doc" (pages Round 1 to Round 4). The user ruled on 30 Nov 2026 after round 1: this design, the doc as HTML with charts and diagrams, Skip the rest only, and a first build with questions, remarks and comments. Round 2 adds the figures (§ Round 2). Round 3 draws the iPad again on today's two-column layout and replaces `R1-iPad` and `R2-iPad` (§ Round 3: today's iPad); on the iPad it wins over rounds 1 and 2. Round 4 (1 Dec 2026) draws the ten changes that the user put into the first build, with "Ask Claude about this" as today's aside (§ Round 4: the ten changes and Ask aside); where it differs from rounds 1 to 3, round 4 wins. Concept and brief: `design/ask-doc-brief/`. No product code exists yet.

An ask doc is one HTML document that an agent writes at a decision point: the full context, charts and diagrams that explain, a question block under the part it is about, remarks that ask nothing, a comment from the user on any block, and one submit. The agent's file has no script and no CSS of its own; Clubmate draws each part.

Boards (a PNG next to each `.dc.html`; all on one page in `boards.html`, built from `boards.json`). Every board shows the same state of the example, the review of PR #212: 3 of 5 answered, 2 comments, question 4 next.

| Board | Shows |
|---|---|
| `R1-Where-Mac` | (a) the three places at 1280 Mate dark: A page, B pane, C long card |
| `R1-Mac-1280-Mate` | A at 1280 Mate dark: the top and the end of the page, then each part at 1:1: (b) question block states, (c) remark, (d) comment, (e) footer |
| `R1-Transcript-1280` | (f) (h) the transcript while the doc waits, after the answers, and the read-only doc |
| `R1-Mac-640-Light` | A at 640 Mate light: doc top, doc end, transcript waiting, transcript after |
| `R1-iPhone` | (g) dark and light: transcript, doc top, long press, comment field, doc end, record |
| `R1-iPad` | **Replaced by round 3** (old three-column iPad). (g) (h) the doc in the detail column, the transcript while it waits |
| `R2-Mac-1280-Mate` | Round 2 at 1280 Mate dark: the page at the diagram, at the chart with question 4 under it, a figure enlarged, then each part at 1:1: (i) figure, (j) chart tokens in dark and light, a line chart, (l) question under its figure, (m) comment on a figure, (q) failed diagram, (p) outline, card, record |
| `R2-Mac-640-Light` | Round 2 at 640 Mate light: at the diagram (77%), at the chart, enlarged, the transcript |
| `R2-iPhone` | (n) dark: at the diagram, the full-screen view, a long press on Figure 2; light: at the chart, the transcript |
| `R2-iPad` | **Replaced by round 3** (old three-column iPad). (n) the detail column at the chart (dark) and at the diagram (light) |
| `R3-iPad-Doc` | Round 3, iPad 11" landscape, today's layout: the doc in the detail with the list shown (light, detail 850) and hidden (dark, detail 1210, margin column); the list row in Needs you |
| `R3-iPad-Figures` | Round 3: at the chart with question 4 (11", dark), at the diagram (11", list hidden, light), 13" with detail 1016 (light) |
| `R3-iPad-Transcript` | Round 3: the transcript in the detail while the doc waits: card, bar, today's composer; list shown (light) and hidden (dark) |
| `R3-iPad-Portrait` | Round 3, iPad 11" portrait: the doc in the 834 pt detail (dark), the list over it (light) |
| `R3-iPhone-Drift` | Round 3, iPhone 18 Pro: only what drifted from today's app: the list row, the asking glyph, the composer, the chrome of a pushed doc page |
| `R4-Mac-Blocks` | Round 4, Mac 1280 Mate dark: the page at the excerpt and at question 4, then at 1:1: (1) a reply to a remark, (2) None of these, (3) a note on an answer, (8) a code excerpt read from git, its not-found state, the three frames side by side |
| `R4-Mac-Aside` | Round 4: (9) the aside beside the doc page at 1280, the Send back panel, the doc after Send back; the marks, how to start an aside, the wording; the width rule at 1024, 1280, 1600 and 1920 |
| `R4-Mac-Send` | Round 4: (4) the doc's note and the ··· menu, the Dismiss sheet, (5) ⌘↩ with 2 left, (10) the page after Send; the composer's two roles, the dismissed doc and record, the answered record, the footer states |
| `R4-iPhone` | Round 4, iPhone 18 Pro, where it differs: the long press on an option, the aside sheet, the excerpt, a reply under the remark, Send with one open, after Send |
| `R4-iPad` | Round 4, today's iPad: 11" with the aside column (dark), Send with one open (light), after Send with the list hidden (light) |

## Ruling

| Point | Ruling |
|---|---|
| (a) Place on the Mac | **A · a page in the Agents main pane** in place of the transcript, as a gate page: one page header (the user, 26 Dec 2026: no "Agents" bar and no crumb above it) with the session's name as the way back ⌘[, the title, the badge, the meta line and the actions. It is the only direction with a reading width, it works in the 640 pane, and it maps to a pushed page on the iPhone and the detail column on the iPad. ⌥Q switches between the doc and the transcript. At 1280 the page has an outline column on the right ("In this doc": the headings, each question with its state, the remark, the comments). At 640 the outline goes away. Rejected: B, a pane beside the transcript (440 px at 1280: options wrap, the diff scrolls sideways; it falls back to A below 960 px), and C, one long card in the transcript (50 lines, a diff and comments do not fit a card that scrolls in a scrolling transcript). |
| (b) Question block | The question card's warning tone: amber edge, tint, a number in a ring, the header chip, the question in bold, options with a one-line description, Other last. Focused: the green inset on the left and the keys on the rows. An answered block folds to one line when focus leaves it: teal number, chip, the pick, `change`. Other shows as "Other: …"; a free-text answer shows in quotes. "recommended" is a hollow tag on the option and is never selected for the user. Multi-select: square boxes and "any that apply"; it is answered when one box is ticked. Free text only: the field is the answer. |
| (c) Remark | Outlined, never filled or tinted. The Claude mark and "Claude · note" over grey text. No number, no controls, not counted. |
| (d) Comment | The nrev band: a filled grey slab under its block with a rule on the left and "You" in bold. A + shows in the left margin on hover over a paragraph, a list item or a code block. The open field is a band with a green edge: ↩ saves, ⇧↩ adds a line, ⎋ cancels. Nothing is sent before Send answers. Rule of thumb: filled and attached is the user's, outlined and on its own is Claude's. |
| (e) Footer | Docked under the page: one progress bar per question, "3 of 5 answered · 2 comments", one button "Next: 4 Backport" (not a chip per question), "2 left: Backport, Release note", Skip the rest, and Send answers ⌘↩, dimmed until each question has an answer. Comments never block Send. Skip the rest fills each open question with "Claude decides" and sends nothing: the user still presses ⌘↩. At 640 the names and Skip the rest go into a ··· menu. |
| (f) Transcript | The doc is never in the transcript. A warning-tone card stands where the agent asked: "Claude is asking in a doc", the title, "5 questions · 1 note · 52 lines", the bars, "3 of 5", Open ⌥Q. While the doc waits, the bar is docked above the composer in the place of the folded question card: count, comments, Open doc ⌥Q. The composer stays the focused question's Other ("Other · 4 Backport") and has Send answers ⌘↩, dimmed until all are answered. After Send the card turns into a neutral record: "✓ Answered · PR #212 · 5 of 5 · 2 comments", one row per answer, the comments line, Open. Open shows the doc read-only: badge "answered", a lock, the picks folded in place, the comments as bands, no + and no footer controls. |
| (g) iPhone | A pushed full-screen page, not a sheet (a sheet fights the keyboard and leaves no room for a comment). A glass bottom bar: "3 of 5 answered", dots, "2 comments", Next, Send (dimmed until all are answered). Options are 44 pt rows with the description on a second line. An answered question folds to one 52 pt row. A long press on a block lifts it and opens a menu: Comment, Copy text, Copy link. The comment band opens under the block with Cancel and Save; the bar hides while the keyboard is up. Skip the rest is in the ··· menu. |
| (g) iPad | Round 3 replaces the layout and the back control: § Round 3: today's iPad. The doc takes the detail column, with "‹ Session" to go back. Options keep their description on one line. With a keyboard: the keys of today's iPad card. Comments by long press, or + on pointer hover. |
| (h) Session row | The Mac row reads "5 questions" in amber where a question card's row reads "asking". The iPhone and iPad lists read "Asks: 5 questions · PR #212". It counts once in Needs you. |

## What the plugin sends and decides

The plugin decides every state and every word and sends them as fields; the UI only draws them. The Mac, the iPhone and the iPad show the same behaviour.

| Part | States | The plugin decides |
|---|---|---|
| Doc | waiting · answered (read-only) | the title, the meta line ("Claude · asked 09:14 · 52 lines"), the outline, the badge |
| Question | unanswered · focused · answered · answered with Other · skipped ("Claude decides") | number, chip, options, `recommended`, multi or single or text only, the folded line |
| Remark | one state | label "Claude · note" |
| Comment | none · open field · saved | the block ids that take a comment, the count |
| Footer | N left (Send off) · all answered · after Skip the rest | the count, the bars, the Next target and its label, "2 left: …", whether Send is on |
| Transcript card | asking · answered | the count line, the bars, the record rows |
| Bar | while the doc waits | the count, the comments count |
| Session row | waiting | "5 questions", "Asks: 5 questions · ‹title›" |

## Keys (proposals; `docs/shortcuts.md` decides)

| Where | Keys |
|---|---|
| Transcript | ⌥Q open the doc · typing goes to the focused question's Other · ⌘↩ send when all are answered |
| Doc page, Mac | ⌘[ back to the session · ⌥Q back to the transcript · j / k move over each block · ↑ ↓ move between questions · 1–4 pick an option of the focused question · o Other · c comment on the block under the cursor · N next unanswered · ⌘↩ Send answers |
| Comment field | ↩ save · ⇧↩ new line · ⎋ cancel |
| iPad with a keyboard | ⌥1–⌥3 pick · ⌥Q · ⌘↩ · N |

Checked against `docs/shortcuts.md` on 30 Nov: ⌘[ is already Back from a page in the Agents main pane; j / k is already the transcript's block cursor; ⌥Q folds today's question card to its bar, so "open the doc" extends it. Not settled: today a card with 2 or more questions has no keys on its rows, and a single-question card picks with ⌥1–⌥9, not bare digits; N and c are new. The build settles each key there.

## Round 2: figures in an HTML doc

The user's ruling after round 1: "Я думаю что это должен быть какой-то html а не только маркдаун. В идеале чтобы графики и схемы для объяснения прикладывал". All round 1 rulings stay. A figure is a chart (the agent gives the data, Clubmate draws it), a diagram (mermaid) or an inline SVG drawing. The format and the security rule: `design/features/ask-doc/concept.md` § Round 2: HTML. The example has Figure 1, a diagram "What #212 changes when GitHub answers 429", above question 1, and Figure 2, a chart "Syncs that failed on 429 · last 4 weeks", above question 4; the two comments are on the diff and on Figure 2.

Token names are those of `cm.css`; in `Theme.swift`: `--ac-i` accentInk, `--t2` text2, `--t3` muted, `--bd` border, `--bd2` borderStrong, `--s2` surface2, `--fg` foreground.

| Point | Ruling |
|---|---|
| (i) Figure in the page | Framed as a code block, at the reading width and never wider. A header strip: the Claude mark, "Figure n", the title, the kind ("chart", "diagram") and Enlarge. The caption is under the body in grey. The height follows the drawing, up to 360 px; a taller one scales down. The neutral frame with the Claude mark, no amber, no number ring and no control but Enlarge says that it explains and asks nothing. |
| (j) Chart | No new colour tokens. Series 1 is solid `--ac-i`, series 2 solid `--t3`; series 3 and 4 repeat those two hatched. Grid `--bd`, baseline `--bd2`, axis text `--t3` at 11 px, values `--t2`. Values are on the bars up to 12 bars, on hover past that. The legend is above the plot with the unit at its right ("syncs per week"). A line chart has 2 px strokes with open dots and a dashed second series, so it also reads in greyscale. The two series differ in lightness, not in hue only. |
| (k) Diagram | Nodes are `--s2` with a `--bd2` border, decisions are outlined in `--t3`, edges and labels are `--t3`, "before" is dashed. A diagram scales down while its text stays at 8 px or more (about 75%); past that it keeps 75% and scrolls sideways in its block with the code fade. At 640 this one fits at 77%. |
| (l) Question under its figure | The tie is in words, not a line: the block shows "↑ Figure 2" in its header and on its folded line. The plugin sends which figure a question is about. A question about the whole doc has no tie. |
| (m) Comment on a figure | The + is in the margin at the figure's header. The band hangs under the frame as "You · comment on Figure 2". The outline and the record say "on Figure 2" (the number, not the title). A comment is on the whole figure, never on one bar or node. |
| (n) iPhone | A chart is drawn again for the width (361 pt) and always fits. A diagram shows as a fitted preview with a "Tap to enlarge" pill; a tap opens it full screen (pinch zooms, drag pans, − 100% + Fit, ✕), with Comment in its bar. Nothing scrolls sideways in the page, so the back swipe stays free (the diff still scrolls in its block). Tap and long press do not clash: the long-press menu of a figure is Enlarge, Comment, Copy image. |
| (n) iPad | Round 3 replaces the widths (754 pt, the diagram at 100%): § Round 3: today's iPad. Both figures fit the detail column (518 pt): the chart is drawn for that width; the diagram fits at 72% with 8 pt text, so it has no pill. A tap still enlarges. With a pointer: hover shows the bar values and the + at the figure's header. |
| (o) Mac | A click or ↩ enlarges any figure in today's diagram view (fit, drag pans, ⌘ scroll zooms, − + Fit, Esc), now for charts too, with Comment (c) in its toolbar. A hover on a bar group shows its values. j / k takes a figure as one block; c comments on it. |
| (p) Round 1 parts | The outline lists "Figure 1 · diagram" and "Figure 2 · chart" under their sections with the Claude mark. The doc header and the transcript card read "5 questions · 1 note · 2 figures" in place of "52 lines". The record reads "2 comments: on the diff, on Figure 2". In the read-only doc the figures stay drawn, still enlarge and still show values on hover. The bar and the composer do not change. |
| (q) A diagram that cannot be drawn | The same frame and title; the body reads "Couldn't draw this diagram", the parser error, and the mermaid source with the bad line marked (Hide source, Copy source). The questions around it still work. |

What the plugin sends for a figure, besides the round 1 fields: the number and the label ("Figure 2"), the kind word, the title, the caption, the checked chart data (type, unit, series, categories, values), each question's tie label ("↑ Figure 2"), the comment label ("comment on Figure 2"), the outline rows and the count line ("5 questions · 1 note · 2 figures").

Keys (proposals; `docs/shortcuts.md` decides): ↩ on a figure under the block cursor enlarges it; in the enlarged view c comments, + − 0 and Esc are those of today's diagram view (`docs/docs-viewer.md` § Zoom).

Differences from the designer's text, for the build:

- "The tool rejects a bad diagram when Claude calls it" is not possible as written: the mermaid parser is in the client, not in the plugin. So (q) is the normal path for a bad diagram. The client reports the error (`mermaidError` exists today) and the plugin passes it to the agent with the answers. A bad chart table is refused by the tool.
- "A chart is drawn again for the width" means that the shared page script draws the chart from the checked data at the column's width; a fixed SVG that only scales loses its text size on the phone.
- No board shows an inline SVG drawing. The designer's rule: the same frame, kind "drawing", `currentColor` mapped to `--fg`.

## Round 3: today's iPad

The user, 30 Nov 2026: "Кстати дизайн айпада у нас уже достаточно давно выглядит иначе". `R1-iPad` and `R2-iPad` show the three-column iPad (a Macs sidebar with Needs you and workspaces, a workspace list, the detail) that Device UX rounds 4 and 5 replaced on 20 and 21 Nov (`design/features/device-ux/rules.md` § Round 4, § Round 5). Claude Design drew the iPad again in the same chat, page Round 3, from 18 real simulator shots of build `34be69e3a` (iPad Pro 11" and 13" (M5), iPhone 18 Pro, light and dark: `design/ask-doc-brief/today/`, on the canvas as the board `Today-R3`). All other rulings of rounds 1 and 2 stay. The example is the same; the boards name the workspace "clubmate" and the session "Morning review".

The layout the boards follow (not new): two columns, a 360 pt list column with no title, the capsule, Inbox, mic, + and the sidebar button at its top, white inset-grouped cards, the selected row in Mate green, no chevrons, icon tabs at its bottom; the detail with one 50 pt bar; the sidebar button and ⌃⌘S switch list + detail ↔ detail only; 11" portrait shows the detail and the list slides over it.

| Point | Ruling |
|---|---|
| (r) Back to the transcript | A glass back capsule that names the session ("‹ Morning review") at the leading edge of the detail's bar. With the list hidden it comes after the sidebar button and the workspace capsule. ⌘[, an edge swipe and a tap on the session's row in the list do the same. It replaces round 1's "‹ Session". The bar has only the capsule and the actions (search, ···); the doc's title is in the page. |
| (s) The doc in the detail | Laid out as today's doc page: prose min(780, detail − 56) pt, the title and the meta line ("Needs you · Claude · asked 09:14 · 5 questions · 2 figures") on the prose's left edge. Prose is 780 pt at every landscape width (detail 850, 1016, 1210, 1376) and 778 pt in 11" portrait. |
| (t) In this doc | Detail of 1116 pt or more (list hidden in landscape): the Mac's outline is the 240 pt margin column at the right of the prose, 40 pt gap: the sections, each figure, each question with its number and ✓, the note, then "Comments 2"; the focused question is marked. Below 1116 pt: a one-row fold under the meta, "In this doc · 3 of 5 answered · 2 figures · 2 comments ⌄"; a tap opens the same list in place. |
| (u) Answer bar | The iPhone's glass bar, not the Mac's docked footer: as wide as the prose, 16 pt above the bottom. It holds "3 of 5 answered · 2 comments", the dots, "2 left: Backport, Release note", Skip the rest, Next (N) and Send (⌘↩), dimmed until all are answered. The ··· menu repeats Skip the rest. |
| (v) Figures | A figure's inside is 754 pt at every iPad width. The chart is drawn for 754 pt. The 680 pt diagram shows at 100%, centred; "Tap to enlarge" never shows on the iPad. A diagram of up to about 1030 pt scales down until its text is 8 pt; a wider one scrolls sideways in its box with the code fade. A tap still enlarges. Replaces round 2's "518 pt, fits at 72%". |
| (w) Transcript | The session keeps today's bar (inline title, "Needs you · clubmate · Ask before edits"). The warning-tone card stands where Claude asked: "Claude is asking in a doc", the dots, "3 of 5", the title, "5 questions · 1 note · 2 figures · 2 comments", Open the doc ⌥Q. The bar of the question card fold ruling is docked above the composer: "5 questions · PR #212", "3 of 5 answered · 2 comments", Open ⌥Q. The composer is today's (mic, photo, field) with the chip "Other · 4" and the line "Types the Other answer for 4 Backport · Send is in the doc". The transcript column is 780 pt, centred in the detail. |
| (x) List row | "Asks: 5 questions · PR #212" in the Needs you group, selected in Mate green; the session's row in its worktree group reads "↑ asks", as today. The asking glyph is today's speech bubble with "?". |
| (y) Portrait 11" | Detail only (834 pt): prose 778 pt with a 28 pt gutter, the one-row fold, the answer bar at the prose width. The list (360 pt) slides over the dimmed doc; a tap on a row, the sidebar button or Esc closes it. |
| (z) Reading view | ⌃⌘F hides the list, the detail's bar and the tabs. It keeps the doc, the comment bands and the answer bar, since the user cannot finish without it. Esc or ⌃⌘F leaves it. No frame is drawn. |
| Keys | As round 1 (⌥1–⌥3, ⌥Q, N, ⌘↩), with today's ⌘[ (Back in the detail column), ⌃⌘S (list) and ⌃⌘F (reading view). All three are in `docs/shortcuts.md` § Companion on iPad / Fold (hardware keyboard). |

### iPhone: what drifted

Claude Design checked `R1-iPhone` and `R2-iPhone` against the iPhone shots. They stand, except for four things that `R3-iPhone-Drift` draws again:

- **List row**: not drawn before. Today's row: status circle, agent badge, title, "Asks: 5 questions · PR #212" with "Asks:" in amber, a chevron; Needs you is the first group.
- **Asking glyph**: rounds 1 and 2 drew "!" in the amber circle. Today it is the speech bubble with "?", on the card, the bar and the row.
- **Composer**: rounds 1 and 2 drew a bare glass field. Today: mic and photo buttons, the field, a send button and a line under it; while the doc waits the field types question 4's Other and the line says so.
- **Doc page chrome**: today a pushed doc page has no title in the bar (back at the left, a glass pill with search and ··· at the right) and a large title and a meta line in the page. The ask doc follows that and has the "In this doc" fold under the meta. It hides the tab bar, as the session does, so the answer bar has the bottom.

Right as drawn: the session's back button and centred title with its state line, the 44 pt option rows, the comment band, the long-press menu, the figure cards and the full-screen viewer.

### What round 3 replaces

- `R1-iPad` (both frames) → `R3-iPad-Doc`, `R3-iPad-Portrait`, `R3-iPad-Transcript`. `R2-iPad` (both frames) → `R3-iPad-Figures`. The old Macs column, the workspace list and its "Asks:" list column are gone; the row is in Needs you in the 360 pt list.
- § Ruling (g) iPad: "‹ Session" → the back capsule (r); the rest of the row stands (descriptions on one line, the keys of today's iPad card, comments by long press or + on pointer hover).
- § Round 2 (n) iPad: "the detail column (518 pt)", "fits at 72% with 8 pt text" → (v). "A tap still enlarges" and the pointer hover stand.
- In `R1-iPhone` and `R2-iPhone`: the asking glyph, the composer and the doc page's bar, as `R3-iPhone-Drift` shows them.

### Differences from the designer's text, for the build

- The designer asked "four tabs or three". This is not a decision: the Wiki tab shows only when the Mac offers a wiki (`design/system/companion/capture.md`, `-wiki YES`); the iPhone shots came from a fixture without one.
- The bar above the composer follows the question card fold ruling (`design/features/question-card-fold/rules.md`). The Companion of build `34be69e3a` still shows the older full card and has no peek or bar, so the shots do not show that bar.
- "An edge swipe" as Back in the iPad detail column was not checked against today's app.
- The status strip (24 pt) is blank on the iPad boards.

## Round 4: the ten changes and Ask aside

The user, 1 Dec 2026, after the comparison with agterm's annotate-document page (`design/features/ask-doc/agterm-compare.md` § 4): "Answers: Extras → Items 1–10; Round 2 → Ids now, round 2 next (Recommended)", "У нас сайд сессии уже есть кстати можно их использовать", "Ну и дизайнера спрашивай совета тоже". Claude Design drew the changes that have UI in the same chat, page Round 4, with 2 real test-app shots of today's aside as input (`design/ask-doc-brief/today/mac-aside-beside-dark.jpg`, `mac-aside-sendback-dark.jpg`; on the canvas as the board `Today-R4`). All rulings of rounds 1 to 3 stay, except those in § What round 4 replaces.

The example changes in two places: question 4 (Backport, multi-choice) has two options, "0.9.4" (recommended) and "0.8 LTS", because "None of these" replaces the agent's own "Main only"; and the typed diff is now the excerpt `sync/client.go:40`, so the two comments are "on sync/client.go:40" and "on Figure 2".

| Change | Ruling |
|---|---|
| (1) Reply to a remark | A remark takes the + in the margin and the aside button at its right edge, as each block does. It still asks nothing: no number, no tint, not counted as a question. The reply is the comment band, with the head "You · reply to Claude's note". It counts as a comment. The outline and the record say "reply to Claude's note". |
| (2) None of these | Clubmate adds the row to each multi-choice question: last, under Other, after a dashed rule, with the grey words "clears the others · added by Clubmate". Key `0`. A tick on it clears the other boxes and Other; a tick on an option or on Other clears it. The question is then answered. The folded line reads "None of these". The agent gets an empty list, not a skip, and never lists such an option itself. |
| (3) Note on an answer | `c` on a question, or the row "Add a note to your answer" under the options, opens a field in the block: "Note on your answer · sent with it, keeps the pick", ↩ saves, ⎋ cancels. The folded block gets a second line with the note mark and the text. The outline shows the mark next to the question. Other replaces the pick; a note adds to it; a question can have Other and a note. A note does not answer a question. Notes are not in the footer's "2 comments"; the record counts them ("3 comments · 2 notes") and shows each under its answer. |
| (4) Note for the doc | The doc ends with one more block after the last question: "Note for Claude · sent with your answers, optional" (dashed outline). The transcript composer keeps two roles, and its chip names the role: "Other · 4 Backport" while a question has the focus, "Note for the doc" after ⎋ or when no question has the focus. The note is one text, typed in the block or in the composer. The record shows it as its last row, "Note for the doc: …". |
| (4) Dismiss | "Dismiss…" is the last row of the ··· menu, after "Skip the rest" and "Copy link". It opens a sheet over the page: "Dismiss the doc?", "The questions close unanswered. Claude gets your reason as your reply and goes on from there. This can't be undone.", the field "Reason · required", Cancel (⎋) and "Dismiss the doc" (⌘↩, in the danger ink). The transcript card becomes the record "✕ Dismissed · PR #212 · Retry on 429 · no answers sent" with the reason in quotes and "Sent to Claude as your reply · the 3 answers you had picked stay in the doc, not sent". The read-only doc has a grey "dismissed" badge and the line "Dismissed 09:22 · your reason went to Claude · read-only"; the picks stay visible. |
| (5) ⌘↩ with open questions | The page scrolls to the first open question and gives it the focus; the footer's "2 left: Backport, Release note" turns amber with an arrow ("↑ 2 left: …"); the status bar says "⌘↩ moved you to question 4 · 2 left". Nothing is sent. On the iPhone and the iPad, Send looks dim but takes a tap and does the same; the bar's second line turns amber ("↑ 1 left: Release note"). In a comment, reply or note field, ↩ and ⌘↩ save the field and never send the doc. |
| (6) (7) Record | No UI for the ids and for the card-or-doc rule. The record changes: a note line under its answer, the reply counted with the comments ("3 comments: on sync/client.go:40, on Figure 2, reply to Claude's note"), the doc's note last. |
| (8) Code from git | The frame of a code block with a header that names the source, not Claude: the git mark, `sync/client.go:40` in bold, "lines 40–62 · 3f9c2e1" (the commit the lines were read at), "Open in nvim" at the right (opens the file at line 40). The lines have their real numbers; long lines scroll sideways with the code fade. In a narrow pane "Open in nvim" is its N mark only. A comment is on the whole excerpt: "You · comment on sync/client.go:40". iPhone and iPad: the same header with no nvim; ··· has Copy path and Ask aside; "scrolls sideways" in the header on the iPhone. Not found: the same frame with "Couldn't read sync/client.go:40–62 at 3f9c2e1.", the reason ("The file has 48 lines at this commit."), "the excerpt is not sent with your answers", and the buttons Ask aside and Copy path; nothing is shown from the agent's memory. Three frames, three sources: typed code has "typed in the doc · no line numbers"; an excerpt has the git mark and numbers; a figure has the Claude mark and "Figure n". |
| (9) Ask aside from the doc | The aside is today's (`docs/agents.md` § Asides): a read-only fork in plan mode, one per anchor. The parent's pane keeps the doc page, open and not answered; the doc scrolls on its own. New anchors: a question, an option, and each block (paragraph, list item, code, excerpt, figure, remark). Start: the aside button at the block's right edge on hover (the + stays in the left margin); `a` on the focused option, the focused question or the block under the j / k cursor; ⌘\ on a selected passage; the right-click menu (a block: Comment `c`, Ask aside `a`, Copy text; an option: Pick, Ask aside, Add a note). Marks: "aside" after an option's description, as today; at the right of a question's header; at a block's right edge. A click on a mark opens that aside again. The doc's header counts the asides and opens the next one (today's Aside button, ⌘]). The aside starts with the block "Forked from the ask doc · Claude read everything the session knew", then "4 · Backport", "Option · 0.8 LTS". |
| (9) Wording | One wording in the card and in the doc, today's: "Ask aside" to start, "Aside · ‹anchor›" in the header, "aside" as the mark. The tooltip says what it does: "Ask Claude about this; the doc waits." |
| (9) Send back into the doc | The Send back panel is today's, with the title "Send back to the ask doc". To has two targets (table below). Send back saves the text at once, in place, with a short highlight; the text stays editable. A note on a question that is not answered is saved, and the question stays open. A block or an answer that already has text keeps it: the new text goes under it after a blank line. "Draft in the doc's note" also adds to the note. Nothing goes to Claude before Send answers. |
| (9) iPhone | The aside is a sheet over the doc page (large detent, read-only badge, ✕, Send back, Keep), as it is over a session today. A long press on a block: Comment, Ask aside, Copy text (a figure: Enlarge first). A long press on an option: Tick (or Pick), Ask aside, Add a note; a tap still picks. |
| (9) iPad | Round 3 had no aside. Landscape: a 400 pt column at the trailing edge with its own 50 pt bar ("Aside · 0.8 LTS", read-only, ✕; Send back ⇧⌘↩, Keep). The doc keeps 590 pt or more, so on the 11" the list hides while the aside is open (810 + 400) and comes back when it closes; on the 13" the list stays (360 + 616 + 400). Portrait: a sheet, as on the iPhone. Keys with a keyboard: `a`, ⇧⌘↩, ⌘↩, N. |
| (10) Send and next | After Send the doc becomes read-only in place (badge "answered", "answered 09:31" in the meta line) and the footer becomes "✓ Sent · 5 answers · 3 comments · 2 notes", then "Next waiting:" and a green button "→ Rate-limit notices · 1 question" (N), and Back (⌘[). When nothing waits: "Nothing else waits for you" and "Back to the session" (⌘[). The plugin sends the next item from the Needs you order. The page never goes back to the transcript by itself and has no timer: N opens the next session; ⌘[, Back and ⌥Q go to the transcript; a click on another session leaves the page. Claude's next turn shows in the transcript and in the session row. When the user opens the session again later, it opens on the transcript, and the record card opens the doc. iPhone: the bar reads "✓ Sent", "Next: Rate-limit notices · 1 question" and a green Next; with nothing waiting: "Nothing else waits for you" and Done. iPad: the bar has Back (⌘[) and Next (N). |

Send back targets:

| The aside came from | First target | Second target |
|---|---|---|
| An option | Answer question N: picks the option and adds the text as the note on that answer | Draft in the doc's note |
| A question | Note on question N's answer | Draft in the doc's note |
| A paragraph, list item, code, excerpt or figure | Comment on ‹block› ("Comment on sync/client.go:40", "Comment on Figure 2") | Draft in the doc's note |
| A remark | Reply to Claude's note | Draft in the doc's note |

The width rule on the Mac, for a parent that shows a doc page (the main pane is the window less the rail and the sessions list, 290 px):

| Main pane | Window (about) | Layout |
|---|---|---|
| under 990 | under 1280 | the aside goes under the doc; the doc keeps the full width |
| 990 to 1429 | 1280 to 1719 | aside 400, doc = main − 400 (590 at 1280, 910 at 1600); the doc uses the layout of `R1-Mac-640-Light` with the one-row "In this doc" fold, no outline column |
| 1430 and more | 1720 and more | aside 440, doc 990 or more, the outline column is back |

The doc is never under 590. Rejected: today's 50/50 split (doc 495), a fold of the sessions list (it hides Needs you), the aside in the outline column (200 px is too narrow to talk in). This closes round 1's open point "direction B, a pane beside the transcript, for windows of 1600 px and wider": the side slot is for asides, and the transcript is ⌥Q away.

What the plugin sends more than in rounds 1 to 3: for each block, if it takes a comment, a reply or an aside, and its aside mark `{id, state}`; the "None of these" row and its words; each answer's note; the doc's note; the composer chip's words for each role; "↑ 2 left: …" and the status bar line after a refused ⌘↩; for an excerpt its path, first line, range, commit, lines and the comment label, or the not-found reason; the Send back panel's title and targets; the record rows (a note under its answer, the comments line, the doc's note, the dismissed record and its reason); after Send the counts line and `next` (the session, its count, or "Nothing else waits for you").

Keys (proposals; `docs/shortcuts.md` decides): `0` None of these · `c` on a question: the note on its answer · `a` Ask aside on the focused option, question or block · ⌘\ Ask aside on a selected passage · ⇧⌘↩ Send back · N after Send: open the next waiting session (before Send it stays "next unanswered") · ⌘↩ in the Dismiss sheet: dismiss.

### The designer's own advice (not ruled; the user decides)

- **One role for the composer.** While a doc waits, the composer is always the note for the doc, and Other is typed only in the block (`o`). A target that changes with the focus surprises, and on touch the focus is not visible. The designer drew the two roles, because they are the ruling of 1 Dec.
- **Fewer keys.** Remove ↑ ↓ between questions: N goes to the next open one and j / k moves over blocks. Left: j / k, 1–4, 0, o, c, a, N, ⌘↩, ⌘[, ⇧⌘↩.
- **A smaller footer.** Move "Skip the rest" into ··· next to Dismiss, and drop the question's name from "Next: 4 Backport". This opens the round 3 ruling "Skip the rest in the iPad answer bar and in ···" again.
- **Less on a folded line.** Remove the "↩ change" hint; a click does it.
- **Stale code.** If the PR head moves while the doc waits, the excerpt shows "PR updated since 3f9c2e1".
- **Shared drafts.** Answers, notes and comments are the same on the Mac and the iPhone before Send (planned: each pick is stored when made).
- **A cap.** The tool refuses a doc with more than 8 questions or 3 figures (8 questions is already in the rule for agents; 3 figures is new).
- **"What Claude got".** A link on the record that shows the exact prompt that was sent, since notes, replies and the doc's note are now in it.

### What round 4 replaces

- § Ruling (c): "No number, no controls, not counted" → a remark takes a reply and an aside; it still has no number and is not counted as a question.
- § Ruling (b): "Multi-select … is answered when one box is ticked" → also when "None of these" is ticked.
- § Ruling (d) and § Left open "A comment on a question block itself": → the note on its answer (3).
- § Ruling (e): "Send answers ⌘↩, dimmed until each question has an answer" → it still looks dim, but ⌘↩, a click or a tap goes to the first open question and shows "↑ 2 left" (5). After Send the footer is the Sent line (10).
- § Ruling (f): "The composer stays the focused question's Other" → Other while a question has the focus, else the note for the doc. "After Send the card turns into a neutral record … one row per answer, the comments line" → the record of (6) (7), and the dismissed record. The read-only doc has a third badge, "dismissed".
- § Ruling (g) iPhone: the long-press menu "Comment, Copy text, Copy link" → Comment, Ask aside, Copy text; an option has its own menu. The ··· menu has Skip the rest and Dismiss….
- § Left open "Direction B (a pane beside the transcript) for windows of 1600 px and wider" → closed by the width rule.
- The example: question 4's options, and the typed diff → the excerpt. The round 1 to 3 boards still show "on the diff" and three options on question 4.

### Differences from the designer's text, for the build

- Today's aside split is 50/50 with an edge that the user drags, and the aside goes under its parent below 1100 pt (`docs/agents.md` § Asides, On the Mac). The width rule gives other defaults for a parent that shows a doc. No board shows the dragged edge; the build keeps the drag and holds the doc at 590 or more.
- `a` is "Ask aside" on a question card today, and in the transcript `i` and `a` go to the composer (Agents keyboard, round 2). `0`, `c` on a question and N after Send are new. Check each against `docs/shortcuts.md`.
- The excerpt's lines are read and stored when the agent calls the tool (`agterm-compare.md` § 3.3), so the tool can refuse a doc whose file or lines are not found, as it refuses a bad chart table. The not-found frame is then the state for a doc that the tool let through with a warning. The build decides which.
- "Send looks dim but takes a tap" (iPhone, iPad) is a control that looks disabled and acts. VoiceOver must not read it as dimmed; the build gives it a label such as "Send, 1 question left".
- `R4-iPad`, after Send: the outline still reads "on the diff" and "Comments 2", and has no row for the excerpt; the bar reads "3 comments". The Mac board is right ("on sync/client.go:40", "reply to Claude's note", Comments 3).
- "Copy link" in the ··· menu comes from round 1's iPhone menu; no ruling says what the link is.
- The Mac page after Send shows `next` only for the user's own Needs you order; an item of another workspace was not drawn.
- The boards were checked only as headless Chrome renders (the PNGs in this folder). No 640 Mate light board and no 13" iPad frame in this round.

## Left open

Ruled by the user on 30 Nov 2026: direction B with this design; the doc is HTML with charts and diagrams; Skip is "Skip the rest only" (no "Decide yourself" on each question); the first build has questions, remarks and comments (a new version of a doc that keeps its answers comes later). The input as a file, not tool arguments, is the concept's pick; the user did not rule on it apart from "HTML".

For the user (asked as open items on 30 Nov 2026, round 2; the user closed them with no pick, so the concept's picks stand until the user says otherwise: no agent script, HTML only, the agent sets the tie):

- Agent script in the doc: none, Clubmate draws charts from data (the concept's pick) · sandboxed figures with script in the first build · a free artifact page.
- The input: HTML only (the concept's pick) · HTML and Markdown.
- The tie "↑ Figure 2": a field the agent sets on the question · from the order of the blocks (a question right after a figure) · no tie label.

Ruled by the user on 30 Nov 2026 (round 3 open items), each the designer's pick:

- The Needs you row: "Asks: 5 questions · PR #212" with no "· main", so that it fits.
- The iPhone ask doc hides the tab bar, as a session does.
- Skip the rest on the iPad: in the answer bar and in the ··· menu.

Ruled by the user on 1 Dec 2026 (round 4 open items):

- The width at 1280 with an aside beside a doc: aside 400 and doc 590, as the width rule in § Round 4 says ("Aside width → Aside 400, doc 590 (Recommended)").
- The composer while a doc waits has one role: it is always the note for the doc, and Other is typed only in the question block (`o`) ("Composer → One role: doc note (designer)"). This replaces the two roles of § Round 4 (4) and the composer chip "Other · 4 Backport" of round 1 (f) and `R4-Mac-Send`; the chip always reads "Note for the doc".
- The wording: "Ask aside" to start, "Aside · ‹anchor›" in the header, "aside" as the mark, the tooltip "Ask Claude about this; the doc waits." ("Wording → Ask aside (Recommended)").

Round 4, small points; the designer's picks stand until the user says otherwise:

- The key for Next after Send: N (pick) · ⌘↩ again (a risk on a double press) · ⌘] · no key.
- The Dismiss reason: required (pick) · optional · required, with "send my answers so far".
- Notes in the counts: the record counts them and the footer does not (pick) · notes are part of "comments" · "· 1 note" in the footer.
- The place of "None of these": last, after Other (pick) · before Other · a link under the block.
- The designer's advice in § Round 4, ruled by the user on 1 Dec 2026 (backlog #1500):
  - Keys: drop ↑ ↓ between questions; N and j / k do it. Skip the rest stays in the bar (the round 3 ruling) and "Next: 4 Backport" keeps the question's name.
  - Stale code: an excerpt shows "PR updated since ‹commit›" when the PR head moves while the doc waits. In the first build.
  - Cap: the tool refuses a doc with more than 8 questions; more than 3 figures gives a warning to the agent, not a refusal.
  - "What Claude got": a link on the record shows the exact prompt sent to the agent. In the first build.
  - No "↩ change" hint on a folded answer; a click changes it (the designer's pick, not contested).

Small points the designer left to the user; its picks stand until the user says otherwise:

- Series 3 and 4: hatched (pick), or other tones, which carry meaning elsewhere in the app.
- The thresholds: 8 px text (about 75%) for a diagram to fit, and the 360 px height cap.
- A click enlarges charts too (pick), which extends today's diagram view.

From the designer, for the build to settle:

- The keys N, c, j / k and ⌥Q as above; ↩ and c on a figure.
- A comment on a question block itself, not only on prose, code and figures: settled by round 4 (3), the note on its answer.
- Edit and delete on a saved comment (on hover).
- Direction B (a pane beside the transcript) for windows of 1600 px and wider: closed by round 4's width rule.

## Not done here

- No Rules board: the designer ruled each point in rounds 1 and 2, and this file holds the rules.
- No real shot of the docs popup was sent; the designer worked from the question card shots, a gate page shot and the wiki page board.
- Design language: the question block in prose, the remark, the comment band, the footer, the transcript card and the figure frame with its chart tokens are new patterns. Adding them to the language boards and to `.claude/skills/clubmate-ui/references/design-language.md` and `companion.md` is a separate step (design/README.md step 6).
- The boards were checked only as headless Chrome renders (the PNGs in this folder).
- Round 3: no frame for the reading view, for 13" portrait (list 360 + detail 672) or for 13" with the list hidden; the rules (s) to (v) cover them. The boards were checked only as headless Chrome renders against the real shots.
- Round 2: no real shot of today's enlarged mermaid diagram was sent; the designer worked from a description of it. The round 1 boards were not drawn again, so they still show "52 lines" and no figures; where they differ, round 2 wins.
