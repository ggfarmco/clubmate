Designer's reply, round 1 (the bottom row while the sidebar is hidden), 21 Dec 2026, summary. Canvas (private link) (page r1: R1-V, R1-A, R1-B), chat (private link). Inputs: build/dock-hidden/ (brief.md, layout.md, ten shots, Codex's proposal.md and two PNGs) and the board stylesheet cm.css.

## Pick
A · Fixed dock. "It is what you asked for: the same row on the same pixels with the sidebar shown, hidden or a drawer. R1-B also holds still with long workspace names, but it changes the familiar corner for everyone to fix a shift that happens only when you switch workspace."

## Directions
- A · Fixed dock: the whole row, 272 pt wide in every state. Cost: 272 pt of the status line; a 320 pt sidebar loses its extra slots; a long workspace name still pushes Agents from 128 to 156.
- B · Icons first: plugin icons, folder button, workspace name. Agents stays at 14 whatever the workspace name, sidebar or window width. Cost: the row changes with the sidebar shown too, and the workspace name leaves the corner.
- No C: the only other idea (the picked icon opens into a tab with the session's name) moves the icons on every change of session.

## The two rulings
1. Drawer open under 1000 pt: it stops above the band, one dock, as Codex says. Today the drawer's own dock puts Agents at 140.5 and drops Terminals into More. The tree loses no height. The 1 pt line is only the open drawer's bottom edge, not a rule across the band.
2. The name of what is on screen goes right after the dock. "N need you" does not: it goes first in the right-hand group, before the bell. In Codex's order the name jumps 97 pt each time an agent asks or gets its answer.

## Codex: take, change, reject
- Take: the full dock on the same pixels; one dock under 1000 pt; no show-sidebar button in the band; a dock click works like the plugin's key; "N need you" whenever the Agents tree is out of sight; the dock at the right end with the sidebar on the right; long name cut in the middle, last plugins into More.
- Change: the width is a fixed 272 pt, not the saved sidebar width (after a 200 pt sidebar only two plugins would fit beside 1064 pt of status line); "N need you" moves next to the bell; the line on top of the band.
- Reject from A: a second click on the picked plugin closes the drawer ("closes but never opens; keep it only if the plugin's key already does this today"); "N need you" as icon and count under 520 pt of status line (too early).
- Reject B entirely: hidden is stored per plugin, so one click can slide the row 122 pt under the pointer; you click Agents, and that spot is now More. The window no longer says which workspace it is.

## The six questions (A)
1. Parts and width: the whole row, 272 pt.
2. Status line: name, space, "N need you", bell, awake, ⌘/ keys, ⌘K. No show-sidebar button. When room is short: usage and Pair iPhone; "⌘/ keys" becomes "⌘/"; the name is cut at its end, down to 96 pt; "N need you" becomes icon and number; the name goes. The icons, bell, awake and ⌘K never go. At 800 pt the sample loses nothing; a name over about 30 characters takes the word "keys", over about 35 the name is cut.
3. Under 1000 pt: the dock stays, down to 800 pt, one dock only.
4. Dock click: same as the key. It opens no drawer; the plugin shows its sidebar as it was left; an open drawer stays and changes its tree.
5. Sidebar on the right: Agents at 1136. Full screen: the same row. Extra plugins in More. ⌘ held: digits on the icons, none on More.
6. Jumps: none in the dock. From another plugin than Agents, "N need you" moves 54.5 pt when the sidebar hides, because the bell joins the band.

## Noted by the designer, not drawn
- The bell has two homes (sidebar header, band). The designer would keep it in the band always; a separate decision.
- "1 need you" should be "1 needs you".
- Only the tree and the panes may animate; the band must stay out of the slide.
- In full screen the icons touch the bottom edge, where a hidden macOS Dock slides up.
- Guesses: the band's colour in Mate dark; the empty foot of the Terminals sidebar.

## Checked against the code (not by the designer)
- "N need you" with another plugin's sidebar open is not new: `StatusLine.needsShown` shows it on every screen but Agents today. layout.md and the boards' "Changes today" mark are wrong here.
- A second click on the picked plugin closes an open drawer today, for the click and for the key (`WorkspaceUIStore.pickDock`), so by the designer's own condition it stays.
- A click outside does not close the drawer today (`SidebarDrawer.closes` reads sidebar events only), so that worry falls away. The sidebar width is one per workspace, not per plugin.
- A's icons can also shift without a change of workspace: an unread badge from another workspace takes 20 pt of the dock, so at 272 pt with the name "clubmate" Terminals goes into More and Agents moves from 128 to 156 (computed from `DockModel.slots`, not seen in the app). It is so today. B does not have it; A needs a rule for it.
- A hidden sidebar in a wide window is the drawer mode too (`sidebarDrawer`), so ruling 1 also covers the drawer opened over a 1280 pt window.
