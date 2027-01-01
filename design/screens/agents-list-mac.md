# Agents list on the Mac

Source: `plugins/agents/maclist.go`, `sidebar.go`, `folderlist.go`, `rules_maclist.go`, `client/Clubmate/SDUI/CollectionViews.swift`.

| Today | Place |
|---|---|
| Open Time and tokens from the dock by click or keyboard | Opens the report locally without selecting a session |
| Search sessions, matching text and no matches, New Session | Above the list |
| While you were away, Needs you with the oldest requests, open items and more. Another person sees only the sessions there: no absence report, no cards, runs and new gates that wait for the owner | Above My sessions |
| My sessions, Closed, child and aside rows, status, elapsed time, worktree, actions, number shortcuts | Main tree |
| Colour at the right edge of a session row: it runs (accent), it waits for you outside Needs you (amber), it failed (red) or is done (teal) and you did not open it since. It goes when you open the session on any device. A quiet row has none (`design/features/session-edge/rules.md`) | Main tree and the lists opened from it |
| Older, the last row of Closed. Background, one folded group under Closed with no count: "1 failed" in danger ink or "2 need you" in warning ink when something in it broke or waits | Main tree |
| Older, Board cards by board and card, Other runs by source with Earlier runs, Service (these three in Background), Landing under Background while it holds something, empty lists. Each shows 100 rows, then Show 100 more with the number left. After 1,000 the last row names search. Loading and Not loaded stand in the place of that row | Lists opened from the tree |
| Ordinary session children start folded. Return opens the session. L or Right reveals children. Open repository tasks start expanded. | Main tree, each window keeps its own folds |
| Reveal a session, fold a row, return from a list, hold moving rows | Tree, local to the window |
| New session in a folder, editor, terminals, reveal, cleanup, add repositories, remove | Folder menu in workspace settings |
| Service, Land gates, Graphs and their counts | Dock |
| First start, install or sign in, try another agent, empty workspace | Empty list and start page |

## Mac destinations

The window keeps the current page and the path back. The dock, palette, tree and session keys use the same local selection.

| Action | Screen and control |
|---|---|
| Search, fold, select a numbered row, switch to a previous session or a waiting request | `agents.list` tree, window recents and the workspace rows in Needs you |
| Open a group, card, service or older run | List row target in the same window. Its rows load when it opens. With 12 open at once, one more folds the one opened first. Back returns to the list |
| Install or sign in, start with an empty list | Setup from the list or the start field in the main pane |
| Work with folders, archive, clean up or add repositories | `agents.folders`, `agents.archive`, `agents.cleanup` and `agents.repos` in the sheet host |
| Answer, allow, postpone, review a decision or open an item | `agents.session`, `agents.decide` and `agents.open` with the question and decision controls. A card in Needs you opens its request in `agents.decide`, not its page in Factory |
| Read a document, comment or jump to its message | Materials in the session header, `agents.askdoc` and the transcript |
| Ask on the side, discuss or show a chat beside a page | `agents.aside`, `agents.discuss` and `agents.beside` in the side column |
| Inspect a graph, trust it, run it or inspect a step | `agents.graphs.list` and `agents.graphs.page` with the graph and path controls |
| Inspect gate checks, history and verdicts, edit a rule | `agents.gates.list`, `agents.gates.page` and the local `agents.gates.edit` sheet |
| Select period, agent, model, session or turn, sort tools or inspect stops | `agents.times.page` with the day chart, time bars and tables |
| Read an absence report, expand a group, open a result or mark read | `agents.away.page` tree and action bar |

Search from the sidebar or the command palette sends the same query. The window shows the matching sessions or an empty result. Choosing a hit opens that session and clears the query. A delayed result for a previous query cannot replace the current list. Closed rows use the menu for the displayed row ID, including its keyboard shortcuts.

Search updates as you type. Type zz with only Hello in the list. No matching sessions appears before Return. Esc clears the search.

The search field stands right under the title, with no empty strip above it. A jump to a session (search, ⌘K, ⌃⌘J, a notice or a link) unfolds the rows above it, and they stay open. The tooltip of a row has the path of the folder only for the owner of the computer.
