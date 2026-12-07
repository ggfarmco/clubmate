# Round 4 · move a part — ruling (Claude Design, 7 Dec 2026)

Canvas https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3#page-wc-move, chat https://claude.ai/chat/e43ca13b-1415-41a6-949b-6b4144506bac. Prompt `prompt.md`; boards `WCM-1…6` (`.dc.html` + `.png`), round page `index.html`; the same boards in `design/features/workspace-container/`. 6 boards in about 8 min. Not a DRAFT: the designer drew it.

User ask (7 Dec 2026): «Надо подумать как можно будет расположение менять, это было бы полезно» → «drag заголовка и мб какие-то опции или тип того сделать». This reverses decision 9 ("a part header cannot be dragged"). Decision 24 (a sidebar row dropped on a tab that already shows it is refused) stays.

## Questions

a) **Previews.** Swap: the whole target part gets the 1.5 pt accent edge and the `toneBg` accent wash, label "Drop to swap with ‹title›". Edge: only the half where the part will land gets the edge and wash, label "Drop to put left of ‹title›" (right of, above, below). Band: the outer 25 % of the part at that side, at least 48 pt and at most 160 pt; in a corner the nearer edge wins; the rest is the middle.
b) **Pad target while hidden.** A dashed "Scratch pad" chip next to the tabs, only during a header drag and only while the pad is hidden. A drop on it moves the part to the pad of the tab in front and shows that pad.
c) **Header menu.** Right-click (context) menu only, no visible control. Order: Move to New Tab · Move to Tab ▸ (the other tabs by title) · Move to Scratch Pad (on a pad part: Move to This Tab) · Swap with ▸ (the other parts by title) · separator · Close ⌘W. The same actions are in ⌘K for the part with the keys.
d) **Refused drops.** WCF-3 look: a red × on the ghost, no wash. Status line texts: "That tab has 4 parts", "Already in that tab", "9 tabs is the limit", "The scratch pad has 4 parts", "Already on the scratch pad". A drop on the part's own place or own tab does nothing, with no text. In the menu a refused entry is dim with a short reason ("has 4 parts", "shows it", "9 tabs", "no other part").
e) **Ghost and the place left.** The ghost is the same small capsule as a sidebar row's (glyph tile + title), not the shrunk part. The part stays in its place at 45 % opacity with a dashed edge and a pressed header; nothing gets a new size until the drop. ⎋ ends a drag with no change.
f) **One part on screen** (under 1000 pt, and while zoomed): the glyph tiles of the tab in front take the drop and a tile takes only a swap (no edge zones; for an edge use 1000 pt or more, or end the zoom). Tabs, + and the chip work as at 1280. Zoom does not end; if the zoomed part goes to another tab, the old tab is no longer zoomed.

## Defaults

1. Header drag: **kept.** The drag starts after 4 pt of pointer travel; a press with no move is a click, so the four buttons work as before.
2. Drop on a part (middle swaps, edge puts it at that side, the old place closes as ⌘W): **kept, one change by the designer:** at 4 parts an edge drop is **allowed**, because a move inside one layout does not add a part (the count stays 4). If refused, the text would be "4 parts is the limit".
3. Drop on a tab / on +: **kept.** The target tab comes in front, the moved part has the keys, the old place closes as ⌘W (a tab that lost its last part stays, empty).
4. Scratch pad: **kept, renamed:** on a pad part the entry is "Move to This Tab" (to the tab under the pad), since "Move to Tab ▸" is also in the menu. After it the pad hides and the part has the keys in the tab. The hidden-pad target is the chip of (b).
5. Options menu: **kept** as a context menu, no new header button; entries as in (c); plus the ⌘K entries.

## The designer's open questions, my defaults

- One pad per tab or one for the window: the designer drew from WCF-6 (one for the window). rules.md decision 4 (7 Dec) says one per tab; the boards' words fit both ("the tab under the pad"); I changed the WCM-3 chip note to "the pad of the tab in front" and WCM-6 to "still five concepts" (it said six, with move as a concept) and published both back to the canvas.
- Edge drops at 4 parts: allowed, as drawn.
- After Move to This Tab: the pad hides, as drawn.
- Pad in front: a header drag from a pad part does not drop on a tab or + (decision 14: while the pad is in front only its parts take a drop); the menu moves it.
- A key for the header menu: none.
- Sidebar rows and edge zones: no; a row keeps one kind of drop (decision 7, "a drag never splits").
- Drag threshold: 4 pt.
- Zoom: a header drop on a tile while zoomed keeps the zoom (decision 25 still ends the zoom for a sidebar-row drop).

## Board notes for the build

| Where | Drawn | Build |
|---|---|---|
| WCM-6 | "Six concepts … and move" (fixed in the repo copy and the canvas) | Five concepts; a move is an action on a part |
| WCM-3, WCM-4 | The pad as one per window in the designer's text | One pad per tab (rules.md decision 4) |
| WCM-4, WCM-6 | Move actions in ⌘K | Palette entries "Move part to new tab", "Move part to tab…", "Move part to scratch pad", "Swap part with…" for the part with the keys; no keys |
