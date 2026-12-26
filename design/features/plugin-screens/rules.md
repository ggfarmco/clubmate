# Plugin screens · rules (Claude Design final set, 10 Dec 2026)

Mac only. The iPhone and the iPad do not change. Built, except VS Code and lazygit (decision 21).

**One plugin = one screen.** ⌘1…⌘9 or the dock switch the whole screen: the plugin's sidebar and its main area. No tabs, no parts, no scratch pad, no split. Each screen comes back as it was left. ⌘J goes between a session and the nvim of its worktree.

Canvas "Clubmate · No tabs" (page `final`, version 1796899038-7851). The brief, the prompts of round 1 and the notes on the stopped final set of its direction A are in git only: 16c19a812, `design/work/no-tabs/`. The prompts of this set are in the chat.

## What this file replaces

| File | Replaced | Stays |
|---|---|---|
| `../shell/rules.md` | § The model, § Scratch screen, focus rules 3, 4 and 7, § Keys, § Under 1000 pt, decisions 2, 3 and 7; "a dock pick changes only the sidebar"; "N need you only with the sidebar hidden"; the nvim marks and every "put into the split" of § Worktree row | § Sidebar, the worktree row menu, § Bottom band and status line, § Offer card, § Full screen, focus rules 1, 2, 5 and 6 |
| `../workspace-container/rules.md` | All of the main area: tabs, parts, splits, zoom, moves, views, the scratch pad, suggestions, its keys | § nvim sidebar; one nvim per worktree (decision 20); the activity states that a plugin sends |
| `../tab-model/rules.md` | All, except the next column | ⌥⌘⌫ ends the thing, with its sheets (Quit nvim: Save All and Quit · Discard · Cancel) |
| `../compact-tab-header/rules.md` | The tab bar, the capsule, tiles, the tab and part menus, split, zoom and close in a tag, decision 11 | The name tag: its place, look, sizes and times; the narrow order of an open tag without the split items; the plugin decides the ring's warning (decision 4) |
| `../tab-keys/rules.md` | § Keys, the drawer that a plugin pick opens while the sidebar is hidden, the digits on tabs, one hidden flag per window (decision 24) | Digits on the dock slots, now with ⌘ held; digits on session rows with ⌃ held |
| `../chat-panel/rules.md`, for Neovim only | The header bar H1 (a name tag now), the list of all open sessions of the workspace (only this worktree's now), the stack below 1100 pt | The composer, its context chips, N, the stored pick per worktree; all rules for Wiki and the iPad |

## The user's words

> Я крч думаю что надо табы убирать. Фича была интересная но оказалась неудобная. Много паттернов сломалось привычных. А еще это странное дублирование появилось, не уверен что это то что надо. Мне кажется нам хватит того чтобы мы могли просто несколько nvim запускать как сейчас, изначально это и была основная идея. (9 Dec 2026)

> Наверное хочется +- вернуться к той схеме как у нас было до перехода на табы. Где мы просто переключали экраны под плагины (10 Dec 2026)

Before this, on 10 Dec, the user picked direction A of round 1 (ask-1). The second message changed its premise, so the model below replaces it.

## Boards

`index.json` builds all boards on one page: `node scripts/design/boards-page/build.mjs design/features/plugin-screens design/system/assets design/features/plugin-screens/index.json <out.html>`. `page.css` puts the frames in one column at 1:1.

| Board | Shows |
|---|---|
| `NTF-1-Agents` | One session, an aside beside it, "Needs you", the tags at rest and open, Mate light |
| `NTF-2-Neovim` | The list, the nvim and its chat; not running, starting, exited; the session menu; chat hidden with a two-pane diff; an agent of another worktree waits |
| `NTF-3-Flow` | ⌘1 → ⌘J → another nvim → ⌘4 → ⌘2 → ⌘J, then ⌥⌘T and back |
| `NTF-4-Sidebar-hidden-800` | 1280 without the sidebar, the window buttons in the corner; 800 in Mate light |
| `NTF-5-Rules-keys` | Where things open, close and hide, keys, numbers, losses |
| `rounds/NT1-*` | Round 1, not used: A two screens with one ⌘J, B the nvim is the split, C an nvim per Mac window, and the comparison. `rounds/round-1.json` builds them |

### Where the boards need a note

| Where | Drawn | Build |
|---|---|---|
| All | Model mark "C" | The real Claude, OpenAI and Gemini marks |
| NTF-1 tags | The "repos pill" is a branch name | The pill that exists (repos of a task); no branch pill |
| NTF-1 tags | The sample badges | The plugin marks which badge waits for the user, as a field; the Mac does not decide it |
| NTF-1, NTF-5 | Open tag 28 pt, "Needs you" row 38 pt | 26 pt and 40 pt, as built |
| NTF-3 frame 7 | Terminals as a tree by worktree | The plugin's list of today |
| NTF-3 frame 4 | A short Backlog sidebar and page | Today's views |
| NTF-5 keys, ⌃⌘J row | "On any screen: Agents at that session" | With the exception of decision 8 |
| NTF-5 close, chat column | After ⌥⌘⌫ the column shows the newest open session of the worktree | The session list of the worktree (decision 14) |
| NTF-4 status line | No "⌃⌘S sessions" | No show-sidebar button: it is in the corner tag (`design/features/sidebar-button/rules.md`, 10 Dec 2026) |

## The screens

| Screen | Sidebar | Main area | Beside it |
|---|---|---|---|
| Agents | "Needs you", the session tree, the docked rows | The picked session, run, gate or ask page | An aside, the Tour, the context (⌘I), bound to the session |
| Neovim | The nvims by worktree: Running, Exited, Not started | The picked nvim | The chat column, 392 pt |
| Terminals | The terminals | The picked terminal | — |
| Wiki | The page tree | The page | Its chat (⌘B), as today |
| Backlog, Cron, Triggers and the others | Their tree | Their page | — |
| VS Code, lazygit (when turned on) | Decision 21: later the worktrees, as the nvim list; in this build the tree that was there | Their page | — |

**Chat column.** It shows the session shown there last for that worktree, else the newest open session of the worktree, else "No open session in ‹branch›" with New session (N). It holds only sessions of the nvim's worktree. Its title opens the menu of those sessions.

**First visit of a screen.** Nothing is picked and nothing starts: the plugin's empty state, the keys in its tree.

## Where a thing opens, and who gets the keys

A thing opens on its own plugin's screen.

| The user does | Screen in front | The keys |
|---|---|---|
| Click or ↩ on a session row | Agents | The prompt |
| Click or ↩ on an nvim row; a Not started one starts at once | Neovim | The nvim |
| ⌘1…⌘9, a dock click | That plugin, as it was left | Where they were there last; with the sidebar hidden never in the tree |
| ⌘J on Agents | Neovim: the nvim of the session's worktree, started when needed, with that session's chat | The nvim |
| ⌘J on a run, a gate or a closed session | No change; "No worktree for this page" | No change |
| ⌘J on Neovim | Agents, at the session of the chat column | The prompt |
| ⌘J on Terminals | Neovim: the terminal's worktree | The nvim |
| ⌘J on any other screen | Neovim: the nvim used last; none: no change, "No nvim yet" | The nvim |
| ⌃⌘J ⌃⇧⌘J, a "Needs you" row, a notification | Agents, at that session | The prompt |
| ⌥⌘J, "N need you", ↩ on the "Needs you" header (a click folds it; the user, 26 Dec 2026) | The decision flow, over every screen; ⎋ returns to the screen, the selection and the pane before it (the user, 22 Dec 2026) | The step |
| The same, Neovim in front, the session is of the worktree on screen | Neovim: the session in the chat column (an ask page still goes to Agents) | The prompt |
| ⌃⌘↑ ⌃⌘↓, ⌃⌘1…⌃⌘9 | Agents | The prompt |
| gf, a file link, ⌘D, ⌘R | Neovim, at the session's worktree | The nvim |
| A click on an offer card | The plugin of what it offers | There |
| ⌥⌘T | Terminals: the terminal of the current worktree, started when none runs | The terminal |
| ⌥⌘T on Terminals | The screen that was in front before, however the user came | Where they were |
| ⌘N | Agents, a new session; with the keys in another plugin's tree, that plugin's New | The prompt, or that plugin's field |
| N in the chat column's list | Neovim: a new session of the worktree, in the column | The prompt |
| An agent, a cron job, the phone | No change | No change |

## Close and hide

| Keys in | ⌘W | ⌥⌘⌫ |
|---|---|---|
| Chat column | Hides it, as ⌘B | Close Session; the column shows the session list |
| Aside | Hides it; ⌘] shows it | Closes it, asks when something is unsent; × does the same |
| Tour, context | Hides it | — |
| Session | Nothing | Close Session |
| nvim | Nothing | Quit nvim, asks on unsaved buffers |
| Terminal | Closes it, asks while a process runs | The same |
| A page, the sidebar | Nothing | Nothing |

