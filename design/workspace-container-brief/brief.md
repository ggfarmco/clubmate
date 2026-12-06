# Workspace container: tabs of activities (brief, 6 Dec 2026)

Mac only. The iPhone and the iPad keep their native screens for now. Status: final and settled after the Fable review (6 Dec 2026). Rules: `design/features/workspace-container/rules.md`.

## The user's words (6 Dec 2026, verbatim)

> 1) Этот экран что я выделил красным - он по дефолту не привязан ни как какому из плагинов, он по сути контейнер который можно разделить до 4ех частей максимум и +scratch pad. Что именно в каждом куске этого контейнера запущено решает пользователь.
> 2) Что именно запущено решает пользователь и это отображается в табах, я думаю иконки должны быть nvim/wiki/backlog, если агент - то лого модели. Плагин должны отдавать того Активити.
> 3) Плагин только знает про то какие Активити у него запущены и в каком они состоянии, максимум отвечает за сайдбар, а само расположение в контейнерах они могут не знать.
> 4) Чтобы дальше было понятно Активити в агентах - 1 сессия, nvim - 1 инстанс, терминал - 1 инстанс терминала.
> 5) Ничто не запрещает 1 Активити поместить в 2 контейнера. Как пример, можем представить таб nvim/агент + таб вики/агент

Later the same day:

> + хочу чтобы можно было спрятать сайдбар, тогда кнопка разворота будет в начала таббара

> И у nvim тоже теперь будет сайдбар который будет показывать список инстансов. По типу как в терминале

Sketch: `user-sketch-2026-12-06.png`. The red box is the whole main area right of the sidebar. On top: tabs "session", "session | nvim", "…". Red lines split the area into parts.

## Requirements

| # | Requirement |
|---|---|
| R1 | The main area (right of the sidebar) is a **container** that belongs to no plugin. It splits into **at most 4 parts**, and there is also a **scratch pad**. The user decides what runs in each part. |
| R2 | **Tabs** on top of the container. A tab is one layout of activities. The tab shows the icons of its activities: nvim, wiki, backlog, terminal; for an agent session the **logo of its model**. |
| R3 | A plugin publishes its **activities** and their **state** (running, needs you, done…). It owns at most its sidebar. It does not know where its activities are in the container. |
| R4 | An **activity** = one agent session, one nvim instance, one terminal instance, a wiki page, a backlog view (task, list). |
| R5 | **One activity can be in two tabs.** Example: tab "nvim \| agent" and tab "wiki \| agent" show the same agent session. |
| R6 | The **sidebar can be hidden.** While it is hidden, the button that shows it again is at the **start of the tab bar**. |
| R7 | **nvim gets its own sidebar** (a dock slot) that lists its nvim instances, as the Terminals sidebar lists terminals. |

## What made tabs complex last time (shell rounds 1–4)

Boards: `design/shell-brief/round-4.html` (S4-1 tab strip, S4-2 storyboard). The user, after round 4: "I do not like the tab scheme you propose; it looks complex and not clear." What was there:

- **Every open made a tab.** Each click on a row opened a new tab, so tabs grew without the user's wish; the strip needed narrowing, scrolling and an overflow menu (S4-1 frame 4).
- **Pins and closed pins.** Pinned tabs with ⌘1…⌘9 numbers, a dim pinned tab with no panes, ⌥⌘P.
- **Preview tab** (rounds 3–4, then dropped), and "bring" (⌥-click moves a pane from another tab).
- **Focus history across tabs:** ⌘W on the last pane closes the tab and goes back to the tab in front before; ⌃⌘↑ ⌃⌘↓ walk tabs, ⌥⌘[ ⌥⌘] walk history.
- **One thing, one place** (focus rule 4) made "bring" a move, so a session jumped between tabs.

The new model must avoid these. Proposed guard rails for the designer (it may challenge them):
- A tab is made **only on purpose** (⌘T or a + button). A plain click on a sidebar row shows the activity in the **part with the keys** of the tab in front; it never makes a tab.
- **No pins, no preview tab, no overflow history.** Few tabs: the user makes them.
- One activity in two tabs is **a view, not a move**: both tabs show the same live activity.

