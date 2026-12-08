# Tab model — concept (8 Dec 2026)

Mac only. A concept, not a spec: no code changed, nothing built, nothing run in the app. All "today" facts are read from the code on `main` (22ccef934). Rules that this text changes are in `design/features/workspace-container/rules.md` (below: "rules.md").

The user, 8 Dec 2026: «А как теперь nvim закрыть? Крч мне кажется у нас плохо пока проработана логика взаимодействия с табами. Иногда есть проблема что я в скрэтчпад случайно могу заменить nvim сессию чем-то другим. И это в целом проблема что логика взаимодействия с табами неочевидная и сложная чуть + scratchpad никак не виден в табе, а я думал что он будет показывать как будто бы он один из сплитов, в плане в чипсе таба. Надо продумать концепцию и модель работы с этими табами.»

## 1. The model

> **A tab is a desk: up to 4 parts and one scratch pad over them. Each thing lies on the desk once and stays in its place until you take it away. A click only brings a thing in front, or turns the page in a place of its own kind.**

"Own kind": a session and a page are one kind (reading). An nvim is a kind. A terminal is a kind.

Rules that follow:

1. **One desk.** A tab is its parts and its pad. The tab chip shows the two (§ 6).
2. **Once per desk.** A thing is in a tab at most once: in a part or on the pad. When you ask for a thing that the desk holds, its place comes in front (the pad shows or hides) and gets the keys.
3. **A click never replaces another kind.** A session row never pushes out an nvim or a terminal. A page never pushes out an nvim. This is true for a click, ↩, the session keys, ⌥O, gf, ⌘D, ⌘R, ⌥⌘T and an offer that you take.
4. **Like turns over like.** A session or a page replaces a session or a page. An nvim replaces an nvim. A terminal replaces a terminal. The thing that leaves runs on.
5. **No place of its kind: a new part.** It opens next to the part with the keys (a terminal below, all others at the right).
6. **4 parts is the limit, and nothing is pushed out.** At 4 parts the status line says why. You close a part or drop the row on a part.
7. **Only your drop replaces another kind.** The label says it first: "Drop to replace ‹title›".
8. **⌘W takes the place away. ⌥⌘⌫ ends the thing.** The two work for every kind (§ 5). ⇧⌘W closes the desk; its things run on.
9. **The pad shows on ⌘J, on a click on its tiles, and when you ask for a thing that is on it.** Nothing else shows or hides it.
10. **Only you move things.** An agent, a cron job, a trigger or the phone never changes a desk (rules.md § Focus rules 2, not changed).

Where a thing goes (one order for every "show X" that is not a drop):

| Step | Target |
|---|---|
| a | The place on this desk that holds X: it comes in front |
| b | The part with the keys, if it is empty or holds X's kind |
| c | The part of X's kind that had the keys last, in the layer in front |
| d | The part of X's kind in the other layer (pad ↔ parts): that layer comes in front |
| e | An empty part of the layer in front |
| f | A new part next to the part with the keys |
| g | At 4 parts: refused, "4 parts is the limit · ⌘W closes one" |

## 2. Inventory

Paths are from the repo root. `CR` = `client/ClubmateKit/Sources/ClubmateKit/ContainerRules.swift`, `ST` = `client/ClubmateKit/Sources/ClubmateKit/WorkspaceUIStore.swift`, `WS` = `client/Clubmate/App/WorkspaceSession.swift`, `APP` = `client/Clubmate/App/ClubmateApp.swift`, `TB` = `client/Clubmate/Windows/Workspace/Container/TabBar.swift`, `PV` = `client/Clubmate/Windows/Workspace/Container/PartView.swift`.

"Hits the pad's nvim" = with the pad in front and an nvim on it, this action can replace or remove that nvim without a label that says so.

