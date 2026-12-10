# Tab keys · rules

> **Replaced by `design/features/plugin-screens/rules.md` (10 Dec 2026; not built yet):** ⌘1…⌘9 pick plugins again and switch the whole screen; ⌥⌘1…⌥⌘9 and ⇧⌘[ ⇧⌘] are free; a plugin key opens no drawer while the sidebar is hidden. One hidden flag per window stays. Until the build lands, the app works as this file says.

Ruled by the user on 7 Dec 2026 (ask doc "⌘1…9 для табов", round 1 of `design/tab-keys-brief/`): direction A · Window sidebar. The ask: «Хоткеи надо теперь передать cmd+1/2/3… теперь логичнее сделать для табов», and what the sidebar does when it is hidden and the user picks another plugin or comes back to a tab.

Boards: `boards.html` (TK1-1 Compare, TK1-2 A flows, TK1-5 Key hints, TK1-6 Rules). Rejected directions: `rounds/TK1-3-B-Flows.dc.html` (sidebar per tab), `rounds/TK1-4-C-Flows.dc.html` (no plugin keys).

## Keys

| Key | Does | Was |
|---|---|---|
| ⌘1…⌘8 | Tab N; a key with no tab does nothing | ⌥⌘1…⌥⌘8 |
| ⌘9 | The last tab, at any number of tabs (Safari, Chrome, Ghostty) | ⌥⌘9 (tab 9 only) |
| ⇧⌘[ ⇧⌘] | Previous, next tab, wrapping | ⌥⌘[ ⌥⌘] (no alias: the user ruled no) |
| ⌥⌘1…⌥⌘9 | Nth plugin in the dock order, More counted | ⌘1…⌘9 |
| ⌃⌘1…⌃⌘9 | Nth session row; with the sidebar hidden it opens the session directly, no drawer first | same |

The iPad Companion keeps ⌘1–⌘4 for its plugin tabs (Agents · Backlog · Wiki · More): it has no container tabs, so "⌘N goes to the Nth tab you see" is true on both.

## State model

| State | Kept |
|---|---|
| Picked plugin | per window, stored |
| Hidden | one flag per window, stored; today's per-plugin flags are read once as the flag of the picked plugin |
| Drawer open | per window, never stored |
| Parts, part with the keys, scratch pad | per tab |

So a tab switch never moves the layout, and "hide, then pick another plugin" keeps the sidebar hidden.

## Drawer

- A plugin pick (key, dock, ⌘K) while hidden opens that plugin's tree as a drawer over the tab, as under 1000 pt. The keys go to the tree.
- It closes on Esc in the tree, the same plugin key again, a tab switch (⌘1…⌘9, ⇧⌘[ ⇧⌘], a click on a tab), ⌘T, ⇧⌘W, ⌘J, and on ↩ or a click on a row (the row shows in the part with the keys). The keys go back to a part.
- ⌃⌘S with the drawer open at ≥ 1000 pt docks it (the sidebar is shown for the window, the keys stay in the tree); under 1000 pt it closes it.
- Fixed defect: before, an open drawer stayed over the next tab after a tab switch, without the keys.

## Key hints

- Hold ⌘ alone ½ s: the first glyph tile of each tab shows its key digit (same 20 pt tile, `surface3` fill, `borderStrong` edge, `foreground` digit 11 pt bold; the state dot stays; no tab moves).
- Hold ⌥⌘ ½ s: each dock slot shows a 12 pt digit cap at its lower right (`surface3`, `borderStrong`, `foreground`). More has no cap.
- The rows of the More menu carry ⌥⌘N as the menu's own key text, at any time the menu is open.
- Any other modifier set, a key press or a click hides the digits; a fast chord shows nothing. ⌃ alone keeps showing the session row digits.
- Tooltips give the key: "Review feat/login-lockout ⌘1" on the whole tab, "Terminals ⌥⌘3".

Differs from the boards: TK1-5 draws digit caps on the More menu rows while ⌥⌘ is held (Wiki 5, Graphs 6). An AppKit menu takes no overlay, so the rows show the key text instead.
