# Agents with any ACP agent — rules (29 Nov 2026)

Ruling by Claude Design on the canvas "Clubmate · codex agent" (page final). The user picked from round 2 (29 Nov 2026): Q1 C, Q3 A, Q4 A, Q5 A, Q2 as drawn. After the final set the user said the model picker in the composer chip menu still looks "a bit overloaded" (§ Open). **Final: Q1 C, Q3 A, Q5 A (round 2) and round 3 Q0 A, Q1 A, Q3 A, Q4 B (§ Round 3). Q2 of round 2 is replaced by round 3 Q0. Round 4 (29 Nov): Q4 rows final — maker tile on every row (§ Round 4).** Brief: `design/codex-agent-brief/`. Backend spec: `clubmate-notes/superpowers/specs/2026-11-29-codex-sessions-design.md`.

The user's words: "другие модели внутри agents плагина должны быть тоже как под-плагины, land gate и такие очень модель специфичные вещи должны быть частью этих под-плагинов. моделей планируется больше чем 2, в идеале чтобы мы могли все что ACP поддерживает без проблем подключить а всякие специфичные вещи это уже дело под-плагинов". About Q1 C: "мне кажется странным в уже откртой сессии менять агента".

Boards (PNG next to each `.dc.html`; all on one page in `boards.html`, config `design/codex-agent-brief/final.json`):

| Board | Shows |
|---|---|
| `Final-Agents-1280-Mate` | 1280 Mate dark: + ⌄ open, New session with › and its agent list with state words |
| `Final-Codex-640-MateLight` | 640 Mate light: a Codex session with base features only, Agent a locked line in the chip menu |
| `Final-C-Phone` | Phone dark: New Session picks the agent from its title before Send |
| `Final-States` | where the agent is chosen, the Q3 state cards, the Q5 refusal |
| `Final-Rules` | the designer's ruling as a board, with keys and handoff |
| `rounds/R2-*` | round 2, what the user picked from (A/B/C per question). Round 1 (two agents, rejected "оно все не так") is in `design/codex-agent-brief/boards/r1-rejected/` |

## Principle

Agents runs any ACP agent through an agent module. The agent is chosen when a session is born and never changes. The core draws the base parts and what the session's `can {callGates, slots, advisor, context, usage, aside, finish}` allows; the agent's own options fill the pickers. No UI line checks which agent it is: it prints `agentLabel`.

## Ruling

1. **Where the agent is chosen (Q1 C).**
   - ⌘N and + (click) start the default agent at once, as today. The default is set in Settings › Agents; Claude on a fresh install.
   - + becomes a split button; its ⌄ opens: New session ⌘N · New session with › ⌃⌘N · New in worktree….
   - New session with › lists every agent the plugin knows, installed or not: the default first, then A–Z, each with its Q3 state word; a filter field past 8 agents; last row Manage agents… → Settings › Agents. Picking a row starts the session with that agent.
   - ⌃⌘N opens the list with the keyboard in it: type to filter, ↑ ↓, ↩ starts, Esc closes.
   - New in worktree…: its dialog gains an Agent field with the same list, words and dimming; the default is preselected.
   - An agent that is not installed or not signed in: picking it starts the session at once; the session shows the Q3 card; Send waits until the agent is ready.
   - The chip never offers another agent. Agent is one locked line at the top of its menu in every session; hover "Chosen when the session started. Another agent: + ⌄ › New session with (⌃⌘N)".
   - Phone: New Session is not a session until Send. Its title reads "New session with Claude ⌄"; tapping it opens the same list (no Manage agents). Send starts the session; then Agent is locked.
2. **Chip, menu and header popover (Q2): REPLACED by round 3 Q0** (§ Round 3). The table below is kept for its sources (agent options and `can`), which still fill the chip parts; the menu with sections is not built:

   | Part | Source | Claude | Codex |
   |---|---|---|---|
   | Chip part 1 | `agentLabel` + the mode option | Claude Auto | Codex Auto review |
   | Chip part 2 | model and effort options | Opus 5.5 · High | 6 Astra · High |
   | Chip part 3 | other options, only when off their default, amber | — | Plan, Fast |
   | Chip part 4 | `can.finish` | Merge to main | — |
   | Menu: Agent and mode | Agent (locked line) + mode options | | |
   | Menu: Model and effort | model and effort options | | |
   | Menu: ‹agentLabel› options | every other option, in the agent's order | — | Collaboration mode, Fast mode |
   | Menu: Finish | `can.finish`; Advisor row with `can.advisor` | yes | — |
   | Header opener | `can.context` ? ring with % : ⓘ | ring | ⓘ |
   | Popover lines | Activity, Branch, Agent ("Codex · ChatGPT Plus") always; Context `can.context`; Limits `can.usage`; Slot while held `can.slots` | all | Activity, Branch, Agent |
   | Context ⌘I | `can.context` | yes | — |
   | Status bar "7 d 79% · Mon" | sessions with `can.usage` | yes | — |

   Control by option kind: 2–6 short values → segmented; more → radio rows, a submenu past 6; Off/On → toggle. Placeholder "Message ‹agentLabel›… · / commands, @ files", then "Message ‹agentLabel›…". The phone chip opens the session sheet with the same sections and labels.
