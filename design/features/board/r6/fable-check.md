# Round 6 check (Fable): how the Factory fits Clubmate

Checked against the docs and the code. No direction moves the Mac from background work. `factory.*` topics are valid for triggers (owner `plugin:factory`) when each payload has `workspace`.

Added frame (user): the Factory talks to its executor through one seam. Today the executor is the local agents plugin; later it can be another Mac or a server. The seam I assume: start a step · deliver a message (wake or not) · asks / answer · step result · transcript · diff · land result · capacity.

## 1. P0 / P1

**All directions**
- **P0 · frame 2, "6 need you".** The count has no owner. Today the count, the popover, ⌃⌘J (`agents.needs`), the bell pin, the phone list and the push escalation read one list of the agents plugin. With a second list, the Mac must add them (CLAUDE.md forbids), and a Factory gate's push is never held, escalated or withdrawn (`remote.md` § Escalation knows only sessions, `gt_`, `gr_`). Fix: the Factory decides, then hands each card to the Mac's one list as an entry with no session in it (as `kind: run`, `kind: gate`). Draw the asking session's row as "↑ asks", counted once. Store phone: a plain row with "Answer on the Mac"; no new `pendingSummary.kind` value (strict enum in builds 1.0, 1.1).
- **P1 · executor tie, Needs you (spec § 4.8).** "The Factory moves the card when the agents plugin sets `needsYou` on its session" makes a Factory rule read the local plugin. Fix: the executor reports "asks" (question or permission, with a request id) through the seam; the answer goes back the same way.
- **P1 · bell frame.** "Fable approved…" and "landed" are also in the morning list with Mark read: two read states. Card sessions are top-level, so each step end also posts "Finished" with a push. Fix: the bell gets what waits for you and one row "While you were away: 2 settled, 1 landed" that opens the morning list; step ends post nothing.
- **P1 · seams row "Cron: not linked" (A, B).** `factory_card_new` must be agent-visible for the Analyst, so a session that a cron job or a trigger starts can call it on day 1. Fix: draw the board setting "accepts cards from automation" (off by default, with a cap) and the card line "brought by ‹participant› · from cron ‹job›" (a participant address, not a session id).
- **P1 · executor tie, the card's transcript and "Open in Agents" (r5, all).** A card page that shows the Agents transcript by a local session id has no source for a remote card. Fix: the transcript node takes its source from the executor; "Open in Agents" (O), the chip, the group and ⌘[ are marked "local executor only"; a remote card reads "runs on ‹Mac›".

**A**
- **P1 · frame 4.** "Open review, as today" does not exist: the header button went on 6 Dec; "Full diff" shows one turn, not the card's diff. Fix: "Review in nvim" on the card (`editor-nvim.diffview {cwd, base}`, a user call that exists).
- **P1 · hub row.** A board change reaches a session only "when it starts or resumes"; the user ruled that the working agent is told (spec § 4.10). Fix: deliver it during the run, drawn as B frame 3.

