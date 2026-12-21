# Sidebar button (Mac)

Claude Design, round 1, 10 Dec 2026 (canvas (private link), page r1). The user's rulings (ask-2): direction A, the three extras below, and the button at the left edge in full screen. Direction B (a 38 pt strip with the lights and the button always in sight) is in `rounds/`.

This replaces the parts of `design/features/plugin-screens/rules.md` § Sidebar hidden, and narrow windows that name the show-sidebar button.

## Boards

| Board | What |
|---|---|
| `R1-1-A-Shown` | Sidebar shown: lights · button · title … bell |
| `R1-2-A-Hidden` | Sidebar hidden: the corner tag at rest and on hover; status line without the button |
| `R1-4-Edges` | Right-side sidebar, full screen, under 1000 pt, the switch |
| `R1-5-Rules` | Numbers, old and new rules text |

## Rules

- **One place.** The show/hide-sidebar button is right after the traffic lights and keeps its pixel with the sidebar shown and hidden. It is not in the status line.
- **Sidebar shown:** the header reads lights · button · title … bell. The drawer under 1000 pt has the same header; its button closes the drawer, as ⌃⌘S.
- **Sidebar hidden:** no top row. While the pointer is in the top-left 120 × 48 pt, a glass tag shows the lights and the button, each on the pixel it has in the header.
- **Status line:** the name of what is on screen, right after the dock; "N need you" is before the bell (21 Dec 2026, `design/features/dock-hidden/rules.md`).
- **Full screen:** while the title bar is up (the pointer at the top edge), its glass capsule holds the lights and the button after them, as in a window; the button shows or hides the sidebar. While the title bar is away (no lights), the button is at the left edge of the header; with the sidebar hidden the corner tag holds the button alone. The title bar covers the corner tag, so without the button in the capsule full screen had no button in sight (the user, 11 Dec 2026).
- **Sidebar on the right:** the hide button is at the right end of the sidebar header (glyph `sidebar.right`); the lights show only in the corner tag on hover. With the sidebar hidden the show button is in that top-left tag after the lights, not in a top-right tag as `R1-4-Edges` draws: the main pane's name tag sits in the top-right corner, and a second tag there would cover it.
- Keys do not change: ⌃⌘S.

## Numbers as built

The boards count a 38 pt header and lights at x 20–72. The app's header is `theme.header` (32 pt at the default font) and the lights are at x 17–77, so the build keeps the board's relations, not its pixels:

| What | Value |
|---|---|
| Button | 24 × 24 hit area, 8 pt after the zoom light (`WindowLights.button` = 77 pt from the sidebar's leading edge), centred on the lights; glyph `sidebar.left` in `theme.ui`, `text2`, hover `foreground` on `hover` with radius `radius.m` |
| Title | 6 pt after the button |
| Corner tag | 28 pt high, centred on the lights (y = gap + header / 2), starts at the pane gap; hover zone 120 × 48 |
| Full screen | title bar up: button 8 pt after the zoom light, the capsule ends 4 pt after it; title bar away: button 4 pt from the sidebar's leading edge |
| Tooltip | "Hide the sidebar (⌃⌘S)" / "Show the sidebar (⌃⌘S)" |
