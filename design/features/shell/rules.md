# Mac shell — rules (Claude Design shell rounds 1–5, final set and redraw, 5 Dec 2026)

> **Replaced in part by `design/features/plugin-screens/rules.md` (10 Dec 2026):** one plugin = one screen. § The model, § Scratch screen, focus rules 3, 4 and 7, § Keys, § Under 1000 pt and decisions 2, 3 and 7 go; a dock pick switches the whole screen; "N need you" shows on every screen but Agents. The sidebar, the worktree row menu, the bottom band, the offer card and § Full screen stay.

> The design spec `clubmate-notes/superpowers/specs/2026-12-05-mac-shell-design.md` (5 Dec 2026, after Fable's review) wins over this file and over the boards. This file is the written copy of what the boards show now.

> **Superseded (6 Dec 2026):** the main area (§ The model, § Scratch screen, focus rules 3, 4 and 7, the Main · Scratch switch, the ⌥ paths on rows and the keys of the one split) is replaced by `design/features/workspace-container/rules.md`. The sidebar, the dock, the bottom band, the status line, the worktree row and the offer card stay as written here.

Mac only. The iPhone and the iPad stay as they are. The Mac ↔ phone protocol only gets new fields and one new entry kind (spec § 11). Canvas "Clubmate · Session windows" (pages shell-seed, shell-r1 … shell-r5, shell-final, shell-final-2). Brief and rounds: `design/shell-brief/`. This file replaces the session-windows rules (`design/features/session-windows/`) for the Mac shell.

The model comes from agterm: one main pane with at most one split, and ⌘J to a second screen with the session's nvim. Tabs, pins and the preview tab of rounds 2–4 are dropped.

## Boards

A PNG is next to each `.dc.html`. All boards are on one page in `index.html`, built from `index.json`.

| Board | Shows | Build parts |
|---|---|---|
| `SG-1-Sidebar-NeedsYou` | Sidebar header with the bell; "Needs you" and "Open"; tree; docked rows; dock; states | B, F |
| `SG-2-StatusLine` | The status line: right part, pane slot, problems, notes, which-key, "N need you" and its list, priority, narrow widths | B |
| `SG-3-Scratch-Column-States` | Chat column header on the scratch screen; ⌘I; ⌘B steps; nvim not running, starting, exited; exited terminal; ⌘J disabled | C, E |
| `SG-4-WorktreeRow-Menu-Marks` | Worktree row menu (linked worktree, home, folder), ⌘K, Remove folder sheet, mark tones, terminal list | F, E |
| `SG-5-Backlog-Task-And-Split` | Backlog picked in the dock, a task in the main pane, a session in the split; ⌘W, ⌥↩, ⌘J | B, D |
| `SG-6-OfferCard` | The offer card: seven offers, states, browser handoff, narrow places, the row mark | H |
| `SF-1-Main-Screen` | The transcript alone; the split with an aside, a session, a terminal, Backlog; make, replace, hide, promote | D |
| `SF-2-Scratch-Pairs` | The scratch screen, the drawer over it, pairs, a shared nvim, "Starting nvim…", ⌘J with an nvim in the split | C |
| `SF-3-Sidebar-Dock-Terminals-Status` | Sidebar states, marks, dock and More, ⌥⌘T, ⇧⌥⌘T, the "N need you" list | B, E |
| `SF-4-Under-1000-MateLight` | 800 Mate light: main screen, drawer, split at full width, scratch screen stacked | B5 |
| `SF-5-Components` | Components, states and roles | all |
| `SF-6-Rules` | Rules, focus rules and keys on one board | all |

### What the redraw replaced

The SG boards are new. SF-1…SF-6 were edited in place on the same day: the old sidebar (chips "All / Running", newest first, no bell, no docked rows), the old status line, the old chat column header and the old rules are gone from them. For the sidebar read SG-1, for the status line SG-2, for the scratch chat header SG-3, for the row menu and marks SG-4.

### Known differences from the spec (the spec wins)

| Where | Drawn | Build |
|---|---|---|
| SF-1 frame 5 | The split shows the Backlog list | The split holds a plugin page: a task page, as SG-5 frame 5 |
| SF-3, right click on a dock slot | "Move to More", "Move left", "Move right" | "Move to More" on a slot, "Show in dock" in More; no "Reset dock" (Show in dock undoes Move to More); ⋯ More hides while nothing is in it; no left and right |
| SG-4, Remove folder sheet | A sketch with invented counts and layout | The sheet that exists (`docs/agents.md` § Remove folder sheet) |
| SF-4 | Only step 1 of the narrow drop order | All steps, as SG-2 |
| SG-3 ⌘I, SG-5 task page, SG-1 Service row | Invented sample content | The content of today's views |
| SF-6 rule 6 | Says nothing about a doc | Focus rule 6 below |

## The model

| Point | Ruling |
|---|---|
| Sections | Agents, Code, Backlog, Wiki, Graphs, Cron are no longer separate screens. |
| Window | A sidebar (the picked plugin's tree), the main area and the bottom band with the dock. No title bar; the traffic lights are in the first pane header or the sidebar header. |
| Main pane | The page of the row picked last in a sidebar: a transcript, a Backlog task, a wiki page, a run, a gate, the ask page, the open items queue. Each plugin keeps its own picked row. |
| Selected session | The session picked last in Agents. It stays selected while the main pane shows another page. |
| The split | One, vertical, at the right. **Free** content (a session, a terminal, an nvim, a plugin page) stays when another session is selected. **Bound** content (an aside, the Tour, the ask page, the ⌘I context) hides and comes back with its parent. The content gives the smallest width; a narrower split opens it at full width. |
| Make the split | ⌥-click or ⌥↩ on a row or a mark, ⌥↩ in ⌘K. A full split is replaced; what leaves keeps running. ⌥-click on the selected session swaps main pane and split. |
| Hide the split | ⌘W in the split, or its ×. Nothing stops. |
| ⌘W on the main pane | With a session or a plugin page in the split: it becomes the main pane and the status line flashes "Now: ‹title›". Else nothing. On the scratch screen and in the sidebar: nothing. |
| Plain click on a row | Shows its page in the main pane. A plain click on the session that is in the split puts the keys there. |
| Scratch screen | The nvim of a worktree with one session's chat as a column (392 pt at 1280). The app sidebar is hidden; ⌃⌘S shows it as a drawer. A "Main · Scratch" switch with ⌘J is in the first pane's header. |
| Which pair ⌘J shows | The session in the pane with the keys, else the selected session; that session becomes selected. ⌘J again gives the main screen back as it was. |
| Chat column | The selected session when it is in this worktree, else the session shown there last, else the session picker. |
| Link | The chat column and the nvim are linked: file and review are chips in the composer. |
| nvim | One per worktree. It starts only on the user's key or click. Two sessions of one worktree share it. |
| Terminals | A terminal belongs to the worktree of its start folder. It lives in the split of the screen in front: beside the main pane, or in place of the chat column. |
| Restart | Screen, picked plugin, picked rows, split content and width come back. Stored on this Mac. |

## Sidebar (SG-1)

- **Width** 256 pt by default, 200…320 pt.
- **Header:** traffic lights, plugin name, bell with its unread count (⇧⌘I opens the popover), a hide button (⌃⌘S; not in the drawer); under it the search field. New is ⌘N (and the plugin's own + under the header); the dock has no New since 6 Dec 2026. The bell count is grey (`pressed` fill, `text2`): it counts unread notes.
- **"Needs you" block** (Agents): section "Needs you" only; the "Open" section of SG-1 is dropped (the user, 7 Dec 2026: the session list already shows sessions with open items). The plugin sets membership and order: the longest wait first. The section shows 4 rows, then "N more", which opens in place; "Show 4" folds it. The count in the heading is the full number. The heading has a chevron at its left that folds the block; its words open the answers (23 Dec 2026, card #52, `docs/agents.md` § Folds). With no rows the block is gone. No chips and no "Needs you" group in the tree.
- **Block look:** one frame (`toneBorder` warning, 8 pt corners). "Needs you" has the `toneBg` warning fill and warning ink. Rows are 40 pt: title, then "‹worktree› · ‹what it asks›". "N more" is a 20 pt row.
- **Tree:** by worktree, home first, no word "current". A waiting session keeps its row: plain glyph, word "↑ asks". A session with open items has no word. "Closed" is the last tree row. A selected session that is also in the block: the row you came from has the selection, the other copy `selectedIdle` without a bar.
- **Keys:** j k walk block, tree and docked rows as one list; ↩ opens, ⌥↩ puts into the split.
- **Hold:** while the pointer is over the sidebar, a change that would move rows waits; the search field shows "N to show".
- **Docked rows:** Service, Land gates, Graphs. They unfold upward. "2 asking" and "1 to trust" use warning ink; "1 in line" and counts are muted. A 1 pt rule sits between the docked rows and the dock; a second one above the docked rows only when the tree is cut.
- **Short window:** header, block, docked rows and dock stay; the tree scrolls.
- **Dock:** workspace switcher (with the unread count of the other workspaces), plugin slots (at most 3 at 200 pt, 4 at 256, 6 at 320), "⋯ More" (no New: removed 6 Dec 2026, the user: «+ снизу я бы тоже убрать»; ⌘N stays). ⌥⌘1…⌥⌘9 pick the Nth plugin in dock order, More included (⌘1…⌘9 until 7 Dec 2026, now tabs: `design/features/tab-keys/rules.md`). A pick changes only the sidebar.
- **Dock name (SH-dock-name-1, -2; decision 8):** "name first, middle cut". Order: switcher at the left, it hugs the name; the free room sits between ⌄ and the first slot; the slots and More sit at the right edge. A slot goes into More (from the end) only when that shows the whole name; the first two slots always stay (at least 2 slots: Agents and Factory by default, Agents and nvim before Factory). When the whole name does not fit even with 2 slots, keep the most slots that give the name at least 10 cells (66 pt), else 2, and cut the name in the middle: "taxo…-2026" (the tail keeps the last word after `-` `_` `.` or a space when it is at most 2/3 of the cells, else the last half). Under 10 cells: end cut. The slot count can change when the workspace changes.
  - Numbers: switcher 28 pt high, radius 6, padding 0 4 0 6: dot 8 · 6 · name · 4 · [capsule 16 · 4] · ⌄ 9, fixed part 37 pt (57 with the unread capsule); 2 pt to the first slot; More 26 × 28, 2 pt after the last slot, shown only while a plugin is in it (18a4066ab). room(k) = (sidebar − 14) − 28 · (k + (More shown ? 1 : 0)) − the switcher without the name (37, 57 with the unread capsule). Measure the name with the real font (the board counts 6.6 pt per cell at 11 pt).
  - Since 10 Dec 2026 the folder icon sits between ⌄ and the first slot and adds 28 pt to the fixed part (`design/features/workspace-folders/rules.md`).
  - Tooltip after 0.5 s, also when the name is not cut: the full name; "N unread in other workspaces" when N > 0; "Switch workspace ⌃⌘W". The VoiceOver label always has the full name. Hover: `hover` fill on the switcher.
  - The open plugin is in More: More gets the 2 pt accent line, the More menu marks the plugin; the slot order does not change. ⌥⌘1…⌥⌘9 and ⌃⌘W do not change.

## Worktree row (SG-4)

| Row | Menu |
|---|---|
| Linked worktree | Start nvim / Show nvim, Open terminal, Terminals… (when some exist), New session in… · Clean up worktrees… · Reveal in Finder |
| Home (the folder's own row) | Start nvim / Show nvim, Open terminal, Terminals…, New session in… · Clean up worktrees…, Remove from ‹workspace›… (destructive) · Reveal in Finder, Show N stale |
| A folder that is not a repo and holds some | Start nvim, Open terminal, New session in… · Add repos…, Remove from ‹workspace›… · Reveal in Finder |

- The same actions are in ⌘K: worktree actions under the worktree, folder actions under the folder.
- Remove from ‹workspace›… removes the whole folder and opens the Remove folder sheet (⌘↩ removes, ⎋ cancels).
- Stale: merged, or nothing for 30 days (`docs/sdui-protocol.md`).
- The menu opens on right click and on bare **m** with the cursor on the row (ruled 5 Dec 2026, see Decided). Menu rows have no letter keys: j k, ↩, ⌥↩, ⎋.
- **Marks:** quiet (`muted`) = running, shown nowhere; full (`fg`) = on a screen not in front; grey fill (`fg` on `selectedIdle`) = on the screen in front; accent fill (`fg` on `selected`) = in the pane with the keys. A faint "start nvim" mark under the pointer and on the selected row. Click shows, ⌥-click puts into the split.
- **Terminal list:** opens from the terminals mark, also for one terminal: name, running command, rename, restart, close; a terminal an agent made says "by agent". An exited terminal stays in the list and is not counted in the mark. m on a list row opens Show, Put into the split, Rename…, Restart, Close.

## Bottom band and status line (SG-2)

- One band, 28 pt (32 pt until 7 Dec 2026; the user: «можно снизу чуть-чуть уменьшить высоту футера»), across the window: the dock row, then the status line, one top edge, one baseline (12/20). Dock part: padding 0 6 pt, slots 26 × 28 pt, 2 pt apart, picked slot with a 2 pt accent line on the bottom edge. Status part: padding 0 12 pt, items 14 pt apart. No stroke on the glass; only an open drawer has a 1 pt line at its bottom edge.
- **The dock is on screen in every state** (the user, 21 Dec 2026, `design/features/dock-hidden/rules.md`): sidebar shown, hidden or a drawer, one dock, the icons on the same pixels. The band takes no part in the slide of the sidebar.
- **Right part, in order:** status slot of the pane with the keys (then a 1 pt rule), "N need you" (while the Agents tree is not on screen), bell (only when the sidebar is hidden), mic, Pair iPhone, usage, Awake, ⌘/ keys, ⌘K.
- **Gone:** TREE / READ / TYPE, the core dot, the agent counts.
- **Left part.** First the name of what is on screen, while no sidebar is on screen; else empty when all works. In order of priority: which-key line (until the next key); a note for 4 s ("Now: ‹title›", "No worktree for this page", "↓ 3 new · G", "Nothing runs here", "Copied as Markdown"); one problem with at most one action. A problem follows the name. A note covers both.
- **Problems, worst first:** core stopped (Retry ⌘R); core reconnecting (Retry now) or still starting (Show log ⌘L); a plugin stopped (Restart, no key); disk nearly full (no action).
- **"N need you":** a click opens the decision flow (⌥⌘J): what waits, one request at a time, in the whole window; ⎋ goes back to the screen it was opened from (the user, 22 Dec 2026; it replaces the small list above the status line).
- **No room:** in this order: usage keeps only "5h 42%"; Pair iPhone becomes an icon; Awake becomes an icon; usage goes; Pair iPhone goes; "⌘/ keys" becomes "⌘/"; the name is cut at its end, down to 96 pt; "2 need you" becomes "2"; the name goes (`StatusRoom` in ClubmateKit). The dock, pane slot, bell, mic, Awake and ⌘K never go.

## Scratch screen (SG-3, SF-2)

- **Chat column header** (32 pt): state glyph and title; Stop ⌘. only while a turn runs; Context ⌘I; a button that hides the column. Nothing else.
- **⌘I** on the scratch screen opens the context view in the column in place of the transcript; the composer stays; ⌘I or ⎋ gives the transcript back. On the main screen it is bound content in the split.
- **⌘B:** column hidden → show it with the keys; shown without the keys → give it the keys; shown with the keys → back to nvim. ⌘B never hides it.
- **nvim pane states:** "nvim is not running" with "↩ Start" (a pair reached by picking a session; the chat works); "Starting nvim…" after ⌘J; "nvim exited" with "↩ Restart", and the mark is gone. ↩ acts only while that pane has the keys; a click works from anywhere.
- **Exited terminal,** in the split or in place of the column: "exited" with "↩ Restart".
- **⌘J disabled** on a page with no worktree (a run, a gate, a task with no session, a closed session): the switch is at 42 % and the status line says "No worktree for this page". The switch is enabled when ⌘J would work for the pane with the keys; with the keys in the sidebar it follows the main pane.

## Offer card (SG-6, spec § 10.3)

- A new transcript entry. One line above the card: the quiet word "offer" (handoff: "browser handoff · waits for you"). The card: icon, what, where, one button.
- **Offers:** open a file at a line; show a quickfix list; open a review; show a terminal in the split; go to a place; open the scratch screen of a new worktree; browser handoff.
- **Key:** ↩ with the transcript bar on the card; a click on the button does the same. While the composer has the keys, the button prints "⎋ ↩".
- **States:** offered; bar on it (accent button with ↩); used (one quiet line: "Opened auth/login.go:31 · 14:02"); not possible (dashed, no button, the reason).
- **Browser handoff** blocks the agent: warning tone, "Take over", then "taken over", then "done" or "no human" after the timeout. Only this offer is in "Needs you".
- **Row mark:** a muted 12 pt arrow in a ring at the right of the session row while an offer waits. It goes when the last offer is used or not possible, or when the user sends the next message there. No count, no tone, no sound.

## Focus rules

Accepted by the user (ask-7), adapted to this model and to the review. The cases table of `review-fable.md` § "Cases with no answer now" is the check list.

1. **One place has the keys.** One pane or the sidebar, and only that place has the accent edge (in the sidebar: the cursor ring).
2. **Only you move things.** Focus, screen, split and layout change only on the user's click or key on this Mac.
3. **Plain shows, ⌥ splits.**
4. **One thing, one place.** A session, a terminal and an nvim each show in one place at a time.
5. **Close gives focus back.** Nothing stops running.
6. **Others ask in their own pane.** An agent, a cron job, a trigger, a graph or the phone only writes in its own session: a card in its transcript and a mark. An agent request for a review, a file, a terminal, `ui_focus`, a worktree switch or a browser handoff is an offer card; the tool replies `offered` (`browser_handoff` still blocks). A doc that waits opens only on the user's key; a doc opens at once only when the caller's pane has the keys and the composer is empty.
7. **A restart changes nothing.** An nvim starts again only when its scratch screen is in front; an nvim in the split shows "↩ Start".

Also ruled: picking a plugin in the dock puts the keys in its tree, Esc gives them back to the pane; j k in a tree only move the cursor. An automatic handoff puts the successor in the place of the old session.

## Keys

`docs/shortcuts.md` changes in the commit that rebinds a key.

| Key | Does | Mark |
|---|---|---|
| ⌘J | Scratch screen and back; menu key | changed |
| ⇧⌘J | Switch Popup Focus | changed |
| ⌥⌘1…⌥⌘9 | Nth plugin in dock order, More included; opens the drawer when the sidebar is hidden (moved from ⌘1…⌘9 on 7 Dec 2026, `design/features/tab-keys/rules.md`) | changed |
| ⌘N | New session in the selected session's worktree; the plugin's "new" while its tree has the keys | changed |
| ⌘W | See the model | changed |
| ⌘B | Scratch: the three steps; Wiki chat as today | changed |
| ⌃⌘S | Sidebar; the drawer on the scratch screen and under 1000 pt, any plugin | changed |
| ⌘/ | Keys of the pane; now a menu key | changed |
| ⌥⌘← ⌥⌘→ | Pane left or right, at the left edge the sidebar; now menu keys | changed |
| ⌥⌘T, ⇧⌥⌘T | Worktree terminal: show or hide; one more | new |
| ⌥↩, ⌥-click | Into the split | new |
| ⌥⌘⌫ | Close the session, aside or terminal with the keys | in use, same meaning |
| m | Tree row or terminal list row under the cursor: its menu | new (ruled 5 Dec 2026) |
| ↩ on an offer card | Runs the offer | in use, same meaning |
| ⌘I, ⌘., ⇧⌘I, ⌘R, ⌘L, ⌥Space | Context; stop; notifications; retry core; show log; voice | in use, same meaning |
| ⌃⌘1…⌃⌘9, ⌃⌘↑ ⌃⌘↓, ⌃⌘J ⌃⇧⌘J, ⌥O | Sessions; now with any plugin and on the scratch screen | in use, same meaning |
| ⌘\ ⇧⌘\ | Ask aside (for the session in the main pane; elsewhere that session becomes main first); full page or beside | in use, same meaning |
| ⌥⌘↑ ⌥⌘↓, ⌃K ⌃J, Esc | Transcript and composer of the column; step out (to the tree only when the sidebar is on screen) | in use, same meaning |
| ⌘K, ⌃⌘N, ⌘, ⌥⌘A | Palette; New session in…; Settings; keep awake | in use, same meaning |

Not used by this model, left free: ⌥⌘1…⌥⌘9, ⌥⌘E, ⌥⇧⌘E, ⌥⌘N, ⌥⇧⌘N, ⌥⌘P, ⌥⌘\, ⌥⇧⌘\, ⌥⇧⌘ arrows, ⌥⌘↩, ⇧⌘T, ⇧⌘W, ⌥⌘[, ⌥⌘].

## Under 1000 pt (SF-4)

The sidebar is a drawer (⌃⌘S); it ends above the band, and the dock stays in the band. The split takes the full width; ⌘W gives the main pane back. A pick of another session brings the main pane forward; ⌥⌘→ goes back to the split. The scratch screen puts the chat column under nvim (below 1100 pt). The accent edge is drawn inside the pane.

## Decided (the user, 5 Dec 2026: every drawn default stays)

Nothing here is open. The boards draw these defaults and no redraw is needed for them.

| # | Question | Decision (as drawn) | Not chosen |
|---|---|---|---|
| 1 | Place of the pane slot in the status line | First in the right part, so mic, Pair iPhone and usage never move | Between usage and Awake |
| 2 | Hide the scratch chat column by keyboard | A ⌘K command, no key | A new key |
| 3 | ⌘I on the scratch screen | In the chat column, in place of the transcript | A popover over the column header |
| 4 | Key for the row menu | Bare m, free in `docs/shortcuts.md` | Right click and ⌘K only |
| 5 | "Remove from ‹workspace›…" | Only on the folder's own row | On every worktree row of the folder |
| 6 | Mark of a waiting offer (focus rule 6 says "row and dock") | Row only; gone on use, when not possible, or on the next message; the dock dot stays for "Needs you" | A dock mark too |
| 7 | ⌘J with the keys on a task with no session while a session is selected (spec § 4.2 and case 8 against the words of § 4.3) | Disabled with the note | Shows the selected session's pair |
| 8 | Dock: the workspace name is cut while a gap sits before More (the user, 7 Dec 2026: «Длинные названия все еще пишутся через … почему в таком случае мы просто не двигаем иконки направо?», «Дизайнер нужен тут»; round `design/dock-name-brief/round-1.html`, picked C with at least 2 slots) | C · name first, middle cut: slots go into More before the name is cut, Agents and nvim always stay; else a middle cut (SH-dock-name-1, -2) | A · name left, slots right, end cut; B · slots left, name after (both keep the same room as today: "payments-…" at 256 pt); A + middle cut (`rounds/dock-name-r1-*`) |

The three board differences in "Known differences from the spec" above stay as listed: the spec wins, and the boards change on the next designer round (backlog #1671).

## Decided by default (no user question, kept by the same ruling)

- A note covers a problem for 4 s; a problem and "N need you" show side by side.
- After ⌘J from a session in the split, ⌘J back shows the main screen as it was.
- Esc from the composer puts the transcript bar on the newest block, as today.
- Two terminals: ⌥⌘T shows the one used last. The label that folds "N more" is "Show 4". Backlog's smallest width is drawn at 360 pt; the plugin sends the real one.
- The drawer's shadow and scrim and the permission card's fill get new roles in `design/system/tokens/roles.json` when the shell is built (colour-token goal #1032).

## Full screen (SI-1, SI-2; the user, 8 Dec 2026)

- In macOS full screen the ground (gaps, outer margin, bottom band) stays the same glass as in a window. With no desktop behind the window the 60 % glass looks khaki; the opaque `surface3` ground the user picked in round 1 (SI-1, directions in `rounds/fullscreen-r1-*`) was built (3a9afe4c0, 5af5b8627) and taken back the same day after a look at the dev build (the user, 8 Dec 2026: «фигня чуть-чуть давай вернемся к старой версии когда у нас на развернутом экране было просто стекло»).
- The traffic-light pill stays glass, 60 % background tint, 30 pt (`FullScreenLights.swift`).
- The top strip: on a display with a camera housing (safe area top 32 pt) macOS places the full-screen window below it and paints that strip black itself, so the app cannot draw there; on a display without one the window covers the whole screen and there is no strip.

## Roles

SF-5 maps the roles to `cm.css`: surface1–3 = `--s1`…`--s3`, border = `--bd`, borderStrong = `--bd2`, hover = `--hov`, pressed = `--prs`, selectedIdle = `--seli`, selected = `--sel`, toneBg = `--ac-bg`/`--ok-bg`/`--wa-bg`/`--er-bg`, toneBorder = `--*-bd`, faint = `--t4`, muted = `--t3`, text2 = `--t2`, ink = each tone's `-i`, on = `--on-ac`. Look: glass ground 60 % (80 % until 6 Dec 2026), opaque panes, 8 pt gap, 32 pt pane header; Mate dark and Mate light from `design/system/tokens/roles.json`.

## Dropped on the way

- Rounds 1–4: one sidebar of open things, screens as tabs, pinned screens, the preview tab, "bring" as a move between tabs. The user (after round 4): the tab scheme "looks complex and not clear".
- Session windows (`design/features/session-windows/`): cards in several windows, the move menu, splits in two directions.
