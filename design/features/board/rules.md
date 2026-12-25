# Factory · rules (Claude Design final set, 19 Dec 2026)

Mac (Factory screen, plus one group in Agents), iPhone and iPad (Companion, SDUI). Not built. Spec: `clubmate-notes/superpowers/specs/2026-12-19-factory-design.md` (§ 4.10 holds the user's rulings on the design). This file is what a builder draws from; where it and the spec disagree, the spec's model wins and this file's look wins.

Canvas "Clubmate · Board" (page `r5 · final`). Rounds 1–4 and their prompts: `r1/`…`r4/`, `design/board-brief/`. The user's answers to round 4, word for word: `r4/rulings.md`.

## Boards

`r5/dir-final.html` (for `<cm-board>`) builds both: `node scripts/design/boards-page/build.mjs design/features/board/r5 design/system/assets design/features/board/r5/dir-final.json <out.html>`.

| Board | Shows |
|---|---|
| `r5/r5-F1` | a1 a raw idea · a2 the Analyst inside the card, and the same session in Agents · a3 the card and its route · b a back edge and the thread · c1 a gate for you, its two sheets · c2 settled by the fallback · c3 given back · c4 moved past a gate by hand · d the morning after, and 02:30 under the usage limit · a Backlog task sent to a board |
| `r5/r5-F2` | e1–e3 a board set up by talking, checked, trial card, switched on · e4 a live board changed · e5 15 back moves · e6 the team, filling a role, a new agent · f1 a profile · f2 after a retro · g1–g6 the iPhone |

Checks: a UX critique by Fable on round 4 (`r4/fable-critique-pass1.md`), one P0/P1 check by Fable on the final set (`r5/fable-check.md`: no P0, 13 P1, all fixed in the set).

## Words on screen

Factory (the plugin and screen) · board (one process) · column · step (shown as the role's name and its state) · gate · fallback · team · agent (a member of the team) · session (the hands-on tool in Agents) · thread · route. Show "Fable (model)", never a bare model name for a participant; the label of a wait has the bare name (`Fable decides at 06:32`). A PM never sees caps, rounds, effort or JSON by default.

## One look (the user's rulings of 22 Dec 2026, card #44)

This section wins over all text below and over older frames. Source: `clubmate-notes/design-consistency/2026-12-22/rulings.md`, pictures `ask.html` beside it. The same action looks and works close to the same on the Mac, the iPhone and the iPad.

1. **Answer.** One question with one choice: a press or ⌥1–⌥9 answers at once, in the chat, the decision flow, the card page and on the phone. Send is only for several questions, a check list and a typed answer.
2. **Who decides.** A row and a tile always say the question (`Merge into main?`, `Move to Developer: plan?`). A label stands beside it only when there is more to say (frames: card #23, table 07; `Fable` is a model or an agent):

   | When | Label |
   |---|---|
   | somebody else decides if the user does not answer | `Fable decides at 06:32` |
   | that one is at its usage limit | `Fable decides at 07:00`, the time the limit is back; not known: `Fable decides after its usage limit` |
   | that one decides now | `Fable is deciding` |
   | the user's question stops the clock | `Waits for the agent to answer you`; the time left is on the decision page |
   | only the user decides, also after a take-back | none |

   The decision page says `Only you decide`, with the reason (`You took it back from Fable`). Frame 07 draws this reason on a tile too: not built, by this ruling.
3. **After an answer** the row stays in its place, pale, with the word of what the user did (`Approved`, `Sent back`, `Answered`, `Closed`, `Kept`). The count goes down at once. The row goes when the user leaves the list. A page pushed from the list does not leave it: Back shows the pale row. Another place, or closing the bell, leaves it. This is for a list that the user opens and leaves (Needs you, the Inbox, the bell), not for a sidebar, which is always on screen.
4. **Stuck** is the one word for what broke or stands: groups, the sidebar, pushes. The reason stands beside it: `Stuck · checks failed twice`. The board column that holds it is **Blocked** (23 Dec 2026, card #50), since a card that waits for another card stands there too and nothing is wrong with it. Stuck replaces Blocked or out of rounds, Broken, Broken or stopped. Ids that exist stay as they are (for example the kind `blocked`, the group `broken`, fields, command arguments, the stored column title): phones with a store build read them.
5. **Tile.** A card that needs the user starts with the question, then `#N` and the title, who asks and the rule of the wait, and ends with one action word (card #59). A stuck card has its reason. Any other card: one extra line under the state, the first there is: why the card stands (then it is the state line itself), what the agent says it does now, the marks, the branch it lands in when it is not the board's base, the Mac it runs on. The rest, also who brought it, is in the tooltip and on the card page. The Go plugin picks the line.
6. **Closing a card** is a question like the others: the heading `Close this card?`, the agent's reason, `Close #14` and `Keep and restart`, a field for a note under them. No frame.
7. **Thread on the iPhone and the iPad.** The field is always at the bottom, with a line that says who gets the text. Edit and the other actions are in •••. There is no Thread button at the top.
8. **Words.** `Needs you`, `Open card`, `Show all`, `Work`; `Next` and `Send`, also under a Russian question (since 23 Dec 2026, card #51: all text from the code is English); `Apply` in a form of the board, `Save` in an agent's profile. A change that an agent proposes stands in a card `This change waits until you switch it on` with who and when (`From the Board writer, 14:20`).

- Not in main yet, backlog #2410 brings it and deletes this line: the pale row of an approval or an answer on the Mac's Needs you page.

## r7 · the user's rulings of 21 Dec 2026 (r7 wins where the text below disagrees)

Source: `r7/rulings.md`, `r7/designer-reply-final.md`. The built text is in `docs/factory.md`.

- **Navigation.** One history per workspace. A place (Needs you, a board from the sidebar) starts it; the board's views (Board, Team, Workflow, Journal; Workflow was "How it works" until the user's ruling of 21 Dec: the name did not say what the page holds) replace each other, with the control on the board page and ⇧B/⇧T/⇧W/⇧J; a card, a gate or a profile push. Back (the Mac button `‹ Name`, Esc, ⌘[) goes to the page before; a page that no longer exists is skipped. A card opened from Agents or the bell goes back to its board (Needs you when it waits for the user).
- **Board.** A column with no card is a rail, Done always; with both kinds it has the groups Stuck, first, and Waiting for a card. "Accepts cards from automation" shows its limit once (`3 of 5 today`, `up to 5 a day`) in the menu entry Cards from automation.
- **Rows.** (Card #59.) A Needs you row has the question first with the action word at the right (`Answer`, `Decide`, `Chat`, `Open`), then `#N title` and, when somebody else can decide, who and when: `Merge into main? · Fable decides at 06:32`.
- **Fallback.** A gate and a gate card say who decides without the user and when, in the labels of § One look 2; when only the user decides, only the decision page says so. When the fallback's model does not run here the runtime's default decides and the request, the gate, the card and the timeline say `Fable not available · Opus decided`; with no usable runtime the card waits for the user and says why. The names come from the run and are stored.
- **Gate page.** (Card #59.) One narrow column: who decides, the question, what you decide on, the summary with folded headings, then rows to the Description and the Timeline and the queue. Pinned at the bottom: one line that says what a press starts, and one main button. Ask in thread and Send back are dialogs on the Mac. Only an open Ask shows `paused`; the user's own question reads `open, no answer yet`. A gate step with no post of its own shows the summary the card arrived with and who wrote it.
- **Card page.** (Card #26, 23 Dec 2026; frames `build/factory-design/card-26/final.html`, variant A; changed by card #59, 24 Dec 2026, frames `build/factory-design/card-59/final.html`.) One main column of at most 720 pt in the centre: one line that says what the session does or what the card waits for, then the question or the gate, then the card. At the right the route, time and spend, or the session in their place on ⌘B; the session is hidden at first and only the user opens and closes it. The title stands once, in the body; the header has the number, the state and ••• (card #59). Timeline, Description and All steps are pages of their own. A question stands first and whole: the full text, the options with their descriptions, Other; never one cut line and a bare field (the user, 21 Dec: it was not clear what the question was). A pick never sends, Send does, also for one question with one list (card #59, in place of card #44). Several questions show how many there are, one is open, and the button is Next. On the phone the thread field is always at the bottom with a line that says where the text goes, and the page's actions are in •••. A new block of the page goes into the main column. The session beside the card is the one that asks; its chat says "answer on the card" and does not repeat the question (the user, 21 Dec). The reason the card came back stands above the card's text. A step whose title differs from its role reads `Merge · Requester`. Posts wrap whole.
- **A question in a doc.** (Card #40, 23 Dec 2026; frames `build/factory-design/card-40/final.html`.) Ask in a doc stands at the right of the question's heading (⌥D), on the phone under it. While the agent writes, the card works; while the doc waits, the block has its title, how many are answered and one main button, Open the doc; the 5 s after Send have Undo and Send now; with no doc the block has Ask again and Answer here. The doc opens as a page of the Factory and Back returns to the card. An expert's doc has the same block in the same place, above the panel Opinions, and the first line names the expert (no frame shows this). The states are in `docs/factory.md` § Screen. The phone has a clock in the line in place of the ring of the frames.
- **Morning list** (gone on 23 Dec 2026 with the row and the button for an absence: the user finds them strange, and Clubmate sees an absence itself; While you were away in Agents takes its place, `design/features/while-away/architecture.md`; the sidebar keeps only Stuck, one row per board, which opens the board at its Blocked column). The group is `Stuck`. Empty groups are not drawn. The four choices stand under the picked row, Won't do last, faint, with `Archives the card`, not danger. The key line follows the picked row.
- **Needs you.** Oldest first. On the Mac the picked card's preview stands beside the list (Tab moves between them); the phone shows the list.
- **Retro notes.** Applied at once with Keep and Undo; no Accept.
- **Card width.** The card keeps the main area; the column at its right is 392 pt, or as wide as the user dragged it (320 pt at least), the same for the route and the session. Under 560 pt for the card the route folds into the main column and the session slides over the card. (Replaces the 40% rule of r7, card #26.)

## The Factory screen (Mac, its own dock slot)

**Sidebar.** (Card #59.) Filter cards (`/`) · Needs you (count) · Stuck (count, only while a card is stuck) · Daily retro · Boards (a row each, no count) · New board · Open a team link. New card is the + of the screen title (⌘N), with no row (card #60). No agents in the sidebar (user ruling: "very strange"), and no card: a wait stands once, on Needs you.

**Board header.** The board name; Board · Team · Workflow · Journal (⇧B ⇧T ⇧W ⇧J); •••. No team line (card #59): who works on what is on Team.

**Columns (home).** From the board's template: Needs you · Backlog · In progress · Blocked · Waiting for merge · Done (Archive is not on screen).
- Needs you: the ruled column. A tile starts with the question (`Merge into main?`); the label of § One look 2 (`Fable decides at 06:32`) stands under the title only when there is one and is never cut; the action word stands at the end.
- In progress: no groups (card #59); each tile says its step.
- An empty column, Waiting for merge without a pull request, and Done: narrow rails with a count (`1 Blocked`, `12 Done`); a rail opens when the column cursor moves onto it.
- A card is its title (two lines at most) with `#id`, its state and at most one extra line; its height does not depend on the number of steps of the board.
  - **State.** `Role · state` in one line (the question when the card waits for the user's approval), with the place at the right; when they do not fit, the role with the place, then the state on the next line. A state with a reason (stuck, queued for somebody) has the full width, two lines at most, no place and no extra line. An error stands first in its reason (`Stuck · You've hit your individual spend limit`), without the words of the program around it.
  - **Place.** The main route only: dots for 2 to 8 steps, `Step 8/14` from 9; nothing on a branch, on a board of one step, for Done and Won't do.
  - **One extra line,** the first there is: what the agent says it does now, the marks, the branch it lands in when it is not the board's base, the Mac it runs on, who brought it. The rest stands in the tooltip and on the card page.
  - The tooltip and VoiceOver have everything in full. The phone and the iPad draw the same lines, with no place, and have no limits at the accessibility text sizes.

**Card line states** (the plugin sends the state; the client never derives it):

| State | Text | Tone | Column |
|---|---|---|---|
| queued | `Developer · queued`; who it waits for: `Queued · Dev-1 busy with #28 on Checkout`, `Queued for Dev-1, who did Plan, busy with #28` | none | its step's column |
| working | `QA · working` | none | its step's column |
| asks you | `Analyst · asks you` | warning | Needs you |
| needs your approval | `Merge into main?`, `Move to Developer: plan?`; a person who watches the board reads `Architect · waits for Alex` | warning | Needs you |
| waits for the limit | `QA · waits for the limit · back 04:00` | none | stays on its step; not Stuck, not Needs you |
| waits for a card | `Waits for #39 · QA`, `Waits for #39 · needs you`, `Waits for 3 cards`; approved: `Approved · waits for #16 and #25` | none | Blocked, group Waiting for a card; not Needs you, not in the count Stuck |
| blocked | `Stuck · checks failed twice` | danger | Blocked, group Stuck; group Stuck on While you were away |
| past the round cap | `Stuck · QA out of rounds` | danger | Needs you, so the Blocked column does not count it; group Stuck on While you were away |

Marks (after the state, faint, never a tone): `decided for you` (a fallback decided a gate of this card), `skipped by hand`, `draft`.

**Needs you counts** match on every place: the column, the board row, "Needs you · all boards", the status line, the phone.

## A card

Opened with ↩. Left: the transcript (the card's session) or the thread; right: the side column. Tab moves the keys between them. Y and O work only while the side column has the keys (in the transcript `y` stays Allow once).

- **Analyst draft (a1, a2).** ⌘N opens the sheet "New card": the text, then Talk to Analyst / Add card (⌘↩); Esc closes it. The draft stands in Needs you (`Analyst · asks you`) while the Analyst asks. The transcript is the same transcript view as Agents; the side column (Title, Text, Accept when, Board, Now in, Route) fills as the Analyst writes. "Open in Agents" (O).
- **Route.** The board's main path, top to bottom: done steps, `here`, ahead; a skipped gate shows `skipped by the Analyst: …` with "Make this gate apply" (Y), or `skipped by hand · you, 12:02`; a step that work came back to shows `↺ 1` (the PM view) or `↺ 1 of 3`.
- **Timeline.** One list: the thread with the moves in it (`12:02 · you moved it to merge · Security gate skipped by hand`). It is a page of its own (F on the card); F there shows moves only. @ mentions a role or an agent; a mention wakes it. A session outside the card may @ too (ask-6): the post is a thread entry `from ‹session›` in the Factory's store (never the hub), the wake counts against the card's round cap, and the woken agent answers in the thread only.

## Gates

**Gate page (c1).** From a Needs you card. The rule on top (`decides: you · applies when the card changes the architecture · if you don't answer for 60 min: Fable (model)`), every card at this gate, then the picked card: text, the Architect's summary, the diff and the sketch, the thread. Actions: Approve (A), Discuss (C, card #47), Ask in thread (Q), Send back (B).
- **Ask:** the line says who gets the question; Ask (⌘↩) sends it and the card stays. The fallback timer stops until the agent answers: `Timer paused · 42 min left, then Opus decides`. Another pass by the same step is a return to that step (card #39).
- **Send back:** pick a step (⌥1–⌥9; each shows the agent and the route back), a note, Send back to ‹step› (⌘↩). From the final gate also the last code step and earlier steps. Esc closes either form.

**Settled by the fallback (c2).** The card carries `decided for you`; the gate row reads `Fable (model) approved at 04:20 · you were away`. Actions: Give it back to me (G), Mark read (M).

**Given back (c3).** The gate opens again for the user: the page says `Only you decide` and `You took it back from Fable`; a row and a tile have no label. The work built on the fallback's verdict goes on; it is redone only if the user then revises or sends back.

**Moved past a gate by hand (c4).** S on a card: "Move to step"; picking a step past a gate warns "This passes a gate. The history will say “skipped by hand”, and the gate on the route stays marked." Agents may not do this (spec § 4.10).

## The morning after (d)

The away line, then four groups and one line:
1. **Needs you:** the Needs you cards of all boards, oldest first.
2. **Stuck:** blocked cards and cards past their round cap. Actions: More rounds (⌥1), Take it by hand (⌥2), To the Analyst (⌥3), Won't do (W).
3. **Settled by fallbacks:** Give it back to me (G), Mark read (M).
4. **Landed while you were away** (a board whose last gate is none, e.g. `05:10 · final gate: none, checks passed`): Open to revert (the card, its diff, then Revert), Mark read; no one-key revert.
5. One line: `Stood because of the limit · 2 cards · 01:40–04:00 · went on by themselves`.

Under the usage limit (02:30) the Needs you cards read `Fable decides at 04:00`, or `Fable decides after its usage limit` when the end is not known; no fallback decides before the limit comes back.

## Workflow (⇧W, e1–e5)

A board is set up by talking to the Board writer (a normal session, "New board… (talk it through)"). The page shows the board the store holds (JSON is only Export, ⇧E):
- who fills each role (an agent, you, or a model);
- every step, move and gate marked `from your words: …` or `my assumption`, assumptions first;
- T runs a trial card along the route; C asks the Board writer to change it; ⌘↩ switches the board on.
- 15 back moves read as groups: each step counts the moves that come back into it.
- **A big board** (more than 16 steps or 32 moves; card #34, approved 22 Dec) draws only the main path, numbered, with the side steps in trays under it. From a gate the path goes where an approval sends the card. The other moves are words (`also to step 7`, `back: 7 in, 1 out`). All lines at once would tangle.
- **The page is a list** (card #59): numbered steps with who does it and how many cards stand there, and beside it the picked step with its cards, its worker and where it leads. The picture is on ⇧Z or in •••; the settings are in •••. What follows is about the picture.
- **A click picks a step, on every board**: the picture shows its moves, the column (big board) or the strip under the picture (small board, narrow window) names them, the rest fades, no card moves. The form of the role is on ↩ and on Change who does it.
- A small board with nothing picked looks as before.
- **The phone** has the same path as a list: a tap on a step of a big board opens its moves in place, and the steps beside the path are one row that opens. A step says who does it without the runtime, and other steps by their titles.

**A change to a live board (e4).** Before switch-on: what changes, assumptions first, and what happens to each card on the board now. After: each card ends its current step under the old rules, its next move uses the new ones; the agent on the card gets a thread message `Board changed: Security step added after QA for every fix; applies from your next move` (the user's note: through the messaging hub); a card whose step was removed goes to Needs you and asks where to go.

## Team, agents, profile (e6, f1, f2)

- **Team page (⇧T):** (card #59, in place of design A of card #5) a table with a row per role: Role, Who does it, Now. A role opens its page (Now, Steps, Instructions; who does it, the experts, who decides after it), an agent opens its own. Agents without a role here come last. One button, Add. The form is a draft with check boxes (agents) and radio marks (you, a model, nobody), a sentence that says what will happen, and Apply. N makes a new agent (form: Tab next field, ⌘↩ make, Esc cancel).
- **Profile (f1):** `Team / Developer`; name, roles, agent and model, effort, standing instructions, steps it takes, cards at once, who takes over (Choose who takes over), knowledge links (wiki), memory notes with date and source (`retro #1407`). E edit, N add a note, ↩ edit a note, R run a retro now, Esc back to the team.
- **Retro (f2):** one retro a day, at night, in which the agents discuss the day's cards as a team, then a cleanup of all lessons (card #58, 24 Dec 2026; boards in `design/features/day-retro/`). It takes the place of the team retro of each done card; the user can still start one retro for a card or an agent (R on the profile), and the rest of this rule is about that one. Applied at once. New notes are marked `new` with Undo (U) each; the team retro is on top; one notification: `Retro on Test reliability under load changed 3 notes · Developer 2 new · QA 1 new`; a line in the card's timeline. The retro runs as a step session: that line and each note's source (`retro #1407`) open its transcript (ask-6).
- **Journal (ask-6, v1):** a read-only board page of all threads, moves, verdicts and retros, filtered by agent, card and kind (e.g. back moves only). It reads stored data; it adds no rule and no chat surface. Its key is left to the builder, checked against `docs/shortcuts.md`.

## In Agents (the same session, not a copy)

Changed by the round 6 ruling (ask-6, `integration.md`): no "Factory cards" group (the r5 board `a2 · The same session in Agents` is replaced). A card session stays in its worktree group with a chip on its row (`#1407 · QA step`); its header names the card, the step and the board, with "Back to the card" (⌘[); in an aside, ask page, run or gate page ⌘[ goes back innermost first. Needs you is one list: the Factory hands each card in as an entry; a card whose session asks counts once, the session row reads `↑ asks` under the card. All of this is *local executor only*: a card that runs elsewhere has no row on this Mac and reads `runs on ‹Mac›`. The rest of Clubmate (bell, nvim, cron, triggers, graphs, hub, backlog, wiki, the Journal): `integration.md`.

## Backlog

F on a task: send it to a board (pick the board; it enters at the board's first step).

## Phone (iPhone, iPad: the same SDUI screen)

- g1 first screen: Needs you (count), Daily retro, the boards with what works there (card #59); the cards that wait and the stuck ones stand on the page Needs you. No key letters on phone rows.
- A question is picked, then sent (card #59).
- Stuck opens its list with the four choices; Decided for you opens a list with Give it back to me, Mark read, See the diff, then revert.
- A gate: the rule, the summary, Approve, Ask, Send back.
- New idea by voice: the dictated text goes to the Analyst as a draft card.

## Keys

Checked against `docs/shortcuts.md` (19 Dec 2026). Plain letters work only while a Factory pane has the keys. None of ⌘J, ⌘R, ⌥⌘A is used; ⌘1…⌘9 stay the dock slots. No page prints a key and no page has a key line (card #59): the key is in ⌘/, in the tooltip and in the menu entry, all from the list that the handler uses. `docs/shortcuts.md` has every key; the table names the main ones.

| Where | Keys |
|---|---|
| Board | j k card · h l column (rails open on focus) · ↩ open · Esc back · / filter · ⌘N new card (⌘↩ adds it) · ⇧W workflow · ⇧T the team · I Needs you across boards · [ ] previous / next board |
| Card | D done · E edit · S move to a step (past a gate too) · P priority · W won't do · T thread · F timeline (there: moves only) · ⌥1–⌥9 pick an answer, ⌘↩ send · @ mention · ⌘B the session beside the card · Y make a skipped gate apply · O open in Agents |
| Card with parts | j k part · ↩ open the part or the finished parts · ⌘↩ try the picked blocked part again; on the page of a part: ⌘↩ try again · W leave it out |
| Gate | A approve · Q ask · B send back · ⇧Q ask again · forms: ⌘↩ ask or send back, ⌥1–⌥9 pick a step, Esc close |
| Morning list (now While you were away in Agents, without M: ⇧M marks all read) | G give it back to me · M mark read · Stuck: ⌥1 more rounds, ⌥2 take it by hand, ⌥3 to the Analyst, W won't do |
| Workflow | j k step · Tab the rows of the step · ↩ open · ⇧Z the picture · T check the change · C change (asks the Board writer) · M merge settings · B branches · ⌘↩ switch it on · ⇧E export · Esc the board |
| Team | j k move · ↩ open the role or the agent · C change who has the role · E instructions · N new agent · R new role · P invite a person; form of a role: j k, ↩ check, ⌘↩ apply, Esc cancel |
| Profile | E edit · N add a note · ↩ edit a note · U undo a new note · R run a retro now · Esc back |
| Backlog | F send the task to a board |
| Agents | ⌘[ back to the card (on a card session's page; local executor only) |
| Everywhere | ⌥⌘J the decision flow: gates, stops and questions of cards among the other requests · ⌃⌘J next that needs you: one queue of sessions and cards, oldest first; a card opens on the Factory · ⌘/ all keys |

Notes for the builder: D E S P W keep Backlog's meanings on a card. ⌥1–⌥3 on a Stuck row follow the card-option pattern of Agents' cards. Every key goes into `docs/shortcuts.md` in the commit that binds it (a Factory section, the Backlog F row, the Agents ⌘[ row, the ⌃⌘J row).

## Time (r8)

- The card shows `Waited for you`, `Work`, `Other pauses` and `Not recorded separately`, in this order, with a glyph that is the bar's shape: outline, strong solid, thin line, muted solid. The kinds differ by shape, not only by colour. A total never stands without the wait for the user when it has one.
- Time that was not recorded is never called work.
- The route shows a step's time and visits; only the current step and the final gate show their parts at once, a closed step says them in one line when it has more than one kind or was only a wait for the user. Two or more steps in a row that the card did not visit fold into `4 steps not visited`.
- The Journal's picture has one row per step and one line per card, all lines equal until the user picks one; the picked one takes the accent and the others fade. Quiet gaps are cut out of the axis and named under it. It folds with H and the list of lines stays.
- The iPhone has the step names in a column of their own and no drag: a tap picks a step and the nearest card. The iPad has the Mac's picture, a tap picks a visit and a card's row opens the card.
- Differs from the frames: the tab reads `Workflow` (renamed after the frames), and a closed step with more kinds has its one line, which the frames do not draw; the rows of a store-build phone say `Landing` with its time but without the hours (`10:51–11:44`) that the frame draws.

## Spend (r9, card #6, yes of the user on 21 Dec)

- Time and spend are one picture: the cost stands in columns beside the time, never in a second list of the same steps.
- The words are `at API rates`, `usage`, `share`; no word reads like a bill. A dollar amount never stands as the only number when the week's part or the shares are known.
- What was not reported is said in words and the total says `at least`. A share is never shown for spend with a hole in it.
- Percents are strong and dollars muted when both are there; without shares the dollars are strong.
- The total of the period counts finished cards; open cards stand under it. Cards from before a change of how cards work are not compared: a line says from when and why.
- The iPhone has the group bars, a row per card and only the share in the column beside the chart; the picked step has the numbers of each visit. The iPad has the Mac's table.
- Differs from the frames: no period picker with a card filter; `Codex … Claude only` lines stand under the table, not between its rows; the column says `Share · finished cards` on every client.

## Parts (r10, card #16, yes of the user on 22 Dec)

- The user sees one card. Its parts live inside it, in one section above the time; no list, column or count shows a part as a card.
- What needs the user is on top, then what is not finished, then one row for all finished parts, then the parts that were left out. A card that was not cut looks as before.
- Each part that is not finished says who works on it or what it waits for. The state is words; the shape of the mark at the left differs too, not only its colour.
- Two numbers at the right: lines planned and lines written. Over 3,000 the reason stands under them; nothing is asked of the user for it.
- The buttons stand in the row of the part that asks or is blocked. The keys are printed only on the row under the cursor.
- Leaving a part out and moving a card in parts say before the press what stops and what happens next.
- After the code step the section folds to one line.
- Differs from the frames: the facts of a part's page have their name above the text, not in a column beside it; the page of a part keeps its own time and spend.

## Experts (r11, card #32, yes of the user on 22 Dec)

- The words are Experts and vote; no screen says council or committee. The words of an opinion are Agrees, Has remarks and Against; Against stands first and has more lines.
- While experts work, nobody's opinion is shown to another expert, but the user reads each as it comes. The line above the panel says what the card waits for and since when.
- A missing opinion is said with its reason, never left out of the list. "Left out by the Analyst" and "left out by you" are two different words.
- The price stands beside the choice, before Apply: sessions for each card, now and then, and whose limits they use. The effects on cards that are there now stand under it.
- "What a vote does" is written out for the chosen rule and number of voters, with the case where the user still decides.
- A card tile gets at most one more line.
- Differs from the frames: the two forms open beside the Team table, where the form of a role is, not beside the route (the step panel of card #34 is not there yet), so X and G work in the form of a role; other voters are ticked in a list, not in a menu; warnings about a role stand under the list, not in its row; "What a vote does" is one line for each case, not two columns; an agent's change says "an agent", not which one; the page of a card keeps its one column until card #44.

## Fields the plugin sends (each client renders them; none derives them)

The Factory plugin decides every meaning below once (CLAUDE.md: needs you and grouping are decided in the Go plugin). Names are the builder's; these are the facts each client needs.

| Field | Where it shows |
|---|---|
| card `column`, `step` (role), `state` (queued, working, asksYou, waitsForApproval, waitsForLimit, blocked, capReached), `limitBack` (time) | card line, column, In progress group |
| card `needsYou` | Needs you column and every count; ⌃⌘J queue |
| card `fallback`: who, `deadline`, `paused`, `waitsForLimit`, or none; `givenBack` | the time chip and the gate footer |
| card `marks`: decidedForYou, skippedByHand (who, when, gate), draft | card line, route, timeline |
| card `route`: per step done / here / ahead / skipped (by whom, why) / skippedByHand, `loops` and `cap` | route in the card, dots, phone |
| card `timeline`: thread posts and moves, each with who, when, why | timeline, F filter |
| board `columns` with counts, In progress `groups` with counts and queued counts, `team` line (role, filler, state) | board header and columns |
| board check: items with `source` (fromYourWords text, or assumption), `trial` result, live-change impact per card | Workflow |
| agent: profile fields, memory notes (date, source, `new`), retro result | profile, notification |
| session `card` (board, card id, title, step) in `agents.sessions`, from the local executor | the chip on the Agents row, the header, "Back to the card" |
| Needs you entries: a card as an entry with no session, its home plugin | the one list: status line, decision flow, ⌃⌘J, bell pin, phone, push escalation, the Factory's dock dot |

A store-build phone must keep working: add fields and SDUI nodes, never rename or remove (`docs/remote.md` § Compatibility with store builds).

## Left to the builder

- The look of the gate sheets on the iPhone (drawn only on the Mac).
- The iPad layout: the SDUI screen as the iPhone's, wider; not drawn.
- A PM view on the Mac comes with multiplayer (spec § 4.10): until then the Mac shows `↺ 1 of 3`.
- The designer fixed a stylesheet clash (white field labels) in r4 and r5 only; r2 and r3 boards keep it.
