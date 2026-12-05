# Session windows — rules (Claude Design rounds 1, 2 and final set, 5 Dec 2026)

Mac only. The iPhone and the iPad stay as they are, and the Companion reads nothing new. Canvas "Clubmate · Session windows" (https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, pages r1, r1b, r1c, r2, final; chat https://claude.ai/chat/e43ca13b-1415-41a6-949b-6b4144506bac). Brief and rounds: `design/session-windows-brief/` (`brief.md`, `round-1.html`, `round-2.html`). The user ruled after round 1 (the model change, `brief.md` § Round 2) and after round 2 (the link, Code starts nvim, ⌘W on an editor card, the sidebar). Rejected boards are in `rounds/`.

A window is a layout of cards. An **editor card** is the nvim of one worktree. A **chat card** is one agent session. A chat card and an editor card are **linked** when they share a worktree and a window. Later, a plugin can add its own card kind (lazygit per worktree, a Wiki page) with the same header.

Boards (a PNG next to each `.dc.html`; all on one page in `boards.html`, built from `boards.json`):

| Board | Shows |
|---|---|
| `F-1-Code-Default-Split-1280-Mate` | Main window Code at 1280 Mate dark: the default layout (editor + chat of the current worktree), the split editor A + chat A + chat B, the split picker |
| `F-2-Link-States-1280-Mate` | Six link states under the same-window rule, with an nvim in another window and "Open editor" |
| `F-3-SecondWindow-Sidebar-1280-Mate` | A second window with two reviews of two worktrees; the sidebar over the cards and pinned |
| `F-4-Compact-800-MateLight` | Compact at 800 Mate light: the main window and another window, plain and with the drawer |
| `F-5-Editor-Close-Quit-Move-Mate` | An editor card with no session, ⌘W on an editor card, the Quit nvim sheet, the move menu, the drag targets |
| `F-6-Rules` | The rules and the final keys (this file is the written copy) |

## Ruling

| Point | Ruling |
|---|---|
| nvim | One nvim per worktree, as today. No nvim per session. |
| nvim start | Only by the user's own action: open an editor card (⌥⌘E, the sidebar's nvim row, the split picker), show Code for a worktree (user ruling, round 2), "Open in nvim", "Review changes". An agent, a cron job or a trigger never starts one. |
| nvim stop | Only when the user quits it. No idle stop and no limit. |
| One place | An nvim shows in one card at a time. Opening it somewhere else moves it there; the old card stays and says where it went. |
| Editor card with no session | Allowed. ⌘B adds a chat card for its worktree. |
| Two reviews in one worktree | Two tabs of one nvim, two chat cards. |
| Link | Linked = a chat card and an editor card on the same worktree, both in the same window (user ruling, round 2). The place in the layout does not matter. Not linked: another worktree, or the same worktree with its nvim in another window or not running. |
| What the link carries | As today: the chat sees the file open in that nvim and its current review; the composer shows both as chips. |
| How the link shows | Every card header shows its worktree. A linked label has a link mark. The focused card has the accent edge, and each card linked to it has its label in the accent. A chat that is not linked shows the full worktree label, plain; a window mark when its nvim shows in another window; "Open editor" or "Bring editor here" (⌥⌘E); no file and no review. |
| Session pick | Never moves the editor: choosing a session or focusing a chat changes no nvim, tab or file (today's rule stays). |
| Code | The main window's layout of the current worktree: its editor card and one chat card. Showing Code starts that nvim when it does not run. It differs from another window only by the rail, the top row and the title picker. |
| Other windows | A layout of cards with no rail and no top row. |
| Close a card | ⌘W closes the focused card. On an editor card the nvim runs on with its tabs, review and unsaved buffers (user ruling, round 2); the sidebar row says "running, not shown". On a chat card the session runs on. |
| Close a window | ⇧⌘W closes the window and all its cards. No session and no nvim stops. |
| Quit nvim | `:qa`, or "Quit nvim" on the sidebar's nvim row or in ⌘K. No key of its own. The card closes. With unsaved buffers a sheet offers "Save all and quit" or "Cancel"; there is no discard button. |
| Reopen | ⇧⌘T reopens the last closed card or window. |
| Move a card | One menu on the card's move control: New window, each open window, Beside a card. Keys: ⌥⌘N to a new window, ⌥⇧⌘ arrows to a side inside the window. Drag by the header onto a card edge, onto another window, or out of the window. |
| Split | ⌥⌘\ right, ⌥⇧⌘\ down. The picker asks what goes there: the nvim and the sessions of the focused card's worktree first, then the other worktrees. Choosing an nvim that does not run starts it. A split with no room is refused. |
| Card header | 32 pt, the same slots on every card: traffic lights (on the first card of a window with no top row), icon, title, worktree, then split right, split down, move, zoom, close. The controls show on the focused card and on hover. |
| Look | As r1c: glass on the window ground only, tint `--bg` at 80 %; opaque cards; one 8 pt gap; card radius = window radius − 8; the focused card has the `--ac-bd` edge; a window that is not key goes flat. |
| Densities | Comfortable at 1000 pt and wider: cards on glass, 8 pt gaps, the accent edge for focus. Compact under 1000 pt by itself, and a setting above it: one flat sheet, 1 px hairlines, no glass, no gaps, the same 32 pt header; focus by a darker header, nvim's mode block and the composer ring. |
| Sidebar | Main window, Agents: always shown, as today. Main window, Code (no sidebar today), and other windows: hidden; ⌃⌘S shows it over the cards (user ruling, round 2). Pinned, it pushes the cards (in another window it also holds the traffic lights). Compact: a drawer over the panes, next to the rail in the main window, from the left edge elsewhere. |
| Sidebar content | Today's tree by worktree, the same in every window, plus one nvim row per worktree: "not running", "running, not shown", the window mark when it shows in another window, [+2] for unsaved buffers. Card marks: accent = the focused card, grey fill = another card in this window. ⏎ on a row opens that card beside the focused one, or goes to it; ⌥⏎ brings it into this window. |
| Not the user | A session from cron, a trigger, a graph node, the phone or an agent opens no card, starts no nvim and takes no focus. |

## What the plugin decides and sends

The plugin decides what an object means and sends it as fields. The core draws the header controls, the focus edge, the link mark, the window marks, placement and density, and works out the link from the worktree and the window. The Companion reads nothing new.

| Field | From the plugin | What the core does with it |
|---|---|---|
| Kind, object | "session S", "editor of worktree W" | One card per object, never two cards for one |
| Title, icon | The session title; "nvim" | The header and the sidebar row |
| Worktree | The worktree the object is on | The label; the link |
| State | Icon, text and badge (needs you, running, asks); the agents plugin decides what they mean | Shown in the header and the sidebar row; the core adds no state of its own |
| Editor facts | From editor-nvim: running or not, the count of unsaved buffers, the current file, the current review | The sidebar marks, the quit sheet, the chips of a linked chat |
| Hints, size | Key hints for the status line; the smallest size | The status line; a split with no room is refused |

## Keys (proposals; `docs/shortcuts.md` decides)

The pattern: ⌥⌘ is the card layer; ⇧ added moves or splits the other way.

| Key | Does | Mark |
|---|---|---|
| ⌘B | Show or hide the chat card for the focused editor's worktree | in use, same meaning |
| ⌃⌘S | Show the sidebar over the cards, or hide it | in use, same meaning |
| ⏎ on a sidebar row | Open that card beside the focused one, or go to it | in use, same meaning |
| ⌘W | Close the focused card | changed |
| ⌥⌘← ⌥⌘→ ⌥⌘↑ ⌥⌘↓ | Focus the card in that direction, in every window | changed (see Open) |
| ⇧⌘W | Close the window | new |
| ⌥⌘E | Open the editor of the focused card's worktree beside it, or bring it here; with no card, the current worktree | new |
| ⌥⌘\ / ⌥⇧⌘\ | Split right / down of the focused card | new |
| ⌥⌘N | Move the card to a new window | new |
| ⌥⇧⌘← → ↑ ↓ | Move the card to that side inside the window | new |
| ⌥⌘↩ | Zoom the focused card; again to restore | new |
| ⇧⌘T | Reopen the last closed card or window | new |
| ⌥⌘[ / ⌥⌘] | Back and forward through the cards you focused, across windows | new |
| ⌥↩ on a sidebar row | Bring that card into this window | new |

Checked against `docs/shortcuts.md` on 5 Dec 2026: ⇧⌘W, ⌥⌘E, ⌥⌘\, ⌥⇧⌘\, ⌥⌘N, ⌥⇧⌘ arrows, ⌥⌘↩, ⇧⌘T, ⌥⌘[ and ⌥⌘] are not in use. ⌥↩ is in use only in the composer (new line) and in the voice panel's confirmation, not on a sidebar row. The round 2 keys ⌘/ (panel keys in Agents), ⇧⌘M (Tour pane), ⌃⌘ arrows (workspace and session), ⌘\ and ⇧⌘\ (asides) and ⇧⌘↩ (Send back in an aside) were in use and were replaced. Two corrections to the board F-6: today ⌘W in Code does nothing (it closes the window only in a window with no workspace), so "changed" means it gets a new meaning in Code; and today ⌥⌘ arrows go to named panes in Agents (sessions tree, prompt, transcript), not in a direction, so F-6's mark "in use, same meaning" is changed here to "changed".

## Open (not ruled; the boards do not decide them)

1. ⌘W on the last card of a window: the window closes, or it stays empty. No board shows it.
2. Two chat cards on one nvim (two reviews in one worktree): F-2 shows both composers with the nvim's current file and tab, as today. Whether a chat shows its own review's tab is open.
3. Pinning in compact density: the drawer draws a pin button, but no ruling says whether the drawer can be pinned.
4. ⌥⌘ arrows: in Agents today they go to named panes (tree, prompt, transcript); as card focus by direction they would change meaning in Agents.
5. Carried over from earlier rounds without an explicit ruling: the ⌥⌘[ / ⌥⌘] history, ⇧⌘T, the 6-second status line after a close, and the order of the split picker (the focused card's worktree first).
