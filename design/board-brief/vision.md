# Factory (board) — vision from the brainstorm of 19 Dec 2026

## The orchestrator's summary (what it understood)

- **Factory.** The board is the hub of a team or company. People bring ideas in; configured processes (boards) run them through role agents and people; finished work comes out. Sessions (Agents) stay as the precise tool for hands-on work.
- **Several boards per workspace,** one per process (development, bug fixing, a marketing funnel…).
- **Columns are simple and the same on every board:** Backlog · In progress · Blocked · Waiting for merge · Done · Archive.
- **The process is inside the columns:** a graph of steps with back edges (dev → analyst/architect when requirements miss; QA → dev on a bug; QA → analyst → PM on business logic). The card's current step shows as a tag (`need analyst`, `need architect`, `need sec`, `ready for dev`).
- **Roles:** analyst (entry point; talks to the requester, clarifies, hands to the team, routes team questions back), product, architect, developer, QA, security, marketing. A role is a slot: a person, an agent or a model fills it.
- **Gates per board and step:** who decides (a person with a role, an agent, a model like Fable), and a fallback ("if I am AFK or silent > 1 h, decide without me"). The last step before main is "wait for my approval", "wait for role X's approval" or "no approval" (Clubmate today: no approval).
- **Blocked** = broken, cannot go on by itself; waiting for a person is a tag, not Blocked (orchestrator's call).
- **Team thread in each card:** agents talk there; the card moves only when a step decides forward or back.
- **Done** in the long run = delivered to production and verified (agents know delivery, limits, load, prod data, metrics, logs); v1 ends at main.
- **Directory of participants:** people and agents with role and area; the analyst picks whom to ask per task.
- **Multiplayer later, designed now:** every role step is request → verdict to an address (local agent, local person, later a person or agent on another Mac via the relay). The user's Mac owns its boards; no shared server.
- **Audience:** later mostly PMs bring features; a few people build boards/pipelines.
- **v1 proposal:** one board for Clubmate development; local agents in roles; the board is a file in the repo, built by an agent from the user's words; card threads and verdicts stored so boards can be shared later. Not in v1: multiplayer, remote agents, deploy/verify in prod, agent memory and retros (orchestrator's call).
- **Existing pieces:** agent graphs (docs/agent-graphs.md: role nodes, back edges, round cap, Needs you, files in .clubmate/graphs/), backlog (claim/release, owners), AFK, gates, land queue, hub channels, wiki, resource slots.
