# Tab model · round 1 · notes (8 Dec 2026)

Claude Design, canvas https://claude.ai/artifact/BaE8wtiAyzXbq1bWVPXYb3, page `tm-r1`, chat e43ca13b (the shell chat). Prompt: `../prompt-r1.md` (7.0k, sent as one paragraph). 6 boards in about 7 min. No other page was changed.

## Files

| File | What |
|---|---|
| `TM1-1…TM1-6-*.dc.html` | The round as exported from the canvas |
| `cm.css` | The canvas's CSS copy (`/_blob/fb5e2860…`), the same bytes as `design/language/html/assets/cm.css` |
| `variants/TM1-1{A,B,C}-Tab-Chip-Pad.dc.html` | TM1-1 cut to one variant each (`split_tm1.py`: header + that variant's column; B also keeps the two full-window frames) |
| `round-1-tm1-a.html`, `round-1-tm1-b.html`, `round-1-tm1-c.html` | One self-contained page per TM1-1 variant (`build.mjs`, configs `tm1-{a,b,c}.json`) |
| `round-1-tm2-6.html` | TM1-2…TM1-6 on one page (config `tm2-6.json`) |

All four pages were rendered with headless Chrome and looked at: styles and fonts load, no bare markup, nothing cut.

## TM1-1: the designer's pick

**B, the pocket.** The pad tiles are 16 pt in a small pocket (22 pt high, 8 pt corners, hover fill); the pocket's 1 pt edge is the divider. Hidden: the tiles at 45 %. In front: the pocket is raised as the tab in front is (pressed fill, top highlight, shadow).

Why (designer): the pad is one place, and the pocket shows it as one place. A click on it is ⌘J and a part header drops on it, so the target must be easy to see and to hit. "In front" uses the raised look the user already knows from the tab in front. It is narrower than A. All other boards (TM1-2…6) draw B.

| Variant | Look | Designer's line |
|---|---|---|
| A · a rule, then tiles | Part tiles, a 1 pt rule 14 pt high, pad tiles at 20 pt; empty pad: one dashed tile; in front: strong edge + small shadow | Closest to "one more split", but the widest; "in front" is only a change of ink |
| **B · a pocket** (pick) | As above | One clear place to click and drop on; "raised" reads as for a tab. Weak point: the pocket's edge is faint in Mate dark while the pad is hidden; it may need one step more contrast |
| C · a layer on top | No divider; pad tiles at 16 pt, lifted 4 pt over the corner of the last part tile, with a shadow | Says "over the parts" best, but the tiles cover each other and the state dots collide |

## What the designer added (not in the brief)

1. **A full bar:** first the titles get short, then tabs not in front lose their title; the tiles never shrink.
2. **"+N" with a dot:** a pad thing that needs you takes the place of the second tile, so its dot is never hidden behind "+N".
3. **Drop label on the pocket:** "Drop to move to the pad". It floats under the bar and does not use the words "Scratch pad".
4. **⌘ held:** each tab's first tile shows its digit, the pad tile shows "J". (The designer guessed; it matches `design/features/tab-keys/rules.md` § Key hints.)
5. **Sheets:** Quit nvim, Close Terminal and Close Session are sketches; only the nvim sheet's buttons come from the brief, the rest of the wording is the designer's.
6. **The limit is per layer:** 4 parts in the tab and 4 on the pad.

## Rules the designer questioned (all drawn as written)

1. **A page and a session are one kind.** By step b, a click on a wiki page or a task while the keys are in a session turns over that session, also one that needs you. This is the same kind of surprise as the nvim one, only softer. Option: a page turns over only a page, a session only a session; a page with no page part gets a new part.
2. **Step c "had the keys last" is weak.** With two reading parts, a click from the nvim goes to the one that had the keys last, which may be the one the user wants to keep. A drop is the way out, but the user must know that.
3. **Refused at 4 parts while the pad has room.** gf with no nvim on the desk does nothing, though the pad may be empty. Option: at 4 parts the thing goes to the pad and the pad shows. Kept "refused" because it is simpler to learn. (The user already chose "refuse" over "open on the pad" in ask-1, question 7.)
4. **⌘W note is uneven.** ⌘W on an nvim or a terminal shows "keeps running", on a session nothing. Either all three say it, or none after the first few times.
5. **A click on the pad tiles of a tab not in front does two things** (goes to the tab and shows its pad). Fast, but the only click in the bar that does two things.
6. **"Move to Scratch Pad"** stays in the part menu with those words (TM1-3). The ruling removes the words from the bar only; the designer asks if the menu must change too.
7. **One pad per tab is final** (designer: "WCF-6 said one pad for the window"). Not a change: rules.md § Scratch pad and decision 4 already say one per tab since 7 Dec 2026; only the WCF-6 board is old.

## Drift found on the boards (fix in the final set; not questions)

- **TM1-6 keys:** split keys drawn as ⌥⌘D ⌥⇧⌘D; the agreed keys are ⌥⌘\ ⌥⇧⌘\ (rules.md decision 17, ⌥⌘D is a macOS key).
- **TM1-6 keys:** tabs drawn as ⌥⌘1…⌥⌘9; since 7 Dec they are ⌘1…⌘9 (`design/features/tab-keys/rules.md`).
- **TM1-6 keys:** ⌥O is in the "Open in nvim" row with gf ⌘D ⌘R; ⌥O is the open items queue, a page (reading kind), as concept.md § 2 row 5 says.

## Open questions

1. **For the user:** which TM1-1 variant (A, B or C)? Designer's pick: B.
2. If B: give the pocket edge one step more contrast in Mate dark (designer's own note)? Default: yes.
3. Designer's question 1 (page vs session kind) touches a user ruling (ask-1, question 1: "a session or a page goes to the part that holds a session or a page"). Default: keep the ruling; ask the user only if they want pages split from sessions.
4. Designer's question 4 (⌘W note on a session too, or none after a few times). Default: keep the brief (note only for nvim and terminal: a session runs on visibly in the sidebar).
5. Designer's question 6 ("Move to Scratch Pad" in the part menu). Default: keep it; the ruling is about the bar.
