# Agents · Settings

Source: `plugins/agents/{settings,settings_agents,settings_roles,rules_role_form,handofflimit,setup,slots_view}.go`, `plugins/agents/internal/runtime/rules_agents.go`. Mac Settings › Agents, window 800 × 600. The iPhone and the iPad have no such page; the owner reads the roles there (`companion-session.md`). Each control saves at once; only the owner at this Mac may change it.

| Today | Place |
|---|---|
| Node missing or too old: "Node 22 or later", "Found ‹version›." or "Not found.", "No agent can start without it.", one button | first card, only then |
| "New sessions start with", "⌘N, + and your phone." | first card |
| A radio for each agent: Claude, Codex. Under it its state: "Ready.", "Checking…", "Installed. The first session may ask you to sign in.", "Not installed. It takes about 400 MB.", "Not installed. Your next session installs it, about 400 MB.", "Installing, about 400 MB…", "Needs sign-in." (warning ink only on the picked one), "Signing in. Finish in your browser.", the install or sign-in failure in danger ink | first card |
| One button at the right, only when there is something to repair: Install, Sign in…, Cancel, Try again. A pick never installs or signs in | row of the agent |
| Under the agent that cleans the dictation, when it can't work now: "Dictation cleanup is unavailable. Your original words will be inserted." | row of the agent |
| A radio of another agent, while roles are Auto: a sheet "Use Codex for new sessions?", "Auto will also use Codex for ‹the roles that are Auto›.", "OpenAI · ‹account›", "Existing sessions and roles with a specific agent stay as they are.", Cancel (⎋), Use Codex (⌘↩). A role that the new agent can't do is named in warning ink. With no role on Auto the radio picks at once | sheet |
| "Model for new sessions": a button with "Last used in this folder" or "‹model› · ‹effort›"; it opens a sheet with Model, Effort and Save; before the first session of the agent it says so and has only Cancel | first card |
| **Agent roles**, folded, with the summary "Auto · Codex · OpenAI" or "Claude and Codex": Voice assistant, Dictation cleanup, Spoken replies and progress, Summaries, Task classification, Review ("A review step with its own agent keeps that choice."). At the right of each a button with its value: "Claude · Sonnet", "Auto · gpt-6-luna · Low". A role whose agent can't work says why in warning ink | group |
| The form of a role: Agent (Auto and the agents that can do it), Model, Effort, the provider with the account, what the provider gets, Cancel (⎋), Use ‹agent› (⌘↩). When the account changed meanwhile, the press is refused and the form shows the new state | sheet |
| "When a task is done": Ask, Merge to main; "Close finished sessions after"; "Plain language" | second card |
| **Automatic actions**, folded, with the summary "Handoff · Agent default · Review ahead · Self-improvement", "Handoff at 80% of the window · …", "Handoff at 250k tokens · …" or "Off" | group |
| "Hand off over": Agent default, 60–90% of the window, 100k, 150k, 200k, 250k, 300k, 400k, 500k tokens, Never. The hint tells what the choice does for each agent: "Claude uses 250k tokens. Codex uses 80% of its context window."; for tokens "Codex hands off at 80% if it reaches that point first."; with Never "New sessions start with Handoff Off." | in Automatic actions |
| "Review the next landing ahead"; "Self-improvement" ("Once a day Claude reads all your sessions … Uses your Claude limit."); "The agent's prompt and skills", Reset with a question, only when there is something to reset | in Automatic actions |
| **Resource limits**, folded, with a summary: switch, max wait, a row for each resource, add, edit, reset, release a waiting process | group; add and edit open a sheet with one Save |
| Links "Agent fonts", "Agent shortcuts" | foot |

## Which agent does each job

| Job | Agent and model | Where the user can change it |
|---|---|---|
| New session (⌘N, +, phone) | the picked agent; the model of "Model for new sessions", else the last one in this folder | first card; composer |
| Voice assistant (commands by ⌥Space) | role Voice assistant; Auto: Sonnet or gpt-6-luna | Agent roles |
| Dictation cleanup | role Dictation cleanup, 3 s, then the text as heard; Auto: Haiku or gpt-6-luna · Low | Agent roles |
| Short spoken replies and progress | role Spoken replies and progress; Auto as above | Agent roles; "Spoken updates" turns them off |
| Summary of a graph step | role Summaries; Auto: the agent of the session | Agent roles |
| Kind of a task (for statistics and the model pick) | role Task classification; Auto: the agent of the session | Agent roles |
| Review before a landing | the graph of the gate; a node with no agent uses the role Review | the graph; Agent roles |
| Night self-improvement | Claude `sonnet` | on or off |
| Cron, triggers, graphs, Backlog, Factory, discussions | own pick for each; the main agent when nothing is picked | each has its own control |

A computer where Claude worked before the roles keeps Claude for each of them until the user changes it.