3. **Agent states (Q3 A).** One core state machine per agent: not installed → installing → sign in → signing in → ready (account), or failed. It shows as one word wherever an agent is chosen (New session with ›, the worktree dialog, the phone list) and one card in the session born with that agent:

   | State | List word | Card in the session | Chip |
   |---|---|---|---|
   | Not installed | "install · about 400 MB" (size from the module) | picking it starts the install | — |
   | Installing | "installing 46%" | "Installing Codex…", progress; Cancel offers Install again or Close session | "Codex · installing…" |
   | Not signed in | "sign in" | "Sign in to Codex" with the methods the agent lists | "Codex · not signed in", amber |
   | Signing in | "signing in…" | "Sign in with ChatGPT in your browser", Cancel, Open the page again | "Codex · signing in…" |
   | Signed in | the account: "ChatGPT Plus" | no card | normal parts |
   | Failed | "sign-in failed" | "Sign-in failed" with the agent's own message; Try again, the other method, Cancel | "Codex · not signed in", amber |

   The list of agents with its actions (Set as default, Install / Update / Remove with size, Sign in / Sign out with account, later Add from the ACP registry) lives in **Settings › Agents** (the Settings redesign branch; named, not drawn). No dock row, rail item or status-bar item. On the phone, ChatGPT sign-in opens the browser on the Mac.
4. **Rows: replaced by round 4 (§ Round 4).** The right column still holds only words you act on. The tooltip starts with the agent: "Codex · 6 Astra · High · 16:12 · 49 min ago". A sign-in lost later is an ask: Needs you, home row "↑ asks", phone subtitle "asks: sign in to Codex".
5. **Tool call gates refuse at pick time (Q5 A).** In a repo (and its worktrees) with Tool call gates, agents without `can.callGates` are dimmed with "can't run here" wherever an agent is chosen; the reason line reads "‹agentLabel› can't run here: this repo has Tool call gates". Nothing installs or starts. If ⌘N or + lands on a non-gating default, the empty session shows that card with "Start with Claude instead" (a new Claude session, the typed text moves). Land gates stay in the core for every agent; a gated landing is reviewed by Claude.
6. **Keys.** ⌘N: new session with the default agent. ⌃⌘N (new): New session with…, the agent list. In the list: type to filter, ↑ ↓, ↩ start, Esc close. ⌥⌘N not used.

## Round 3 (29 Nov 2026): where model, effort and mode live; places that start sessions

The user's words: "в графах кроне и других местах тоже надо разрешить выбирать модели"; about the composer menu: "я вообще еще не уверен на счет пикера моделей через окно компоузера как-то чуть перегруженно пока что выглядит". The user took the designer's picks: Q0 A, Q1 A, Q3 A, Q4 B. Brief `design/codex-agent-brief/prompt-r3.md`, page `round-3.html`; boards `R3-*` here.

| Board | Shows |
|---|---|
| `R3-Composer-1280-Mate` | Q0: Claude session, "Opus 5.5 · High" open as its own picker (Model and Effort columns) |
| `R3-Composer-640-MateLight` | Q0: Codex session, the agent a plain label, "6 Astra · High" open |
| `R3-Cron-1280-Mate` | Q1: cron job view with the Agent control open; Edit form with an agent that never ran ("Gemini CLI · Default") |
| `R3-Backlog-Start` | Q1: backlog Start popover (closed; open in a gated repo) and the phone task screen |
| `R3-Graph-1280-Mate` | Q3: agent and model on graph nodes, the node detail |
| `R3-Directions` | A/B/C per question with costs, rules and handoff |
| `rounds/R3-Composer-*-r3a` | the composer before the Q0 addition (agent still a part of the chip) |

