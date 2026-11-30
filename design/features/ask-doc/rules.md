# Ask doc — rules (Claude Design rounds 1 to 3, 30 Nov 2026)

Ruling by Claude Design in three rounds, canvas "Clubmate · Ask doc" (https://claude.ai/artifact/TnTwq82rpw37G3HYdUi7Hg, pages Round 1, Round 2 and Round 3; chat https://claude.ai/chat/784ca967-bee3-4fc1-b107-ab203dab0ba9). The user ruled on 30 Nov 2026 after round 1: this design, the doc as HTML with charts and diagrams, Skip the rest only, and a first build with questions, remarks and comments. Round 2 adds the figures (§ Round 2). Round 3 draws the iPad again on today's two-column layout and replaces `R1-iPad` and `R2-iPad` (§ Round 3: today's iPad); on the iPad it wins over rounds 1 and 2. Concept and brief: `design/ask-doc-brief/`. No product code exists yet.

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

## Ruling

| Point | Ruling |
|---|---|
| (a) Place on the Mac | **A · a page in the Agents main pane** in place of the transcript, as a gate page: crumb, Back to the session ⌘[. It is the only direction with a reading width, it works in the 640 pane, and it maps to a pushed page on the iPhone and the detail column on the iPad. ⌥Q switches between the doc and the transcript. At 1280 the page has an outline column on the right ("In this doc": the headings, each question with its state, the remark, the comments). At 640 the outline goes away. Rejected: B, a pane beside the transcript (440 px at 1280: options wrap, the diff scrolls sideways; it falls back to A below 960 px), and C, one long card in the transcript (50 lines, a diff and comments do not fit a card that scrolls in a scrolling transcript). |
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

The user's ruling after round 1: "Я думаю что это должен быть какой-то html а не только маркдаун. В идеале чтобы графики и схемы для объяснения прикладывал". All round 1 rulings stay. A figure is a chart (the agent gives the data, Clubmate draws it), a diagram (mermaid) or an inline SVG drawing. The format and the security rule: `design/ask-doc-brief/concept.md` § Round 2: HTML. The example has Figure 1, a diagram "What #212 changes when GitHub answers 429", above question 1, and Figure 2, a chart "Syncs that failed on 429 · last 4 weeks", above question 4; the two comments are on the diff and on Figure 2.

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

The user, 30 Nov 2026: "Кстати дизайн айпада у нас уже достаточно давно выглядит иначе". `R1-iPad` and `R2-iPad` show the three-column iPad (a Macs sidebar with Needs you and workspaces, a workspace list, the detail) that Device UX rounds 4 and 5 replaced on 20 and 21 Nov (`design/features/device-ux/rules.md` § Round 4, § Round 5). Claude Design drew the iPad again in the same chat, page Round 3, from 18 real simulator shots of build `76f97b831` (iPad Pro 11" and 13" (M5), iPhone 18 Pro, light and dark: `design/ask-doc-brief/today/`, on the canvas as the board `Today-R3`). All other rulings of rounds 1 and 2 stay. The example is the same; the boards name the workspace "clubmate" and the session "Morning review".

The layout the boards follow (not new): two columns, a 360 pt list column with no title, the capsule, Inbox, mic, + and the sidebar button at its top, white inset-grouped cards, the selected row in Mate green, no chevrons, icon tabs at its bottom; the detail with one 50 pt bar; the sidebar button and ⌃⌘S switch list + detail ↔ detail only; 11" portrait shows the detail and the list slides over it.

| Point | Ruling |
|---|---|
| (r) Back to the transcript | A glass back capsule that names the session ("‹ Morning review") at the leading edge of the detail's bar. With the list hidden it comes after the sidebar button and the workspace capsule. ⌘[, an edge swipe and a tap on the session's row in the list do the same. It replaces round 1's "‹ Session". The bar has only the capsule and the actions (search, ···); the doc's title is in the page. |
| (s) The doc in the detail | Laid out as today's doc page: prose min(780, detail − 56) pt, the title and the meta line ("Needs you · Claude · asked 09:14 · 5 questions · 2 figures") on the prose's left edge. Prose is 780 pt at every landscape width (detail 850, 1016, 1210, 1376) and 778 pt in 11" portrait. |
| (t) In this doc | Detail of 1116 pt or more (list hidden in landscape): the Mac's outline is the 240 pt margin column at the right of the prose, 40 pt gap: the sections, each figure, each question with its number and ✓, the note, then "Comments 2"; the focused question is marked. Below 1116 pt: a one-row fold under the meta, "In this doc · 3 of 5 answered · 2 figures · 2 comments ⌄"; a tap opens the same list in place. |
| (u) Answer bar | The iPhone's glass bar, not the Mac's docked footer: as wide as the prose, 16 pt above the bottom. It holds "3 of 5 answered · 2 comments", the dots, "2 left: Backport, Release note", Skip the rest, Next (N) and Send (⌘↩), dimmed until all are answered. The ··· menu repeats Skip the rest. |
| (v) Figures | A figure's inside is 754 pt at every iPad width. The chart is drawn for 754 pt. The 680 pt diagram shows at 100%, centred; "Tap to enlarge" never shows on the iPad. A diagram of up to about 1030 pt scales down until its text is 8 pt; a wider one scrolls sideways in its box with the code fade. A tap still enlarges. Replaces round 2's "518 pt, fits at 72%". |
| (w) Transcript | The session keeps today's bar (inline title, "Waiting for you · clubmate · Ask before edits"). The warning-tone card stands where Claude asked: "Claude is asking in a doc", the dots, "3 of 5", the title, "5 questions · 1 note · 2 figures · 2 comments", Open the doc ⌥Q. The bar of the question card fold ruling is docked above the composer: "5 questions · PR #212", "3 of 5 answered · 2 comments", Open ⌥Q. The composer is today's (mic, photo, field) with the chip "Other · 4" and the line "Types the Other answer for 4 Backport · Send is in the doc". The transcript column is 780 pt, centred in the detail. |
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

- The designer asked "four tabs or three". This is not a decision: the Wiki tab shows only when the Mac offers a wiki (`design/companion-brief/README.md`, `-wiki YES`); the iPhone shots came from a fixture without one.
- The bar above the composer follows the question card fold ruling (`design/features/question-card-fold/rules.md`). The Companion of build `76f97b831` still shows the older full card and has no peek or bar, so the shots do not show that bar.
- "An edge swipe" as Back in the iPad detail column was not checked against today's app.
- The status strip (24 pt) is blank on the iPad boards.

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

Small points the designer left to the user; its picks stand until the user says otherwise:

- Series 3 and 4: hatched (pick), or other tones, which carry meaning elsewhere in the app.
- The thresholds: 8 px text (about 75%) for a diagram to fit, and the 360 px height cap.
- A click enlarges charts too (pick), which extends today's diagram view.

From the designer, for the build to settle:

- The keys N, c, j / k and ⌥Q as above; ↩ and c on a figure.
- A comment on a question block itself, not only on prose, code and figures.
- Edit and delete on a saved comment (on hover).
- Direction B (a pane beside the transcript) for windows of 1600 px and wider.

## Not done here

- No Rules board: the designer ruled each point in rounds 1 and 2, and this file holds the rules.
- No real shot of the docs popup was sent; the designer worked from the question card shots, a gate page shot and the wiki page board.
- Design language: the question block in prose, the remark, the comment band, the footer, the transcript card and the figure frame with its chart tokens are new patterns. Adding them to the language boards and to `.claude/skills/clubmate-ui/references/design-language.md` and `companion.md` is a separate step (design/README.md step 6).
- The boards were checked only as headless Chrome renders (the PNGs in this folder).
- Round 3: no frame for the reading view, for 13" portrait (list 360 + detail 672) or for 13" with the list hidden; the rules (s) to (v) cover them. The boards were checked only as headless Chrome renders against the real shots.
- Round 2: no real shot of today's enlarged mermaid diagram was sent; the designer worked from a description of it. The round 1 boards were not drawn again, so they still show "52 lines" and no figures; where they differ, round 2 wins.
