# The dock stays (Mac)

Claude Design, round 1, 21 Dec 2026 (canvas page r1). The user picked direction A, "Fixed dock", on 21 Dec 2026 with the width of rule 2. The board draws a fixed 272 pt; where the board and this file disagree, this file wins. Direction B (the icons first) and the review board are in `rounds/`, the designer's answer is `designer-reply.md`.

## Rules

1. **Always on screen.** The dock is in the bottom band with the sidebar shown, hidden, and under 1000 pt with the drawer closed or open. Its icons stay on the same pixels.
2. **Width:** the saved sidebar width plus the pane gap on both sides, never under 272 pt (`DockModel.width`): 272 for a sidebar of 200–256 pt, 336 for 320. It is the same with the sidebar shown and hidden; while the divider is dragged the dock follows it. A fixed 272 would send the fifth icon (Backlog) of a 320 pt sidebar into More.
3. **One dock.** The drawer has none of its own. It ends above the band with its shadow, also when it opens over a wide window with the sidebar hidden. The only 1 pt line is the open drawer's bottom edge.
4. **Status line, in order:** the name of what is on screen (only while no sidebar is on screen), free space that drags the window, the pane slot with its rule, "N need you", bell, mic, Pair iPhone, usage, Awake, ⌘/ keys, ⌘K. When "N need you" shows does not change (`StatusLine.needsShown`). One session reads "1 needs you".
5. **Short of room** (`StatusRoom`): usage loses its reset time, Pair iPhone becomes an icon, Awake becomes an icon, usage goes, Pair iPhone goes, "⌘/ keys" becomes "⌘/", the name is cut at its end down to 96 pt, "N need you" becomes icon and number, the name goes. The dock icons, bell, Awake and ⌘K never go.
6. **A dock click** does what the plugin's key does: it opens no hidden sidebar; an open drawer stays and changes its tree; a click on the picked plugin closes an open drawer.
7. **Sidebar on the right:** the band is mirrored, the dock is at the right end. Full screen: the same row.
8. **Other workspaces:** the switcher shows no count of them (the user, 1 Jan 2027: beside the name it read as the count of the open workspace). The bell counts all workspaces, ⌃⌘W has the count of each one, and the switcher's menu says which ones have sessions that need you. A long workspace name still moves the icons by one slot, as before.
9. **The slide:** only the tree and the panes animate, not the band.
10. Service, Land gates and Graphs belong to the Agents tree and go with the sidebar.

`StartupSkeleton` draws the same dock from the launch cache, so the first frame matches.

## Boards

| Board | What |
|---|---|
| `R1-A` | The bottom of the window at 1280, 900 and 800 pt, sidebar shown and hidden, drawer open and closed, a long workspace name, the sidebar on the right, ⌘ held, Mate dark |
| `rounds/R1-B` | Direction B, not chosen |
| `rounds/R1-V` | The designer's review of the first proposals, the rulings and the pick |
