# New session in a worktree — rules (30 Nov 2026)

Ruling by Claude Design on the canvas "Clubmate · session in worktree" (https://claude.ai/artifact/Xm4UDYDKE5YdDg5UymT6P3, page final; chat https://claude.ai/chat/191ba8f2-2ff7-4a12-9176-8f4f74de691a). Brief: `design/new-session-in-worktree-brief/`.

The user's problem: "I'm in a worktree A and I have some sessions in main, to create a new session in main I need to switch to it first, but maybe I don't want to do it because I'm still reviewing changes from worktree A in nvim."

History: round 1 gave A (+ on each worktree group header), B (a picker "New session in…" on ⌥⌘N) and C ("in main ⌄" before Send, phone only). The user did not pick and said: "мне кажется B может быть очень кстатти учитывая какие изменения мы готом в сессии "Codex и под-плагины, может согласуй с ним и вернись к дизайнеру"". The orchestrator agreed B with the session "Codex и под-плагины" (agt_91c8af4d50bf10df; its agent-modules UI is in main since fd6c26753). Round 2 is B refined with that session's rules; the user took it as the final set.

**Final-Rules wins where a drawn board differs.**

**1 Dec 2026: the user removed the group header + on the Mac.** Rule 4 and task 10 no longer hold; ⌥-click (rule 3) works only on the sidebar's +, and opens the picker on the current worktree. The `Final-Picker-1280-Mate` board still draws the group +. The phone keeps its own + on worktree section headers.

Boards (PNG next to each `.dc.html`; all on one page in `boards.html`, config `design/new-session-in-worktree-brief/final.json`):

| Board | Shows |
|---|---|
| `Final-Rules` | decisions, entry points, keys, the seven state tables, handoff (a)–(d), closed and open points |
| `Final-Picker-1280-Mate` | 1280 Mate dark: "New session in…" opened by ⌥-click on main's group + |
| `Final-AgentList-1280-Mate` | the Agent view (⇥): 9 agents, filter, state words, Manage agents… |
| `Final-Gated-640-MateLight` | 640 Mate light: the cursor moves into a repo with Tool call gates, both views |
| `Final-After-1280-Mate` | after the start: Codex in main, selected; title unchanged; "⑂ main" badge is a label |
| `Final-Phone` | phone dark: two-line title, one New session sheet (In + Agent), pushed agent list with the refusal |
| `Final-Handoff` | how each rule of the agent-modules session is met |
| `rounds/r1-*`, `rounds/r2-*` | round 1 (A/B/C) and round 2 as the user saw them; `rounds/canvas.json` is the canvas layout |

Fill-ins (dashed magenta underline): the second repo `ledger` with Tool call gates, the branches `release/2.4`, `fx-rates`, the agents Amp, Cursor Agent, Goose, Qwen Code.

## Principle

A session is born in a worktree and with an agent. Both are chosen before birth and never change. Choosing a worktree for a session never switches the workspace: terminals, the Code section, nvim and the window title stay. One picker, **New session in… (⌃⌘N)**, chooses both. ⌘N chooses nothing: default agent, current worktree.

## Decisions

1. **One picker.** "New session in…" replaces the + ⌄ popover. Its list chooses where; its footer field chooses who. Removed: the popover rows New session ⌘N, New in worktree… and New session with [agents]; the "branch…" worktree form and its Agent field; the branch button beside +.
2. **One key.** ⌃⌘N opens the picker. ⌘N is unchanged. No other key opens it. ⌥⌘N stays unused.
3. **⌥-click on a +** opens the picker on that +'s worktree. A plain click on a + never asks anything.
4. **Group header +.** A + on every worktree group header in the sidebar, shown on hover and when the header row has the keyboard cursor. Click: default agent, that worktree, at once. Tooltip "New session in {worktree}" / "⌥-click: choose agent or branch first ⌃⌘N".
5. **No submenus.** One 408 pt popover with two views, Worktrees and Agent. Nothing opens beside it.
6. **State words.** Each agent has one state word wherever an agent is chosen. In a repo with Tool call gates, agents without `can.callGates` read "can't run here" and cannot be picked; the words follow the repo of the highlighted worktree.
7. **No switch.** The new session is selected; the window title does not change.
8. **Shown, not offered.** The header badge "⑂ main" is a label. It changes neither worktree nor agent.
9. **Phone and iPad mean the same.** One New session sheet: an In list and an Agent row, from the same plugin data as the Mac picker, chosen before Send and fixed after.
10. **Keys and docs ship together.** `docs/shortcuts.md` changes in the same commit as the keys.

## Entry points

| Where | Click | ⌥-click / key |
|---|---|---|
| Sidebar head + (split button) | default agent, current worktree, at once | ⌥-click: picker on the current worktree |
| Its ⌄ | picker on the worktree of the selected session | ⌃⌘N does the same |
| + on a worktree group header | default agent, that worktree, at once | ⌥-click: picker on that worktree |
| ⌘N | — | default agent, current worktree, at once |
| ⌘K | lists "New session in… ⌃⌘N" and "New session ⌘N" | — |
| Code section chat panel | its own New session in the panel's worktree (unchanged) | — |
| Phone / iPad Agents | top +: New Session on the current worktree; + on a worktree section header: on that worktree | — |

## Keys (`docs/shortcuts.md` lines)

| Key | Line |
|---|---|
| ⌘N | New session: default agent, current worktree |
| ⌃⌘N | New session in…: pick the worktree and the agent |
| ⌥-click + | New session in… on that +'s worktree (sidebar head: current worktree; group header: that worktree) |
| Worktrees view | type to filter worktrees and branches · ↑ ↓ move · ↩ start in the highlighted row · ⌘↩ new branch from the typed text · ⇥ Agent list · esc close |
| Agent view | type to filter (past 8 agents) · ↑ ↓ move · ↩ pick and go back · ⌘↩ pick and start · esc or ⇧⇥ back to Worktrees |
| Removed | "New in worktree…" and its form; the agent rows in the + ⌄ popover |

## States

**1 · Worktrees view.**
- 408 pt wide, under the + that opened it (under the sidebar head for ⌃⌘N). The list scrolls past the window height minus 80 pt; field and footer stay.
- Field: placeholder "New session in… worktree or branch", keyboard in it, ⌃⌘N printed. Typing filters all rows; matched characters fg 600, the rest text-2.
- The cursor starts on: the ⌥-clicked +'s worktree; else the selected session's worktree; else the current worktree.
- Section "Worktrees · {repo}" per repo folder, in the workspace's folder order; the repo name only when there is more than one repo ("Worktrees" alone otherwise); a gated repo: "Worktrees · {repo} · Tool call gates".
- Worktree rows: branch icon, branch name (middle-truncated, keep the prefix); the sidebar's group order for worktrees with sessions, then the rest A–Z; right column one word at most (state 4).
- Section "Branches without a worktree": local branches not checked out anywhere, newest commit first, 5 shown, the rest by typing; right column "+ worktree"; hidden when empty.
- New branch row, always last: empty field "New branch…" with "type a name · ⌘↩"; with text "New branch "{text}"", reachable by ↓ or ⌘↩. Makes branch {text} from the current worktree's HEAD and `.worktrees/{text}`.
- Footer line 1: "Agent" · Agent field (name, state word, ⌄) · ⇥ · Start ↩ (primary). Line 2 only for a refusal (state 5) or a git error. Line 3, faint: "↩ start · ⌘↩ new branch · ⇥ agent · esc close".
- The Agent field starts as the default agent and stays as picked while the picker is open; only its state word and enabled state follow the highlighted row's repo.

**2 · Agent view.** ⇥ or a click on the Agent field swaps the same popover (width and place stay). Back row "‹ Agent for ⑂ {worktree} · {repo}", esc printed; esc, ⇧⇥ or ‹ go back with the Worktrees cursor kept. Filter past 8 agents. Rows: every agent the plugin knows, installed or not, the default first, then A–Z; a check on the picked one; the cursor starts on the picked agent, or on the first agent that can run here. Last row "Manage agents…" (faint "Settings › Agents"), Mac only. ↩ or click picks and goes back; ⌘↩ picks and starts.

**3 · Agent state words.**

| Word | When | Look | Picking it |
|---|---|---|---|
| default | the default agent in Settings › Agents (also what ⌘N starts) | faint | starts normally |
| account, e.g. ChatGPT Plus | signed in, the agent reports an account | faint | starts normally |
| (none) | ready, no account | — | starts normally |
| install · about 400 MB | not installed; size from the module, "install" when unknown | faint | starts at once; Installing card; Send waits |
| sign in | installed, not signed in | faint | starts at once; sign-in card |
| sign-in failed | last sign-in failed | danger ink | starts at once; failed card with Try again |
| can't run here | highlighted worktree's repo has Tool call gates and the agent lacks `can.callGates`; replaces any other word | row dimmed (text-4), takes the cursor, cannot be picked | nothing; the reason line shows |

**4 · Worktree states.**

| State | Row | Starting there |
|---|---|---|
| current | right column "current", faint | as any worktree |
| repo home folder | branch name (e.g. main), no detail; it is the checkout root, not `.worktrees/` | runs in the home folder |
| other worktree | branch name, no detail | runs in `.worktrees/{branch}` |
| detached HEAD | folder name, right column "detached" | runs there; the badge shows the folder name |
| missing folder | dimmed "missing", takes the cursor, cannot be picked; reason "The folder .worktrees/{name} is gone. Remove it from the title's switcher." | nothing |
| branch without worktree | own section, "+ worktree" | `git worktree add .worktrees/{branch} {branch}`, then starts |
| git refuses | — | picker stays open; footer line 2 shows git's message in one line, full text in the tooltip; nothing starts |

**5 · Gated refusal.** Checked on every cursor move. Agent field dimmed "can't run here". Footer line 2: info icon · "{agentLabel} can't run here: {repo} has Tool call gates" · secondary button "Use {agent}" ({agent} = the default if it can gate, else the first gating agent A–Z). No gating agent at all: "No agent can run here: {repo} has Tool call gates", no button. Start disabled, ↩ does nothing. "Use {agent}" has no key: ⇥ opens the Agent view on the first agent that can run, then ↩. Moving back to a repo without gates restores the field; the picked agent never changed. ⌘N or a group + in a gated repo with a non-gating default: unchanged from the agent-modules rules (refusal card with "Start with Claude instead").

**6 · After the start.** The new row goes last in its worktree group and is selected; a collapsed group opens and scrolls into view; the hold rule does not delay it (the user made the row). The composer is focused ("Message {agentLabel}… · / commands, @ files"). The window title does not change; its switcher lists the session as that worktree's latest. A neutral badge (branch icon + worktree name) after the session title on every session whose worktree is not the current one; a label, not a button. Tooltip line 1 "Runs in {branch}, {repo}'s home folder" or "Runs in .worktrees/{branch}"; line 2 "The workspace stays on {current}; only the title switches it." Below 800 pt it moves to the meta line under the breadcrumb "Agents / {worktree}". The current worktree's group header reads "current", faint. The agent is fixed: the chip menu's first line, Agent, stays locked.

**7 · Phone and iPad.** A + (44 pt target) at the end of each worktree section header (not on Needs you); the top + keeps the current worktree. New Session title: line 1 "New session with {agent} ⌄", line 2 "in ⑂ {worktree} · {Mac}"; one button that opens the sheet; it replaces today's agent-only title sheet. Sheet "New session": "In · {repo}" sections (repo name only with more than one repo), the same rows, order and words as the Mac; the current worktree reads "current on the Mac"; last In row "Other branch or new branch… ›" pushes a search list. Section "Agent": one row (agent + word) that pushes the agent list (same rows and words, filter past 8, no Manage agents…). Gated refusal: Agent row dimmed, reason under it, "Use {agent}", Send disabled. Send is the birth: it passes worktree and agent to the Mac, which does not switch; then both are locked lines in the session sheet. iPad: the same sheet as a popover from the title; the section + is always visible.

## Handoff

(a) token or renderer · (b) new SDUI node or prop · (c) plugin content · (d) new plugin logic

| # | Change | Tag |
|---|---|---|
| 1 | Start argument: `worktree` on the public start-session command (`agents.new`), beside `agent`; the sidebar +, the group +, the picker, ⌃⌘N and the phone's Send pass it. The internal argument exists (`newArgs.worktree`, `plugins/agents/commands.go`). | d |
| 2 | Picker content: the + ⌄ popover's rows (`newWithButton`, `plugins/agents/sidebar.go`) become the Worktrees view. | c |
| 3 | Popover footer slot outside the filtered list: select-looking field, primary button, optional reason line with a secondary button, hint line. | b |
| 4 | Two views: the plugin keeps view (worktrees \| agents) and each view's cursor; ⇥, the field, the back row, esc and ⇧⇥ re-render the same popover. | c, d |
| 5 | Agent view content: the agreed agent list moved into the view. | c |
| 6 | Refusal per highlighted row: on every cursor move recompute the words for the highlighted worktree's repo from `can.callGates`; drive field, reason, "Use {agent}", Start. | d |
| 7 | Dimmed rows that take the cursor but cannot be picked ("can't run here", "missing"). | a |
| 8 | Worktree from an existing branch: `git worktree add .worktrees/{branch} {branch}`, then start; git's refusal in the footer. | d |
| 9 | Remove the "branch…" form and its Agent field, the branch button beside +, the old popover's agent rows. | c |
| 10 | Group header +: trailing action on each worktree group row (like the dock's Land gates and Graphs rows), with its tooltip. | c |
| 11 | Hover-only row actions: a tree group row's trailing action shows only on hover or with the keyboard cursor; the dock's stay always on. | a |
| 12 | Modifier clicks: the renderer sends held modifiers with button actions; the plugin maps ⌥ on any + to the picker on that worktree. | a, c |
| 13 | After the start: select, open and reveal; focus the composer; the user's own new row bypasses the hold; the header badge and its words; "current" on the current group header. | c, a |
| 14 | Phone and iPad: section-header +, two-line title, New session sheet (In, Agent, pushed lists, refusal), Send carries the worktree. | c, b |
| 15 | `docs/shortcuts.md` in the same commit as 2–12: the Keys table lines, the ⌥-click line, the removal of New in worktree…. | c |

## Closed points

- Hold rule: the user's own new row appears at once, also under the pointer.
- Repo order: the workspace's folder order; repo names only with more than one repo.
- No key for "Use {agent}"; ⇥ lands on the first agent that can run.
- Branch button: removed; + ⌄ is the one visible way in.
- ⌃⌘N only; ⌥⌘N unused.
- No gating agent: reason only, no button.
- Home folder wording: "Runs in main, shop's home folder"; only other branches are `.worktrees/{branch}`.

## Open (each has a default to build until answered)

- Does the list popover already have a footer slot (3) and a dim-but-highlightable row (7)? If yes, (b)/(a) become (c). Default: build them as tagged. Owner: renderer.
- Does the phone section header already take a trailing action (14)? Default: treat as (b). Owner: companion.
- Does the head + already bypass the hold rule for its own new row? If not, 13 needs the same exception in the renderer. Default: add it.
- What a running non-gating session does when its repo turns gates on later: the gates owner decides (open since the agent-modules rules).

## Agent's notes (not the designer's)

- **⌃⌘N** is in main today for the + ⌄ popover (`docs/shortcuts.md`, agents table, main at bdfe2aa58); this design changes what it opens. ⌥⌘N is not bound anywhere in `docs/shortcuts.md`.
- **Group order in today's shot**: in `today/mac-1280-agents-worktrees.jpg` the current worktree `feat/review-panel` shows above `main`, although `docs/agents.md` says "the workspace's home first". The design keeps the documented order rule; check which one the plugin does before the build.
- **Rules live in the plugin**: the picker's rows, order, state words, refusal and "current" are decided in the Go plugin and sent as fields; the Mac and the phone render them (CLAUDE.md). Each slice updates `docs/agents.md`, `plugin.json` texts for the new `worktree` argument and `docs/shortcuts.md` in the same commit.
- **Visual check**: the boards are drawn, not built; nothing here is checked in the app.