| # | Action | Today | Hits the pad's nvim | New model |
|---|---|---|---|---|
| 1 | Click or ↩ on a session row | `SDUIView.swift:113` → `ST:944-948` → `CR:240-245`. Session target `CR:247-251`: the part with the keys if empty or a session; else the first session part; **else the part with the keys, replaced** (`CR:250`) | **Yes**: the pad holds no session, the keys are in the nvim | Order a–g. On the pad with no session part: the pad hides and the session shows in the tab (step d) |
| 2 | ⌃⌘↑ ⌃⌘↓, ⌃⌘1…9, ⌃⌘J ⌃⇧⌘J, ⌃⇥ | `APP:310-328` → `WS:369-373` → `ST:956-962` → same click as 1; also `SDUI/Agents/AgentsFocus.swift:61-62` | **Yes**, as 1 | As 1 |
| 3 | Click on a "Needs you" row; click on a notification | `Windows/Workspace/WorkspaceLayout.swift:225-228`; `App/NotificationFocus.swift:42` → `ST:1016-1022` → same click | **Yes**, as 1 | As 1 |
| 4 | Click or ↩ on an nvim, terminal, task, wiki, run, graph or gate row | `ST:944-948`, `Windows/Workspace/TerminalList.swift:211` → `ST:423-429` → `CR:243`: **always the part with the keys, replaced** | **Yes**, each time the keys are in the nvim | Order a–g: a page goes to a reading part, a terminal to a terminal part, an nvim row to the nvim part |
| 5 | ⌥O Open items queue, and each command that replies `page` | `APP:322` → `ST:963-964` → `CR:243`: the part with the keys, replaced | **Yes** | A reading part (order a–g) |
| 6 | Pick a dock plugin that has no sidebar | `ST:22-28` → `CR:243` | **Yes** | A reading part |
| 7 | A plugin's `ui.focus` after your action (a link, a row action, Back) | `ST:1217-1218` → click; a page goes to the part with the keys | **Yes** for a page | Order a–g |
| 8 | An offer you take (review, file, terminal, place) | `ST:1183-1203`: review or file → `openNvim`; **terminal → `ST:423-429` → the part with the keys, replaced** (the session that holds the card) | No (it replaces the session, not the nvim) | nvim: as 10. Terminal: a terminal part, else a new part below |
| 9 | The empty part's list (↩ Show, ↩ Start, All…) | `Container/EmptyPartList.swift:173,177` → `ST:1048-1053` → `CR:226-238`, only that empty part | No | No change |
| 10 | Open in nvim: gf, ⌘D, ⌘R, file and review chips | `ST:705,716-718` → `CR:269-274`: the layer in front holds it → keys; else `CR:402-410`: an empty part with the keys, else split right, **at 4 parts replace the least recent part** (`CR:412-417`). It looks only at the layer in front (`CR:271`), so an nvim on a hidden pad opens a second time in the tab | At 4 parts on the pad only | Step a first: an nvim on the pad shows the pad. Else order b–g. At 4 parts: refused |
| 11 | ⌥⌘T | `WS:237-258` → `CR:276-289`: keys on it → hides its part; shown → keys; else split down; at 4 parts replace the least recent part | At 4 parts on the pad only | Order a–g. Again: a part hides; on the pad, the pad hides. At 4 parts: refused |
| 12 | ⌥⇧⌘T | `WS:260-271` → `CR:287`, as 11 | At 4 parts on the pad only | A new part below; at 4 parts: refused |
| 13 | ⌘N, the Agents +, New session in… | `APP:378-385` → `ST:980-1002` → `CR:380-390`: a new tab when the tab shows something or the pad is in front; at 9 tabs a split or the least recent part | Only at 9 tabs + 4 pad parts | No change up to 9 tabs. At 9 tabs and 4 parts: refused |
| 14 | A new terminal (Terminals ⌘N, ⇧⌘N, an agent's terminal you take) | `ST:438-447` → `ST:423-429` → the part with the keys, replaced | **Yes** | A terminal part, else a new part below |
| 15 | Drag a sidebar row onto a part | `Container/ActivityDrag.swift:116-117` → `ST:1081-1090` → `CR:262-267`; label `ST:1077` "Drop to replace ‹title›" | Yes, but the label says so | No change (rule 7) |
| 16 | Drag a part header; the part menu | `CR:291-327`, `CR:341-378`: swap, edge, tab, new tab, pad. Never replaces; refused at 4 parts (`CR:346`) | No | No change. The pad's tiles in the chip are the drop target, not a chip that shows only in a drag (`TB:249-273`) |
| 17 | Split ⌥⌘\ ⌥⇧⌘\ | `CR:90-109`: a new empty part | No | No change |
| 18 | ⌘W, the part ×, menu Close | `APP:409-419` → `WS:227-231` → `CR:111-128`; `PV:242,315-319`. The part goes; the thing runs on. Nothing tells you that the nvim runs on | Hides it | Same, and the status line says "nvim keeps running · ⌥⌘⌫ quits it" (§ 5) |
| 19 | ⌥⌘⌫ | `APP:392-407`: a terminal and a session close. All others need a `‹plugin›.close` command (`CommandInvocation.swift:21-34`); `plugins/editor-nvim/plugin.json` has none, so for an nvim **nothing happens** (`WS:376-377`) | No | Works for every kind (§ 5) |
| 20 | `:qa` in the nvim | The part stays: "nvim exited" + Restart (`PV:596-598,611-625`); the row goes to Exited (`plugins/editor-nvim/activities.go:56-63`) | Leaves a dead part | A clean exit closes the part as ⌥⌘⌫ does; a crash keeps "nvim exited · ↩ Restart" |
| 21 | ⇧⌘W, the tab × | `ST:971-978`, `CR:40-55,392-400`: the tab and its pad go; things run on; a session with no prompt is deleted | Hides it | No change |
| 22 | ⌘J; a click on a tab | `CR:139-151`; `CR:57-63` | No | No change; also a click on the pad's tiles (§ 6) |
| 23 | A thing goes away (worktree removed, session deleted) | `ST:487-498` → `CR:419-429`: each part that held it becomes empty | Empties it | No change |
| 24 | An agent, cron, trigger, phone | Nothing moves (`ST:1217` needs your action; offers `ST:1183`) | No | No change |

## 3. Problems found

| # | Problem | Evidence |
|---|---|---|
| P1 | **No key closes an nvim.** ⌥⌘⌫ does nothing on an nvim part | `APP:403-405` → `CommandInvocation.swift:21-24,30-34`; no `editor-nvim.close` in `plugins/editor-nvim/plugin.json` (only `stop-root`, line 157, which also blocks a new start until `release-root`) |
| P2 | **A click replaces the part with the keys, also an nvim or a terminal.** One rule covers 7 actions (rows 1–7, 14) | `CR:243`, `CR:250`; rules.md line 99 (rule 2 of § Three ways to fill a part) |
| P3 | **The session target rule protects the nvim only when a session part is in the layer in front.** On a pad with only an nvim it falls back to the part with the keys | `CR:250` `?? keys?.id`; the pad is the layer in front (`Container.swift:362-370`). rules.md line 165 says "never removes the nvim of an nvim + session pair": true for a pair, false for an nvim alone |
| P4 | **At 4 parts some keys push a part out with no label** (the least recent part). Not the user's ruling (decision 26, orchestrator default) | `CR:405-409`, `CR:412-417` |
| P5 | **The pad is not in the tab chip.** The tiles come from the tab's parts only. The pad shows only while it is in front, as a text capsule; then all tabs go dim | `TB:123-128`, `TB:82-86`, `TB:74,188`, `TB:211-246` |
| P6 | **A state dot on a hidden pad is not in the tab bar.** A session on a hidden pad that needs you shows no dot there | `TB:123-128` (same cause as P5) |
| P7 | **A tab and its pad can hold the same thing.** Open in nvim looks only at the layer in front, so an nvim on the hidden pad opens a second time in the tab; an nvim has one drawn place | `CR:271`; rules.md lines 136-138; #1722 item 1 ("drawn in another place" never shows) |
| P8 | **The words do not match the acts.** The ⌘W menu entry reads "Close Terminal" but hides a part of any kind; ⌥⌘⌫ reads "Close Session" for every kind; the part × and the part menu say "Close" | `APP:93,224-228`; `PV:242,315-319` |
| P9 | **Hide gives no feedback.** After ⌘W an nvim runs on with no note; the user cannot tell hide from close | `CR:111-128`; no note in `WS:227-231` |
| P10 | **A terminal you get from an offer or from ⌘N replaces the session with the keys** | `ST:1196-1197`, `ST:438-447` → `CR:243` |

Not confirmed: which of rows 1–7 and 14 was the user's accident. No log was read. Rows 1–3 (a session row or a session key while the keys are in the pad's nvim) are the most probable, because the user's pad holds an nvim alone.

