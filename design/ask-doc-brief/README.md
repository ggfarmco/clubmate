# Ask doc brief

Concept and design pass for "ask as a document", 30 Nov 2026. Source: Radio-T 1040, 00:53–01:03 (`clubmate-notes/research/radio-t-1040/rt1040.md`, lines 107–125): the host's agent writes one Markdown document with the questions in it, in place of a chain of questions with no context. The user has the same problem. No product code yet.

**Status: ruled by Claude Design in rounds 1 and 2. The user ruled after round 1 (30 Nov 2026): direction B, the doc is HTML with charts and diagrams, Skip the rest only, a first build with questions, remarks and comments. Round 2's open decisions are with the user.** The ruling and the boards: `design/features/ask-doc/` (`rules.md`, `boards.html`, `R1-*` and `R2-*` as `.dc.html` and `.png`).

Canvas "Clubmate · Ask doc": https://claude.ai/artifact/TnTwq82rpw37G3HYdUi7Hg. Chat: https://claude.ai/chat/784ca967-bee3-4fc1-b107-ab203dab0ba9 (the canvas's Chat button opens it). Pages: Today (`Main`: real shots; `Fold-B-Mac`, `Fold-B-Companion`, `Q2-Open-1280-Mate`, `Wiki-Page-1280-Mate`, `Nrev-A-Band`), Language (`Agents-Mate-1280`, `Components`, `C-Components`), Round 1 (the six `R1-*` boards), Round 2 (the four `R2-*` boards: Mac 1280 Mate dark, Mac 640 Mate light, iPhone, iPad). Assets: cm.css `/_blob/e8a29b6b254cc8386e20794ccfff2f79`, c.css `/_blob/38bc3327611403a6aa91d5ed7fff9b43`; shots `5055c284…` (Mac 1280 question card), `7fe3a035…` (Mac 640), `4bde3699…` (iPhone), `84bdfde5…` (iPad), `ca45d461…` (gate page).

- `concept.md`: three directions (A context on the card, B ask doc in the session, C review any doc), the recommendation (B), the rule "card or document" for agents, the stored state, the cost. § Round 2: HTML: the file format (an HTML file with `<cm-ask>`, `<cm-remark>`, `<cm-chart>`, mermaid and inline SVG, cleaned by the plugin, no agent script), who draws what, how the answers get out and the security cost of each way, what a block is, the cost.
- `prompt.md`: the briefs as sent, one paragraph for each round.
- Both rounds as one self-contained page: `design/features/ask-doc/boards.html` (built from `boards.json` in that folder, round 2 first); no copy is kept here.
- `boards/contact-sheet.png`: the six boards of round 1 as one PNG for the user (a headless Chrome shot of the boards page, 1250 px wide). `boards/contact-sheet-r2.png`: the four boards of round 2, made the same way.
- `canvas.json`: the canvas layout after round 2.

The shots on the Today page are real ones from earlier briefs (`design/guided-reading-brief/today/`, `design/question-card-fold-brief/today/`, `design/check/gates-s4/mac-b/`), 19–26 Nov 2026. No test-app run was made for this brief.

Round 1 took about 15 minutes, round 2 about 9 minutes. One exchange for each round; the tab was closed after it. No real shot of today's enlarged mermaid diagram was sent in round 2; the brief describes it.