**B (and C)**
- **P1 · executor tie, "a card thread is a hub channel".** The hub is in the agents plugin: only local member sessions post (`hub.go` `hubCaller`), the Factory and the user cannot, card sessions share no `family` channel, and the log keeps 7 days and 1000 messages while the spec stores the thread for good. Fix: the thread lives in the Factory's store (A's row); the executor delivers a message; draw three sender marks in the transcript: "Factory", "you", "@QA from Developer".
- **P1 · frame 4, "comment → card thread, @Developer wakes it".** A review sends all comments in one Send. A woken Developer edits the worktree while the card is at QA, with no move recorded. Fix: keep Send; the sheet reads "Card #1407" and offers "Send back to the Developer with 3 comments" (a recorded back move) or "Post to the thread, wake nobody". The same action is in the gate's sheets, so it works with no nvim.
- **P1 · frame 2 popover.** Grouped by board, but ⌃⌘J is oldest first; today both use one order. Fix: one list, oldest first, the board as a label (A's).
- **P1 · bell frame.** The groups replace "Waiting for you" (pinned) and History; the inbox holds all workspaces, a board is in one. Fix: A's flat list, the board in the source line.
- **P1 · frame 4.** Decision 8 (a session of the worktree on screen opens in the chat column) against "a card opens on the Factory". Fix: draw both: a session's question → chat column; a gate → Factory.

**C**
- **P1 · Cron frame.** A job calls one command with fixed args: no "then … for each", no limit field; its history holds the command's result, not "filed 2 cards". Fix: the job starts a session; the cap and the result show on the board.
- **P1 · Triggers frame, "push with sound".** The gate's `needs-input` is already pushed, with hold and escalation. This is a second push, not held at the Mac; `remote.push` has no sound arg. Fix: remove it; keep "card done › run a graph".
- **P1 · executor tie, Graphs frame.** The Factory would call the agents plugin's graph engine: `agents.graph-run {graph, input}` has no worktree (a run with no caller starts in the first folder, not in `fix/1423`), trust is per repo on this Mac, and the graph's cap and `kind: run` entry double the board's. Fix: remove; the step's agent runs the graph itself, inside the executor (`agents_graph_run` from a session works today, in its worktree).

## 2. Seams

| Seam | Verdict | Reason | Remote executor |
|---|---|---|---|
| Agents: chip, header, ⌘[ | v1 | nvim chat column, ⌘J and the amber dot work by worktree | Local only. No row on this Mac; the card reads "runs on ‹Mac›" |
| Agents "Factory cards" group (A, r5) | never | takes a session out of its worktree group | Local only; the same |
| Status line count | v1 | one list (P0) | Works: entries come from the Factory |
| Popover grouped by board | never · **disagree** | one order with ⌃⌘J | Works |
| ⌃⌘J one queue | v1 | r5 ruling | Works: a card opens on the Factory |
| Bell grouped by board | never · **disagree** | keeps "Waiting for you" | Works |
| Card thread | v1 in the Factory's store · **disagree** with "hub channel" | hub is local, 7 days | Works through "deliver a message" |
| Review in nvim | v1 | one existing call | Local only. Button hidden; the card's diff from the executor |
| Review comments → send back | v1 · **disagree** on a wake per comment | a recorded move | Works: notes typed in the gate sheet |
| ⌘J on a card → its nvim (not drawn) | v1 | as decision 10 | Local only; "No worktree on this Mac" |
| Cron brings cards | guard v1; Cron screen fields never · **disagree** with "later" | open on day 1 | Works: card commands are the Factory's |
| Factory events on the bus | v1 (4 events); push trigger never | cheap; names become a contract | Works |
| Graph fills a step | never · **stronger than "not yet"** | ties the Factory to the graph engine | As a filler: no. Run by the step's agent: yes |
| Land queue, gates | v1, as today | the step's session lands | Executor lands by its rules, reports "waits to land" / "landed"; no queue place shown |
| Phone | v1: Factory screen, cards as flat rows; grouped native lists later | native lists need a store build | Works; transcript from the executor |

Builder note, same frame: the card stores a branch name, not a path; the executor owns the worktree and reports its free capacity (no read of local resource slots).

## 3. Pick

**B's links with A's flat lists and A's thread store**, plus two parts of C: the four events and the automation guard. Agents is the board's backend, so the overlap is one seam: every B link is a display of the local executor, and no Factory rule reads the agents plugin. A remote card then loses only the chip, nvim and ⌘[.

## 4. Questions for the user

1. **Card sessions in Agents:** a chip in the worktree tree (recommended) · r5's "Factory cards" group.
2. **Review comments from nvim:** Send offers "send back to the step" or "post, wake nobody" (recommended) · straight to the session that wrote the diff, outside the board's record.
3. **Needs you order:** one list, oldest first, board label (recommended) · grouped by board · nearest fallback first.
4. **Cards from automation:** only boards that accept it, with a cap, off by default (recommended) · any board, as a draft in Needs you · never.
5. **Bell:** only what waits for you and one "while you were away" row (recommended) · every Factory event.
6. **Outside session @-mentions a card's agents:** no (recommended) · yes.

Cut: a separate key for cards (r5 ruled one queue); which events (four); how a graph shows as a role (not built); may a trigger answer a gate (a trigger calls as an agent; the user-only check refuses it).

## 5. Audit of team talk

The user: "probably we see this in the card anyway, right?" Mostly yes, per card. Not across cards.

**The final design already shows, per card (rules.md):**
- The timeline: thread posts and moves in one list, each with who, when and why; F shows moves only.
- Gate verdicts in it: "decided for you", "skipped by hand", the fallback's verdict and time.
- The transcript of the card's session, and each step's session in Agents (O).
- The retro's result: one line in the card's timeline, one notification, new notes marked `new` with Undo, and each memory note with its date and source (`retro #1407`) on the agent's profile.

**It does not show:**
- The retro run itself: what it read and how it reasoned. Only its result is drawn.
- Talk across cards: a question from the Developer of #1407 to the Developer of #1414 is in one thread only; the other card shows nothing.
- Hub messages outside a thread. If card sessions are members of the `workspace` hub channel, they can talk there; the card never shows it, and the hub log keeps 7 days.
- A view of the whole board: all talk of one agent, or all back moves of a week, in one place.
- Transcripts of old steps, once the session is gone from Agents.

**Is a board-level log needed?**
- **v1, a data rule, no new screen:** all team talk of a card goes through the card thread in the Factory's store (the P1 on "hub channel" above). A card session gets no other channel to its team. The retro is a session whose transcript opens from its timeline line. Then nothing to audit is outside the card.
- **Later, one view:** "Activity" on a board: the same timeline entries of all cards in one list, with filters by agent, by role and "back moves only". It reads stored data; it adds no rule. It also answers "do they go in the right direction" faster than opening cards one by one.
- **Never:** a second chat surface for agents apart from the threads.

**With a remote executor:** thread posts, moves, verdicts and retro notes are in the Factory's store, so the card and the later Activity view work the same. Step and retro transcripts come from the executor: when that Mac is offline, the card reads "transcript not available · ‹Mac› is offline". Talk on a remote Mac's own hub never reaches the Factory, which is one more reason for the v1 data rule.

**One more question for the user (7):** the retro run: show only its result (drawn) · also open its transcript from the timeline line (recommended).
