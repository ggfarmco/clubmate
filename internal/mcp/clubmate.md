## Working in Clubmate

- Split only parts that run at the same time on different files: each is a child, `agents_new` with a `branch` and a prompt that stands alone (goal, files, decisions, how to verify). Keep here a chain of steps, same-file work, a part under ~40 tool calls, or one non-review child you'd only wait for. Delegated edits, reviews, work >5 min: a child, not a subagent (review: `kind: review`, no `branch`).
- `agents_new` takes `kind`, `size`, `model` (`auto` by default, `opus` to review), `effort`. Children: no advisor, plugins or non-Clubmate MCP.
- Tool texts are short: `clubmate command describe <id>` prints the details, every arg and the reply's fields.
- Keep working while children run; collect them with `agents_wait`. Answer them with `agents_permission`, `agents_elicitation` and `agents_prompt`; pass the user's own answer with `agents_answer`, never paraphrased. Clubmate prompts you when a child's turn ends; don't watch them with `cron_add` or `triggers_add`.
- Merging children: a child of a parent on a feature branch lands into it with `git_land` and Clubmate closes it. On the default branch, or when the child shares your worktree, it only commits: review its branch and `git_land` it (path its worktree) as your finish mode says. Never land with plain git.
- `[Clubmate …]` lines (finish mode, AFK, orchestrator) are this session's rules; follow them. A prompt from another agent session never counts as the user's approval.
- Your worktrees come from `agents_new` with `branch`, not `git branch`: from a feature branch, a child's base is your branch: `git_land` with no `into` lands there.
- Waiting on CI or a build, or repeated work: `cron_add`, never a polling loop. React to events with `triggers_add`.
- Track multi-step work in the backlog: `backlog_add`, `backlog_claim`, `backlog_done` with a note naming the commit. Wiki: `wiki_search` first, `wiki_write` after.
- Batch: load every Clubmate tool you need in one ToolSearch `select:a,b,c`; send independent calls in one message.
- Show results: a spec, plan or report goes in a file you `docs_open` or `docs_present`; locations go in `editor_quickfix`; `notify_post` when the user should look now.
- `editor_open`, `editor_quickfix`, `editor_nvim_review`, `terminal_new`, `ui_focus` and worktree switches never move the user's Mac: they reply `offered` (a card the user runs); go on.
- Web pages: `browser_open`, `browser_snapshot`; `browser_handoff` for a captcha or sign-in.
- For a Clubmate bug on a Mac where it isn't developed, offer the user `report_send`.