After `:qa` or Quit nvim the row is under Not started and the main area shows "nvim is not running · ↩ Start". After a crash: "nvim exited · ↩ Restart". The chat column works in all these states.

## Who waits, while Agents is not on screen

- "N need you" is in the status line on every screen but Agents, and on Agents while its sidebar is hidden.
- An nvim row has an amber dot when a session of its worktree needs the user. The plugin sends it as a field.
- The dock dot stays.

## Name tags

Changed by card #60 (Dec 2026): the panes have a page header of 48 pt in place of name tags (`client/Clubmate/Windows/PageHeader.swift`; the session's header is in `docs/agents.md` § Status). The table below is the set of 10 Dec.

| Place | At rest | Open adds |
|---|---|---|
| Session on Agents | Mark with state dot, ring (with % when it has the keys), a badge that waits for the user | Title, repos pill, the other badges, Stop, docs, nvim (⌘J) |
| Aside | Glyph, Send back | "read only", from ‹parent›, Full page, Keep, × (closes) |
| Chat column | Mark, ring | Title with the session menu, Stop, Agents (⌘J), hide |
| nvim | No tag: the list names the worktree and nothing covers line 1 | — |

## Sidebar hidden, and narrow windows

- **No top row.** The traffic lights hide with the sidebar. They show with the show-sidebar button in a glass tag while the pointer is in the top-left 120 × 48 pt, each on the pixel it has in the sidebar header (`design/features/sidebar-button/rules.md`, 10 Dec 2026).
- **The dock stays** (the user, 21 Dec 2026, `design/features/dock-hidden/rules.md`): the dock row is in the bottom band with the sidebar shown, hidden or a drawer, its icons on the same pixels.
- **Status line:** right after the dock the name of what is on screen, while no sidebar is on screen: the session on Agents, the worktree on Neovim. "N need you" is in the right group, before the bell. The window drags by the status line, as today.
- **Hidden is per plugin** (the user, 18 Dec 2026): ⌃⌘S hides or shows the sidebar of the plugin in front only, and each screen comes back with its sidebar as it was left there. A plugin key opens no drawer: the picked plugin shows its sidebar as it was left.
- **Chat column:** beside the nvim while the nvim keeps 600 pt: from a 1280 pt window with the sidebar shown, from 1016 pt with it hidden. Narrower, ⌘B slides it over the nvim from the right, and the nvim keeps its size.
- **Under 1000 pt** the sidebar is a drawer (⌃⌘S). ⌃⌘S, ⎋ in its tree or a row pick closes it. It has no dock of its own and ends above the band. A dock click while it is open switches the screen and leaves the drawer open with the new tree; a click on the picked plugin closes it.
- ⎋ hides nothing else.

