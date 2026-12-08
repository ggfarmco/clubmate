# Round 1 — six directions (Claude Design, 8 Dec 2026)

Canvas https://claude.ai/artifact/HrCJxcZkGd2prZzVmXowEg, page `r1`; chat https://claude.ai/chat/588a6a4e-2f08-4abd-8efa-04adea2c9914. Round took about 12 min.

Pages: `round-1.html` (all six), `board-A.html` … `board-F.html` (one direction each, with close-ups of the bar area). Boards: `R1-*.dc.html` (cm.css blob `db5fe8b2…` = repo `design/language/source/cm.css`).

Today: 81 pt of chrome above the first content line.

| | Direction | Pitch (designer) | Saved: 1 tab + 1 part / 3 tabs + 2 parts | Cost (designer) |
|---|---|---|---|---|
| A | Fold | With 1 tab the tab bar goes away; its + and the scratch-pad pocket move into the part header | −40 / 0 | Content jumps 40 pt when a second tab opens; nothing saved with many tabs; at 1 tab a header drag needs a drop shelf for tab, + and pad targets; a + in a part header looks like it belongs to the part |
| B | Lens | The front tab becomes the header of the part with the keys; parts have no header row | −33 / −33 | Other parts show title and Stop only on hover (name tag) or when they get the keys; more controls in the bar, so other tabs shrink to tiles sooner; the front tab loses its hover × (⇧⌘W or its menu) |
| C | Float | Each header is a 26 pt capsule at the top right of its part; agent text flows around it; over nvim or a terminal it fades while you type | −33 / −33 | Covers terminal cells at the top right; on hover it covers text for a moment; needs its own light frame |
| D | Shelf | Tabs become the top section of the sidebar; no tab bar | −40 / −40 | Sidebar hidden: only a "2 tabs ▾" switcher; busier sidebar; a drag with the sidebar hidden slides the sidebar in for the drop targets |
| E | Bottom line | Tabs move into today's 32 pt bottom band, like a tmux status line | −40 / −40 | Not where Mac apps put tabs; a drag to a tab crosses the window; the status text gives way to tabs |
| F | Hairline | 28 pt tab bar and a 20 pt header line that grows to the full header when the pointer comes near | −16 / −16 | Smallest gain; reverses round 2 "header buttons always shown" (found by hover, the part menu, and shown until the first split) |

Light frames only on B and C (shadow and edge need a light check).

**Designer's pick:** B (Lens), plus C's hover name tag for the parts without the keys. Reasons: the only direction that saves the same 33 pt in every frame with no layout jump; every drop target stays where it is today (other part, tab, +, pad chip); it removes a real duplicate (the front tab title already is the title of the part with the keys); the glyph tiles become the part switch at every width. Price: other parts lose their always-visible controls; the name tag and one click to give a part the keys cover that. Second: D (40 pt everywhere) if the user mostly has 1 tab and the sidebar shown. A is the safest to ship but helps only the 1-tab case.

**Keys:** no direction adds or rebinds a key. Keys on the boards: ⌘T ⌘W ⇧⌘W ⌘J ⌘. ⌥⌘\ ⌥⇧⌘\ ⌥⌘↩ ⌃⌘S, ⌘1…⌘9 (D), all in use with today's meaning (checked against `docs/shortcuts.md`).

**Board notes:** the designer says WCF-2's tooltips still show ⌥⌘D for split right; that is a known board note (`design/features/workspace-container/rules.md`, the build uses ⌥⌘\).
