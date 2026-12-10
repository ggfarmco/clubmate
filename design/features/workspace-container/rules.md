# Workspace container — rules (Claude Design rounds 1–3 and final set, 6 Dec 2026)

> **Replaced by `design/features/plugin-screens/rules.md` (10 Dec 2026; not built yet):** the tabs, parts, splits, zoom and the scratch pad go. § nvim sidebar, one nvim per worktree and the activity states stay. Until the build lands, the app works as this file says.

> **Replaced in part by `design/features/tab-model/rules.md` (8 Dec 2026), which wins where the two differ:** § Three ways to fill a part rules 1 and 2 (the empty list leaves out what the desk holds; a click uses the order a–h), the session target in § Focus rules, § Open in nvim at 4 parts and decision 26 (refused, nothing is replaced), the § Views line on one activity in a tab and its pad (not allowed), the § Scratch pad bar look and decisions 2 and 5 (the pocket in the tab chip, no capsule, no dim tabs), and the meaning of ⌥⌘⌫ (ends every kind, "Quit nvim" too).

> **Replaced in part by `design/features/compact-tab-header/rules.md` (8 Dec 2026), which wins where the two differ:** the part header row goes (§ Parts: header buttons, narrow header, decision 6); the front tab capsule is the header of the part with the keys and every other part shows a resting name tag; a part drag and the part menu start from a glyph tile or a name tag (§ Move a part).