## Keys against today

`docs/shortcuts.md` changes in the commit that binds a key.

| Key | Today | New | Mark |
|---|---|---|---|
| ⌘1…⌘9 | Tab N | The Nth plugin in the dock order, More counted: Agents, Factory, Neovim, Terminals, Backlog by default | changed |
| ⌥⌘1…⌥⌘9 | The Nth plugin | Free | gone |
| ⌘J | The tab's scratch pad | Session and its nvim | changed |
| ⌘B | Wiki chat | Also the chat column on Neovim | changed |
| ⌘W | Takes the part away | § Close and hide | changed |
| ⇧⌘W | Closes the tab | Closes the window | changed |
| ⌘N | New session in a new tab | New session on Agents | changed |
| ⌥⌘T | The worktree's terminal as a part | Terminals, and back | changed |
| ⌥⇧⌘T | One more terminal as a part | One more terminal, on Terminals | changed |
| ⌃⌘↑ ⌃⌘↓, ⌃⌘1…⌃⌘9, ⌃⌘J ⌃⇧⌘J | A session in the tab | Agents at that session (⌃⌘J: decision 8) | changed |
| gf, ⌘D, ⌘R | nvim in the tab | The Neovim screen | changed |
| ⌥⌘← ⌥⌘→ | Part at that side, sidebar | Sidebar, main area, column or aside | same |
| ⌥⌘⌫, ⌃⌘S, ⌃⇥, ⌘\ ⇧⌘\, ⌘[ ⌘], ⇧⌘↩, ⇧⌘K, ⌘I, ⌘. | | | same |
| ⌘T, ⇧⌘[ ⇧⌘], ⌥⌘\ ⌥⇧⌘\, ⌥⌘↩, ⌥⇧⌘↑ ⌥⇧⌘↓ | Tabs, splits, zoom, parts | Free | gone |

