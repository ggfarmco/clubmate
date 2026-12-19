Round 4, improvement pass. A UX critic (Fable) reviewed the six r4 boards against the spec. Improve all three directions once, in place on page r4 (same six boards, keep A, B and C as separate directions: the user picks). Do not merge them into one. Fix these.

SHARED (all three):
1. Analyst flow (a): ↩ on a draft card throws the user into Agents (⌘1) with no way back when the card is written. Keep it a normal session, but show the transcript inside the card detail on the Factory screen (same transcript view; "Open in Agents" stays as a link), and the card's fields filling at the side as the Analyst writes them.
2. A skipped gate (a2/a3: the Analyst decides "no architecture changes"): add a visible "make this gate apply" action on the card. Also draw the dev › architect back move (the user named it).
3. Card state: a step names one column, so "ready for dev" reads the same whether it waits for a free agent or an agent works on it. Show a state on the card line: queued · working · waits for you.
4. Needs you: the draft where the Analyst asks the user stands in Needs you, not in Backlog; the header count matches the column.
5. Route: show the board's main path with the current step marked and the loop count on the step (↺ 1 of 3), not a row that mixes past and plan. It must hold two back edges and the Bugs branch (can't reproduce › analyst).
6. Gate "no": besides "Send back to…", add "Revise": the step's own agent (the Architect) reworks with my notes, and I can ask in the thread first (B's g2 flow). Mark it as an option for the user to rule on.
7. One fallback rule per gate, the same in every direction (who decides, when it applies, fallback after N min); drop "except the session protocol" exceptions.
8. After "Give it back" (G): draw the card after it (where it stands, the agent's answer kept until mine, what happens to work built on it).
9. Morning list: add a group "Broken" (Blocked and round-cap cards) with choices: more rounds, take by hand, to the Analyst, won't do. A landing with final gate "none" is not "settled by a fallback": list it as "Landed while you were away" with Revert. A approve and V revert from a list row need the diff first (open the card), not one key.
10. Board setup (e): the store is the truth, JSON is only Export: do not say "Written boards/bugs.board.json". Show who fills each role on the new board, a check list where each step, move and gate is marked "from your words: …" or "my assumption" (assumptions first), and a trial card that walks the route before "Switch it on".
11. Retro (f2): the spec says the retro updates memory. Draw it applied at once, the new notes marked new, with Undo per note; also the team retro. Show how the user learns that a retro ran.
12. Phone: no key letters on phone rows. Add "what I brought" (my ideas and where they stand) and a board summary.
13. Words for a PM: tags read as the role's state ("Architect · waits for your approval", not "need architect · gate · from In progress"); say "Fable (model)"; hide caps, rounds, effort and JSON from the PM's default view. One key legend per screen.
14. Not drawn yet: a Backlog task sent to a board; making an agent and filling a role with an agent, the user or a model.

A · BOARD FIRST: at 1280, six columns cut titles to about 10 characters. Make Blocked, Waiting for merge and Done narrow count rails that open on focus; group In progress by step with a count per group (a queue at QA shows). One timeline in the card: the thread with move lines and a "moves only" filter (Thread and History now repeat each other). Gate frame: card text and the Architect's summary on top; actions Approve, Ask or revise, Send back to…; the rule line (who, when, fallback). Board card: a "decided for you" mark.

B · CONVERSATION FIRST: the feed shows only decisions, moves and questions (not "Security is reading the timeout path"). One inbox: Needs you, the away log under it; drop "While you were away" as a second list and drop "Threads you follow". The thread gets a pinned card header: text, route, attachments, verdicts. e2: the overview pane shows the new board itself (not Clubmate · development). Keep the gate answered in place with "ask first", "said and did today", and the phone chat.

C · PROCESS FIRST: the map must not be "each step is a column" (the user dropped that). Keep the map as the page "How this board works" (opened from the board title, and the home of setup and checking); the columns are home, with the ruled Needs you column. c1: put cards, the prototype, the thread and card text in the gate frame. c2: the step header must not show one card's event while another card waits there. d: use a list with rows and actions, not empty map boxes and a prose line. e2: the strip shows the new board's own counts. Show how 15 back edges read (not only 5).

In your reply: what you changed per direction, your pick now with a reason, and anything from this list you did not do and why.
