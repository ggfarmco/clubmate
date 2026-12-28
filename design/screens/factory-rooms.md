# Factory rooms on Mac, iPhone and iPad

Baseline d3e89602d. Sources below are in plugins/factory. The Mac shows forms beside the list or in a dialog. Touch opens the form as a page. Back and Esc leave the current detail. The board header, menu and four views follow factory-board.md. Shared boards show link status and restrict changes to the owner.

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
| Choose project agents, show more or fewer, create an agent, choose yourself, a model or nobody | Who does it |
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

## People (view_people)

Expand people in Team. Invite, copy the link, end an invitation, check a join code and allow or refuse, inspect access and remove a person. The form shows progress, failure or the server answer.

## Link (view_link)

Enter the link and name, connect or join, clear, restore a forgotten board. A waiting board shows a code to copy. Leave acts on the linked board shown on this page.

## Server (view_share, Mac only)

Pick a local board and server or open a link. Review cards, documents, ignored folders and large files. Move, stop or replace a previous copy. Inspect progress and failures. Open the board or invite people after the move. Check the connection, take back the board or take it back alone.

## Where the actions live after migration

| Page | Route and target |
|---|---|
| Day, discussion, cleanup | `factory.day` with day, view and the role, problem or agent |
| Team, role, assignment, new agent, instructions | `factory.team` with board, form and role |
| Profile, memory, note, takeover | `factory.agent` with agent, optional board and form |
| Council | `factory.council` with board, role, step and form |
| People, invitations and join requests | `factory.people` with board, form and subject |
| Workflow, picture, merge, branches and changes | `factory.workflow` with board, step and form |
| New board | `factory.howto` |
| Link | `factory.link`. Open checks the pasted link. Connect or Ask to join submits the name and link. |
| Server | `factory.server` with board and view, local Mac only |
| Reply from the board server | `factory.teamreply` embedded in the requesting form, keyed by workspace and reply id |

The device keeps the route and unfinished fields. A submit includes the values and the revision seen by the editor. A stale save leaves the route open. Leave checks the linked board and workspace before sending the command.

## Drafts and Apply

- Opening New agent from an assignment keeps the selected workers and the original team revision. Cancel returns both. Make includes its own changes in the revision. A conflicting Apply leaves the selection open.
- Add for a step reveals its field in the current instructions form. The shared text and the step text use the same draft after reopening.
- Runtime, model, effort, cards at once and the choice between all boards and each board stay in the profile form until Save. New agent uses the same runtime controls until Make.
- Merge settings and Branches each submit their own settings. The device keeps the branch name and base until Apply. An invalid rule or branch template leaves the fields open for correction.