1. **Q0 A — one quiet chip, in parts.** One line under the composer, same words as before: "Codex │ Auto review · 6 Astra · High · ⋯" (Claude: "Claude │ Auto · Opus 5.5 · High · Merge to main"). The agent is a plain label with no list (fixed when the session is born; hover "Chosen when the session started"). Each other part opens only its own short list: the mode; "model · effort" (Model and Effort columns, the Q1 panel without the Agent column; effort is a column, not the 6-value segment); ⋯ the agent's other options (only when it has any; turns into the amber word "Plan", "Fast" when one is set); Finish (with `can.finish`). No sections. The ring popover stays read-only (sessions-declutter § 4 unchanged); § 5 changes from one menu with three sections to parts with their own lists. The sources stay those of § 2 (agent options by category, `can`). Phone: the session sheet stays, with the same parts as rows.
2. **Q1 A — one control in forms.** "Codex · 6 Astra · High ⌄" opens one panel with Agent | Model | Effort columns. The Agent column keeps the Q3 state words, the Q5 dimming and Manage agents…. Model and Effort list what the agent reported in its latest session here (the catalog); an agent that never ran here reads "Gemini CLI · Default" with only Default in both columns, and the panel says its list fills in after its first session. Used in: the cron job view (set in place, saved on pick, like When missed) and its Edit form; the trigger view; the backlog Start popover (Agent row; Mode lists the picked agent's modes, Last used is per agent); a graph node's detail. Phone: three rows (Agent, Model, Effort) in one group, each pushes its list; `primary.start` gains models and efforts per agent.
3. **Q3 A — graph nodes.** An agent node's kind word becomes its agent ("Claude"); a line under the name gives model and effort ("Opus 5.5 · Max"), like a check node's "$ make test" line. The node detail (side panel) holds the Q1 control and writes the graph's JSON. In gate review graphs other agents are dimmed: "Codex can't review a landing yet".
4. **Q4 B — triggers.** No Edit form. The trigger view gains an Agent row with the Q1 control, set in place and saved on pick; the Does line reads "Start an agent · Codex · 6 Astra · High · new session". Prompt and event stay read-only.

Round 3 fill-ins: Claude's Sonnet 5.5 / Haiku 5.5 and Low / Medium efforts; how "sonnet"/"opus" in graph files map to display names; the phone task screen layout; the node detail as a side panel; built-in graphs' node detail read-only (a per-repo model override is open).

## Round 4 (29 Nov 2026): which agent and model a row runs

**Overruled 30 Nov 2026 by the user**: rows show no tile and no short model name on the Mac and the phone ("пока убираем, потом будем думать"); the tooltip and search keep the agent words. The ⋯ part of the composer chip is not drawn in a top-level session while all of the agent's other options are off; their switches then sit at the end of the Finish list (round 3 Q0 said "only when it has any"). See `docs/agents.md` § Agent modules and § Status (the composer chip).

The user, after round 3: "еще бы тут в списке можно было как-то понимать какая модель, правда пока без идей как именно". Round 4 (a faint model word), 4b (our own line marks + letter) and 4c (six ideas) are in `design/codex-agent-brief/boards/r4*`, pages `round-4*.html`. The user rejected 4 and 4b ("не какая-то херня, нужны еще идеи"), picked 4c idea 4 (an agent avatar on every row) and asked: "4 так а почему тут не добавить лого самих моделей openai/antropic?". The orchestrator dropped its own "no brand logos" brief rule (the user's positioning rule covers only copy). Final boards: `R4F-*`.

| Board | Shows |
|---|---|
| `R4F-Drawer-640-MateLight` | the ⌃⌘S drawer, mixed rows, a maker tile on every row, a short model name off the default |
| `R4F-C-Agents` | the phone Agents list, dark, the same tiles |
| `R4F-Tiles` | the tile set in Mate light and dark at 14 px (tree), 22 px (phone) and 4×, with and without the model name, the monogram fallback, the final rule |

1. **Tile on every row.** After the status glyph (order: status glyph, 4 px, tile, title): a neutral rounded square, 14 px in the tree, 22 px on the phone, holding the maker's mark from the vendor's official file: Anthropic for Claude, OpenAI for Codex, Google's Gemini mark for Gemini CLI. Black on light themes, white on dark; never recoloured or reshaped; no colour per agent. An Opus-only tree reads as one quiet column of the same mark, "like a sender column".
2. **Model.** A faint (t3) monospace short name after the title, only when (agent, model) differs from the default pair in Settings › Agents: `son`, `hai`, `6as`, `62sol`. None for the default pair and for a Default model. Short names come from the agent module (at most 4–5 characters).
3. **Status vs tile.** The status glyph stays a coloured line circle in its own column at the left edge; the tile is a filled neutral square with a black or white mark. Shape, fill and colour differ; the tile never takes a status colour.
4. **Fallback.** No known mark (OpenCode, any registry agent): a monogram tile, the first letter at 14 px, up to two letters at 22 px and up.
5. **Phone.** Same order: the status circle, a 22 px tile, the title, the short name at the end of the title line. The subtitle keeps only action words.
6. **Words stay.** Tooltip "Codex · 6 Astra · High · 16:12"; search finds "Sonnet", "son", "Codex"; the tile's accessible name is "Codex · 6 Astra".
7. **Brand use.** Use only the files and rules of each vendor's brand kit (minimum size, clear space). If a kit forbids its mark at 10–14 px or inside a tile, that agent falls back to its monogram. Check each kit before the build.

Not drawn: the vendor marks themselves. The designer would not draw the Anthropic, OpenAI or Google marks; the boards show a hatched slot sized for the official file. The build drops in the files from the brand kits. Fill-ins: Gemini CLI, OpenCode, the extra registry agent, the short names `6as`, `62sol`.

## Ruling of 23 Dec 2026: agents in Settings, a start without Claude

Card #43 of the Factory board; the user approved the frames. It replaces "Claude is always the default agent" and the Claude Code section of Settings › Agents.

1. Settings › Agents starts with "New sessions start with": one radio row per agent, its state in one line, at most one repair button at the right. No "Not connected", no "Connect Claude Code": Clubmate's own sessions never needed it.
2. The marked agent starts by ⌘N, + and from the phone. Cron jobs, triggers, graph nodes, gate reviews and Voice mode stay with Claude, and their forms show it.
3. A new user picks on the first screen: "Start with Claude or Codex". Codex starts with no Claude login. Mac, iPhone and iPad show the same screens.
4. ⌘N with Codex in a repo with Tool call gates opens a page that says why and offers Claude there.

How the build differs from the frames: Cancel on that page has no ⎋ (the app keeps ⎋ for itself); the note of a session that installs its agent names the account in full ("with a ChatGPT account"); the phone says "your Mac" where the frame has the name of the Mac; the phone has no Node and git buttons.

## Deviations and checks (agent's notes)

- **⌃⌘N is free**: no `ctrl+cmd+n` in `client/ClubmateKit/Sources/ClubmateKit/Shortcuts.swift` or `docs/shortcuts.md` (29 Nov). The designer's fallback ⇧⌘N is taken (New Home Terminal): do not use it.
- **Top bar**: the boards draw a 28 pt top bar; the app uses the native toolbar (`design/features/sessions-declutter/rules.md` § Deviations).
- **Fill-ins** (dashed magenta underline on the boards): Gemini CLI, GitHub Copilot, OpenCode and their states; "install" with no size; the Advisor row in Finish; "Codex options" holding Collaboration mode and Fast mode (only if codex-acp gives them no category); children start with the parent's agent unless the parent names another (the spec says the same); "46%".

## Open

- **Vendor marks.** The brand kits' rules for Anthropic, OpenAI and Google marks at 14–22 px inside a tile are not checked; the files are not in the repo. Backlog #1447 holds this and the other open points.
- AFK is not in `can` (today it shows only for Claude on the phone): add it to `can` or make it core.
- What running non-gating sessions do when a repo turns Tool call gates on later: the gates owner decides.

## Where it lands (agent's note, not the designer's)

Rules are decided in the Go plugin and sent as fields (`agentLabel`, `can`, the agent list with state words, `nonDefault` chip parts); the Mac and the phone render them (CLAUDE.md). Each slice updates `docs/agents.md`, `docs/sdui-protocol.md`, `plugin.json` texts and, for keys, `docs/shortcuts.md` in the same commit.

- **a · session**: `agentId` set at birth, immutable; born from ⌘N, +, New session with, the worktree dialog, the phone's Send, children.
- **b · sidebar head**: + split button; ⌄ menu; the agent list (order, state words, dimming, filter past 8, Manage agents…).
- **c · worktree dialog**: Agent field.
- **d · composer chip**: round 3 Q0 A: parts with their own lists, agent a plain label.
- **j · row tiles**: round 4 final: `agentMark` (vendor file or monogram) and `modelShort` (off the default pair) decided in Go and sent per row; the Mac tree and the phone draw them; tooltip, search and accessible name carry the words.
- **i · forms**: round 3 Q1 A control in cron (view + Edit), triggers (view), backlog Start (Mac, phone), graph node detail; model catalog per agent; Q3 A node lines; gate graphs Claude only.
- **e · header**: ring with `can.context`, else ⓘ; popover Agent line; Context, Limits, Slot, ⌘I by `can`.
- **f · states**: one core state machine per agent; the cards and the Q5 refusal.
- **g · phone**: New Session title picker; chip from cached options; Agent locked after Send.
- **h · docs/shortcuts.md**: ⌃⌘N and the list keys; ⌘N text "new session with the default agent".