History that fits: on 5 Dec 2026 the user dropped tabs as "complex and not clear" and took a fixed layout (`design/shell-brief/brief.md` § Round 4 → pivot). The container came back with one flexible rule ("the part with the keys takes all"). The new model keeps the container and gives each kind a fixed place.

## 4. Recommended model and alternatives

**Recommended: the desk (§ 1).** A thing has a place of its kind; a click never replaces another kind; the pad is part of the tab and shows in its chip; ⌥⌘⌫ ends each kind.
- For: closes P1–P10 with one sentence; the old flow comes back for free (put the nvim on the pad once, then gf, ⌘D, ⌘R show the pad and ⌃⌘J goes back to the session).
- Against: the pad now also shows without ⌘J (rule 9); the order a–g must be learnt by use, not by reading.

**Alternative A: two layers that do not know each other.** Rules 3–8 stay; rule 2 and step d go. A session key on a pad with only an nvim opens the session next to the nvim on the pad.
- For: the smallest change; only ⌘J shows or hides the pad.
- Against: P7 stays; sessions collect on the pad; the chip shows the pad, but the pad does not act as part of the tab.

**Alternative B: the pad is one part.** The pad holds one thing, at full size, with no splits; the chip shows one pad tile.
- For: the smallest model ("4 parts + 1 spare").
- Against: no nvim + terminal on the pad; removes a thing that is built; the pad's nvim is then replaced by the next nvim or terminal that goes there.

