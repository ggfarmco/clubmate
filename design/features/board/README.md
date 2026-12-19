# Board — design rounds (19 Dec 2026)

Canvas: (private link) (pages Seed, r1–r4, r5 · final, r6), chat 17f62415-6a02-3abf-85ca-72f4381a7730. Brief: `design/board-brief/` (brief.md, prompt-r1.md, prompt-r2.md, prompt-r3.md, reference shots).

- `r1/`: board as a join of task → sessions → landing. A: a view of Backlog; B: its own screen with stage columns (designer's pick); C: Backlog as a flow with a timeline. Pages: `round-1.html`, `dir-A|B|C.html`.
- `r2/`: after the user's model (tasks on the board, free agents take them, a Needs you column, agents settle questions while you are away, agents with memory and a role). A: Backlog is the board, agents pull (designer's pick); B: a lane per agent; C: Needs you first, pipeline at the side; plus the agent profile. Pages: `round-2.html`, `dir-A|B|C.html` (each with the profile board).

- `r3/`: the board is a plugin of its own, a peer of Agents; fixes four review findings on r2 (two inboxes, a task in two columns, fake Undo, named agents as fixed staff). A: Board only, Agents keeps sessions; B: Board and its agents (agent = recipe on a bench under the columns); C: the Board is the home of work, a card holds its sessions, Agents leaves the dock (designer's pick). Settled decisions: Mark read M, Give it back B, Revert V. Pages: `round-3.html`, `dir-A|B|C.html`.

- `r4/`: the Factory, from the approved spec (clubmate-notes/superpowers/specs/2026-12-19-factory-design.md). Three UX approaches, two boards each (flows a–d, e–g): A board first, B conversation first, C process first. First pass → Fable critique (`fable-critique-pass1.md`) → one improvement pass. Designer's pick after the pass: C (columns home, ruled Needs you column, "How this board works" map page); Fable's pick on pass 1: A with C's map for setup. Pages: `round-4.html`, `dir-A|B|C.html`.

- `r5/`: the final set after the user's ruling on r4 (ask-5, `r4/rulings.md`): C with A's columns; Fable P0/P1 check (`r5/fable-check.md`: no P0, 13 P1, all fixed). Page `r5/dir-final.html`. Rules for the builder: `rules.md`.

- `r6/`: how the Factory fits the app (inbox, Agents, nvim, hub, cron, triggers, graphs, phone): A separate with thin seams, B linked where you already look (designer's pick), C part of the automation. Pages `round-6.html`, `dir-A|B|C.html`; `designer-reply.md` has the seam-by-seam verdicts; Fable's check `fable-check.md` (1 P0, P1s, all fixed in one pass). Links, the executor frame, audit of team talk, the plan conflicts and the user's rulings (ask-6, `r6/rulings.md`: B + C's events): `integration.md`.

Key check: ⌘J (r1 A/B, r2 A/B view switch) is the app menu key "session and its nvim"; ⌘R (r2 profile: role) is Open review on Agents.
r3 uses none of ⌘J, ⌘R, ⌥⌘A (⌥⌘A is Keep Awake; r2 A used it for "I'm away").
r4 keys in the pane: [ ] boards, I Needs you, A approve, Q ask or revise, B send back, G give back, M mark read, V revert, Y make gate apply, H how this board works, O open in Agents, F moves only, N memory note, R run retro (profile pane only), ⇧E export, ⇧A I'm away; none of ⌘J, ⌘R, ⌥⌘A.