## Today (landed 6 Dec, `design/features/shell/rules.md`)

Sidebar (the picked plugin's tree) + dock at its foot; the main pane shows the row picked last; one vertical split; ⌘J scratch screen (worktree nvim + chat column, sidebar as drawer); "Main · Scratch" switch in the first pane header; bottom band (dock + status line); focus rules 1–7. Terminals plugin has a sidebar that lists terminal instances (SF-3).

## Constraints

- Mac only. The Companion keeps its native screens (Agents, Backlog, Docs, Inbox, More). The Mac ↔ phone protocol only gets additions (`docs/remote.md` § Compatibility).
- Plugins expose activities and states, not layouts. What a state means ("needs you") is decided in the plugin and sent as a field; the Mac only shows it.
- nvim: one per worktree today; R4/R7 make it "one instance" with a list. A terminal has one size: an nvim or terminal shown in two tabs at once renders in one place at a time (the designer must say how the other tab shows it).
- Focus rule 2 stays: only the user's own click or key changes tabs, layout, focus. An agent, a cron job or the phone never opens a tab.
- Glass ground 60 %, opaque panes, 8 pt gap, 32 pt pane header, Mate dark and Mate light (`design/tokens/roles.json`, `cm.css`).
- Keys: `docs/shortcuts.md` is the source of truth; a new key must be free there.

## Open questions (round 1)

1. How a tab is made and named (⌘T, +, from a row; name = its activities' icons + title?).
2. How the split into 1/2/3/4 parts is chosen: layout presets, drag a row onto a part, ⌥-click, keys.
3. Where the scratch pad lives relative to tabs: one per window, one per tab, a pinned last tab, a sheet over the tabs (⌘J).
4. What happens to the sidebar, the dock, ⌘J and the "Main · Scratch" switch.
5. How an activity's state (running, needs you, done) shows on a tab and in a part header.
6. One activity in two tabs: what focus, ⌘W and close mean; how nvim and a terminal (one size) show in the second tab.
7. Narrow widths under 1000 pt: 4 parts do not fit.
8. Keyboard: ⌘1…⌘9 today pick dock plugins; ⌘T, ⌘W, walking parts and tabs.
9. Hidden sidebar (R6): the show button at the tab bar's start; the traffic lights.
10. nvim sidebar (R7): rows, marks, states, how it differs from the Terminals sidebar.

## Rounds

### Round 1 (6 Dec 2026)

Canvas https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, page wc-r1; chat e43ca13b (the shell chat). Prompt `prompt-r1.md`. Boards `r1/WC1-*.png` + `.dc.html`; round page `r1/index.html`. 5 boards in ~7 min.

| Direction | In one line | Concepts | Scratch pad |
|---|---|---|---|
| **A** · count sets layout (designer's pick) | 1 full, 2 side by side, 3 = one left + two right, 4 = 2 × 2 grid; adding a part is one action | 4 | one for the window, a fifth part over the tab in front; Main · Scratch moves to the tab bar |
| B · free splits | split tree by drag and drop, any shape up to 4 | 8 | a tab at the end of the bar |
| C · main + side | a main part and a side column of up to 3 (no grid) | 5 | one per tab: today's nvim + chat pair |

Same in all three: a click on a row shows the activity in the part with the keys, ⌥-click / ⌥↩ adds a part; a tab is made only by ⌘T or +; one activity in two tabs is a view (⌘W hides it in that tab only; ⌥⌘⌫ closes it everywhere); nvim and a terminal draw only in the tab in front, the other tab shows "This nvim is drawn in another place · ↩ Show here"; hidden sidebar: the show button after the traffic lights at the tab bar's start (⌃⌘S); nvim dock slot with a list of instances (Running / Exited).

Designer's guard rails: at most 9 tabs (⌥⌘1…9 reach all, no scroll, no overflow); an empty tab is allowed (⌘W on the last part leaves it empty); an activity is in a tab at most once; closing a tab goes to the tab at its left (no history); tabs have no names, the icons are the name. Agent model logos are drawn as C, O, G letter marks; the real logos go in the build.

New keys (all checked free in `docs/shortcuts.md`): ⌘T new tab, ⇧⌘W close tab, ⌥⌘1…9 tab N, ⌥⌘[ ⌥⌘] previous/next tab, ⌥⌘↩ part fills the tab (A, B) / changes places with the main part (C). B also needs ⌥⇧⌘ arrows and ⌥⇧↩ (free).

Designer's open questions, with the defaults drawn: what the scratch pad holds in A (one activity you put there, or today's nvim + chat pair); ⌘W on the last part (tab stays, empty); tab limit (9); dock order (Agents, nvim, Terminals, Backlog; Wiki and Graphs in More); a fifth part (refused, note in the status line); tab names (icons only); the sidebar accent follows the part with the keys in the tab in front.

### Round 1: the user's rulings (6 Dec 2026, verbatim)

> Направление: как именно распределять должно быть свободным, юзер может хотят 2 вертикальный или 2 горизонтальных контейнера или например сснизу один котнейнер на всю ширину а сверху два разделенных вертикально. Еще посмотри что мы перевключение основа/scratchpad убарли теперь только по хоткию но его мы там тоже не рисуем. На табы красивенько у Rex сделанно, можешь подсмотреть.
> Scratch pad по умолчанию: Пусто

- **Layout is free:** any split of up to 4 parts: 2 side by side, 2 stacked, two on top + one full width at the bottom, and so on. A's fixed shapes are dropped; B's power without B's many concepts.
- **No Main · Scratch switch** on any board: the scratch pad is reached only by ⌘J.
- **Tabs look like Rex** (`design/session-windows-brief/rex/`, `rex-language.md` § 5): a glass capsule bar, the tab in front a raised capsule, program glyph tiles for the activities, then a title.
- **The scratch pad starts empty.**
- Designer defaults kept (no objection): at most 9 tabs, ⌘W on the last part leaves an empty tab, a fifth part is refused, dock Agents, nvim, Terminals, Backlog. Tab names: the user asked for Rex tabs, so round 2 tries icons + the title of the part with the keys.
- Decided by me (default): the scratch pad stays one per window, over the tab in front, as in A.

### Round 2 (6 Dec 2026)

Page wc-r2, prompt `prompt-r2.md`. Boards `r2/WC2-1…6` (`.png` + `.dc.html`), round page `r2/index.html`. 6 boards in ~8 min.

- **Free layout, one rule:** a split cuts the part with the keys in two, right or down (part header buttons, ⌥⌘D, ⌥⇧⌘D). A new part is empty ("Pick an activity") and has the keys; a plain click on a row fills it. ⌥-click on a row splits right and fills, ⌥⇧-click (⌥⇧↩) splits down and fills. Dividers drag. No drag of part headers. Zoom ⌥⌘↩. At 4 parts the split buttons are dim, the status line says "4 parts is the limit".
- **Five concepts:** tab, part, split, zoom, scratch pad.
- **Rex tab bar:** a 32 pt glass capsule; the tab in front a raised capsule; glyph tiles (20 × 20, overlapping 5 pt, up to 4) with a 7 pt state dot, then the title of the part with the keys; + at the right; at 9 tabs titles shorten, + is dim. With the sidebar hidden the traffic lights and the show button are at the bar's left.
- **Split and zoom buttons** show only on the part with the keys and under the pointer; other parts show only ×.
- **Scratch pad in front:** the tabs go dim (tiles only); a raised "Scratch pad · ⌘J back" capsule sits next to them. No Main · Scratch switch anywhere.
- **Under 1000 pt:** one part at a time (zoom always on); the tab's glyph tiles switch parts.
- New keys (all checked free): ⌘T, ⇧⌘W, ⌥⌘1…9, ⌥⌘[ ⌥⌘], ⌥⌘↩, ⌥⌘D, ⌥⇧⌘D, ⌥⇧↩.

Designer's open questions (its pick): the order of splits ("2 on top + 1 full width" only by split down first; accept for now); ⌥⌘T lands as a split down; ⌘B, ⌘I, ⌘\ on the pad (not decided: the pad is no longer the nvim + chat pair); ⌃⌘↑ ⌃⌘↓ puts the next session into the part with the keys even when it holds an nvim (asks); a tab key while the pad is in front hides the pad first; the Scratch capsule next to the dim tabs.

### Round 2: the user's rulings (6 Dec 2026, verbatim)

> Финал?: Ещё раунд
> помимо хоткиев у rex еще есть кнопки вверху справа контейнра которые позволяют создать сплит. Я думаю что сплит можно создать с чем угодно а потом из сайдбара плагина перетащить туда что-то конкретное ну или в новом сплите предлагать на выбор откртыть что-то из недавного ну или мб можно сделать метод у плагина по типу recomen чтобы он по контексту мог понять что можно порекомендовать откртыть или в core это засунунть

- **Split buttons are always visible** at the top right of each part header, as in Rex (round 2 showed them only on the part with the keys and under the pointer).
- **Drag from a plugin's sidebar into a part:** a row dropped on a part fills it (an empty part) or replaces its activity.
- **An empty part offers what to open:** recent activities, and suggestions by context.
- **Suggestions:** a plugin method like "recommend" that knows the context, or the core. Proposal (architecture, for the spec, not a board): each plugin answers a `suggest` call with activities that fit a context (the worktree and the activities of the tab; e.g. Agents: the sessions of this worktree; nvim: the nvim of this worktree; Terminals: its terminal; Backlog: the task the session works on; Wiki: the pages the session read). The core merges them, adds "Recent" (it knows what was shown) and ranks. Plugins still do not know the layout.
- My defaults of round 2 stand (no objection): "2 on top + 1 full width" by split down first; ⌥⌘T opens a terminal as a split down; ⌘B does nothing on the scratch pad, ⌘I and ⌘\ act on the session in the part with the keys; ⌃⌘↑ ⌃⌘↓ change the session only in a part that holds a session (the part with the keys if it holds one, else the first session part of the tab, else the part with the keys); a tab click while the pad is in front hides the pad first.

### Round 3 (6 Dec 2026)

Page wc-r3, prompt `prompt-r3.md`. Boards `r3/WC3-1…5` (`.png` + `.dc.html`), round page `r3/index.html`. 5 boards in ~8 min.

- **Part header:** split right, split down, zoom, close always show, in muted ink; at 4 parts both split buttons are dim on every part. A narrow header keeps the buttons: the worktree label drops first, then the state word becomes a dot, then the title ends with "…".
- **Empty part list:** a filter field (has the keys at once), Suggested, Recent, All… (⌘K filtered to activities), then "or drag a row from the sidebar". 24 pt rows: glyph tile with state dot, title, worktree, the plugin's word; the cursor row shows "↩ Show" or "↩ Start" (not started). An activity already in the tab is left out. An empty tab's Suggested comes from the window (first the session that needs you, then what runs). The empty scratch pad's list is by the tab under it.
- **Drag:** a row of any plugin's sidebar onto a part; one kind of drop; accent edge (1.5 pt), soft wash (`toneBg` accent), label "Drop to show here" / "Drop to replace ‹title›"; after the drop the part has the keys; a drag never splits; a drop of a not-running row starts it. Refused (already in this tab): no wash, a red × on the ghost, the holder blinks once, status line "Already in this tab". Under 1000 pt the drawer stays open during a drag.
- **Plugins send:** activities, state, suggestions (a `suggest` call by context); the core merges, adds Recent and ranks.

Designer's open questions (its pick): keep the plain click, drop ⌥-click and ⌥⇧-click now that the rule is "split first, then content" (keep click, drop ⌥-click); a drop of an exited or not-started row starts it (yes); empty tab Suggested from the window (yes); in the list every letter filters and only arrows move, as in ⌘K (yes); a refused drop only blinks (yes); while the pad is in front only its parts take a drop (asks).

### Round 3: the user's ruling (6 Dec 2026, verbatim)

> Финал?: Да, финал
> пусть фейбл еще глянет с моей стороны все ок

- **Final.** The model of round 3 stays. My defaults sent with the question stand (no objection), and so do the designer's picks:
  1. A plain click or ↩ on a sidebar row fills the part with the keys. ⌥-click, ⌥⇧-click, ⌥↩ and ⌥⇧↩ on a row are gone: split first, then the content.
  2. A drop or a pick of an exited or not-started nvim or terminal starts it.
  3. An empty tab's Suggested comes from the window: first what needs you, then what runs.
  4. In the empty part's list every letter filters; only the arrows (and ⌃N ⌃P) move, as in ⌘K.
  5. A refused drop only blinks the holder; the keys do not move.
  6. While the scratch pad is in front, only its parts take a drop.
- **Key fix (my default, found in the final check):** round 3 drew ⌥⌘↑ ⌥⌘↓ as "go to the part above or below", but in Agents they already go to the transcript and the composer (`docs/shortcuts.md`). They keep that meaning. ⌥⌘← ⌥⌘→ go to the part at that side; the new ⌥⇧⌘↑ ⌥⇧⌘↓ (free) go to the part above or below.
- **Fable review** of the final set: the user asked for it; the orchestrator starts it on this branch.

### Final set (6 Dec 2026)

Page wc-final, prompt `prompt-final.md`. Boards and rules: `design/features/workspace-container/`.

### Fable review of the final set (6 Dec 2026)

Review session agt_6f1d40723ddd3bc3 (Fable 5.2, asked by the user) gave 15 findings. Fixed in `rules.md` without a redraw (Claude Design is at 97 % of the weekly limit); where a board is now wrong, `rules.md` § "Where the boards need a note" says so:

1. Split keys are ⌥⌘\ and ⌥⇧⌘\: ⌥⌘D is the macOS key "Turn Dock Hiding On/Off".
2. A click, ↩, ⌃⌘↑ ⌃⌘↓, ⌃⌘1…9, ⌃⌘J, ⌃⇥ or a "Needs you" row on an activity the tab already shows gives its part the keys; nothing is replaced.
3. Open in nvim (gf, ⌘D, ⌘R, offer cards, chips): the tab's nvim part gets the keys; else a split right; at 4 parts it replaces the part with the keys.
4. Bound content (aside, ⌘I, Tour, ask page) shows inside its session's part; every page a sidebar row opens is an activity.
5. nvim: one per worktree; the nvim sidebar lists every worktree, with Not started rows.
7. The "in 1 tab" / "in no tab" marks are drawn by the core.
8. ⌥⌘T, ⌥⇧⌘T, ⌘N use the worktree of the part with the keys.
9. Tab edge cases: ⇧⌘W on the first or only tab, ⌘W in an empty tab or the sidebar, ⌥⌘[ ⌥⌘] with the pad in front, tab drag, × on hover.
10. An activity that goes away leaves an empty part; an nvim starts when its tab comes in front.
12. "This nvim is drawn in another place" has no action. The pad stays as ruled (over the tabs, ⌘J only).
14. ⌘B does nothing in the main area.
15. Board notes: the dock "+", no "1 need you" on WCF-1 f6.

Open, the user rules on them: 6 (a click and the walk keys use different target rules), 11 (a drop of an activity already in the tab: refuse or move), 13 (zoom in the first build).

### Fable review: the user's rulings on findings 6, 11, 13 (6 Dec 2026, verbatim)

> Finding 6 (клик по строке сайдбара): Как ⌃⌘↑/↓
> Finding 11 (drop активити, которая уже в табе): Отказ
> Finding 13 (zoom): Оставить

- **6:** a click or ↩ on a session row uses the same target as ⌃⌘↑ ⌃⌘↓: the part with the keys if it is empty or holds a session, else the first part of the tab that holds a session, else the part with the keys. "An empty part with the keys first" is my default, so "split first, then the content" still works for sessions (WCF-3 f3 stays correct).
- **11:** the refused drop stays as drawn.
- **13:** zoom stays. While a part is zoomed, a split, a click, a drop and the part-walk keys first end the zoom, then do their work (the orchestrator's default).

The design is settled.