## 5. Close and hide

Two acts, two keys, the same for each kind:

| Kind | ⌘W "Close Part" | ⌥⌘⌫ ends the thing | ⇧⌘W "Close Tab" |
|---|---|---|---|
| Session | The part goes. The session runs on | "Close Session": closes it with its child sessions; asks first while a turn runs or waits (as today) | The tab and its pad go. Sessions run on; a session with no prompt that no other desk holds is deleted (as today) |
| nvim | The part goes. The nvim runs on. Status line, 4 s: "nvim keeps running · ⌥⌘⌫ quits it" | "Quit nvim": stops the nvim of that worktree. With unsaved buffers it asks first: Save All and Quit · Discard · Cancel | The nvim runs on |
| Terminal | The part goes. The terminal runs on. Same note | "Close Terminal": closes it; asks first while a process runs (as today) | The terminal runs on |
| Page | The part goes | The same as ⌘W: a page has nothing to end | The page stays in its plugin |

- **After ⌥⌘⌫** the part with the keys closes as ⌘W closes it (a last part stays, empty). A part in another tab that showed the thing becomes empty (rules.md line 90).
- **⌘W on the pad's last, empty part** hides the pad.
- **Names.** The menu entries, the part × tooltip and the part menu use these words: "Close Part ⌘W" and, by kind, "Quit nvim", "Close Terminal", "Close Session" ⌥⌘⌫. The part menu gets the second entry.

**How the user quits nvim.** Three ways, one result (the nvim stops, its part closes, its sidebar row goes to "Not started"):
1. `:qa` in the nvim. nvim asks about unsaved buffers itself.
2. ⌥⌘⌫ with the keys in its part.
3. "Quit nvim" in the part menu, in the nvim sidebar row's menu, and in ⌘K.

An nvim that stops by a crash keeps its part with "nvim exited · ↩ Restart", as today. A terminal whose shell exits keeps "exited · ↩ Restart", as today, because its output can still be read.

Needs: a new command `editor-nvim.close` (`root`, `force`; not for agents), which, unlike `stop-root`, does not block a new start; the plugin sends "not started" after a clean exit and "exited" after a crash (`plugins/editor-nvim/activities.go`); `closeSession()` in `APP:392` gets an nvim case.

## 6. The pad in the tab chip

The chip of a tab shows the whole desk: **part tiles · a thin divider · pad tiles · title**.

| Case | The chip |
|---|---|
| The pad holds things | Their glyph tiles (at most 2, then "+N") with state dots, after the divider, in every tab's chip. A session on a hidden pad that needs you shows its dot |
| The pad is empty | The tab in front shows one dim pad tile (the place for ⌘J and for a drop). Other tabs show no pad tile |
| The pad is in front | The pad tiles are raised and in full ink; the part tiles are at 45 %. The title is the pad's part with the keys. Other tabs are not dim |
| The pad is hidden | The part tiles are in full ink; the pad tiles are at 45 % |

