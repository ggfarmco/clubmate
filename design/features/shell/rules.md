# Mac shell — rules (Claude Design shell rounds 1–5 and final set, 5 Dec 2026)

> Superseded in part by the design spec `clubmate-notes/superpowers/specs/2026-12-05-mac-shell-design.md` (5 Dec 2026, after Fable's review): where the two differ, the spec wins. The boards are out of date in the places the spec § 15 lists.

Mac only. The iPhone and the iPad stay as they are, and the Mac ↔ phone protocol does not change. Canvas "Clubmate · Session windows" (https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, pages shell-seed, shell-r1 … shell-r5, shell-final; chat https://claude.ai/chat/e43ca13b-1415-41a6-949b-6b4144506bac). Brief and rounds: `design/shell-brief/` (`brief.md` is the source of the rulings; `round-1.html` … `round-5.html`; `focus-rules.md`). This file replaces the session-windows rules (`design/features/session-windows/`) for the Mac shell.

The model comes from agterm: one screen with the session's transcript and at most one split, and ⌘J to a second screen with the session's nvim. Tabs, pins and the preview tab of rounds 2–4 are dropped.

Boards (a PNG next to each `.dc.html`; all on one page in `index.html`, built from `index.json`):

| Board | Shows |
|---|---|
| `SF-1-Main-Screen` | 1280 Mate dark: the transcript alone; the split holding an aside (440 pt), a second session, a terminal, Backlog (360 pt); make, replace, ⌘W in the split, ⌘W on the main pane |
| `SF-2-Scratch-Pairs` | The scratch screen with the sidebar hidden; the ⌃⌘S drawer over it; another session's pair; two sessions sharing one nvim; "Starting nvim…"; ⌘J with an nvim in the main split |
| `SF-3-Sidebar-Dock-Terminals-Status` | The "Needs you" block (2, 6 → 4 + "2 more", opened, none); worktree marks; the dock with More and "Move to More"; ⌥⌘T on both screens; ⇧⌥⌘T; the "N need you" list |
| `SF-4-Under-1000-MateLight` | 800 Mate light: main screen, the drawer with the dock, the split at full width, the scratch screen stacked |
| `SF-5-Components` | Pane header, tree row, dock slot, "Needs you" block, status line, the bottom band, drawer, chat column: states and the roles each part uses, with role swatches in both themes |
| `SF-6-Rules` | The rules, the focus rules and the keys (this file is the written copy) |

## The model

| Point | Ruling |
|---|---|
| Sections | Agents, Code, Backlog, Wiki, Graphs, Cron are no longer separate screens. |
| Window | A sidebar (the picked plugin's tree, with the dock at its foot) and the main area. |
| Main screen | The transcript of the session selected in the sidebar, with at most one vertical split. No tabs, no pins. |
| The split | Holds one thing: an aside, another session, a terminal, an nvim, a plugin screen (Backlog, Wiki, a run). The plugin gives its smallest width. Today's aside column is this split. |
| Make the split | ⌥-click on a sidebar row (or on a worktree mark) puts the thing into the split. When the split is full, it replaces what the split holds; the thing replaced keeps running. |
| Close the split | ⌘W in the split, or its ×. Focus goes back to the main pane. |
| ⌘W on the main pane | With a split, the split becomes the main pane. Without one, nothing happens. The session keeps running. |
| Plain click on a row | Shows the thing on the main screen (a session becomes the selected one). A plain click on the session that is in the split puts focus there. |
| Scratch screen | ⌘J toggles the selected session's scratch screen: the nvim of its worktree, with this session's chat as a column beside it. ⌘J again goes back. The app sidebar is hidden there; ⌃⌘S shows it as a drawer over it. |
| Which screen | A "Main · Scratch" switch with ⌘J in the first pane's header. |
| Pairs | Each session has its own pair. On the scratch screen a click on another session (in the drawer) shows its pair. Two sessions of one worktree share one nvim; only the chat column changes. |
| Link | The chat column and the nvim on the scratch screen are linked: the chat sees the file open in that nvim and its current review; the composer shows both as chips. A chat on the main screen is not linked. |
| nvim | One per worktree. It starts only on the user's key or click (⌘J, the "start nvim" mark). A worktree with no running nvim: ⌘J starts it, the pane says "Starting nvim…". ⌘J while an nvim is in the main screen's split moves that nvim to the scratch screen. Leaving the scratch screen stops nothing. |
| Terminals | A terminal belongs to the worktree. It lives in the split of the screen in front: beside the transcript on the main screen, in place of the chat column on the scratch screen. ⌥⌘T shows or hides the worktree's terminal there and starts one if none runs; ⇧⌥⌘T starts a second one. nvim's own `:terminal` is nvim's business. |
| Sidebar | The picked plugin's own tree. Agents: the "Needs you" block on top, then the tree by worktree. |
| "Needs you" block | One row per session that waits for the user, from any worktree, newest first: title, worktree and what it asks. At most 4 rows, then "N more", which opens in place. Gone when nothing waits. The tree's "Needs you" chip and group are gone; "All" and "Running" stay. "Needs you" is the plugin's field (`needsYou`); the Mac never derives it. |
| Worktree row marks | A mark for the running nvim and one for the running terminals (with a count). Quiet tone = running, not shown; full tone = shown on a screen not in front; grey fill = on the screen in front; accent fill = in the focused pane. A faint "start nvim" mark shows under the pointer and on a selected row. A click on a mark shows it, ⌥-click puts it into the split; several terminals: a short list to pick from. |
| Dock | At the foot of the sidebar: workspace switcher, 4 plugin slots at a 256 pt sidebar, "⋯ More", New. Every plugin has a slot by default; the rest start in More. Right-click a slot → "Move to More"; in More, right-click → "Show in dock". A plugin's "needs you" dot shows on its slot, or on More. No slot for nvim, terminals or Settings. |
| Settings | No row and no icon: the app menu, ⌘K and ⌘,. |
| Status line | Left part empty when all works; it shows one problem at a time (core not answering, a plugin stopped, disk nearly full) with at most one action. "N need you" shows at the left only while the sidebar is hidden or a drawer; a click opens a small list above it (the keys go there, Esc gives them back). The right part (Awake, ⌘/ keys, ⌘K) stays. |
| Bottom band | The dock row at the sidebar foot and the status line are one band across the full window width: 32 pt high, one top edge, one text baseline (12/20, centred). The panes and the sidebar list end on its top edge (0 gap; the panes keep 8 pt to the window's sides and to each other). Dock part: the sidebar's width, padding 0 6 pt, slots 26 × 28 pt, 2 pt apart, centred (click area the full 32 pt); the picked slot has a 2 pt accent line on the band's bottom edge. Status part: the rest of the width, padding 0 12 pt, items 14 pt apart. With the sidebar hidden the band is all status line and starts at the window's left edge; the drawer's dock row has the band's height and sits on its top edge. At 1280 no stroke on the glass; under 1000 pt a 1 pt hairline on top across the full width. Ruled 5 Dec 2026 after the user saw the dock row and the status line at different heights. |
| Under 1000 pt | The sidebar is a drawer (⌃⌘S) with the dock at its foot. The split takes the full width, as "aside full page" does today; ⌘W gives the transcript back. The scratch screen puts the chat column under nvim. |
| Look | Glass ground 80 %, opaque panes, 8 pt gap, 32 pt pane header. Mate dark and Mate light; tokens from `design/tokens/roles.json`. |
| Restart | The selected session, the split and the screen (main or scratch) come back. An nvim starts again only when its scratch screen is in front, else on ⌘J. Stored on this Mac only. |

## Focus rules

Accepted by the user (ask-7), from `design/shell-brief/focus-rules.md` § 1, adapted to this model. Its § 2 cases table is the check list where it still fits.

1. **One place has the keys.** The keyboard is in one pane or in the sidebar, and only that place has the accent edge.
2. **Only you move things.** Focus, the screen (main or scratch), the split and the layout change only on the user's click or key on this Mac, and focus then goes to the thing opened.
3. **Plain shows, ⌥ splits.** A click or ↩ on a row shows the thing on the main screen; with ⌥ it goes into the split, replacing what the split holds.
4. **One thing, one place.** A session, a terminal and an nvim each show in one place at a time.
5. **Close gives focus back.** Closing the split, a popup, the drawer or the palette, and leaving the scratch screen, return focus to the place it was in before. Nothing stops running.
6. **Others ask in their own pane.** An agent, a cron job, a trigger, a graph or the phone only writes in its own session: a card in its transcript, a mark on its row and the dock. Nothing opens and no focus moves. An agent request for a review, a file, a terminal, `ui_focus`, a worktree switch or a browser handoff becomes a card with one key in its transcript; the tool replies `offered`. A doc that waits opens only on the user's key (↩ on the card or the "▤ doc" chip); a doc that opens at once does not take the keys while the composer has text.
7. **A restart changes nothing.** See Restart above.

Also ruled: picking a plugin in the dock (click or ⌘1…⌘9) puts the keys in its tree; Esc gives them back to the pane. j k in the tree only move the cursor; no pane opens.

## Keys

Checked against `docs/shortcuts.md` on 5 Dec 2026. "Changed" keys need `docs/shortcuts.md` updated in the commit that rebinds them.

| Key | Does | Mark |
|---|---|---|
| ⌘J | Scratch screen of the selected session, and back. A menu key, so it works from nvim and terminals. Today: Switch Popup Focus | changed |
| ⇧⌘J | Switch Popup Focus (moved from ⌘J). Free today | changed |
| ⌘1…⌘9 | Pick dock slot 1…9 (only the slots shown in the dock); the keys go to its tree. Today: sections | changed |
| ⌥⌘T | The worktree's terminal in the split of the screen in front: show or hide; start one if none runs. Free today | new |
| ⇧⌥⌘T | A second terminal of the worktree. Free today | new |
| ⌘W | In the split: close it. On the main pane with a split: the split becomes the main pane; without one: nothing. Today: depends on the section | changed |
| ⌥-click on a row or a mark | Into the split | new |
| ⌃⌘S | Sidebar; the drawer on the scratch screen and under 1000 pt | in use, same meaning |
| ⌃⌘1…⌃⌘9 | Numbered sessions | in use, same meaning |
| ⌃⌘↑ ⌃⌘↓ | Previous, next session | in use, same meaning |
| ⌃⌘J ⌃⇧⌘J | Next, previous session that needs you | in use, same meaning |
| ⌘\ ⇧⌘\ | Ask aside (opens in the split); aside full page or beside | in use, same meaning |
| ⌥⌘← ⌥⌘→ ⌥⌘↑ ⌥⌘↓ | Named panes in Agents; the split is one of them | in use, same meaning |
| ⌘B | Chat; on the scratch screen the chat column | in use, same meaning |
| ⌘K, ⌘N, ⌃⌘N, ⌥-click on + | Palette; new session; New session in… | in use, same meaning |
| ⌘, ⌥⌘A ⌘/ | Settings; keep awake; keys | in use, same meaning |

Not used by this model (proposed in rounds 2–4 for tabs and moves, left free): ⌥⌘1…⌥⌘9, ⌥⌘E, ⌥⇧⌘E, ⌥⌘N, ⌥⇧⌘N, ⌥⌘P, ⌥⌘\, ⌥⇧⌘\, ⌥⇧⌘ arrows, ⌥⌘↩, ⇧⌘T, ⇧⌘W, ⌥⌘[, ⌥⌘].

## Dropped on the way

- Rounds 1–4: one sidebar of open things (B1–B3), screens as tabs, pinned screens, the preview tab, "bring" as a move between tabs, the tab strip with its overflow. The user (after round 4): the tab scheme "looks complex and not clear".
- Session windows (`design/features/session-windows/`): cards in several windows, the move menu, splits in two directions.

## Open points

The designer drew these where no ruling exists; each is open for the user:

- **⌘W on the main pane when the split holds no session.** The ruling ("the split becomes the main pane") is drawn for a session in the split. With a terminal, an aside or Backlog in the split, the main pane would stop being a transcript. Does ⌘W do nothing then?
- **Two terminals:** ⌥⌘T shows the one used last; a click on the terminal mark opens a short list (SF-3).
- **The label that closes "N more"** in the "Needs you" block: drawn as "Show 4".
- **Backlog's smallest width:** drawn at 360 pt (the designer's number); the plugin sends the real one.
- **Roles for values with none:** the drawer's shadow and scrim (`cm.css` `--sh`, `--scrim`) and the permission card's fill in the transcript have no role in `design/tokens/roles.json`.

Changed by the designer beyond the rulings (accept or revert when building):

- The "Needs you" block uses the warning `toneBg` and `toneBorder` roles (rounds 4 and 5 used a lighter warning mix that has no role).
- Under 1000 pt the pane with the keys has its accent edge drawn just inside its bounds, because a flat sheet has no card edge.
- With the bottom band (5 Dec 2026): the status line text went from 11 pt to 12 pt, so it shares the baseline of the workspace name; at 1280 the dock row lost its own top border (one alignment edge, no stroke on the glass).

The role mapping on SF-5 (surface1–3 = `--s1`…`--s3`, border = `--bd`, borderStrong = `--bd2`, hover = `--hov`, pressed = `--prs`, selectedIdle = `--seli`, selected = `--sel`, toneBg = `--ac-bg`/`--ok-bg`/`--wa-bg`/`--er-bg`, toneBorder = `--*-bd`, faint = `--t4`, muted = `--t3`, text2 = `--t2`, ink = each tone's `-i`, on = `--on-ac`) was checked against `cm.css` and `roles.json` (same mixes) on 5 Dec 2026.

### Decided by the orchestrator (5 Dec 2026, defaults, no user question)

- ⌘W on the main pane: with a session in the split, the split becomes the main pane; with anything else in the split (terminal, aside, plugin screen), ⌘W does nothing; the main pane is always a transcript.
- Two terminals, the "Show 4" label and Backlog's 360 pt stay as drawn; the plugin sends its real smallest width.
- The drawer's shadow and scrim and the permission card's fill get new roles in `design/tokens/roles.json` when the shell is built (colour-token goal #1032).
- Both designer changes are accepted: the "Needs you" block uses the warning `toneBg`/`toneBorder` roles; under 1000 pt the accent edge is drawn inside the focused pane.
