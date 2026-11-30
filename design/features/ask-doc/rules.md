# Ask doc — rules (Claude Design round 1, 30 Nov 2026)

Ruling by Claude Design in one round, canvas "Clubmate · Ask doc" (https://claude.ai/artifact/TnTwq82rpw37G3HYdUi7Hg, page Round 1; chat https://claude.ai/chat/784ca967-bee3-4fc1-b107-ab203dab0ba9). The user has not ruled yet: the direction, the Skip rule and the first build's scope are open (below). Concept and brief: `design/ask-doc-brief/`. No product code exists yet.

An ask doc is one Markdown document that an agent writes at a decision point: the full context, a question block under the part it is about, remarks that ask nothing, a comment from the user on any block, and one submit.

Boards (a PNG next to each `.dc.html`; all on one page in `boards.html`, built from `boards.json`). Every board shows the same state of the example, the review of PR #212: 3 of 5 answered, 2 comments, question 4 next.

| Board | Shows |
|---|---|
| `R1-Where-Mac` | (a) the three places at 1280 Mate dark: A page, B pane, C long card |
| `R1-Mac-1280-Mate` | A at 1280 Mate dark: the top and the end of the page, then each part at 1:1: (b) question block states, (c) remark, (d) comment, (e) footer |
| `R1-Transcript-1280` | (f) (h) the transcript while the doc waits, after the answers, and the read-only doc |
| `R1-Mac-640-Light` | A at 640 Mate light: doc top, doc end, transcript waiting, transcript after |
| `R1-iPhone` | (g) dark and light: transcript, doc top, long press, comment field, doc end, record |
| `R1-iPad` | (g) (h) the doc in the detail column, the transcript while it waits |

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
| (g) iPad | The doc takes the detail column, with "‹ Session" to go back. Options keep their description on one line. With a keyboard: the keys of today's iPad card. Comments by long press, or + on pointer hover. |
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

## Left open

For the user (asked as open items on 30 Nov 2026):

- The direction: B of the concept (this design) or A or C.
- Skip: Skip the rest only (as drawn) · also "Decide yourself" on each question · no skip at all.
- The first build's scope: with comments or without; round 2 (a new version keeps the answers).
- The agent's input: a Markdown file with `ask` and `remark` blocks, or tool arguments.

From the designer, for the build to settle:

- The keys N, c, j / k and ⌥Q as above.
- A comment on a question block itself, not only on prose and code.
- Edit and delete on a saved comment (on hover).
- Direction B (a pane beside the transcript) for windows of 1600 px and wider.

## Not done here

- No follow-up round and no Rules board: the designer ruled each point in round 1, and this file holds the rules.
- No real shot of the docs popup was sent; the designer worked from the question card shots, a gate page shot and the wiki page board.
- Design language: the question block in prose, the remark, the comment band, the footer and the transcript card are new patterns. Adding them to the language boards and to `.claude/skills/clubmate-ui/references/design-language.md` and `companion.md` is a separate step (design/README.md step 6).
- The boards were checked only as headless Chrome renders (the PNGs in this folder).