- A click on the pad tiles is ⌘J for that tab. On a tab that is not in front, it goes to that tab with its pad in front. A click on the rest of the chip shows the tab with the pad hidden (as today).
- No text "Scratch pad" and no "⌘J back" in the bar (the user removed such a label before: #1702, 6 Dec 2026). The tooltip says "Scratch pad ⌘J". While ⌘ is held, the pad tile of the tab in front shows "J", as the tab digits do (`design/features/tab-keys/rules.md` § Key hints).
- A part header drag drops on the pad tiles. The dashed "Scratch pad" chip that shows only in a drag goes away (`TB:249-273`; look of the drag states: #1733).
- Under 1000 pt the tiles are the switch already; a pad tile goes to that pad part.

This changes decisions 2 and 5 (the pad was not drawn in the bar) and rules.md line 145. Decision 3 (the pad starts empty) and decision 4 (one pad per tab) stay.

## 7. Questions for the user (Russian)

1. **Клик по строке сайдбара, когда курсор в nvim или в терминале.** Сейчас клик заменяет то, что в части с курсором, и так можно случайно выгнать nvim.
   - **(рекомендую)** Клик никогда не заменяет nvim или терминал. Сессия или страница идёт в ту часть, где уже есть сессия или страница. Если такой части нет, рядом открывается новая часть.
   - Оставить как есть: клик заменяет часть с курсором.
   - Клик всегда открывает новую часть и ничего не заменяет.

2. **Scratch pad в чипе таба.** Сейчас pad не виден в табе, пока он скрыт.
   - **(рекомендую)** Плитки pad стоят в чипе таба после тонкого разделителя, как ещё один сплит. Без текста. Клик по ним = ⌘J. Точка «needs you» видна и для сессии на скрытом pad.
   - Оставить капсулу «Scratch pad · ⌘J back», которая видна только пока pad открыт.
   - Одна маленькая метка «pad не пуст» без плиток.

3. **Одна вещь — один раз на таб (части + его pad).** Сейчас один и тот же nvim может стоять и в табе, и на его pad, а рисуется только в одном месте.
   - **(рекомендую)** Вещь стоит в табе один раз. Если nvim стоит на pad, то gf, ⌘D и ⌘R показывают pad, а не открывают второй nvim в табе.
   - Оставить как есть: вещь может стоять и в табе, и на его pad.

4. **Сессия по клику или ⌃⌘J, когда открыт pad и на нём только nvim.** Сейчас сессия заменяет nvim на pad.
   - **(рекомендую)** Pad прячется, сессия открывается в табе под ним. ⌘J возвращает nvim.
   - Сессия открывается на pad рядом с nvim, новой частью.

5. **Как закрыть nvim.** Сейчас ⌘W только прячет часть, nvim работает дальше; ⌥⌘⌫ на nvim не делает ничего.
   - **(рекомендую)** ⌘W убирает часть, и строка статуса пишет «nvim keeps running · ⌥⌘⌫ quits it». ⌥⌘⌫ завершает nvim (спрашивает, если есть несохранённые буферы) и закрывает его часть. То же в меню части: «Quit nvim».
   - ⌘W на единственной видимой части с nvim сразу завершает nvim.
   - Только `:qa` внутри nvim, без клавиши приложения.

6. **`:qa` внутри nvim.** Сейчас часть остаётся с текстом «nvim exited · Restart».
   - **(рекомендую)** Часть закрывается, как после ⌥⌘⌫. При аварийном выходе nvim часть остаётся с «↩ Restart».
   - Оставить как есть: часть остаётся, её закрывает ⌘W.

7. **В табе уже 4 части, а нужно открыть ещё одну вещь (gf, ⌘D, ⌥⌘T).** Сейчас она молча заменяет часть, в которой курсор был давнее всего.
   - **(рекомендую)** Отказ с текстом в строке статуса: «4 parts is the limit · ⌘W closes one». Ничего не заменяется.
   - Оставить как есть: заменять самую давнюю часть.
   - Открывать на scratch pad этого таба.

8. **Сколько частей на scratch pad.** Сейчас pad делится, как таб: до 4 частей.
   - **(рекомендую)** Оставить до 4 частей (например, nvim и терминал под ним).
   - Одна часть на весь pad, без сплитов.

## 8. Brief for Claude Design

Base: canvas "Clubmate · Session windows", boards `WCF-1…6` and `WCM-1…6` in `design/features/workspace-container/`; tokens and tiles as there. Draw at 1280 dark; one frame in Mate light per board. No text label for the pad in the bar.

| Board | Shows |
|---|---|
| `TM-1 Tab chip with the pad` | The chip: pad empty (tab in front, tab behind), pad with 1, 2 and 3 things, pad in front, a "needs you" dot on a hidden pad; the bar with 1, 5 and 9 tabs; ⌘ held ("J" on the pad tile); tooltip |
| `TM-2 Where a click goes` | Six frames: keys in the nvim + a session row → the session part; no reading part → a new part at the right; a page turns over a page; pad in front with only an nvim + ⌃⌘J → the pad hides, the session shows in the tab; gf with the nvim on the pad → the pad shows; a drop "Drop to replace ‹title›" |
| `TM-3 Close and hide` | ⌘W on an nvim with the status line note; ⌥⌘⌫ on an nvim with the unsaved sheet; the result (the part gone, the row "Not started"); the part menu with "Close Part ⌘W" and "Quit nvim ⌥⌘⌫"; the same pair for a terminal and a session; a crash: "nvim exited · ↩ Restart" |
| `TM-4 At the limit` | 4 parts + gf, ⌥⌘T: nothing changes, the status line says "4 parts is the limit · ⌘W closes one"; dim split buttons; the part that would take a drop |
| `TM-5 Pad flows` | ⌘J and a click on the pad tiles; a part header drag onto the pad tiles (in place of the dashed chip); ⌘W on the empty pad; the same under 1000 pt, where the tiles are the switch |
| `TM-6 Rules and keys` | The sentence of § 1, rules 1–10, the table of § 5 |

## What this changes in rules.md

| Place | Today | New |
|---|---|---|
| § Three ways to fill a part, rule 2 | A click fills the part with the keys, or replaces what it holds | Order a–g of § 1 |
| § Focus rules, session target | Keys part if empty or a session; else first session part; else keys part | Order a–g (a session and a page are one kind) |
| § Open in nvim; decision 26 | At 4 parts, replace the least recent part | Refused with a note |
| § Views, line 136 | One activity can be in two tabs and on the pad | In two tabs, yes; in a tab and its own pad, no. "Drawn in another place" goes away |
| § Scratch pad, line 145; decisions 2, 5 | Capsule "Scratch pad · ⌘J back", tabs dim | Pad tiles in the chip (§ 6) |
| § Views, line 137; § Keys ⌥⌘⌫ | "Closes the activity" (true for a session and a terminal only) | True for each kind (§ 5) |
| § Parts, ⌘W | Hides the part | The same, with a note for an nvim and a terminal; on the empty pad it hides the pad |

A stored layout in which a tab and its pad hold the same thing: the tab's part keeps it and the pad's part becomes empty at load.

Backlog that this touches (no new task was made): #1722 item 1 (the pad over the tab, "drawn in another place": the second half goes away with rule 2) and item 3 (the "in 1 tab" row marks); #1732 (⌘K entries for a part: add "Close Part" and "Quit nvim" there); #1733 (drag states: the dashed pad chip goes away); #1704 (model logos on the tiles). #1702 and #1703 are closed; their ruling (no "Main · Scratch" text, no ⌘J hint) is kept in § 6.

## User rulings (ask-1, 8 Dec 2026)

All eight picks of § 7 taken as recommended: click never replaces another kind; pad tiles after a divider in the tab chip; a thing is once per tab (parts + its pad); a session on a pad with only an nvim hides the pad and shows in the tab; ⌘W hides, ⌥⌘⌫ quits (nvim too, "Quit nvim"); a clean `:qa` closes the part; at 4 parts refuse with "4 parts is the limit · ⌘W closes one"; the pad keeps up to 4 parts. Next: Claude Design round on § 8 (TM-1…TM-6), then a Fable review of the boards.

## After round 1 (ask-2, 8 Dec 2026)

The user picked: TM-1 variant B ("the pocket"); the note after ⌘W reads "nvim keeps running · ⌘K Quit nvim" (and "terminal keeps running · ⌘K Close Terminal"), because after ⌘W the keys are in the next part and ⌥⌘⌫ would act there; a click on a tab chip shows its parts, a click on its pocket shows its pad, the tab keys bring a tab back as it was left. Fable's review (`r1/review-fable.md`) also settles: a session or a page asked for while the pad is in front with no reading part goes to the tab under it and the pad hides (new step between d and e); the empty part's list leaves out what the desk holds; state dots keep full ink on a dim tile; a give-way order for 9 full tabs. The final rules are in `design/features/tab-model/rules.md`; where they differ from § 1 and § 5 above, they win.
