# Round 4 critique: Factory, directions A, B, C

Sources: the six board texts, the spec, vision.md. I rendered a1, c1, d and the phones. Frame names are the designer's.

## Shared by A, B and C (same or almost the same frames)

**Breaks**
1. a1→a2→a3: ↩ moves the user to Agents (⌘1); the way back is ⌥2, and nothing brings them back when the card is written. A PM leaves the Factory at the first step and sees cron, trigger and branch groups.
2. a2/a3: the Analyst alone decides "no architecture changes", so the user's gate is skipped. Only a History line and a dashed chip say so; there is no "make this gate apply" action. The boards have no dev › architect move (vision 18 names it).
3. a3 against a1: "ready for dev" stands in Backlog (a3 History) and in In progress (a1). **Spec gap:** a step names one column, so nothing tells "waits for a free agent" from "an agent works on it".
4. a1: the header says Needs you 2, one card is there; the draft with "Analyst asks" stands in Backlog (against spec 4.3).
5. b: the route row mixes past and plan ("ready for dev › QA → dev · round 1 of 3 › need QA"). It fails at two back edges or a branch (Bugs: can't reproduce › analyst).
6. c1: a rejected architecture can go only to need analyst, but the note is for the Architect. B g2 shows the better flow: the Architect revises in the thread, then the user approves. **Spec gap:** can a gate say "revise" to its own step?
7. c1/c2: the fallback rule differs: A c1 "no fallback: the session protocol is always yours", C a1 "fallback Fable after 1 h", C c1 "except the session protocol". An exception per topic is not in the spec.
8. c2/d "Give it back": no frame shows the card after G, or what happens to the Developer's work when the user then sends it back. **Spec gap** (also: which column, when the card is worked on and waits for the user at once?).
9. d: the cap-hit card has no frame: what can the user do? A Blocked card needs a person but is not in the morning list. Both: **spec gap.**
10. d: "Bugs landed… final gate: none" is under "Settled by fallbacks", but no fallback acted; each night landing would go there. #1420 asks a question answered in a2.
11. d keys: A approves an architecture gate from a list row without the diff; V reverts a commit with one key.
12. e1/e2: "Written boards/bugs.board.json" makes the file look like the truth (spec 5.2: the store is). Not shown: who fills each role on Bugs, a change to a live board (**spec gap:** cards in flight), a trial card. The Board writer added "need sec › ready for dev, cap 2" that the user did not ask for; nothing marks it as an assumption.
13. f2: the retro "proposes" and waits for Keep/Edit/Drop on each Done card; the spec says it updates memory. This is a new approval queue, and no frame shows how the user learns of it. The team retro (spec 4.5) is absent in A and C; B does not say whose memory changes.
14. g: A g1 and B g1 print key letters (G · M · V) on phone rows. No direction shows a board or "what I brought" on the phone.

**Confusing for a PM**
- Tags: "need analyst", "need sec", "need QA · repro" next to "need QA". "need architect · gate · from In progress" on a Needs you card reads "the Architect agent must act", but the user must.
- Words: gate, fallback, back edge, cap, round 1 of 3, final gate: none, draft, requester/reporter, effort high, JSON lines (B e2, C e2), "Fable" with no word that it is a model.
- Two key legends on each card screen; two Needs you (Factory, Agents).

**Not drawn**
- A Backlog task sent to a board (spec 4.2); the result of "Add as a card as it is".
- Making an agent; filling a role with an agent, the user or a model; the participants directory (spec 4.6).
- "My ideas: where they stand" for a requester.
- **Spec gaps:** a usage limit hit at night (Blocked or Needs you?); S step and D done by hand (may the user move a card past a gate?).

## A · Board first
**Breaks:** a1 (rendered): 6 columns at 1280 cut titles to about 10 characters ("Status li…", "Wiki: lin…") and clip the tag line. In progress is a bag of all steps, so a queue at QA is not visible. b: Thread and History show the same moves twice. c1: no card text, no summary from the Architect. c2: the board card has no "decided for you" mark.

**Top 3**
1. Board: Blocked, Waiting for merge and Done become narrow count rails that open on focus. In progress is grouped by step with a count per group. The card line shows a state: queued · working · waits for you.
2. Card: the Analyst transcript inside the card detail (guess: SDUI can host the transcript view), the card's fields fill at the side. Route = the board's main path, current step marked, loop count on the step (↺ 1 of 3). One timeline: the thread with move lines and a "moves only" filter.
3. Gate: card text and the Architect's summary on top; actions Approve, Ask or revise (thread), Send back to…; the rule line of C c1 (who, when, fallback).

## B · Conversation first
**Breaks:** a1→a2: "conversation first", but the first conversation is in another plugin; there are three places to write (feed composer, thread, session). Feed: "Security is reading the timeout path" has the weight of a verdict; the feed asks the user to read every step, against the spec's intent. b/c: the thread view has no card text, attachments or verdicts. d: the same 3 waiting items are in "Needs you" and in "While you were away". e2: a paragraph and 2 JSON lines; the overview at the side still shows Clubmate · development. "Threads you follow" is a new concept.

**Top 3**
1. The feed shows only decisions, moves and questions. One inbox (Needs you, the away log under it); drop "While you were away" and "Threads you follow".
2. The thread gets a pinned card header: text, route, attachments, verdicts.
3. e2: the overview pane shows the new board itself, with the rows of A's tables.

Keep from B: the gate answered in place with "ask first" (c1, g2); "said and did today" (f1); the phone chat.

## C · Process first
**Breaks:** a1: the map is "each step is a column", which the user dropped (vision 19); the ruled Needs you column is a count in the bottom strip. Blocked, Backlog and Done cards are not on the map, so the user always needs two views. c1: the map has no cards; no prototype, thread or card text. c2: the step header says "settled by Fable 03:20" (one card's event) while a different card waits at that gate. d (rendered): two maps of empty boxes; the 3 waiting items are a prose line, not rows; the settled rows have no actions. e2: the strip shows development's counts on the new board, which is off. Back edges are text lines under the map: 5 are readable, 15 are a list (guess).

**Top 3**
1. The map becomes the page "How this board works" (from the board title, and for e2); the columns are home.
2. e2: a check list of steps, moves and gates, each marked "from your words: …" or "my assumption", assumptions first. A trial card walks the map before "Switch it on". JSON only under Export.
3. d: use A's list. Phone: keep the dots, "The rule" and the named send-back button; add "Open the full diff".

## Pick
A as home, with: C's map and "from your words" for setup and check; B's gate (ask or revise before the verdict) and phone chat; In progress grouped by step. Reason: the user's rulings (simple columns, steps as tags, own Needs you column, "like Trello") describe A. C as home goes back to "step = column". B's feed makes the user read each step, which the spec wants to end. This agrees with the designer's pick; my additions are the transcript inside the Factory, the grouped In progress and "revise".

## Questions for the user
1. The Analyst conversation: (a) inside the Factory, in the card, same transcript view [recommended]; (b) a switch to Agents, as drawn.
2. A gate "no": (a) add "revise": the step's own agent reworks with my notes, and I can ask in the thread first [recommended]; (b) only send back to an earlier step, as in the spec.
3. Retro changes to memory: (a) apply at once, marked new, with undo [recommended, the spec's text]; (b) wait for Keep/Edit/Drop; (c) notes apply at once, changes to instructions wait.
4. Blocked and cap-hit cards: (a) in the morning list as a group "Broken", with choices (more rounds, take by hand, to the Analyst, won't do) [recommended]; (b) only in the board's columns.