## Restart and first start

- **Restart:** the screen in front, each screen's picked row and the chat column come back. Of the nvims that stopped, only the one on screen starts again.
- **First start after the update, with saved tabs:** Agents with the last session, or Neovim when an nvim had the keys. Nothing is closed; no dialog.

## What the user loses against the tabs

Two sessions side by side; an nvim beside a terminal; an nvim beside a session of another worktree; the scratch pad; zoom; the session tree while an nvim is on screen.

## Decided

The user approved the scheme and the build on 10 Dec 2026 (ask-2).

"Orchestrator default" and "designer" are not the user's rulings.

| # | Question | Decision | Not chosen | By |
|---|---|---|---|---|
| 1 | Tabs | Go | Keep | the user, 9 Dec |
| 2 | The model | One plugin = one screen, "+-" as before 93f3982f5 | Round 1: A, B, C | the user, 10 Dec |
| 3 | The sidebar on Neovim | The list of nvims | The sessions; no sidebar with a picker on top | the user, 10 Dec |
| 4 | A split | None | Only a terminal; one free split | the user, 10 Dec |
| 5 | What "duplication" was | The sidebar and the tabs; the name tags stay | | the user, 10 Dec, ask-1 |
| 6 | The keys after a pick | In the nvim after an nvim pick; in the prompt from "Needs you" | | the user, 10 Dec, ask-1, for direction A; carried over by the orchestrator |
| 7 | Where a thing opens | On its own plugin's screen | In the place with the keys | orchestrator default |
| 8 | "Needs you" for the worktree on the Neovim screen | In the chat column | Always Agents | the user, 10 Dec, ask-2 (the designer's pick: the answer is beside the code and saves two screen switches) |
| 9 | A click on a Not started nvim | Starts it, as today | Shows "↩ Start" first (the orchestrator's default) | designer: a pick has one meaning |
| 10 | ⌘J from Terminals | The terminal's worktree | The nvim used last (the orchestrator's default) | designer: a terminal has a worktree |
| 11 | ⌘J, ⌥⌘T, ⌘W, ⌘B, ⇧⌘W, the free keys, restart, first start | As above | | orchestrator default, kept by the designer |
| 12 | "N need you" and the amber row dot | On every screen but Agents; on the nvim row | The dock dot alone: too small, and hidden with the sidebar | designer |
| 13 | A tag on the nvim | None | A tag with the worktree: it covered line 1 | designer |
| 14 | The column after ⌥⌘⌫ on its session | The session list, as today (`docs/agents.md` § Chat panel) | A jump to another session: the designer drew it and warned that it can surprise | this file |
| 15 | Traffic lights with the sidebar hidden | Hidden, shown in the corner under the pointer | A 36 pt strip, always in sight | the user, 10 Dec, ask-2 (the designer's pick) |
| 16 | The aside's header row | Moves into its tag; Send back stays in sight | The row of today | designer |
| 17 | Badges in a resting tag | Only those that wait for the user | None; all | designer |
| 18 | The name in the status line, sidebar hidden | Session or worktree | Nothing | designer |
| 19 | Chat beside the nvim | While the nvim keeps 600 pt, else a sheet | Beside from 1000 pt: the nvim gets 320 pt | designer |
| 20 | A plugin key with the sidebar hidden | No drawer; the keys where they were | The drawer of today | designer |
| 21 | VS Code and lazygit | Later, as its own task: the worktrees at the left, a dock slot and a ⌘ number when turned on. In this build ⌘K opens them, as today: their page in the main area at the worktree of the nvim on the Neovim screen, else home; the sidebar keeps the tree it had | In this build (the designer's pick) | orchestrator; told to the user in ask-2 |
| 22 | First visit of a screen; ⌥⌘T after ⌘3; a dock click in the drawer | As above | | designer |
| 23 | N and ⌘N on Neovim | N in the column's list stays in the column; ⌘N goes to Agents | ⌘N into the column | N: as today; ⌘N: the user, 10 Dec, ask-2 |
| 24 | The sidebar's hidden state | One per plugin, stored | One per window (tab-keys, 7 Dec, made for tabs) | the user, 18 Dec: «на агентах видеть, в nvim скрыть» |
| 25 | The dock row while the sidebar is hidden or a drawer | Always on screen, the icons on the same pixels, as wide as the sidebar, at least 272 pt (`design/features/dock-hidden/`, A) | It goes with the sidebar (until then); B: the icons first, the workspace name after them | the user, 21 Dec 2026 |