Mac only. The iPhone and the iPad keep their native screens. Canvas "Clubmate · Session windows" (https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, pages wc-r1, wc-r2, wc-r3, wc-final; chat https://claude.ai/chat/e43ca13b-1415-41a6-949b-6b4144506bac). Brief, rounds and the user's rulings word for word: `design/workspace-container-brief/brief.md`.

This file replaces the main area of `design/features/shell/rules.md`: the one split, the scratch screen (nvim + chat pair), the "Main · Scratch" switch and focus rules 3, 4 and 7. The sidebar, the dock, the bottom band, the status line, the worktree row and the offer card stay as the shell rules say. A new spec replaces the one-split model of `clubmate-notes/superpowers/specs/2026-12-05-mac-shell-design.md` before the build; until then, where this file and that spec differ about the main area, this file wins.

## Boards

A PNG is next to each `.dc.html`. All boards are on one page in `index.html`, built from `index.json`.

| Board | Shows |
|---|---|
| `WCF-1-Main-Window` | 1, 2 side by side, 2 stacked, 3 (two on top + one full width), 4 parts; the sidebar hidden; the 3-part window in Mate light |
| `WCF-2-Components` | Tab bar (1, 5, 9 tabs, sidebar hidden, pad in front, Mate light); glyph tiles and state dots; model marks; part header states and narrow widths; the empty part's list rows; drop target and refused drop; roles |
| `WCF-3-Filling-A-Part` | The list after a split, the filter "lock", a plain click, a drag onto an empty part, a drag that replaces and its result, a refused drop, ⌥⌘T as a split down |
| `WCF-4-Views-Scratch-Pad` | One session in two tabs; ⌘W and ⌥⌘⌫; the pad empty and with two parts; a tab click while the pad is in front; an nvim drawn in another place; the nvim and Terminals sidebars |
| `WCF-5-Under-1000-MateLight` | 800 Mate light: one part with the tiles as the switch, the empty part's list, a drag from the drawer, the pad |
| `WCF-6-Rules-Keys` | The rules and every key with its mark |

### Where the boards need a note

| Where | Drawn | Build |
|---|---|---|
| All boards | Agent model marks C, O, G | The real Claude, OpenAI and Gemini logos |
| WCF-2, glyph tiles | "Not started" has no dot; the tile is at 50 %, only in lists and sidebars (a thing not started is in no tab) | As drawn |
| WCF-2, narrow header | The steps at 360, 300, 240 pt | Sample widths; the build drops by the real text width |
| WCF-4, nvim/Terminals sidebars | A "Not started" section with one terminal for each worktree that has none | The plugin decides what it sends; this is a sample |
| WCF-4 frames 6 and 8 | The nvim in a second place: in one window this only happens under the pad | As drawn |
| WCF-3 frames 5 and 7 | Two tabs with one title ("Bump Go to 1.24"), both show that session | Correct by the view rule |
| WCF-3, WCF-4 | Invented sample texts (the cart bug answer, the wiki page "Review flow", task #212) | The content of today's views |
| WCF-2 tooltip, WCF-3 f1, WCF-6 keys | Split right ⌥⌘D, split down ⌥⇧⌘D | ⌥⌘\ and ⌥⇧⌘\: ⌥⌘D is the macOS key "Turn Dock Hiding On/Off" (on by default), so the app never gets it (Fable review 6 Dec 2026) |
| WCF-4 f8, WCF-6 Views | "This nvim is drawn in another place · ↩ Show here" | The line has no action: no "↩ Show here" (it shows only under the pad, which covers that part) |
| WCF-4 f9 | The nvim sidebar has only Running and Exited | It lists every worktree; a worktree with no nvim has a "Not started" row, as in the Terminals sidebar (§ nvim sidebar) |
| WCF-6 keys | ⌘B: "Chat steps. Does nothing on the scratch pad." | ⌘B does nothing in the main area: there is no chat column (§ Keys) |
| WCF-3 f5–6, WCF-4 f9–10 | Sidebar rows say "in 1 tab", "in no tab" | The core draws this mark by activity id; the plugin does not send it (§ What a plugin sends) |
| All boards with the dock | The dock shows "+" | No "+" in the dock (removed 6 Dec 2026, `design/features/shell/rules.md` § Sidebar) |
| WCF-1 f6 | Sidebar hidden, no "1 need you" in the status line | The status line shows "N need you" while the sidebar is hidden (shell rules § Bottom band) |
| WCF-6 "Three ways" | "A plain click, or ↩, on a sidebar row fills the part with the keys" | A session row uses the session target (§ Focus rules); WCF-3 f3 is correct (the empty part with the keys takes it) |
| WCF-2, tab bar | No way to close a tab with the pointer; tabs do not move | A tab shows × on hover; a tab can be dragged to a new place in the bar (§ Tabs) |
| WCF-2, WCF-3, WCF-6 | A part header cannot be dragged | A part header drags to move the part; a right-click on it opens the part menu (§ Move a part, decision 28) |
| WCM-6 | "Six concepts … and move" | Five concepts; a move is an action on a part (fixed on the canvas) |
| WCM-3, WCM-4 | The pad as one per window | One pad per tab (decision 4) |
| WCM-1, WCM-3 | A refused target shows a red × on the ghost while it is under the pointer | Not built: the ghost is the system drag image; a refused target gets no highlight and the drop puts the reason in the status line |
| WCM-4, WCM-6 | Move actions in ⌘K for the part with the keys ("Move part to new tab", "Move part to tab…", "Move part to scratch pad", "Swap part with…") | Not built yet (backlog) |

## The model

The main area (right of the sidebar) is a **container** that belongs to no plugin. The user learns five concepts:

| Concept | What the user must know |
|---|---|
| Tab | One layout of activities. Made only by ⌘T or +. At most 9. |
| Part | A place for one activity. One part has the keys. |
| Split | Split right or split down cuts a part in two. The new part is empty. At most 4 parts. |
| Zoom | A part fills the tab, and back. |
| Scratch pad | One spare place per tab, over that tab. ⌘J shows and hides the pad of the tab in front. It splits as a tab does. |

An **activity** is one agent session, one nvim instance (one per worktree), one terminal instance, a wiki page, a backlog view (a task or a list), or any other page that a sidebar row opens: a graph run, a gate, a graph, a cron job or trigger page, the open items queue (⌥O, ⌘[).

**Bound content** is not an activity. The aside (⌘\, ⇧⌘\, ⌘]), the ⌘I context, the Tour and the ask page show inside the part of their session and go with it.

## What a plugin sends

| What | |
|---|---|
| Activities | Its list: id, kind, title, glyph or model, worktree. |
| State | For each activity: running, needs you, done, exited, not started. The plugin decides it and sends it as a field; the Mac only shows it. |
| Suggestions | The answer to a `suggest` call. The core sends a context (the worktree and the activities of the tab); the plugin answers with activities that fit, also ones not started yet. |
| Its sidebar | At most. Its rows can be dragged. |

The core merges the answers of all plugins, adds Recent (what this window showed last), ranks them and leaves out what the tab holds already. A plugin never learns the layout: not the tabs, not the parts, not the scratch pad. The marks "in 1 tab", "in no tab" on sidebar rows are drawn by the core by activity id; the plugin does not send them. A suggestion that is not running (an nvim, a terminal) starts only when the user picks it.

## Tabs

- ⌘T or + makes an empty tab, and ⌘N, the Agents sidebar's + and New session in… make a tab for the new session when the tab in front shows something (decision 27). Nothing else makes a tab: not a click, not an agent, not the phone.
- At most 9. At 9 the titles get short, + is dim and ⌘T says "9 tabs is the limit".
- **Look (Rex):** a 32 pt glass capsule bar; the tab in front is a raised capsule; glyph tiles of its activities (20 × 20 pt, 5 pt overlap, at most 4) with a 7 pt state dot; then the title of the part with the keys. An agent session's tile is its model's mark (C, O, G drawn; the real logos in the build).
- ⇧⌘W, or the × that shows on a tab under the pointer, closes the tab; the tab at its left comes in front (for the first tab: the new first tab). Its activities run on, except an agent session that never got a prompt and that no other tab or pad holds: it is deleted (`agents.discard`, decision 27). ⇧⌘W on the only tab leaves one empty tab.
- A tab can be dragged to a new place in the bar.
- No pins, no preview tab, no names to type, no tab history.
- **Sidebar hidden:** the traffic lights and the show button are at the start of the tab bar (⌃⌘S).

## Parts

- **Header buttons**, at all times, in muted ink at the top right: split right, split down, zoom, close. A tooltip shows the key. At 4 parts both split buttons are dim on every part and the status line says "4 parts is the limit".
- **Narrow header:** the buttons stay; first the worktree label goes, then the state word becomes a dot, then the title ends with "…".
- **Split:** cuts the part with the keys into two halves; the new part is at the right or below, empty, and has the keys. "Two on top, one full width below" needs split down first, then a split of the top part.
- **Dividers** can be dragged. A part header can be dragged to move the part (§ Move a part).
- **⌘W or ×** hides the part with the keys; the part next to it takes the room. After the last part the tab stays, empty. ⌘W in an empty tab, or with the keys in the sidebar, does nothing.
- **An activity goes away** (a session deleted, a worktree removed, a page deleted): its part becomes empty and shows the empty part's list.
- **Zoom** (⌥⌘↩, or the zoom button) fills the tab with the part with the keys, and back. While a part is zoomed, a split, a click or ↩ on a sidebar row, a drop and the part-walk keys (⌥⌘← ⌥⌘→ ⌥⇧⌘↑ ⌥⇧⌘↓) first end the zoom, then do their work. Under 1000 pt one part is always on screen; this rule does not apply there.
- An activity is in a tab at most once.

## Three ways to fill a part

The activity that leaves a part runs on in all three.

1. **The empty part's list.** A filter field that has the keys at once, then Suggested, Recent and All… (⌘K filtered to activities), then the quiet line "or drag a row from the sidebar". Rows are 24 pt: glyph tile with state dot, title, worktree, the plugin's word (session, nvim, terminal, task, page). The cursor row shows "↩ Show", or "↩ Start" for an activity not started. Every letter filters; the arrows and ⌃N ⌃P move; ↩ shows or starts; ⎋ clears the filter. An activity already in the tab is left out.
2. **A click.** A plain click or ↩ on a sidebar row fills the part with the keys, or replaces what it holds. A session row uses the session target (§ Focus rules), the same rule as ⌃⌘↑ ⌃⌘↓. When the tab already shows that activity, see § An activity the tab already shows.
3. **A drag.** A row of any plugin's sidebar onto a part. One kind of drop: on the part, no edge zones, a row drag never splits (a part header drag can: § Move a part). The target gets a 1.5 pt accent edge, a `toneBg` accent wash and the label "Drop to show here" or "Drop to replace ‹title›". After the drop the part has the keys. A drop of an exited or not-started row starts it.
   - **Refused** (the activity is already in this tab): no wash, a red × on the ghost, the part that holds it blinks once, the status line says "Already in this tab". The keys do not move.

## Move a part

Decision 28; boards `WCM-1…6` (round 4, `design/workspace-container-brief/r4-move/ruling.md`). The part keeps its activity, which runs on; nothing starts or stops.

- **Drag the part header** (not of an empty part); the drag starts after 4 pt of travel, so the header buttons still click. The ghost is a small capsule (glyph tile + title). The part stays in place at 45 % with a dashed edge and a pressed header; nothing changes size until the drop. ⎋ ends the drag with no change. Only move targets take the drop:
  - **Another part, in its middle:** the two parts trade places. The whole part gets the accent edge and wash, "Drop to swap with ‹title›".
  - **Another part, in an edge band** (the outer 25 % at that side, at least 48 pt, at most 160 pt; in a corner the nearer edge wins): the dragged part leaves its place and the target splits in two at that side; the dragged part takes that half. Only that half gets the wash, "Drop to put left of ‹title›" (right of, above, below). The part count does not change, so this works at 4 parts.
  - **A tab in the bar:** the part goes to that tab: into its empty part with the keys, else its first empty part, else a split right of its part with the keys.
  - **+:** a new tab with only this part.
  - **The "Scratch pad" chip** (dashed, after the tabs, only during a header drag while the pad is hidden): the part goes to the pad of the tab in front, by the same rule as a tab, and the pad shows.
  - While the pad is in front only its parts take a drop (§ Scratch pad): a pad part goes to a tab with the menu.
- **One part on screen** (under 1000 pt, or zoomed): the glyph tiles of the tab in front take the drop, as a swap only (the tile gets the accent ring); no edge zones. Tabs, + and the chip work as at 1280. The zoom does not end: it follows the moved activity.
- **The part menu** (right-click on the part header; no button): Move to New Tab · Move to Tab ▸ (number · title) · Move to Scratch Pad (on a pad part: Move to This Tab, the tab under the pad, and the pad hides) · Swap with ▸ (the other parts by title) · Close ⌘W. A refused entry is dim with a short reason ("— has 4 parts", "— shows it", "— 9 tabs", "— no other tab", "— no other part").
- **After a move** the moved part has the keys, and the tab or pad it went to is in front.
- **The place it left** closes as ⌘W closes a part; a last part stays as an empty part. A zoomed part that leaves ends the old tab's zoom.
- **Refused**, with the reason in the status line and no change: "That tab has 4 parts", "The scratch pad has 4 parts", "Already in that tab", "Already on the scratch pad", "9 tabs is the limit". A drop on the part's own place does nothing and gets no highlight.

## An activity the tab already shows

A click or ↩ on its sidebar row, ⌃⌘↑ ⌃⌘↓, ⌃⌘1…9, ⌃⌘J, ⌃⇥ and a "Needs you" row on an activity that the tab in front already shows: the keys go to the part that holds it. Nothing is replaced. (A drag of it is refused, as above.)

## Open in nvim

gf, ⌘D Full diff, ⌘R Open review, an offer card and the file and review chips open the nvim of the session's worktree (one nvim per worktree):

- If the tab in front shows that nvim, its part gets the keys.
- Else the nvim opens as a split right of the part with the keys.
- At 4 parts it replaces the part that had the keys least recently, never the part with the keys (that activity runs on; decision 26).

**Suggested** comes from the tab's context. In an empty tab it comes from the window: first what needs you, then what runs. The empty scratch pad's list uses the tab under it.

## Views

- One activity can be in two tabs and on the scratch pad. Each place is a view of the same live activity, not a move.
- ⌘W hides the view in that place only. ⌥⌘⌫ closes the activity; then every view of it is gone.
- An nvim and a terminal have one size, so they are drawn in one place: the tab in front, or the pad when it is in front. Another place shows "This nvim is drawn in another place", with no action: in one window this happens only under a pad, which covers that part.

## Scratch pad

- One per tab, over that tab (the user, 7 Dec 2026: «Я думал scratch pad будет привязан к табу»). ⌘J shows and hides the pad of the tab in front. There is no "Main · Scratch" switch.
- Each tab keeps its pad and whether it is shown: go to another tab and back, and its pad is there as you left it. A new tab has an empty, hidden pad; closing a tab closes its pad.
- It starts empty, with the same list as an empty part, and keeps what the user puts there. It splits as a tab does (at most 4 parts).
- While it is in front: the tabs are dim (tiles only) and a raised capsule "Scratch pad · ⌘J back" sits next to them. Only its parts take a drop.
- A click on the tab under the pad (or ⌘ and its number) hides the pad. A click on another tab, ⇧⌘[ ⇧⌘], ⌘T and ⇧⌘W go to that tab and leave this tab's pad as it is.
- ⌘I and ⌘\ act on the session in the part with the keys.

## nvim sidebar

nvim gets a dock slot (dock order: Agents, nvim, Terminals, Backlog; Wiki and Graphs in More). An nvim instance is one per worktree, as today. The sidebar lists every worktree, as the Terminals sidebar lists terminals: Running, Exited, and Not started (a worktree with no nvim). A click on a Not started row starts that nvim. The rows have the shell's marks; a row drags and clicks as any sidebar row.

## Focus rules

Rules 1, 2, 5 and 6 of the shell rules stay. 3, 4 and 7 change:

1. **One place has the keys:** one part of the tab in front, or of the pad, or the sidebar; only that place has the accent edge. Each tab keeps its own part with the keys; hiding the pad gives the keys back to the part they left.
2. **Only you move things.** Only the user's click or key on this Mac changes tabs, parts, the pad and focus. An agent, a cron job, a trigger, a graph or the phone only changes a state dot or writes in its own session (an offer card).
3. **Split first, then the content.** A split makes an empty part; the list, a click or a drag fills it.
4. **Views, not moves.** One activity can show in several places; an nvim and a terminal are drawn in one. Only the user's header drag or part menu moves a part (§ Move a part).
5. **Close gives focus back.** Nothing stops running.
6. **Others ask in their own pane.** As the shell rules say.
7. **A restart changes nothing.** Tabs, parts, their sizes, the pad and the part with the keys come back, stored on this Mac. An nvim or a terminal starts again only when its part is on screen: an nvim in a tab that is not in front starts when that tab comes in front.

- **Session target.** A click or ↩ on a session row, ⌃⌘↑ ⌃⌘↓ and ⌃⌘1…9 put the session into: the part with the keys if it is empty or holds a session; else the first part of the tab that holds a session; else the part with the keys. So a click on a session row never removes the nvim of an nvim + session pair.
- ⌥⌘T, ⌥⇧⌘T and ⌘N use the worktree of the part with the keys (no "selected session"); with no worktree there, the workspace's home folder. ⌥⌘T opens the worktree terminal as a split down of the part with the keys; again hides that part. A terminal that the tab already shows gets the keys. At 4 parts ⌥⌘T and ⇧⌥⌘T replace the part that had the keys least recently, never the part with the keys (decision 26). ⌘N puts the new session into a new tab, or into the tab in front when it shows nothing; at 9 tabs it goes into the tab in front like ⌥⌘T (decision 27).

## Under 1000 pt

One part at a time, at full width; the glyph tiles of the tab in front are the switch (the tile of the part on screen has the accent ring), and ⌥⌘← ⌥⌘→ ⌥⇧⌘↑ ⌥⇧⌘↓ go to the next part of the layout. There is no zoom button; at 1000 pt and more the parts show again as laid out. A new part comes on screen with the keys. The sidebar is a drawer (⌃⌘S); the traffic lights and its show button are always at the start of the tab bar. During a drag the drawer stays open and the part on screen at its right is the only target; the drop closes the drawer. ↩ on a drawer row fills the part on screen and closes the drawer. The pad lies over the tab at full size and also shows one part at a time.

## Keys

`docs/shortcuts.md` changes in the commit that binds a key. All new keys were checked free there on 6 Dec 2026, and against the macOS system keys (⌥⌘D is "Turn Dock Hiding On/Off", so split right is ⌥⌘\).

| Key | Does | Mark |
|---|---|---|
| ⌘T | New, empty tab | new |
| ⇧⌘W | Close the tab in front; on the only tab it leaves one empty tab | new |
| ⌘1…⌘9 | Go to tab N, ⌘9 the last tab (was ⌥⌘1…⌥⌘9 until 7 Dec 2026, `design/features/tab-keys/rules.md`) | new |
| ⇧⌘[ ⇧⌘] | Previous, next tab (each tab keeps its own pad; was ⌥⌘[ ⌥⌘]) | new |
| ⌥⌘\ | Split right | new |
| ⌥⇧⌘\ | Split down | new |
| ⌥⌘↩ | Zoom the part with the keys, and back | new |
| ⌥⇧⌘↑ ⌥⇧⌘↓ | Go to the part above or below | new |
| ⌘J | Show and hide the scratch pad | changed |
| ⌥⌘T | The terminal of the worktree of the part with the keys, as a split down; again hides that part | changed |
| ⌥⌘← ⌥⌘→ | Go to the part at that side; at the left edge the sidebar | changed |
| ↩, click | On a sidebar row: show it in the part with the keys | in use, same meaning |
| ⌥↩, ⌥-click | Gone on sidebar rows (no longer "into the split"); ⌥↩ in the composer keeps its meaning | changed |
| ⌃⌘↑ ⌃⌘↓, ⌃⌘1…9 | Walk sessions, in the part named under Focus rules | changed |
| ⌘B | Nothing in the main area (no chat column); Wiki chat as today | changed |
| ⌘W | Hide the part with the keys (a view); the last part leaves an empty tab; nothing in an empty tab or in the sidebar | changed |
| ↑ ↓, ⌃N ⌃P, ↩, ⎋, letters | In an empty part's list, as in ⌘K: move, show or start, clear the filter, filter | in use, same meaning |
| ⌥⌘⌫ | Close the activity; every view of it goes | in use, same meaning |
| ⌥⌘↑ ⌥⌘↓ | In a session: transcript, composer | in use, same meaning |
| ⌥⌘1…⌥⌘9 | Pick the Nth dock plugin (was ⌘1…⌘9) | changed |
| ⌃⌘S | Sidebar, or the drawer | in use, same meaning |
| ⌘I, ⌘\ | Context; aside: for the session in the part with the keys | in use, same meaning |
| ⇧⌥⌘T | One more terminal on the worktree of the part with the keys | changed |
| ⌘K, ⌘/ | Palette ("All…" opens it filtered to activities); keys | in use, same meaning |
| ⌘N | New session in the worktree of the part with the keys, in a new tab | changed |
| gf, ⌘D, ⌘R | Open in nvim: see § Open in nvim | changed |

A drag has no key. ⇧⌘T stays free. ⌘D and ⇧⌘D are in use and are not touched. ⌥⌘D and ⌥⇧⌘D are not used (macOS takes ⌥⌘D).

## Decided

| # | Question | Decision | Not chosen | By |
|---|---|---|---|---|
| 1 | How parts are laid out | Free: one split rule, right or down, at most 4 | Fixed shapes by count (A), main + side column (C), a split tree by drag (B) | the user, round 1 |
| 2 | Main · Scratch switch | None; only ⌘J | A switch in the tab bar | the user, round 1 |
| 3 | Scratch pad at start | Empty | Today's nvim + chat pair | the user, round 1 |
| 4 | Scratch pad: how many | One per tab, over that tab; each tab keeps whether its pad shows | One for the window | the user, 7 Dec 2026 (was one for the window, default of round 1) |
| 5 | Tab look | Rex: capsule bar, glyph tiles, title of the part with the keys | Names to type | the user, round 1 |
| 6 | Split buttons | Always shown on every part | Only on the part with the keys and under the pointer | the user, round 2 |
| 7 | How a part is filled | Split first, then list, click or drag | ⌥-click splits and fills | the user, round 2; designer's pick, round 3 |
| 8 | Suggestions | Each plugin answers `suggest`; the core merges, adds Recent, ranks | Only the core | the user, round 2 |
| 9 | "2 on top + 1 full width" | Split down first; since decision 28 also by a part header drag to an edge | Drag of part headers | default, round 2; changed by 28 |
| 10 | A drop or pick of a stopped nvim or terminal | Starts it | Shows "↩ Start" first | default, round 3 |
| 11 | Empty tab's Suggested | From the window: needs you, then running | Empty | default, round 3 |
| 12 | Keys in the list | Letters filter; arrows and ⌃N ⌃P move | j k move | default, round 3 |
| 13 | Refused drop | Blink only; keys stay | Keys go to the holder | default, round 3 |
| 14 | Drop while the pad is in front | Only the pad's parts take it | The tab under it too | default, round 3 |
| 15 | ⌥⌘↑ ⌥⌘↓ | Keep transcript, composer; ⌥⇧⌘↑ ⌥⇧⌘↓ walk parts up and down | Walk parts | default, final |
| 16 | Restart | Tabs, parts, sizes and pad come back, stored on this Mac | Start empty | default, final |
| 17 | Split keys | ⌥⌘\, ⌥⇧⌘\ | ⌥⌘D (a macOS system key) | Fable review, 6 Dec |
| 18 | An activity the tab already shows | Its part gets the keys; nothing is replaced | Replace the part with the keys | Fable review, 6 Dec |
| 19 | Open in nvim | The tab's nvim part gets the keys; else a split right; at 4 parts replace | The old split, the scratch screen | Fable review, 6 Dec |
| 20 | nvim instance | One per worktree; the nvim sidebar lists every worktree with Not started rows | Many per worktree | Fable review, 6 Dec |
| 21 | "drawn in another place" | No action | "↩ Show here" | Fable review, 6 Dec |
| 22 | ⌘B in the main area | Nothing | Chat steps | Fable review, 6 Dec |
| 23 | Click or ↩ on a session row (finding 6) | Session target, as ⌃⌘↑ ⌃⌘↓: the part with the keys if empty or a session, else the first session part, else the part with the keys | Always the part with the keys | the user, 6 Dec («Как ⌃⌘↑/↓»); "empty part first" is my default |
| 24 | Drop of an activity already in the tab (finding 11) | Refused, as drawn: the holder blinks once | Move or swap | the user, 6 Dec («Отказ») |
| 25 | Zoom (finding 13) | Stays; a split, a click, a drop and the part-walk keys first end the zoom | Out of the first build | the user, 6 Dec («Оставить»); the open cases are the orchestrator's default |
| 26 | Open in nvim, ⌥⌘T, ⇧⌥⌘T and ⌘N at 4 parts | They replace the part that had the keys least recently, never the part with the keys (it is usually the session that asked); the replaced activity runs on | Replace the part with the keys (§ Open in nvim, § Focus rules above) | orchestrator default, spec § 4, 6 Dec 2026 |
| 27 | ⌘N and its tab | ⌘N (and, from 7 Dec, the Agents sidebar's + and New session in…) opens the new session in a new tab (in the tab in front when it shows nothing, in a part of the tab in front at 9 tabs); closing a tab deletes each session in it that never got a prompt and that no other tab or pad holds | The session goes into a part of the tab in front | the user, 7 Dec 2026 («я бы скорее ожидал что это оно будет делать в новом и если я вдруг решаю таб закрыть так и не стартанув сессию то и сессию бы тоже удалял») |
| 28 | How the user moves a part | A part header drags onto another part (middle: swap; edge: place at that side), a tab, + or the pad chip; a right-click menu on the header does the same (§ Move a part) | Show it again elsewhere, then ⌘W (views only) | the user, 7 Dec 2026 («Надо подумать как можно будет расположение менять, это было бы полезно», then «drag заголовка и мб какие-то опции или тип того сделать»); the look and the cases are Claude Design's, round 4 (`design/workspace-container-brief/r4-move/ruling.md`) |
