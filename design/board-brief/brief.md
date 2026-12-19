# Board — design brief (19 Dec 2026)

## Idea

The user likes the board of another product (SeaMonsta CM, cm.bobuk.io). Shots in `shots/` are for the idea only; do not copy their look, names or layout.

- Board: one column per stage, one card per task. A colour strip with a short tag at the left, one status line ("waits for you" in red, "the Analyst writes").
- Detail pane at the right: progress ("1 of 3 · 38 m since start"), a "Decided / From you" box, then a timeline: request → draft accepted → tickets · 3, each child with its agent and state ("landed · deployed", "writes").
- Today: requests landed, median request → main, p90, token spend per agent, "Running now" with slot use.

## The one thing the board adds

Clubmate has the parts, but no view joins them: a backlog task → the sessions that work on it (and their children) → its landing on main. The board is that join.

## Data Clubmate has (do not invent other facts)

- Backlog task: number, title, status `idea` · `todo` · `in_progress` · `not_now` · `done` · `wont_do`, tags, owner (you, a session, a graph run), owner history (lanes), links ("blocked by"), description, note. `docs/backlog.md`.
- Agent sessions: status (running, waiting, done, error), `needsYou` (decided in the plugin; clients only draw it), children with `asksParent`, open items, `taskSummary` of a multi-repo task, model and agent (Claude, Codex, Qwen), worktree and branch. `docs/agents.md`.
- Land queue per repo and branch: entry states `head`, `ready`, `waiting`, `blocked`, `asks`; land gates (review before main) with verdicts and rounds. `docs/agents.md` § Landing queue, § Gates; `design/features/land-queue`, `gates`, `land-review`.
- Resource slots: kinds (tests, simulator…), used / max, sessions that wait for a slot. `design/features/resource-slots`.
- Rule: what a task means to the user (needs you, waiting, counts) is decided once in the Go plugin and sent as a field; Mac, iPhone and iPad draw the same field.

## Screens

- Mac: one plugin = one screen (⌘1…⌘9 switch sidebar + main area; `design/features/plugin-screens/rules.md`). 1280 Mate dark, one 640 Mate light frame where it differs.
- Companion: iPhone and iPad, SDUI (a plugin's tree; a native screen only when SDUI cannot draw it).

## Open questions for the round

1. Is the board a new plugin screen, or a mode (view) of Backlog?
2. Which columns? Backlog statuses as they are, or stages of the join (todo → in work → in review/gate → in the land queue → on main)?
3. What does a card show: number, title, owner agent, one state line, children count, slot wait?
4. Where is "needs you": on the card only, a column of its own, the Agents inbox?
5. The task detail: a timeline of sessions and landings, or the Backlog form with a new section?
6. Phone: columns do not fit; a list by stage, a pager of columns, or only "needs you" + "running"?
7. Is a "Today" summary (landed, median, spend) part of the board, or later?
