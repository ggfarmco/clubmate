# Tab model — rules (Claude Design round 1 and final set, 8 Dec 2026)

> **Replaced by `design/features/plugin-screens/rules.md` (10 Dec 2026; not built yet):** there are no tabs and no pad. Only the meaning of ⌥⌘⌫ (it ends the thing) and its sheets stay. Until the build lands, the app works as this file says.

Mac only. Canvas "Clubmate · Session windows" (https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, pages tm-r1, tm-final; chat https://claude.ai/chat/e43ca13b-1415-41a6-949b-6b4144506bac). Concept, inventory of today's code and the user's rulings: `design/tab-model-brief/concept.md`; round 1, its notes and the Fable review: `design/tab-model-brief/r1/` (`notes.md`, `review-fable.md`); prompts `design/tab-model-brief/prompt-r1.md`, `prompt-final.md`.

This file changes parts of `design/features/workspace-container/rules.md` (below: "container rules"): § Three ways to fill a part rules 1 and 2, the session target in § Focus rules, § Open in nvim at 4 parts and decision 26, the § Views line on one activity in a tab and its pad, the § Scratch pad bar look and decisions 2 and 5, and the meaning of ⌥⌘⌫. Everything else of the container rules stays. Where the two differ, this file wins.

## Boards

A PNG is next to each `.dc.html`. All boards are on one page in `index.html`, built from `index.json`.

| Board | Shows |
|---|---|
| `TMF-1-Tab-Chip-Pad` | The pocket: every state of the chip, the state dots, "+N", model logos at 16 pt, the give-way order and the worst case at 1280 and 800, ⌘ held, tooltips, Mate light |
| `TMF-2-Where-A-Click-Goes` | The order a–h in frames, with "before" chips where the layer changes |
| `TMF-3-Close-And-Hide` | ⌘W and its note, ⌥⌘⌫ and its sheets, the part menu and × tooltip, a crash |
| `TMF-4-At-The-Limit` | Refused at 4 parts, like over like still works, dim split buttons, the drop |
| `TMF-5-Pad-Flows` | ⌘J, a click on a pocket, a header drag onto a pocket, ⌘W on the empty pad, the empty pad part's list, 800 pt |
| `TMF-6-Rules-Keys` | The model sentence, rules, the order a–h, close and hide, the chip, keys |

### Where the boards need a note

| Where | Drawn | Build |
|---|---|---|
| All boards | Agent model marks C, O, G (the designer does not draw brand logos); TMF-1 gives the logo box: 13 pt in a 20 pt tile, 11 pt in a 16 pt tile | The real Claude, OpenAI and Gemini logos in that box (#1704) |
| TMF-1 "When the bar is full", worst case at 1280 and 800 | After step 4 the bar scrolls sideways with a fade at the right edge ("proposal, check") | **No scroll** (decision 26): steps 5 and 6 of the give-way order (§ The pad in the chip). The container rule "at most 9 tabs, no scroll, no overflow" stays |
| TMF-6 keys, ⌘K row | "in use, same meaning"; "Quit nvim" and "Close Terminal" as ⌘K entries | ⌘K gets "Close Part", "Quit nvim" and "Close Terminal" (not there today: backlog #1732); the ⌘W note needs them |
| TMF-2, TMF-3, TMF-5 | Invented sample texts, as on the container boards | The content of today's views |

## The model

> **A tab is a desk: up to 4 parts and one scratch pad over them. Each thing lies on the desk once and stays in its place until you take it away. A click only brings a thing in front, or turns the page in a place of its own kind.**

**Kinds.** A session and a page are one kind (reading). An nvim is a kind. A terminal is a kind.

1. **One desk.** A tab is its parts and its pad. The tab chip shows the two (§ The pad in the chip).
2. **Once per desk.** A thing is in a tab at most once: in a part or on the pad. When you ask for a thing that the desk holds, its place comes in front (the pad shows or hides) and gets the keys.
3. **A click never replaces another kind.** A session row never pushes out an nvim or a terminal; a page never pushes out an nvim. This is true for a click, ↩, ⌃⌘↑ ⌃⌘↓ ⌃⌘1…9 ⌃⌘J ⌃⇥, a "Needs you" row, a notification, ⌥O, gf, ⌘D, ⌘R, ⌥⌘T, ⇧⌥⌘T, a new terminal and an offer that you take.
4. **Like turns over like.** A session or a page replaces a session or a page; an nvim an nvim; a terminal a terminal. The thing that leaves runs on.
5. **No place of its kind: a new part** next to the part with the keys (a terminal below, all others at the right).
6. **4 parts is the limit, and nothing is pushed out.** The status line says "4 parts is the limit · ⌘W closes one". The limit is per layer: 4 parts in the tab and 4 on its pad.
7. **Only your drop replaces another kind.** The label says it first: "Drop to replace ‹title›".
8. **⌘W takes the place away. ⌥⌘⌫ ends the thing.** Both work for every kind (§ Close and hide). ⇧⌘W closes the desk.
9. **The pad shows on ⌘J, on a click on its pocket, and when you ask for a thing that is on it.** It hides on ⌘J, on a click on the chip's body, on ⌘W on its last empty part, and by step e of the order. Nothing else shows or hides it.
10. **Only you move things.** An agent, a cron job, a trigger, a graph or the phone never changes a desk (container rules § Focus rules 2).

## Where a thing goes

One order for every "show X" that is not a drop: a click or ↩ on a sidebar row, the session keys, a "Needs you" row, a notification, ⌥O and each command that replies `page`, a dock plugin with no sidebar, a plugin's `ui.focus` after your action, an offer you take, Open in nvim (gf, ⌘D, ⌘R, chips), ⌥⌘T, a new terminal.

| Step | Target |
|---|---|
| a | The place on this desk that holds X comes in front (the pad shows or hides) and gets the keys |
| b | The part with the keys, if it is empty or holds X's kind |
| c | The part of X's kind that had the keys last, in the layer in front |
| d | The part of X's kind in the other layer (pad ↔ parts): that layer comes in front |
| e | **X is a session or a page, the pad is in front and the pad has no reading part:** X goes to the tab under the pad (its reading part that had the keys last, else its empty part, else a new part at the right of its part with the keys) and the pad hides. At 4 parts in that tab: refused |
| f | An empty part of the layer in front |
| g | A new part next to the part with the keys (a terminal below, all others at the right) |
| h | At 4 parts in that layer: refused, "4 parts is the limit · ⌘W closes one". Nothing changes |

- Step e is Fable's fix (review P0-1): without it a session asked for over a pad with only an nvim and an empty tab under it would open on the pad, which the user rejected (ask-1, question 4). An nvim or a terminal keeps steps f and g on the pad, so a terminal can go below the pad's nvim.
- Step b comes before step e: with the keys in an empty pad part, a session row fills that part (split first, then the content).
- ⇧⌥⌘T (one more terminal) skips b–f: a new part below the part with the keys; at 4 parts refused.
- ⌘N (and the Agents +, New session in…) opens the new session in a new tab, as today (container rules decision 27). At 9 tabs it uses the order in the tab in front; at 4 parts there: refused.
- A zoomed part: the order first ends the zoom (container rules decision 25).

## The empty part's list

As in container rules § Three ways rule 1, with one change: it leaves out each thing that the desk holds, in the tab's parts and on its pad ("already on the desk", Fable P0-2). The empty pad's list uses the tab under it for Suggested.

## Close and hide

| Kind | ⌘W "Close Part" | ⌥⌘⌫ ends the thing | ⇧⌘W "Close Tab" |
|---|---|---|---|
| Session | The part goes; the session runs on. No note | "Close Session": closes it with its child sessions; asks first while a turn runs or waits | The tab and its pad go; sessions run on, but a session that never got a prompt and that no other desk holds is deleted (decision 27) |
| nvim | The part goes; the nvim runs on. Status line, 4 s: "nvim keeps running · ⌘K Quit nvim" | "Quit nvim": stops the nvim of that worktree. With unsaved buffers it asks first: Save All and Quit · Discard · Cancel. Its sidebar row goes to "Not started" | The nvim runs on |
| Terminal | The part goes; the terminal runs on. Status line, 4 s: "terminal keeps running · ⌘K Close Terminal" | "Close Terminal": asks first while a process runs | The terminal runs on |
| Page | The part goes | The same as ⌘W: a page has nothing to end | The page stays in its plugin |

- **The note names no key that acts elsewhere.** After ⌘W the keys are in the next part, so ⌥⌘⌫ would end that part's thing (ask-2, question 2). The note names the ⌘K entry; ⌘K has "Quit nvim" and "Close Terminal" for each running one.
- **After ⌥⌘⌫** the part closes as ⌘W closes it (a last part stays, empty). A part in another tab that showed the thing becomes empty.
- **⌘W on the pad's last, empty part** hides the pad.
- **`:qa` in the nvim** closes its part as ⌥⌘⌫ does. A crash keeps the part with "nvim exited · ↩ Restart". A terminal whose shell exits keeps "exited · ↩ Restart" (its output can still be read).
- **Names.** Menu entries: "Close Part ⌘W" and, by kind, "Quit nvim ⌥⌘⌫", "Close Terminal ⌥⌘⌫", "Close Session ⌥⌘⌫". The part menu (right-click on the header) has both entries; "Move to Scratch Pad" stays there with that name. The × tooltip: "Close Part ⌘W"; on an nvim or a terminal part "Close Part ⌘W · Quit nvim ⌥⌘⌫" (or "· Close Terminal ⌥⌘⌫"), because the keys are still in that part.
- **How the user quits nvim:** `:qa`; ⌥⌘⌫ with the keys in its part; "Quit nvim" in the part menu, in the nvim sidebar row's menu and in ⌘K. The result is the same: the nvim stops, its part closes, its row is "Not started".

## The pad in the chip

The chip of a tab shows the whole desk: **part tiles · the pocket with the pad tiles · title**. No text "Scratch pad" and no "⌘J back" in the bar (the user, #1702, 6 Dec 2026). The old "Scratch pad · ⌘J back" capsule, the dim tabs while the pad is in front and the dashed "Scratch pad" chip of a header drag go away.

**The pocket** (TMF-1). Part tiles are 20 pt. The pad tiles are 16 pt and lie in a pocket: 22 pt high, 8 pt corners, a 1 pt edge, which is the divider; a hover fill. Hidden: no fill, the edge one step stronger than in round 1 (Mate dark needs it). In front: the pressed fill, the top highlight and the shadow of the tab in front. The empty pocket tile is a dashed tile with no glyph (a sheet glyph at 45 % in 16 pt reads as a thing on the pad). State dot: 7 pt with a 1.5 pt ring on a 20 pt tile; 5 pt with a 1 pt ring on a 16 pt tile, 2 pt out at the top right.

| Case | The chip |
|---|---|
| The pad holds things | Their tiles in the pocket (at most 2, then "+N"), in every tab's chip. A thing that needs you takes the second tile, so its dot is never behind "+N" |
| The pad is empty | The tab in front shows one empty pocket tile (the place for ⌘J and for a drop). Other tabs show no pocket |
| The pad is in front | The pocket is raised (the fill step of the tab in front, top highlight, shadow); the part tiles are at 45 %; the title is the pad's part with the keys. When that part is empty, the title stays the tab's part with the keys. Other tabs are not dim |
| The pad is hidden | The part tiles are in full ink; the pad tiles are at 45 % |
| A tab not in front whose pad was left in front | Its chip draws its own state: raised pocket, part tiles at 45 %, the pad part's title |

- **State dots keep full ink.** 45 % applies to a tile's fill and glyph only; the state dot keeps full ink in each layer and each theme. A session on a hidden pad that needs you shows a full amber dot (Fable P1-2).
- **A click picks the layer** (ask-2, question 3). A click on a chip's body shows that tab with its parts (its pad hides). A click on its pocket shows that tab with its pad. ⌘1…⌘9 and ⇧⌘[ ⇧⌘] bring a tab back as it was left (container rules § Scratch pad: each tab keeps whether its pad shows).
- **Tooltips.** The pocket of the tab in front: "Scratch pad ⌘J". The pocket of a tab not in front: "Scratch pad" (⌘J acts on the tab in front). The chip body: its title and "⌘N" as today (`design/features/tab-keys/rules.md` § Key hints).
- **⌘ held** ½ s: the first tile of each tab shows its digit (tab-keys rules § Key hints); the pocket of the tab in front shows "J".
- **Header drag onto a pocket.** During a part header drag the pocket of each tab that draws one is a target at least 44 pt wide and as high as the bar (it grows to show it; a tab in front with an empty pad shows its empty pocket). The label: "Drop to move to the scratch pad". A drop on the pocket of a tab not in front moves the part to that tab's pad; that tab comes in front with its pad shown (container rules § Move a part). While the pad is in front the bar takes no drop of a pad part (decision 14; a pad part goes to a tab with the part menu).
- **Give-way order** when the bar is full; the tab in front never gives way: (1) titles get short; (2) tabs not in front lose their title; (3) the pocket of a tab not in front shows one tile (the thing that needs you first, else the first) and "+N"; (4) the part tiles of a tab not in front show at most 2 and "+N". The tiles never shrink. A part thing behind "+N" that needs you takes the second tile, as in the pocket. (5) a tab not in front shows one part tile (the thing that needs you first, else its part with the keys) and a pocket with one tile, each with "+N"; this holds the worst case (9 tabs, each with 4 parts and a full pad) at 1280; (6) below 1000 pt only: a tab not in front shows one tile in all (the thing that needs you first, part or pad, else its part with the keys) and "+N", and no pocket. The bar never scrolls (decision 26).
- **Under 1000 pt** the tiles are the switch already (container rules § Under 1000 pt); a pad tile goes to that pad part and shows the pad.

## Views

Container rules § Views, line 1 changes: one activity can be in two tabs; in a tab and its own pad, no (rule 2). "This nvim is drawn in another place" no longer shows in one window. A stored layout in which a tab and its pad hold the same thing loads with the tab's part holding it and the pad's part empty. The "in N tabs" mark of a sidebar row counts desks (a thing in a tab's parts or on its pad counts that tab once).

## Keys

`docs/shortcuts.md` changes in the commit that binds a key. No new key; meanings change.

| Key | Does | Mark |
|---|---|---|
| ↩, click on a sidebar row | Show the thing by the order a–h; never replaces another kind | changed |
| ⌃⌘↑ ⌃⌘↓, ⌃⌘1…9, ⌃⌘J, ⌃⇥ | Session keys: by the order a–h, for the reading kind | changed |
| ⌥O | Open items queue: a page, by the order a–h (reading kind) | changed |
| gf, ⌘D, ⌘R | Open in nvim: the nvim's place comes in front (the pad shows if it is there), else by the order; at 4 parts refused | changed |
| ⌥⌘T | The worktree terminal: its place comes in front; again hides that part (on the pad: hides the pad); else a terminal part, else a new part below; at 4 parts refused | changed |
| ⇧⌥⌘T | One more terminal: a new part below the part with the keys; at 4 parts refused | changed |
| ⌘N | New session in a new tab; at 9 tabs by the order in the tab in front; at 9 tabs and 4 parts refused | changed |
| ⌘W | Close Part: takes the place away, for every kind; a note for an nvim and a terminal; on the pad's last, empty part hides the pad | changed |
| ⌥⌘⌫ | Ends the thing in the part with the keys: Close Session, Quit nvim, Close Terminal; on a page as ⌘W | changed |
| ⇧⌘W | Close the tab and its pad; things run on (decision 27 exception) | in use, same meaning |
| ⌘J | Show and hide the pad of the tab in front | in use, same meaning |
| ⌘1…⌘9, ⇧⌘[ ⇧⌘] | Go to a tab as it was left (pad shown or hidden) | in use, same meaning |
| ⌥⌘\, ⌥⇧⌘\, ⌥⌘↩ | Split right, split down, zoom | in use, same meaning |
| ⌘K | Has "Close Part", "Quit nvim" and "Close Terminal" (backlog #1732) | changed |

## Decided

| # | Question | Decision | Not chosen | By |
|---|---|---|---|---|
| 1 | A click on a sidebar row while the keys are in an nvim or a terminal | Never replaces another kind; a session or a page goes to a reading part, else a new part | Replace the part with the keys; always a new part | the user, ask-1 question 1, 8 Dec 2026 |
| 2 | The pad in the tab chip | Pad tiles after a divider in the chip, no text; a click is ⌘J; a needs-you dot shows on a hidden pad | The "Scratch pad · ⌘J back" capsule only while the pad is in front; one "pad not empty" mark | the user, ask-1 question 2 |
| 3 | One thing in a tab and its pad | Once per desk; gf on an nvim on the pad shows the pad | A thing in the tab and on its pad | the user, ask-1 question 3 |
| 4 | A session asked for while the pad is in front with only an nvim | The pad hides, the session shows in the tab; ⌘J brings the nvim back | The session opens on the pad next to the nvim | the user, ask-1 question 4 |
| 5 | How to close an nvim | ⌘W hides with a note; ⌥⌘⌫ quits ("Quit nvim", asks on unsaved buffers); also in the part menu | ⌘W on the last visible nvim part quits it; only `:qa` | the user, ask-1 question 5 |
| 6 | `:qa` in the nvim | The part closes as after ⌥⌘⌫; a crash keeps "↩ Restart" | The part stays with "nvim exited" | the user, ask-1 question 6 |
| 7 | One more thing at 4 parts | Refused: "4 parts is the limit · ⌘W closes one" | Replace the least recent part (decision 26 of the container rules); open on the pad | the user, ask-1 question 7 |
| 8 | Parts on the pad | Up to 4, as a tab | One part, no splits | the user, ask-1 question 8 |
| 9 | Chip look | B, the pocket | A, a rule and same-size tiles; C, a layer over the last tile | the user, ask-2 question 1, 8 Dec 2026 (designer's and Fable's pick) |
| 10 | The note after ⌘W | "nvim keeps running · ⌘K Quit nvim", "terminal keeps running · ⌘K Close Terminal"; ⌥⌘⌫ in the part menu and the × tooltip | "nvim keeps running" alone; keep "⌥⌘⌫ quits it" and make ⌥⌘⌫ act on the hidden nvim for 4 s | the user, ask-2 question 2 |
| 11 | A click on a tab not in front whose pad was left in front | The click picks the layer: body → parts, pocket → pad; the tab keys bring it back as it was left | A click on the body also brings back the pad | the user, ask-2 question 3 |
| 12 | A session or page over a pad with no reading part | Step e: it goes to the tab under the pad and the pad hides | Step g on the pad | Fable review P0-1 (follows decision 4) |
| 13 | The empty part's list | Leaves out what the desk holds | Leaves out what the layer holds | Fable review P0-2 |
| 14 | State dot on a dim tile | Full ink | 45 % with the tile | Fable review P1-2 |
| 15 | Header drag onto a pocket | Target ≥ 44 pt wide and bar high; a pocket of a tab not in front takes it; no bar drop while the pad is in front | The dashed "Scratch pad" chip | Fable review P1-4 |
| 16 | A full bar | The give-way order of § The pad in the chip; the tab in front never gives way | Shrink the tiles | designer's addition 1, completed by Fable review P1-5 |
| 17 | "+N" | A thing that needs you takes the second tile | "+N" hides it | designer's addition 2 |
| 18 | The pocket in Mate dark | One step more edge contrast when hidden; the fill step of the tab in front when raised | Edge only | designer's note, Fable review P2 item 4 |
| 19 | Empty-pad tile | A dashed tile with no glyph | A pencil (reads as rename); a sheet glyph (reads as a thing on the pad) | Fable review P2 item 2; designer's choice, final set |
| 20 | Name of the pad in labels | "scratch pad" everywhere: "Drop to move to the scratch pad", "Move to Scratch Pad" | "the pad" | Fable review P2 item 5 |
| 21 | The designer's questions on round 1 | Kept: a page and a session are one kind; step c "had the keys last"; refuse at 4 parts while the pad has room; no ⌘W note for a session; one pad per tab | Split the reading kind; open on the pad at 4 parts; a note for every kind | Fable review § 3 (rules of the user, ask-1) |
| 22 | The limit | Per layer: 4 in the tab, 4 on its pad | One count for the desk | designer's addition 6 |
| 23 | Step b before step e | Kept: with the keys in an empty pad part, a session row fills that part (split first, then the content, container rules decision 7); step e is for a pad with no empty part with the keys | e before b (a click never puts a session on the pad) | orchestrator default, final set (the designer asked) |
| 24 | ⌘N at 4 parts with fewer than 9 tabs | A new tab, as today (container rules decision 27); ⌘N is the key that makes a tab | Refused | orchestrator default, final set (the designer asked) |
| 25 | "Move to Scratch Pad" and "scratch pad" | Title case in menus, sentence case in labels and the status line (macOS style); one name | One case for both | orchestrator default, final set (the designer asked) |
| 26 | The bar when 9 full tabs do not fit after step 4 | Step 5: one part tile and a one-tile pocket for a tab not in front; below 1000 pt step 6: one tile in all. No scroll | A sideways scroll with a fade (designer's pick, TMF-1) | the user, 8 Dec 2026 (fifth step); step 6 is the orchestrator's default for 800 pt, where step 5 does not fit |
