# Compact tab header — rules (Claude Design, final set, 8 Dec 2026)

> **Replaced in part by `design/features/plugin-screens/rules.md` (10 Dec 2026; not built yet):** the tab bar, the capsule, its tiles and menus and the split, zoom and close buttons go. The name tag stays (place, look, sizes, times); that file says what it carries. Until the build lands, the app works as this file says.

Mac only. Canvas "Clubmate · compact tab header" (https://claude.ai/artifact/HrCJxcZkGd2prZzVmXowEg, pages `seed`, `r1`, `final`; chat https://claude.ai/chat/588a6a4e-2f08-4abd-8efa-04adea2c9914). Brief, prompts and round 1: `design/compact-tab-header-brief/`.

This file replaces these parts of `design/features/workspace-container/rules.md`: the part header row (§ Parts: header buttons, narrow header), the start of a part drag (§ Move a part: "Drag the part header"), the part menu's place (right-click on the part header) and decision 6 (split buttons on every part). Where the two differ, this file wins. All other container rules stay.

## Ruling

The user, 8 Dec 2026: direction B (Lens) plus the hover name tag of direction C. The user's note on the pick:

> не знаю даже, мне кажется что чуть идея с контекстом тогда будет странно выглядеть? представь что у нас будет 4 сессии в одном табе

The final set answers it with resting name tags (F-1): every part without the keys shows its state and context at all times.

## Boards

A PNG is next to each `.dc.html`. All boards are on one page in `index.html`, built from `index.json`, with close-ups of F-1 and F-3.

| Board | Shows |
|---|---|
| `F-1-Four-sessions` | 4 sessions in one tab (2 × 2): resting name tags (pick), ringed tiles, rim meters |
| `F-2-Main-window` | 1 tab + 1 part, 1 tab + 2 parts, 3 tabs + 2 parts, 4 sessions 2 × 2, sidebar hidden, Mate light |
| `F-3-Components` | Front capsule anatomy, name tag at rest and open, the capsule per kind of part, back tabs, 9 tabs, scratch pad, states, narrow steps, timing |
| `F-4-Interactions` | Hover, click to give the keys, part drag from a tile or a tag with every drop target, part menu, Stop for a part without the keys, closing the front tab, the tab menu |
| `F-5-Narrow-and-zoom` | Under 1000 pt and zoomed: tiles are the switch; the tile hover card |
| `F-6-Rules-and-keys` | Rules that change, what stays, keys, numbers |

### Where the boards need a note

| Where | Drawn | Build |
|---|---|---|
| F-3, F-6 | Ring arc turns warning colour from 85 % ("proposal") | The plugin decides the warning: today `contextWarnPercent = 80` in `plugins/agents/usage.go`. The Mac shows the field the plugin sends and does not compute a threshold |
| F-6 | Edge band 44 pt from each part edge | As `workspace-container/rules.md` § Move a part: the outer 25 % of that side, at least 48 pt, at most 160 pt |
| F-4, F-6 | ⌥⌘. stops every running session in the front tab, with a confirm when 2 or more run | Not built: the user said «Пока нет» (decision 5) |
| F-4 | A tab menu (right-click on the capsule title): New Tab, Close Tab ⇧⌘W, Show Scratch Pad | New: there is no tab menu today. Build it with these three items |
| F-6 | ⌘1…⌘9 left out of the key list | They keep their meaning (go to tab N); this design does not touch them |
| F-3, F-6 | Name tag fill "surface3 at 94 %", scrim shadows | Use the theme roles of `design/system/tokens/roles.json`; no new colours |
| All | Agent model mark "C" | The real Claude, OpenAI and Gemini marks, as today |

## Ruling of 9 Dec 2026: the buttons are in the tags

The user: «может нам убрать из таба эти кнопки раскрыть и прочее? пусть все кнопки будут в этом плавающем хэдере на который надо навести». Round `r2-buttons` (page `r2-buttons` of the canvas; brief, prompt and reply in `design/tab-buttons-brief/`) drew 3 directions; the user took the designer's pick, A (boards `R2B-A`, `R2B-D`). This section wins over the rest of this file where the two differ.

- **Every part has a name tag**, also the part with the keys and a single part in the tab, and in a narrow window or a zoomed part. The tag of the part with the keys has the accent edge, and at rest it shows the ring and its %. A zoomed part's resting tag also shows Zoom back (a pressed zoom glyph).
- **The part buttons are only in the open tag:** the session's own header items (doc, Session details ring, its actions, Stop), then split right, split down, zoom, close. Key caps and the keys of the header actions are in the keys tag only; the tag of a part without the keys shows its session's actions without keys. While the keys tag rests, its session header is still mounted (not drawn), so ⌘. and the other header keys keep working.
- **The capsule is a plain tab:** tiles, pocket, title, and after the title the session's repos pill, its badges and its strip (the tour step chip) (they carry actions that the Mac shows nowhere else; the boards leave them out). The front tab has the hover × again.
- **The tag stays open** while a menu or the Session details popover from it is open.
- **Headers keep clear of the resting tag.** The rows of a `header` node and the tour pane's top row in a part get a right inset of the resting tag's width + 6 (`headerTrailingInset`), so the tag never covers their buttons (the aside's ×, a page's actions). Other content (transcript lines, the empty part's filter field) is not inset yet (backlog #1819).
- **A narrow open tag** first drops the state word, then split right and split down, then folds the session header (no %, actions in •••, Stop as ■), then drops the header; the title is cut before the header folds. Nothing in the tag draws over another item.
- **The tag opens at its corner:** top right, 6 pt in, it grows to the left, at most the part's width − 12 (the build of 8 Dec opened it from the left, almost as wide as the part).
- **No first-run hint.** The designer's 4 s open keys tag on the first window open is not built.

## The model

- **No part header row.** The 32 + 1 pt header of each part goes. Chrome above the first content line: 81 pt → 48 pt (8 gap + 32 tab bar + 8 gap) in every layout.
- **The front tab capsule is the header of the part with the keys.** Order: glyph tiles of the tab's parts · title · rule · ring + % · doc · Stop · rule · split right · split down · zoom · close. All buttons act on the part with the keys and keep their tooltips with keys.
- **Resting name tags.** Every part without the keys shows a tag in its top-right corner at all times. The part with the keys has no tag: its tag is the capsule, grown and moved up. With 1 part there are no tags.
  - Session: model mark with state dot, then the context ring with no %; 45 pt wide. When the session needs you, the tag gets the warning fill.
  - nvim, terminal, wiki page, backlog task, empty part: its glyph only; 26 pt wide. No ring, no Stop.
  - On hover the tag opens: title, state word, ring with %, Stop, split right, split down, zoom, close.
- **Stop** shows only while a session runs or needs you, in the capsule and in an open tag. Stop in a tag stops that session; the keys do not move.
- **Keys tile.** The tile of the part with the keys has the accent ring at every width (today only under 1000 pt and zoomed). The accent edge on the part stays.
- **Give the keys.** A click on a part, its tile or its tag gives it the keys. The capsule cross-fades to that part's title and controls.
- **Front tab close.** The front tab has no hover ×; it closes with ⇧⌘W or its menu. Back tabs keep the hover ×.
- **Move a part.** The drag starts from a glyph tile in the capsule or from a name tag (after 4 pt of travel). A drag of the capsule title moves the tab. Every drop target is as today: another part (middle swaps, edge band places), a tab, +, the Scratch pad chip.
- **Part menu.** A right-click on a tile or a name tag opens it. It gains two items: Give It the Keys and Stop (sessions that run or need you).
- **Tab menu** (new). A right-click on the capsule title: New Tab, Close Tab ⇧⌘W, Show Scratch Pad.
- **Narrow steps** (the bar has no room): back tabs drop to tiles only, then the capsule drops doc, then the %, then Stop becomes ■ ⌘., then the title is cut. They replace the header's steps (worktree, state word, title).
- **The session's pill and badges** stay in the capsule after the title: the repos pill and the most urgent badge (failure, waiting for you, Sending in N s, review progress, N open), with "+N" for the rest (land review, 8 Dec 2026: these carry actions such as `openReveal` and `reposShow` that the Mac shows nowhere else). The worktree badge comes last by urgency, so it shows only when the session has no other badge.
- **Worktree label and state word** leave the resting chrome. The state word shows in the open tag and the tile card; the worktree in the tile card and the tooltip (decision 6).
- **Transcripts** wrap around a resting tag, so no line hides under it. If the agent view cannot wrap, the transcript gets 28 pt of right inset on its first two lines. Terminals and editors do not wrap: the tag can cover a cell at the top right.
- **Under 1000 pt and zoomed** (F-5): the other parts are off screen; a pointer on a tile for 300 ms opens a card with title, worktree, state, ring % and Stop.
- **Scratch pad in front:** the pad's parts follow the same rules; the pad's capsule is the header of the pad part with the keys (F-3).

## Numbers (pt, ms)

| What | Value |
|---|---|
| Window gap, bar to part | 8, 8 |
| Tab bar | 32 high, corner 16, padding 3, 2 between tabs |
| Front capsule | 26 high, corner 13, padding 4 left / 3 right, gap 8; pressed fill, 1 pt top highlight borderStrong |
| Back tab | 26 high, corner 13, padding 4 / 12, gap 8, title max 180 |
| Tile | 20 × 20, corner 6, overlap 5; state dot 7 + 1.5 ring; keys tile 1.5 accent ring |
| Title | 12/20 semibold, max 240, then … |
| Ring | 14 × 14, r 5.5, stroke 1.4; % 11/16, 4 after |
| Buttons (doc, split, zoom, close) | 22 × 22, corner 5, glyph 14 |
| Stop | 22 high, padding 6, gap 5, square 12, key cap 16 |
| + | 24 × 24, corner 6 |
| Name tag at rest | 22 high, corner 11, padding 6, gap 5, inset 6 from the part's top and right; 45 wide (session), 26 (other) |
| Name tag open | 26 high, corner 13, padding 8 / 3, gap 6, title max 200, max width part − 12; grows left and down from its corner |
| At 4 parts | split right and split down faint |
| Tag opens | 150 ms after the pointer rests; grows in 120 ms ease-out |
| Tag closes | 300 ms after the pointer leaves |
| Tooltip | 500 ms |
| Tile card (under 1000 pt, zoomed) | 300 ms |
| Keys move | capsule cross-fade 120 ms |
| Drag start | 4 pt |

## Keys

| Key | Does | Mark |
|---|---|---|
| ⌘T | New tab | in use, same meaning |
| ⇧⌘W | Close the front tab (its only quick close now) | in use, same meaning |
| ⌘W | Close the part with the keys | in use, same meaning |
| ⌘. | Stop the session with the keys | in use, same meaning |
| ⌥⌘\ ⌥⇧⌘\ | Split right, split down the part with the keys | in use, same meaning |
| ⌥⌘↩ | Zoom the part with the keys | in use, same meaning |
| ⌘J | Show or hide the front tab's scratch pad | in use, same meaning |
| ⌃⌘S | Show the sidebar | in use, same meaning |
| ⎋ | End a drag; close a menu, a tag or a tile card | in use, same meaning |

No key is added or rebound.

## Decided

| # | Question | Decision | Not chosen | By |
|---|---|---|---|---|
| 1 | Less room for the tab bar and the part header | B Lens: the front tab capsule is the header of the part with the keys; no part header row | A Fold, C Float, D Shelf, E Bottom line, F Hairline (round 1) | the user, 8 Dec 2026 |
| 2 | Parts without the keys | C's name tag | Header row on every part | the user, 8 Dec 2026 |
| 3 | 4 sessions in one tab | Resting name tags: always shown, state dot + ring; open on hover | Ringed tiles in the capsule, rim meters on the part edge | designer's pick, final set, after the user's note |
| 4 | Ring warning threshold | The plugin's rule (80 % today) | 85 % on the Mac | this file: the plugin decides what a state means |
| 5 | ⌥⌘. stops every running session in the front tab | Not now: each part has Stop (⌘., the capsule, an open tag) | The key with a confirm at 2 or more | the user, 8 Dec 2026 («Пока нет») |
| 6 | Where the worktree name shows | The tile card and the tooltip only | A line in the open tag | the user, 8 Dec 2026 |
| 7 | Build the final set | Yes, build it. The user is not sure the resting session tag is needed («я вообще не уверен на сколько этот показатель сессии нужен»): build it small and self-contained, so it can go after the user tries it | Another designer round | the user, 8 Dec 2026 |
| 8 | Where the part buttons are | Only in the open name tag; every part has a tag; the capsule is a plain tab with the hover × (R2B-A) | B: a keys tag only when the pointer is in the top 40 pt; C: buttons only in a faint capsule, a ⋯ menu in the other tags | the user, 9 Dec 2026, ask-1 |
| 9 | A first-run hint (the keys tag open for 4 s once) | No | Yes | the user, 9 Dec 2026, ask-1 |
| 10 | Where the open tag is | Top right, grows left, at most part − 12 | From the left, almost the part's width (the build of 8 Dec) | the user, 9 Dec 2026, ask-1 |
| 11 | The repos pill and the badges | Stay in the capsule after the title | Leave them out (R2B-A) | this file, land review of 8 Dec 2026: they carry actions the Mac shows nowhere else |
