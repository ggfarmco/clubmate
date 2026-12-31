# Factory rooms on Mac, iPhone and iPad

Baseline d3e89602d. Sources below are in plugins/factory. The Mac shows forms beside the list or in a dialog. Touch opens the form as a page. Back and Esc leave the current detail. The board header, menu and four views follow factory-board.md.

## Day (view_day, view_day_talk, view_day_tidy)

| Action or state | Where |
|---|---|
| Pick a day, [ and ] move between days | Day header |
| Read card counts, agreed changes and disagreements, expand a topic or more rows, follow a card | Day list and detail |
| Open discussion (t), pick a problem, open the agent session (o) | Discussion |
| Run cleanup (r), undo (u) when available | Cleanup summary |
| Pick a role, sort, expand groups and lessons, inspect holders, bring a lesson back (b) | Cleanup detail |
| Move and open a row | Arrows, j/k and Return |

## Team (view_team, view_team_roles, view_team_form)

| Action or state | Where |
|---|---|
| Read counts, roles, agents, current work and people | Team list |
| Add role or agent, open a profile | Add and team rows |
| Inspect steps and people, change assignment (c), edit instructions (e) | Role detail |
| Choose project agents, show more or fewer, create an agent, choose yourself, another person, a model or nobody | Who does it. With other people in the workspace a section People has You and each person by name with the handle; the owner alone sees You under Other choices |
| Give a person access to the board together with the role | Who does it: the question with what they get, then Assign and give access. A Developer sees people without access disabled, with the reason |
| Check changes and cards that keep their worker, apply or close | Assignment footer |
| Name, runtime, model, effort and instructions | New agent |

## Agent (view_profile)

| Action or state | Where |
|---|---|
| Inspect current work, cards, runtime, takeover rules, memory and recent notes | Profile and detail rows |
| Change identity, roles, steps, knowledge, parallel cards, runtime, model, effort, instructions and fallbacks | Edit (e), Save |
| Add (n), edit, remove, accept, undo (u), mark all read (m), open source session | Memory |
| Start a retro (r), read the result | Profile |

## Instructions (view_instructions)

Edit shared and step text, show other steps, check readers, pending changes and cards still on old text. Review changes and apply from the role. Closing returns to the role or Team.

## Council (view_council_form, view_council_spend)

From a role step choose experts (x) or who decides (g). Pick seats, voters and voting rule. Check unavailable agents, session count, price, effect and pending changes before Apply.

## Workflow (view_flow, view_howto)

| Action or state | Where |
|---|---|
| Pick step, read moves, open role | Diagram and rows, arrows, Tab, Return |
| Full picture, return to steps | Shift+Z and Esc on Mac |
| Change (c), check (t), inspect changes and impact, switch on | Workflow header and pending change |
| Merge settings (m), rules, branches (b), export (Shift+E) | Board menu |

## How-to (view_howto)

Describe a new board, open the Board writer with Cmd+Return, read its result or return. Change on an existing board opens the writer for that board.

## Where the actions live after migration

| Page | Route and target |
|---|---|
| Day, discussion, cleanup | `factory.day` with day, view and the role, problem or agent |
| Team, role, assignment, new agent, instructions | `factory.team` with board, form and role |
| Profile, memory, note, takeover | `factory.agent` with agent, optional board and form |
| Council | `factory.council` with board, role, step and form |
| Workflow, picture, merge, branches and changes | `factory.workflow` with board, step and form |
| New board | `factory.howto` |

The device keeps the route and unfinished fields. A submit includes the values and the revision seen by the editor. A stale save leaves the route open.

## Drafts and Apply

- Opening New agent from an assignment keeps the selected workers and the original team revision. Cancel returns both. Make includes its own changes in the revision. A conflicting Apply leaves the selection open.
- Add for a step reveals its field in the current instructions form. The shared text and the step text use the same draft after reopening.
- Runtime, model, effort, cards at once and the choice between all boards and each board stay in the profile form until Save. New agent uses the same runtime controls until Make.
- Merge settings and Branches each submit their own settings. The device keeps the branch name and base until Apply. An invalid rule or branch template leaves the fields open for correction.

## People in roles

A role of a person says the name and the handle in Team. When they can't act on the board any more, Team and the page of the role say that the cards wait for the owner; the role stays theirs. A card that waits for somebody else says so: "waits for ‹name›" in Team, "‹Name› works on this step by hand" on the board. A rule such as "ask @handle about prices" is plain text in Instructions: the role does not change by it.

## For a person who is not the owner

Without the right to change boards, Team, Workflow, Experts and an agent's page are for reading: no Add, Change, Edit, Add a note, Choose who takes over or Run a retro, and none of their keys. The idea sheet offers only boards that take a card from the reader, else "No board takes a card from you.".
