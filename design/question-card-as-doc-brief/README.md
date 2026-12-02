# Question card as doc brief

Claude Design pass on the "As a doc" action of the agent's question card (Mac, iPhone, iPad), 2 Dec 2026, backlog #1549. Canvas "Clubmate · question card as doc": https://claude.ai/artifact/KGDG9cnfUdAUVFNvPXDsB4, chat https://claude.ai/chat/98a5377f-70ee-4cdd-9956-8e4741890cdf (page Today · 2 Dec: real shots + the current boards; page Round 1).

**Status: ruled 2 Dec 2026.** The user picked direction B · Header (the designer's pick) and accepted the designer's answers and words; no refinement round. The ruling and the boards: `design/features/question-card-as-doc/` (`rules.md`, `boards.html`, `R1-B-*`); rejected A and C in its `rounds/`.

- `prompt.md`: the briefs as sent, one paragraph for each round.
- `today/`: real shots. Mac (test-app, Debug build of the main checkout at fa62f9b49, Mate dark, a fake agent reviewing PR #212 with a 2-question card, question 1 answered): `mac-1280-card-dark.jpg`, `mac-930-card-dark.jpg` (the 640 pane), `mac-1280-skipped-record-dark.jpg` (the record after Skip). iPhone and iPad: `iphone-session-dark.jpg`, `ipad11-land-session-dark.jpg`, copied from `design/ask-doc-brief/today/` (30 Nov, other example).
- Canvas seed: board Main (the shots), `Fold-B-Mac` and `Fold-B-Companion` from `design/features/question-card-fold/`, `AskDoc-R4-Mac-Send`, `AskDoc-R4-iPhone`, `AskDoc-R4-iPad` from `design/features/ask-doc/`. Assets: cm.css `/_blob/10b5a80eac480a14a7eaa1496d0fd036`, c.css `/_blob/84eee5716e1f1ff37b319f27cba2ea5d` (copies of the ask doc canvas's, same bytes).
- Fake agent script for the Mac shots: a `prompt` step list with a `session_info_update` title, an `agent_message_chunk` preamble and an `elicitation` (form, two `oneOf` questions with `_custom` Other fields), as in `internal/macui/question_test.go`. The instance ran with `CLUBMATE_AGENTS_COMMAND` = a fakeagent build and `FAKEAGENT_SCRIPT` = the script path, under `env -i`. The pick is `ui.pointer click <session>/elicitation/elicitation-2/f/0#30 s`; Skip is `…/decline`.
- `round-1.html`: round 1 as one page shown to the user (built from `round-1.json` with the four `R1-*.dc.html`, which now live in `design/features/question-card-as-doc/` and its `rounds/`; to build it again, put the four in one folder), with close-ups of each direction at the top (crops of a 3× headless Chrome render).
- `designer-r1.md`: the designer's round 1 reply in full, and its four changes after the pick.
- `canvas.json`: the canvas layout after round 1.
- Round 1 took about 9 minutes; the text-only follow-up about 30 seconds.
